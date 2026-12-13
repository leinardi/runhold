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

//! The per-session guards that skip an unchanged heartbeat-borne write
//! (`heartbeat_guard_internal_test.go`): the heartbeat handler driven directly on one installed
//! session, against a real database whose writes triggers count and can be made to fail.

use std::collections::BTreeMap;
use std::sync::Arc;
use std::sync::atomic::{AtomicU64, Ordering};

use jiff::Timestamp;
use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::{
    AGENT_REPORT_VERSION, AgentReport, COMPOSE_CAPABILITY_VERSION, ComposeCapability,
    ComposeProjectCapability, DiskTelemetry, Envelope, HeartbeatPayload, MessageType,
};
use sqlx::SqlitePool;

use super::super::super::session::Session;
use super::super::super::testing::{Gauges, RAW_TOKEN, enroll, envelope, test_clock, token_digest};
use super::super::super::{Hub, PingConfig};
use crate::db::repo::agent_node_bindings::{self, ApplyBinding, STATE_SWARM_NODE};
use crate::db::testing::memory;
use crate::metrics::Recorder;

/// The three heartbeat-borne writes the guards exist to skip.
const CAPABILITY: &str = "capability";
const TELEMETRY: &str = "telemetry";
const BINDING: &str = "binding";
const TARGETS: [&str; 3] = [CAPABILITY, TELEMETRY, BINDING];

/// Counts writes with triggers rather than inferring them from stored times, which have
/// one-second resolution (`writeCounterSchema`). The capability trigger is limited to its own
/// columns, so the `last_seen_at` update of every heartbeat is not counted; `fail_writes` makes
/// one of the three fail.
const WRITE_COUNTER_SCHEMA: [&str; 11] = [
    "CREATE TABLE write_counts (target TEXT PRIMARY KEY, n INTEGER NOT NULL)",
    "INSERT INTO write_counts (target, n) VALUES ('capability', 0), ('telemetry', 0), ('binding', 0)",
    "CREATE TABLE fail_writes (target TEXT PRIMARY KEY)",
    "CREATE TRIGGER count_capability AFTER UPDATE OF compose_capability, compose_capability_session ON agents
     BEGIN UPDATE write_counts SET n = n + 1 WHERE target = 'capability'; END",
    "CREATE TRIGGER fail_capability BEFORE UPDATE OF compose_capability, compose_capability_session ON agents
     WHEN EXISTS (SELECT 1 FROM fail_writes WHERE target = 'capability')
     BEGIN SELECT RAISE(ABORT, 'forced capability failure'); END",
    "CREATE TRIGGER count_telemetry_insert AFTER INSERT ON agent_telemetry
     BEGIN UPDATE write_counts SET n = n + 1 WHERE target = 'telemetry'; END",
    "CREATE TRIGGER count_telemetry_update AFTER UPDATE ON agent_telemetry
     BEGIN UPDATE write_counts SET n = n + 1 WHERE target = 'telemetry'; END",
    "CREATE TRIGGER fail_telemetry BEFORE INSERT ON agent_telemetry
     WHEN EXISTS (SELECT 1 FROM fail_writes WHERE target = 'telemetry')
     BEGIN SELECT RAISE(ABORT, 'forced telemetry failure'); END",
    "CREATE TRIGGER count_binding_insert AFTER INSERT ON agent_node_bindings
     BEGIN UPDATE write_counts SET n = n + 1 WHERE target = 'binding'; END",
    "CREATE TRIGGER count_binding_update AFTER UPDATE ON agent_node_bindings
     BEGIN UPDATE write_counts SET n = n + 1 WHERE target = 'binding'; END",
    "CREATE TRIGGER fail_binding BEFORE INSERT ON agent_node_bindings
     WHEN EXISTS (SELECT 1 FROM fail_writes WHERE target = 'binding')
     BEGIN SELECT RAISE(ABORT, 'forced binding failure'); END",
];

const GUARD_AGENT_ID: &str = "agent-guarded";

static SESSIONS: AtomicU64 = AtomicU64::new(0);

/// The heartbeat handler on one installed session, against a counted database (`guardFixture`).
struct GuardFixture {
    db: SqlitePool,
    hub: Hub,
    session: Arc<Session>,
}

impl GuardFixture {
    async fn new() -> Self {
        let db = memory().await;
        for statement in WRITE_COUNTER_SCHEMA {
            sqlx::query(statement)
                .execute(&db)
                .await
                .unwrap_or_else(|error| panic!("install write counter: {error}\n{statement}"));
        }
        let hub = Hub::new(
            db.clone(),
            None,
            test_clock(),
            Arc::new(Gauges::default()) as Arc<dyn Recorder>,
            PingConfig::default(),
        );
        enroll(&db, GUARD_AGENT_ID, "agent-guarded-host").await;
        let session = Self::install(&hub);
        Self { db, hub, session }
    }

