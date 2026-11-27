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
//! The resource reads' shared fixture: the rows a Go run answered over
//! (`target/portgen-phase-m5-3/resources_zz_portgen_test.go.txt`) and the read cases every
//! removable kind shares (`resourceremovetest`'s `ListEmpty`, `ListResponse_NoValueField` and
//! `Get_NotFound`).

use std::sync::Arc;
use std::time::Duration;

use sqlx::SqlitePool;

use super::{GoBody, Read, go_bodies};
use crate::db::stamp;
use crate::db::testing::memory;
use crate::hub::testing::test_clock;
use crate::inventory::consumers::testing::FakeSessions;
use crate::inventory::consumers::{Projector, SessionSource};

/// The Go run's rows; `NOW` is the run's own clock, so the coverage is current.
const RESOURCE_SEED: &[&str] = &[
    r"INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, status, enrolled_at) VALUES
 ('agent-1', 'h', 'alpha', 'linux', 'amd64', '27.0.0', 'online', '2026-11-01T00:00:00Z'),
 ('agent-2', 'h', 'gamma', 'linux', 'arm64', '27.0.0', 'offline', '2026-11-02T00:00:00Z')",
    r"INSERT INTO inventory_coverage (agent_id, kind, session_id, generation, complete, collected_at) VALUES
 ('agent-1', 'container', 'session-agent-1', 1, 1, 'NOW'),
 ('agent-1', 'network', 'session-agent-1', 1, 1, 'NOW'),
 ('agent-1', 'volume', 'session-agent-1', 1, 1, 'NOW'),
 ('agent-1', 'service', 'session-agent-1', 1, 1, 'NOW'),
 ('agent-1', 'config', 'session-agent-1', 1, 1, 'NOW'),
 ('agent-1', 'secret', 'session-agent-1', 1, 1, 'NOW')",
    r#"INSERT INTO networks (network_id, agent_id, name, driver, scope, ipam_json, labels, internal,
   attachable, ingress, collected_at) VALUES
 ('net-a', 'agent-1', 'app_backend', 'overlay', 'swarm', '{"Driver": "default", "Config": [ {"Subnet": "10.0.1.0/24"} ]}',
  '{"team":"<ops> & co"}', 0, 1, 0, '2026-11-18T09:59:00Z'),
 ('net-local', 'agent-1', 'web_default', 'bridge', 'local', NULL, '{}', 0, 0, 0, '2026-11-18T09:59:00Z'),
 ('net-gw', 'agent-1', 'docker_gwbridge', 'bridge', 'local', NULL, NULL, 0, 0, 0, '2026-11-18T09:59:00Z'),
 ('net-ingress', 'agent-1', 'ingress', 'overlay', 'swarm', NULL, NULL, 0, 0, 1, '2026-11-18T09:59:00Z'),
 ('net-plugin', 'agent-1', 'weave0', 'weaveworks/net-plugin', 'local', NULL, NULL, 1, 0, 0, '2026-11-18T09:59:00Z'),
 ('net-b', 'agent-2', 'gamma_default', 'bridge', 'local', NULL, NULL, 0, 0, 0, '2026-11-18T09:59:00Z'),
 ('net-null', NULL, 'orphan', 'overlay', 'swarm', NULL, NULL, 0, 0, 0, '2026-11-18T09:59:00Z')"#,
    r#"INSERT INTO volumes (volume_name, agent_id, driver, scope, mountpoint, labels, options, collected_at,
   first_seen_at, last_seen_used_at) VALUES
 ('vol-used', 'agent-1', 'local', 'local', '/var/lib/docker/volumes/vol-used/_data', '{"app":"db"}',
  '{"o":"username=u,password=secret"}', '2026-11-18T09:59:00Z', '2026-01-01T00:00:00Z', '2026-11-18T09:00:00Z'),
 ('vol-idle', 'agent-1', 'local', 'local', NULL, NULL, NULL, '2026-11-18T09:59:00Z', '2026-01-01T00:00:00Z', NULL),
 ('vol-protected', 'agent-1', 'local', 'local', NULL, '{"runhold.prune.protect":"true"}', NULL,
  '2026-11-18T09:59:00Z', '2026-01-01T00:00:00Z', NULL),
 ('vol-plugin', 'agent-1', 'rexray/ebs', 'global', NULL, NULL, NULL, '2026-11-18T09:59:00Z', NULL, NULL),
 ('vol-b', 'agent-2', 'local', 'local', NULL, NULL, NULL, '2026-11-18T09:59:00Z', '2026-01-01T00:00:00Z', NULL),
 ('vol-idle', 'agent-2', 'local', 'local', NULL, NULL, NULL, '2026-11-18T09:59:00Z', NULL, NULL)"#,
    r#"INSERT INTO containers (container_id, agent_id, name, image_ref, status, collected_at, networks_json,
   mounts_json) VALUES
 ('c-1', 'agent-1', 'web-1', 'nginx:1', 'running', '2026-11-18T09:59:00Z', '[{"id":"net-local","name":"web_default"}]',
  '[{"type":"volume","name":"vol-used","destination":"/data"}]')"#,
    r#"INSERT INTO services (service_id, name, mode, image_ref, collected_at, network_refs_json,
   config_refs_json, secret_refs_json) VALUES
 ('svc-1', 'web', 'replicated', 'nginx:1', '2026-11-18T09:59:00Z', '[{"target":"app_backend"}]',
  '[{"id":"cfg-1","name":"app-conf"}]', '[{"id":"sec-1","name":"db-password"}]')"#,
    r#"INSERT INTO configs (config_id, agent_id, name, labels, created_at, updated_at, collected_at, version) VALUES
 ('cfg-1', 'agent-1', 'app-conf', '{"tier":"a&b"}', '2026-11-01T00:00:00Z', '2026-11-02T00:00:00Z', '2026-11-18T09:59:00Z', 3),
 ('cfg-2', 'agent-1', 'unused-conf', NULL, '2026-11-01T00:00:00Z', NULL, '2026-11-18T09:59:00Z', 1),
 ('cfg-null', NULL, 'nobody-conf', NULL, NULL, NULL, '2026-11-18T09:59:00Z', 1)"#,
    r#"INSERT INTO secrets (secret_id, agent_id, name, labels, created_at, updated_at, collected_at, version) VALUES
 ('sec-1', 'agent-1', 'db-password', '{"rotate":"monthly"}', '2026-11-01T00:00:00Z', '2026-11-03T00:00:00Z', '2026-11-18T09:59:00Z', 2),
 ('sec-2', 'agent-2', 'old-token', NULL, NULL, NULL, '2026-11-18T09:59:00Z', 1)"#,
    r"INSERT INTO nodes (node_id, agent_id, hostname, role, availability, status, engine_version, os,
   arch) VALUES ('node-a', 'agent-1', 'alpha', 'manager', 'active', 'ready', '27.0.0', 'linux', 'x86_64'),
  ('node-b', 'agent-2', 'gamma', 'worker', 'active', 'down', '27.0.0', 'linux', 'aarch64')",
    r"INSERT INTO tasks (task_id, service_id, node_id, agent_id, slot, image_ref, image_digest, current_state,
   desired_state, error, exit_code, container_id, collected_at, created_at, started_at, finished_at, version) VALUES
 ('t-1', 'svc-1', 'node-a', 'agent-1', 1, 'nginx:1', 'sha256:aaa', 'running', 'running', NULL, NULL, 'c-1',
  '2026-11-18T09:59:00Z', '2026-11-18T09:00:00Z', '2026-11-18T09:00:05Z', NULL, 5),
 ('t-2', 'svc-1', 'node-b', 'agent-2', 1, 'nginx:1', NULL, 'failed', 'shutdown', 'task: non-zero exit (1) <boom>', 1, NULL,
  '2026-11-18T09:59:00Z', '2026-11-18T08:00:00Z', '2026-11-18T08:00:05Z', '2026-11-18T08:30:00Z', 4),
 ('t-3', NULL, NULL, NULL, NULL, 'redis:7', NULL, 'pending', 'running', NULL, NULL, NULL,
  '2026-11-18T09:58:00Z', NULL, NULL, NULL, 1),
 ('t-4', 'svc-1', 'node-a', 'agent-1', 2, 'nginx:1', 'sha256:bbb', 'shutdown', 'shutdown', '', 0, NULL,
  '2026-11-18T09:57:00Z', '2026-11-18T07:00:00Z', '2026-11-18T07:00:05Z', '2026-11-18T07:30:00Z', 3)",
];

