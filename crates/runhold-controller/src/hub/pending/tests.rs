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

//! The pending entries and the sends (`pending_internal_test.go`, `send_test.go`,
//! `register_send_test.go`, `sendwait_internal_test.go`).

use std::sync::Arc;
use std::time::Duration;

use runhold_protocol::wire::{ActionResultPayload, ActionStatus, Envelope, MessageType};
use service_kit::tokio_util::sync::CancellationToken;
use tokio::sync::mpsc;

use super::super::session::Session;
use super::super::testing::{
    self, Options, SESSION_WAIT, envelope, read, setup, sync_session, wait_session_gone, write,
};
use super::super::{Hub, PingConfig, SendError};
use super::{PendingEntry, PendingOutcome, Recipient};
use crate::metrics::Noop;

/// The one agent these tests' sessions belong to (`testAgentID`).
const AGENT: &str = "agent-1";

/// A hub with no database behind it, for the bookkeeping alone (`pendingHub`).
async fn pending_hub(sessions: &[&Arc<Session>]) -> Hub {
    let hub = Hub::new(
        crate::db::testing::memory().await,
        None,
        testing::test_clock(),
        Arc::new(Noop),
        PingConfig::default(),
    );
    for session in sessions {
        hub.install_session_for_test(session);
    }
    hub
}

/// A live session of [`AGENT`] (`namedSession`); the receiver keeps its buffer open.
fn named_session(session_id: &str) -> (Arc<Session>, mpsc::Receiver<Envelope>) {
    let (session, queue) = Session::new(AGENT.to_owned(), session_id.to_owned(), String::new());
    (session, queue)
}

fn action(id: &str) -> Envelope {
    Envelope {
        message_type: MessageType::ActionRequest,
        id: id.to_owned(),
        ..Envelope::default()
    }
}

fn send_action(hub: &Hub, id: &str) -> Arc<PendingEntry> {
    hub.register_and_send(AGENT, action(id))
        .expect("RegisterAndSend")
}

fn success() -> ActionResultPayload {
    ActionResultPayload {
        status: ActionStatus::Success,
        ..ActionResultPayload::default()
    }
}

fn require_pending(entry: &PendingEntry, why: &str) {
    assert!(
        !entry.is_done(),
        "entry finished with outcome {:?}; {why}",
        entry.current_outcome()
    );
}

/// The caller is handed the entry before the frame is enqueued: no answer can be accepted on an
/// entry it has not seen.
#[tokio::test]
async fn register_and_send_with_hands_over_the_entry_before_the_frame_leaves() {
    let (session, mut queue) = named_session("s-1");
    let hub = pending_hub(&[&session]).await;
    let mut seen = None;
    let entry = hub
        .register_and_send_with(AGENT, action("op-ordered"), Recipient::Any, |entry| {
            assert!(
                queue.try_recv().is_err(),
                "the frame left before the entry was handed over"
            );
            seen = Some(Arc::clone(entry));
        })
        .expect("RegisterAndSend");
    assert!(Arc::ptr_eq(&entry, &seen.expect("handed over")));
    assert_eq!(queue.try_recv().expect("then enqueued").id, "op-ordered");
}

/// A result from a session the action was not sent on is not its owner's answer: the entry
/// stays pending, and the owner's teardown then finishes it disconnected.
/// Go: `TestCompletePending_ResultFromAnotherSessionIsDropped`
#[tokio::test]
async fn complete_pending_result_from_another_session_is_dropped() {
    let (owner, _owner_queue) = named_session("session-owner");
    let hub = pending_hub(&[&owner]).await;
    let entry = send_action(&hub, "op-1");
    let (replacement, _queue) = named_session("session-replacement");
    hub.complete_pending(&replacement, "op-1", success());
    require_pending(&entry, "a non-owner's result must leave it pending");
    hub.finish_session_entries(&owner);
    assert_eq!(entry.outcome().await.0, PendingOutcome::Disconnected);
}

