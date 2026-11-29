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

//! The timeline (`timeline_test.go`).

use serde_json::Value;
use sqlx::SqlitePool;

use super::{exec, handler, seed_node, seed_service, seed_transition};
use crate::api::testing::read;
use crate::db::testing::memory;

/// One row in every lane (`seedTimelineFixture`): a node and agent pair for the hostnames, a
/// rolling-back service, a failed task, an audit entry, a Docker event and a dispatch.
async fn seed_fixture(db: &SqlitePool) {
    seed_node(db, "node-1", "pollux").await;
    exec(
        db,
        "INSERT INTO agents (agent_id, token_hash, hostname, os, arch, engine_version, \
         enrolled_at) VALUES ('agent-1', 'hash', 'pollux', 'linux', 'amd64', '27.0.0', \
         '2026-01-01T00:00:00Z')",
    )
    .await;
    seed_service(
        db,
        "svc-1",
        "web",
        "nginx:1.27",
        &[
            ("update_state", "'rollback_started'"),
            ("update_msg", "'update paused: task failed'"),
            ("update_started_at", "'2026-01-02T15:04:00Z'"),
        ],
    )
    .await;
    exec(
        db,
        "INSERT INTO tasks (task_id, service_id, node_id, slot, image_ref, current_state, \
         desired_state, error, collected_at, started_at, finished_at) VALUES ('task-1', 'svc-1', \
         'node-1', 2, 'nginx:1.27', 'failed', 'shutdown', 'healthcheck failed', \
         '2026-01-02T15:04:35Z', '2026-01-02T15:04:10Z', '2026-01-02T15:04:30Z')",
    )
    .await;
    exec(
        db,
        "INSERT INTO audit_events (operation_id, trigger, actor, target_type, target_id, node_id, \
         action, result, started_at) VALUES ('op-1', 'manual', 'roberto', 'service', 'svc-1', \
         'node-1', 'service_restart', 'success', '2026-01-02T15:03:00Z')",
    )
    .await;
    exec(
        db,
        r#"INSERT INTO docker_events (agent_id, type, action, actor_id, actor_name, service_id,
           container_id, scope, attributes_json, occurred_at, received_at) VALUES ('agent-1',
           'container', 'die', 'cnt-1', 'web.2.abc', 'svc-1', 'cnt-1', 'swarm',
           '{"exitCode":"137"}', '2026-01-02T15:04:20.000000000Z', '2026-01-02T15:04:21.000000000Z')"#,
    )
    .await;
    seed_dispatch(
        db,
        "service.rolled_back",
        "service",
        "2026-01-02T15:04:25.000000000Z",
    )
    .await;
}

async fn seed_dispatch(db: &SqlitePool, event: &str, target_type: &str, at: &str) {
    sqlx::query(
        "INSERT INTO notification_dispatches (event, severity, target_type, target_id, channel, \
         outcome, error_class, summary, dispatched_at) VALUES (?, 'warning', ?, 'svc-1', \
         'webhook', 'success', '', 'web rolled back', ?)",
    )
    .bind(event)
    .bind(target_type)
    .bind(at)
    .execute(db)
    .await
    .expect("seed dispatch");
}

/// A raw audit row, bypassing the insert site's redaction as rows stored before it did
/// (`insertRawAuditEvent`, `insertRawTimelineOutcome`).
async fn seed_raw_audit(
    db: &SqlitePool,
    operation_id: &str,
    result: &str,
    error_details: &str,
    started_at: &str,
    outcome: Option<&str>,
) {
    sqlx::query(
        "INSERT INTO audit_events (operation_id, trigger, actor, target_type, target_id, action, \
         result, error_details, started_at, outcome) VALUES (?, 'manual', 'roberto', 'service', \
         'svc-1', 'service.restart', ?, ?, ?, ?)",
    )
    .bind(operation_id)
    .bind(result)
    .bind(error_details)
    .bind(started_at)
    .bind(outcome)
    .execute(db)
    .await
    .expect("seed audit row");
}

/// `GET /api/services/svc-1/timeline` with `query`, answered 200 (`getTimeline`).
async fn timeline(db: &SqlitePool, query: Option<&str>) -> Vec<Value> {
    let answer = read(handler(db).timeline("svc-1", query).await).await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    let body = answer.json();
    let items = body["items"].as_array().expect("items").clone();
    assert_eq!(body["total"], items.len());
    items
}

/// The audit entry of `operation_id` (`timelineRow`).
fn row<'items>(items: &'items [Value], operation_id: &str) -> &'items Value {
    let id = format!("audit:{operation_id}");
    items
        .iter()
        .find(|item| item["id"] == id.as_str())
        .unwrap_or_else(|| panic!("no audit entry for {operation_id} in {items:?}"))
}

