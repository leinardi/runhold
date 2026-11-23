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
 */

//! A container's live CPU and memory (`stats.go`), sampled now through its agent. Read-only and
//! unaudited; nothing is kept.

use serde::Serialize;

use super::Handler;
use crate::api::common::{self, Response};
use crate::db::repo::containers;
use crate::db::stamp;
use crate::inventory::runtime_stats::{self, ContainerStats};

/// One reading (`containerStatsJSON`). The figures are null when the reading is unavailable:
/// zero CPU is a real answer, an idle container, and must not read as "could not sample".
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct ContainerStatsJson {
    container_id: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    name: String,
    cpu_percent: Option<f64>,
    memory_bytes: Option<u64>,
    memory_limit_bytes: Option<u64>,
    sampled_at: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    error: String,
    /// Kept beside the figures when they may cover the whole engine
    /// ([`runtime_stats::accounting_warning`]).
    #[serde(skip_serializing_if = "Option::is_none")]
    accounting_warning: Option<String>,
}

impl Handler {
    /// `GET /api/containers/{id}/stats` (`Stats`). A container that cannot be sampled (stopped,
    /// its agent offline) answers 200 with null figures and the reason: the console renders a
    /// dash either way, and a polling page should not raise an error because a replica is down.
    pub async fn stats(&self, container_id: &str) -> Response {
        let row = match containers::get_container_by_id(&self.db, container_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get container", &error),
        };
        let Some(agent_id) = row.agent_id else {
            return write_reading(&self.unavailable(
                container_id,
                row.name,
                "container has no associated agent".to_owned(),
            ));
        };
        let ids = [container_id.to_owned()];
        let sample = match self
            .sampler
            .sample_agent(&agent_id, container_id, &ids)
            .await
        {
            Ok(samples) => samples
                .into_iter()
                .next()
                .ok_or_else(|| "agent returned no sample".to_owned()),
            Err(error) => Err(error.to_string()),
        };
        let reading = match sample {
            Ok(sample) => {
                let mut reading = self.reading(sample);
                if reading.name.is_empty() {
                    reading.name = row.name;
                }
                reading
            }
            Err(detail) => self.unavailable(container_id, row.name, detail),
        };
        write_reading(&reading)
    }

    /// An agent's sample in its wire shape, its figures null when it carries an error
    /// (`statsToJSON`).
    fn reading(&self, sample: ContainerStats) -> ContainerStatsJson {
        let failed = !sample.err.is_empty();
        let accounting_warning = (!failed)
            .then(|| runtime_stats::accounting_warning(&sample).map(str::to_owned))
            .flatten();
        ContainerStatsJson {
            sampled_at: if sample.sampled_at.is_empty() {
                stamp::rfc3339(self.clock.now())
            } else {
                sample.sampled_at
            },
            container_id: sample.container_id,
            name: sample.name,
            cpu_percent: (!failed).then_some(sample.cpu_percent),
            memory_bytes: (!failed).then_some(sample.memory_bytes),
            memory_limit_bytes: (!failed).then_some(sample.memory_limit_bytes),
            error: sample.err,
            accounting_warning,
        }
    }

    /// The reading of a container that could not be sampled (`unavailableStats`).
    fn unavailable(&self, container_id: &str, name: String, detail: String) -> ContainerStatsJson {
        ContainerStatsJson {
            container_id: container_id.to_owned(),
            name,
            cpu_percent: None,
            memory_bytes: None,
            memory_limit_bytes: None,
            sampled_at: stamp::rfc3339(self.clock.now()),
            error: detail,
            accounting_warning: None,
        }
    }
}

/// Writes `reading` as `json.Marshal` does, without a newline (`writeContainerStats`).
fn write_reading(reading: &ContainerStatsJson) -> Response {
    common::marshaled("encode container stats", reading)
}
