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

//! The audit reads (`internal/api/audit/handler_test.go`, `export_test.go`), and the bodies a Go
//! run of the same handlers wrote over the same rows (`testdata/audit_go_bodies.jsonl`).

use jiff::{SignedDuration, Timestamp};
use serde_json::Value;
use sqlx::SqlitePool;

use super::Handler;
use crate::api::testing::{Read, assert_go_body, go_bodies, read, seed, split_target};
use crate::audit::{
    Auditor, LifecycleOp, LifecycleOutcome, Outcome, PriorState, TargetType, TerminalEvent,
    TerminalOutcome, Trigger,
};
use crate::db::testing::memory;
use crate::hub::testing::test_clock;

mod export;

/// The handler over `db`, on the test clock (2026-11-18T10:00:00Z).
pub(super) fn handler(db: &SqlitePool) -> Handler {
    Handler::new(db.clone(), test_clock())
}

/// Before the test clock's now, whole seconds: every event the tests record starts at or before
/// it, so the export's pinned end keeps them.
pub(super) fn base() -> Timestamp {
    "2026-11-18T09:00:00Z".parse().expect("a timestamp")
}

/// An event as Go's `insertEvent` records it: a manual trigger, the rest as given.
pub(super) fn event(
    operation_id: &str,
    actor: &str,
    target_type: &str,
    target_id: &str,
    action: &str,
    result: &str,
    started_at: Timestamp,
) -> crate::audit::Event {
    crate::audit::Event {
        operation_id: operation_id.to_owned(),
        run_id: String::new(),
        trigger: Trigger::Manual,
        actor: actor.to_owned(),
        target_type: target_type.parse().expect("a target type"),
        target_id: target_id.to_owned(),
        target_name: String::new(),
        node_id: String::new(),
        action: action.to_owned(),
        prev_state: String::new(),
        result: result.parse().expect("a result"),
        error_details: String::new(),
        started_at,
        ended_at: None,
        outcome: None,
    }
}

/// Records `event` through the auditor, as the handlers' writers do.
pub(super) async fn record(db: &SqlitePool, mut event: crate::audit::Event) {
    Auditor::new(db.clone(), None, None)
        .record(&mut event)
        .await
        .expect("the event is recorded");
}

/// `GET target` through the list handler.
async fn get_list(db: &SqlitePool, target: &str) -> Read {
    let (_, query) = split_target(target);
    read(handler(db).list(query).await).await
}

/// The list's envelope for `target`, which must answer 200 (`listAudit`).
async fn list(db: &SqlitePool, target: &str) -> Value {
    let answer = get_list(db, target).await;
    assert_eq!(answer.status, 200, "{target}: {}", answer.body);
    answer.json()
}

fn total(body: &Value) -> i64 {
    body["meta"]["total"].as_i64().expect("a total")
}

fn events(body: &Value) -> &Vec<Value> {
    body["events"].as_array().expect("events")
}

/// The operation IDs of a page, in its order (`operationIDs`).
fn operation_ids(body: &Value) -> Vec<String> {
    events(body)
        .iter()
        .map(|event| event["operationId"].as_str().unwrap_or_default().to_owned())
        .collect()
}

/// One facet menu as (value, count) pairs.
fn facet(body: &Value, menu: &str) -> Vec<(String, i64)> {
    body["facets"][menu]
        .as_array()
        .unwrap_or_else(|| panic!("menu {menu} in {body}"))
        .iter()
        .map(|entry| {
            (
                entry["value"].as_str().unwrap_or_default().to_owned(),
                entry["count"].as_i64().unwrap_or_default(),
            )
        })
        .collect()
}

fn pairs(entries: &[(&str, i64)]) -> Vec<(String, i64)> {
    entries
        .iter()
        .map(|(value, count)| ((*value).to_owned(), *count))
        .collect()
}

/// Writes one row straight to the table, so a test can store what the writing side never would
/// (`insertRawAuditRow`).
pub(super) async fn insert_raw(db: &SqlitePool, operation_id: &str, error: &str, outcome: &str) {
    sqlx::query(
        "INSERT INTO audit_events (operation_id, trigger, actor, target_type, target_id, action,
           result, error_details, started_at, outcome)
         VALUES (?, 'manual', 'alice', 'container', 'ctr-1', 'container.remove', 'failure',
           NULLIF(?, ''), ?, NULLIF(?, ''))",
    )
    .bind(operation_id)
    .bind(error)
    .bind(crate::db::stamp::rfc3339(base()))
    .bind(outcome)
    .execute(db)
    .await
    .expect("the raw row is stored");
}

