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

//! The dispatcher's tests (`dispatcher_test.go`) and the harness the split files share: a hub
//! served on loopback, a fake agent on a WebSocket, and a dispatcher on the hub's database.

mod cutoff;
mod disconnect;
mod lifecycle;
mod outcome;

use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use jiff::Timestamp;
use runhold_protocol::wire::{
    ActionResultPayload, ActionStatus, ActionType, Envelope, MessageType, OutputRef,
};
use sqlx::SqlitePool;
use tokio::task::JoinHandle;

use super::{CallOptions, Caller, DispatchError, Dispatcher, Options, Origin, StopReason, Tracker};
use crate::audit::{self, AuditPublisher, Event, Outcome, TargetType, Trigger};
use crate::auth::identity::{Identity, Role, Source};
use crate::db::repo::action_lifecycle::{self, ActionIntent, ActionQuarantine};
use crate::db::repo::audit_events::{self, AuditEvent};
use crate::hub::testing::{self, Client, Fixture, SESSION_WAIT};
use crate::metrics::Recorder;

/// A publisher that remembers every event it was handed (`audittest.Recorder`).
#[derive(Debug, Default)]
pub(super) struct Published(Mutex<Vec<Event>>);

impl Published {
    /// The events published so far.
    pub(super) fn events(&self) -> Vec<Event> {
        self.0.lock().unwrap().clone()
    }
}

impl AuditPublisher for Published {
    fn publish_audit(&self, event: &Event) {
        self.0.lock().unwrap().push(event.clone());
    }
}

/// A metric recorder counting the two dispatcher counters (Go reads the default gatherer).
#[derive(Debug, Default)]
pub(super) struct Counters {
    restarts: AtomicU64,
    removals: AtomicU64,
}

impl Recorder for Counters {
    fn set_agent_connected(&self, _agent_id: &str, _connected: bool) {}

    fn set_agent_last_seen(&self, _agent_id: &str, _seen_at: Timestamp) {}

    fn record_service_restart(&self) {
        self.restarts.fetch_add(1, Ordering::SeqCst);
    }

    fn record_service_removal(&self) {
        self.removals.fetch_add(1, Ordering::SeqCst);
    }

    fn inc_terminal_sessions(&self) {}

    fn dec_terminal_sessions(&self) {}

    fn record_image_scan(&self) {}

    fn record_release_check(&self) {}

    fn record_digest_refresh(&self, _failed: bool) {}

    fn record_prune_run(&self, _failed: bool) {}

    fn add_prune_reclaimed_bytes(&self, _bytes: u64) {}

    fn record_rollback_detected(&self) {}
}

/// A hub, its database and a dispatcher on both (`setupHub` plus `dispatcher.New`).
pub(super) struct Harness {
    pub(super) fixture: Fixture,
    pub(super) dispatcher: Dispatcher,
    pub(super) published: Arc<Published>,
    pub(super) counters: Arc<Counters>,
}

impl Harness {
    /// The enrolled agent.
    pub(super) fn agent_id(&self) -> &'static str {
        self.fixture.agent_id
    }

    /// The database.
    pub(super) fn db(&self) -> &SqlitePool {
        &self.fixture.db
    }

    /// Connects the agent and returns once its session is registered (`dialAgent`).
    pub(super) async fn dial(&self) -> Client {
        self.fixture.dial(self.fixture.agent_id).await
    }

    /// A second dispatcher on the same hub and database, as a controller restart builds.
    pub(super) fn restarted(&self) -> Dispatcher {
        dispatcher_for(&self.fixture, Arc::new(Published::default()))
    }

    /// `action` on `target_type` `target_id`, sent to the agent with `timeout`.
    pub(super) fn options(
        &self,
        action: ActionType,
        target_type: TargetType,
        target_id: &str,
        timeout: Duration,
    ) -> Options {
        let mut options = Options::new(self.agent_id(), action, target_type, target_id);
        options.timeout = timeout;
        options
    }
}

/// A fresh harness.
pub(super) async fn harness() -> Harness {
    let fixture = testing::setup(testing::Options::default()).await;
    let published = Arc::new(Published::default());
    let counters = Arc::new(Counters::default());
    let dispatcher = Dispatcher::new(
        fixture.hub.clone(),
        fixture.db.clone(),
        Arc::clone(&published) as Arc<dyn AuditPublisher>,
        Tracker::new(),
        Arc::clone(&counters) as Arc<dyn Recorder>,
        testing::test_clock(),
    );
    Harness {
        fixture,
        dispatcher,
        published,
        counters,
    }
}

