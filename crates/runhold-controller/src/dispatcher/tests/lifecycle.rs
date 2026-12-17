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

//! The intent, the lease, the quarantine and the sweep (`lifecycle_test.go`).

use std::time::Duration;

use runhold_protocol::wire::{
    ActionStatus, ActionType, COMPOSE_REFRESH_RESULT_VERSION, ComposeRefreshResult,
};

use super::{
    anonymous, answer_with, as_identity, harness, intent_of, now, quarantine_of, reply_with,
    require_row, rows_for, seeded_intent, stored_outcome, wait_for_intent,
};
use crate::audit::{AuditResult, DigestChange, ErrorCode, Outcome, PruneOutcome, TargetType};
use crate::auth::identity::{Role, Source};
use crate::db::repo::action_lifecycle::{self, ActionQuarantine};
use crate::db::repo::audit_events::NewAuditEvent;
use crate::dispatcher::{DispatchError, INTENT_EXPIRY};

/// Clears a target's quarantine with the acknowledgement's own delete
/// (`DeleteActionQuarantine`).
async fn acknowledge(db: &sqlx::SqlitePool, target_type: TargetType, target_id: &str) -> bool {
    action_lifecycle::delete_action_quarantine(db, target_type.as_str(), target_id)
        .await
        .expect("the quarantine is cleared")
}

/// One compose case: what the agent reports, and what the row must say.
struct ComposeCase {
    determination: &'static str,
    status: ActionStatus,
    want: AuditResult,
    quarantined: bool,
    keeps_caller_outcome: bool,
}

/// Go: `TestDispatcher_ComposeTerminalStateDecidesTheAuditResult`
#[tokio::test]
async fn compose_terminal_state_decides_the_audit_result() {
    let cases = [
        // An observed mixed result.
        ComposeCase {
            determination: "mixed",
            status: ActionStatus::Partial,
            want: AuditResult::Partial,
            quarantined: false,
            keeps_caller_outcome: true,
        },
        // A status this build does not know.
        ComposeCase {
            determination: "mixed",
            status: ActionStatus::from_text("half-done"),
            want: AuditResult::Partial,
            quarantined: false,
            keeps_caller_outcome: true,
        },
        // A postcondition that could not be evaluated.
        ComposeCase {
            determination: "unevaluated",
            status: ActionStatus::Partial,
            want: AuditResult::Indeterminate,
            quarantined: true,
            keeps_caller_outcome: false,
        },
        // A determination this build does not understand.
        ComposeCase {
            determination: "something-newer",
            status: ActionStatus::Partial,
            want: AuditResult::Indeterminate,
            quarantined: true,
            keeps_caller_outcome: false,
        },
    ];
    for case in cases {
        let harness = harness().await;
        let client = harness.dial().await;
        let mut payload = answer_with(case.status.clone());
        payload.compose_refresh = Some(ComposeRefreshResult {
            version: COMPOSE_REFRESH_RESULT_VERSION,
            determination: case.determination.to_owned(),
            cause: "node-unobservable".to_owned(),
            ..ComposeRefreshResult::default()
        });
        let _replied = reply_with(client, payload);
        let target_id = format!("cmp_{}{}", case.determination, case.status.as_str());
        let mut options = harness.options(
            ActionType::ContainerRestart,
            TargetType::ComposeService,
            &target_id,
            Duration::from_secs(3),
        );
        options.quarantine_on_indeterminate = true;
        options.outcome = Some(Outcome::digest_refresh(
            DigestChange::Refreshed,
            "",
            "",
            None,
        ));
        harness
            .dispatcher
            .run(anonymous(), options)
            .await
            .unwrap_or_else(|error| panic!("{target_id}: run: {error}"));
        let rows = super::all_rows(harness.db()).await;
        assert_eq!(rows.len(), 1, "{target_id}: audit events");
        assert_eq!(
            rows[0].result,
            case.want.as_str(),
            "{target_id}: audit result"
        );
        assert_eq!(
            rows[0].outcome.is_some(),
            case.keeps_caller_outcome,
            "{target_id}: outcome recorded ({:?})",
            rows[0].outcome
        );
        let quarantined = quarantine_of(harness.db(), TargetType::ComposeService, &target_id)
            .await
            .is_some();
        assert_eq!(quarantined, case.quarantined, "{target_id}: quarantined");
    }
}

