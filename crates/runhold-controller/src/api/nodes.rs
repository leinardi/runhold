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

//! The `/api/nodes` reads (`internal/api/nodes`: `List`, `Get`): each node with its counts, its
//! agent's status and its agent's host reading, and the engine inspect (`Inspect`). The prune
//! plan and the prune come with their phase.

use std::collections::HashMap;
use std::sync::Arc;
use std::time::Duration;

use clock::Clock;
use http::StatusCode;
use jiff::{SignedDuration, Timestamp};
use serde::Serialize;
use sqlx::SqlitePool;

use super::common::{self, RawJson, Response};
use crate::db::repo::agent_telemetry::{self, AgentTelemetry};
use crate::db::repo::nodes::{self, Node};
use crate::db::repo::{agents, containers, tasks};
use crate::db::stamp;
use crate::dispatcher::Dispatcher;

mod inspect;
mod prune;

#[cfg(test)]
mod tests;

/// Turns a used/total ratio into the percentage the console renders (`percentScale`).
const PERCENT_SCALE: f64 = 100.0;

/// The `/api/nodes` handlers (`nodes.Handler`).
#[derive(Clone)]
pub struct Handler {
    db: SqlitePool,
    /// `telemetry.disk.stale_after`: a reading older than this is omitted, by the rule the
    /// problems feed applies.
    disk_stale_after: Duration,
    /// The inspect's unaudited read.
    dispatcher: Dispatcher,
    /// The prune job's runner, which plans and runs a node prune; `None` answers as a controller
    /// with no prune job.
    planner: Option<crate::maintenance::runner::Runner>,
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for Handler {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Handler")
            .field("disk_stale_after", &self.disk_stale_after)
            .finish_non_exhaustive()
    }
}

/// The host reading the node's own agent took (`nodeTelemetryJSON`). Every byte figure is null
/// where nobody measured it, which zero would misstate.
#[derive(Debug, Clone, Serialize)]
#[serde(rename_all = "camelCase")]
struct TelemetryJson<'row> {
    disk_used_percent: Option<f64>,
    disk_total_bytes: Option<i64>,
    reclaimable_bytes: Option<i64>,
    collected_at: &'row str,
}

/// One node (`nodeJSON`).
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct NodeJson<'row> {
    node_id: &'row str,
    agent_id: Option<&'row str>,
    hostname: &'row str,
    role: &'row str,
    availability: &'row str,
    status: &'row str,
    manager_status: Option<&'row str>,
    engine_version: &'row str,
    os: &'row str,
    arch: &'row str,
    addr: Option<&'row str>,
    labels: Option<RawJson<'row>>,
    cpu_count: Option<i64>,
    mem_bytes: Option<i64>,
    last_seen_at: Option<&'row str>,
    agent_status: Option<&'row str>,
    /// Null when the count could not be read, never 0, which would claim an empty node.
    service_count: Option<i64>,
    container_count: Option<i64>,
    /// Absent when the agent never reported a reading, a different fact from a failed one.
    #[serde(skip_serializing_if = "Option::is_none")]
    telemetry: Option<TelemetryJson<'row>>,
}

/// The per-node counts; a `None` map could not be read and reports null (`nodeCounts`).
#[derive(Debug, Default)]
struct Counts {
    services: Option<HashMap<String, i64>>,
    containers: Option<HashMap<String, i64>>,
}

impl Counts {
    /// One node's count: zero when the map was read without it, `None` when it was not read.
    fn of(by_node: Option<&HashMap<String, i64>>, node_id: &str) -> Option<i64> {
        by_node.map(|counts| counts.get(node_id).copied().unwrap_or(0))
    }
}

impl Handler {
    /// The handlers over `db`, inspecting through `dispatcher`, omitting readings older than
    /// `disk_stale_after` (`New`).
    #[must_use]
    pub fn new(
        db: SqlitePool,
        dispatcher: Dispatcher,
        disk_stale_after: Duration,
        clock: Arc<dyn Clock>,
    ) -> Self {
        Self {
            db,
            disk_stale_after,
            dispatcher,
            planner: None,
            clock,
        }
    }

    /// The handlers planning and running node prunes through `runner`.
    #[must_use]
    pub fn with_planner(mut self, runner: crate::maintenance::runner::Runner) -> Self {
        self.planner = Some(runner);
        self
    }

    /// `GET /api/nodes`: every node, as a bare array (`List`).
    pub async fn list(&self) -> Response {
        let rows = match nodes::list_nodes(&self.db).await {
            Ok(rows) => rows,
            Err(error) => return common::internal("list nodes", &error),
        };
        let statuses = self.agent_statuses().await;
        let readings = self.telemetry_rows().await;
        let now = self.clock.now();
        let readings: HashMap<&str, TelemetryJson<'_>> = readings
            .iter()
            .filter_map(|reading| {
                self.telemetry(reading, now)
                    .map(|json| (reading.agent_id.as_str(), json))
            })
            .collect();
        let counts = self.counts().await;
        let listed: Vec<NodeJson<'_>> = rows
            .iter()
            .map(|row| {
                let mut node = base_node(row, &counts);
                if let Some(agent_id) = &row.agent_id {
                    node.agent_status = statuses
                        .as_ref()
                        .and_then(|statuses| statuses.get(agent_id.as_str()))
                        .map(String::as_str);
                    node.telemetry = readings.get(agent_id.as_str()).cloned();
                }
                node
            })
            .collect();
        common::json_status(StatusCode::OK, "encode nodes list", &listed)
    }

