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

//! The `/api/containers` reads (`internal/api/containers`: `List`, `Get`, `Inspect`): each
//! container with its condition flags and image facts, and its engine document through the
//! agent, its live stats, and the restart, the stop and the removal.

mod actions;
mod flags;
mod health;
mod image_facts;
mod stats;

use std::sync::{Arc, Mutex};

use clock::Clock;
use http::StatusCode;
use runhold_protocol::image;
use runhold_protocol::wire::ActionType;
use serde::Serialize;
use sqlx::SqlitePool;

use self::flags::Lookups;
use self::image_facts::WarnedRows;
use super::common::{self, RawJson, Response};
use crate::audit::Auditor;
use crate::db::repo::containers::{self, Container, ListFilter};
use crate::dispatcher::{CallOptions, Dispatcher};
use crate::inventory::consumers::Projector;
use crate::inventory::runtime_stats::Sampler;

#[cfg(test)]
mod tests;

/// The `/api/containers` handlers (`containers.Handler`).
#[derive(Clone)]
pub struct Handler {
    db: SqlitePool,
    dispatcher: Dispatcher,
    /// The declared Compose project model orphan classification rests on. `None` is no
    /// declaration authority at all, which suppresses the orphaned-compose-container flag, the
    /// answer every unprovable case gives.
    projector: Option<Projector>,
    /// The rows whose malformed repo digests were already warned about.
    warned: Arc<Mutex<WarnedRows>>,
    /// The live readings, through the dispatcher.
    sampler: Sampler,
    /// The protect override's auditor; `None` refuses every override.
    auditor: Option<Auditor>,
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for Handler {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Handler")
            .field("projector", &self.projector)
            .finish_non_exhaustive()
    }
}

/// One container (`containerJSON`).
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct ContainerJson<'row> {
    container_id: &'row str,
    agent_id: Option<&'row str>,
    node_id: Option<&'row str>,
    name: &'row str,
    image_ref: &'row str,
    image_id: Option<&'row str>,
    /// Bare, the form every other digest the API serves takes.
    #[serde(skip_serializing_if = "Option::is_none")]
    image_digest: Option<&'row str>,
    status: &'row str,
    health_status: Option<&'row str>,
    restart_count: i64,
    ports: Option<RawJson<'row>>,
    labels: Option<RawJson<'row>>,
    compose_project: Option<&'row str>,
    compose_service: Option<&'row str>,
    #[serde(rename = "taskId")]
    swarm_task_id: Option<&'row str>,
    #[serde(rename = "serviceId")]
    swarm_service_id: Option<&'row str>,
    created_at: Option<&'row str>,
    started_at: Option<&'row str>,
    finished_at: Option<&'row str>,
    exit_code: Option<i64>,
    oom_killed: Option<bool>,
    error: Option<&'row str>,
    /// The Swarm task's states, for a task container whose task row is known: an exited task
    /// container reads differently when Swarm replaced it than when it failed.
    task_state: Option<&'row str>,
    task_desired_state: Option<&'row str>,
    collected_at: &'row str,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    flags: Vec<&'static str>,
    repo_digests: Option<Vec<String>>,
    platform: Option<String>,
}

impl Handler {
    /// The handlers over `db`, inspecting and sampling through `dispatcher`, classifying
    /// orphans with `projector` (`New`).
    #[must_use]
    pub fn new(
        db: SqlitePool,
        dispatcher: Dispatcher,
        projector: Option<Projector>,
        clock: Arc<dyn Clock>,
    ) -> Self {
        Self {
            db,
            sampler: Sampler::new(dispatcher.clone()),
            dispatcher,
            projector,
            warned: Arc::default(),
            auditor: None,
            clock,
        }
    }

    /// The handlers recording protect overrides with `auditor`.
    #[must_use]
    pub fn with_auditor(mut self, auditor: Auditor) -> Self {
        self.auditor = Some(auditor);
        self
    }

    /// `GET /api/containers` (`List`): the agent, node, service or status filter (the first one
    /// given, in that order), narrowed by the Compose project and service, then paged.
    pub async fn list(&self, query: Option<&str>) -> Response {
        let agent_id = common::first_param(query, &["agent_id", "agentId"]);
        let node_id = common::first_param(query, &["node_id", "nodeId"]);
        let service_id = common::first_param(query, &["service_id", "serviceId"]);
        let status = common::query_value(query, "status").unwrap_or_default();
        let filter = if !agent_id.is_empty() {
            ListFilter::Agent(&agent_id)
        } else if !node_id.is_empty() {
            ListFilter::Node(&node_id)
        } else if !service_id.is_empty() {
            ListFilter::SwarmService(&service_id)
        } else if !status.is_empty() {
            ListFilter::Status(&status)
        } else {
            ListFilter::All
        };
        let rows = match containers::list_containers(&self.db, filter).await {
            Ok(rows) => rows,
            Err(error) => return common::internal("list containers", &error),
        };
        // Before the page is cut, so the total counts the matches, not the page.
        let rows = filter_compose(
            rows,
            &common::query_value(query, "compose_project").unwrap_or_default(),
            &common::query_value(query, "compose_service").unwrap_or_default(),
        );
        let lookups = match self.lookups().await {
            Ok(lookups) => lookups,
            Err(error) => return common::internal("list container flag lookups", &error),
        };
        common::respond_page(query, "encode containers list", &rows, |row| {
            self.container_json(row, &lookups)
        })
    }