/// Go: `TestDispatcher_LeaseBlocksConcurrentDispatch`
#[tokio::test]
async fn lease_blocks_concurrent_dispatch() {
    let harness = harness().await;
    let _client = harness.dial().await;
    let options = harness.options(
        ActionType::ContainerRestart,
        TargetType::Container,
        "ctr-leased",
        Duration::from_secs(2),
    );
    let first = {
        let dispatcher = harness.dispatcher.clone();
        let options = options.clone();
        tokio::spawn(async move { dispatcher.run(anonymous(), options).await })
    };
    wait_for_intent(harness.db(), TargetType::Container, "ctr-leased").await;
    let second = harness
        .dispatcher
        .run(anonymous(), options)
        .await
        .expect_err("the target is leased");
    assert!(
        matches!(second, DispatchError::TargetBusy { .. }),
        "second dispatch: got {second:?}, want TargetBusy"
    );
    assert!(
        second.to_string().contains("operation "),
        "busy error must name the holding operation, got {second}"
    );
    let first = first.await.expect("the first dispatch ends");
    assert!(
        first.is_err(),
        "precondition: the first dispatch was expected to time out"
    );
    assert!(
        intent_of(harness.db(), TargetType::Container, "ctr-leased")
            .await
            .is_none(),
        "the lease must be released once settled"
    );
}

/// Go: `TestDispatcher_TimeoutIsIndeterminateNotFailure`
#[tokio::test]
async fn timeout_is_indeterminate_not_failure() {
    let harness = harness().await;
    let _client = harness.dial().await;
    let error = harness
        .dispatcher
        .run(
            anonymous(),
            harness.options(
                ActionType::ContainerRestart,
                TargetType::Container,
                "ctr-timeout",
                Duration::from_millis(200),
            ),
        )
        .await
        .expect_err("no answer comes");
    assert!(matches!(error, DispatchError::AgentTimeout), "{error:?}");
    let row = require_row(harness.db(), TargetType::Container, "ctr-timeout").await;
    assert_eq!(row.result, "indeterminate");
}

/// Go: `TestDispatcher_QuarantineOnIndeterminate`
#[tokio::test]
async fn quarantine_on_indeterminate() {
    let harness = harness().await;
    let _client = harness.dial().await;
    let mut options = harness.options(
        ActionType::ContainerRestart,
        TargetType::Container,
        "ctr-quarantined",
        Duration::from_millis(200),
    );
    options.quarantine_on_indeterminate = true;
    let first = harness
        .dispatcher
        .run(anonymous(), options.clone())
        .await
        .expect_err("no answer comes");
    assert!(
        matches!(first, DispatchError::AgentTimeout),
        "first run: {first:?}"
    );
    let second = harness
        .dispatcher
        .run(anonymous(), options.clone())
        .await
        .expect_err("the target is quarantined");
    assert!(
        matches!(second, DispatchError::TargetQuarantined { .. }),
        "second run: {second:?}"
    );
    // The block is a row, not process state: a restarted controller sees it too.
    let after_restart = harness
        .restarted()
        .run(anonymous(), options)
        .await
        .expect_err("the target is still quarantined");
    assert!(
        matches!(after_restart, DispatchError::TargetQuarantined { .. }),
        "after restart: {after_restart:?}"
    );
    assert!(
        acknowledge(harness.db(), TargetType::Container, "ctr-quarantined").await,
        "the quarantine is cleared"
    );
    let client = harness.dial().await;
    let _replied = reply_with(client, answer_with(ActionStatus::Success));
    harness
        .dispatcher
        .run(
            anonymous(),
            harness.options(
                ActionType::ContainerRestart,
                TargetType::Container,
                "ctr-quarantined",
                Duration::from_secs(3),
            ),
        )
        .await
        .expect("after acknowledgement the target dispatches");
}