/// A dispatcher on `fixture`'s hub and database, publishing to `published`.
pub(super) fn dispatcher_for(fixture: &Fixture, published: Arc<dyn AuditPublisher>) -> Dispatcher {
    Dispatcher::new(
        fixture.hub.clone(),
        fixture.db.clone(),
        published,
        Tracker::new(),
        Arc::new(crate::metrics::Noop),
        testing::test_clock(),
    )
}

/// An anonymous manual caller, as Go's `context.Background()`.
pub(super) fn anonymous() -> Origin<'static> {
    Origin::Caller(Caller::from_identity(None, ""))
}

/// A caller with `identity`.
pub(super) fn as_identity(actor: &str, role: Role, source: Source) -> Origin<'static> {
    let identity = Identity {
        actor: actor.to_owned(),
        role,
        source,
    };
    Origin::Caller(Caller::from_identity(Some(&identity), ""))
}

/// A bare answer with `status`.
pub(super) fn answer_with(status: ActionStatus) -> ActionResultPayload {
    ActionResultPayload {
        status,
        ..ActionResultPayload::default()
    }
}

/// The next `action.request` the fake agent receives (`readActionRequest`).
pub(super) async fn read_action_request(client: &mut Client) -> Envelope {
    loop {
        let envelope = testing::read(client, SESSION_WAIT).await;
        if envelope.message_type == MessageType::ActionRequest {
            return envelope;
        }
    }
}

/// Answers the request `id` with `payload`.
pub(super) async fn answer(client: &mut Client, id: &str, payload: &ActionResultPayload) {
    testing::write(
        client,
        &testing::envelope(MessageType::ActionResult, id, payload),
    )
    .await;
}

/// Answers the next request with `payload` (`replyOnce`, `replyStatus`), handing the socket back.
pub(super) fn reply_with(mut client: Client, payload: ActionResultPayload) -> JoinHandle<Client> {
    tokio::spawn(async move {
        let request = read_action_request(&mut client).await;
        answer(&mut client, &request.id, &payload).await;
        client
    })
}

/// Every row recorded for one target, newest first (`listAuditEvents`; the filtered list is
/// M5's, so the full list is filtered here).
pub(super) async fn rows_for(
    db: &SqlitePool,
    target_type: TargetType,
    target_id: &str,
) -> Vec<AuditEvent> {
    audit_events::list_audit_events(db, 50, 0)
        .await
        .expect("the audit log reads")
        .into_iter()
        .filter(|row| row.target_type == target_type.as_str() && row.target_id == target_id)
        .collect()
}

/// The one row recorded for a target (`requireAuditEvent`).
pub(super) async fn require_row(
    db: &SqlitePool,
    target_type: TargetType,
    target_id: &str,
) -> AuditEvent {
    let mut rows = rows_for(db, target_type, target_id).await;
    assert_eq!(
        rows.len(),
        1,
        "expected exactly one audit event for {target_type}/{target_id}"
    );
    rows.remove(0)
}

/// Every row in the log.
pub(super) async fn all_rows(db: &SqlitePool) -> Vec<AuditEvent> {
    audit_events::list_audit_events(db, 10, 0)
        .await
        .expect("the audit log reads")
}

/// The row's outcome, read back through the validator every reader uses (`storedOutcome`).
pub(super) fn stored_outcome(row: &AuditEvent) -> Outcome {
    let stored = row.outcome.as_deref().expect("an outcome was recorded");
    audit::parse_outcome(stored.as_bytes())
        .unwrap_or_else(|| panic!("recorded outcome does not validate: {stored}"))
}

/// Whether the row's outcome is an error with `code`.
pub(super) fn is_error(outcome: &Outcome, code: audit::ErrorCode) -> bool {
    matches!(outcome, Outcome::Error(arm) if arm.code == code)
}

/// The target's quarantine, if any.
pub(super) async fn quarantine_of(
    db: &SqlitePool,
    target_type: TargetType,
    target_id: &str,
) -> Option<ActionQuarantine> {
    action_lifecycle::get_action_quarantine(db, target_type.as_str(), target_id)
        .await
        .expect("the quarantine reads")
}

