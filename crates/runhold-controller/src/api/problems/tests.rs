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

//! `api/problems/handler_test.go`, the body against a Go run, and the spec's kind enum
//! (`internal/server/openapi_problem_kind_test.go`).

use std::collections::BTreeSet;

use jiff::SignedDuration;
use runhold_protocol::labels::Defaults;
use sqlx::SqlitePool;

use super::{Handler, Thresholds};
use crate::api::testing::{read, seed};
use crate::db::testing::memory;
use crate::problems::Kind;

/// Every kind's row over one database (Go: `zz_portgen_test.go` in `internal/api/problems`).
const GO_SEED: &str = include_str!("../testdata/problems_seed.sql");

/// What Go's `List` answered over [`GO_SEED`] at 2026-11-18T10:00:00Z, but for the registry rows'
/// `since`, which Go took from the last check or the last success and which now reads the seeded
/// onset (QA-169).
const GO_BODY: &str = include_str!("../testdata/problems_go_body.json");

/// `thresholds`.
const fn thresholds() -> Thresholds {
    Thresholds {
        disk_warn_percent: 85,
        disk_critical_percent: 95,
        disk_stale_after: SignedDuration::from_mins(30),
        restart_window: SignedDuration::from_mins(15),
    }
}

/// The handler over `db` at the test clock's 2026-11-18T10:00:00Z.
fn handler(db: SqlitePool) -> Handler {
    Handler::new(
        db,
        Defaults::default(),
        thresholds(),
        crate::hub::testing::test_clock(),
    )
}

async fn seeded() -> SqlitePool {
    let db = memory().await;
    sqlx::raw_sql(sqlx::AssertSqlSafe(GO_SEED))
        .execute(&db)
        .await
        .expect("the seed applies");
    db
}

/// An empty controller answers with the envelope, not with null items.
/// Go: `TestListEmpty`
#[tokio::test]
async fn list_empty() {
    let answer = read(handler(memory().await).list().await).await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    assert_eq!(answer.body, "{\"items\":[],\"total\":0}\n");
}

/// The handler gathers from every table the projection reads and encodes what it produced.
/// Go: `TestListReportsSeededProblems`
#[tokio::test]
async fn list_reports_seeded_problems() {
    const DOCKER_ERROR: &str = "Cannot connect to the Docker daemon at unix:///var/run/docker.sock";
    let db = memory().await;
    // A newly enrolled agent is offline; a second one is connected but cannot reach Docker; the
    // service has no running task, so it is 0/2.
    seed(
        &db,
        &[
            r"INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version,
               swarm_role, status, enrolled_at) VALUES
             ('22222222-2222-4222-8222-222222222222', 'h', 'worker-1', '', '', '', 'none',
              'offline', '2026-11-18T09:00:00Z'),
             ('33333333-3333-4333-8333-333333333333', 'h', 'worker-2', '', '', '', 'none',
              'offline', '2026-11-18T09:00:00Z')",
            r"INSERT INTO services (service_id, name, mode, image_ref, replicas_desired,
               collected_at) VALUES ('svc-1', 'api', '', 'nginx:latest', 2,
               '2026-11-18T09:00:00Z')",
        ],
    )
    .await;
    crate::db::repo::agents::update_agent_status(
        &db,
        "33333333-3333-4333-8333-333333333333",
        "degraded",
        DOCKER_ERROR,
        crate::hub::testing::test_clock().now(),
    )
    .await
    .expect("mark agent degraded");

    let answer = read(handler(db).list().await).await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    let body = answer.json();
    let items = body["items"].as_array().expect("items");
    assert_eq!(body["total"].as_u64(), Some(items.len() as u64));
    let mut kinds = BTreeSet::new();
    for item in items {
        let kind = item["kind"].as_str().expect("a kind");
        kinds.insert(kind.to_owned());
        if kind == "agent_degraded" {
            assert!(
                item["detail"]
                    .as_str()
                    .is_some_and(|detail| detail.contains(DOCKER_ERROR)),
                "degraded detail = {}",
                item["detail"]
            );
        }
        for field in ["id", "title", "targetType", "targetId"] {
            assert!(
                item[field].as_str().is_some_and(|value| !value.is_empty()),
                "incomplete item: {item}"
            );
        }
    }
    for want in ["replica_deficit", "agent_offline", "agent_degraded"] {
        assert!(kinds.contains(want), "missing {want} in {kinds:?}");
    }
    assert_eq!(items[0]["severity"], "danger", "danger before warn");
}

/// The body is Go's, byte for byte, over rows raising every kind: the redacted, collapsed Docker
/// error, a rollback dated from an offset stamp, the newest of several failed tasks, the
/// suppressed digest-only pin, the resolved and deduplicated refresh runs, the frozen rows of an
/// offline agent and the revoked agent's absence.
#[tokio::test]
async fn the_body_is_gos() {
    let answer = read(handler(seeded().await).list().await).await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    assert_eq!(answer.body, GO_BODY);
}

/// The same answer through the router, held to `api/openapi.yaml` by `checked`.
#[tokio::test]
async fn the_list_answers_as_the_contract_says() {
    use crate::http::auth::Authenticator;
    use crate::http::router::tests::{call, checked};
    use crate::http::router::{App, TableOptions, route_table};

    let router = checked(App::new(
        route_table(&TableOptions::default()),
        Authenticator::None,
        crate::api::Services::for_tests(seeded().await, crate::http::body::DEADLINE),
    ));
    let answer = call(&router, "GET", "/api/problems").await;
    assert_eq!(answer.status.as_u16(), 200);
}

/// The spec's `Problem.kind` enum is exactly the kinds the projection emits, both ways: a kind
/// dropped on one side while the other still carries it would otherwise pass unnoticed.
/// Go: `TestOpenAPIProblemKindParity`
#[test]
fn openapi_problem_kind_parity() {
    let path = crate::http::router::tests::repo_root().join("api/openapi.yaml");
    let text = std::fs::read_to_string(path).expect("api/openapi.yaml is readable");
    let spec: serde_json::Value = serde_saphyr::from_str(&text).expect("the contract parses");
    let in_spec: BTreeSet<&str> =
        spec["components"]["schemas"]["Problem"]["properties"]["kind"]["enum"]
            .as_array()
            .expect("Problem.kind's enum")
            .iter()
            .map(|kind| {
                kind.as_str()
                    .unwrap_or_else(|| panic!("Problem.kind enum value {kind} is not a string"))
            })
            .collect();
    let emitted: BTreeSet<&str> = Kind::ALL.iter().map(|kind| kind.as_str()).collect();
    assert_eq!(
        emitted.difference(&in_spec).collect::<Vec<_>>(),
        Vec::<&&str>::new(),
        "emitted by crate::problems but missing from the OpenAPI enum"
    );
    assert_eq!(
        in_spec.difference(&emitted).collect::<Vec<_>>(),
        Vec::<&&str>::new(),
        "in the OpenAPI enum but missing from Kind::ALL"
    );
}