fn of_source<'items>(items: &'items [Value], source: &str) -> Vec<&'items Value> {
    items
        .iter()
        .filter(|item| item["source"] == source)
        .collect()
}

/// Go: `TestServicesTimeline_NotFound`
#[tokio::test]
async fn services_timeline_not_found() {
    let db = memory().await;
    let answer = read(handler(&db).timeline("nonexistent", None).await).await;
    assert_eq!(answer.status, 404);
}

/// Go: `TestServicesTimeline_MergesAllLanes`
#[tokio::test]
async fn services_timeline_merges_all_lanes() {
    let db = memory().await;
    seed_fixture(&db).await;
    let items = timeline(&db, None).await;
    for source in ["audit", "task", "docker", "swarm", "notify"] {
        assert!(
            !of_source(&items, source).is_empty(),
            "{source} missing: {items:?}"
        );
    }
    let stamps: Vec<jiff::Timestamp> = items
        .iter()
        .map(|item| item["at"].as_str().expect("at").parse().expect("RFC 3339"))
        .collect();
    assert!(
        stamps.windows(2).all(|pair| pair[0] >= pair[1]),
        "newest first: {items:?}"
    );
    assert_eq!(
        of_source(&items, "task")[0]["node"],
        "pollux",
        "hostname, not node ID"
    );
    assert_eq!(
        of_source(&items, "docker")[0]["node"],
        "pollux",
        "hostname, not agent ID"
    );
    assert_eq!(of_source(&items, "swarm")[0]["kind"], "danger");
}

/// Go: `TestServicesTimeline_SwarmLaneShowsFullRolloutHistory`
#[tokio::test]
async fn services_timeline_swarm_lane_shows_full_rollout_history() {
    let db = memory().await;
    seed_fixture(&db).await;
    let steps = [
        ("updating", "", "", 0),
        ("paused", "updating", "task failed", 2),
        ("rollback_started", "paused", "", 4),
        ("rollback_completed", "rollback_started", "", 6),
    ];
    for (state, previous, message, minutes) in steps {
        seed_transition(&db, "svc-1", state, previous, message, minutes).await;
    }
    let items = timeline(&db, None).await;
    let actions: Vec<&str> = of_source(&items, "swarm")
        .into_iter()
        .map(|item| item["action"].as_str().expect("an action"))
        .collect();
    assert_eq!(
        actions,
        [
            "rollback_completed",
            "rollback_started",
            "paused",
            "updating"
        ]
    );
}

/// Go: `TestServicesTimeline_AuditLaneScopedByTargetType`
#[tokio::test]
async fn services_timeline_audit_lane_scoped_by_target_type() {
    let db = memory().await;
    seed_fixture(&db).await;
    exec(
        &db,
        "INSERT INTO audit_events (operation_id, trigger, actor, target_type, target_id, action, \
         result, started_at) VALUES ('op-node-collision', 'manual', 'roberto', 'node', 'svc-1', \
         'node_drain', 'success', '2026-01-02T15:04:55Z')",
    )
    .await;
    let items = timeline(&db, None).await;
    assert!(
        !items.iter().any(|item| item["action"] == "node_drain"),
        "a node-scoped audit event leaked: {items:?}"
    );
}

/// Go: `TestServicesTimeline_AuditLaneRedactsStoredCredentials`
#[tokio::test]
async fn services_timeline_audit_lane_redacts_stored_credentials() {
    let db = memory().await;
    seed_fixture(&db).await;
    seed_raw_audit(
        &db,
        "op-raw-credential",
        "failure",
        "Cannot connect to the Docker daemon at tcp://user:secret@host:2376",
        "2026-01-02T15:04:50Z",
        None,
    )
    .await;
    let items = timeline(&db, None).await;
    let summaries: Vec<&str> = of_source(&items, "audit")
        .into_iter()
        .map(|item| item["summary"].as_str().unwrap_or_default())
        .collect();
    assert!(
        !summaries.iter().any(|summary| summary.contains("secret")),
        "{summaries:?}"
    );
    assert!(
        summaries
            .iter()
            .any(|summary| summary.contains("tcp://***@host:2376")),
        "{summaries:?}"
    );
}

/// Go: `TestServicesTimeline_NotifyLaneScopedByTargetType`
#[tokio::test]
async fn services_timeline_notify_lane_scoped_by_target_type() {
    let db = memory().await;
    seed_fixture(&db).await;
    seed_dispatch(
        &db,
        "agent.offline",
        "agent",
        "2026-01-02T15:04:50.000000000Z",
    )
    .await;
    let items = timeline(&db, None).await;
    assert!(
        !items.iter().any(|item| item["action"] == "agent.offline"),
        "an agent-scoped notification leaked: {items:?}"
    );
}