/// The intent holding the target's lease, if any.
pub(super) async fn intent_of(
    db: &SqlitePool,
    target_type: TargetType,
    target_id: &str,
) -> Option<ActionIntent> {
    action_lifecycle::get_action_intent_by_target(db, target_type.as_str(), target_id)
        .await
        .expect("the intent reads")
}

/// Returns once the target is leased (`waitForIntent`).
pub(super) async fn wait_for_intent(db: &SqlitePool, target_type: TargetType, target_id: &str) {
    let deadline = tokio::time::Instant::now() + Duration::from_secs(3);
    while intent_of(db, target_type, target_id).await.is_none() {
        assert!(
            tokio::time::Instant::now() < deadline,
            "timed out waiting for the intent on {target_type}/{target_id}"
        );
        tokio::time::sleep(Duration::from_millis(10)).await;
    }
}

/// A manual intent by `operator` on a target (`AcquireActionIntent` in the seeds).
pub(super) fn seeded_intent(
    operation_id: &str,
    target_type: TargetType,
    target_id: &str,
    action: &str,
    started_at: Timestamp,
) -> ActionIntent {
    ActionIntent {
        operation_id: operation_id.to_owned(),
        trigger: Trigger::Manual.as_str().to_owned(),
        actor: "operator".to_owned(),
        target_type: target_type.as_str().to_owned(),
        target_id: target_id.to_owned(),
        target_name: None,
        node_id: None,
        action: action.to_owned(),
        prev_state: None,
        run_id: None,
        started_at,
        params: None,
    }
}

/// The time the harness's clock reads now.
pub(super) fn now() -> Timestamp {
    testing::test_clock().now()
}

/// Go: `TestDispatcher_Success`
#[tokio::test]
async fn success() {
    let harness = harness().await;
    let client = harness.dial().await;
    let mut payload = answer_with(ActionStatus::Success);
    payload.operation_id = "will-be-overwritten".to_owned();
    let _replied = reply_with(client, payload);
    let result = harness
        .dispatcher
        .run(
            anonymous(),
            harness.options(
                ActionType::ContainerRestart,
                TargetType::Container,
                "c1",
                Duration::from_secs(3),
            ),
        )
        .await
        .expect("the action succeeds");
    assert_eq!(result.status, ActionStatus::Success);
}

/// Go: `TestDispatcher_Timeout`
#[tokio::test]
async fn timeout() {
    let harness = harness().await;
    let _client = harness.dial().await;
    let error = harness
        .dispatcher
        .run(
            anonymous(),
            harness.options(
                ActionType::ContainerRestart,
                TargetType::Container,
                "c1",
                Duration::from_millis(100),
            ),
        )
        .await
        .expect_err("no answer comes");
    assert!(
        matches!(error, DispatchError::AgentTimeout),
        "error: got {error:?}, want AgentTimeout"
    );
}

/// Go: `TestDispatcher_AgentNotConnected`
#[tokio::test]
async fn agent_not_connected() {
    let harness = harness().await;
    let mut options = harness.options(
        ActionType::ContainerRestart,
        TargetType::Container,
        "c1",
        Duration::ZERO,
    );
    options.agent_id = "not-connected-agent".to_owned();
    let error = harness
        .dispatcher
        .run(anonymous(), options)
        .await
        .expect_err("the agent is not connected");
    assert!(
        !matches!(error, DispatchError::AgentTimeout),
        "should not be a timeout error — agent is not connected"
    );
    assert_eq!(
        error.to_string(),
        "send action to agent \"not-connected-agent\": send to agent \"not-connected-agent\": \
         agent not connected"
    );
}

/// Go: `TestDispatcher_SchedulerIdentity_RecordsScheduleTrigger`
#[tokio::test]
async fn scheduler_identity_records_schedule_trigger() {
    let harness = harness().await;
    let client = harness.dial().await;
    let _replied = reply_with(client, answer_with(ActionStatus::Success));
    harness
        .dispatcher
        .run(
            as_identity("scheduler", Role::Admin, Source::Scheduler),
            harness.options(
                ActionType::ServiceDigestRefresh,
                TargetType::Service,
                "svc1",
                Duration::from_secs(3),
            ),
        )
        .await
        .expect("the action succeeds");
    let events = harness.published.events();
    assert_eq!(events.len(), 1, "recorded events");
    assert_eq!(events[0].trigger, Trigger::Schedule);
}

