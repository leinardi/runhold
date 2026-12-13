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

//! The shutdown's cutoff (maintenance.md §10.14): each operation is decided once, and what it
//! records afterwards follows the decision.

use std::sync::Arc;
use std::time::Duration;

use runhold_protocol::wire::{ActionStatus, ActionType};
use service_kit::tokio_util::sync::CancellationToken;
use tokio::sync::Notify;

use super::{
    anonymous, answer, answer_with, harness, intent_of, quarantine_of, read_action_request,
    rows_for,
};
use crate::audit::{AuditResult, TargetType};
use crate::db::repo::action_lifecycle::IntentParams;
use crate::dispatcher::{Decision, DispatchError};
use crate::hub::testing::sync_session;

fn params() -> IntentParams {
    IntentParams {
        digest: "sha256:new".to_owned(),
        expected_ref: "docker.io/library/nginx:latest".to_owned(),
    }
}

/// Cut before the send: nothing goes out, the lease is released with a row saying nothing was
/// performed, and nothing is quarantined.
#[tokio::test]
async fn an_operation_cut_before_its_send_is_never_sent() {
    let harness = harness().await;
    let _client = harness.dial().await;
    assert!(harness.dispatcher.cut_off_all().is_empty());
    let mut options = harness.options(
        ActionType::ServiceDigestRefresh,
        TargetType::Service,
        "svc-cut",
        Duration::from_secs(2),
    );
    options.quarantine_on_indeterminate = true;
    options.intent_params = Some(params());
    let error = harness
        .dispatcher
        .run(anonymous(), options)
        .await
        .expect_err("cut off");
    assert!(matches!(error, DispatchError::NotSent), "{error:?}");
    assert!(
        intent_of(harness.db(), TargetType::Service, "svc-cut")
            .await
            .is_none()
    );
    assert!(
        quarantine_of(harness.db(), TargetType::Service, "svc-cut")
            .await
            .is_none()
    );
    let rows = rows_for(harness.db(), TargetType::Service, "svc-cut").await;
    assert_eq!(rows.len(), 1);
    assert_eq!(rows[0].result, AuditResult::Failure.as_str());
    assert!(
        rows[0]
            .error_details
            .as_deref()
            .is_some_and(|detail| detail.contains("not performed")),
        "{:?}",
        rows[0].error_details
    );
}

/// Cut before the send when the row saying so cannot be written: still nothing was performed,
/// and the answer says so rather than "performed but unrecorded"; the lease stays for the sweep.
#[tokio::test]
async fn a_cut_whose_release_cannot_be_recorded_keeps_its_lease() {
    let harness = harness().await;
    let _client = harness.dial().await;
    assert!(harness.dispatcher.cut_off_all().is_empty());
    sqlx::query(
        "CREATE TRIGGER refuse_audit BEFORE INSERT ON audit_events BEGIN \
         SELECT RAISE(ABORT, 'refused'); END",
    )
    .execute(harness.db())
    .await
    .expect("refuse audit rows");
    let mut options = harness.options(
        ActionType::ServiceDigestRefresh,
        TargetType::Service,
        "svc-unreleased",
        Duration::from_secs(2),
    );
    options.quarantine_on_indeterminate = true;
    options.intent_params = Some(params());
    let error = harness
        .dispatcher
        .run(anonymous(), options)
        .await
        .expect_err("cut off");
    assert!(
        matches!(error, DispatchError::NotSentUnreleased { .. }),
        "{error:?}"
    );
    let intent = intent_of(harness.db(), TargetType::Service, "svc-unreleased")
        .await
        .expect("the lease stays until the sweep settles it");
    // Never sent: the next start must orphan it, not confirm a change it never asked for.
    assert_eq!(intent.params, None);
    assert!(!crate::dispatcher::reconcile::is_held(&intent));
}