    /// A fresh session installed as the agent's live one, as a new connection makes.
    fn install(hub: &Hub) -> Arc<Session> {
        let id = SESSIONS.fetch_add(1, Ordering::SeqCst);
        let (session, _receive) = Session::new(
            GUARD_AGENT_ID.to_owned(),
            format!("session-{id}"),
            token_digest(RAW_TOKEN),
        );
        hub.install_session_for_test(&session);
        session
    }

    /// Replaces the agent's session with a fresh one (`reconnect`).
    fn reconnect(&mut self) {
        self.session = Self::install(&self.hub);
    }

    async fn heartbeat(&self, payload: &HeartbeatPayload) {
        let message: Envelope = envelope(MessageType::Heartbeat, "", payload);
        self.hub
            .handle_heartbeat(&self.session, &message)
            .await
            .expect("handle heartbeat");
    }

    /// Reads the three counters and resets them, so each assertion covers only the heartbeats
    /// since the previous one (`counts`).
    async fn counts(&self) -> BTreeMap<String, i64> {
        let rows: Vec<(String, i64)> = sqlx::query_as("SELECT target, n FROM write_counts")
            .fetch_all(&self.db)
            .await
            .expect("read write counts");
        sqlx::query("UPDATE write_counts SET n = 0")
            .execute(&self.db)
            .await
            .expect("reset write counts");
        rows.into_iter().collect()
    }

    async fn expect(&self, what: &str, capability: i64, telemetry: i64, binding: i64) {
        let got = self.counts().await;
        let want = BTreeMap::from([
            (CAPABILITY.to_owned(), capability),
            (TELEMETRY.to_owned(), telemetry),
            (BINDING.to_owned(), binding),
        ]);
        assert_eq!(got, want, "{what}");
    }

    async fn fail_writes(&self, target: &str, fail: bool) {
        let statement = if fail {
            "INSERT INTO fail_writes (target) VALUES (?)"
        } else {
            "DELETE FROM fail_writes WHERE target = ?"
        };
        sqlx::query(statement)
            .bind(target)
            .execute(&self.db)
            .await
            .expect("set fail_writes");
    }
}

/// A fixed sample time: the guard compares whole rows, so a test changing the reading keeps the
/// time still (`guardSampleAt`).
fn guard_sample_at() -> GoTime {
    GoTime::utc(
        "2026-09-01T12:00:00Z"
            .parse::<Timestamp>()
            .expect("a timestamp"),
    )
}

fn steady_heartbeat(node_id: &str, cli_version: &str, used_bytes: i64) -> HeartbeatPayload {
    HeartbeatPayload {
        docker_available: true,
        report: AgentReport {
            version: AGENT_REPORT_VERSION,
            self_node_id: node_id.to_owned(),
            self_identity: None,
            compose: Some(ComposeCapability {
                version: COMPOSE_CAPABILITY_VERSION,
                cli_version: cli_version.to_owned(),
                projects: vec![ComposeProjectCapability {
                    project_name: "media".to_owned(),
                    refresh_eligible: true,
                    ..ComposeProjectCapability::default()
                }],
                capability_complete: true,
                credentials_complete: true,
                ..ComposeCapability::default()
            }),
            disk: Some(DiskTelemetry {
                available: true,
                docker_root_dir: "/var/lib/docker".to_owned(),
                total_bytes: 1000,
                used_bytes,
                reclaimable: None,
                collected_at: guard_sample_at(),
            }),
        },
        ..HeartbeatPayload::default()
    }
}

/// An idle agent's steady state writes each fact once per session, then nothing.
/// Go: `TestHeartbeatGuards_IdenticalHeartbeatsWriteOnce`
#[tokio::test]
async fn heartbeat_guards_identical_heartbeats_write_once() {
    let fixture = GuardFixture::new().await;
    fixture
        .heartbeat(&steady_heartbeat("node-1", "2.40.0", 400))
        .await;
    fixture
        .heartbeat(&steady_heartbeat("node-1", "2.40.0", 400))
        .await;
    fixture.expect("two identical heartbeats", 1, 1, 1).await;
    fixture
        .heartbeat(&steady_heartbeat("node-1", "2.40.0", 400))
        .await;
    fixture.expect("a third identical heartbeat", 0, 0, 0).await;
}

/// Each fact is written again the moment it differs; telemetry compares the whole row.
/// Go: `TestHeartbeatGuards_ChangesAreWritten`
#[tokio::test]
async fn heartbeat_guards_changes_are_written() {
    let fixture = GuardFixture::new().await;
    fixture
        .heartbeat(&steady_heartbeat("node-1", "2.40.0", 400))
        .await;
    fixture.expect("first heartbeat", 1, 1, 1).await;
    fixture
        .heartbeat(&steady_heartbeat("node-1", "2.41.0", 400))
        .await;
    fixture.expect("changed capability", 1, 0, 0).await;
    fixture
        .heartbeat(&steady_heartbeat("node-2", "2.41.0", 400))
        .await;
    fixture.expect("changed node ID", 0, 0, 1).await;
    fixture
        .heartbeat(&steady_heartbeat("node-2", "2.41.0", 450))
        .await;
    fixture
        .expect("same collected_at, different totals", 0, 1, 0)
        .await;
}

