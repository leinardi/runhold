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

//! The manager's test harness (`manager_harness_test.go`): a real in-memory database seeded with
//! containers of [`AGENT`], a fake hub whose sinks the test feeds as the agent would, and a fake
//! auditor that can fail, slow or hold a write.

use std::collections::HashMap;
use std::fmt;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use futures_util::future::BoxFuture;
use jiff::{SignedDuration, Timestamp};
use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::{
    ActionRequestPayload, ActionType, Envelope, ErrorCode, MessageType, TerminalEndPayload,
    TerminalInputPayload, TerminalOutputPayload, TerminalResizePayload, TerminalStartedPayload,
};
use serde::Serialize;
use service_kit::tokio_util::sync::CancellationToken;
use tokio::time::Instant;

use super::{
    AgentHub, Attachment, AuditFailure, Frame, Manager, RecordAudit, STARTUP_TIMEOUT, StartParams,
    TerminalError, Timing,
};
use crate::audit::Event;
use crate::auth::identity::{Identity, Role, Source};
use crate::config::Terminal;
use crate::db::repo::agents::{InsertAgent, insert_agent};
use crate::db::repo::containers::{UpsertContainer, upsert_container};
use crate::hub::SendError;
use crate::hub::terminal::{Feed, TerminalSink};
use crate::hub::testing::{test_clock, wait_for};
use crate::metrics::Noop;

mod attach;
mod audit;
mod close;
mod detach;
mod end;
mod input;
mod internal;
mod limits;
mod ordering;
mod race;
mod slow_client;
mod start;

/// How long a test waits for another task's work (`terminalWaitTimeout`): generous, since the
/// sessions run real actors.
pub(crate) const WAIT: Duration = Duration::from_secs(5);

/// The wait for an end the agent never answers, in the tests of that wait (`shortEndingTimeout`).
pub(crate) const SHORT_ENDING: Duration = Duration::from_millis(200);

/// Every other test's wait for the agent's end (`harnessEndingTimeout`).
pub(crate) const HARNESS_ENDING: Duration = Duration::from_secs(1);

/// The agent every seeded container runs on (`testAgentID`).
pub(crate) const AGENT: &str = "test-agent";

/// The seeded container (`testContainerID`).
pub(crate) const CONTAINER: &str = "cont-term-test";

/// An admin signed in locally.
pub(crate) fn alice() -> Identity {
    identity("alice", Source::LocalAdmin)
}

/// Another admin signed in locally.
pub(crate) fn bob() -> Identity {
    identity("bob", Source::LocalAdmin)
}

/// Alice through an API token: ownership is the pair, so a different owner.
pub(crate) fn alice_via_token() -> Identity {
    identity("alice", Source::ApiToken)
}

fn identity(actor: &str, source: Source) -> Identity {
    Identity {
        actor: actor.to_owned(),
        role: Role::Admin,
        source,
    }
}

/// `enabledCfg`.
pub(crate) fn enabled_config() -> Terminal {
    Terminal {
        enabled: true,
        default_shells: vec!["/bin/bash".to_owned(), "/bin/sh".to_owned()],
        max_idle: SignedDuration::ZERO,
        max_session_lifetime: SignedDuration::ZERO,
        max_sessions: 32,
        max_sessions_per_owner: 8,
        max_sessions_per_agent: 8,
        require_reauth: false,
        record_metadata: false,
    }
}

/// Locks a fake's state; a test that panicked under it already failed.
fn locked<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(PoisonError::into_inner)
}

/// The hub's stand-in (`fakeHub`): every sink is a [`Feed`] the test drives as the agent.
#[derive(Default)]
pub(crate) struct FakeHub {
    state: Mutex<HubState>,
}

#[derive(Default)]
struct HubState {
    feeds: HashMap<String, Feed>,
    sent: Vec<Envelope>,
    send_wait_calls: Vec<Envelope>,
    send_fails: bool,
    /// Holds every queued send until cancelled: the agent's socket slow, not broken.
    send_wait_block: Option<CancellationToken>,
}