    /// `GET /api/nodes/{id}` (`Get`).
    pub async fn get(&self, node_id: &str) -> Response {
        let row = match nodes::get_node_by_id(&self.db, node_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get node", &error),
        };
        let counts = self.counts().await;
        let (statuses, reading) = match &row.agent_id {
            Some(agent_id) => (
                self.agent_statuses().await,
                self.telemetry_row(agent_id).await,
            ),
            None => (None, None),
        };
        let mut node = base_node(&row, &counts);
        if let Some(agent_id) = &row.agent_id {
            node.agent_status = statuses
                .as_ref()
                .and_then(|statuses| statuses.get(agent_id.as_str()))
                .map(String::as_str);
            node.telemetry = reading
                .as_ref()
                .and_then(|reading| self.telemetry(reading, self.clock.now()));
        }
        common::json_status(StatusCode::OK, "encode node", &node)
    }

    /// Both per-node counts (`loadNodeCounts`); a failed one is logged and only that count is
    /// unknown: a node list without counts is still a node list.
    async fn counts(&self) -> Counts {
        let services = tasks::count_services_by_node(&self.db)
            .await
            .map_err(|error| common::log_degraded("count services by node", &error))
            .ok();
        let containers = containers::count_containers_by_node(&self.db)
            .await
            .map_err(|error| common::log_degraded("count containers by node", &error))
            .ok();
        Counts {
            services,
            containers,
        }
    }

    /// Each agent's status by agent ID (`loadAgentStatusMap`); `None`, logged, when the agents
    /// could not be read.
    async fn agent_statuses(&self) -> Option<HashMap<String, String>> {
        match agents::list_agents(&self.db).await {
            Ok(agents) => Some(
                agents
                    .into_iter()
                    .map(|agent| (agent.agent_id, agent.status))
                    .collect(),
            ),
            Err(error) => {
                common::log_degraded("list agents for node status", &error);
                None
            }
        }
    }

    /// Every agent's reading (`loadTelemetryMap`); none, logged, when they could not be read:
    /// losing the node list over a disk reading would be the worse answer.
    async fn telemetry_rows(&self) -> Vec<AgentTelemetry> {
        agent_telemetry::list_agent_telemetry(&self.db)
            .await
            .unwrap_or_else(|error| {
                common::log_degraded("list agent telemetry for nodes", &error);
                Vec::new()
            })
    }

    /// One agent's reading, `None` when it never reported one (`loadTelemetry`); a failure is
    /// logged, for the same reason.
    async fn telemetry_row(&self, agent_id: &str) -> Option<AgentTelemetry> {
        agent_telemetry::get_agent_telemetry(&self.db, agent_id)
            .await
            .unwrap_or_else(|error| {
                common::log_degraded("get agent telemetry for node", &error);
                None
            })
    }

    /// One stored reading in its wire shape, or `None` once it is older than the window
    /// (`telemetryToJSON`): an agent that stopped sampling leaves its last row behind. Only a
    /// reading the agent could take carries the disk, and the percentage only against a positive
    /// total.
    fn telemetry<'row>(
        &self,
        row: &'row AgentTelemetry,
        now: Timestamp,
    ) -> Option<TelemetryJson<'row>> {
        if !fresh_at(&row.collected_at, now, self.disk_stale_after) {
            return None;
        }
        let total = row
            .disk_total_bytes
            .filter(|total| row.disk_available && *total > 0);
        Some(TelemetryJson {
            disk_used_percent: total
                .and_then(|total| row.disk_used_bytes.map(|used| percent(used, total))),
            disk_total_bytes: total,
            reclaimable_bytes: row.reclaimable_bytes,
            collected_at: &row.collected_at,
        })
    }
}

/// Whether a reading collected at `collected_at` is still current at `now` (`FreshAt`): never
/// with no window, nor when the stamp does not parse; a stamp in the future is current.
fn fresh_at(collected_at: &str, now: Timestamp, stale_after: Duration) -> bool {
    if stale_after.is_zero() {
        return false;
    }
    let Ok(collected_at) = stamp::parse(collected_at) else {
        return false;
    };
    now.duration_since(collected_at)
        <= SignedDuration::try_from(stale_after).unwrap_or(SignedDuration::MAX)
}

/// `used` as a percentage of `total`, computed as Go's `float64(used) / float64(total) * 100`.
#[expect(
    clippy::cast_precision_loss,
    reason = "Go's float64 conversion of the byte counts, rounded the same way"
)]
fn percent(used: i64, total: i64) -> f64 {
    used as f64 / total as f64 * PERCENT_SCALE
}

/// The stored node and its counts in the wire shape (`baseNodeJSON`); the agent's status and
/// reading are the caller's.
fn base_node<'row>(row: &'row Node, counts: &Counts) -> NodeJson<'row> {
    NodeJson {
        node_id: &row.node_id,
        agent_id: row.agent_id.as_deref(),
        hostname: &row.hostname,
        role: &row.role,
        availability: &row.availability,
        status: &row.status,
        manager_status: row.manager_status.as_deref(),
        engine_version: &row.engine_version,
        os: &row.os,
        arch: &row.arch,
        addr: row.addr.as_deref(),
        labels: row.labels.as_deref().map(RawJson),
        cpu_count: row.cpu_count,
        mem_bytes: row.mem_bytes,
        last_seen_at: row.last_seen_at.as_deref(),
        agent_status: None,
        service_count: Counts::of(counts.services.as_ref(), &row.node_id),
        container_count: Counts::of(counts.containers.as_ref(), &row.node_id),
        telemetry: None,
    }
}
