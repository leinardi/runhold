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

//! The node reads (`internal/api/nodes/handler_test.go`: the telemetry and count tests), and
//! every body of a Go run over the same rows, byte for byte.

mod inspect;
mod prune;

use std::sync::Arc;
use std::time::Duration;

use clock::Clock;
use serde_json::Value;
use sqlx::SqlitePool;

use super::Handler;
use crate::api::testing::{assert_go_body, go_bodies, read, seed};
use crate::db::repo::agent_node_bindings::{self, ApplyBinding};
use crate::db::repo::agent_telemetry::{self, AgentTelemetry};
use crate::db::stamp;
use crate::db::testing::memory;

const TEST_AGENT_ID: &str = "33333333-3333-4333-8333-333333333333";
const TEST_NODE_ID: &str = "node-telemetry";

/// `telemetry.disk.stale_after`'s default (`testStaleAfter`).
const TEST_STALE_AFTER: Duration = Duration::from_mins(30);

const GIB: i64 = 1024 * 1024 * 1024;

fn clock() -> Arc<dyn Clock> {
    crate::hub::testing::test_clock()
}

fn handler(db: &SqlitePool) -> Handler {
    Handler::new(
        db.clone(),
        crate::api::testing::dispatcher(db, crate::api::testing::idle_hub(db)),
        TEST_STALE_AFTER,
        clock(),
    )
}

/// An agent bound to a node, which is what makes a host reading reachable from the node at all
/// (`seedBoundNode`); returns the stamp it used as now.
async fn seed_bound_node(db: &SqlitePool) -> String {
    let now = stamp::rfc3339(clock().now());
    crate::hub::testing::enroll(db, TEST_AGENT_ID, "worker-1").await;
    sqlx::query(
        "INSERT INTO nodes (node_id, hostname, role, availability, status, engine_version, os, \
         arch, collected_at) VALUES (?, 'worker-1.local', '', '', '', '', '', '', ?)",
    )
    .bind(TEST_NODE_ID)
    .bind(&now)
    .execute(db)
    .await
    .expect("seed node");
    agent_node_bindings::apply_agent_node_binding(
        db,
        &ApplyBinding {
            agent_id: TEST_AGENT_ID,
            state: "swarm_node",
            node_id: TEST_NODE_ID,
            session_id: "session-1",
            observed_at: &now,
            offline_handoff_cutoff: None,
        },
    )
    .await
    .expect("bind agent to node");
    now
}

async fn upsert_telemetry(db: &SqlitePool, reading: AgentTelemetry) {
    agent_telemetry::upsert_agent_telemetry(db, &reading)
        .await
        .expect("upsert telemetry");
}

fn reading(collected_at: &str) -> AgentTelemetry {
    AgentTelemetry {
        agent_id: TEST_AGENT_ID.to_owned(),
        docker_root_dir: "/var/lib/docker".to_owned(),
        collected_at: collected_at.to_owned(),
        ..AgentTelemetry::default()
    }
}

/// `GET /api/nodes`, answered 200.
async fn list_nodes(handler: &Handler) -> Vec<Value> {
    let answer = read(handler.list().await).await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    answer.json().as_array().expect("an array").clone()
}

/// `GET /api/nodes/{TEST_NODE_ID}`, answered 200.
async fn get_node(handler: &Handler) -> Value {
    let answer = read(handler.get(TEST_NODE_ID).await).await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    answer.json()
}

/// A reading the agent could take reports a percentage against its own total; the list and the
/// detail read it through different queries and agree.
/// Go: `TestNodeTelemetryReported`
#[tokio::test]
async fn node_telemetry_reported() {
    let db = memory().await;
    let now = seed_bound_node(&db).await;
    upsert_telemetry(
        &db,
        AgentTelemetry {
            disk_available: true,
            disk_total_bytes: Some(100 * GIB),
            disk_used_bytes: Some(40 * GIB),
            reclaimable_bytes: Some(4 * GIB),
            ..reading(&now)
        },
    )
    .await;
    let handler = handler(&db);
    let listed = list_nodes(&handler).await;
    for (name, node) in [("list", &listed[0]), ("get", &get_node(&handler).await)] {
        let telemetry = &node["telemetry"];
        assert_eq!(telemetry["diskUsedPercent"].as_f64(), Some(40.0), "{name}");
        assert_eq!(
            telemetry["diskTotalBytes"].as_i64(),
            Some(100 * GIB),
            "{name}"
        );
        assert_eq!(
            telemetry["reclaimableBytes"].as_i64(),
            Some(4 * GIB),
            "{name}"
        );
        assert_eq!(
            telemetry["collectedAt"].as_str(),
            Some(now.as_str()),
            "{name}"
        );
    }
}