/// Go: `TestList_ReturnsEvents`
#[tokio::test]
async fn list_returns_events() {
    let db = memory().await;
    record(
        &db,
        event(
            "op-1",
            "alice",
            "service",
            "svc-1",
            "service.restart",
            "success",
            base(),
        ),
    )
    .await;
    record(
        &db,
        event(
            "op-2",
            "bob",
            "container",
            "ctr-1",
            "container.stop",
            "failure",
            base() - SignedDuration::from_mins(1),
        ),
    )
    .await;
    let body = list(&db, "/api/audit").await;
    assert_eq!(total(&body), 2);
    assert_eq!(events(&body).len(), 2);
}

/// Go: `TestList_FilterByActor`
#[tokio::test]
async fn list_filter_by_actor() {
    let db = memory().await;
    record(
        &db,
        event(
            "op-1",
            "alice",
            "service",
            "svc-1",
            "service.restart",
            "success",
            base(),
        ),
    )
    .await;
    record(
        &db,
        event(
            "op-2",
            "bob",
            "container",
            "ctr-1",
            "container.stop",
            "failure",
            base(),
        ),
    )
    .await;
    let body = list(&db, "/api/audit?actor=alice").await;
    assert_eq!(total(&body), 1);
    assert_eq!(events(&body).len(), 1);
    assert_eq!(events(&body)[0]["actor"], "alice");
}

/// Go: `TestList_FilterByRunID`
#[tokio::test]
async fn list_filter_by_run_id() {
    let db = memory().await;
    let mut run = event(
        "op-1",
        "scheduler",
        "job",
        "digest-refresh",
        "job.run",
        "success",
        base(),
    );
    "run-abc".clone_into(&mut run.run_id);
    record(&db, run).await;
    record(
        &db,
        event(
            "op-2",
            "bob",
            "container",
            "ctr-1",
            "container.stop",
            "failure",
            base(),
        ),
    )
    .await;
    let body = list(&db, "/api/audit?run_id=run-abc").await;
    assert_eq!(total(&body), 1);
    assert_eq!(events(&body).len(), 1);
    assert_eq!(events(&body)[0]["runId"], "run-abc");
}

/// Go: `TestList_FilterBySince`
#[tokio::test]
async fn list_filter_by_since() {
    let db = memory().await;
    let past = base() - SignedDuration::from_hours(1);
    record(
        &db,
        event(
            "op-old",
            "alice",
            "service",
            "svc-1",
            "service.restart",
            "success",
            past,
        ),
    )
    .await;
    record(
        &db,
        event(
            "op-new",
            "alice",
            "service",
            "svc-2",
            "service.restart",
            "success",
            base(),
        ),
    )
    .await;
    let since = crate::db::stamp::rfc3339(base() - SignedDuration::from_mins(1));
    let body = list(&db, &format!("/api/audit?since={since}")).await;
    assert_eq!(total(&body), 1);
}

/// Go: `TestList_InvalidSince_Returns400`
#[tokio::test]
async fn list_invalid_since_returns_400() {
    let db = memory().await;
    let answer = get_list(&db, "/api/audit?since=not-a-date").await;
    assert_eq!(answer.status, 400);
}

/// Go: `TestGet_ReturnsEvent`
#[tokio::test]
async fn get_returns_event() {
    let db = memory().await;
    record(
        &db,
        event(
            "op-xyz",
            "alice",
            "service",
            "svc-1",
            "service.restart",
            "success",
            base(),
        ),
    )
    .await;
    let answer = read(handler(&db).get("op-xyz").await).await;
    assert_eq!(answer.status, 200);
    let body = answer.json();
    assert_eq!(body["operationId"], "op-xyz");
    assert_eq!(body["actor"], "alice");
}

/// Go: `TestGet_NotFound_Returns404`
#[tokio::test]
async fn get_not_found_returns_404() {
    let db = memory().await;
    let answer = read(handler(&db).get("nonexistent").await).await;
    assert_eq!(answer.status, 404);
}

