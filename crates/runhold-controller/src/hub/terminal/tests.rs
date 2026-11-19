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

//! The terminal sinks and decision 6's byte budget (`terminal_sink_test.go`, `send_test.go`).
//!
//! Every frame a test routes is a real wire envelope: encoded as the agent encodes it and decoded
//! as the read loop decodes it, so the charge under test is the one a live frame is charged.

use std::sync::Arc;
use std::time::Duration;

use jiff::Timestamp;
use runhold_protocol::go_json::{self, GoTime};
use runhold_protocol::wire::{
    ActionResultPayload, ActionStatus, Envelope, MessageType, PROTOCOL_VERSION,
    TERMINAL_OUTPUT_CHUNK_BYTES, TerminalEndPayload, TerminalInputPayload, TerminalOutputPayload,
    TerminalStartedPayload,
};
use tokio::sync::mpsc;
use tokio::time::Instant;

use super::super::session::Session;
use super::super::testing::{
    self, AGENT_ID, Client, Options, SESSION_WAIT, read, setup, sync_session, wait_closed, write,
};
use super::super::{Hub, PingConfig, SendError};
use super::{MAX_FRAME_CHARGE, SINK_BUDGET, TerminalSink, charge};
use crate::metrics::Noop;

/// How long a routed frame or a teardown signal may take to show (Go's 3 s selects).
const SIGNAL_WAIT: Duration = Duration::from_secs(3);

/// Go's `TerminalSinkBufSize`: the frames the Go sink held, and what its tests overrun.
const GO_SINK_FRAMES: usize = 64;

/// A terminal session ID the size of a real one (a v4 UUID).
fn uuid() -> String {
    uuid::Uuid::new_v4().to_string()
}

/// `envelope` as the read loop sees it: encoded as an agent writes it, decoded as the hub reads it.
fn over_the_wire(envelope: &Envelope) -> Envelope {
    let text = go_json::to_string(envelope).expect("an encoded envelope");
    serde_json::from_str::<Envelope>(&text).expect("a decoded envelope")
}

/// A real `terminal.output` frame carrying `data`.
fn output(session_id: &str, id: &str, data: Vec<u8>) -> Envelope {
    over_the_wire(
        &Envelope::new(
            MessageType::TerminalOutput,
            id.to_owned(),
            GoTime::utc(Timestamp::UNIX_EPOCH),
            &TerminalOutputPayload {
                session_id: session_id.to_owned(),
                data: Some(data),
            },
        )
        .expect("an output envelope"),
    )
}

/// The largest output frame the agent sends: a full chunk, under real-sized IDs.
fn largest_output(session_id: &str) -> Envelope {
    output(session_id, &uuid(), vec![0xFF; TERMINAL_OUTPUT_CHUNK_BYTES])
}

/// A one-byte output frame under real-sized IDs.
fn tiny_output(session_id: &str) -> Envelope {
    output(session_id, &uuid(), b"a".to_vec())
}

/// An output frame charged exactly `cost`: a one-byte payload, its ID padded to make up the rest.
fn output_charged(session_id: &str, cost: usize) -> Envelope {
    let base = charge(&output(session_id, "", b"a".to_vec()));
    let padding = cost
        .checked_sub(base)
        .expect("a cost above the smallest frame's");
    let envelope = output(session_id, &"x".repeat(padding), b"a".to_vec());
    assert_eq!(charge(&envelope), cost);
    envelope
}

/// A hub with one live session of [`AGENT_ID`] and no socket, for the routing alone.
async fn routing_hub() -> (Hub, Arc<Session>, mpsc::Receiver<Envelope>) {
    let hub = Hub::new(
        crate::db::testing::memory().await,
        None,
        testing::test_clock(),
        Arc::new(Noop),
        PingConfig::default(),
    );
    let (session, queue) = Session::new(AGENT_ID.to_owned(), uuid(), String::new());
    session.record_hello(PROTOCOL_VERSION);
    hub.install_session_for_test(&session);
    (hub, session, queue)
}