/// A result that arrives after the entry finished disconnected is dropped; the outcome stands.
/// Go: `TestCompletePending_LateResultAfterDisconnectIsDropped`
#[tokio::test]
async fn complete_pending_late_result_after_disconnect_is_dropped() {
    let (owner, _queue) = named_session("session-owner");
    let hub = pending_hub(&[&owner]).await;
    let entry = send_action(&hub, "op-1");
    hub.finish_session_entries(&owner);
    hub.complete_pending(&owner, "op-1", success());
    let (outcome, result) = entry.outcome().await;
    assert_eq!(outcome, PendingOutcome::Disconnected);
    assert_eq!(result, None);
}

/// An accepted result wins over every later finish: the teardown, a timeout and a cancellation
/// all lose, and the waiter reads the result.
/// Go: `TestPendingEntry_AcceptedResultWinsOverEveryLaterFinish`
#[tokio::test]
async fn pending_entry_accepted_result_wins_over_every_later_finish() {
    let (owner, _queue) = named_session("session-owner");
    let hub = pending_hub(&[&owner]).await;
    let entry = send_action(&hub, "op-1");
    hub.complete_pending(&owner, "op-1", success());
    hub.finish_session_entries(&owner);
    for outcome in [PendingOutcome::Timeout, PendingOutcome::Canceled] {
        assert!(
            !entry.finish(outcome),
            "{outcome:?} won over an accepted result"
        );
    }
    let (outcome, result) = entry.outcome().await;
    assert_eq!(outcome, PendingOutcome::Result);
    assert_eq!(
        result.map(|result| result.status),
        Some(ActionStatus::Success)
    );
}

/// Decision 4's result-then-close race on a real socket, 200 times: the agent answers and its
/// socket closes right after; the teardown's disconnect never replaces the accepted result.
/// Go: `TestPendingEntry_AcceptedResultWinsOverEveryLaterFinish` (the hub half of
/// `TestDispatcher_ResultThenCloseKeepsTheResult`)
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn a_result_then_close_keeps_the_result() {
    let fixture = setup(Options::default()).await;
    for round in 0..200 {
        let mut client = fixture.dial(fixture.agent_id).await;
        let id = format!("op-result-then-close-{round}");
        let entry = fixture
            .hub
            .register_and_send(fixture.agent_id, action(&id))
            .expect("the action is sent");
        let _request = read(&mut client, SESSION_WAIT).await;
        write(
            &mut client,
            &envelope(MessageType::ActionResult, &id, &success()),
        )
        .await;
        let _ = client.close(None).await;
        drop(client);
        let (outcome, _) = tokio::time::timeout(SESSION_WAIT, entry.outcome())
            .await
            .expect("the entry finishes");
        fixture.hub.release_pending(&entry);
        assert_eq!(outcome, PendingOutcome::Result, "round {round}");
        wait_session_gone(&fixture.hub, fixture.agent_id).await;
    }
}

/// A superseded session's teardown finishes only its own entries, never those of the session
/// that replaced it.
/// Go: `TestFinishSessionEntries_SupersededTeardownLeavesTheReplacementsEntries`
#[tokio::test]
async fn finish_session_entries_superseded_teardown_leaves_the_replacements_entries() {
    let (old, _old_queue) = named_session("session-old");
    let hub = pending_hub(&[&old]).await;
    let old_entry = send_action(&hub, "op-old");
    let (replacement, _queue) = named_session("session-new");
    hub.install_session_for_test(&replacement);
    let new_entry = send_action(&hub, "op-new");
    hub.finish_session_entries(&old);
    assert_eq!(old_entry.outcome().await.0, PendingOutcome::Disconnected);
    require_pending(
        &new_entry,
        "the superseded session's teardown must not finish it",
    );
    hub.finish_session_entries(&replacement);
    assert_eq!(new_entry.outcome().await.0, PendingOutcome::Disconnected);
}