/// Go: `TestList_NoPrevState_InResponse`
#[tokio::test]
async fn list_no_prev_state_in_response() {
    let db = memory().await;
    let mut removed = event(
        "op-prev",
        "alice",
        "service",
        "svc-1",
        "service.remove",
        "success",
        base(),
    );
    r#"{"image":"nginx:1.25"}"#.clone_into(&mut removed.prev_state);
    record(&db, removed).await;
    let body = list(&db, "/api/audit").await;
    let first = events(&body).first().expect("at least one event");
    assert!(
        first.get("prev_state").is_none() && first.get("prevState").is_none(),
        "the before-state must not appear in the API response: {first}"
    );
}

/// Go: `TestList_OutcomeInResponse`
#[tokio::test]
async fn list_outcome_in_response() {
    let db = memory().await;
    let mut removed = event(
        "op-outcome",
        "alice",
        "container",
        "ctr-1",
        "container.remove",
        "success",
        base(),
    );
    removed.outcome = Some(Outcome::Lifecycle(LifecycleOutcome {
        op: LifecycleOp::Remove,
        object_kind: TargetType::Container,
        prior_state: Some(PriorState::Exited),
        mode: None,
    }));
    record(&db, removed).await;
    let body = list(&db, "/api/audit").await;
    assert_eq!(events(&body).len(), 1);
    let outcome = &events(&body)[0]["outcome"];
    assert_eq!(outcome["kind"], "lifecycle", "{outcome}");
    assert_eq!(outcome["lifecycle"]["op"], "remove");
    assert_eq!(outcome["lifecycle"]["priorState"], "exited");
}

