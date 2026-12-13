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

//! The workload reads (`internal/api/workloads`: `workloads_test.go` and by file below), and
//! every body of a Go run over the same rows, byte for byte.

mod bodies;
mod compose_refresh;
mod orphan_flag;
mod projection;
mod refresh_digest;
mod release;
mod remote_digest;
mod running_digests;

use std::collections::HashMap;
use std::sync::Arc;

use jiff::Timestamp;
use runhold_protocol::labels::Defaults;
use serde_json::Value;
use sqlx::SqlitePool;

use super::Handler;
use crate::api::testing::{Read, read};
use crate::db::stamp;
use crate::inventory::consumers::{Projector, SessionSource};

/// The test clock's now, which the handlers read.
pub(super) fn now() -> Timestamp {
    crate::hub::testing::test_clock().now()
}

/// The read-only handlers over `db` (`workloads.New(queries, nil, nil)`).
pub(super) fn handler(db: &SqlitePool) -> Handler {
    handler_with(db, None, None)
}

/// The handlers with a declaration authority and live sessions.
pub(super) fn handler_with(
    db: &SqlitePool,
    projector: Option<Projector>,
    presence: Option<Arc<dyn SessionSource>>,
) -> Handler {
    Handler::new(
        db.clone(),
        Defaults::default(),
        projector,
        presence,
        crate::hub::testing::test_clock(),
    )
}

/// `GET /api/workloads` with `query`, answered 200 (`listWorkloads`).
pub(super) async fn list(db: &SqlitePool, query: &str) -> Value {
    list_from(&handler(db), query).await
}

pub(super) async fn list_from(handler: &Handler, query: &str) -> Value {
    let answer = read(handler.list((!query.is_empty()).then_some(query)).await).await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    answer.json()
}

/// `GET /api/workloads/{id}` (`getWorkload`).
pub(super) async fn get(db: &SqlitePool, id: &str) -> Read {
    read(handler(db).get(id).await).await
}

/// The listed items.
pub(super) fn items(body: &Value) -> &[Value] {
    body["items"].as_array().expect("items")
}

/// The listed names, in order (`namesOf`).
pub(super) fn names(body: &Value) -> Vec<String> {
    items(body)
        .iter()
        .map(|item| item["name"].as_str().expect("a name").to_owned())
        .collect()
}

/// The listed items by name.
pub(super) fn by_name(body: &Value) -> HashMap<String, Value> {
    items(body)
        .iter()
        .map(|item| {
            (
                item["name"].as_str().expect("a name").to_owned(),
                item.clone(),
            )
        })
        .collect()
}

/// Whether `item`'s flags hold `flag`.
pub(super) fn has_flag(item: &Value, flag: &str) -> bool {
    item["flags"]
        .as_array()
        .expect("flags")
        .iter()
        .any(|value| value == flag)
}

/// `agent-1`, hostname `agent-1-host`, in `status` (`seedAgent`).
pub(super) async fn seed_agent(db: &SqlitePool, status: &str) {
    seed_named_agent(db, "agent-1", "agent-1-host", status).await;
}

/// One agent (`seedNamedAgent`).
pub(super) async fn seed_named_agent(
    db: &SqlitePool,
    agent_id: &str,
    hostname: &str,
    status: &str,
) {
    sqlx::query(
        "INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, status, \
         enrolled_at, self_identity) VALUES (?, 'h', ?, 'linux', 'amd64', '27.0.0', ?, \
         '2026-01-01T00:00:00Z', 'native')",
    )
    .bind(agent_id)
    .bind(hostname)
    .bind(status)
    .execute(db)
    .await
    .expect("seed agent");
}

/// One node (`apitest.SeedNode`).
pub(super) async fn seed_node(db: &SqlitePool, node_id: &str, hostname: &str) {
    sqlx::query(
        "INSERT INTO nodes (node_id, hostname, role, availability, status, engine_version, os, \
         arch) VALUES (?, ?, 'worker', 'active', 'ready', '27.0.0', 'linux', 'amd64')",
    )
    .bind(node_id)
    .bind(hostname)
    .execute(db)
    .await
    .expect("seed node");
}

/// A container row (`containerSeed`); empty is NULL.
#[derive(Debug, Clone, Default)]
pub(super) struct ContainerSeed<'seed> {
    pub(super) id: &'seed str,
    pub(super) name: &'seed str,
    pub(super) project: &'seed str,
    pub(super) service: &'seed str,
    pub(super) image: &'seed str,
    pub(super) status: &'seed str,
    pub(super) labels: &'seed str,
    pub(super) swarm_service_id: &'seed str,
    pub(super) swarm_task_id: &'seed str,
    pub(super) node_id: &'seed str,
    pub(super) start_error: &'seed str,
    pub(super) exit_code: Option<i64>,
    pub(super) oom_killed: bool,
    pub(super) health: &'seed str,
    pub(super) image_digest: &'seed str,
    pub(super) platform: Option<(&'seed str, &'seed str)>,
}