impl fmt::Debug for FakeHub {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.debug_struct("FakeHub").finish_non_exhaustive()
    }
}

impl AgentHub for FakeHub {
    fn send_and_register_terminal_sink(
        &self,
        session_id: &str,
        agent_id: &str,
        envelope: Envelope,
    ) -> Result<TerminalSink, SendError> {
        let mut state = locked(&self.state);
        if state.send_fails {
            return Err(SendError::NotConnected(agent_id.to_owned()));
        }
        state.sent.push(envelope);
        let (feed, sink) = Feed::new(agent_id);
        state.feeds.insert(session_id.to_owned(), feed);
        Ok(sink)
    }

    fn unregister_terminal_sink(&self, session_id: &str) {
        locked(&self.state).feeds.remove(session_id);
    }

    fn send_wait<'call>(
        &'call self,
        cancel: &'call CancellationToken,
        agent_id: &'call str,
        envelope: Envelope,
    ) -> BoxFuture<'call, Result<(), SendError>> {
        Box::pin(async move {
            let block = locked(&self.state).send_wait_block.clone();
            if let Some(block) = block {
                tokio::select! {
                    () = block.cancelled() => {}
                    () = cancel.cancelled() => {
                        return Err(SendError::Canceled(agent_id.to_owned()));
                    }
                }
            }
            if cancel.is_cancelled() {
                return Err(SendError::Canceled(agent_id.to_owned()));
            }
            locked(&self.state).send_wait_calls.push(envelope);
            Ok(())
        })
    }
}

impl FakeHub {
    /// Makes every start fail as an absent agent does.
    pub(crate) fn fail_sends(&self) {
        locked(&self.state).send_fails = true;
    }

    /// Holds every queued send until the returned token is cancelled.
    pub(crate) fn block_send_waits(&self) -> CancellationToken {
        let release = CancellationToken::new();
        locked(&self.state).send_wait_block = Some(release.clone());
        release
    }

    /// The agent sends `envelope` for `session_id` (`deliver`); whether a sink took it.
    pub(crate) fn deliver(&self, session_id: &str, envelope: Envelope) -> bool {
        let state = locked(&self.state);
        let Some(feed) = state.feeds.get(session_id) else {
            return false;
        };
        feed.deliver(envelope);
        true
    }

    /// The agent's socket goes away (`disconnectAgent`).
    pub(crate) fn disconnect_agent(&self, session_id: &str) -> bool {
        locked(&self.state)
            .feeds
            .get(session_id)
            .map(Feed::disconnect)
            .is_some()
    }

    /// The hub drops a frame for lack of room (`overflowSink`).
    pub(crate) fn overflow_sink(&self, session_id: &str) -> bool {
        locked(&self.state)
            .feeds
            .get(session_id)
            .map(Feed::overflow)
            .is_some()
    }

    /// The sessions with a sink.
    pub(crate) fn registered(&self) -> Vec<String> {
        locked(&self.state).feeds.keys().cloned().collect()
    }

    /// Whether `session_id` has a sink (`sinkRegistered`).
    pub(crate) fn sink_registered(&self, session_id: &str) -> bool {
        locked(&self.state).feeds.contains_key(session_id)
    }

    /// The starts dispatched (`sentEnvelopes`).
    pub(crate) fn sent(&self) -> Vec<Envelope> {
        locked(&self.state).sent.clone()
    }

    /// The envelopes the sender handed over (`sendWaitEnvelopes`).
    pub(crate) fn send_waits(&self) -> Vec<Envelope> {
        locked(&self.state).send_wait_calls.clone()
    }
}

/// The auditor's stand-in (`fakeAuditor`).
#[derive(Default)]
pub(crate) struct FakeAuditor {
    state: Mutex<AuditState>,
}

#[derive(Default)]
struct AuditState {
    events: Vec<Event>,
    fail_on: HashMap<String, u32>,
    delay: Option<(String, Duration)>,
    hold: Option<Hold>,
}