/// Go: `TestDispatcher_QuarantineSurvivesAgentReconnect`
#[tokio::test]
async fn quarantine_survives_agent_reconnect() {
    let harness = harness().await;
    let client = harness.dial().await;
    let mut options = harness.options(
        ActionType::ContainerRestart,
        TargetType::Container,
        "ctr-reconnect",
        Duration::from_millis(200),
    );
    options.quarantine_on_indeterminate = true;
    let first = harness
        .dispatcher
        .run(anonymous(), options.clone())
        .await
        .expect_err("no answer comes");
    assert!(
        matches!(first, DispatchError::AgentTimeout),
        "first run: {first:?}"
    );
    drop(client);
    let reconnected = harness.dial().await;
    let _replied = reply_with(reconnected, answer_with(ActionStatus::Success));
    let error = harness
        .dispatcher
        .run(anonymous(), options)
        .await
        .expect_err("the target is quarantined");
    assert!(
        matches!(error, DispatchError::TargetQuarantined { .. }),
        "after reconnect: {error:?}"
    );
}

/// Go: `TestDispatcher_LeaseBlocksScheduledAgainstManual`
#[tokio::test]
async fn lease_blocks_scheduled_against_manual() {
    let harness = harness().await;
    let _client = harness.dial().await;
    let manual = {
        let dispatcher = harness.dispatcher.clone();
        let options = harness.options(
            ActionType::ServiceRestart,
            TargetType::Service,
            "svc-contended",
            Duration::from_secs(2),
        );
        tokio::spawn(async move {
            dispatcher
                .run(
                    as_identity("operator", Role::Admin, Source::LocalAdmin),
                    options,
                )
                .await
        })
    };
    wait_for_intent(harness.db(), TargetType::Service, "svc-contended").await;
    let scheduled = harness
        .dispatcher
        .run(
            as_identity("scheduler", Role::Admin, Source::Scheduler),
            harness.options(
                ActionType::ServiceDigestRefresh,
                TargetType::Service,
                "svc-contended",
                Duration::from_secs(2),
            ),
        )
        .await
        .expect_err("the target is leased");
    assert!(
        matches!(scheduled, DispatchError::TargetBusy { .. }),
        "scheduled dispatch: {scheduled:?}"
    );
    let manual = manual.await.expect("the manual dispatch ends");
    assert!(
        manual.is_err(),
        "precondition: the manual dispatch was expected to time out"
    );
}

/// Go: `TestDispatcher_RestartMidFlightKeepsTargetLeased`
#[tokio::test]
async fn restart_mid_flight_keeps_target_leased() {
    let harness = harness().await;
    let _client = harness.dial().await;
    action_lifecycle::acquire_action_intent(
        harness.db(),
        &seeded_intent(
            "op-before-restart",
            TargetType::Container,
            "ctr-midflight",
            ActionType::ContainerRestart.as_str(),
            now(),
        ),
    )
    .await
    .expect("the in-flight intent is seeded");
    let error = harness
        .restarted()
        .run(
            anonymous(),
            harness.options(
                ActionType::ContainerRestart,
                TargetType::Container,
                "ctr-midflight",
                Duration::from_secs(2),
            ),
        )
        .await
        .expect_err("the target is leased");
    assert!(
        matches!(error, DispatchError::TargetBusy { .. }),
        "after restart: {error:?}"
    );
    assert!(
        error.to_string().contains("op-before-restart"),
        "busy error must name the surviving operation, got {error}"
    );
}

/// A seeded row of `operation_id` on the previewed node.
fn seeded_row(operation_id: &str, started_at: jiff::Timestamp) -> NewAuditEvent<'_> {
    NewAuditEvent {
        operation_id,
        run_id: None,
        trigger: "manual",
        actor: "operator",
        target_type: TargetType::Node.as_str(),
        target_id: "node-previewed",
        target_name: None,
        node_id: None,
        action: ActionType::NodePrune.as_str(),
        prev_state: None,
        result: AuditResult::Indeterminate.as_str(),
        error_details: None,
        started_at,
        ended_at: None,
        outcome: None,
    }
}