impl<'seed> ContainerSeed<'seed> {
    /// Reads a `state[/exit[/oom]]` instance spec (`applyInstance`).
    pub(super) fn instance(mut self, instance: &'seed str) -> Self {
        let mut parts = instance.split('/');
        self.status = parts.next().unwrap_or_default();
        self.exit_code = parts.next().map(|code| code.parse().expect("an exit code"));
        self.oom_killed = parts.next() == Some("oom");
        self
    }
}

fn null(value: &str) -> Option<&str> {
    (!value.is_empty()).then_some(value)
}

/// A container on `agent-1` (`seedContainer`).
pub(super) async fn seed_container(db: &SqlitePool, seed: &ContainerSeed<'_>) {
    seed_container_on(db, "agent-1", seed).await;
}

/// A container on `agent_id` (`seedContainerOn`).
pub(super) async fn seed_container_on(db: &SqlitePool, agent_id: &str, seed: &ContainerSeed<'_>) {
    sqlx::query(
        "INSERT INTO containers (container_id, agent_id, node_id, name, image_ref, status, \
         labels, compose_project, compose_service, swarm_service_id, swarm_task_id, error, \
         exit_code, oom_killed, health_status, image_digest, platform_os, platform_arch, \
         collected_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(seed.id)
    .bind(agent_id)
    .bind(null(seed.node_id))
    .bind(seed.name)
    .bind(seed.image)
    .bind(seed.status)
    .bind(null(seed.labels))
    .bind(null(seed.project))
    .bind(null(seed.service))
    .bind(null(seed.swarm_service_id))
    .bind(null(seed.swarm_task_id))
    .bind(null(seed.start_error))
    .bind(seed.exit_code)
    .bind(i64::from(seed.oom_killed))
    .bind(null(seed.health))
    .bind(null(seed.image_digest))
    .bind(seed.platform.map(|(os, _)| os))
    .bind(seed.platform.map(|(_, arch)| arch))
    .bind(stamp::rfc3339(now()))
    .execute(db)
    .await
    .unwrap_or_else(|error| panic!("seed container {}: {error}", seed.id));
}

/// A service row reported by `agent-1` (`serviceSeed`).
#[derive(Debug, Clone, Default)]
pub(super) struct ServiceSeed<'seed> {
    pub(super) id: &'seed str,
    pub(super) name: &'seed str,
    pub(super) mode: &'seed str,
    pub(super) image: &'seed str,
    pub(super) desired: i64,
    pub(super) running: i64,
    pub(super) labels: &'seed str,
    pub(super) rollout: &'seed str,
    pub(super) stack: &'seed str,
    pub(super) created: &'seed str,
    /// The spec's digest, the one the update state compares.
    pub(super) digest: &'seed str,
}

/// `seedService`.
pub(super) async fn seed_service(db: &SqlitePool, seed: &ServiceSeed<'_>) {
    sqlx::query(
        "INSERT INTO services (service_id, agent_id, name, mode, replicas_desired, \
         replicas_running, image_ref, labels, update_state, stack, created_at, collected_at, \
         image_digest) VALUES (?, 'agent-1', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(seed.id)
    .bind(seed.name)
    .bind(if seed.mode.is_empty() {
        "replicated"
    } else {
        seed.mode
    })
    .bind(seed.desired)
    .bind(seed.running)
    .bind(seed.image)
    .bind(null(seed.labels))
    .bind(null(seed.rollout))
    .bind(null(seed.stack))
    .bind(null(seed.created))
    .bind(stamp::rfc3339(now()))
    .bind(null(seed.digest))
    .execute(db)
    .await
    .unwrap_or_else(|error| panic!("seed service {}: {error}", seed.id));
}

/// A task row reported by `agent-1`, the manager (`taskSeed`).
#[derive(Debug, Clone, Default)]
pub(super) struct TaskSeed<'seed> {
    pub(super) id: &'seed str,
    pub(super) service_id: &'seed str,
    pub(super) node_id: &'seed str,
    pub(super) image: &'seed str,
    pub(super) current: &'seed str,
    pub(super) desired: &'seed str,
    pub(super) container: &'seed str,
    pub(super) slot: Option<i64>,
    pub(super) created_at: Option<Timestamp>,
    pub(super) finished_at: Option<Timestamp>,
    /// The digest the task's image resolved to.
    pub(super) digest: &'seed str,
}

/// `seedTask`.
pub(super) async fn seed_task(db: &SqlitePool, seed: &TaskSeed<'_>) {
    sqlx::query(
        "INSERT INTO tasks (task_id, service_id, node_id, agent_id, image_ref, current_state, \
         desired_state, container_id, collected_at, slot, created_at, finished_at, image_digest) \
         VALUES (?, ?, ?, 'agent-1', ?, ?, ?, ?, ?, ?, ?, ?, ?)",
    )
    .bind(seed.id)
    .bind(seed.service_id)
    .bind(null(seed.node_id))
    .bind(seed.image)
    .bind(seed.current)
    .bind(seed.desired)
    .bind(null(seed.container))
    .bind(stamp::rfc3339(now()))
    .bind(seed.slot)
    .bind(seed.created_at.map(stamp::rfc3339))
    .bind(seed.finished_at.map(stamp::rfc3339))
    .bind(null(seed.digest))
    .execute(db)
    .await
    .unwrap_or_else(|error| panic!("seed task {}: {error}", seed.id));
}
