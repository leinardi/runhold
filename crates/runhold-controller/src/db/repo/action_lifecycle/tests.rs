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
//! No Go test covers these queries directly: `internal/dispatcher`'s lifecycle tests drive them
//! through the dispatcher, as `crate::dispatcher`'s do. These pin the primitives themselves.

use jiff::Timestamp;

use super::*;
use crate::db::repo::ops_workset::RolloutSettled;
use crate::db::testing::memory;

fn at(text: &str) -> Timestamp {
    text.parse().expect("a test timestamp")
}

fn intent(operation_id: &str, started_at: Timestamp) -> ActionIntent {
    ActionIntent {
        operation_id: operation_id.to_owned(),
        trigger: "manual".to_owned(),
        actor: "admin".to_owned(),
        target_type: "service".to_owned(),
        target_id: "svc-1".to_owned(),
        target_name: Some("web".to_owned()),
        node_id: None,
        action: "service.restart".to_owned(),
        prev_state: None,
        run_id: None,
        started_at,
        params: None,
    }
}

fn settled(operation_id: &str) -> NewAuditEvent<'_> {
    NewAuditEvent {
        operation_id,
        run_id: None,
        trigger: "manual",
        actor: "admin",
        target_type: "service",
        target_id: "svc-1",
        target_name: Some("web"),
        node_id: None,
        action: "service.restart",
        prev_state: None,
        result: "indeterminate",
        error_details: None,
        started_at: at("2026-03-01T10:00:00Z"),
        ended_at: Some(at("2026-03-01T10:00:05Z")),
        outcome: None,
    }
}

fn quarantine(operation_id: &str) -> ActionQuarantine {
    ActionQuarantine {
        target_type: "service".to_owned(),
        target_id: "svc-1".to_owned(),
        operation_id: operation_id.to_owned(),
        reason: "indeterminate_outcome".to_owned(),
        created_at: at("2026-03-01T10:00:05Z"),
    }
}

/// The unique target index makes a second intent on one target the busy refusal.
#[tokio::test]
async fn a_second_intent_on_one_target_is_busy() {
    let pool = memory().await;
    let first = intent("op-1", at("2026-03-01T10:00:00Z"));
    acquire_action_intent(&pool, &first).await.unwrap();

    let refused = acquire_action_intent(&pool, &intent("op-2", at("2026-03-01T10:00:01Z"))).await;
    assert!(matches!(refused, Err(AcquireError::Busy)), "{refused:?}");
    let held = get_action_intent_by_target(&pool, "service", "svc-1")
        .await
        .unwrap();
    assert_eq!(held, Some(first));
}

/// The sweep reads only intents older than its cutoff, oldest first.
#[tokio::test]
async fn expired_intents_list_oldest_first() {
    let pool = memory().await;
    let mut later = intent("op-later", at("2026-03-01T10:00:02Z"));
    later.target_id = "svc-2".to_owned();
    let mut fresh = intent("op-fresh", at("2026-03-01T10:30:00Z"));
    fresh.target_id = "svc-3".to_owned();
    acquire_action_intent(&pool, &later).await.unwrap();
    acquire_action_intent(&pool, &fresh).await.unwrap();
    acquire_action_intent(&pool, &intent("op-early", at("2026-03-01T10:00:01Z")))
        .await
        .unwrap();

    let expired = list_expired_action_intents(&pool, at("2026-03-01T10:15:00Z"))
        .await
        .unwrap();
    let ids: Vec<&str> = expired
        .iter()
        .map(|row| row.operation_id.as_str())
        .collect();
    assert_eq!(ids, ["op-early", "op-later"]);
}

/// Settling claims the intent once: the second settler appends nothing, and the first quarantine
/// stands.
#[tokio::test]
async fn settle_claims_the_intent_exactly_once() {
    let pool = memory().await;
    acquire_action_intent(&pool, &intent("op-1", at("2026-03-01T10:00:00Z")))
        .await
        .unwrap();

    assert!(
        settle_action(
            &pool,
            &settled("op-1"),
            Some(&quarantine("op-1")),
            RolloutSettled::None
        )
        .await
        .unwrap()
    );
    assert!(
        !settle_action(
            &pool,
            &settled("op-1"),
            Some(&quarantine("op-other")),
            RolloutSettled::None
        )
        .await
        .unwrap(),
        "a second settle claims nothing"
    );

    assert_eq!(
        get_action_intent_by_target(&pool, "service", "svc-1")
            .await
            .unwrap(),
        None,
        "the lease is released"
    );
    assert_eq!(
        audit_events::list_audit_events(&pool, 10, 0)
            .await
            .unwrap()
            .len(),
        1
    );
    let blocked = get_action_quarantine(&pool, "service", "svc-1")
        .await
        .unwrap();
    assert_eq!(blocked, Some(quarantine("op-1")));

    // A quarantined target takes no new lease.
    assert!(matches!(
        acquire_action_intent(&pool, &intent("op-2", at("2026-03-01T11:00:00Z"))).await,
        Err(AcquireError::Quarantined)
    ));
    // A later operation's quarantine does not replace the earliest unresolved one: an intent
    // that held its lease before the quarantine, seeded directly, settles into it.
    sqlx::query(
        "INSERT INTO action_intents (operation_id, trigger, actor, target_type, target_id, \
         action, started_at) VALUES ('op-2', 'manual', 'roberto', 'service', 'svc-1', \
         'service.restart', '2026-03-01T11:00:00Z')",
    )
    .execute(&pool)
    .await
    .unwrap();
    assert!(
        settle_action(
            &pool,
            &settled("op-2"),
            Some(&quarantine("op-2")),
            RolloutSettled::None
        )
        .await
        .unwrap()
    );
    let blocked = get_action_quarantine(&pool, "service", "svc-1")
        .await
        .unwrap();
    assert_eq!(blocked.map(|row| row.operation_id), Some("op-1".to_owned()));
}