/// Routes the largest output frames into the never-drained `sink` while each still fits, and
/// returns how many fit; the sink has room left for less than one more.
fn fill_with_largest(
    hub: &Hub,
    from: &Arc<Session>,
    session_id: &str,
    sink: &TerminalSink,
) -> usize {
    let mut routed = 0;
    loop {
        let frame = largest_output(session_id);
        if sink.frames.queued_bytes() + charge(&frame) > SINK_BUDGET {
            return routed;
        }
        hub.route_terminal_frame(from, &frame);
        routed += 1;
    }
}

/// Fills the never-drained `sink` to exactly [`SINK_BUDGET`] without overflowing it.
fn fill_to_budget(hub: &Hub, from: &Arc<Session>, session_id: &str, sink: &TerminalSink) {
    fill_with_largest(hub, from, session_id, sink);
    let remaining = SINK_BUDGET - sink.frames.queued_bytes();
    hub.route_terminal_frame(from, &output_charged(session_id, remaining));
    assert_eq!(sink.frames.queued_bytes(), SINK_BUDGET);
    assert!(
        !sink.overflow.is_cancelled(),
        "a frame that fit signaled overflow"
    );
}

/// One agent-origin `terminal.output` frame for `session_id` (`writeTerminalOutput`), carrying
/// `data`.
async fn write_output(client: &mut Client, session_id: &str, seq: usize, data: Vec<u8>) {
    write(
        client,
        &testing::envelope(
            MessageType::TerminalOutput,
            &format!("term-output-{seq}"),
            &TerminalOutputPayload {
                session_id: session_id.to_owned(),
                data: Some(data),
            },
        ),
    )
    .await;
}

/// Registers a sink on the agent's live connection and reads the dispatched `terminal.start` off
/// the socket (`registerTerminalSinkForTest`). The sink is never drained: the callers prove what
/// the hub does once it is full.
async fn register_on_connection(
    hub: &Hub,
    client: &mut Client,
    session_id: &str,
    agent_id: &str,
) -> TerminalSink {
    let sink = hub
        .send_and_register_terminal_sink(
            session_id,
            agent_id,
            action(&format!("term-start-{session_id}")),
        )
        .expect("SendAndRegisterTerminalSink");
    read(client, SIGNAL_WAIT).await;
    sink
}

fn action(id: &str) -> Envelope {
    Envelope {
        message_type: MessageType::ActionRequest,
        id: id.to_owned(),
        ..Envelope::default()
    }
}

/// Writes an `action.result` for a pending entry registered as `envelope_id` and waits for the
/// read loop to finish it: proof the loop is still serving the agent.
async fn round_trip_action_result(
    hub: &Hub,
    client: &mut Client,
    envelope_id: &str,
    operation_id: &str,
    failure: &str,
) {
    let entry = hub
        .register_pending_for_test(AGENT_ID, envelope_id)
        .expect("the agent has a session to own the pending entry");
    write(
        client,
        &testing::envelope(
            MessageType::ActionResult,
            envelope_id,
            &ActionResultPayload {
                operation_id: operation_id.to_owned(),
                status: ActionStatus::Success,
                ..ActionResultPayload::default()
            },
        ),
    )
    .await;
    let outcome = tokio::time::timeout(SIGNAL_WAIT, entry.outcome()).await;
    hub.release_pending(&entry);
    let (_, result) = outcome.unwrap_or_else(|_| panic!("{failure}"));
    assert_eq!(
        result.map(|result| result.operation_id).as_deref(),
        Some(operation_id),
        "operationID"
    );
}