/// A Swarm digest refresh cut while it waits is handed off: its caller hears so at once, and the
/// operation records nothing, leaving its intent for the next start's reconciliation.
#[tokio::test]
async fn a_waiting_digest_refresh_is_handed_off_and_records_nothing() {
    let harness = harness().await;
    let mut client = harness.dial().await;
    let mut options = harness.options(
        ActionType::ServiceDigestRefresh,
        TargetType::Service,
        "svc-handoff",
        Duration::from_secs(30),
    );
    options.quarantine_on_indeterminate = true;
    options.intent_params = Some(params());
    let pending = {
        let dispatcher = harness.dispatcher.clone();
        tokio::spawn(async move { dispatcher.run(anonymous(), options).await })
    };
    let request = read_action_request(&mut client).await;
    let decided = harness.dispatcher.cut_off_all();
    assert_eq!(decided, [(request.id.clone(), Decision::HandedOff)]);
    let error = tokio::time::timeout(Duration::from_secs(5), pending)
        .await
        .expect("answered at once")
        .expect("the dispatch ends")
        .expect_err("handed off");
    assert!(
        matches!(error, DispatchError::HandedOff { .. }),
        "{error:?}"
    );
    let intent = intent_of(harness.db(), TargetType::Service, "svc-handoff")
        .await
        .expect("the intent stays for reconciliation");
    assert_eq!(intent.params, Some(params()));
    assert!(
        rows_for(harness.db(), TargetType::Service, "svc-handoff")
            .await
            .is_empty()
    );
    assert!(
        quarantine_of(harness.db(), TargetType::Service, "svc-handoff")
            .await
            .is_none()
    );
}

/// An answer the hub accepted before the cutoff decided is the operation's outcome: it is
/// settled, not handed off, so the failure is recorded and no intent is left for reconciliation.
#[tokio::test]
async fn an_answer_accepted_before_the_cutoff_is_settled() {
    an_accepted_answer_is_settled(
        ActionType::ServiceDigestRefresh,
        TargetType::Service,
        "svc-answered",
    )
    .await;
}

/// The same holds for an action the cutoff would abandon: its caller hears the accepted answer,
/// not that the agent went away.
#[tokio::test]
async fn an_answer_accepted_before_the_cutoff_is_settled_for_a_restart() {
    an_accepted_answer_is_settled(
        ActionType::ContainerRestart,
        TargetType::Container,
        "ctr-answered",
    )
    .await;
}

/// Answers `action` on `target_id` with a failure the hub accepts while the operation is still
/// parked before its wait, then cuts it off: the cutoff decides it settled, and the caller gets
/// the answer.
async fn an_accepted_answer_is_settled(
    action: ActionType,
    target_type: TargetType,
    target_id: &str,
) {
    let harness = harness().await;
    let mut client = harness.dial().await;
    let proceed = Arc::new(Notify::new());
    let parked = Arc::clone(&proceed);
    harness.dispatcher.set_wait_hook_for_test(move |_| {
        let parked = Arc::clone(&parked);
        async move { parked.notified().await }
    });
    let hand_off = action == ActionType::ServiceDigestRefresh;
    let mut options = harness.options(action, target_type, target_id, Duration::from_secs(30));
    options.quarantine_on_indeterminate = true;
    if hand_off {
        options.intent_params = Some(params());
    }
    let pending = {
        let dispatcher = harness.dispatcher.clone();
        tokio::spawn(async move { dispatcher.run(anonymous(), options).await })
    };
    let request = read_action_request(&mut client).await;
    answer(
        &mut client,
        &request.id,
        &answer_with(ActionStatus::Failure),
    )
    .await;
    sync_session(&harness.fixture.hub, &mut client).await;
    let decided = harness.dispatcher.cut_off_all();
    assert_eq!(decided, [(request.id.clone(), Decision::Settled)]);
    proceed.notify_one();
    let result = tokio::time::timeout(Duration::from_secs(5), pending)
        .await
        .expect("answered at once")
        .expect("the dispatch ends")
        .expect("the accepted answer");
    assert_eq!(result.status, ActionStatus::Failure);
    assert!(
        intent_of(harness.db(), target_type, target_id)
            .await
            .is_none()
    );
    let rows = rows_for(harness.db(), target_type, target_id).await;
    assert_eq!(rows.len(), 1);
    assert_eq!(rows[0].result, AuditResult::Failure.as_str());
    assert!(
        quarantine_of(harness.db(), target_type, target_id)
            .await
            .is_none()
    );
}

/// A caller cancelled before its operation's request left hears what the operation did, never
/// `Canceled`: a run must not record a timeout for a refresh that was never sent.
#[tokio::test]
async fn a_cancelled_caller_hears_an_unsent_operation_as_not_sent() {
    let harness = harness().await;
    let _client = harness.dial().await;
    // Every operation leased from now on is cut before its send.
    assert!(harness.dispatcher.cut_off_all().is_empty());
    let mut options = harness.options(
        ActionType::ServiceDigestRefresh,
        TargetType::Service,
        "svc-cancelled",
        Duration::from_secs(30),
    );
    options.intent_params = Some(params());
    let pending = harness
        .dispatcher
        .begin(anonymous(), options)
        .await
        .expect("the lease");
    let cancel = CancellationToken::new();
    cancel.cancel();
    let error = pending
        .wait_until(&cancel)
        .await
        .expect_err("nothing was sent");
    assert!(matches!(error, DispatchError::NotSent), "{error:?}");
}

