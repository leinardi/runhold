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
use jiff::Timestamp;

use super::*;
use crate::db::testing::memory;

fn row(operation_id: &str, started_at: Timestamp) -> NewAuditEvent<'_> {
    NewAuditEvent {
        operation_id,
        run_id: None,
        trigger: "manual",
        actor: "admin",
        target_type: "service",
        target_id: "svc-abc",
        target_name: None,
        node_id: None,
        action: "restart",
        prev_state: None,
        result: "success",
        error_details: None,
        started_at,
        ended_at: None,
        outcome: None,
    }
}

/// Go: `TestInsertAndListAuditEvents`
#[tokio::test]
async fn insert_and_list_audit_events() {
    let pool = memory().await;
    let now: Timestamp = "2026-03-01T10:20:30Z".parse().unwrap();

    insert_audit_event(&pool, &row("test-op-id-123", now))
        .await
        .unwrap();

    let events = list_audit_events(&pool, 10, 0).await.unwrap();
    assert_eq!(events.len(), 1);
    assert_eq!(events[0].operation_id, "test-op-id-123");
    assert_eq!(events[0].actor, "admin");
    assert_eq!(events[0].started_at, now);
    let by_operation = get_audit_event_by_operation_id(&pool, "test-op-id-123")
        .await
        .unwrap();
    assert_eq!(by_operation.as_ref(), events.first());
}

/// Go: `TestInsertAuditEvent_RedactsURLUserinfo`
#[tokio::test]
async fn insert_audit_event_redacts_url_userinfo() {
    let pool = memory().await;
    let mut event = row("op-credential", "2026-03-01T10:20:30Z".parse().unwrap());
    event.target_type = "container";
    event.target_id = "ctr-1";
    event.action = "container.restart";
    event.result = "failure";
    event.error_details =
        Some("Cannot connect to the Docker daemon at tcp://user:secret@host:2376");

    insert_audit_event(&pool, &event).await.unwrap();

    let events = list_audit_events(&pool, 10, 0).await.unwrap();
    assert_eq!(events.len(), 1);
    let stored = events[0].error_details.as_deref().unwrap_or_default();
    assert!(
        !stored.contains("secret"),
        "credential stored verbatim: {stored:?}"
    );
    assert!(
        stored.contains("tcp://***@host:2376"),
        "error_details = {stored:?}, want the redacted host kept"
    );
}

