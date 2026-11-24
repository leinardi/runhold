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

//! `internal/server`'s response contract tests over the routes this controller serves: every
//! answer of the listed reads is valid for its operation, and carries no key its schema does not
//! declare. The pending routes answer the contract's 501 rule until their phase ports them.

use super::*;

/// The requests `openAPIResponseCases` holds to the contract, and the detail reads of the services
/// and workloads, whose bodies carry schemas the lists do not.
const CASES: [&str; 22] = [
    "/healthz",
    "/readyz",
    "/api/agents",
    "/api/nodes",
    "/api/services",
    "/api/tasks",
    "/api/containers",
    "/api/workloads",
    "/api/images",
    "/api/networks",
    "/api/volumes",
    "/api/configs",
    "/api/secrets",
    "/api/audit",
    "/api/jobs",
    "/api/maintenance/runs",
    "/api/controller/status",
    "/api/problems",
    "/api/terminal/sessions",
    "/api/services/svc-fixture",
    "/api/services/svc-fixture/timeline",
    "/api/workloads/svc-fixture",
];

/// One row behind every list a ported route serves (`seedOpenAPIFixtures`): an empty list
/// satisfies the envelope while checking no item schema at all. The agent enrolls offline with
/// the `none` Swarm role, its node is bound to it and has a host reading, it reports one network,
/// volume, config and secret, and the containers are
/// a running one that stopped before, a Swarm task's and a stopped standalone one, and one audit
/// row records a removal.
const SEED: &[&str] = &[
    r"INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, swarm_role,
       status, enrolled_at) VALUES ('11111111-1111-4111-8111-111111111111', 'h', 'fixture-host',
       'linux', 'amd64', '27.0.0', 'none', 'offline', '2026-11-20T10:00:00Z')",
    r"INSERT INTO nodes (node_id, agent_id, hostname, role, availability, status, engine_version,
       os, arch, collected_at) VALUES ('node-fixture', '11111111-1111-4111-8111-111111111111',
       'fixture-node.local', 'manager', 'active', 'ready', '27.0.0', 'linux', 'amd64',
       '2026-11-20T10:00:00Z')",
    r"INSERT INTO agent_telemetry (agent_id, disk_available, docker_root_dir, disk_total_bytes,
       disk_used_bytes, reclaimable_bytes, images_reclaimable_bytes, collected_at) VALUES
     ('11111111-1111-4111-8111-111111111111', 1, '/var/lib/docker', 107374182400, 42949672960,
      4294967296, 4294967296, '2026-11-20T10:00:00Z')",
    r"INSERT INTO networks (network_id, agent_id, name, driver, scope, collected_at) VALUES
     ('net-fixture', '11111111-1111-4111-8111-111111111111', 'fixture_backend', 'overlay',
      'swarm', '2026-11-20T10:00:00Z')",
    r"INSERT INTO volumes (volume_name, agent_id, driver, scope, mountpoint, collected_at,
       first_seen_at) VALUES ('vol-fixture', '11111111-1111-4111-8111-111111111111', 'local',
       'local', '/var/lib/docker/volumes/vol-fixture', '2026-11-20T10:00:00Z',
       '2026-11-20T10:00:00Z')",
    r"INSERT INTO configs (config_id, agent_id, name, collected_at) VALUES
     ('cfg-fixture', '11111111-1111-4111-8111-111111111111', 'fixture-conf',
      '2026-11-20T10:00:00Z')",
    r"INSERT INTO secrets (secret_id, agent_id, name, collected_at) VALUES
     ('sec-fixture', '11111111-1111-4111-8111-111111111111', 'fixture-secret',
      '2026-11-20T10:00:00Z')",
    r"INSERT INTO services (service_id, name, mode, image_ref, collected_at) VALUES
     ('svc-fixture', 'fixture-svc', 'replicated', 'nginx:1.27', '2026-11-20T10:00:00Z')",
    r"INSERT INTO tasks (task_id, service_id, node_id, image_ref, current_state, desired_state,
       collected_at) VALUES ('task-fixture', 'svc-fixture', 'node-fixture', 'nginx:1.27',
       'running', 'running', '2026-11-20T10:00:00Z')",
    r"INSERT INTO containers (container_id, agent_id, node_id, name, image_ref, status,
       swarm_task_id, swarm_service_id, started_at, finished_at, exit_code, oom_killed, error,
       collected_at) VALUES
     ('ctr-fixture', '11111111-1111-4111-8111-111111111111', NULL, 'fixture-ctr', 'nginx:1.27',
      'running', NULL, NULL, '2026-11-20T10:00:00Z', '2026-01-02T15:04:30Z', 137, 1,
      'fixture error', '2026-11-20T10:00:00Z'),
     ('ctr-task-fixture', '11111111-1111-4111-8111-111111111111', 'node-fixture',
      'fixture-svc.1.task-fixture', 'nginx:1.27', 'running', 'task-fixture', 'svc-fixture', NULL,
      NULL, NULL, NULL, NULL, '2026-11-20T10:00:00Z'),
     ('ctr-stopped-fixture', '11111111-1111-4111-8111-111111111111', NULL, 'fixture-stopped',
      'nginx:1.27', 'exited', NULL, NULL, NULL, NULL, 143, 0, NULL, '2026-11-20T10:00:00Z')",
    // An audit row carrying an outcome: without one the AuditEvent schema is checked vacuously
    // for the field the console's Detail column is built from.
    r#"INSERT INTO audit_events (operation_id, trigger, actor, target_type, target_id, action,
       result, started_at, outcome) VALUES ('22222222-2222-4222-8222-222222222222', 'manual',
       'fixture-admin', 'container', 'ctr-fixture', 'container.remove', 'success',
       '2026-11-20T10:00:00Z',
       '{"kind":"lifecycle","lifecycle":{"op":"remove","objectKind":"container","priorState":"exited"}}')"#,
];