/// A `terminal.output` for a registered session reaches its sink, and the routing entry names
/// the agent.
/// Go: `TestTerminalSink_RoutesFramesToRegisteredSession`
#[tokio::test]
async fn terminal_sink_routes_frames_to_registered_session() {
    const SESSION: &str = "term-sess-routed";

    let fixture = setup(Options::default()).await;
    let (hub, agent) = (&fixture.hub, fixture.agent_id);
    let mut client = fixture.dial_unregistered(agent).await;
    fixture.wait_for_session(agent).await;

    let mut sink = hub.register_terminal_sink(SESSION, agent);
    assert_eq!(
        hub.terminal_session_agent_id(SESSION).as_deref(),
        Some(agent),
        "TerminalSessionAgentID"
    );

    write_output(&mut client, SESSION, 0, b"hello".to_vec()).await;
    let routed = tokio::time::timeout(SIGNAL_WAIT, sink.frames.recv())
        .await
        .expect("the routed terminal.output in time")
        .expect("a routed envelope");
    let payload = routed
        .payload::<TerminalOutputPayload>()
        .expect("a terminal.output payload");
    assert_eq!(
        payload.data.as_deref(),
        Some(b"hello".as_slice()),
        "routed data"
    );

    hub.unregister_terminal_sink(SESSION);
    let _ = client.close(None).await;
}

/// The agent's disconnect ends its terminal sessions: the disconnect fires and the entry goes.
/// Go: `TestTerminalSink_CleanupOnAgentDisconnect`
#[tokio::test]
async fn terminal_sink_cleanup_on_agent_disconnect() {
    const SESSION: &str = "term-sess-disconnect";

    let fixture = setup(Options::default()).await;
    let (hub, agent) = (&fixture.hub, fixture.agent_id);
    let mut client = fixture.dial_unregistered(agent).await;
    fixture.wait_for_session(agent).await;

    let sink = hub.register_terminal_sink(SESSION, agent);
    let _ = client.close(None).await;

    wait_closed(&sink.disconnect, "the disconnect to fire").await;
    assert!(
        hub.terminal_session_agent_id(SESSION).is_none(),
        "terminal sink should be removed after agent disconnect"
    );
}

/// The disconnect is never lost for want of room in the queue. Go proved it with an unbuffered,
/// never-drained channel; here the sink's byte budget is spent to the last byte and a further
/// frame has overflowed it before the agent goes away.
/// Go: `TestTerminalSink_CleanupOnAgentDisconnect_FullDataChannel`
#[tokio::test]
async fn terminal_sink_cleanup_on_agent_disconnect_full_data_channel() {
    const SESSION: &str = "term-sess-disconnect-full";

    let fixture = setup(Options::default()).await;
    let (hub, agent) = (&fixture.hub, fixture.agent_id);
    let mut client = fixture.dial_unregistered(agent).await;
    fixture.wait_for_session(agent).await;

    let sink = hub.register_terminal_sink(SESSION, agent);
    let from = hub
        .current_session(agent)
        .expect("the agent's live session");
    fill_to_budget(hub, &from, SESSION, &sink);
    hub.route_terminal_frame(&from, &tiny_output(SESSION));
    assert!(
        sink.overflow.is_cancelled(),
        "the full sink did not overflow"
    );

    let _ = client.close(None).await;
    wait_closed(
        &sink.disconnect,
        "the disconnect to fire with a full, undrained sink",
    )
    .await;
    assert!(
        hub.terminal_session_agent_id(SESSION).is_none(),
        "terminal sink should be removed after agent disconnect"
    );
}

