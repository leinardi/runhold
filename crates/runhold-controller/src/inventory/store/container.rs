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

//! Containers (`container.go`): the write, and what a snapshot that could not inspect a container
//! keeps of the stored record.

use runhold_protocol::wire::ContainerRecord;

use super::{Store, StoreError, labels, marshal, non_empty_list, ref_list, text};
use crate::db::repo::containers::{self, UpsertContainer};

/// What [`Store::upsert_container`] changed, for the caller to publish (`ContainerResult`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ContainerResult {
    /// The status stored before this write; empty for a new container.
    pub previous_status: String,
}

/// The run-state record of a container as stored (`RunState`): when it last started and stopped,
/// how it exited, whether it was OOM-killed (0 or 1), and the engine's error text.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct RunState {
    /// When it last started.
    pub started_at: Option<String>,
    /// When it last stopped.
    pub finished_at: Option<String>,
    /// The exit code.
    pub exit_code: Option<i64>,
    /// 1 when OOM-killed, 0 when not.
    pub oom_killed: Option<i64>,
    /// The engine's error text.
    pub error: Option<String>,
}

/// What the previous snapshot still says about a container (`ContainerFacts`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ContainerFacts {
    /// The status a transition is measured against.
    pub status: String,
    /// The stored healthcheck verdict.
    pub health_status: Option<String>,
    /// The stored restart total.
    pub restart_count: i64,
    /// The stored run-state record.
    pub run: RunState,
}

impl Store {
    /// Writes a container record reported by `agent_id` (`UpsertContainer`), keeping the stored
    /// health verdict, restart count and run state where the record carries no reading of them.
    ///
    /// # Errors
    ///
    /// [`StoreError`] when a field cannot be encoded, or the read or the write fails.
    pub async fn upsert_container(
        &self,
        agent_id: &str,
        record: &ContainerRecord,
    ) -> Result<ContainerResult, StoreError> {
        let labels = labels(record.labels.as_ref(), "container")?;
        let ports = non_empty_list(record.ports.as_deref(), "container ports")?;
        let collected_at = self.collected_at(&record.collected_at);
        let networks = ref_list(record.networks.as_deref(), "container networks")?;
        let mounts = ref_list(record.mounts.as_deref(), "container mounts")?;
        // An empty list is kept, not folded into NULL: the agent sends one only for an image it
        // inspected and found never pulled from a registry, a local build the image check skips.
        let repo_digests = record
            .repo_digests
            .as_deref()
            .map(|digests| marshal(digests, "container repo digests"))
            .transpose()?;
        // Keyed on whether the agent reports the evidence block at all, not on the value: a
        // reported empty platform must clear a stale one, which a NULL (kept by COALESCE) would not.
        let reports_evidence = record.reports_consumer_evidence();

        let previous = self.previous_container(&record.container_id).await?;
        let (health_status, restart_count) = container_state(record, &previous);
        let run = container_run_state(record, &previous);

        let row = UpsertContainer {
            container_id: record.container_id.clone(),
            agent_id: Some(agent_id.to_owned()),
            node_id: text(&record.node_id),
            name: record.name.clone(),
            image_ref: record.image_ref.clone(),
            image_id: text(&record.image_id),
            image_digest: text(&record.image_digest),
            status: record.status.clone(),
            health_status,
            restart_count,
            ports,
            labels,
            compose_project: text(&record.compose_project),
            compose_service: text(&record.compose_service),
            swarm_task_id: text(&record.swarm_task_id),
            swarm_service_id: text(&record.swarm_service_id),
            created_at: text(&record.created_at),
            started_at: run.started_at,
            finished_at: run.finished_at,
            collected_at,
            networks_json: networks,
            mounts_json: mounts,
            platform_os: reports_evidence.then(|| record.platform_os.clone()),
            platform_arch: reports_evidence.then(|| record.platform_arch.clone()),
            repo_digests_json: repo_digests,
            exit_code: run.exit_code,
            oom_killed: run.oom_killed,
            error: run.error,
        };
        containers::upsert_container(&self.pool, &row)
            .await
            .map_err(StoreError::db("upsert container", &record.container_id))?;
        Ok(ContainerResult {
            previous_status: previous.status,
        })
    }

    /// The stored facts of a container, all empty for a new one (`PreviousContainer`).
    ///
    /// # Errors
    ///
    /// [`StoreError`] when the read fails.
    pub async fn previous_container(
        &self,
        container_id: &str,
    ) -> Result<ContainerFacts, StoreError> {
        let stored = containers::get_container_by_id(&self.pool, container_id)
            .await
            .map_err(StoreError::db("get container", container_id))?;
        Ok(
            stored.map_or_else(ContainerFacts::default, |stored| ContainerFacts {
                status: stored.status,
                health_status: stored.health_status,
                restart_count: stored.restart_count,
                run: RunState {
                    started_at: stored.started_at,
                    finished_at: stored.finished_at,
                    exit_code: stored.exit_code,
                    oom_killed: stored.oom_killed,
                    error: stored.error,
                },
            }),
        )
    }
}

/// The health verdict and restart count to store (`ContainerState`).
///
/// Both come from a per-container inspect that can fail on its own, and both have a zero that is
/// also a real reading, so a record that could not read them (`state_known` false, or an agent
/// that predates them) keeps what is stored: a 0 written over a 7 would make the next real reading
/// look like a restart, and a blanked verdict would flap an unhealthy container's row.
#[must_use]
pub fn container_state(
    record: &ContainerRecord,
    previous: &ContainerFacts,
) -> (Option<String>, i64) {
    if !record.state_known {
        return (previous.health_status.clone(), previous.restart_count);
    }
    (text(&record.health_status), record.restart_count)
}

/// The run-state record to store (`ContainerRunState`).
///
/// The record belongs to one run: a status that differs from the stored one starts a new run, so
/// a field this snapshot did not read becomes unknown rather than carried across. Within a
/// snapshot that read the state the two times are always the agent's answer; the exit fields are
/// the agent's when it sent them, and kept otherwise (an agent that predates them). An empty error
/// is stored as NULL.
#[must_use]
pub fn container_run_state(record: &ContainerRecord, previous: &ContainerFacts) -> RunState {
    let carried = if record.status == previous.status {
        previous.run.clone()
    } else {
        RunState::default()
    };
    if !record.state_known {
        return carried;
    }
    RunState {
        started_at: text(&record.started_at),
        finished_at: text(&record.finished_at),
        exit_code: record.exit_code.or(carried.exit_code),
        oom_killed: record.oom_killed.map(i64::from).or(carried.oom_killed),
        error: match &record.error {
            Some(error) => text(error),
            None => carried.error,
        },
    }
}