/// The router of Go's `newOpenAPITestHandler` over the seeded rows, and what checks it.
async fn seeded() -> (axum::Router, Expected) {
    let db = crate::db::testing::memory().await;
    crate::api::testing::seed(&db, SEED).await;
    let app = App::new(
        route_table(&spec_options()),
        Authenticator::None,
        Services::for_tests(db, body::DEADLINE),
    );
    let expected = Expected::of(&app);
    (checked(app), expected)
}

/// Go: `TestOpenAPIResponses`
#[tokio::test]
async fn the_listed_reads_answer_as_the_contract_says() {
    let (router, _) = seeded().await;
    for path in CASES {
        // `checked` fails the test on the first answer the contract refuses.
        let answer = call(&router, "GET", path).await;
        assert!(
            answer.status.is_success() || answer.status == StatusCode::NOT_IMPLEMENTED,
            "GET {path}: {answer:?}"
        );
    }
}

/// The inspect, stats and log stream routes over the seeded rows, with no agent connected: every
/// failure they answer (the missing manager, the absent agent, the unknown stream, the
/// unavailable reading) is one the contract documents.
#[tokio::test]
async fn the_agent_reads_answer_as_the_contract_says() {
    let (router, _) = seeded().await;
    for (method, path, status) in [
        ("GET", "/api/services/svc-fixture/inspect", 502),
        // The node's agent is known but not connected: Go's `WriteDispatchError` default.
        ("GET", "/api/nodes/node-fixture/inspect", 500),
        ("GET", "/api/networks/net-fixture/inspect", 502),
        ("GET", "/api/volumes/vol-fixture/inspect", 400),
        (
            "GET",
            "/api/volumes/vol-fixture/inspect?agentId=11111111-1111-4111-8111-111111111111",
            502,
        ),
        ("GET", "/api/configs/cfg-fixture/inspect", 502),
        ("GET", "/api/secrets/sec-fixture/inspect", 502),
        ("GET", "/api/services/missing/inspect", 404),
        ("GET", "/api/containers/ctr-fixture/stats", 200),
        ("GET", "/api/services/svc-fixture/stats", 200),
        ("GET", "/api/containers/missing/stats", 404),
        ("POST", "/api/containers/ctr-fixture/logs", 502),
        ("POST", "/api/services/svc-fixture/logs", 502),
        (
            "POST",
            "/api/agents/11111111-1111-4111-8111-111111111111/logs",
            502,
        ),
        ("POST", "/api/agents/missing/logs", 404),
        ("DELETE", "/api/streams/missing", 404),
        ("POST", "/api/streams/missing/keepalive", 404),
    ] {
        // `checked` fails the test on the first answer the contract refuses.
        let answer = call(&router, method, path).await;
        assert_eq!(
            answer.status.as_u16(),
            status,
            "{method} {path}: {answer:?}"
        );
    }
}