/// Go: `TestListAuditEventsFiltered_ScansEveryColumn`
#[tokio::test]
async fn list_audit_events_filtered_scans_every_column() {
    let pool = memory().await;
    let started_at: Timestamp = "2026-03-04T09:30:00Z".parse().unwrap();
    let ended_at = started_at + jiff::SignedDuration::from_mins(1);
    let event = NewAuditEvent {
        operation_id: "op-every-column",
        run_id: Some("run-1"),
        trigger: "schedule",
        actor: "scheduler",
        target_type: "container",
        target_id: "ctr-1",
        target_name: Some("api"),
        node_id: Some("node-1"),
        action: "container.restart",
        prev_state: Some(r#"{"status":"running"}"#),
        result: "failure",
        error_details: Some("container is not running"),
        started_at,
        ended_at: Some(ended_at),
        outcome: Some(r#"{"kind":"error","error":{"code":"conflict"}}"#),
    };
    insert_audit_event(&pool, &event).await.unwrap();

    let page = Page {
        order: Order::NewestFirst,
        limit: 10,
        offset: 0,
    };
    let events = list_audit_events_filtered(&pool, &AuditFilter::default(), page)
        .await
        .unwrap();
    assert_eq!(events.len(), 1);
    let got = &events[0];
    assert_eq!(got.operation_id, event.operation_id);
    assert_eq!(got.run_id.as_deref(), event.run_id);
    assert_eq!(got.trigger, event.trigger);
    assert_eq!(got.actor, event.actor);
    assert_eq!(got.target_type, event.target_type);
    assert_eq!(got.target_id, event.target_id);
    assert_eq!(got.target_name.as_deref(), event.target_name);
    assert_eq!(got.node_id.as_deref(), event.node_id);
    assert_eq!(got.action, event.action);
    assert_eq!(got.prev_state.as_deref(), event.prev_state);
    assert_eq!(got.result, event.result);
    assert_eq!(got.error_details.as_deref(), event.error_details);
    assert_eq!(got.outcome.as_deref(), event.outcome);
    assert_eq!(got.started_at, started_at);
    assert_eq!(got.ended_at, Some(ended_at));
    assert_ne!(got.id, 0, "the row's rowid");
}

/// One audit event whose stored fields the search reads (`insertSearchable`).
async fn insert_searchable(
    pool: &sqlx::SqlitePool,
    operation_id: &str,
    target_id: &str,
    error: &str,
) {
    let target_name = format!("api-{operation_id}");
    let event = NewAuditEvent {
        operation_id,
        run_id: None,
        trigger: "manual",
        actor: "Admin",
        target_type: "container",
        target_id,
        target_name: Some(&target_name),
        node_id: None,
        action: "container.restart",
        prev_state: None,
        result: "failure",
        error_details: (!error.is_empty()).then_some(error),
        started_at: "2026-10-17T09:00:00Z".parse().unwrap(),
        ended_at: None,
        outcome: None,
    };
    insert_audit_event(pool, &event).await.unwrap();
}

/// One search answered the three ways the API asks it, the page, its total and the facet
/// counts, which must agree (`searchAll`); the matched operations, sorted.
async fn search_all(pool: &sqlx::SqlitePool, query: &str) -> Vec<String> {
    let filter = AuditFilter {
        query: query.to_owned(),
        ..AuditFilter::default()
    };
    let page = Page {
        order: Order::NewestFirst,
        limit: 100,
        offset: 0,
    };
    let events = list_audit_events_filtered(pool, &filter, page)
        .await
        .unwrap();
    let total = count_audit_events_filtered(pool, &filter).await.unwrap();
    let action_total: i64 = count_audit_event_facets(pool, &filter)
        .await
        .unwrap()
        .iter()
        .filter(|count| count.facet == Facet::Action)
        .map(|count| count.count)
        .sum();
    let listed = i64::try_from(events.len()).unwrap();
    assert!(
        total == listed && action_total == total,
        "search {query:?}: list {listed}, count {total}, action facet {action_total}"
    );
    let mut ids: Vec<String> = events.into_iter().map(|event| event.operation_id).collect();
    ids.sort();
    ids
}

/// Go: `TestAuditSearch_MatchesStoredFieldsCaseInsensitively`
#[tokio::test]
async fn audit_search_matches_stored_fields_case_insensitively() {
    let pool = memory().await;
    insert_searchable(&pool, "op-a", "3f9c2a71be04d5e6", "").await;
    insert_searchable(
        &pool,
        "op-b",
        "77aa01bb02cc03dd",
        "engine said: no such container",
    )
    .await;
    let cases: [(&str, &[&str]); 9] = [
        ("", &["op-a", "op-b"]),
        ("2a71be", &["op-a"]),
        ("3F9C", &["op-a"]),
        ("admin", &["op-a", "op-b"]),
        ("api-op-b", &["op-b"]),
        ("op-a", &["op-a"]),
        ("NO SUCH", &["op-b"]),
        ("container.rest", &["op-a", "op-b"]),
        ("nothing matches this", &[]),
    ];
    for (query, want) in cases {
        assert_eq!(search_all(&pool, query).await, want, "search {query:?}");
    }
}

/// Go: `TestAuditSearch_TreatsWildcardsLiterally`
#[tokio::test]
async fn audit_search_treats_wildcards_literally() {
    let pool = memory().await;
    insert_searchable(&pool, "op-pct", "ctr-1", "disk 50% full").await;
    insert_searchable(&pool, "op-plain", "ctr-2", "disk 500 MB free").await;
    insert_searchable(&pool, "op-under", "ctr-3", "bad name a_b").await;
    insert_searchable(&pool, "op-slash", "ctr-4", r"path C:\data").await;
    let cases: [(&str, &[&str]); 5] = [
        ("50%", &["op-pct"]),
        ("%", &["op-pct"]),
        ("a_b", &["op-under"]),
        (r"\", &["op-slash"]),
        (r"C:\d", &["op-slash"]),
    ];
    for (query, want) in cases {
        assert_eq!(search_all(&pool, query).await, want, "search {query:?}");
    }
}

/// Go: `TestAuditSearch_ReadsErrorTextRedacted`. Go stored the credential raw, as a row from
/// before its insert site redacted, and redacted it in the query; every row the Rust controller
/// stores went through the insert, which redacts (difference 11), so the row is written there.
#[tokio::test]
async fn audit_search_reads_error_text_redacted() {
    let pool = memory().await;
    let mut event = row("op-legacy", "2026-10-17T09:00:00Z".parse().unwrap());
    event.target_type = "node";
    event.target_id = "n1";
    event.action = "node.prune";
    event.result = "failure";
    event.error_details = Some("Cannot connect to tcp://deploy:hunter2@10.0.0.5:2376");
    insert_audit_event(&pool, &event).await.unwrap();
    assert!(
        search_all(&pool, "hunter2").await.is_empty(),
        "a search for the stored password matched"
    );
    assert_eq!(search_all(&pool, "cannot connect").await, ["op-legacy"]);
}