/// A reading the agent could not take reports no bytes at all: null says nobody measured.
/// Go: `TestNodeTelemetryUnavailableIsNull`
#[tokio::test]
async fn node_telemetry_unavailable_is_null() {
    let db = memory().await;
    let now = seed_bound_node(&db).await;
    upsert_telemetry(&db, reading(&now)).await;
    let node = get_node(&handler(&db)).await;
    let telemetry = node["telemetry"]
        .as_object()
        .expect("a reading is reported");
    assert_eq!(telemetry["diskUsedPercent"], Value::Null);
    assert_eq!(telemetry["diskTotalBytes"], Value::Null);
    assert_eq!(telemetry["collectedAt"].as_str(), Some(now.as_str()));
}

/// A zero total is a division, not a full disk.
/// Go: `TestNodeTelemetryZeroTotalIsNull`
#[tokio::test]
async fn node_telemetry_zero_total_is_null() {
    let db = memory().await;
    let now = seed_bound_node(&db).await;
    upsert_telemetry(
        &db,
        AgentTelemetry {
            disk_available: true,
            disk_total_bytes: Some(0),
            disk_used_bytes: Some(0),
            ..reading(&now)
        },
    )
    .await;
    let node = get_node(&handler(&db)).await;
    assert_eq!(node["telemetry"]["diskUsedPercent"], Value::Null);
}

/// An agent that never reported a reading is a different fact from a reading that failed.
/// Go: `TestNodeTelemetryAbsentWhenNeverReported`
#[tokio::test]
async fn node_telemetry_absent_when_never_reported() {
    let db = memory().await;
    seed_bound_node(&db).await;
    let node = get_node(&handler(&db)).await;
    assert!(node.get("telemetry").is_none(), "{node}");
}

/// Two nodes, the tasks and containers of one (`seedCountedNode`).
async fn seed_counted_node(db: &SqlitePool) {
    let now = stamp::rfc3339(clock().now());
    for node in [TEST_NODE_ID, "node-empty"] {
        sqlx::query(
            "INSERT INTO nodes (node_id, hostname, role, availability, status, engine_version, \
             os, arch, collected_at) VALUES (?, '', '', '', '', '', '', '', ?)",
        )
        .bind(node)
        .bind(&now)
        .execute(db)
        .await
        .expect("seed node");
    }
    for service in ["svc-a", "svc-b"] {
        sqlx::query(
            "INSERT INTO services (service_id, name, mode, image_ref, collected_at) \
             VALUES (?, ?, 'replicated', '', ?)",
        )
        .bind(service)
        .bind(service)
        .bind(&now)
        .execute(db)
        .await
        .expect("seed service");
    }
    // Two tasks of svc-a count once; a retained shutdown task of svc-b does not count at all.
    for (task, service, desired) in [
        ("t1", "svc-a", "running"),
        ("t2", "svc-a", "running"),
        ("t3", "svc-b", "shutdown"),
    ] {
        sqlx::query(
            "INSERT INTO tasks (task_id, service_id, node_id, image_ref, current_state, \
             desired_state, collected_at) VALUES (?, ?, ?, 'nginx:1', 'running', ?, ?)",
        )
        .bind(task)
        .bind(service)
        .bind(TEST_NODE_ID)
        .bind(desired)
        .bind(&now)
        .execute(db)
        .await
        .expect("seed task");
    }
    for container in ["c1", "c2", "c3"] {
        sqlx::query(
            "INSERT INTO containers (container_id, node_id, name, image_ref, status, \
             collected_at) VALUES (?, ?, '', '', '', '')",
        )
        .bind(container)
        .bind(TEST_NODE_ID)
        .execute(db)
        .await
        .expect("seed container");
    }
}