/// The freshness window of the Go run's projector.
const STALE_AFTER: Duration = Duration::from_mins(15);
/// Its reclaim threshold.
const RECLAIM_AFTER: Duration = Duration::from_hours(720);

/// A projector over `db` fenced by `sessions`, on the test clock.
pub(crate) fn projector(db: &SqlitePool, sessions: Arc<FakeSessions>) -> Projector {
    Projector::new(
        db.clone(),
        sessions as Arc<dyn SessionSource>,
        STALE_AFTER,
        RECLAIM_AFTER,
        test_clock(),
    )
}

/// A projector with no live session at all (`apitest.TestProjector`): every answer is unknown.
pub(crate) fn sessionless_projector(db: &SqlitePool) -> Projector {
    projector(db, Arc::default())
}

/// The Go run's database and its projector: agent 1 live on its session and holding cluster
/// authority.
pub(crate) async fn resource_world() -> (SqlitePool, Projector) {
    let db = memory().await;
    let now = stamp::rfc3339(test_clock().now());
    for statement in RESOURCE_SEED {
        sqlx::query(sqlx::AssertSqlSafe(statement.replace("NOW", &now)))
            .execute(&db)
            .await
            .unwrap_or_else(|error| panic!("seed: {error}\n{statement}"));
    }
    // Every agent publishes its Compose declarations; agent 1's are complete and empty.
    sqlx::query(
        "INSERT INTO compose_declaration_coverage (agent_id, session_id, generation, complete, \
         collected_at, updated_at) VALUES ('agent-1', 'session-agent-1', 1, 1, ?, ?)",
    )
    .bind(&now)
    .bind(&now)
    .execute(&db)
    .await
    .expect("seed compose declarations");
    let sessions = Arc::new(FakeSessions::default());
    sessions.set("agent-1", "session-agent-1");
    sessions.set_authority("agent-1");
    let projector = projector(&db, sessions);
    (db, projector)
}

