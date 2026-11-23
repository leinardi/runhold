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

//! A service's live CPU and memory (`stats.go`): its running task containers sampled now through
//! their agents and summed. Read-only and unaudited; nothing is kept.

use std::collections::HashMap;

use serde::Serialize;

use super::Handler;
use crate::api::common::{self, Response};
use crate::db::repo::containers::{self, Container, ListFilter};
use crate::db::repo::services;
use crate::db::stamp;
use crate::inventory::runtime_stats;

/// The container status that can produce a reading (`runningStatus`): a stopped container has
/// no CPU or memory to report.
const RUNNING_STATUS: &str = "running";

/// The summed CPU and memory of a service's running task containers (`serviceStatsJSON`).
///
/// `containers` against `sampled` says how much of the service the figures cover, so a partly
/// reachable service does not read as an idle one; the sums are null when nothing was sampled.
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct ServiceStatsJson<'request> {
    service_id: &'request str,
    cpu_percent: Option<f64>,
    memory_bytes: Option<u64>,
    memory_limit_bytes: Option<u64>,
    containers: usize,
    sampled: usize,
    /// The sampled replicas whose figures may include engine-wide usage.
    unconfirmed: usize,
    sampled_at: String,
}

impl Handler {
    /// `GET /api/services/{id}/stats` (`Stats`). A service whose replicas are all down or whose
    /// agents are offline answers 200 with null sums and `sampled` 0: the console renders a dash
    /// for that, which beats an error on a polling page.
    pub async fn stats(&self, service_id: &str) -> Response {
        match services::get_service_by_id(&self.db, service_id).await {
            Ok(Some(_)) => {}
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get service", &error),
        }
        let rows = match containers::list_containers(&self.db, ListFilter::SwarmService(service_id))
            .await
        {
            Ok(rows) => rows,
            Err(error) => return common::internal("list service containers", &error),
        };
        let (by_agent, total) = group_running_by_agent(&rows);
        let samples = self.sampler.sample_all(service_id, &by_agent).await;
        let aggregate = runtime_stats::sum(&samples);
        let any_sampled = aggregate.sampled > 0;
        common::marshaled(
            "encode service stats",
            &ServiceStatsJson {
                service_id,
                cpu_percent: any_sampled.then_some(aggregate.cpu_percent),
                memory_bytes: any_sampled.then_some(aggregate.memory_bytes),
                memory_limit_bytes: any_sampled.then_some(aggregate.memory_limit_bytes),
                containers: total,
                sampled: aggregate.sampled,
                unconfirmed: aggregate.unconfirmed,
                sampled_at: stamp::rfc3339(self.clock.now()),
            },
        )
    }
}

/// The service's running containers by owning agent, so each agent is asked once, and how many
/// running containers there are in all, those without an agent included (`groupRunningByAgent`).
fn group_running_by_agent(rows: &[Container]) -> (HashMap<String, Vec<String>>, usize) {
    let mut by_agent: HashMap<String, Vec<String>> = HashMap::new();
    let mut total = 0;
    for row in rows.iter().filter(|row| row.status == RUNNING_STATUS) {
        total += 1;
        if let Some(agent_id) = &row.agent_id {
            by_agent
                .entry(agent_id.clone())
                .or_default()
                .push(row.container_id.clone());
        }
    }
    (by_agent, total)
}