/// Go: `TestDispatcher_ReadOnlyActionIgnoresLeaseAndQuarantine`
#[tokio::test]
async fn read_only_action_ignores_lease_and_quarantine() {
    let harness = harness().await;
    let client = harness.dial().await;
    let db = harness.db();
    let now = now();
    let intent = |operation_id| {
        seeded_intent(
            operation_id,
            TargetType::Node,
            "node-previewed",
            ActionType::NodePrune.as_str(),
            now,
        )
    };
    action_lifecycle::acquire_action_intent(db, &intent("op-earlier"))
        .await
        .expect("the earlier intent is seeded");
    let claimed = action_lifecycle::settle_action(
        db,
        &seeded_row("op-earlier", now),
        Some(&ActionQuarantine {
            target_type: TargetType::Node.as_str().to_owned(),
            target_id: "node-previewed".to_owned(),
            operation_id: "op-earlier".to_owned(),
            reason: "indeterminate_outcome".to_owned(),
            created_at: now,
        }),
        crate::db::repo::ops_workset::RolloutSettled::None,
    )
    .await
    .expect("the quarantine is seeded");
    assert!(claimed, "the seeded intent is claimed");
    // Seeded directly: a lease is no longer granted on a quarantined target, and this test needs
    // both at once to show a read ignores them.
    sqlx::query(
        "INSERT INTO action_intents (operation_id, trigger, actor, target_type, target_id, \
         action, started_at) VALUES ('op-holding-lease', 'manual', 'roberto', 'node', \
         'node-previewed', 'node.prune', '2026-01-01T00:00:00Z')",
    )
    .execute(db)
    .await
    .expect("the in-flight intent is seeded");
    let _replied = reply_with(client, answer_with(ActionStatus::Success));
    let mut options = harness.options(
        ActionType::NodePrune,
        TargetType::Node,
        "node-previewed",
        Duration::from_secs(3),
    );
    options.read_only = true;
    options
        .params
        .insert("dry_run".to_owned(), "true".to_owned());
    options.outcome = Some(Outcome::Prune(PruneOutcome {
        dry_run: true,
        reclaimed_bytes: 1024,
        removed: 2,
        ..PruneOutcome::default()
    }));
    harness
        .dispatcher
        .run(anonymous(), options)
        .await
        .expect("a read-only dispatch must not be blocked");
    let rows = rows_for(db, TargetType::Node, "node-previewed").await;
    assert_eq!(
        rows.len(),
        2,
        "audit events: the seeded outcome and the read"
    );
    let read = rows
        .iter()
        .find(|row| row.operation_id != "op-earlier")
        .expect("the read must still produce its own audit event");
    assert_eq!(read.result, "success", "the read's result");
    assert!(
        matches!(stored_outcome(read), Outcome::Prune(arm) if arm.dry_run),
        "read outcome: want the dry-run prune facts"
    );
    let holder = intent_of(db, TargetType::Node, "node-previewed")
        .await
        .expect("the mutation's lease must survive the read");
    assert_eq!(holder.operation_id, "op-holding-lease");
}

/// Go: `TestDispatcher_SuccessDoesNotQuarantine`
#[tokio::test]
async fn success_does_not_quarantine() {
    let harness = harness().await;
    let client = harness.dial().await;
    let _replied = reply_with(client, answer_with(ActionStatus::Success));
    let mut options = harness.options(
        ActionType::ContainerRestart,
        TargetType::Container,
        "ctr-ok",
        Duration::from_secs(3),
    );
    options.quarantine_on_indeterminate = true;
    harness
        .dispatcher
        .run(anonymous(), options)
        .await
        .expect("the action succeeds");
    assert!(
        quarantine_of(harness.db(), TargetType::Container, "ctr-ok")
            .await
            .is_none(),
        "a successful action must not quarantine its target"
    );
}