/// A send to a session whose read loop already exited is a plain failure and leaves nothing
/// registered.
/// Go: `TestRegisterAndSend_ClosedSessionRegistersNothing`
#[tokio::test]
async fn register_and_send_closed_session_registers_nothing() {
    let (session, _queue) = named_session("session-closed");
    session.done().cancel();
    let hub = pending_hub(&[&session]).await;
    let sent = hub.register_and_send(AGENT, action("op-1"));
    assert_eq!(sent.err(), Some(SendError::SessionClosed(AGENT.to_owned())));
    assert_eq!(hub.pending_count_for_test(), 0);
}

/// An agent reconnecting while a send holds the registry lock cannot interleave: the entry's
/// owner is the session that got the frame, and that session's teardown finishes it.
/// Go: `TestRegisterAndSend_ReconnectDuringSendCannotInterleave`
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn register_and_send_reconnect_during_send_cannot_interleave() {
    let fixture = Arc::new(setup(Options::default()).await);
    let mut first = fixture.dial(fixture.agent_id).await;
    let first_session = fixture
        .hub
        .current_session_id(fixture.agent_id)
        .expect("a session");
    let (reconnected_send, mut reconnected) = mpsc::unbounded_channel();
    let runtime = tokio::runtime::Handle::current();
    let dialing = Arc::clone(&fixture);
    fixture.hub.set_before_enqueue_for_test(move || {
        let dialing = Arc::clone(&dialing);
        let reconnected_send = reconnected_send.clone();
        runtime.spawn(async move {
            let client = dialing.dial_unregistered(dialing.agent_id).await;
            let _ = reconnected_send.send(client);
        });
        // A real window in which the reconnect runs as far as it can: its registration needs
        // the lock this send holds.
        std::thread::sleep(Duration::from_millis(100));
    });
    let entry = fixture
        .hub
        .register_and_send(fixture.agent_id, action("op-reconnect"))
        .expect("RegisterAndSend");
    assert_eq!(entry.owner_session_id(), Some(first_session.as_str()));
    let _second = reconnected.recv().await.expect("the reconnect");
    let outcome = tokio::time::timeout(SESSION_WAIT, entry.outcome())
        .await
        .expect("the superseded owner's teardown finishes the entry");
    fixture.hub.release_pending(&entry);
    assert_eq!(outcome.0, PendingOutcome::Disconnected);
    let _ = first.close(None).await;
}

/// Go: `TestSend_AgentNotConnected`
#[tokio::test]
async fn send_agent_not_connected() {
    let fixture = setup(Options::default()).await;
    let sent = fixture.hub.send("nonexistent-agent", action("ping"));
    assert_eq!(
        sent,
        Err(SendError::NotConnected("nonexistent-agent".to_owned()))
    );
}

/// Go: `TestSend_QueuesMessageToConnectedAgent`
#[tokio::test]
async fn send_queues_message_to_connected_agent() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial_unregistered(fixture.agent_id).await;
    fixture.wait_for_session(fixture.agent_id).await;
    fixture
        .hub
        .send(fixture.agent_id, action("test-msg-001"))
        .expect("Send");
    assert_eq!(read(&mut client, SESSION_WAIT).await.id, "test-msg-001");
    let _ = client.close(None).await;
}

/// Go: `TestPending_RoundTrip`
#[tokio::test]
async fn pending_round_trip() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial_unregistered(fixture.agent_id).await;
    fixture.wait_for_session(fixture.agent_id).await;
    let entry = fixture
        .hub
        .register_pending_for_test(fixture.agent_id, "action-req-001")
        .expect("the agent has a session to own the entry");
    let result = ActionResultPayload {
        operation_id: "op-001".to_owned(),
        status: ActionStatus::Success,
        ..ActionResultPayload::default()
    };
    write(
        &mut client,
        &envelope(MessageType::ActionResult, "action-req-001", &result),
    )
    .await;
    let (_, got) = tokio::time::timeout(Duration::from_secs(3), entry.outcome())
        .await
        .expect("the action result in time");
    fixture.hub.release_pending(&entry);
    let got = got.expect("a result");
    assert_eq!(got.status, ActionStatus::Success);
    assert_eq!(got.operation_id, "op-001");
}

