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

//! The image routes through the router (`internal/server/image_ref_route_test.go`): which
//! spelling of a reference reaches which handler, with what reference in hand; Phase 1's image
//! path table (`testenv/fixtures/http/image-paths.json`) replayed; and the body
//! `POST /api/images/check` reads.

use sqlx::SqlitePool;

use super::*;
use crate::db::repo::image_update_history::{self, ImageUpdateHistory};
use crate::db::repo::services::{self, UpsertService};

/// A reference whose repository spans several path segments (`multiSegmentRef`).
const MULTI_SEGMENT_REF: &str = "ghcr.io/leinardi/runhold:v0.7";
/// A reference that fits in one segment (`singleSegmentRef`); both carry the colon that makes
/// even this one ambiguous once a client escapes it.
const SINGLE_SEGMENT_REF: &str = "nginx:1.27";

/// The router over `db`, in `auth.mode: none`, every answer checked against the contract.
fn image_router(db: SqlitePool) -> axum::Router {
    checked(App::new(
        route_table(&spec_options()),
        Authenticator::None,
        Services::for_tests(db, body::DEADLINE),
    ))
}

/// The router over two tracked references with one refresh run each (`newImageRefTestHandler`):
/// the detail answers 200 only for a reference something runs, and the history answers an empty
/// list for anything, so only a seeded run tells a routed request from a mis-escaped one. The
/// multi-segment reference's run is the one failure, so the failed feed has exactly one entry.
async fn image_ref_router() -> axum::Router {
    let db = crate::db::testing::memory().await;
    let started_at = crate::hub::testing::test_clock().now().as_second();
    for (index, reference) in [MULTI_SEGMENT_REF, SINGLE_SEGMENT_REF]
        .into_iter()
        .enumerate()
    {
        let service_id = format!("svc-image-route-{reference}");
        services::upsert_service_rows(
            &db,
            &UpsertService {
                service_id: service_id.clone(),
                name: format!("image-route-svc-{reference}"),
                mode: "replicated".to_owned(),
                image_ref: reference.to_owned(),
                collected_at: "2026-11-18T10:00:00Z".to_owned(),
                ..UpsertService::default()
            },
        )
        .await
        .unwrap_or_else(|error| panic!("seed service for {reference}: {error}"));
        image_update_history::insert_image_update_run(
            &db,
            &ImageUpdateHistory {
                id: format!("run-image-route-{reference}"),
                target_type: "service".to_owned(),
                target_id: service_id,
                image_ref: reference.to_owned(),
                outcome: if index == 0 { "failed" } else { "applied" }.to_owned(),
                actor: "test".to_owned(),
                started_at,
                ..ImageUpdateHistory::default()
            },
        )
        .await
        .unwrap_or_else(|error| panic!("seed refresh run for {reference}: {error}"));
    }
    image_router(db)
}

/// The body of `answer`, as JSON.
fn json_of(answer: &Answer) -> Value {
    serde_json::from_str(&answer.body)
        .unwrap_or_else(|error| panic!("decode response {}: {error}", answer.body))
}

/// Go: `TestImageRefRoutes`
///
/// A reference sent raw across segments or percent-encoded into one reaches the image's row,
/// a short name answers under its base reference, and a reference nothing tracks is 404.
#[tokio::test]
async fn image_ref_routes() {
    let router = image_ref_router().await;
    let base_single = format!("docker.io/library/{SINGLE_SEGMENT_REF}");
    for (name, target, want) in [
        (
            "raw slashes reach the aggregate through the wildcard",
            "/api/images/ghcr.io/leinardi/runhold:v0.7",
            Some(MULTI_SEGMENT_REF),
        ),
        (
            "an encoded reference reaches the same aggregate",
            "/api/images/ghcr.io%2Fleinardi%2Frunhold%3Av0.7",
            Some(MULTI_SEGMENT_REF),
        ),
        (
            // The row is the image's base reference, so the short name answers under its full one.
            "a single segment reaches the aggregate with its colon encoded",
            "/api/images/nginx%3A1.27",
            Some(base_single.as_str()),
        ),
        (
            "a reference nothing tracks is not found",
            "/api/images/ghcr.io/leinardi/absent:v1",
            None,
        ),
    ] {
        let answer = call(&router, "GET", target).await;
        let Some(want) = want else {
            assert_eq!(answer.status, StatusCode::NOT_FOUND, "{name}: {answer:?}");
            continue;
        };
        assert_eq!(answer.status, StatusCode::OK, "{name}: {answer:?}");
        assert_eq!(json_of(&answer)["imageRef"], want, "{name}: {answer:?}");
    }
}

