/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 *
 */

//! On-demand container CPU and memory through the agents (`internal/runtimestats`). Nothing is
//! sampled on a timer or kept: a reading lives only for the request that asked for it, and the
//! read goes through the dispatcher's read-only path, unaudited, so polling a detail page leaves
//! no audit noise.

use std::collections::HashMap;

use futures_util::future::join_all;
use runhold_protocol::wire::{ActionStatus, ActionType};
use serde::Deserialize;

use crate::dispatcher::{CallOptions, DispatchError, Dispatcher};

/// The executor's parameter key for `stats.containers` (`statsParamContainerIDs`).
const PARAM_CONTAINER_IDS: &str = "container_ids";

/// The warning for a reading whose accounting nobody checked, in practice an agent that predates
/// the check (`AccountingAgentUnchecked`).
pub const ACCOUNTING_AGENT_UNCHECKED: &str = "agent_unchecked";
/// The figures are the container's own (`dockerclient.AccountingConfirmed`).
pub const ACCOUNTING_CONFIRMED: &str = "confirmed";
/// The engine runs without cgroup accounting (`AccountingCgroupDriverNone`).
pub const ACCOUNTING_CGROUP_DRIVER_NONE: &str = "cgroup_driver_none";
/// The engine's cgroup driver is not one known to give each container its own cgroup
/// (`AccountingCgroupDriverUnknown`).
pub const ACCOUNTING_CGROUP_DRIVER_UNKNOWN: &str = "cgroup_driver_unknown";
/// The engine's info could not be read (`AccountingEngineInfoFailed`).
pub const ACCOUNTING_ENGINE_INFO_FAILED: &str = "engine_info_failed";

/// One container's reading, as the agent sends it (`dockerclient.ContainerStats`).
#[derive(Debug, Clone, Default, PartialEq, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct ContainerStats {
    /// The container.
    pub container_id: String,
    /// Its name.
    pub name: String,
    /// CPU use, in percent of one CPU.
    pub cpu_percent: f64,
    /// Memory in use.
    pub memory_bytes: u64,
    /// The memory limit.
    pub memory_limit_bytes: u64,
    /// When it was sampled, RFC 3339 UTC.
    pub sampled_at: String,
    /// Whether the figures are the container's own, or why that is unconfirmed; success only.
    pub accounting: String,
    /// The engine's or the decoder's failure for this container; empty on success.
    pub err: String,
}