/// Go: `TestPending_ReleasedEntryDropsResult`
#[tokio::test]
async fn pending_released_entry_drops_result() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let entry = fixture
        .hub
        .register_pending_for_test(fixture.agent_id, "req-123")
        .expect("the agent has a session to own the entry");
    fixture.hub.release_pending(&entry);
    let raw = serde_json::value::RawValue::from_string(r#"{"status":"success"}"#.to_owned())
        .expect("raw");
    write(
        &mut client,
        &Envelope {
            message_type: MessageType::ActionResult,
            id: "req-123".to_owned(),
            payload: Some(raw),
            ..Envelope::default()
        },
    )
    .await;
    sync_session(&fixture.hub, &mut client).await;
    require_pending(&entry, "a released entry must stay untouched");
}

/// Go: `TestSend_DropOnSessionClosed`
#[tokio::test]
async fn send_drop_on_session_closed() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial_unregistered(fixture.agent_id).await;
    let _ = client.close(None).await;
    wait_session_gone(&fixture.hub, fixture.agent_id).await;
    // After the session ends, a send fails without panicking.
    assert!(fixture.hub.send(fixture.agent_id, action("ping")).is_err());
}

/// Go: `TestSendWait_AgentNotConnected`
#[tokio::test]
async fn send_wait_agent_not_connected() {
    let fixture = setup(Options::default()).await;
    let sent = fixture
        .hub
        .send_wait(
            &CancellationToken::new(),
            "nonexistent-agent",
            action("ping"),
        )
        .await;
    assert_eq!(
        sent,
        Err(SendError::NotConnected("nonexistent-agent".to_owned()))
    );
}

/// With the buffer full (the client never reads), a cancelled caller is refused.
/// Go: `TestSendWait_ContextCanceled`
#[tokio::test]
async fn send_wait_context_canceled() {
    let fixture = setup(Options::default()).await;
    let _client = fixture.dial_unregistered(fixture.agent_id).await;
    fixture.wait_for_session(fixture.agent_id).await;
    // Send until the buffer is reported full: the client never reads, so once the socket's
    // buffers fill the write loop stalls.
    let large = "x".repeat(64 * 1024);
    let deadline = tokio::time::Instant::now() + Duration::from_secs(15);
    let mut full = false;
    while tokio::time::Instant::now() < deadline {
        let mut frame = action(&large);
        frame.message_type = MessageType::Ping;
        match fixture.hub.send(fixture.agent_id, frame) {
            Err(SendError::BufferFull(_)) => {
                full = true;
                break;
            }
            Err(error) => panic!("unexpected send error: {error}"),
            Ok(()) => tokio::task::yield_now().await,
        }
    }
    assert!(full, "timed out waiting for the agent send buffer to fill");
    let cancel = CancellationToken::new();
    cancel.cancel();
    let sent = fixture
        .hub
        .send_wait(&cancel, fixture.agent_id, action("ping"))
        .await;
    assert_eq!(sent, Err(SendError::Canceled(fixture.agent_id.to_owned())));
}

/// A cancelled caller is refused even with room in the buffer.
/// Go: `TestSendWait_ContextCanceledWithRoomInBuffer`
#[tokio::test]
async fn send_wait_context_canceled_with_room_in_buffer() {
    let fixture = setup(Options::default()).await;
    let _client = fixture.dial_unregistered(fixture.agent_id).await;
    fixture.wait_for_session(fixture.agent_id).await;
    let cancel = CancellationToken::new();
    cancel.cancel();
    let sent = fixture
        .hub
        .send_wait(&cancel, fixture.agent_id, action("ping"))
        .await;
    assert_eq!(sent, Err(SendError::Canceled(fixture.agent_id.to_owned())));
}