/// Each listed node's counts, by node ID (`listCounts`).
async fn list_counts(handler: &Handler) -> std::collections::HashMap<String, (Value, Value)> {
    list_nodes(handler)
        .await
        .into_iter()
        .map(|node| {
            let id = node["nodeId"].as_str().expect("a node ID").to_owned();
            (
                id,
                (node["serviceCount"].clone(), node["containerCount"].clone()),
            )
        })
        .collect()
}

/// Distinct services with a task Swarm wants running count; an empty node counts zero, not null.
/// Go: `TestNodeCounts`
#[tokio::test]
async fn node_counts() {
    let db = memory().await;
    seed_counted_node(&db).await;
    let counts = list_counts(&handler(&db)).await;
    assert_eq!(counts[TEST_NODE_ID], (Value::from(1), Value::from(3)));
    assert_eq!(counts["node-empty"], (Value::from(0), Value::from(0)));
}

/// A count that could not be read is null, never zero, and does not take the other with it.
/// Go: `TestNodeCountsUnreadableAreNull`
#[tokio::test]
async fn node_counts_unreadable_are_null() {
    let db = memory().await;
    seed_counted_node(&db).await;
    sqlx::query("DROP TABLE tasks")
        .execute(&db)
        .await
        .expect("drop tasks");
    let counts = list_counts(&handler(&db)).await;
    assert_eq!(counts[TEST_NODE_ID], (Value::Null, Value::from(3)));
}

/// A reading older than the window is omitted from the list and the detail.
/// Go: `TestNodeTelemetryStaleIsOmitted`
#[tokio::test]
async fn node_telemetry_stale_is_omitted() {
    let db = memory().await;
    seed_bound_node(&db).await;
    let window = jiff::SignedDuration::try_from(TEST_STALE_AFTER).expect("a window");
    let old = clock()
        .now()
        .checked_sub(window + jiff::SignedDuration::from_mins(1))
        .expect("a stamp");
    upsert_telemetry(
        &db,
        AgentTelemetry {
            disk_available: true,
            disk_total_bytes: Some(100),
            disk_used_bytes: Some(99),
            reclaimable_bytes: Some(1),
            ..reading(&stamp::rfc3339(old))
        },
    )
    .await;
    let handler = handler(&db);
    let listed = list_nodes(&handler).await;
    for (name, node) in [("list", &listed[0]), ("get", &get_node(&handler).await)] {
        assert!(node.get("telemetry").is_none(), "{name}: {node}");
    }
}