/// A caller cancelled after a send that failed hears the failure: nothing left, so nothing may be
/// recorded as if the agent had not answered in time.
#[tokio::test]
async fn a_cancelled_caller_hears_a_failed_send_as_the_failure() {
    let harness = harness().await;
    // No agent is connected: the send fails.
    let options = harness.options(
        ActionType::ContainerRestart,
        TargetType::Container,
        "ctr-unsendable",
        Duration::from_secs(30),
    );
    let pending = harness
        .dispatcher
        .begin(anonymous(), options)
        .await
        .expect("the lease");
    let cancel = CancellationToken::new();
    cancel.cancel();
    let error = pending
        .wait_until(&cancel)
        .await
        .expect_err("the send failed");
    assert!(matches!(error, DispatchError::Send { .. }), "{error:?}");
}

/// A caller cancelled once its request has left stops waiting at once; the operation goes on to
/// its settlement.
#[tokio::test]
async fn a_cancelled_caller_stops_waiting_once_the_request_has_left() {
    let harness = harness().await;
    let mut client = harness.dial().await;
    let options = harness.options(
        ActionType::ContainerRestart,
        TargetType::Container,
        "ctr-sent",
        Duration::from_secs(30),
    );
    let pending = harness
        .dispatcher
        .begin(anonymous(), options)
        .await
        .expect("the lease");
    let request = read_action_request(&mut client).await;
    let cancel = CancellationToken::new();
    cancel.cancel();
    let error = tokio::time::timeout(Duration::from_secs(5), pending.wait_until(&cancel))
        .await
        .expect("answered at once")
        .expect_err("cancelled");
    assert!(matches!(error, DispatchError::Canceled(_)), "{error:?}");
    assert!(
        intent_of(harness.db(), TargetType::Container, "ctr-sent")
            .await
            .is_some(),
        "the operation still waits for {}",
        request.id
    );
}

/// Any other operation cut while it waits is abandoned: its caller hears so at once, and the
/// operation goes on to settle as before when its answer, budget or disconnect comes.
#[tokio::test]
async fn a_waiting_restart_is_abandoned_and_settles_as_before() {
    let harness = harness().await;
    let mut client = harness.dial().await;
    let mut options = harness.options(
        ActionType::ContainerRestart,
        TargetType::Container,
        "ctr-abandoned",
        Duration::from_millis(500),
    );
    options.quarantine_on_indeterminate = true;
    let pending = {
        let dispatcher = harness.dispatcher.clone();
        tokio::spawn(async move { dispatcher.run(anonymous(), options).await })
    };
    let request = read_action_request(&mut client).await;
    let decided = harness.dispatcher.cut_off_all();
    assert_eq!(decided, [(request.id.clone(), Decision::Abandoned)]);
    let error = tokio::time::timeout(Duration::from_millis(400), pending)
        .await
        .expect("answered before the action's budget")
        .expect("the dispatch ends")
        .expect_err("abandoned");
    assert!(
        matches!(error, DispatchError::Abandoned { .. }),
        "{error:?}"
    );
    // The operation's own budget ends it, after its caller was answered.
    let deadline = tokio::time::Instant::now() + Duration::from_secs(5);
    while quarantine_of(harness.db(), TargetType::Container, "ctr-abandoned")
        .await
        .is_none()
    {
        assert!(tokio::time::Instant::now() < deadline, "never quarantined");
        tokio::time::sleep(Duration::from_millis(10)).await;
    }
    let rows = rows_for(harness.db(), TargetType::Container, "ctr-abandoned").await;
    assert_eq!(rows[0].result, AuditResult::Indeterminate.as_str());
}

/// A run's cutoff touches only that run's operations.
#[tokio::test]
async fn a_run_s_cutoff_leaves_other_operations_alone() {
    let harness = harness().await;
    assert!(
        harness
            .dispatcher
            .cut_off_runs(&["run-1".to_owned()])
            .is_empty()
    );
    let _client = harness.dial().await;
    let options = harness.options(
        ActionType::ContainerRestart,
        TargetType::Container,
        "ctr-other",
        Duration::from_millis(200),
    );
    let error = harness
        .dispatcher
        .run(anonymous(), options)
        .await
        .expect_err("the agent is silent");
    assert!(matches!(error, DispatchError::AgentTimeout), "{error:?}");
}