/// The sink is owned by the exact session its `terminal.start` went out on: closing that session
/// ends the terminal.
/// Go: `TestSendAndRegisterTerminalSink_BindsOwnerToDeliverySession`
#[tokio::test]
async fn send_and_register_terminal_sink_binds_owner_to_delivery_session() {
    const SESSION: &str = "term-atomic";

    let fixture = setup(Options::default()).await;
    let (hub, agent) = (&fixture.hub, fixture.agent_id);
    let mut client = fixture.dial(agent).await;

    let sink = hub
        .send_and_register_terminal_sink(SESSION, agent, action("term-start"))
        .expect("SendAndRegisterTerminalSink");
    let got = read(&mut client, SIGNAL_WAIT).await;
    assert_eq!(got.id, "term-start", "delivered envelope id");

    // Closing the delivery session ends the terminal: its teardown fires the disconnect.
    let _ = client.close(None).await;
    wait_closed(
        &sink.disconnect,
        "the owning session's teardown to signal the terminal disconnect",
    )
    .await;
    assert!(
        hub.terminal_session_agent_id(SESSION).is_none(),
        "terminal entry survived its owning session's teardown"
    );
}

/// A failed dispatch registers no sink and hands back neither signal: the error is all there is.
/// Go: `TestSendAndRegisterTerminalSink_NoAgentRegistersNothing`
#[tokio::test]
async fn send_and_register_terminal_sink_no_agent_registers_nothing() {
    let fixture = setup(Options::default()).await;
    let (hub, agent) = (&fixture.hub, fixture.agent_id);

    let result = hub.send_and_register_terminal_sink("term-orphan", agent, action("term-start"));
    assert!(
        matches!(result, Err(SendError::NotConnected(_))),
        "SendAndRegisterTerminalSink: want an error for a disconnected agent, got {result:?}"
    );
    assert!(
        hub.terminal_session_agent_id("term-orphan").is_none(),
        "terminal sink registered despite send failure"
    );
}

/// Terminal routing never waits: a browser that stops reading its terminal cannot stall the read
/// loop that also carries the agent's heartbeats, inventory and action results. Go overran its
/// 64-frame channel with 128 small frames; the budget is in bytes now, so the frames here are full
/// chunks, 128 of them twice the bytes the sink holds.
/// Go: `TestRouteTerminalFrame_FullSinkDoesNotStallAgentReadLoop`
#[tokio::test]
async fn route_terminal_frame_full_sink_does_not_stall_agent_read_loop() {
    const SESSION: &str = "term-sess-stalled";

    let fixture = setup(Options::default()).await;
    let (hub, agent) = (&fixture.hub, fixture.agent_id);
    let mut client = fixture.dial(agent).await;
    let sink = register_on_connection(hub, &mut client, SESSION, agent).await;

    for seq in 0..GO_SINK_FRAMES * 2 {
        write_output(
            &mut client,
            SESSION,
            seq,
            vec![0; TERMINAL_OUTPUT_CHUNK_BYTES],
        )
        .await;
    }
    round_trip_action_result(
        hub,
        &mut client,
        "action-req-during-stall",
        "op-during-stall",
        "action.result did not arrive: the undrained terminal sink stalled the read loop",
    )
    .await;
    wait_closed(&sink.overflow, "the overflow after the sink was overrun").await;

    hub.unregister_terminal_sink(SESSION);
    let _ = client.close(None).await;
}

/// Every dropped frame after the first is the same condition, signaled once; the read loop keeps
/// serving the agent through every later drop. Go overran its channel four times over with small
/// frames; here full chunks overrun the byte budget four times over.
/// Go: `TestRouteTerminalFrame_OverflowSignalledOnce`
#[tokio::test]
async fn route_terminal_frame_overflow_signalled_once() {
    const SESSION: &str = "term-sess-overflow-once";

    let fixture = setup(Options::default()).await;
    let (hub, agent) = (&fixture.hub, fixture.agent_id);
    let mut client = fixture.dial(agent).await;
    let sink = register_on_connection(hub, &mut client, SESSION, agent).await;

    for seq in 0..GO_SINK_FRAMES * 4 {
        write_output(
            &mut client,
            SESSION,
            seq,
            vec![0; TERMINAL_OUTPUT_CHUNK_BYTES],
        )
        .await;
    }
    wait_closed(&sink.overflow, "the overflow after the sink was overrun").await;
    round_trip_action_result(
        hub,
        &mut client,
        "action-req-after-overflow",
        "op-after-overflow",
        "agent read loop died after repeated terminal-sink overflow",
    )
    .await;

    hub.unregister_terminal_sink(SESSION);
    let _ = client.close(None).await;
}