/// A refused claim is retried on every heartbeat, and a claim applied before it is written back.
/// Go: `TestHeartbeatGuards_RefusedClaimIsRetried`
#[tokio::test]
async fn heartbeat_guards_refused_claim_is_retried() {
    let fixture = GuardFixture::new().await;
    // Another agent, not offline since any cutoff, already holds node-2.
    enroll(&fixture.db, "agent-incumbent", "agent-incumbent-host").await;
    let observed_at = crate::db::stamp::rfc3339(fixture.hub.clock().now());
    agent_node_bindings::apply_agent_node_binding(
        &fixture.db,
        &ApplyBinding {
            agent_id: "agent-incumbent",
            state: STATE_SWARM_NODE,
            node_id: "node-2",
            session_id: "incumbent-session",
            observed_at: &observed_at,
            offline_handoff_cutoff: None,
        },
    )
    .await
    .expect("bind incumbent");
    fixture.counts().await;

    fixture
        .heartbeat(&steady_heartbeat("node-1", "2.40.0", 400))
        .await;
    fixture.expect("node-1 applied", 1, 1, 1).await;
    fixture
        .heartbeat(&steady_heartbeat("node-2", "2.40.0", 400))
        .await;
    fixture
        .heartbeat(&steady_heartbeat("node-2", "2.40.0", 400))
        .await;
    fixture.expect("node-2 refused twice", 0, 0, 2).await;
    fixture
        .heartbeat(&steady_heartbeat("node-1", "2.40.0", 400))
        .await;
    fixture
        .expect("node-1 again after the refusal", 0, 0, 1)
        .await;

    let binding = agent_node_bindings::get_agent_node_binding(&fixture.db, GUARD_AGENT_ID)
        .await
        .expect("get binding")
        .expect("a binding");
    assert_eq!(
        (binding.state.as_str(), binding.node_id.as_deref()),
        (STATE_SWARM_NODE, Some("node-1")),
        "want swarm_node/node-1 written back"
    );
}

/// A new session writes every fact once even when nothing changed.
/// Go: `TestHeartbeatGuards_ReconnectWritesAll`
#[tokio::test]
async fn heartbeat_guards_reconnect_writes_all() {
    let mut fixture = GuardFixture::new().await;
    fixture
        .heartbeat(&steady_heartbeat("node-1", "2.40.0", 400))
        .await;
    fixture.counts().await;
    fixture.reconnect();
    fixture
        .heartbeat(&steady_heartbeat("node-1", "2.40.0", 400))
        .await;
    fixture
        .heartbeat(&steady_heartbeat("node-1", "2.40.0", 400))
        .await;
    fixture
        .expect("identical heartbeats on a new session", 1, 1, 1)
        .await;
}

/// A guard is set only after its write succeeded, so a failed one is retried; each Go subtest
/// is one iteration.
/// Go: `TestHeartbeatGuards_FailedWriteLeavesGuardUnset`
#[tokio::test]
async fn heartbeat_guards_failed_write_leaves_guard_unset() {
    for target in TARGETS {
        let fixture = GuardFixture::new().await;
        fixture.fail_writes(target, true).await;
        fixture
            .heartbeat(&steady_heartbeat("node-1", "2.40.0", 400))
            .await;
        fixture.counts().await;
        fixture.fail_writes(target, false).await;
        fixture
            .heartbeat(&steady_heartbeat("node-1", "2.40.0", 400))
            .await;

        let got = fixture.counts().await;
        for other in TARGETS {
            let want = i64::from(other == target);
            assert_eq!(
                got[other], want,
                "{target} failed first: {other} writes on the retry"
            );
        }
    }
}

/// A preserved unknown claim clears the guard like a refusal, so the next claim is written.
/// Go: `TestHeartbeatGuards_PreservedClaimClearsGuard`
#[tokio::test]
async fn heartbeat_guards_preserved_claim_clears_guard() {
    let fixture = GuardFixture::new().await;
    fixture
        .heartbeat(&steady_heartbeat("node-1", "2.40.0", 400))
        .await;
    fixture.counts().await;

    let mut unreachable = steady_heartbeat("node-1", "2.40.0", 400);
    unreachable.docker_available = false;
    fixture.heartbeat(&unreachable).await;
    fixture.expect("unknown claim preserved", 0, 0, 0).await;
    fixture
        .heartbeat(&steady_heartbeat("node-1", "2.40.0", 400))
        .await;
    fixture
        .expect("node-1 after the preserved claim", 0, 0, 1)
        .await;
}