/// The next write of `action` blocks until `release`; `entered` fires as it begins.
struct Hold {
    action: String,
    entered: CancellationToken,
    release: CancellationToken,
}

impl fmt::Debug for FakeAuditor {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("FakeAuditor")
            .finish_non_exhaustive()
    }
}

impl RecordAudit for FakeAuditor {
    fn record<'call>(
        &'call self,
        event: &'call mut Event,
        cancel: &'call CancellationToken,
    ) -> BoxFuture<'call, Result<(), AuditFailure>> {
        Box::pin(async move {
            let (failing, delay, hold) = {
                let mut state = locked(&self.state);
                let failing = match state.fail_on.get_mut(&event.action) {
                    Some(remaining) if *remaining > 0 => {
                        *remaining -= 1;
                        true
                    }
                    Some(_) | None => false,
                };
                let delay = state
                    .delay
                    .as_ref()
                    .filter(|(action, _)| *action == event.action)
                    .map(|(_, delay)| *delay);
                let hold = if !failing
                    && state
                        .hold
                        .as_ref()
                        .is_some_and(|hold| hold.action == event.action)
                {
                    state.hold.take()
                } else {
                    None
                };
                (failing, delay, hold)
            };
            if failing {
                return Err(AuditFailure("audit write failed".to_owned()));
            }
            if let Some(hold) = hold {
                hold.entered.cancel();
                tokio::select! {
                    () = hold.release.cancelled() => {}
                    () = cancel.cancelled() => return Err(AuditFailure::canceled()),
                }
            }
            if let Some(delay) = delay {
                tokio::select! {
                    () = tokio::time::sleep(delay) => {}
                    () = cancel.cancelled() => return Err(AuditFailure::canceled()),
                }
            }
            if cancel.is_cancelled() {
                return Err(AuditFailure::canceled());
            }
            locked(&self.state).events.push(event.clone());
            Ok(())
        })
    }
}

impl FakeAuditor {
    /// Fails the next `times` writes of `action` (`failNext`).
    pub(crate) fn fail_next(&self, action: &str, times: u32) {
        locked(&self.state).fail_on.insert(action.to_owned(), times);
    }

    /// Delays every write of `action` (`sleepOn`).
    pub(crate) fn sleep_on(&self, action: &str, delay: Duration) {
        locked(&self.state).delay = Some((action.to_owned(), delay));
    }

    /// Holds the next write of `action` (`holdOn`): the first token fires as it begins, the
    /// second releases it.
    pub(crate) fn hold_on(&self, action: &str) -> (CancellationToken, CancellationToken) {
        let entered = CancellationToken::new();
        let release = CancellationToken::new();
        locked(&self.state).hold = Some(Hold {
            action: action.to_owned(),
            entered: entered.clone(),
            release: release.clone(),
        });
        (entered, release)
    }

    /// Every event written (`recorded`).
    pub(crate) fn recorded(&self) -> Vec<Event> {
        locked(&self.state).events.clone()
    }

    /// Every action written, in order (`actions`).
    pub(crate) fn actions(&self) -> Vec<String> {
        self.recorded()
            .into_iter()
            .map(|event| event.action)
            .collect()
    }

    /// How many `action` records were written (`countOf`).
    pub(crate) fn count_of(&self, action: &str) -> usize {
        self.actions().iter().filter(|got| *got == action).count()
    }

    /// The newest `action` record (`lastOf`).
    pub(crate) fn last_of(&self, action: &str) -> Option<Event> {
        self.recorded()
            .into_iter()
            .rev()
            .find(|event| event.action == action)
    }
}

/// Waits for a write held by [`FakeAuditor::hold_on`] to begin (`awaitEntered`).
pub(crate) async fn await_entered(entered: &CancellationToken, what: &str) {
    tokio::time::timeout(Duration::from_secs(10), entered.cancelled())
        .await
        .unwrap_or_else(|_| panic!("{what} never began"));
}