/// Go: `TestImageRefRefreshHistoryRoutes`
///
/// The `/refresh-history` suffix: a multi-segment reference keeps the wildcard, which splits the
/// suffix off its tail, and a single-segment one takes the named route; every spelling ends in
/// the lookup of the right reference's one run.
#[tokio::test]
async fn image_ref_refresh_history_routes() {
    let router = image_ref_router().await;
    for (name, target, want) in [
        (
            "raw slashes, suffix split off the wildcard tail",
            "/api/images/ghcr.io/leinardi/runhold:v0.7/refresh-history",
            MULTI_SEGMENT_REF,
        ),
        (
            "an encoded reference, suffix on the named route",
            "/api/images/ghcr.io%2Fleinardi%2Frunhold%3Av0.7/refresh-history",
            MULTI_SEGMENT_REF,
        ),
        (
            "a raw single segment on the named route",
            "/api/images/nginx:1.27/refresh-history",
            SINGLE_SEGMENT_REF,
        ),
        (
            "an encoded single segment on the named route",
            "/api/images/nginx%3A1.27/refresh-history",
            SINGLE_SEGMENT_REF,
        ),
    ] {
        let answer = call(&router, "GET", target).await;
        assert_eq!(answer.status, StatusCode::OK, "{name}: {answer:?}");
        let body = json_of(&answer);
        let items = body["items"].as_array().expect("items");
        assert_eq!(
            (body["total"].as_u64(), items.len()),
            (Some(1), 1),
            "{name}: want one run each: {answer:?}"
        );
        assert_eq!(items[0]["imageRef"], want, "{name}: {answer:?}");
    }
}

/// Go: `TestImageRefWildcardDoesNotSwallowFailedHistory`
///
/// `/api/images/refresh-history/failed` is the static route, not the wildcard's history of a
/// reference called `refresh-history`, which would answer an empty list instead of the one failure.
#[tokio::test]
async fn image_ref_wildcard_does_not_swallow_failed_history() {
    let router = image_ref_router().await;
    let answer = call(&router, "GET", "/api/images/refresh-history/failed").await;
    assert_eq!(answer.status, StatusCode::OK, "{answer:?}");
    let body = json_of(&answer);
    let items = body["items"].as_array().expect("items");
    assert!(
        items.len() == 1 && items[0]["imageRef"] == MULTI_SEGMENT_REF,
        "failed feed = {items:?}, want the one failed run for {MULTI_SEGMENT_REF}"
    );
    assert_eq!(items[0]["outcome"], "failed", "{answer:?}");
}

/// The rows Go's `seedOpenAPIFixtures` puts behind the image paths: the two services running
/// `nginx:1.27` (one scaled to zero), its task on the amd64 node, the running and stopped
/// standalone containers and the Swarm task's, and the release row Go wrote at capture time.
const IMAGE_SEED: &[&str] = &[
    r"INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, swarm_role,
       status, enrolled_at) VALUES ('11111111-1111-4111-8111-111111111111', 'h', 'fixture-host',
       'linux', 'amd64', '27.0.0', 'none', 'offline', '2026-11-20T19:45:17Z')",
    r"INSERT INTO nodes (node_id, hostname, role, availability, status, engine_version, os, arch,
       collected_at) VALUES ('node-fixture', 'fixture-node.local', 'manager', 'active', 'ready',
       '27.0.0', 'linux', 'amd64', '2026-11-20T19:45:17Z')",
    r"INSERT INTO services (service_id, agent_id, name, mode, image_ref, collected_at) VALUES
     ('svc-fixture', '11111111-1111-4111-8111-111111111111', 'fixture-svc', 'replicated',
      'nginx:1.27', '2026-11-20T19:45:17Z')",
    r"INSERT INTO services (service_id, agent_id, name, mode, image_ref, replicas_desired,
       replicas_running, collected_at) VALUES
     ('svc-fixture-zero', '11111111-1111-4111-8111-111111111111', 'fixture-zero', 'replicated',
      'nginx:1.27', 0, 0, '2026-11-20T19:45:17Z')",
    r#"INSERT INTO image_release_checks (image_ref, repository, running_tag, status,
       latest_major, candidates_json, checked_at, last_success_at) VALUES
     ('nginx:1.27', 'index.docker.io/library/nginx', '1.27', 'major-available', '2.0.0',
      '[{"tag":"2.0.0","kind":"major"}]', 1795203917, 1795203917)"#,
    r"INSERT INTO tasks (task_id, service_id, node_id, agent_id, image_ref, current_state,
       desired_state, collected_at) VALUES ('task-fixture', 'svc-fixture', 'node-fixture',
       '11111111-1111-4111-8111-111111111111', 'nginx:1.27', 'running', 'running',
       '2026-11-20T19:45:17Z')",
    r"INSERT INTO containers (container_id, agent_id, node_id, name, image_ref, status,
       swarm_task_id, swarm_service_id, started_at, finished_at, exit_code, oom_killed, error,
       collected_at) VALUES
     ('ctr-fixture', '11111111-1111-4111-8111-111111111111', NULL, 'fixture-ctr', 'nginx:1.27',
      'running', NULL, NULL, '2026-11-20T19:45:17Z', '2026-01-02T15:04:30Z', 137, 1,
      'fixture error', '2026-11-20T19:45:17Z'),
     ('ctr-task-fixture', '11111111-1111-4111-8111-111111111111', 'node-fixture',
      'fixture-svc.1.task-fixture', 'nginx:1.27', 'running', 'task-fixture', 'svc-fixture', NULL,
      NULL, NULL, NULL, NULL, '2026-11-20T19:45:17Z'),
     ('ctr-stopped-fixture', '11111111-1111-4111-8111-111111111111', NULL, 'fixture-stopped',
      'nginx:1.27', 'exited', NULL, NULL, NULL, NULL, 143, 0, NULL, '2026-11-20T19:45:17Z')",
];