/// Go: `TestServicesTimeline_LimitApplies`
#[tokio::test]
async fn services_timeline_limit_applies() {
    let db = memory().await;
    seed_fixture(&db).await;
    let items = timeline(&db, Some("limit=1")).await;
    assert_eq!(items.len(), 1);
    // The newest fixture entry is the task failure at 15:04:30Z.
    assert_eq!(items[0]["source"], "task");
    assert_eq!(items[0]["action"], "failed");
}

/// Go: `TestServicesTimeline_TaskLaneKeepsNewestTransitions`
#[tokio::test]
async fn services_timeline_task_lane_keeps_newest_transitions() {
    let db = memory().await;
    seed_service(&db, "svc-1", "web", "nginx:1.27", &[]).await;
    for (index, finished) in [
        "2026-01-02T15:00:00Z",
        "2026-01-02T15:10:00Z",
        "2026-01-02T15:20:00Z",
    ]
    .into_iter()
    .enumerate()
    {
        exec(
            &db,
            &format!(
                "INSERT INTO tasks (task_id, service_id, image_ref, current_state, desired_state, \
                 collected_at, finished_at) VALUES ('task-{index}', 'svc-1', 'nginx:1.27', \
                 'shutdown', 'shutdown', '2026-01-02T15:30:00Z', '{finished}')"
            ),
        )
        .await;
    }
    let items = timeline(&db, Some("limit=1")).await;
    assert_eq!(items.len(), 1);
    assert_eq!(items[0]["at"], "2026-01-02T15:20:00Z");
}