/// Go: `TestDispatcher_SweepSettlesOrphanedIntent`
#[tokio::test]
async fn sweep_settles_orphaned_intent() {
    let harness = harness().await;
    let db = harness.db();
    let expiry = jiff::SignedDuration::try_from(INTENT_EXPIRY).expect("a duration");
    let orphaned_at = now() - expiry - expiry;
    let mut intent = seeded_intent(
        "op-orphan",
        TargetType::ComposeService,
        "cmp_media_api",
        "compose.refresh_digest",
        orphaned_at,
    );
    intent.actor = "someone".to_owned();
    action_lifecycle::acquire_action_intent(db, &intent)
        .await
        .expect("the orphaned intent is seeded");
    harness.dispatcher.sweep_expired_intents(now()).await;
    let row = require_row(db, TargetType::ComposeService, "cmp_media_api").await;
    assert_eq!(row.result, "indeterminate", "swept result");
    assert_eq!(
        row.operation_id, "op-orphan",
        "the swept event carries the orphan's operation id"
    );
    assert!(
        super::is_error(&stored_outcome(&row), ErrorCode::Orphaned),
        "swept outcome: want error/orphaned"
    );
    let quarantine = quarantine_of(db, TargetType::ComposeService, "cmp_media_api")
        .await
        .expect("the sweep must quarantine what it could not resolve");
    assert_eq!(quarantine.operation_id, "op-orphan");
    assert!(
        intent_of(db, TargetType::ComposeService, "cmp_media_api")
            .await
            .is_none(),
        "the lease must be released once settled"
    );
}

/// Go: `TestDispatcher_SweepIgnoresFreshIntents`
#[tokio::test]
async fn sweep_ignores_fresh_intents() {
    let harness = harness().await;
    let db = harness.db();
    action_lifecycle::acquire_action_intent(
        db,
        &seeded_intent(
            "op-fresh",
            TargetType::Container,
            "ctr-fresh",
            "container.restart",
            now(),
        ),
    )
    .await
    .expect("the intent is seeded");
    harness.dispatcher.sweep_expired_intents(now()).await;
    assert!(
        intent_of(db, TargetType::Container, "ctr-fresh")
            .await
            .is_some(),
        "a fresh intent must survive the sweep"
    );
}

/// Go: `TestDispatcher_SettleActionClaimsExactlyOnce`
#[tokio::test]
async fn settle_action_claims_exactly_once() {
    let db = crate::db::testing::memory().await;
    let started = now();
    action_lifecycle::acquire_action_intent(
        &db,
        &seeded_intent(
            "op-race",
            TargetType::Container,
            "ctr-race",
            "container.restart",
            started,
        ),
    )
    .await
    .expect("the intent is seeded");
    let row = |result: AuditResult| NewAuditEvent {
        operation_id: "op-race",
        run_id: None,
        trigger: "manual",
        actor: "someone",
        target_type: "container",
        target_id: "ctr-race",
        target_name: None,
        node_id: None,
        action: "container.restart",
        prev_state: None,
        result: result.as_str(),
        error_details: None,
        started_at: started,
        ended_at: None,
        outcome: None,
    };
    let first = action_lifecycle::settle_action(
        &db,
        &row(AuditResult::Success),
        None,
        crate::db::repo::ops_workset::RolloutSettled::None,
    )
    .await
    .expect("the first settle");
    assert!(first, "the first settle claims");
    let second = action_lifecycle::settle_action(
        &db,
        &row(AuditResult::Indeterminate),
        None,
        crate::db::repo::ops_workset::RolloutSettled::None,
    )
    .await
    .expect("the second settle must be a clean no-op");
    assert!(
        !second,
        "a second settle must not claim an intent that is already gone"
    );
    let rows = rows_for(&db, TargetType::Container, "ctr-race").await;
    assert_eq!(rows.len(), 1, "exactly one audit event per operation");
    assert_eq!(rows[0].result, "success", "the winning outcome must stand");
}