    /// `GET /api/containers/{id}` (`Get`).
    pub async fn get(&self, container_id: &str) -> Response {
        let row = match containers::get_container_by_id(&self.db, container_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get container", &error),
        };
        let lookups = match self.lookups().await {
            Ok(lookups) => lookups,
            Err(error) => return common::internal("get container flag lookups", &error),
        };
        common::json("encode container", &self.container_json(&row, &lookups))
    }

    /// `GET /api/containers/{id}/inspect` (`Inspect`): the engine's document from the
    /// container's own agent, redacted, recording nothing.
    pub async fn inspect(&self, container_id: &str) -> Response {
        let row = match containers::get_container_by_id(&self.db, container_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("look up container to inspect", &error),
        };
        let Some(agent_id) = row.agent_id else {
            return common::error(
                StatusCode::BAD_GATEWAY,
                "no_agent",
                "container has no associated agent",
            );
        };
        let options = CallOptions {
            agent_id,
            action: ActionType::InspectContainer,
            target_id: container_id.to_owned(),
            ..CallOptions::default()
        };
        common::inspect::write(&self.dispatcher, &options).await
    }

    /// `GET /api/containers/{id}/health`: the container's last healthcheck probes, from the
    /// inspect document its own agent answers, read on demand and recording nothing. The rest of
    /// the document is dropped unread; each probe's output is redacted, then cut to its tail.
    pub async fn health(&self, container_id: &str) -> Response {
        let row = match containers::get_container_by_id(&self.db, container_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("look up container for its health", &error),
        };
        let Some(agent_id) = row.agent_id else {
            return common::error(
                StatusCode::BAD_GATEWAY,
                "no_agent",
                "container has no associated agent",
            );
        };
        let options = CallOptions {
            agent_id,
            action: ActionType::InspectContainer,
            target_id: container_id.to_owned(),
            ..CallOptions::default()
        };
        let document = match common::inspect::fetch(&self.dispatcher, &options).await {
            Ok(document) => document,
            Err(refused) => return *refused,
        };
        match health::health_of(&document) {
            Ok(health) => common::json("encode container health", &health),
            Err(_) => common::error(
                StatusCode::BAD_GATEWAY,
                "bad_agent_output",
                "agent returned an inspect payload that is not a container document",
            ),
        }
    }

    /// One row in its wire shape (`containerToJSON`).
    fn container_json<'row>(
        &self,
        row: &'row Container,
        lookups: &'row Lookups,
    ) -> ContainerJson<'row> {
        let task = row
            .swarm_task_id
            .as_ref()
            .and_then(|task_id| lookups.task_states.get(task_id));
        ContainerJson {
            container_id: &row.container_id,
            agent_id: row.agent_id.as_deref(),
            node_id: row.node_id.as_deref(),
            name: &row.name,
            image_ref: &row.image_ref,
            image_id: row.image_id.as_deref(),
            image_digest: row.image_digest.as_deref().map(image::digest_of),
            status: &row.status,
            health_status: row.health_status.as_deref(),
            restart_count: row.restart_count,
            ports: row.ports.as_deref().map(RawJson),
            labels: row.labels.as_deref().map(RawJson),
            compose_project: row.compose_project.as_deref(),
            compose_service: row.compose_service.as_deref(),
            swarm_task_id: row.swarm_task_id.as_deref(),
            swarm_service_id: row.swarm_service_id.as_deref(),
            created_at: row.created_at.as_deref(),
            started_at: row.started_at.as_deref(),
            finished_at: row.finished_at.as_deref(),
            exit_code: row.exit_code,
            oom_killed: row.oom_killed.map(|killed| killed != 0),
            error: row.error.as_deref(),
            task_state: task.map(|task| task.current.as_str()),
            task_desired_state: task.map(|task| task.desired.as_str()),
            collected_at: &row.collected_at,
            flags: flags::container_flags(row, lookups),
            repo_digests: image_facts::stored_repo_digests(row, &self.warned),
            platform: image_facts::container_platform(row),
        }
    }
}

/// Narrows `rows` to a Compose project and service (`filterCompose`). An empty filter matches
/// everything; a container without the label matches no filter.
fn filter_compose(rows: Vec<Container>, project: &str, service: &str) -> Vec<Container> {
    if project.is_empty() && service.is_empty() {
        return rows;
    }
    rows.into_iter()
        .filter(|row| {
            (project.is_empty() || row.compose_project.as_deref().unwrap_or_default() == project)
                && (service.is_empty()
                    || row.compose_service.as_deref().unwrap_or_default() == service)
        })
        .collect()
}