/// Replays Phase 1's Go capture (`testenv/fixtures/http/image-paths.json`, recorded over
/// `TestOpenAPIResponses`' fixture rows): every spelling of an image path, escaped, suffixed,
/// static or empty, answers Go's status, content type and body byte for byte.
#[tokio::test]
async fn the_image_paths_answer_as_gos_router_does() {
    let fixture = fixture("image-paths.json");
    let db = crate::db::testing::memory().await;
    crate::api::testing::seed(&db, IMAGE_SEED).await;
    let router = image_router(db);
    let rows = fixture["rows"].as_array().expect("rows");
    for row in rows {
        let path = text(row, "path");
        let answer = call(&router, "GET", path).await;
        assert_eq!(
            u64::from(answer.status.as_u16()),
            row["status"].as_u64().expect("a status"),
            "GET {path}: {answer:?}"
        );
        assert_eq!(
            answer.header("content-type"),
            text(row, "contentType"),
            "GET {path}"
        );
        assert_eq!(answer.body, text(row, "body"), "GET {path}");
    }
    assert_eq!(rows.len(), 16, "every captured image path");
}

/// `POST /api/images/check` with `body` framed as `framing` says.
async fn post_check(router: &axum::Router, framing: &str, body: &str) -> Answer {
    let builder = request("POST", "/api/images/check").header("content-type", "application/json");
    send(router, framed(builder, framing, body.to_owned())).await
}

/// The body `POST /api/images/check` reads, as Go's plain `json.Decoder.Decode` reads it and
/// only when `Content-Length` is positive: one leading value, trailing data never looked at,
/// unknown keys skipped, a non-string `ref` or a body with no value refused, and a chunked body
/// left unread. A body naming a reference answers that reference's results, a list; anything
/// else runs the full sweep, whose answer is the summary object.
#[tokio::test]
async fn the_check_body_is_read_as_gos_decoder_reads_it() {
    let router = image_router(crate::db::testing::memory().await);
    for (case, framing, body, status, shape) in [
        (
            "trailing data after a whole object",
            "length",
            r#"{"ref":"nginx:1.27"} {"#,
            200,
            "list",
        ),
        (
            "trailing garbage after a sweep body",
            "length",
            r#"{"ref":""}garbage"#,
            200,
            "summary",
        ),
        ("an unknown key", "length", r#"{"other":1}"#, 200, "summary"),
        ("null", "length", "null", 200, "summary"),
        ("an empty object", "length", "{}", 200, "summary"),
        ("no body", "length", "", 200, "summary"),
        (
            "a chunked body is never read",
            "chunked",
            r#"{"ref":5}"#,
            200,
            "summary",
        ),
        ("whitespace only", "length", "   ", 400, "error"),
        ("a non-string ref", "length", r#"{"ref":5}"#, 400, "error"),
        ("a truncated object", "length", r#"{"ref":"#, 400, "error"),
    ] {
        let answer = post_check(&router, framing, body).await;
        assert_eq!(answer.status.as_u16(), status, "{case}: {answer:?}");
        let value = json_of(&answer);
        match shape {
            "list" => assert!(value.is_array(), "{case}: {answer:?}"),
            "summary" => assert!(value["checked"].is_u64(), "{case}: {answer:?}"),
            _ => {
                assert_eq!(answer.code(), "invalid_body", "{case}: {answer:?}");
                assert_eq!(
                    value["message"], "invalid request body",
                    "{case}: {answer:?}"
                );
            }
        }
    }
}