/// The startup pass settles every intent, however fresh: none can belong to this process, so a
/// target a crash left leased is quarantined at once rather than blocked for the expiry
/// (`StartIntentSweep`'s `SweepAllIntents`). No Go test drives it.
#[tokio::test]
async fn the_startup_sweep_settles_every_intent() {
    let harness = harness().await;
    let db = harness.db();
    action_lifecycle::acquire_action_intent(
        db,
        &seeded_intent(
            "op-before-crash",
            TargetType::Container,
            "ctr-crashed",
            "container.restart",
            // A second back: the stamps are whole seconds, and the cutoff is strict, as Go's.
            now() - jiff::SignedDuration::from_secs(1),
        ),
    )
    .await
    .expect("the intent is seeded");
    harness.dispatcher.sweep_expired_intents(now()).await;
    assert!(
        intent_of(db, TargetType::Container, "ctr-crashed")
            .await
            .is_some(),
        "the periodic sweep leaves a fresh intent"
    );
    let held = harness
        .dispatcher
        .sweep_startup(now())
        .await
        .expect("the listing");
    assert!(held.is_empty(), "a restart is never held");
    let row = require_row(db, TargetType::Container, "ctr-crashed").await;
    assert_eq!(row.result, "indeterminate");
    assert_eq!(row.operation_id, "op-before-crash");
    assert!(super::is_error(&stored_outcome(&row), ErrorCode::Orphaned));
    let quarantine = quarantine_of(db, TargetType::Container, "ctr-crashed")
        .await
        .expect("the target is quarantined");
    assert_eq!(quarantine.reason, "orphaned_intent");
    assert!(
        intent_of(db, TargetType::Container, "ctr-crashed")
            .await
            .is_none(),
        "the lease is released"
    );
}
/// A sent digest refresh's parameters ride on its intent, so they exist for as long as the
/// operation is unsettled.
#[tokio::test]
async fn the_lease_stores_a_digest_refresh_s_params() {
    let harness = harness().await;
    let _client = harness.dial().await;
    let mut options = harness.options(
        ActionType::ServiceDigestRefresh,
        TargetType::Service,
        "svc-params",
        Duration::from_millis(300),
    );
    let params = action_lifecycle::IntentParams {
        digest: "sha256:new".to_owned(),
        expected_ref: "docker.io/library/nginx:latest".to_owned(),
    };
    options.intent_params = Some(params.clone());
    let pending = {
        let dispatcher = harness.dispatcher.clone();
        tokio::spawn(async move { dispatcher.run(anonymous(), options).await })
    };
    wait_for_intent(harness.db(), TargetType::Service, "svc-params").await;
    // Written once the frame has left, so polled: the lease alone carries none.
    let deadline = tokio::time::Instant::now() + Duration::from_secs(2);
    let intent = loop {
        let intent = intent_of(harness.db(), TargetType::Service, "svc-params")
            .await
            .expect("the lease");
        if intent.params.is_some() || tokio::time::Instant::now() > deadline {
            break intent;
        }
        tokio::time::sleep(Duration::from_millis(10)).await;
    };
    assert_eq!(intent.params, Some(params));
    let _ = pending.await.expect("the dispatch ends");
}

/// An agent whose hello does not list the pinned refresh is refused before the lease: it would
/// answer the action as unknown, so nothing is sent, and no intent or audit row is left.
#[tokio::test]
async fn a_pinned_refresh_to_an_agent_that_predates_it_is_refused_before_the_lease() {
    let harness = harness().await;
    let _client = dial_old_agent(&harness).await;
    let refused = harness
        .dispatcher
        .run(
            anonymous(),
            harness.options(
                ActionType::ServiceDigestRefreshPinned,
                TargetType::Service,
                "svc-old-agent",
                Duration::from_secs(3),
            ),
        )
        .await
        .expect_err("refused");
    assert!(
        matches!(
            refused,
            DispatchError::Send {
                source: crate::hub::SendError::NoPinnedRefresh(_),
                ..
            }
        ),
        "{refused:?}"
    );
    assert!(
        intent_of(harness.db(), TargetType::Service, "svc-old-agent")
            .await
            .is_none()
    );
    assert!(
        rows_for(harness.db(), TargetType::Service, "svc-old-agent")
            .await
            .is_empty()
    );
}