/// `terminal.*` frames with no sink to route to, and a `terminal.input` the agent should never
/// send, leave the session up. Go gave the hub 50 ms to mishandle them; a sync barrier proves here
/// that the read loop handled both before liveness is checked.
/// Go: `TestHandleMessage_IgnoresTerminalEnvelopes`
#[tokio::test]
async fn handle_message_ignores_terminal_envelopes() {
    let fixture = setup(Options::default()).await;
    let (hub, agent) = (&fixture.hub, fixture.agent_id);
    let mut client = fixture.dial_unregistered(agent).await;
    fixture.wait_for_session(agent).await;

    write(
        &mut client,
        &testing::envelope(
            MessageType::TerminalOutput,
            "term-output-001",
            &TerminalOutputPayload {
                session_id: "sess-1".to_owned(),
                data: Some(b"hi".to_vec()),
            },
        ),
    )
    .await;
    write(
        &mut client,
        &testing::envelope(
            MessageType::TerminalInput,
            "term-input-001",
            &TerminalInputPayload {
                session_id: "sess-1".to_owned(),
                data: Some(b"ls\n".to_vec()),
            },
        ),
    )
    .await;
    sync_session(hub, &mut client).await;

    hub.send(agent, action("after-terminal-envelopes"))
        .expect("Send after terminal envelopes");
    let received = read(&mut client, SESSION_WAIT).await;
    assert_eq!(received.id, "after-terminal-envelopes");
    let _ = client.close(None).await;
}

/// Decision 6 (a): at least Go's 64 of the largest output frames fit, and each is charged its
/// actual size, not a flat per-frame cost.
#[tokio::test]
async fn decision6_largest_frames_fit_and_are_charged_their_actual_size() {
    let (hub, session, _queue) = routing_hub().await;
    let session_id = uuid();
    let mut sink = hub.register_terminal_sink(&session_id, AGENT_ID);

    let mut fitted = 0;
    loop {
        let frame = largest_output(&session_id);
        let cost = charge(&frame);
        let raw = frame.payload.as_ref().expect("a payload").get().len();
        assert_eq!(cost, raw + frame.id.len() + super::ENVELOPE_OVERHEAD);
        let before = sink.frames.queued_bytes();
        if before + cost > SINK_BUDGET {
            break;
        }
        hub.route_terminal_frame(&session, &frame);
        assert_eq!(
            sink.frames.queued_bytes(),
            before + cost,
            "frame {fitted} was charged other than its size"
        );
        fitted += 1;
    }
    assert!(
        fitted >= GO_SINK_FRAMES,
        "only {fitted} of the largest frames fit"
    );
    assert!(
        !sink.overflow.is_cancelled(),
        "a frame that fit signaled overflow"
    );

    // Taking a frame releases exactly its charge.
    let queued = sink.frames.queued_bytes();
    let taken = sink.frames.recv().await.expect("a queued frame");
    assert_eq!(sink.frames.queued_bytes(), queued - charge(&taken));
}