/// Go: `TestList_InvalidOutcomeOmitted`
#[tokio::test]
async fn list_invalid_outcome_omitted() {
    let cases = [
        ("bare string", r#""secret""#),
        (
            "mismatched kind and arm",
            r#"{"kind":"error","prune":{"reclaimedBytes":0,"removed":0}}"#,
        ),
        (
            "agent-supplied error code of arbitrary prose",
            r#"{"kind":"error","error":{"code":"connect tcp://user:secret@host:2376 failed"}}"#,
        ),
        ("negative count", r#"{"kind":"run","run":{"scanned":-1}}"#),
        (
            "malformed digest",
            r#"{"kind":"digest","digest":{"change":"refreshed","from":"sha256:beef"}}"#,
        ),
        ("truncated", r#"{"kind":"error","error":{"code":"timeo"#),
    ];
    for (name, value) in cases {
        let db = memory().await;
        insert_raw(&db, "op-invalid", "", value).await;
        let body = list(&db, "/api/audit").await;
        assert_eq!(events(&body).len(), 1, "{name}");
        let row = &events(&body)[0];
        assert!(row.get("outcome").is_none(), "{name}: {row}");
        assert_eq!(
            row["operationId"], "op-invalid",
            "{name}: the rest of the row"
        );
    }
}

/// Go: `TestList_RedactsStoredCredentials`
#[tokio::test]
async fn list_redacts_stored_credentials() {
    let db = memory().await;
    insert_raw(
        &db,
        "op-raw",
        "Cannot connect to the Docker daemon at tcp://user:secret@host:2376",
        "",
    )
    .await;
    let body = list(&db, "/api/audit").await;
    assert_eq!(events(&body).len(), 1);
    let details = events(&body)[0]["errorDetails"]
        .as_str()
        .unwrap_or_default();
    assert!(
        !details.contains("secret"),
        "credential leaked: {details:?}"
    );
    assert!(details.contains("tcp://***@host:2376"), "{details:?}");
}

/// Go: `TestList_FilterByTrigger`
#[tokio::test]
async fn list_filter_by_trigger() {
    let db = memory().await;
    let mut scheduled = event(
        "op-sched",
        "scheduler",
        "job",
        "digest-refresh",
        "job.run",
        "success",
        base(),
    );
    scheduled.trigger = Trigger::Schedule;
    record(&db, scheduled).await;
    record(
        &db,
        event(
            "op-manual",
            "bob",
            "container",
            "ctr-1",
            "container.restart",
            "success",
            base(),
        ),
    )
    .await;
    let body = list(&db, "/api/audit?trigger=schedule").await;
    assert_eq!(total(&body), 1);
    assert_eq!(operation_ids(&body), ["op-sched"]);
}

/// Go: `TestList_FilterByNodeID`
#[tokio::test]
async fn list_filter_by_node_id() {
    let db = memory().await;
    for (operation_id, target_id, node_id) in [
        ("op-node", "ctr-1", "node-a"),
        ("op-other", "ctr-2", "node-b"),
    ] {
        let mut on_node = event(
            operation_id,
            "alice",
            "container",
            target_id,
            "container.restart",
            "success",
            base(),
        );
        node_id.clone_into(&mut on_node.node_id);
        record(&db, on_node).await;
    }
    let body = list(&db, "/api/audit?node_id=node-a").await;
    assert_eq!(total(&body), 1);
    assert_eq!(events(&body).len(), 1);
    assert_eq!(events(&body)[0]["nodeId"], "node-a");
}

/// Go: `TestList_FacetsIgnoreOnlyTheirOwnFilter`
#[tokio::test]
async fn list_facets_ignore_only_their_own_filter() {
    let db = memory().await;
    for (operation_id, node_id, action, result) in [
        ("op-1", "node-a", "container.restart", "success"),
        ("op-2", "node-a", "container.remove", "failure"),
        ("op-3", "node-b", "container.restart", "failure"),
        ("op-4", "", "container.restart", "success"),
    ] {
        let mut on_node = event(
            operation_id,
            "alice",
            "container",
            operation_id,
            action,
            result,
            base(),
        );
        node_id.clone_into(&mut on_node.node_id);
        record(&db, on_node).await;
    }
    let plain = list(&db, "/api/audit").await;
    assert!(plain.get("facets").is_none(), "facets without facets=true");
    let body = list(
        &db,
        "/api/audit?facets=true&node_id=node-a&result=failure&limit=1",
    )
    .await;
    // Result applied, node not; the node-less event contributes no node entry.
    assert_eq!(
        facet(&body, "nodes"),
        pairs(&[("node-a", 1), ("node-b", 1)])
    );
    // Node applied, result not.
    assert_eq!(
        facet(&body, "results"),
        pairs(&[("failure", 1), ("success", 1)])
    );
    // Both applied: only op-2 is left.
    assert_eq!(facet(&body, "actions"), pairs(&[("container.remove", 1)]));
}

/// Go: `TestList_Order`
#[tokio::test]
async fn list_order() {
    let db = memory().await;
    let earlier = base() - SignedDuration::from_hours(1);
    record(
        &db,
        event(
            "op-a",
            "alice",
            "service",
            "svc-1",
            "service.restart",
            "success",
            earlier,
        ),
    )
    .await;
    for operation_id in ["op-b", "op-c"] {
        record(
            &db,
            event(
                operation_id,
                "alice",
                "service",
                "svc-1",
                "service.restart",
                "success",
                base(),
            ),
        )
        .await;
    }
    for (target, want) in [
        ("/api/audit", ["op-c", "op-b", "op-a"]),
        ("/api/audit?order=desc", ["op-c", "op-b", "op-a"]),
        ("/api/audit?order=asc", ["op-a", "op-b", "op-c"]),
    ] {
        assert_eq!(operation_ids(&list(&db, target).await), want, "{target}");
    }
}

/// Go: `TestList_OrderPagesThroughEqualTimestamps`
#[tokio::test]
async fn list_order_pages_through_equal_timestamps() {
    let db = memory().await;
    for operation_id in ["op-1", "op-2", "op-3"] {
        record(
            &db,
            event(
                operation_id,
                "alice",
                "service",
                "svc-1",
                "service.restart",
                "success",
                base(),
            ),
        )
        .await;
    }
    for order in ["asc", "desc"] {
        let mut seen = Vec::new();
        for offset in 0..3 {
            let target = format!("/api/audit?limit=1&order={order}&offset={offset}");
            seen.extend(operation_ids(&list(&db, &target).await));
        }
        seen.sort();
        assert_eq!(seen, ["op-1", "op-2", "op-3"], "order={order}");
    }
}

/// Go: `TestList_InvalidOrder_Returns400`
#[tokio::test]
async fn list_invalid_order_returns_400() {
    let db = memory().await;
    assert_eq!(get_list(&db, "/api/audit?order=sideways").await.status, 400);
}

/// Go: `TestList_TerminalCommandNotInResponse`
#[tokio::test]
async fn list_terminal_command_not_in_response() {
    let db = memory().await;
    let mut started = event(
        "op-terminal",
        "alice",
        "container",
        "ctr-1",
        "terminal.start",
        "success",
        base(),
    );
    r#"{"cmd":"mysql -phunter2","shell":"/bin/bash,/bin/sh"}"#.clone_into(&mut started.prev_state);
    started.outcome = Some(Outcome::Terminal(TerminalOutcome {
        event: TerminalEvent::Start,
        node: String::new(),
        custom: true,
        takeover: false,
        duration_ms: 0,
        exit_code: None,
        end_reason: None,
        process_outcome: None,
    }));
    record(&db, started).await;
    let encoded = get_list(&db, "/api/audit").await.body;
    for forbidden in ["mysql -phunter2", "hunter2", "/bin/bash", "/bin/sh"] {
        assert!(
            !encoded.contains(forbidden),
            "{encoded} carries {forbidden}"
        );
    }
    assert!(
        encoded.contains(r#""custom":true"#),
        "{encoded} lost the outcome"
    );
}

/// Go: `TestList_SearchesStoredFieldsAndCountsTheMatches`
#[tokio::test]
async fn list_searches_stored_fields_and_counts_the_matches() {
    let db = memory().await;
    record(
        &db,
        event(
            "op-1",
            "alice",
            "container",
            "3f9c2a71be04",
            "container.restart",
            "success",
            base(),
        ),
    )
    .await;
    record(
        &db,
        event(
            "op-2",
            "bob",
            "container",
            "77aa01bb02cc",
            "container.stop",
            "failure",
            base(),
        ),
    )
    .await;
    record(
        &db,
        event(
            "op-3",
            "alice",
            "service",
            "svc-1",
            "service.restart",
            "success",
            base(),
        ),
    )
    .await;
    // Trimmed and case-insensitive: the box is typed into, not composed.
    let search = "/api/audit?facets=true&limit=1&q=%202A71BE%20";
    let body = list(&db, search).await;
    assert_eq!(total(&body), 1);
    assert_eq!(operation_ids(&body), ["op-1"]);
    assert_eq!(facet(&body, "actions"), pairs(&[("container.restart", 1)]));
    let combined = list(&db, "/api/audit?q=restart&actor=alice&target_type=service").await;
    assert_eq!(operation_ids(&combined), ["op-3"]);
}

/// Go: `TestList_SearchTooLong_Returns400`
#[tokio::test]
async fn list_search_too_long_returns_400() {
    let db = memory().await;
    let too_long = format!("/api/audit?q={}", "x".repeat(201));
    assert_eq!(get_list(&db, &too_long).await.status, 400);
    let at_cap = list(&db, &format!("/api/audit?q={}", "x".repeat(200))).await;
    assert_eq!(total(&at_cap), 0);
    // The cap is on q as sent: surrounding spaces count, although the search is trimmed.
    let padded = format!("/api/audit?q=%20{}%20", "x".repeat(199));
    assert_eq!(get_list(&db, &padded).await.status, 400);
}

/// The rows of the Go run (`zz_portgen_test.go` in `internal/api/audit`).
pub(crate) const GO_SEED: &[&str] = &[
    r#"INSERT INTO audit_events (operation_id, run_id, trigger, actor, target_type, target_id,
       target_name, node_id, action, prev_state, result, error_details, started_at, ended_at,
       outcome)
     VALUES
     ('op-1', NULL, 'manual', 'alice', 'container', 'ctr-1', 'web <1> & "x"', 'node-a',
      'container.restart', '{"status":"running"}', 'success', NULL, '2026-11-17T09:00:00Z',
      '2026-11-17T09:00:01Z',
      '{"kind":"lifecycle","lifecycle":{"op":"remove","objectKind":"container","priorState":"exited"}}'),
     ('op-2', 'run-1', 'schedule', 'scheduler', 'job', 'digest-refresh', NULL, NULL, 'job.run',
      NULL, 'failure', 'line one
line "two", three', '2026-11-17T09:30:00Z', NULL, '{"kind":"run","run":{"scanned":-1}}'),
     ('op-3', NULL, 'api_token', '=cmd|calc', 'service', '-svc-1', '+name', 'node-b',
      'service.restart', NULL, 'failure', 'Cannot connect to tcp://user:secret@host:2376',
      '2026-11-17T09:30:00Z', '2026-11-17T09:30:05Z',
      '{"kind":"reason","reason":{"phase":"cleared","reason":"quarantined"}}'),
     ('op-4', NULL, 'manual', ' bob', 'container', 'ctr-2', ' leading space', 'node-a',
      'container.stop', NULL, 'partial', '@sum', '2026-11-17T10:00:00.5Z', '2026-11-17T10:00:02.75Z',
      '{"kind":"terminal","terminal":{"event":"start","custom":true}}'),
     ('op-5', NULL, 'manual', 'ünïcode ☃', 'node', 'node-a', NULL, 'node-a', 'node.prune', NULL,
      'indeterminate', '	tab', '2026-11-16T23:59:59Z', NULL,
      '{"kind":"error","prune":{"reclaimedBytes":0,"removed":0}}'),
     ('op-6', NULL, 'manual', 'alice', 'container', 'ctr-1', 'web', '', 'container.remove', NULL,
      'success', '', '2026-11-17T11:00:00Z', NULL,
      '{"kind":"error","error":{"code":"timeout"}}')"#,
    r"INSERT INTO action_quarantines (target_type, target_id, operation_id, reason, created_at)
     VALUES
     ('container', 'ctr-1', 'op-1', 'indeterminate_outcome', '2026-11-17T09:00:01Z'),
     ('service', '-svc-1', 'op-3', 'orphaned_intent', '2026-11-17T08:00:00Z')",
];

/// The requests of the Go run, its answers byte for byte, and its last line: what the
/// acknowledgement stored.
pub(crate) const GO_BODIES: &str = include_str!("../testdata/audit_go_bodies.jsonl");

/// What the Go run answered, the audit reads and the quarantine routes alike, the Rust handlers
/// answer over the same rows, request by request and byte for byte. Search rows hold no stored
/// credential: Go matched those against the redacted text (difference 11).
#[tokio::test]
async fn the_reads_answer_as_go_s_did() {
    let db = memory().await;
    seed(&db, GO_SEED).await;
    let audit = handler(&db);
    let quarantines = crate::api::quarantines::tests::handler(&db);
    let (rows, _) = GO_BODIES
        .trim_end()
        .rsplit_once('\n')
        .expect("the bodies and the stored row");
    for want in go_bodies(rows) {
        let (method, target) = want.path.split_once(' ').expect("METHOD target");
        let (path, query) = split_target(target);
        let response = match (method, path) {
            ("GET", "/api/audit") => audit.list(query).await,
            ("GET", "/api/audit/export") => audit.export(query).await,
            ("GET", "/api/quarantines") => quarantines.list().await,
            ("POST", acknowledge) => {
                let parts: Vec<&str> = acknowledge.split('/').collect();
                quarantines.acknowledge(None, parts[3], parts[4]).await
            }
            ("GET", read_one) => {
                let operation_id = read_one.trim_start_matches("/api/audit/");
                audit.get(operation_id).await
            }
            _ => panic!("unexpected request {}", want.path),
        };
        assert_go_body(&read(response).await, &want);
    }
}

/// Every request of the Go run answers through the router as the contract says: `checked`
/// refuses any answer `api/openapi.yaml` does not document, the CSV and NDJSON downloads and
/// every 400 included.
#[tokio::test]
async fn the_reads_answer_as_the_contract_says() {
    use crate::http::auth::Authenticator;
    use crate::http::router::tests::{call, checked};
    use crate::http::router::{App, TableOptions, route_table};

    // The spec's operation and run IDs are UUIDs, which the Go run's short names are not.
    let uuids = |text: &str| {
        (1..=6).fold(
            text.replace("run-1", "11111111-1111-4111-8111-111111111111"),
            |text, n| {
                text.replace(
                    &format!("op-{n}"),
                    &format!("00000000-0000-4000-8000-00000000000{n}"),
                )
            },
        )
    };
    let db = memory().await;
    for statement in GO_SEED {
        sqlx::query(sqlx::AssertSqlSafe(uuids(statement)))
            .execute(&db)
            .await
            .expect("seed");
    }
    let router = checked(App::new(
        route_table(&TableOptions::default()),
        Authenticator::None,
        crate::api::Services::for_tests(db, crate::http::body::DEADLINE),
    ));
    let (rows, _) = GO_BODIES
        .trim_end()
        .rsplit_once('\n')
        .expect("the bodies and the stored row");
    for want in go_bodies(rows) {
        let (method, target) = want.path.split_once(' ').expect("METHOD target");
        let answer = call(&router, method, &uuids(target)).await;
        assert_eq!(answer.status.as_u16(), want.status, "{}", want.path);
    }
}
