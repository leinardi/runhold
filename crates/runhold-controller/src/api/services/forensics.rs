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

//! The forensics panel of a service (observability/services.md §7.3.1) and the cross-service
//! lookups behind it and the agent-offline badge, loaded once per request.

use std::collections::HashMap;

use serde::Serialize;
use sqlx::SqlitePool;

use crate::api::common;
use crate::db::repo::agents::{self, AgentError};
use crate::db::repo::image_checks::{self, ImageCheck};
use crate::db::repo::image_release_checks::{self, ImageReleaseCheck};
use crate::db::repo::nodes;
use crate::db::repo::services::Service;
use crate::db::repo::tasks::{self, Task};
use crate::image::checkmodel;
use crate::inventory::rollout;

/// How many failed tasks the panel lists per service (`maxForensicFailures`); older ones stay in
/// the Instances table.
const MAX_FORENSIC_FAILURES: usize = 5;

/// The panel (`forensicsJSON`). The decision is the image-freshness one; the update fields are
/// Docker's own rollout state, a separate signal.
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub(super) struct ForensicsJson<'row> {
    declared_ref: &'row str,
    resolved_digest: &'row str,
    #[serde(skip_serializing_if = "Option::is_none")]
    previous_image: Option<&'row str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    update_state: Option<&'row str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    update_msg: Option<&'row str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    decision: Option<&'static str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    last_start: Option<&'row str>,
    #[serde(skip_serializing_if = "Option::is_none")]
    last_end: Option<&'row str>,
    pub(super) rollback: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    rollback_phase: Option<&'row str>,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    failures: Vec<FailureJson<'row>>,
    /// The rollout states the service passed through, newest first; read on a single get only.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub(super) transitions: Vec<TransitionJson>,
}

/// One failed task (`failureJSON`).
#[derive(Debug, Serialize)]
struct FailureJson<'row> {
    task: &'row str,
    node: &'row str,
    reason: &'row str,
}

/// One rollout step (`transitionJSON`).
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub(super) struct TransitionJson {
    pub(super) state: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub(super) previous_state: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub(super) message: Option<String>,
    pub(super) occurred_at: String,
}

/// Why the lookups could not be read.
#[derive(Debug, thiserror::Error)]
pub(super) enum LookupError {
    /// The image checks.
    #[error("list image checks: {0}")]
    Checks(sqlx::Error),
    /// The failed tasks.
    #[error("list failed tasks: {0}")]
    FailedTasks(sqlx::Error),
    /// The nodes.
    #[error("list nodes: {0}")]
    Nodes(sqlx::Error),
    /// The agents.
    #[error("list agents: {0}")]
    Agents(AgentError),
    /// Every task.
    #[error("list tasks: {0}")]
    Tasks(sqlx::Error),
}

impl LookupError {
    /// The action Go's handler logs the failure under, for the list or a single get.
    pub(super) fn action(&self, list: bool) -> &'static str {
        match (self, list) {
            (Self::Checks(_), true) => "list image checks",
            (Self::Checks(_), false) => "get image check",
            (_, true) => "list service forensics lookups",
            (_, false) => "get service forensics lookups",
        }
    }
}

/// The tables every row reads (`loadChecksByRef`, `loadReleasesByRef`, `forensicLookups`):
/// small and bounded, so one query each beats one per service.
#[derive(Debug, Default)]
pub(super) struct Lookups {
    /// Every platform row of a resolved reference; [`crate::image::state::worst_check`] picks the
    /// one that drives display, so a failing platform is never hidden behind a succeeding one.
    checks_by_ref: HashMap<String, Vec<ImageCheck>>,
    releases_by_ref: HashMap<String, ImageReleaseCheck>,
    failed_by_service: HashMap<String, Vec<Task>>,
    node_hostnames: HashMap<String, String>,
    agent_status: HashMap<String, String>,
    /// Each node's own agent, matched by hostname as agents enroll: `nodes.agent_id` is the
    /// collector that reported the node, usually a manager.
    node_agent: HashMap<String, String>,
    /// The nodes a service's live tasks run on.
    service_nodes: HashMap<String, Vec<String>>,
}

impl Lookups {
    /// Reads them. A release read that fails yields none rather than an error: the release object
    /// is informational, and losing the listing over it would be the wrong trade.
    pub(super) async fn load(db: &SqlitePool) -> Result<Self, LookupError> {
        let mut lookups = Self::default();
        for check in image_checks::list_image_checks(db)
            .await
            .map_err(LookupError::Checks)?
        {
            lookups
                .checks_by_ref
                .entry(check.image_ref.clone())
                .or_default()
                .push(check);
        }
        match image_release_checks::list_image_release_checks(db).await {
            Ok(releases) => {
                lookups.releases_by_ref = releases
                    .into_iter()
                    .map(|release| (release.image_ref.clone(), release))
                    .collect();
            }
            Err(error) => common::log_degraded("list image release checks", &error),
        }
        let failed = tasks::list_failed_tasks(db)
            .await
            .map_err(LookupError::FailedTasks)?;
        let nodes = nodes::list_nodes(db).await.map_err(LookupError::Nodes)?;
        let agents = agents::list_agents(db).await.map_err(LookupError::Agents)?;
        let mut agent_by_hostname = HashMap::with_capacity(agents.len());
        for agent in &agents {
            lookups
                .agent_status
                .insert(agent.agent_id.clone(), agent.status.clone());
            agent_by_hostname.insert(agent.hostname.as_str(), agent.agent_id.as_str());
        }
        for node in &nodes {
            lookups
                .node_hostnames
                .insert(node.node_id.clone(), node.hostname.clone());
            if let Some(agent_id) = agent_by_hostname.get(node.hostname.as_str()) {
                lookups
                    .node_agent
                    .insert(node.node_id.clone(), (*agent_id).to_owned());
            }
        }
        let all_tasks = tasks::list_tasks(db).await.map_err(LookupError::Tasks)?;
        lookups.failed_by_service = group_failed(failed);
        lookups.service_nodes = group_service_nodes(&all_tasks);
        Ok(lookups)
    }