/// An agent with no session is not called too old: the refresh is refused as not connected, as
/// any other action would be.
#[tokio::test]
async fn a_pinned_refresh_to_an_absent_agent_is_refused_as_not_connected() {
    let harness = harness().await;
    let refused = harness
        .dispatcher
        .run(
            anonymous(),
            harness.options(
                ActionType::ServiceDigestRefreshPinned,
                TargetType::Service,
                "svc-absent-agent",
                Duration::from_secs(3),
            ),
        )
        .await
        .expect_err("refused");
    assert!(
        matches!(
            refused,
            DispatchError::Send {
                source: crate::hub::SendError::NotConnected(_),
                ..
            }
        ),
        "{refused:?}"
    );
}

/// A pinned refresh is the digest refresh to everything but the wire: its intent and its audit
/// row carry the public action, so the audit vocabulary and the startup reconciliation are
/// unchanged.
#[tokio::test]
async fn a_pinned_refresh_is_audited_as_the_digest_refresh() {
    let harness = harness().await;
    let client = harness.dial().await;
    let _replied = reply_with(client, answer_with(ActionStatus::Success));
    harness
        .dispatcher
        .run(
            anonymous(),
            harness.options(
                ActionType::ServiceDigestRefreshPinned,
                TargetType::Service,
                "svc-pinned",
                Duration::from_secs(3),
            ),
        )
        .await
        .expect("the refresh succeeds");
    let rows = rows_for(harness.db(), TargetType::Service, "svc-pinned").await;
    assert_eq!(rows.len(), 1);
    assert_eq!(rows[0].action, ActionType::ServiceDigestRefresh.as_str());
}

/// The send checks the exact session too, so a pinned frame cannot reach an older agent that
/// reconnected after the check before the lease.
#[tokio::test]
async fn a_pinned_frame_never_reaches_a_session_without_the_capability() {
    let harness = harness().await;
    let _client = dial_old_agent(&harness).await;
    let refused = harness
        .dispatcher
        .call(&super::call_options(
            &harness,
            ActionType::ServiceDigestRefreshPinned,
            Duration::from_secs(3),
        ))
        .await
        .expect_err("refused");
    assert!(
        matches!(
            refused,
            DispatchError::Send {
                source: crate::hub::SendError::NoPinnedRefresh(_),
                ..
            }
        ),
        "{refused:?}"
    );
}

/// Connects the agent with the hello of a build that predates the pinned refresh.
async fn dial_old_agent(harness: &super::Harness) -> crate::hub::testing::Client {
    let mut client = harness.fixture.dial_silent(harness.agent_id()).await;
    let old = crate::hub::testing::envelope(
        runhold_protocol::wire::MessageType::Hello,
        "hello-old",
        &runhold_protocol::wire::HelloPayload {
            docker_available: true,
            protocol_version: runhold_protocol::wire::PROTOCOL_VERSION,
            ..runhold_protocol::wire::HelloPayload::default()
        },
    );
    crate::hub::testing::write(&mut client, &old).await;
    harness.fixture.wait_for_session(harness.agent_id()).await;
    client
}
/// The answer of an agent that wrote the refresh at version 41 of a rolling service.
fn wrote_at_41() -> runhold_protocol::wire::ActionResultPayload {
    runhold_protocol::wire::ActionResultPayload {
        status: ActionStatus::Success,
        service_update: Some(runhold_protocol::wire::ServiceUpdateResult {
            written_at_version: Some(41),
            old_image: "nginx:latest".to_owned(),
            new_image: "nginx:latest@sha256:new".to_owned(),
            rollout: runhold_protocol::wire::RolloutKind::Rolling,
            ..runhold_protocol::wire::ServiceUpdateResult::default()
        }),
        ..runhold_protocol::wire::ActionResultPayload::default()
    }
}