/// A manager, its hub and its auditor (`setupManager`).
pub(crate) struct Harness {
    pub(crate) manager: Manager,
    pub(crate) hub: Arc<FakeHub>,
    pub(crate) auditor: Arc<FakeAuditor>,
}

impl Harness {
    /// A manager on `config`, with [`HARNESS_ENDING`] for the end wait.
    pub(crate) async fn new(config: Terminal) -> Self {
        Self::with(config, &[], HARNESS_ENDING).await
    }

    /// A manager on `config` with `extra` containers seeded and `ending` for the end wait.
    pub(crate) async fn with(config: Terminal, extra: &[&str], ending: Duration) -> Self {
        Self::with_timing(
            config,
            extra,
            Timing {
                startup: STARTUP_TIMEOUT,
                ending,
            },
        )
        .await
    }

    /// A manager on `config` with `extra` containers seeded and `timing` for its waits.
    pub(crate) async fn with_timing(config: Terminal, extra: &[&str], timing: Timing) -> Self {
        let db = crate::db::testing::memory().await;
        insert_agent(
            &db,
            &InsertAgent {
                agent_id: AGENT,
                token_hash: "unused-in-this-test",
                hostname: "term-test-host",
                display_name: "term-test-host",
                os: "linux",
                arch: "amd64",
                engine_version: "27.0.0",
                swarm_role: "worker",
                enrolled_at: Timestamp::UNIX_EPOCH,
            },
        )
        .await
        .expect("seed agent");
        for container in std::iter::once(&CONTAINER).chain(extra) {
            upsert_container(
                &db,
                &UpsertContainer {
                    container_id: (*container).to_owned(),
                    agent_id: Some(AGENT.to_owned()),
                    name: format!("{container}-name"),
                    image_ref: "alpine:3".to_owned(),
                    status: "running".to_owned(),
                    ..UpsertContainer::default()
                },
            )
            .await
            .expect("seed container");
        }
        let hub = Arc::new(FakeHub::default());
        let auditor = Arc::new(FakeAuditor::default());
        let manager = Manager::with_timing(
            db,
            Arc::clone(&hub) as Arc<dyn AgentHub>,
            Arc::clone(&auditor) as Arc<dyn RecordAudit>,
            None,
            config,
            test_clock(),
            Arc::new(Noop),
            timing,
        );
        Self {
            manager,
            hub,
            auditor,
        }
    }

    /// Starts a session on [`CONTAINER`] for `identity` (`startSession`).
    pub(crate) async fn start(&self, identity: &Identity) -> Attachment {
        self.start_on(identity, CONTAINER).await
    }

    /// Starts a session on `container` for `identity`.
    pub(crate) async fn start_on(&self, identity: &Identity, container: &str) -> Attachment {
        self.manager
            .start(identity, start_params(container, ""))
            .await
            .expect("Start")
    }

    /// Starts a session and plays the agent's started back, leaving it attached and running
    /// (`startAndAwaitStarted`).
    pub(crate) async fn start_started(&self, identity: &Identity) -> Attachment {
        let attachment = self.start(identity).await;
        assert!(
            self.hub.deliver(
                &attachment.session_id,
                started_env(&attachment.session_id, "/bin/bash")
            ),
            "no sink registered for the new session"
        );
        let frame = await_frame(&attachment, Duration::from_secs(3)).await;
        assert!(
            matches!(frame, Frame::Started { .. }),
            "first frame {frame:?}, want started"
        );
        attachment
    }

    /// Waits until every session finished ending (`waitForNoSessions`).
    pub(crate) async fn wait_for_no_sessions(&self) {
        let deadline = Instant::now() + WAIT;
        loop {
            if self
                .manager
                .sessions(Instant::now() + WAIT)
                .await
                .is_empty()
            {
                return;
            }
            assert!(
                Instant::now() < deadline,
                "timed out waiting for every session to finish ending"
            );
            tokio::time::sleep(Duration::from_millis(5)).await;
        }
    }