/// Go: `TestSendWait_DeliversWhenBufferHasRoom`
#[tokio::test]
async fn send_wait_delivers_when_buffer_has_room() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial_unregistered(fixture.agent_id).await;
    fixture.wait_for_session(fixture.agent_id).await;
    fixture
        .hub
        .send_wait(
            &CancellationToken::new(),
            fixture.agent_id,
            action("send-wait-001"),
        )
        .await
        .expect("SendWait");
    assert_eq!(read(&mut client, SESSION_WAIT).await.id, "send-wait-001");
}

/// Go: `TestSendWait_ClosedSessionWithRoomIsNotAccepted`
#[tokio::test]
async fn send_wait_closed_session_with_room_is_not_accepted() {
    let (session, mut queue) = Session::with_capacity(
        "sendwait-closed".to_owned(),
        "s".to_owned(),
        String::new(),
        1,
    );
    session.done().cancel();
    let hub = pending_hub(&[&session]).await;
    let sent = hub
        .send_wait(&CancellationToken::new(), "sendwait-closed", action("ping"))
        .await;
    assert_eq!(
        sent,
        Err(SendError::SessionClosed("sendwait-closed".to_owned()))
    );
    assert!(
        queue.try_recv().is_err(),
        "a frame was queued on a closed session; nothing will ever flush it"
    );
}

/// Go: `TestSendWait_CanceledCallerWithRoomIsNotAccepted`
#[tokio::test]
async fn send_wait_canceled_caller_with_room_is_not_accepted() {
    let (session, mut queue) = Session::with_capacity(
        "sendwait-canceled".to_owned(),
        "s".to_owned(),
        String::new(),
        1,
    );
    let hub = pending_hub(&[&session]).await;
    let cancel = CancellationToken::new();
    cancel.cancel();
    let sent = hub
        .send_wait(&cancel, "sendwait-canceled", action("ping"))
        .await;
    assert_eq!(
        sent,
        Err(SendError::Canceled("sendwait-canceled".to_owned()))
    );
    assert!(
        queue.try_recv().is_err(),
        "a frame was queued for a caller that had already gone away"
    );
}

/// A frame for a session that said what the agent runs as never reaches one that did not, a
/// replacement that connected after the caller judged the agent included; nothing is registered.
#[tokio::test]
async fn register_and_send_to_an_unidentified_session_registers_nothing() {
    let (session, _queue) = named_session("session-old-build");
    let hub = pending_hub(&[&session]).await;
    let sent = hub.register_and_send_to(AGENT, action("op-1"), Recipient::NamesItself);
    assert_eq!(sent.err(), Some(SendError::Unidentified(AGENT.to_owned())));
    assert_eq!(hub.pending_count_for_test(), 0);
    session.set_names_itself(true);
    hub.register_and_send_to(AGENT, action("op-2"), Recipient::NamesItself)
        .expect("a session that named itself gets the frame");
}

/// A pinned refresh never reaches a session whose hello did not list it: an older agent would
/// answer it as unknown. Nothing is registered for the refused frame.
#[tokio::test]
async fn register_and_send_to_a_session_without_the_pinned_refresh_registers_nothing() {
    let (session, _queue) = named_session("session-old-agent");
    let hub = pending_hub(&[&session]).await;
    let sent = hub.register_and_send_to(AGENT, action("op-1"), Recipient::PinsRefreshes);
    assert_eq!(
        sent.err(),
        Some(SendError::NoPinnedRefresh(AGENT.to_owned()))
    );
    assert_eq!(hub.pending_count_for_test(), 0);
    assert!(!hub.pins_refreshes(AGENT));
    session.set_capabilities(&[runhold_protocol::wire::CAPABILITY_PINNED_REFRESH.to_owned()]);
    assert!(hub.pins_refreshes(AGENT));
    hub.register_and_send_to(AGENT, action("op-2"), Recipient::PinsRefreshes)
        .expect("a session that executes it gets the frame");
}