/// A tracked refresh in a run is armed with its lease, and its settlement moves it to waiting
/// with what the agent wrote; the same refresh untracked leaves nothing to wait for.
#[tokio::test]
async fn a_tracked_refresh_is_armed_then_waits_on_what_the_agent_wrote() {
    use crate::db::repo::ops_workset::{ROLLOUT_ARMED, ROLLOUT_NONE, ROLLOUT_WAITING, RolloutArm};
    use crate::db::testing::{seed_workset, workset_row};
    use crate::dispatcher::{Caller, Origin};

    for tracked in [true, false] {
        let harness = harness().await;
        seed_workset(harness.db(), "run-1", "svc-tracked").await;
        let mut client = harness.dial().await;
        let mut options = harness.options(
            ActionType::ServiceDigestRefreshPinned,
            TargetType::Service,
            "svc-tracked",
            Duration::from_secs(3),
        );
        options.rollout = tracked.then(|| RolloutArm {
            old_image: "nginx:latest".to_owned(),
            new_image: "docker.io/library/nginx:latest@sha256:new".to_owned(),
        });
        let pending = {
            let dispatcher = harness.dispatcher.clone();
            tokio::spawn(async move {
                dispatcher
                    .run(
                        Origin::Caller(Caller::from_identity(None, "run-1")),
                        options,
                    )
                    .await
            })
        };
        let request = super::read_action_request(&mut client).await;
        let leased = workset_row(harness.db(), "run-1", "svc-tracked").await;
        let armed = if tracked { ROLLOUT_ARMED } else { ROLLOUT_NONE };
        assert_eq!(leased.rollout_state, armed, "tracked: {tracked}");
        super::answer(&mut client, &request.id, &wrote_at_41()).await;
        pending
            .await
            .expect("the dispatch ends")
            .expect("the refresh succeeds");
        let settled = workset_row(harness.db(), "run-1", "svc-tracked").await;
        if tracked {
            assert_eq!(settled.rollout_state, ROLLOUT_WAITING);
            assert_eq!(settled.rollout_floor, Some(41));
            assert_eq!(settled.rollout_old_image.as_deref(), Some("nginx:latest"));
            assert_eq!(
                settled.rollout_new_image.as_deref(),
                Some("nginx:latest@sha256:new")
            );
            assert_eq!(settled.rollout_dispatch_result, None, "it applied");
        } else {
            assert_eq!(settled.rollout_state, ROLLOUT_NONE);
            assert_eq!(settled.rollout_floor, None);
        }
    }
}

/// An armed refresh the sweep settles as orphaned is still waited on: nobody knows whether it
/// landed, and its stored line says so.
#[tokio::test]
async fn an_orphaned_tracked_refresh_is_waited_on_with_an_unknown_outcome() {
    use crate::db::repo::ops_workset::{ROLLOUT_WAITING, RolloutArm};
    use crate::db::testing::{seed_workset, workset_row};
    use crate::maintenance::dispatched::OUTCOME_UNKNOWN_DETAIL;

    let harness = harness().await;
    let db = harness.db();
    seed_workset(db, "run-1", "svc-orphan").await;
    let expiry = jiff::SignedDuration::try_from(INTENT_EXPIRY).expect("a duration");
    let mut intent = seeded_intent(
        "op-orphan",
        TargetType::Service,
        "svc-orphan",
        "service.image_digest_refresh",
        now() - expiry - expiry,
    );
    intent.run_id = Some("run-1".to_owned());
    action_lifecycle::lease_action_intent(
        db,
        &intent,
        Some("sha256:new"),
        Some(&RolloutArm {
            old_image: "nginx:latest".to_owned(),
            new_image: "docker.io/library/nginx:latest@sha256:new".to_owned(),
        }),
    )
    .await
    .expect("the lease");
    harness.dispatcher.sweep_expired_intents(now()).await;
    let row = workset_row(db, "run-1", "svc-orphan").await;
    assert_eq!(row.rollout_state, ROLLOUT_WAITING);
    assert_eq!(row.rollout_floor, None);
    assert_eq!(row.rollout_dispatch_result.as_deref(), Some("failed"));
    assert_eq!(
        row.rollout_dispatch_detail.as_deref(),
        Some(OUTCOME_UNKNOWN_DETAIL)
    );
    assert_eq!(
        row.rollout_new_image.as_deref(),
        Some("docker.io/library/nginx:latest@sha256:new"),
        "the armed images stand"
    );
}