    /// Waits for at least one `action` record (`waitForAudit`).
    pub(crate) async fn wait_for_audit(&self, action: &str) {
        wait_for(WAIT, &format!("a {action} audit record"), || {
            self.auditor.count_of(action) >= 1
        })
        .await;
    }

    /// Waits for `want` resizes to reach the agent and returns their rows (`waitForResizeRows`).
    pub(crate) async fn wait_for_resize_rows(&self, want: usize) -> Vec<u16> {
        wait_for(WAIT, &format!("{want} resize envelopes"), || {
            self.resize_rows().len() >= want
        })
        .await;
        self.resize_rows()
    }

    /// The rows of every resize the agent was sent (`resizeRows`).
    pub(crate) fn resize_rows(&self) -> Vec<u16> {
        self.hub
            .send_waits()
            .iter()
            .filter(|envelope| envelope.message_type == MessageType::TerminalResize)
            .filter_map(|envelope| envelope.payload::<TerminalResizePayload>().ok())
            .map(|payload| payload.rows)
            .collect()
    }

    /// Whether a `terminal.stop` reached the agent (`stopEnvelopeSent`).
    pub(crate) fn stop_sent(&self) -> bool {
        self.hub
            .send_waits()
            .iter()
            .chain(self.hub.sent().iter())
            .any(is_stop)
    }

    /// Waits for a `terminal.stop` to reach the agent (`waitForStopEnvelope`).
    pub(crate) async fn wait_for_stop(&self) {
        wait_for(WAIT, "a terminal.stop to reach the agent", || {
            self.stop_sent()
        })
        .await;
    }

    /// Waits until the manager refuses starts, the first effect of a close (`waitForClosing`).
    pub(crate) async fn wait_for_closing(&self) {
        let deadline = Instant::now() + WAIT;
        loop {
            if matches!(
                self.manager
                    .start(&alice(), start_params(CONTAINER, ""))
                    .await,
                Err(TerminalError::Closing)
            ) {
                return;
            }
            assert!(
                Instant::now() < deadline,
                "timed out waiting for the manager to refuse starts"
            );
            tokio::time::sleep(Duration::from_millis(5)).await;
        }
    }

    /// Whether `want` reached the agent as input (`inputReached`).
    pub(crate) fn input_reached(&self, want: &str) -> bool {
        self.hub.send_waits().iter().any(|envelope| {
            envelope.message_type == MessageType::TerminalInput
                && envelope
                    .payload::<TerminalInputPayload>()
                    .is_ok_and(|payload| payload.data.as_deref() == Some(want.as_bytes()))
        })
    }

    /// Waits for `want` to reach the agent as input (`waitForInput`).
    pub(crate) async fn wait_for_input(&self, want: &str) {
        wait_for(WAIT, &format!("input {want} to reach the agent"), || {
            self.input_reached(want)
        })
        .await;
    }
}

/// A start of `container` at 80x24, running `cmd` (the default shells when empty).
pub(crate) fn start_params(container: &str, cmd: &str) -> StartParams {
    StartParams {
        container_id: container.to_owned(),
        cmd: cmd.to_owned(),
        cols: 80,
        rows: 24,
    }
}

/// Whether `envelope` is a `terminal.stop` action (`isStopEnvelope`).
pub(crate) fn is_stop(envelope: &Envelope) -> bool {
    envelope.message_type == MessageType::ActionRequest
        && envelope
            .payload::<ActionRequestPayload>()
            .is_ok_and(|payload| payload.action == ActionType::TerminalStop)
}

/// The next frame within `timeout`, output acknowledged as a healthy writer would, so the slow
/// client check fires only where a test wants it (`pollFrame`).
pub(crate) async fn poll_frame(attachment: &Attachment, timeout: Duration) -> Option<Frame> {
    let deadline = Instant::now() + timeout;
    loop {
        let notified = attachment.notified();
        if let Some(frame) = attachment.poll() {
            if let Frame::Output { offset, .. } = &frame {
                attachment.ack(*offset);
            }
            return Some(frame);
        }
        if tokio::time::timeout_at(deadline, notified).await.is_err() {
            return None;
        }
    }
}