/// Decision 6 (b): overflow fires exactly on the first frame whose actual charge passes what is
/// left, not one frame earlier: a frame charged one byte more than the room is dropped, one
/// charged exactly the room still fits.
#[tokio::test]
async fn decision6_overflow_on_the_first_frame_past_the_remaining_budget() {
    let (hub, session, _queue) = routing_hub().await;
    let session_id = uuid();
    let sink = hub.register_terminal_sink(&session_id, AGENT_ID);

    fill_with_largest(&hub, &session, &session_id, &sink);
    assert!(
        !sink.overflow.is_cancelled(),
        "a frame that fit signaled overflow"
    );
    let before = sink.frames.queued_bytes();
    let remaining = SINK_BUDGET - before;

    hub.route_terminal_frame(&session, &output_charged(&session_id, remaining + 1));
    assert!(
        sink.overflow.is_cancelled(),
        "a frame one byte past the room did not overflow"
    );
    assert_eq!(
        sink.frames.queued_bytes(),
        before,
        "the dropped frame was charged"
    );

    hub.route_terminal_frame(&session, &output_charged(&session_id, remaining));
    assert_eq!(
        sink.frames.queued_bytes(),
        SINK_BUDGET,
        "a frame charged exactly the room was dropped"
    );
}

/// Decision 6 (c): a fast agent's many small frames do not end a healthy session, as Go's 64-frame
/// channel did: 4,000 one-byte output frames fit.
#[tokio::test]
async fn decision6_four_thousand_one_byte_frames_fit() {
    const FRAMES: usize = 4_000;

    let (hub, session, _queue) = routing_hub().await;
    let session_id = uuid();
    let mut sink = hub.register_terminal_sink(&session_id, AGENT_ID);

    for _ in 0..FRAMES {
        hub.route_terminal_frame(&session, &tiny_output(&session_id));
    }
    assert!(
        !sink.overflow.is_cancelled(),
        "{FRAMES} one-byte frames overflowed the sink"
    );
    for index in 0..FRAMES {
        let frame = sink.frames.recv().await.expect("a queued frame");
        assert_eq!(
            frame
                .payload::<TerminalOutputPayload>()
                .expect("an output payload")
                .data
                .as_deref(),
            Some(b"a".as_slice()),
            "frame {index}"
        );
    }
    assert_eq!(
        sink.frames.queued_bytes(),
        0,
        "the charges were not all released"
    );
}

/// Decision 6 (d): with the consumer stalled, the next frame past the budget signals overflow and
/// routing returns at once instead of waiting for room.
#[tokio::test]
async fn decision6_stalled_consumer_overflows_without_waiting() {
    let (hub, session, _queue) = routing_hub().await;
    let session_id = uuid();
    let sink = hub.register_terminal_sink(&session_id, AGENT_ID);
    fill_to_budget(&hub, &session, &session_id, &sink);

    let frame = largest_output(&session_id);
    let started = Instant::now();
    hub.route_terminal_frame(&session, &frame);
    let elapsed = started.elapsed();
    assert!(
        sink.overflow.is_cancelled(),
        "the frame past the budget did not overflow"
    );
    assert!(
        elapsed < Duration::from_millis(10),
        "routing waited {elapsed:?} on a stalled consumer"
    );
    assert_eq!(sink.frames.queued_bytes(), SINK_BUDGET);
}

/// Decision 6 (e): `terminal.started` and `terminal.end` are charged like output; at a full budget
/// each is dropped and signals overflow, so the manager ends the session rather than missing one.
#[tokio::test]
async fn decision6_started_and_end_at_full_budget_overflow() {
    let (hub, session, _queue) = routing_hub().await;

    let started_session = uuid();
    let started_sink = hub.register_terminal_sink(&started_session, AGENT_ID);
    fill_to_budget(&hub, &session, &started_session, &started_sink);
    let started = over_the_wire(
        &Envelope::new(
            MessageType::TerminalStarted,
            uuid(),
            GoTime::utc(Timestamp::UNIX_EPOCH),
            &TerminalStartedPayload {
                session_id: started_session.clone(),
                shell: "/bin/sh".to_owned(),
                ..TerminalStartedPayload::default()
            },
        )
        .expect("a started envelope"),
    );
    hub.route_terminal_frame(&session, &started);
    assert!(
        started_sink.overflow.is_cancelled(),
        "terminal.started at a full budget did not overflow"
    );
    assert_eq!(started_sink.frames.queued_bytes(), SINK_BUDGET);

    let end_session = uuid();
    let end_sink = hub.register_terminal_sink(&end_session, AGENT_ID);
    fill_to_budget(&hub, &session, &end_session, &end_sink);
    let end = over_the_wire(
        &Envelope::new(
            MessageType::TerminalEnd,
            uuid(),
            GoTime::utc(Timestamp::UNIX_EPOCH),
            &TerminalEndPayload {
                session_id: end_session.clone(),
                reason: "eof".to_owned(),
                ..TerminalEndPayload::default()
            },
        )
        .expect("an end envelope"),
    );
    hub.route_terminal_frame(&session, &end);
    assert!(
        end_sink.overflow.is_cancelled(),
        "terminal.end at a full budget did not overflow"
    );
    assert_eq!(end_sink.frames.queued_bytes(), SINK_BUDGET);
}