/// Go: `TestDispatcher_RunID_PropagatesFromContext`
#[tokio::test]
async fn run_id_propagates_from_the_caller() {
    let harness = harness().await;
    let client = harness.dial().await;
    let _replied = reply_with(client, answer_with(ActionStatus::Success));
    harness
        .dispatcher
        .run(
            Origin::Caller(Caller::from_identity(None, "run-xyz")),
            harness.options(
                ActionType::ServiceDigestRefresh,
                TargetType::Service,
                "svc1",
                Duration::from_secs(3),
            ),
        )
        .await
        .expect("the action succeeds");
    let events = harness.published.events();
    assert_eq!(events.len(), 1, "recorded events");
    assert_eq!(events[0].run_id, "run-xyz");
}

/// A read-only call of `action` to the agent with `timeout`.
fn call_options(harness: &Harness, action: ActionType, timeout: Duration) -> CallOptions {
    CallOptions {
        agent_id: harness.agent_id().to_owned(),
        action,
        target_id: "svc1".to_owned(),
        timeout,
        ..CallOptions::default()
    }
}

/// Go: `TestDispatcher_Call_RecordsNoAudit`
#[tokio::test]
async fn call_records_no_audit() {
    let harness = harness().await;
    let client = harness.dial().await;
    let mut payload = answer_with(ActionStatus::Success);
    payload.output_ref = Some(OutputRef {
        inline: b"[]".to_vec(),
        url: String::new(),
    });
    let _replied = reply_with(client, payload);
    let mut options = call_options(
        &harness,
        ActionType::StatsContainers,
        Duration::from_secs(3),
    );
    options
        .params
        .insert("container_ids".to_owned(), "c1".to_owned());
    let result = harness
        .dispatcher
        .call(&options)
        .await
        .expect("the call succeeds");
    assert_eq!(result.status, ActionStatus::Success);
    assert!(harness.published.events().is_empty(), "audit events");
    assert!(all_rows(harness.db()).await.is_empty(), "audit rows");
}

/// Go: `TestDispatcher_Call_AgentNotConnected_RecordsNoAudit`
#[tokio::test]
async fn call_agent_not_connected_records_no_audit() {
    let harness = harness().await;
    let options = call_options(
        &harness,
        ActionType::StatsContainers,
        Duration::from_secs(1),
    );
    harness
        .dispatcher
        .call(&options)
        .await
        .expect_err("the agent is not connected");
    assert!(harness.published.events().is_empty(), "audit events");
}

/// Go: `TestDispatcher_Call_CallerCanceled_IsNotAgentTimeout`
#[tokio::test]
async fn call_caller_canceled_is_not_agent_timeout() {
    let harness = harness().await;
    let _client = harness.dial().await;
    let options = call_options(
        &harness,
        ActionType::StatsContainers,
        Duration::from_secs(30),
    );
    let error = harness
        .dispatcher
        .call_until(&options, async {
            tokio::time::sleep(Duration::from_millis(50)).await;
            StopReason::Canceled
        })
        .await
        .expect_err("the caller gives up");
    assert!(
        matches!(error, DispatchError::Canceled(StopReason::Canceled)),
        "error: got {error:?}, want a cancellation"
    );
    assert_eq!(
        error.to_string(),
        "dispatch canceled before agent replied: context canceled"
    );
}

/// Go: `TestDispatcher_Call_CallerDeadline_IsNotAgentTimeout`
#[tokio::test]
async fn call_caller_deadline_is_not_agent_timeout() {
    let harness = harness().await;
    let _client = harness.dial().await;
    let options = call_options(
        &harness,
        ActionType::StatsContainers,
        Duration::from_secs(30),
    );
    let error = harness
        .dispatcher
        .call_until(&options, async {
            tokio::time::sleep(Duration::from_millis(50)).await;
            StopReason::DeadlineExceeded
        })
        .await
        .expect_err("the caller's deadline passes");
    assert!(
        matches!(error, DispatchError::Canceled(StopReason::DeadlineExceeded)),
        "error: got {error:?}, want a cancellation by deadline"
    );
    assert_eq!(
        error.to_string(),
        "dispatch canceled before agent replied: context deadline exceeded"
    );
}