/// The next frame, or a failed test (`awaitFrame`).
pub(crate) async fn await_frame(attachment: &Attachment, timeout: Duration) -> Frame {
    poll_frame(attachment, timeout)
        .await
        .expect("timeout waiting for a session frame")
}

/// Drains frames until an exit, collecting the output on the way (`awaitKind`).
pub(crate) async fn await_exit(attachment: &Attachment) -> (Frame, String) {
    let deadline = Instant::now() + Duration::from_secs(3);
    let mut output = Vec::new();
    while let Some(frame) = poll_frame(
        attachment,
        deadline.saturating_duration_since(Instant::now()),
    )
    .await
    {
        match frame {
            Frame::Output { ref data, .. } => output.extend_from_slice(data),
            Frame::Exit { .. } => return (frame, String::from_utf8_lossy(&output).into_owned()),
            Frame::Started { .. } | Frame::Attached { .. } | Frame::Error { .. } => {}
        }
    }
    panic!("timeout waiting for an exit frame");
}

/// The reason of an exit frame.
pub(crate) fn exit_reason(frame: &Frame) -> &str {
    match frame {
        Frame::Exit { reason, .. } => reason,
        other @ (Frame::Started { .. }
        | Frame::Attached { .. }
        | Frame::Output { .. }
        | Frame::Error { .. }) => panic!("frame {other:?}, want an exit"),
    }
}

/// An agent frame of `message_type` carrying `payload` (`envelopeOf`).
fn envelope_of<T: Serialize>(message_type: MessageType, payload: &T) -> Envelope {
    Envelope::new(
        message_type,
        String::new(),
        GoTime::utc(Timestamp::UNIX_EPOCH),
        payload,
    )
    .expect("an agent envelope")
}

/// The agent's `terminal.started` (`startedEnv`).
pub(crate) fn started_env(session_id: &str, shell: &str) -> Envelope {
    envelope_of(
        MessageType::TerminalStarted,
        &TerminalStartedPayload {
            session_id: session_id.to_owned(),
            shell: shell.to_owned(),
            tried: Vec::new(),
        },
    )
}

/// The agent's `terminal.output` (`outputEnv`).
pub(crate) fn output_env(session_id: &str, data: &[u8]) -> Envelope {
    envelope_of(
        MessageType::TerminalOutput,
        &TerminalOutputPayload {
            session_id: session_id.to_owned(),
            data: Some(data.to_vec()),
        },
    )
}

/// The agent's `terminal.end` (`endEnv`).
pub(crate) fn end_env(session_id: &str, reason: &str, exit_code: Option<i64>) -> Envelope {
    envelope_of(
        MessageType::TerminalEnd,
        &TerminalEndPayload {
            session_id: session_id.to_owned(),
            reason: reason.to_owned(),
            exit_code,
            ..TerminalEndPayload::default()
        },
    )
}

/// The agent's classified `terminal.end` (`classifiedEndEnv`).
pub(crate) fn classified_end_env(
    session_id: &str,
    reason: &str,
    code: ErrorCode,
    message: &str,
) -> Envelope {
    envelope_of(
        MessageType::TerminalEnd,
        &TerminalEndPayload {
            session_id: session_id.to_owned(),
            reason: reason.to_owned(),
            code,
            message: message.to_owned(),
            ..TerminalEndPayload::default()
        },
    )
}

/// A record's details as JSON (`detailsOf`).
pub(crate) fn details_of(event: &Event) -> serde_json::Value {
    serde_json::from_str(&event.prev_state)
        .unwrap_or_else(|error| panic!("details {:?}: {error}", event.prev_state))
}

/// A detail's text, empty when absent.
pub(crate) fn detail_str(event: &Event, key: &str) -> String {
    details_of(event)[key]
        .as_str()
        .unwrap_or_default()
        .to_owned()
}

/// A deadline no test reaches.
pub(crate) fn far() -> Instant {
    Instant::now() + Duration::from_secs(60)
}