/// Decision 6 (f): the disconnect is a signal of its own, never queued, so a sink whose budget is
/// spent still learns that its agent went away.
#[tokio::test]
async fn decision6_disconnect_delivered_with_queue_full() {
    let (hub, session, _queue) = routing_hub().await;
    let session_id = uuid();
    let sink = hub.register_terminal_sink(&session_id, AGENT_ID);
    fill_to_budget(&hub, &session, &session_id, &sink);
    hub.route_terminal_frame(&session, &tiny_output(&session_id));
    assert!(
        sink.overflow.is_cancelled(),
        "the full sink did not overflow"
    );

    hub.cleanup_agent_terminal_sessions(&session);
    assert!(
        sink.disconnect.is_cancelled(),
        "the disconnect was lost behind a full queue"
    );
    assert!(
        hub.terminal_session_agent_id(&session_id).is_none(),
        "the sink outlived its session"
    );
}

/// Decision 6 (g): the largest real `terminal.output` envelope, a full chunk under a v4 UUID
/// session ID and envelope ID, is charged no more than [`MAX_FRAME_CHARGE`], the size the budget
/// is 64 of.
#[test]
fn decision6_largest_real_output_envelope_is_within_max_frame_charge() {
    let session_id = uuid();
    assert_eq!(session_id.len(), 36);
    let envelope = largest_output(&session_id);
    assert_eq!(envelope.id.len(), 36);
    let cost = charge(&envelope);
    assert!(
        cost <= MAX_FRAME_CHARGE,
        "the largest real frame is charged {cost}, past {MAX_FRAME_CHARGE}"
    );
    assert!(GO_SINK_FRAMES * cost <= SINK_BUDGET);
}

/// Finding 132: a terminal frame is routed only from the agent session its sink is bound to. A
/// frame naming the terminal session from another agent's session, or from a superseded session
/// of the same agent, is dropped: it neither reaches the manager nor spends the sink's budget.
#[tokio::test]
async fn finding132_frame_from_a_session_that_does_not_own_the_sink_is_dropped() {
    let (hub, owner, _queue) = routing_hub().await;
    let session_id = uuid();
    let mut sink = hub.register_terminal_sink(&session_id, AGENT_ID);
    let (other_agent, _other_queue) = Session::new("agent-other".to_owned(), uuid(), String::new());
    let (superseded, _superseded_queue) = Session::new(AGENT_ID.to_owned(), uuid(), String::new());

    for intruder in [&other_agent, &superseded] {
        hub.route_terminal_frame(intruder, &tiny_output(&session_id));
    }
    assert_eq!(
        sink.frames.queued_bytes(),
        0,
        "a frame from a non-owning session was queued"
    );
    assert!(!sink.overflow.is_cancelled());

    let frame = tiny_output(&session_id);
    hub.route_terminal_frame(&owner, &frame);
    let routed = sink.frames.recv().await.expect("the owner's frame routed");
    assert_eq!(routed.id, frame.id, "the owner's frame did not arrive");
}
