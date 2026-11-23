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

//! The container reads (`internal/api/containers`: `handler_test.go`, and by file below), and
//! every body of a Go run over the same rows, byte for byte.

mod actions;
mod bodies;
mod compose_flags;
mod image_facts;
mod inspect;
mod orphan_flag;
mod stats;

use std::sync::Arc;

use clock::Clock;
use serde_json::Value;
use sqlx::SqlitePool;

use super::Handler;
use crate::api::testing::{Read, read};
use crate::audit::{AuditPublisher, Auditor};
use crate::db::repo::containers::{self, UpsertContainer};
use crate::db::repo::services::{self, UpsertService};
use crate::db::repo::tasks::{self, UpsertTask};
use crate::db::stamp;
use crate::db::testing::memory;
use crate::dispatcher::{Dispatcher, Tracker};
use crate::hub::{Hub, PingConfig};
use crate::inventory::consumers::Projector;

pub(super) fn clock() -> Arc<dyn Clock> {
    crate::hub::testing::test_clock()
}

/// Now, as the agents stamp their reports.
pub(super) fn now() -> String {
    stamp::rfc3339(clock().now())
}

/// A dispatcher over `hub` and `db`.
pub(super) fn dispatcher(db: &SqlitePool, hub: Hub) -> Dispatcher {
    let publisher: Arc<dyn AuditPublisher> = Arc::new(Auditor::new(db.clone(), None, None));
    Dispatcher::new(
        hub,
        db.clone(),
        publisher,
        Tracker::new(),
        Arc::new(crate::metrics::Noop),
        clock(),
    )
}

/// The handlers over `db`, with `projector` as the declaration authority (none: `nil`), and a
/// hub no agent connects to.
pub(super) fn handler(db: &SqlitePool, projector: Option<Projector>) -> Handler {
    let hub = Hub::new(
        db.clone(),
        None,
        clock(),
        Arc::new(crate::metrics::Noop),
        PingConfig::default(),
    );
    Handler::new(db.clone(), dispatcher(db, hub), projector, clock())
}

/// Upserts `container` (`apitest.SeedContainer`).
pub(super) async fn seed_container(db: &SqlitePool, container: UpsertContainer) {
    containers::upsert_container(db, &container)
        .await
        .expect("seed container");
}

/// Upserts `service` (`apitest.SeedService`).
pub(super) async fn seed_service(db: &SqlitePool, service: UpsertService) {
    services::upsert_service_rows(db, &service)
        .await
        .expect("seed service");
}

/// Inserts `agent_id`, unless it already is (`apitest.SeedAgent`).
pub(super) async fn seed_agent(db: &SqlitePool, agent_id: &str) {
    sqlx::query(
        "INSERT OR IGNORE INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, \
         enrolled_at) VALUES (?, 'h', ?, 'linux', 'amd64', '27.0.0', ?)",
    )
    .bind(agent_id)
    .bind(agent_id)
    .bind(now())
    .execute(db)
    .await
    .expect("seed agent");
}

/// Sets `agent_id`'s status (`apitest.SetAgentStatus`).
pub(super) async fn set_agent_status(db: &SqlitePool, agent_id: &str, status: &str) {
    sqlx::query("UPDATE agents SET status = ? WHERE agent_id = ?")
        .bind(status)
        .bind(agent_id)
        .execute(db)
        .await
        .expect("set agent status");
}

/// `GET /api/containers` with `query`, answered 200.
pub(super) async fn list(handler: &Handler, query: Option<&str>) -> Value {
    let answer = read(handler.list(query).await).await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    answer.json()
}

/// `GET /api/containers/{id}`.
pub(super) async fn get(handler: &Handler, container_id: &str) -> Read {
    read(handler.get(container_id).await).await
}

/// The listed containers' IDs, in order (`containerIDs`).
pub(super) fn ids(body: &Value) -> Vec<String> {
    body["items"]
        .as_array()
        .expect("items")
        .iter()
        .map(|item| item["containerId"].as_str().expect("an ID").to_owned())
        .collect()
}

/// Go: `TestContainersList_Empty`
#[tokio::test]
async fn containers_list_empty() {
    let body = list(&handler(&memory().await, None), None).await;
    assert_eq!(body, serde_json::json!({"items": [], "total": 0}));
}

/// Go: `TestContainersGet_NotFound`
#[tokio::test]
async fn containers_get_not_found() {
    let answer = get(&handler(&memory().await, None), "nope").await;
    assert_eq!(answer.status, 404);
}

/// A task container carries its Swarm task's current and desired state; a container that is not
/// a task, and one whose task row is gone, carry null rather than a guess.
/// Go: `TestContainersList_TaskStates`
#[tokio::test]
async fn containers_list_task_states() {
    let db = memory().await;
    let now = now();
    seed_service(
        &db,
        UpsertService {
            service_id: "svc-1".to_owned(),
            image_ref: "nginx:1".to_owned(),
            collected_at: now.clone(),
            ..UpsertService::default()
        },
    )
    .await;
    tasks::upsert_task_rows(
        &db,
        &UpsertTask {
            task_id: "task-1".to_owned(),
            service_id: Some("svc-1".to_owned()),
            image_ref: "nginx:1".to_owned(),
            current_state: "shutdown".to_owned(),
            desired_state: "shutdown".to_owned(),
            collected_at: now.clone(),
            version: 1,
            ..UpsertTask::default()
        },
    )
    .await
    .expect("seed task");
    for (id, task_id) in [
        ("ctr-task", Some("task-1")),
        ("ctr-gone", Some("task-gone")),
        ("ctr-plain", None),
    ] {
        seed_container(
            &db,
            UpsertContainer {
                container_id: id.to_owned(),
                image_ref: "nginx:1".to_owned(),
                status: "exited".to_owned(),
                swarm_task_id: task_id.map(str::to_owned),
                collected_at: now.clone(),
                ..UpsertContainer::default()
            },
        )
        .await;
    }
    let body = list(&handler(&db, None), None).await;
    let items = body["items"].as_array().expect("items");
    assert_eq!(items.len(), 3);
    for item in items {
        let states = (item["taskState"].clone(), item["taskDesiredState"].clone());
        let want = match item["containerId"].as_str() {
            Some("ctr-task") => (Value::from("shutdown"), Value::from("shutdown")),
            Some("ctr-gone" | "ctr-plain") => (Value::Null, Value::Null),
            other => panic!("unexpected container {other:?}"),
        };
        assert_eq!(states, want, "{item}");
    }
}
