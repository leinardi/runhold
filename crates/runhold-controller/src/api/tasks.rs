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
//! The `/api/tasks` reads (`api/tasks`).

#[cfg(test)]
mod tests;

use serde::Serialize;
use sqlx::SqlitePool;

use super::common::{self, Response};
use crate::db::repo::tasks::{self, Task};

/// One task (`taskJSON`). `serviceId` is always a string, empty for a task with none.
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct TaskJson<'row> {
    task_id: &'row str,
    service_id: &'row str,
    slot: Option<i64>,
    node_id: Option<&'row str>,
    desired_state: &'row str,
    current_state: &'row str,
    error: Option<&'row str>,
    exit_code: Option<i64>,
    image: &'row str,
    image_digest: Option<&'row str>,
    container_id: Option<&'row str>,
    created_at: Option<&'row str>,
    started_at: Option<&'row str>,
    finished_at: Option<&'row str>,
}

/// The `/api/tasks` handlers (`tasks.Handler`).
#[derive(Debug, Clone)]
pub struct Handler {
    db: SqlitePool,
}

impl Handler {
    /// The handlers over `db` (`New`).
    #[must_use]
    pub const fn new(db: SqlitePool) -> Self {
        Self { db }
    }

    /// `GET /api/tasks` (`List`). The filters are exclusive, the first present winning in the
    /// order service, node, current state, each also in snake case; a service's list is its whole
    /// retained history, current tasks first.
    pub async fn list(&self, query: Option<&str>) -> Response {
        let service_id = common::first_param(query, &["serviceId", "service_id"]);
        let node_id = common::first_param(query, &["nodeId", "node_id"]);
        let current_state = common::first_param(query, &["currentState", "current_state"]);
        let rows = if !service_id.is_empty() {
            tasks::list_service_task_history(&self.db, &service_id).await
        } else if !node_id.is_empty() {
            tasks::list_tasks_by_node(&self.db, &node_id).await
        } else if !current_state.is_empty() {
            tasks::list_tasks_by_state(&self.db, &current_state).await
        } else {
            tasks::list_tasks(&self.db).await
        };
        match rows {
            Ok(rows) => common::respond_page(query, "encode tasks list", &rows, task_json),
            Err(error) => common::internal("list tasks", &error),
        }
    }

    /// `GET /api/tasks/{id}` (`Get`).
    pub async fn get(&self, task_id: &str) -> Response {
        match tasks::get_task_by_id(&self.db, task_id).await {
            Ok(Some(row)) => common::json("encode task", &task_json(&row)),
            Ok(None) => common::not_found(),
            Err(error) => common::internal("get task", &error),
        }
    }
}

/// `taskToJSON`.
fn task_json(row: &Task) -> TaskJson<'_> {
    TaskJson {
        task_id: &row.task_id,
        service_id: row.service_id.as_deref().unwrap_or_default(),
        slot: row.slot,
        node_id: row.node_id.as_deref(),
        desired_state: &row.desired_state,
        current_state: &row.current_state,
        error: row.error.as_deref(),
        exit_code: row.exit_code,
        image: &row.image_ref,
        image_digest: row.image_digest.as_deref(),
        container_id: row.container_id.as_deref(),
        created_at: row.created_at.as_deref(),
        started_at: row.started_at.as_deref(),
        finished_at: row.finished_at.as_deref(),
    }
}