/// Why no reading came back.
#[derive(Debug, thiserror::Error)]
pub enum SampleError {
    /// Nothing could be sampled (`ErrNoSamples`): the handlers answer an empty reading.
    #[error("no container stats sampled")]
    NoSamples,
    /// The agent's action failed, with its message (`ErrNoSamples` wrapped with it).
    #[error("no container stats sampled: {0}")]
    ActionFailed(String),
    /// The action could not be dispatched.
    #[error("dispatch container stats: {0}")]
    Dispatch(#[from] DispatchError),
    /// The agent's answer did not decode.
    #[error("decode container stats: {0}")]
    Decode(#[from] serde_json::Error),
}

impl SampleError {
    /// Whether this is [`SampleError::NoSamples`] or wraps it (`errors.Is(err, ErrNoSamples)`).
    #[must_use]
    pub const fn is_no_samples(&self) -> bool {
        matches!(self, Self::NoSamples | Self::ActionFailed(_))
    }
}

/// Asks agents for one-shot readings (`Sampler`).
#[derive(Debug, Clone)]
pub struct Sampler {
    dispatcher: Dispatcher,
}

impl Sampler {
    /// A sampler dispatching through `dispatcher` (`New`).
    #[must_use]
    pub const fn new(dispatcher: Dispatcher) -> Self {
        Self { dispatcher }
    }

    /// One agent's readings of `container_ids` (`SampleAgent`); `target_id` names what the request
    /// is about, for the dispatch's logs. No containers is no readings, without a round trip.
    ///
    /// # Errors
    ///
    /// [`SampleError`] when the dispatch fails, the action fails, nothing came back or the answer
    /// does not decode.
    pub async fn sample_agent(
        &self,
        agent_id: &str,
        target_id: &str,
        container_ids: &[String],
    ) -> Result<Vec<ContainerStats>, SampleError> {
        if container_ids.is_empty() {
            return Ok(Vec::new());
        }
        let options = CallOptions {
            agent_id: agent_id.to_owned(),
            action: ActionType::StatsContainers,
            target_id: target_id.to_owned(),
            params: [(PARAM_CONTAINER_IDS.to_owned(), container_ids.join(","))].into(),
            ..CallOptions::default()
        };
        let result = self.dispatcher.call(&options).await?;
        if result.status == ActionStatus::Failure {
            return Err(result.error.map_or(SampleError::NoSamples, |error| {
                SampleError::ActionFailed(error.message)
            }));
        }
        let inline = result
            .output_ref
            .map(|output| output.inline)
            .filter(|inline| !inline.is_empty())
            .ok_or(SampleError::NoSamples)?;
        // Go's `json.Unmarshal` reads `null` as no readings and a `null` element as a zero one.
        let samples: Option<Vec<Option<ContainerStats>>> = serde_json::from_slice(&inline)?;
        Ok(samples
            .unwrap_or_default()
            .into_iter()
            .map(Option::unwrap_or_default)
            .collect())
    }

    /// Every owning agent's readings, one round trip each (`SampleAll`). An agent that fails is
    /// logged and skipped: an aggregate still reports the replicas it reached, and the caller
    /// compares the count with what it expected.
    pub async fn sample_all(
        &self,
        target_id: &str,
        by_agent: &HashMap<String, Vec<String>>,
    ) -> Vec<ContainerStats> {
        let samples = join_all(by_agent.iter().map(|(agent_id, container_ids)| async move {
            match self.sample_agent(agent_id, target_id, container_ids).await {
                Ok(samples) => samples,
                Err(error) => {
                    tracing::debug!(
                        agent_id = %agent_id,
                        target_id = %target_id,
                        err = %error,
                        "sample container stats"
                    );
                    Vec::new()
                }
            }
        }))
        .await;
        samples.into_iter().flatten().collect()
    }
}

/// Why a successful reading's figures may not be the container's own, or `None` when the agent
/// confirmed them (`AccountingWarning`). Only a confirmation clears it: an absent or unknown value
/// is a reading nobody checked.
#[must_use]
pub fn accounting_warning(sample: &ContainerStats) -> Option<&str> {
    match sample.accounting.as_str() {
        ACCOUNTING_CONFIRMED => None,
        known @ (ACCOUNTING_CGROUP_DRIVER_NONE
        | ACCOUNTING_CGROUP_DRIVER_UNKNOWN
        | ACCOUNTING_ENGINE_INFO_FAILED) => Some(known),
        _ => Some(ACCOUNTING_AGENT_UNCHECKED),
    }
}

/// The successful readings summed (`Aggregate`). `sampled` counts the contributors, so an idle
/// service reads apart from one whose replicas could not be reached, and `unconfirmed` those whose
/// figures may include the whole engine's usage.
#[derive(Debug, Clone, Copy, Default, PartialEq)]
pub struct Aggregate {
    /// CPU, summed.
    pub cpu_percent: f64,
    /// Memory in use, summed.
    pub memory_bytes: u64,
    /// Memory limits, summed.
    pub memory_limit_bytes: u64,
    /// The readings summed.
    pub sampled: usize,
    /// Of those, the ones with an accounting warning.
    pub unconfirmed: usize,
}

/// Folds `samples` into an [`Aggregate`], skipping those with a per-container error (`Sum`).
#[must_use]
pub fn sum(samples: &[ContainerStats]) -> Aggregate {
    samples.iter().filter(|sample| sample.err.is_empty()).fold(
        Aggregate::default(),
        |mut total, sample| {
            total.cpu_percent += sample.cpu_percent;
            total.memory_bytes = total.memory_bytes.wrapping_add(sample.memory_bytes);
            total.memory_limit_bytes = total
                .memory_limit_bytes
                .wrapping_add(sample.memory_limit_bytes);
            total.sampled += 1;
            if accounting_warning(sample).is_some() {
                total.unconfirmed += 1;
            }
            total
        },
    )
}