/// The restarts, the stop and the removals over the seeded rows, with no agent connected: every
/// refusal they answer (the missing agent, the agent known but not connected, the missing
/// `agentId`, the unknown object, the unproven safety) is one the contract documents.
#[tokio::test]
async fn the_actions_answer_as_the_contract_says() {
    let (router, _) = seeded().await;
    for (method, path, status) in [
        ("POST", "/api/services/svc-fixture/restart", 502),
        ("DELETE", "/api/services/svc-fixture", 502),
        ("POST", "/api/services/missing/restart", 404),
        // The container's agent is known but not connected: Go's `WriteDispatchError` default.
        ("POST", "/api/containers/ctr-fixture/restart", 500),
        ("POST", "/api/containers/ctr-fixture/stop", 500),
        ("DELETE", "/api/containers/ctr-fixture", 500),
        ("DELETE", "/api/containers/missing", 404),
        ("DELETE", "/api/networks/net-fixture", 409),
        ("DELETE", "/api/volumes/vol-fixture", 400),
        (
            "DELETE",
            "/api/volumes/vol-fixture?agentId=11111111-1111-4111-8111-111111111111",
            409,
        ),
        ("DELETE", "/api/configs/cfg-fixture", 409),
        ("DELETE", "/api/secrets/sec-fixture", 409),
        ("DELETE", "/api/secrets/missing", 404),
    ] {
        // `checked` fails the test on the first answer the contract refuses.
        let answer = call(&router, method, path).await;
        assert_eq!(
            answer.status.as_u16(),
            status,
            "{method} {path}: {answer:?}"
        );
    }
}

/// Go: `TestOpenAPIResponseKeys`
#[tokio::test]
async fn the_listed_reads_carry_only_declared_keys() {
    let (router, expected) = seeded().await;
    let request_headers = HeaderMap::new();
    for path in CASES {
        let answer = call(&router, "GET", path).await;
        if answer.status == StatusCode::NOT_IMPLEMENTED {
            continue;
        }
        let undeclared = expected.with_options(|options| {
            contract::Contract::repository().undeclared_keys(
                &contract::Request {
                    method: "GET",
                    path,
                    headers: &request_headers,
                },
                &contract::Response {
                    status: answer.status.as_u16(),
                    headers: &answer.headers,
                    body: answer.body.as_bytes(),
                },
                options,
            )
        });
        let undeclared = undeclared.unwrap_or_else(|violation| panic!("{violation}"));
        assert!(
            undeclared.is_empty(),
            "GET {path} carries keys its schema does not declare: {undeclared:?}"
        );
    }
}

/// The control: a key the schema does not declare is named.
#[test]
fn an_undeclared_key_fails_the_keys_check() {
    let request_headers = HeaderMap::new();
    let mut headers = HeaderMap::new();
    headers.insert(
        "content-type",
        http::HeaderValue::from_static("application/json"),
    );
    let keys = contract::Contract::repository()
        .undeclared_keys(
            &contract::Request {
                method: "GET",
                path: "/api/agents",
                headers: &request_headers,
            },
            &contract::Response {
                status: 200,
                headers: &headers,
                body: br#"[{"agentId":"a","swarmTaskId":"t"}]"#,
            },
            &contract::Options::default(),
        )
        .expect("an operation");
    assert_eq!(keys, ["$[0].swarmTaskId"]);
}

/// `GET /api/server/info` in the two modes that add a list, each answer valid for its schema and
/// carrying no undeclared key.
#[tokio::test]
async fn the_server_info_answers_as_the_contract_says() {
    use crate::config::{ApiToken, AuthMode, ControllerConfig, UpdatePolicy};
    for mode in [AuthMode::ReverseProxy, AuthMode::ApiTokens, AuthMode::None] {
        let mut auth = ControllerConfig::default().auth;
        auth.mode = mode;
        auth.reverse_proxy.role_map = [("alice".to_owned(), "admin".to_owned())].into();
        auth.api_tokens = vec![ApiToken {
            name: "ci".to_owned(),
            role: "viewer".to_owned(),
            token_file: "/run/secrets/ci".into(),
        }];
        let mut services = Services::detached();
        services.server_info = crate::http::meta::ServerInfo::new(
            &auth,
            Some(UpdatePolicy::Disabled),
            vec!["ghcr.io".to_owned()],
        );
        let app = App::new(route_table(&spec_options()), Authenticator::None, services);
        let expected = Expected::of(&app);
        let router = checked(app);
        // `checked` fails the test on an answer the contract refuses.
        let answer = call(&router, "GET", "/api/server/info").await;
        assert_eq!(answer.status, StatusCode::OK, "{mode:?}: {answer:?}");
        let request_headers = HeaderMap::new();
        let undeclared = expected
            .with_options(|options| {
                contract::Contract::repository().undeclared_keys(
                    &contract::Request {
                        method: "GET",
                        path: "/api/server/info",
                        headers: &request_headers,
                    },
                    &contract::Response {
                        status: answer.status.as_u16(),
                        headers: &answer.headers,
                        body: answer.body.as_bytes(),
                    },
                    options,
                )
            })
            .unwrap_or_else(|violation| panic!("{violation}"));
        assert!(undeclared.is_empty(), "{mode:?}: {undeclared:?}");
    }
}