/// The Go rows for `/api/{resource}`, in the run's order.
pub(crate) fn go_rows(resource: &str) -> Vec<GoBody> {
    rows_of(
        include_str!("../testdata/resources_go_bodies.jsonl"),
        resource,
    )
}

/// The Go rows over stored labels that do not parse.
pub(crate) fn go_bad_label_rows(resource: &str) -> Vec<GoBody> {
    rows_of(
        include_str!("../testdata/resources_go_bad_labels.jsonl"),
        resource,
    )
}

fn rows_of(lines: &str, resource: &str) -> Vec<GoBody> {
    let collection = format!("/api/{resource}");
    go_bodies(lines)
        .into_iter()
        .filter(|row| {
            row.path
                .strip_prefix(&collection)
                .is_some_and(|rest| rest.is_empty() || rest.starts_with(['/', '?']))
        })
        .collect()
}

/// Enrolls the conformance cases' owning agent, `agent-1`, online as a manager
/// (`resourceremovetest.seed`).
pub(crate) async fn seed_conformance_agent(db: &SqlitePool) {
    super::seed(
        db,
        &[r"INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, swarm_role,
           status, enrolled_at) VALUES ('agent-1', 'h', 'agent-1', 'linux', 'amd64', '27.0.0',
           'manager', 'online', '2026-11-18T09:00:00Z')"],
    )
    .await;
}

/// `listNoValueField`: one item, its ID in `id_field`, and never a value, data or spec field;
/// for secrets, the security invariant.
pub(crate) fn assert_metadata_only(read: &Read, id_field: &str, id: &str) {
    assert_eq!(read.status, 200, "{}", read.body);
    let body = read.json();
    assert_eq!(body["total"], 1, "{}", read.body);
    let item = &body["items"][0];
    for forbidden in ["value", "data", "spec", "Value", "Data", "Spec"] {
        assert!(
            item.get(forbidden).is_none(),
            "the item carries {forbidden:?}: {item}"
        );
    }
    assert_eq!(item[id_field], id, "{item}");
}