/// The rows the Go run was made over (`target/portgen-phase8/nodes_zz_portgen_test.go`).
const NODE_SEED: &[&str] = &[
    r"INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, status, enrolled_at) VALUES
     ('agent-1', 'h', 'alpha', 'linux', 'amd64', '27.0.0', 'online', '2026-11-01T00:00:00Z'),
     ('agent-2', 'h', 'gamma', 'linux', 'arm64', '27.0.0', 'degraded', '2026-11-02T00:00:00Z'),
     ('agent-3', 'h', 'epsilon', 'linux', 'amd64', '27.0.0', 'offline', '2026-11-03T00:00:00Z')",
    r#"INSERT INTO nodes (node_id, agent_id, hostname, role, availability, status, manager_status,
       engine_version, os, arch, addr, labels, cpu_count, mem_bytes, last_seen_at, collected_at) VALUES
     ('node-a', 'agent-1', 'alpha', 'manager', 'active', 'ready', 'leader', '27.0.0', 'linux',
      'x86_64', '10.0.0.1', '{ "zone" : "eu<1>&", "tier":"aé" , "n": [1, 2.50] }', 8,
      17179869184, '2026-11-18T09:59:00Z', '2026-11-18T09:59:00Z'),
     ('node-b', NULL, 'beta', 'worker', 'drain', 'down', NULL, '', '', '', NULL, NULL, NULL, NULL,
      NULL, ''),
     ('node-c', 'agent-2', 'gamma', 'worker', 'active', 'ready', 'reachable', '26.1.4', 'linux',
      'aarch64', '10.0.0.3', '{}', 4, 8589934592, '2026-11-18T09:58:30.5Z', '2026-11-18T09:58:30Z'),
     ('node-d', 'agent-9', 'delta', 'worker', 'active', 'unknown', NULL, '27.0.0', 'linux', 'x86_64',
      NULL, NULL, 0, 0, NULL, ''),
     ('node-e', 'agent-3', 'epsilon', 'worker', 'pause', 'ready', NULL, '27.0.0', 'linux', 'x86_64',
      '10.0.0.5', '{"a":" "}', 2, 1024, '2026-11-18T08:00:00Z', '2026-11-18T08:00:00Z')"#,
    r"INSERT INTO agent_telemetry (agent_id, disk_available, docker_root_dir, disk_total_bytes,
       disk_used_bytes, reclaimable_bytes, collected_at) VALUES
     ('agent-1', 1, '/var/lib/docker', 3, 1, 4096, '2026-11-18T09:50:00Z'),
     ('agent-2', 0, '/var/lib/docker', NULL, NULL, NULL, '2026-11-18T09:55:00Z'),
     ('agent-3', 1, '/var/lib/docker', 100, 99, 1, '2026-11-18T09:00:00Z')",
    r"INSERT INTO services (service_id, name, mode, image_ref, collected_at) VALUES
     ('svc-1', 'web', 'replicated', 'nginx:1', '2026-11-18T09:59:00Z'),
     ('svc-2', 'db', 'replicated', 'postgres:16', '2026-11-18T09:59:00Z')",
    r"INSERT INTO tasks (task_id, service_id, node_id, image_ref, current_state, desired_state,
       collected_at) VALUES
     ('t1', 'svc-1', 'node-a', 'nginx:1', 'running', 'running', '2026-11-18T09:59:00Z'),
     ('t2', 'svc-1', 'node-a', 'nginx:1', 'running', 'running', '2026-11-18T09:59:00Z'),
     ('t3', 'svc-2', 'node-a', 'postgres:16', 'running', 'shutdown', '2026-11-18T09:59:00Z'),
     ('t4', 'svc-2', 'node-c', 'postgres:16', 'running', 'running', '2026-11-18T09:59:00Z')",
    r"INSERT INTO containers (container_id, node_id, name, image_ref, status, collected_at) VALUES
     ('c1', 'node-a', 'one', 'nginx:1', 'running', '2026-11-18T09:59:00Z'),
     ('c2', 'node-a', 'two', 'nginx:1', 'running', '2026-11-18T09:59:00Z'),
     ('c3', 'node-c', 'three', 'postgres:16', 'running', '2026-11-18T09:59:00Z')",
];

/// Every list and detail body is what Go wrote over the same rows, byte for byte: field order,
/// nulls, the absent reading, the counts, the float, the stored labels compacted with Go's
/// escapes, and the 404.
#[tokio::test]
async fn node_bodies_are_gos() {
    let db = memory().await;
    seed(&db, NODE_SEED).await;
    let handler = handler(&db);
    let want = go_bodies(include_str!("../testdata/nodes_go_bodies.jsonl"));
    assert_eq!(want.len(), 7);
    for row in &want {
        let answer = match row.path.strip_prefix("/api/nodes/") {
            Some(node_id) => handler.get(node_id).await,
            None => handler.list().await,
        };
        assert_go_body(&read(answer).await, row);
    }
}

/// Stored labels that do not parse fail the encoding after the status, as Go's: 200 with no
/// body.
#[tokio::test]
async fn a_node_whose_labels_do_not_parse_answers_200_without_a_body() {
    let db = memory().await;
    seed(
        &db,
        &[r#"INSERT INTO nodes (node_id, hostname, role,
      availability, status, engine_version, os, arch, labels) VALUES ('node-x', 'x', 'worker',
      'active', 'ready', '', '', '', '{"a": 1,}')"#],
    )
    .await;
    let handler = handler(&db);
    for row in &go_bodies(include_str!("../testdata/nodes_go_bad_labels.jsonl")) {
        let answer = match row.path.strip_prefix("/api/nodes/") {
            Some(node_id) => handler.get(node_id).await,
            None => handler.list().await,
        };
        assert_go_body(&read(answer).await, row);
    }
}