/// A failed append rolls the claim back: the intent stays for the sweep.
#[tokio::test]
async fn a_failed_append_keeps_the_intent() {
    let pool = memory().await;
    acquire_action_intent(&pool, &intent("op-1", at("2026-03-01T10:00:00Z")))
        .await
        .unwrap();
    // An audit row already carrying the operation ID makes the append fail on its unique index.
    audit_events::insert_audit_event(&pool, &settled("op-1"))
        .await
        .unwrap();

    let failed = settle_action(&pool, &settled("op-1"), None, RolloutSettled::None).await;
    assert!(
        matches!(failed, Err(SettleError::Append { .. })),
        "{failed:?}"
    );
    assert!(
        get_action_intent_by_target(&pool, "service", "svc-1")
            .await
            .unwrap()
            .is_some()
    );
}
/// A digest refresh's parameters are kept only once its request was sent, not with its lease,
/// and read back; an intent without them, and a column that does not parse, read as absent.
#[tokio::test]
async fn an_intent_keeps_its_params() {
    let pool = memory().await;
    let params = IntentParams {
        digest: "sha256:new".to_owned(),
        expected_ref: "docker.io/library/nginx:latest".to_owned(),
    };
    let with = ActionIntent {
        params: Some(params.clone()),
        ..intent("op-1", at("2026-03-01T10:00:00Z"))
    };
    acquire_action_intent(&pool, &with).await.unwrap();
    let leased = get_action_intent_by_target(&pool, "service", "svc-1")
        .await
        .unwrap()
        .expect("the intent");
    assert_eq!(
        leased.params, None,
        "a lease alone is no evidence of a send"
    );
    assert!(record_intent_sent(&pool, "op-1", &params).await.unwrap());
    let read = get_action_intent_by_target(&pool, "service", "svc-1")
        .await
        .unwrap()
        .expect("the intent");
    assert_eq!(read.params, Some(params.clone()));
    let expired = list_expired_action_intents(&pool, at("2026-03-01T11:00:00Z"))
        .await
        .unwrap();
    assert_eq!(expired[0].params, Some(params));
    sqlx::query("UPDATE action_intents SET params = '{not json'")
        .execute(&pool)
        .await
        .unwrap();
    let read = get_action_intent_by_target(&pool, "service", "svc-1")
        .await
        .unwrap()
        .expect("the intent");
    assert_eq!(read.params, None, "a malformed column reads as absent");
}

#[test]
fn params_without_a_digest_or_a_reference_read_as_absent() {
    assert_eq!(IntentParams::from_column(None), None);
    assert_eq!(
        IntentParams::from_column(Some(r#"{"digest":"","expected_ref":"x"}"#)),
        None
    );
    assert_eq!(
        IntentParams::from_column(Some(r#"{"digest":"sha256:a"}"#)),
        None
    );
    let params = IntentParams {
        digest: "sha256:a".to_owned(),
        expected_ref: "docker.io/library/nginx:1".to_owned(),
    };
    assert_eq!(
        IntentParams::from_column(Some(&params.to_column())),
        Some(params)
    );
}
/// An intent written before migration 0005 has no params, so it is settled as before.
#[tokio::test]
async fn an_intent_written_before_the_params_column_has_none() {
    let db = crate::db::testing::at_version(
        4,
        "INSERT INTO action_intents (operation_id, trigger, actor, target_type, target_id, \
         action, started_at) VALUES ('op-old', 'schedule', 'scheduler', 'service', 'svc-1', \
         'service.image_digest_refresh', '2026-03-01T10:00:00Z');",
    )
    .await;
    crate::db::migrate(&db)
        .await
        .expect("the migration applies");
    let read = get_action_intent_by_target(&db, "service", "svc-1")
        .await
        .unwrap()
        .expect("the intent survives");
    assert_eq!(read.params, None);
}
