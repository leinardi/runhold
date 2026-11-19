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