/// Go: `TestDispatcher_Call_AgentTimeoutBeforeCancel_StaysAgentTimeout`
#[tokio::test]
async fn call_agent_timeout_before_cancel_stays_agent_timeout() {
    let harness = harness().await;
    let _client = harness.dial().await;
    let options = call_options(
        &harness,
        ActionType::StatsContainers,
        Duration::from_millis(50),
    );
    let error = harness
        .dispatcher
        .call_until(&options, async {
            tokio::time::sleep(Duration::from_millis(500)).await;
            StopReason::Canceled
        })
        .await
        .expect_err("the budget runs out");
    assert!(
        matches!(error, DispatchError::AgentTimeout),
        "error: got {error:?}, want AgentTimeout"
    );
}

/// The request future dropped mid-dispatch (a client gone): the operation runs on, on its own
/// task, to the settlement the agent's answer decides.
///
/// Go: `TestDispatcher_Run_CallerCanceled_StillCompletes`
#[tokio::test]
async fn a_dropped_request_future_still_settles() {
    let harness = harness().await;
    let mut client = harness.dial().await;
    let replied = tokio::spawn(async move {
        let request = read_action_request(&mut client).await;
        tokio::time::sleep(Duration::from_millis(150)).await;
        answer(
            &mut client,
            &request.id,
            &answer_with(ActionStatus::Success),
        )
        .await;
        client
    });
    let running = harness.dispatcher.run(
        anonymous(),
        harness.options(
            ActionType::ContainerRestart,
            TargetType::Container,
            "c1",
            Duration::from_secs(5),
        ),
    );
    tokio::select! {
        outcome = running => panic!("the run returned before the agent answered: {outcome:?}"),
        () = tokio::time::sleep(Duration::from_millis(50)) => {}
    }
    let _client = replied.await.expect("the agent answered");
    let deadline = tokio::time::Instant::now() + SESSION_WAIT;
    loop {
        let rows = rows_for(harness.db(), TargetType::Container, "c1").await;
        if let Some(row) = rows.first() {
            assert_eq!(row.result, "success", "the settled row");
            break;
        }
        assert!(
            tokio::time::Instant::now() < deadline,
            "the dropped operation never settled"
        );
        tokio::time::sleep(Duration::from_millis(10)).await;
    }
    assert!(
        intent_of(harness.db(), TargetType::Container, "c1")
            .await
            .is_none(),
        "the lease is released"
    );
}

/// Go: `TestDispatcher_ServiceRestart_CountsMetric`
#[tokio::test]
async fn service_restart_counts_metric() {
    let harness = harness().await;
    let client = harness.dial().await;
    let _replied = reply_with(client, answer_with(ActionStatus::Success));
    harness
        .dispatcher
        .run(
            anonymous(),
            harness.options(
                ActionType::ServiceRestart,
                TargetType::Service,
                "svc-1",
                Duration::from_secs(3),
            ),
        )
        .await
        .expect("the restart succeeds");
    assert_eq!(harness.counters.restarts.load(Ordering::SeqCst), 1);
    assert_eq!(harness.counters.removals.load(Ordering::SeqCst), 0);
}

/// Go: `TestDispatcher_FailedServiceRestart_CountsNothing`
#[tokio::test]
async fn failed_service_restart_counts_nothing() {
    let harness = harness().await;
    let mut options = harness.options(
        ActionType::ServiceRestart,
        TargetType::Service,
        "svc-1",
        Duration::ZERO,
    );
    options.agent_id = "not-connected-agent".to_owned();
    harness
        .dispatcher
        .run(anonymous(), options)
        .await
        .expect_err("the agent is not connected");
    assert_eq!(harness.counters.restarts.load(Ordering::SeqCst), 0);
}

/// Go: `TestComposeRefreshDeadlinesAreOrdered` (the dispatcher's rungs; the agent's are the
/// agent port's)
#[test]
fn compose_refresh_deadlines_are_ordered() {
    let operation = super::operation_budget_for(super::COMPOSE_REFRESH_TIMEOUT);
    assert!(
        super::COMPOSE_REFRESH_TIMEOUT < super::INTENT_EXPIRY,
        "an intent outlives the dispatch it leases"
    );
    assert!(
        super::COMPOSE_REFRESH_TIMEOUT < operation,
        "the operation outlives the wait it contains"
    );
    assert!(
        operation < super::INTENT_EXPIRY,
        "and is still settled before the sweep would settle it"
    );
    assert!(
        super::COMPOSE_REFRESH_TIMEOUT > Duration::from_secs(60),
        "the compose refresh timeout is above the default-timeout order of magnitude"
    );
}