/// Go: `TestServicesTimeline_AuditLaneCarriesOutcome`
#[tokio::test]
async fn services_timeline_audit_lane_carries_outcome() {
    let db = memory().await;
    seed_fixture(&db).await;
    seed_raw_audit(
        &db,
        "op-outcome",
        "success",
        "",
        "2026-01-02T15:04:52Z",
        Some(r#"{"kind":"lifecycle","lifecycle":{"op":"restart","objectKind":"service","mode":"rolling"}}"#),
    )
    .await;
    let items = timeline(&db, None).await;
    assert_eq!(
        row(&items, "op-outcome")["outcome"]["lifecycle"]["mode"],
        "rolling"
    );
}

/// Go: `TestServicesTimeline_OutcomeReplacesErrorInSummary`
#[tokio::test]
async fn services_timeline_outcome_replaces_error_in_summary() {
    let db = memory().await;
    seed_fixture(&db).await;
    seed_raw_audit(
        &db,
        "op-outcome-and-error",
        "success",
        "context deadline exceeded",
        "2026-01-02T15:04:52Z",
        Some(r#"{"kind":"error","error":{"code":"timeout"}}"#),
    )
    .await;
    let items = timeline(&db, None).await;
    let entry = row(&items, "op-outcome-and-error");
    assert!(entry["outcome"]["error"].is_object(), "{entry}");
    assert!(
        !entry["summary"]
            .as_str()
            .unwrap_or_default()
            .contains("context deadline exceeded"),
        "{entry}"
    );
    // Without a phrase, the error is still the only detail there is.
    seed_raw_audit(
        &db,
        "op-error-only",
        "failure",
        "context deadline exceeded",
        "2026-01-02T15:04:50Z",
        None,
    )
    .await;
    let items = timeline(&db, None).await;
    let bare = row(&items, "op-error-only");
    assert!(
        bare["summary"]
            .as_str()
            .unwrap_or_default()
            .contains("context deadline exceeded"),
        "{bare}"
    );
}

/// Go: `TestServicesTimeline_InvalidOutcomeOmitted`
#[tokio::test]
async fn services_timeline_invalid_outcome_omitted() {
    let cases = [
        ("a bare JSON string", r#""secret""#),
        (
            "a kind and a mismatched arm",
            r#"{"kind":"digest","lifecycle":{"op":"restart","objectKind":"service"}}"#,
        ),
        (
            "an agent-supplied error code of prose",
            r#"{"kind":"error","error":{"code":"tcp://user:pw@host failed"}}"#,
        ),
        (
            "a negative count",
            r#"{"kind":"run","run":{"scanned":-1,"updated":0,"skipped":0,"failed":0}}"#,
        ),
        (
            "a malformed digest",
            r#"{"kind":"digest","digest":{"change":"refreshed","to":"sha256:nope"}}"#,
        ),
        ("truncated JSON", r#"{"kind":"run","run":{"#),
    ];
    for (index, (name, stored)) in cases.into_iter().enumerate() {
        let db = memory().await;
        seed_fixture(&db).await;
        let operation_id = format!("op-invalid-{index}");
        seed_raw_audit(
            &db,
            &operation_id,
            "success",
            "",
            "2026-01-02T15:04:52Z",
            Some(stored),
        )
        .await;
        let items = timeline(&db, None).await;
        assert!(
            row(&items, &operation_id).get("outcome").is_none(),
            "{name}"
        );
    }
}

/// Go: `TestServicesTimeline_IndeterminateKind`
#[tokio::test]
async fn services_timeline_indeterminate_kind() {
    let db = memory().await;
    seed_fixture(&db).await;
    exec(
        &db,
        "INSERT INTO audit_events (operation_id, trigger, actor, target_type, target_id, action, \
         result, started_at) VALUES ('op-indeterminate', 'manual', 'roberto', 'service', 'svc-1', \
         'service.restart', 'indeterminate', '2026-01-02T15:04:53Z')",
    )
    .await;
    let items = timeline(&db, None).await;
    let entry = row(&items, "op-indeterminate");
    assert_eq!(entry["kind"], "info");
    // The result travels with the entry because the phrase depends on it.
    assert_eq!(entry["result"], "indeterminate");
}

/// Go: `TestServicesTimeline_ResultOnlyOnTheAuditLane`
#[tokio::test]
async fn services_timeline_result_only_on_the_audit_lane() {
    let db = memory().await;
    seed_fixture(&db).await;
    for item in timeline(&db, None).await {
        if item["source"] != "audit" {
            assert!(item.get("result").is_none(), "{item}");
        }
    }
}

/// Go: `TestServicesTimeline_RolloutSummaryDropsARepeatedState`
#[tokio::test]
async fn services_timeline_rollout_summary_drops_a_repeated_state() {
    let db = memory().await;
    seed_fixture(&db).await;
    let steps = [
        ("updating", "update in progress"),
        (
            "paused",
            "update paused due to failure or early termination of task abc123",
        ),
        ("completed", "Update completed."),
        ("rollback_completed", "update rolled back"),
    ];
    for (minutes, (state, message)) in (0..).zip(steps) {
        seed_transition(&db, "svc-1", state, "", message, minutes).await;
    }
    let items = timeline(&db, None).await;
    let summary = |action: &str| {
        of_source(&items, "swarm")
            .into_iter()
            .find(|item| item["action"] == action)
            .map_or_else(
                || panic!("no {action} row"),
                |item| item["summary"].as_str().unwrap_or_default().to_owned(),
            )
    };
    assert_eq!(summary("updating"), "");
    assert_eq!(
        summary("paused"),
        "update paused due to failure or early termination of task abc123"
    );
    assert_eq!(summary("completed"), "");
    assert_eq!(summary("rollback_completed"), "");
}

/// Go: `TestServicesTimeline_FallbackRolloutSummaryDropsARepeatedState`
#[tokio::test]
async fn services_timeline_fallback_rollout_summary_drops_a_repeated_state() {
    let db = memory().await;
    seed_fixture(&db).await;
    exec(
        &db,
        "UPDATE services SET update_state = 'completed', update_msg = 'update completed', \
         update_started_at = '2026-01-02T15:04:00Z', update_completed_at = \
         '2026-01-02T15:06:00Z' WHERE service_id = 'svc-1'",
    )
    .await;
    let items = timeline(&db, None).await;
    let completed: Vec<&Value> = of_source(&items, "swarm")
        .into_iter()
        .filter(|item| item["action"] == "completed")
        .collect();
    assert!(
        !completed.is_empty(),
        "the fallback path produced no completed row"
    );
    for item in completed {
        assert!(item.get("summary").is_none(), "{item}");
    }
}

/// A global service's or a job's task has no slot, so its rows name it `service.<task ID prefix>`,
/// as the console's Instances rows do, rather than by a bare task ID (QA-157).
#[tokio::test]
async fn services_timeline_names_a_task_without_a_slot_by_its_id_prefix() {
    let db = memory().await;
    seed_fixture(&db).await;
    exec(
        &db,
        "INSERT INTO tasks (task_id, service_id, node_id, slot, image_ref, current_state, \
         desired_state, collected_at, started_at) VALUES ('d2zx0znyabcdefghijklmnopq', 'svc-1', \
         'node-1', NULL, 'nginx:1.27', 'running', 'running', '2026-01-02T15:05:35Z', \
         '2026-01-02T15:05:10Z')",
    )
    .await;
    let items = timeline(&db, None).await;
    let summaries: Vec<&str> = of_source(&items, "task")
        .into_iter()
        .map(|item| item["summary"].as_str().expect("a summary"))
        .collect();
    assert!(
        summaries.contains(&"web.d2zx0znyabcd"),
        "the slot-less task by its prefix: {summaries:?}"
    );
    assert!(
        summaries.iter().any(|summary| summary.starts_with("web.2")),
        "a slotted task keeps its slot: {summaries:?}"
    );
}