    /// The check rows of a resolved reference.
    pub(super) fn checks(&self, resolved: &str) -> &[ImageCheck] {
        self.checks_by_ref.get(resolved).map_or(&[], Vec::as_slice)
    }

    /// The release row of a resolved reference.
    pub(super) fn release(&self, resolved: &str) -> Option<&ImageReleaseCheck> {
        self.releases_by_ref.get(resolved)
    }

    /// Whether a node running one of the service's live tasks has an offline agent
    /// (`serviceAgentOffline`). The service row's own agent is only its collector.
    pub(super) fn agent_offline(&self, service_id: &str) -> bool {
        self.service_nodes
            .get(service_id)
            .into_iter()
            .flatten()
            .filter_map(|node_id| self.node_agent.get(node_id))
            .any(|agent_id| self.agent_status.get(agent_id).map(String::as_str) == Some("offline"))
    }
}

/// Failed and rejected tasks by service, the newest [`MAX_FORENSIC_FAILURES`] of each
/// (`groupFailedTasksByService`); the query sorts them.
fn group_failed(failed: Vec<Task>) -> HashMap<String, Vec<Task>> {
    let mut by_service: HashMap<String, Vec<Task>> = HashMap::new();
    for task in failed {
        let Some(service_id) = task.service_id.clone().filter(|id| !id.is_empty()) else {
            continue;
        };
        let bucket = by_service.entry(service_id).or_default();
        if bucket.len() < MAX_FORENSIC_FAILURES {
            bucket.push(task);
        }
    }
    by_service
}

/// The distinct nodes each service's tasks are meant to run on (`groupServiceNodeIDs`): only a
/// task whose desired state is still `running` is the current allocation, so a service moved
/// off an offline node stops reading agent-offline.
fn group_service_nodes(tasks: &[Task]) -> HashMap<String, Vec<String>> {
    let mut by_service: HashMap<String, Vec<String>> = HashMap::new();
    for task in tasks {
        let (Some(service_id), Some(node_id)) = (
            task.service_id.as_deref().filter(|id| !id.is_empty()),
            task.node_id.as_deref().filter(|id| !id.is_empty()),
        ) else {
            continue;
        };
        if task.desired_state != "running" {
            continue;
        }
        let nodes = by_service.entry(service_id.to_owned()).or_default();
        if !nodes.iter().any(|known| known == node_id) {
            nodes.push(node_id.to_owned());
        }
    }
    by_service
}

/// The panel of one service (`serviceForensics`, `applySwarmUpdateStatus`, `taskFailures`).
pub(super) fn build<'row>(
    service: &'row Service,
    check: Option<&ImageCheck>,
    update_state: &str,
    lookups: &'row Lookups,
) -> ForensicsJson<'row> {
    let present = |value: &'row Option<String>| value.as_deref().filter(|value| !value.is_empty());
    let swarm_state = present(&service.update_state);
    // The phase is read only when Docker reported a state, as Go reads it.
    let rollback_phase = swarm_state.and_then(|_| rollout::phase(service));
    let decision = (!update_state.is_empty()).then(|| {
        let reason = check
            .and_then(|check| check.failure_detail.as_deref())
            .unwrap_or_default();
        checkmodel::decision_for_state(update_state, reason).as_str()
    });
    ForensicsJson {
        declared_ref: &service.image_ref,
        resolved_digest: service.image_digest.as_deref().unwrap_or_default(),
        previous_image: present(&service.previous_image),
        update_state: swarm_state,
        update_msg: present(&service.update_msg),
        decision,
        last_start: present(&service.update_started_at),
        last_end: present(&service.update_completed_at),
        rollback: rollback_phase.is_some(),
        rollback_phase,
        failures: failures(&service.service_id, lookups),
        transitions: Vec::new(),
    }
}

/// A service's recent failed tasks, node IDs shown as hostnames where known.
fn failures<'row>(service_id: &str, lookups: &'row Lookups) -> Vec<FailureJson<'row>> {
    let Some(tasks) = lookups.failed_by_service.get(service_id) else {
        return Vec::new();
    };
    tasks
        .iter()
        .map(|task| {
            let node = task.node_id.as_deref().map_or("", |node_id| {
                lookups
                    .node_hostnames
                    .get(node_id)
                    .map_or(node_id, String::as_str)
            });
            FailureJson {
                task: &task.task_id,
                node,
                reason: task.error.as_deref().unwrap_or_default(),
            }
        })
        .collect()
}
