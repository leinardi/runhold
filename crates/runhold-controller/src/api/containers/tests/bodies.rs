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

//! Every container body of a Go run over the same rows, byte for byte
//! (`target/portgen-phase8/containers_zz_portgen_test.go`).

use std::sync::Arc;

use super::{clock, handler};
use crate::api::testing::{assert_go_body, go_bodies, read, seed, split_target};
use crate::db::testing::memory;
use crate::inventory::consumers::{Projector, SessionSource};

use crate::inventory::consumers::testing::FakeSessions;

/// The rows the Go run was made over; `DECL_AT` is the run's own now.
const CONTAINER_SEED: &[&str] = &[
    r"INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, status, enrolled_at) VALUES
     ('agent-1', 'h', 'alpha', 'linux', 'amd64', '27.0.0', 'online', '2026-11-01T00:00:00Z'),
     ('agent-2', 'h', 'gamma', 'linux', 'arm64', '27.0.0', 'offline', '2026-11-02T00:00:00Z')",
    r"INSERT INTO nodes (node_id, agent_id, hostname, role, availability, status, engine_version, os,
       arch) VALUES ('node-a', 'agent-1', 'alpha', 'manager', 'active', 'ready', '27.0.0', 'linux',
       'x86_64')",
    r#"INSERT INTO services (service_id, name, mode, image_ref, labels, collected_at) VALUES
     ('svc-1', 'web', 'replicated', 'nginx:1', '{"runhold.managed":"true"}', '2026-11-18T09:59:00Z'),
     ('svc-2', 'db', 'replicated', 'postgres:16', NULL, '2026-11-18T09:59:00Z')"#,
    r"INSERT INTO tasks (task_id, service_id, node_id, image_ref, current_state, desired_state,
       collected_at) VALUES
     ('task-1', 'svc-1', 'node-a', 'nginx:1', 'running', 'running', '2026-11-18T09:59:00Z')",
    r#"INSERT INTO containers (container_id, agent_id, node_id, name, image_ref, image_id, image_digest,
       status, health_status, restart_count, ports, labels, compose_project, compose_service,
       swarm_task_id, swarm_service_id, created_at, started_at, finished_at, collected_at,
       platform_os, platform_arch, repo_digests_json, exit_code, oom_killed, error) VALUES
     ('c-full', 'agent-1', 'node-a', 'alpha-full', 'localhost:5000/team/app:1', 'sha256:abc',
      'localhost:5000/team/app@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef',
      'running', 'healthy', 2, '[ {"PrivatePort": 80, "Type": "tcp"} ]',
      '{"runhold.managed":"true", "note":"<b>&"}', NULL, NULL, 'task-1', 'svc-1',
      '2026-11-01T00:00:00Z', '2026-11-18T09:00:00.123456789Z', '0001-01-01T00:00:00Z',
      '2026-11-18T09:59:00Z', 'linux', 'amd64',
      '["localhost:5000/team/app@sha256:0123", "mirror/app@sha256:<x>"]', 0, 0, ''),
     ('c-min', NULL, NULL, 'beta-min', 'busybox', NULL, NULL, 'created', NULL, 0, NULL, NULL, NULL,
      NULL, NULL, NULL, NULL, NULL, NULL, '2026-11-18T09:59:00Z', NULL, NULL, NULL, NULL, NULL,
      NULL),
     ('c-off', 'agent-2', NULL, 'gamma-off', 'redis:7', NULL, 'sha256:feed', 'exited', 'unhealthy',
      0, '[]', '{}', NULL, NULL, NULL, NULL, NULL, NULL, '2026-11-18T09:30:00Z',
      '2026-11-18T09:59:00Z', 'linux', '', '{"damaged":[', 137, 1, 'OOM <killed> & gone'),
     ('c-orphan', 'agent-1', NULL, 'delta-orphan', 'redis:7', NULL, NULL, 'running', NULL, 0, NULL,
      NULL, 'media', 'cache', NULL, NULL, NULL, NULL, NULL, '2026-11-18T09:59:00Z', 'linux',
      'arm64', '[]', NULL, NULL, NULL),
     ('c-web', 'agent-1', NULL, 'epsilon-web', 'nginx:1', NULL, NULL, 'exited', NULL, 0, NULL,
      '{"runhold.managed":"true"}', 'media', 'web', NULL, NULL, NULL, NULL, NULL,
      '2026-11-18T09:59:00Z', NULL, 'amd64', 'null', NULL, NULL, NULL),
     ('c-task-gone', 'agent-1', NULL, 'zeta-task', 'postgres:16', NULL, NULL, 'exited', NULL, 0,
      NULL, '{"runhold.managed":"true"}', NULL, NULL, 'task-gone', 'svc-2', NULL, NULL, NULL,
      '2026-11-18T09:59:00Z', NULL, NULL, '["a", null]', NULL, NULL, NULL)"#,
    r#"INSERT INTO compose_project_declarations (agent_id, project, services, collected_at, session_id,
       generation) VALUES ('agent-1', 'media', '["web","db"]', 'DECL_AT', 'session-agent-1', 1)"#,
    r"INSERT INTO compose_declaration_coverage (agent_id, session_id, generation, complete,
       collected_at, updated_at) VALUES ('agent-1', 'session-agent-1', 1, 1, 'DECL_AT', 'DECL_AT')",
];

/// Every list, filter, page and detail body is what Go wrote over the same rows: the field order,
/// the omitted digest and flags, the bare digest, the stored JSON compacted with Go's escapes,
/// the task states, the three flags, the image facts and the 404.
#[tokio::test]
async fn container_bodies_are_gos() {
    let db = memory().await;
    // The declarations are dated now, as the Go run dated them by its own clock.
    let declared_at = crate::db::stamp::rfc3339(clock().now());
    for statement in CONTAINER_SEED {
        let statement = statement.replace("DECL_AT", &declared_at);
        sqlx::query(sqlx::AssertSqlSafe(statement))
            .execute(&db)
            .await
            .expect("seed");
    }
    let sessions = Arc::new(FakeSessions::default());
    sessions.set("agent-1", "session-agent-1");
    let projector = Projector::new(
        db.clone(),
        sessions as Arc<dyn SessionSource>,
        std::time::Duration::from_mins(15),
        crate::api::Services::TEST_RECLAIM_AFTER,
        clock(),
    );
    let handler = handler(&db, Some(projector));
    let want = go_bodies(include_str!("../../testdata/containers_go_bodies.jsonl"));
    assert_eq!(want.len(), 15);
    for row in &want {
        let (path, query) = split_target(&row.path);
        let answer = match path.strip_prefix("/api/containers/") {
            Some(container_id) => handler.get(container_id).await,
            None => handler.list(query).await,
        };
        assert_go_body(&read(answer).await, row);
    }
}

/// Stored ports that do not parse fail the encoding, which the list and the detail answer 500, as
/// Go's.
#[tokio::test]
async fn a_container_whose_ports_do_not_parse_answers_500() {
    let db = memory().await;
    seed(
        &db,
        &[r"INSERT INTO containers (container_id, name,
      image_ref, status, ports, collected_at) VALUES ('c-x', 'x', 'busybox', 'running', '', '')"],
    )
    .await;
    let handler = handler(&db, None);
    for row in &go_bodies(include_str!(
        "../../testdata/containers_go_bad_labels.jsonl"
    )) {
        let answer = match row.path.strip_prefix("/api/containers/") {
            Some(container_id) => handler.get(container_id).await,
            None => handler.list(None).await,
        };
        assert_go_body(&read(answer).await, row);
    }
}
