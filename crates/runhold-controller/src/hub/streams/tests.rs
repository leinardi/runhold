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

//! Log-stream routing, gates and leases (`streams_internal_test.go`) and the streams' binding to
//! the session they were started on (`session_test.go`).

use std::sync::Arc;
use std::time::Duration;

use clock::{Clock, FakeClock};
use jiff::{SignedDuration, Timestamp};
use runhold_protocol::wire::{
    ActionRequestPayload, ActionType, Envelope, LogLine, LogsChunkPayload, LogsEndPayload,
    MessageType, PROTOCOL_VERSION, PROTOCOL_VERSION_AGENT_LOGS, PROTOCOL_VERSION_SERVICE_LOGS,
};
use tokio::sync::mpsc;

use super::super::session::Session;
use super::super::testing::{self, Options, SESSION_WAIT, read, setup, wait_closed, wait_for};
use super::super::{Hub, PingConfig, SendError};
use super::{
    AGENT_STREAM_LEASE, MAX_AGENT_LOG_STREAMS_PER_AGENT, MAX_STREAMS_PER_KIND, STREAM_END_EXPIRED,
    StreamError, StreamKind,
};
use crate::eventbus::{Bus, Event, EventType, Subscription};
use crate::metrics::Noop;

/// The send buffer of [`live_session`] (`liveSession`'s `sendCh`).
const LIVE_SESSION_BUFFER: usize = 16;

/// A hub with only what log-stream routing touches: sessions, the stream table and a bus to
/// observe what reaches the browser (`streamsHub`).
async fn streams_hub(sessions: &[&Arc<Session>], clock: Arc<dyn Clock>) -> (Hub, Subscription) {
    let bus = Bus::new();
    let subscription = bus.subscribe();
    let hub = Hub::new(
        crate::db::testing::memory().await,
        Some(bus),
        clock,
        Arc::new(Noop),
        PingConfig::default(),
    );
    for session in sessions {
        hub.install_session_for_test(session);
    }
    (hub, subscription)
}

/// A session of `agent_id` that said hello at `protocol`, or not at all on `None`
/// (`liveSession`).
fn live_session(
    agent_id: &str,
    protocol: Option<i64>,
    capacity: usize,
) -> (Arc<Session>, mpsc::Receiver<Envelope>) {
    let (session, queue) = Session::with_capacity(
        agent_id.to_owned(),
        uuid::Uuid::new_v4().to_string(),
        String::new(),
        capacity,
    );
    if let Some(protocol) = protocol {
        session.record_hello(protocol);
    }
    (session, queue)
}

/// The next published event; the hub publishes before its handler returns.
fn published(subscription: &mut Subscription) -> Option<Event> {
    subscription.try_recv().ok()
}

/// The lines of the next published chunk (`publishedLines`).
fn published_lines(subscription: &mut Subscription) -> Vec<LogLine> {
    let event = published(subscription).expect("a chunk was published");
    event
        .payload::<LogsChunkPayload>()
        .expect("a chunk")
        .lines
        .clone()
        .unwrap_or_default()
}

/// The first line of the next published chunk (`publishedLine`).
fn published_line(subscription: &mut Subscription) -> String {
    published_lines(subscription)
        .into_iter()
        .next()
        .expect("a chunk with a line")
        .line
}

fn chunk_envelope(stream_id: &str, lines: Vec<LogLine>) -> Envelope {
    testing::envelope(
        MessageType::LogsChunk,
        "chunk",
        &LogsChunkPayload {
            stream_id: stream_id.to_owned(),
            lines: Some(lines),
        },
    )
}

/// A chunk of one line (`chunk`).
fn chunk(stream_id: &str, line: &str) -> Envelope {
    chunk_envelope(
        stream_id,
        vec![LogLine {
            line: line.to_owned(),
            ..LogLine::default()
        }],
    )
}

fn end(stream_id: &str) -> Envelope {
    testing::envelope(
        MessageType::LogsEnd,
        "end",
        &LogsEndPayload {
            stream_id: stream_id.to_owned(),
            reason: "eof".to_owned(),
            ..LogsEndPayload::default()
        },
    )
}

fn start(id: &str) -> Envelope {
    Envelope {
        id: id.to_owned(),
        ..Envelope::default()
    }
}

fn action(id: &str) -> Envelope {
    Envelope {
        message_type: MessageType::ActionRequest,
        id: id.to_owned(),
        ..Envelope::default()
    }
}

/// Go: `TestLogFrames_OnlyTheOwningSessionFeedsAStream`
#[tokio::test]
async fn log_frames_only_the_owning_session_feeds_a_stream() {
    let (owner, _owner_queue) = live_session("agent-a", Some(PROTOCOL_VERSION), 16);
    let (other, _other_queue) = live_session("agent-b", Some(PROTOCOL_VERSION), 16);
    let (stale, _stale_queue) = live_session("agent-a", Some(PROTOCOL_VERSION), 16);
    let (hub, mut subscription) = streams_hub(&[&owner, &other], testing::test_clock()).await;
    hub.insert_stream_for_test("s1", "agent-a", Some(&owner), StreamKind::Container);

    let cases: [(&str, &Arc<Session>, &str); 3] = [
        ("unknown stream", &owner, "nobody-started-this"),
        ("stream served by another agent", &other, "s1"),
        // The same agent on a session that replaced the one the stream started on: frames from
        // the old socket's stream are not the new socket's to deliver, nor the reverse.
        ("stale session of the same agent", &stale, "s1"),
    ];
    for (name, from, id) in cases {
        hub.handle_logs_chunk(from, &chunk(id, "forged"));
        hub.handle_logs_end(from, &end(id));
        if let Some(event) = published(&mut subscription) {
            panic!(
                "{name}: published {:?}, want the frames dropped",
                event.event_type
            );
        }
    }
    assert!(
        hub.stream_agent_id("s1").is_some(),
        "a forged logs.end removed the stream"
    );

    hub.handle_logs_chunk(&owner, &chunk("s1", "real"));
    let event = published(&mut subscription).map(|event| event.event_type);
    assert_eq!(
        event,
        Some(EventType::LogsChunk),
        "the owning session's chunk was not published"
    );

    hub.handle_logs_end(&owner, &end("s1"));
    let event = published(&mut subscription).map(|event| event.event_type);
    assert_eq!(
        event,
        Some(EventType::LogsEnd),
        "the owning session's end was not published"
    );
    assert!(
        hub.stream_agent_id("s1").is_none(),
        "the owning session's logs.end left the stream registered"
    );
}

/// The agent redacts before it retains; the controller redacts again for an agent that did not,
/// and only for the agent's own logs: a workload's output passes as it was written.
/// Go: `TestLogChunks_AgentStreamsAreRedactedOnPublish`
#[tokio::test]
async fn log_chunks_agent_streams_are_redacted_on_publish() {
    const SECRET: &str = "dial tcp://user:hunter2@host:2376 refused";

    let (session, _queue) = live_session("agent-a", Some(PROTOCOL_VERSION), 16);
    let (hub, mut subscription) = streams_hub(&[&session], testing::test_clock()).await;
    hub.insert_stream_for_test("agent", "agent-a", Some(&session), StreamKind::Agent);
    hub.insert_stream_for_test("ctr", "agent-a", Some(&session), StreamKind::Container);

    hub.handle_logs_chunk(&session, &chunk("agent", SECRET));
    let got = published_line(&mut subscription);
    assert!(
        !got.contains("hunter2"),
        "agent log line published unredacted: {got:?}"
    );

    hub.handle_logs_chunk(&session, &chunk("ctr", SECRET));
    assert_eq!(
        published_line(&mut subscription),
        SECRET,
        "container log line, want it untouched"
    );
}

/// Go: `TestSendAndRegisterStreamIf_GatesOnTheLiveSession`
#[tokio::test]
async fn send_and_register_stream_if_gates_on_the_live_session() {
    let cases = [
        ("no hello yet", None, false),
        (
            "older protocol",
            Some(PROTOCOL_VERSION_AGENT_LOGS - 1),
            false,
        ),
        ("supported", Some(PROTOCOL_VERSION_AGENT_LOGS), true),
    ];
    for (name, protocol, accepted) in cases {
        let (session, queue) = live_session("agent-a", protocol, LIVE_SESSION_BUFFER);
        let (hub, _subscription) = streams_hub(&[&session], testing::test_clock()).await;

        let result = hub.send_and_register_stream_if(
            "s1",
            "agent-a",
            StreamKind::Agent,
            start("start"),
            PROTOCOL_VERSION_AGENT_LOGS,
            MAX_AGENT_LOG_STREAMS_PER_AGENT,
        );
        if accepted {
            assert_eq!(result, Ok(()), "{name}");
        } else {
            assert_eq!(
                result,
                Err(StreamError::Unsupported("agent-a".to_owned())),
                "{name}"
            );
        }
        assert_eq!(
            hub.stream_agent_id("s1").is_some(),
            accepted,
            "{name}: registered after {result:?}"
        );
        assert_eq!(
            queue.len(),
            usize::from(accepted),
            "{name}: queued start frames"
        );
    }
}

/// Go: `TestSendAndRegisterStreamIf_CapsStreamsPerAgentAndOverall`
#[tokio::test]
async fn send_and_register_stream_if_caps_streams_per_agent_and_overall() {
    let (session, _queue) = live_session("agent-a", Some(PROTOCOL_VERSION), LIVE_SESSION_BUFFER);
    let (hub, _subscription) = streams_hub(&[&session], testing::test_clock()).await;
    let start_stream = |stream_id: &str| {
        hub.send_and_register_stream_if(
            stream_id,
            "agent-a",
            StreamKind::Agent,
            start(stream_id),
            PROTOCOL_VERSION_AGENT_LOGS,
            MAX_AGENT_LOG_STREAMS_PER_AGENT,
        )
    };

    // Streams of another kind do not count against the agent-logs cap.
    hub.insert_stream_for_test("ctr", "agent-a", Some(&session), StreamKind::Container);

    for index in 0..MAX_AGENT_LOG_STREAMS_PER_AGENT {
        let result = start_stream(&format!("s{index}"));
        assert_eq!(result, Ok(()), "stream {index} within the cap");
    }
    assert_eq!(
        start_stream("one-too-many"),
        Err(StreamError::TooMany("agent-a".to_owned())),
        "stream past the per-agent cap"
    );
    assert!(
        hub.stream_agent_id("one-too-many").is_none(),
        "a refused stream was registered"
    );

    // The global cap holds even when every agent is under its own.
    for index in 0..MAX_STREAMS_PER_KIND {
        hub.insert_stream_for_test(
            &format!("other-{index}"),
            "agent-z",
            None,
            StreamKind::Agent,
        );
    }
    hub.unregister_stream("s0");
    assert_eq!(
        start_stream("global"),
        Err(StreamError::TooMany("agent-a".to_owned())),
        "stream past the global cap"
    );
}

/// A browser that goes away without stopping its stream must not hold one of the agent's slots
/// for good: an unrenewed stream is reclaimed when a slot is next wanted, and its agent is told
/// to stop.
/// Go: `TestSendAndRegisterStreamIf_ReclaimsStreamsNobodyRenewed`
#[tokio::test]
async fn send_and_register_stream_if_reclaims_streams_nobody_renewed() {
    let (session, mut queue) = live_session("agent-a", Some(PROTOCOL_VERSION), LIVE_SESSION_BUFFER);
    let clock = Arc::new(FakeClock::new(
        "2026-06-03T14:00:00Z"
            .parse::<Timestamp>()
            .expect("a timestamp"),
    ));
    let (hub, mut subscription) = streams_hub(&[&session], clock.clone()).await;
    let start_stream = |stream_id: &str| {
        hub.send_and_register_stream_if(
            stream_id,
            "agent-a",
            StreamKind::Agent,
            start(stream_id),
            PROTOCOL_VERSION_AGENT_LOGS,
            MAX_AGENT_LOG_STREAMS_PER_AGENT,
        )
    };

    for stream_id in ["kept", "left-1", "left-2", "left-3"] {
        assert_eq!(start_stream(stream_id), Ok(()), "start {stream_id}");
    }
    while queue.try_recv().is_ok() {}

    // Before any lease runs out the cap holds.
    assert_eq!(
        start_stream("early"),
        Err(StreamError::TooMany("agent-a".to_owned())),
        "a fifth stream inside the lease"
    );

    let half = AGENT_STREAM_LEASE / 2;
    clock.advance(half);
    assert!(
        hub.renew_stream("kept"),
        "renewing a registered stream reported it gone"
    );
    clock.advance(half + SignedDuration::from_secs(1));
    assert_eq!(
        start_stream("fresh"),
        Ok(()),
        "a stream once the others were abandoned"
    );

    for (stream_id, want) in [
        ("kept", true),
        ("fresh", true),
        ("left-1", false),
        ("left-2", false),
        ("left-3", false),
    ] {
        assert_eq!(
            hub.stream_agent_id(stream_id).is_some(),
            want,
            "{stream_id} registered"
        );
    }

    let mut stops = 0;
    while let Ok(envelope) = queue.try_recv() {
        if envelope
            .payload::<ActionRequestPayload>()
            .is_ok_and(|action| action.action == ActionType::LogsStop)
        {
            stops += 1;
        }
    }
    assert_eq!(
        stops, 3,
        "logs.stop sent to the agent, want one per reclaimed stream"
    );

    let mut ends = 0;
    while let Some(event) = published(&mut subscription) {
        if event
            .payload::<LogsEndPayload>()
            .is_some_and(|payload| payload.reason == STREAM_END_EXPIRED)
        {
            ends += 1;
        }
    }
    assert_eq!(ends, 3, "expired logs.end published");

    assert!(
        !hub.renew_stream("left-1"),
        "renewing a reclaimed stream reported it still registered"
    );
}

/// Go: `TestSendAndRegisterStreamAtLeast_GatesOnTheLiveSession`
#[tokio::test]
async fn send_and_register_stream_at_least_gates_on_the_live_session() {
    let cases = [
        ("no hello yet", None, false),
        ("version 3", Some(3), false),
        ("version 4", Some(4), true),
    ];
    for (name, protocol, accepted) in cases {
        let (session, queue) = live_session("agent-a", protocol, LIVE_SESSION_BUFFER);
        let (hub, _subscription) = streams_hub(&[&session], testing::test_clock()).await;

        let result = hub.send_and_register_stream_at_least(
            "s1",
            "agent-a",
            StreamKind::Service,
            start("start"),
            PROTOCOL_VERSION_SERVICE_LOGS,
        );
        if accepted {
            assert_eq!(result, Ok(()), "{name}");
        } else {
            assert_eq!(
                result,
                Err(StreamError::Unsupported("agent-a".to_owned())),
                "{name}"
            );
        }
        let kind = hub.stream_kind("s1");
        assert_eq!(
            kind,
            accepted.then_some(StreamKind::Service),
            "{name}: registered after {result:?}"
        );
        assert_eq!(
            queue.len(),
            usize::from(accepted),
            "{name}: queued start frames"
        );
    }
}

/// The service gate takes no lease and no cap: a stream is registered with no lease, however
/// many are already open.
/// Go: `TestSendAndRegisterStreamAtLeast_NoLeaseNoCap`
#[tokio::test]
async fn send_and_register_stream_at_least_no_lease_no_cap() {
    let (session, _queue) = live_session(
        "agent-a",
        Some(PROTOCOL_VERSION_SERVICE_LOGS),
        MAX_STREAMS_PER_KIND + 2,
    );
    let (hub, _subscription) = streams_hub(&[&session], testing::test_clock()).await;

    let stream_ids: Vec<String> = (0..=MAX_STREAMS_PER_KIND)
        .map(|index| format!("s{}", "x".repeat(index)))
        .collect();
    for (index, stream_id) in stream_ids.iter().enumerate() {
        let result = hub.send_and_register_stream_at_least(
            stream_id,
            "agent-a",
            StreamKind::Service,
            start("start"),
            PROTOCOL_VERSION_SERVICE_LOGS,
        );
        assert_eq!(result, Ok(()), "stream {index}");
    }
    assert_eq!(hub.stream_count_for_test(), MAX_STREAMS_PER_KIND + 1);
    for stream_id in &stream_ids {
        assert!(
            !hub.stream_is_leased_for_test(stream_id),
            "stream {stream_id} has a lease"
        );
    }
}

/// Go: `TestSendAndRegisterStreamAtLeast_NoAgent`
#[tokio::test]
async fn send_and_register_stream_at_least_no_agent() {
    let (hub, _subscription) = streams_hub(&[], testing::test_clock()).await;

    let result = hub.send_and_register_stream_at_least(
        "s1",
        "agent-a",
        StreamKind::Service,
        start("start"),
        PROTOCOL_VERSION_SERVICE_LOGS,
    );
    let error = result.expect_err("no agent is connected");
    assert_eq!(
        error,
        StreamError::Send(SendError::NotConnected("agent-a".to_owned()))
    );
    assert_eq!(
        error.to_string(),
        "send to agent \"agent-a\": agent not connected"
    );
}

/// The controller does not trust the agent to have shaped attribution: it is kept only on a
/// service stream, and only in the shape a Swarm task ID, a slot and a hostname have.
/// Go: `TestLogChunks_AttributionIsSanitized`
#[tokio::test]
async fn log_chunks_attribution_is_sanitized() {
    const VALID_TASK: &str = "aaaaaaaaaaaaaaaaaaaaaaaa1";
    const VALID_NODE: &str = "worker-1.example";

    fn line(task: &str, slot: i64, node: &str) -> LogLine {
        LogLine {
            line: "x".to_owned(),
            task: task.to_owned(),
            slot,
            node: node.to_owned(),
            ..LogLine::default()
        }
    }

    let (session, _queue) = live_session("agent-a", Some(PROTOCOL_VERSION), 16);
    let (hub, mut subscription) = streams_hub(&[&session], testing::test_clock()).await;
    for (stream_id, kind) in [
        ("svc", StreamKind::Service),
        ("ctr", StreamKind::Container),
        ("agent", StreamKind::Agent),
    ] {
        hub.insert_stream_for_test(stream_id, "agent-a", Some(&session), kind);
    }

    let attributed = line(VALID_TASK, 2, VALID_NODE);
    for stream_id in ["ctr", "agent"] {
        hub.handle_logs_chunk(
            &session,
            &chunk_envelope(stream_id, vec![attributed.clone()]),
        );
        let got = published_lines(&mut subscription).remove(0);
        assert!(
            got.task.is_empty() && got.slot == 0 && got.node.is_empty(),
            "{stream_id} stream kept attribution {got:?}"
        );
    }

    let longest_node = "n".repeat(253);
    let cases = [
        ("valid", attributed.clone(), attributed.clone()),
        (
            "invalid task clears task and slot",
            line("<script>", 2, VALID_NODE),
            line("", 0, VALID_NODE),
        ),
        (
            "negative slot with a valid task",
            line(VALID_TASK, -1, VALID_NODE),
            line(VALID_TASK, 0, VALID_NODE),
        ),
        (
            "slot without a task",
            line("", 3, VALID_NODE),
            line("", 0, VALID_NODE),
        ),
        (
            "node with a space",
            line(VALID_TASK, 1, "bad node"),
            line(VALID_TASK, 1, ""),
        ),
        (
            "node too long",
            line(VALID_TASK, 1, &"n".repeat(254)),
            line(VALID_TASK, 1, ""),
        ),
        (
            "longest node kept",
            line(VALID_TASK, 1, &longest_node),
            line(VALID_TASK, 1, &longest_node),
        ),
    ];
    for (name, input, want) in cases {
        hub.handle_logs_chunk(&session, &chunk_envelope("svc", vec![input]));
        let got = published_lines(&mut subscription).remove(0);
        assert_eq!(got, want, "{name}");
    }
}

/// When a superseded session tears down it reaps the log and terminal streams it opened, and
/// leaves the replacement session's alone.
/// Go: `TestConnect_SupersededSessionReapsOnlyItsOwnStreams`
#[tokio::test]
async fn connect_superseded_session_reaps_only_its_own_streams() {
    const STALE_STREAM: &str = "stream-stale";
    const STALE_TERMINAL: &str = "term-stale";
    const FRESH_STREAM: &str = "stream-fresh";
    const FRESH_TERMINAL: &str = "term-fresh";

    let fixture = setup(Options::default()).await;
    let (hub, agent) = (&fixture.hub, fixture.agent_id);

    // Streams opened while the stale session is current are owned by it.
    let mut stale = fixture.dial(agent).await;
    hub.register_stream(STALE_STREAM, agent, StreamKind::Container);
    let stale_sink = hub.register_terminal_sink(STALE_TERMINAL, agent);

    // The reconnect becomes the agent's live session.
    let mut current = fixture.dial(agent).await;
    hub.register_stream(FRESH_STREAM, agent, StreamKind::Container);
    let _fresh_sink = hub.register_terminal_sink(FRESH_TERMINAL, agent);

    let _ = stale.close(None).await;

    // Its own terminal ends: the teardown sweeps streams before it closes terminal sinks.
    wait_closed(
        &stale_sink.disconnect,
        "the superseded session to reap its own terminal session",
    )
    .await;
    assert!(
        hub.stream_agent_id(STALE_STREAM).is_none(),
        "superseded session did not reap its own log stream"
    );
    assert!(
        hub.terminal_session_agent_id(STALE_TERMINAL).is_none(),
        "superseded session did not reap its own terminal registry entry"
    );
    // The replacement's entries survive: the dead socket must not tear them down.
    assert!(
        hub.stream_agent_id(FRESH_STREAM).is_some(),
        "superseded session tore down the replacement session's log stream"
    );
    assert!(
        hub.terminal_session_agent_id(FRESH_TERMINAL).is_some(),
        "superseded session tore down the replacement session's terminal session"
    );
    let _ = current.close(None).await;
}

/// The stream entry is owned by the exact session the start action went out on: the frame is
/// read off that session's socket, then closing it reaps the entry, which happens only when the
/// session owns it.
/// Go: `TestSendAndRegisterStream_BindsOwnerToDeliverySession`
#[tokio::test]
async fn send_and_register_stream_binds_owner_to_delivery_session() {
    const STREAM: &str = "stream-atomic";

    let fixture = setup(Options::default()).await;
    let (hub, agent) = (&fixture.hub, fixture.agent_id);
    let mut client = fixture.dial(agent).await;

    hub.send_and_register_stream(STREAM, agent, StreamKind::Container, action("logs-start"))
        .expect("SendAndRegisterStream");
    let got = read(&mut client, Duration::from_secs(3)).await;
    assert_eq!(got.id, "logs-start", "delivered envelope id");
    assert!(
        hub.stream_agent_id(STREAM).is_some(),
        "stream was not registered"
    );
    let owner = hub.stream_owner_for_test(STREAM).expect("an owner");
    assert_eq!(
        Some(owner.session_id().to_owned()),
        hub.current_session_id(agent),
        "the owner is the session the action went out on"
    );

    // Closing the delivery session must reap the entry: proves owner == delivery session.
    let _ = client.close(None).await;
    wait_for(
        SESSION_WAIT,
        "the stream entry to be reaped with its owning session",
        || hub.stream_agent_id(STREAM).is_none(),
    )
    .await;
}

/// A failed dispatch leaves no entry behind.
/// Go: `TestSendAndRegisterStream_NoAgentRegistersNothing`
#[tokio::test]
async fn send_and_register_stream_no_agent_registers_nothing() {
    let fixture = setup(Options::default()).await;
    let (hub, agent) = (&fixture.hub, fixture.agent_id);

    let result = hub.send_and_register_stream(
        "stream-orphan",
        agent,
        StreamKind::Container,
        action("logs-start"),
    );
    assert!(
        result.is_err(),
        "SendAndRegisterStream: want an error for a disconnected agent"
    );
    assert!(
        hub.stream_agent_id("stream-orphan").is_none(),
        "stream entry registered despite send failure"
    );
}

/// Reconnecting the agent over and over while streams are registered never splits an entry
/// from its delivery session or deadlocks.
/// Go: `TestSendAndRegisterStream_ConcurrentReconnects`
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn send_and_register_stream_concurrent_reconnects() {
    let fixture = setup(Options::default()).await;
    let agent = fixture.agent_id;
    let mut clients = vec![fixture.dial(agent).await];

    let hub = fixture.hub.clone();
    let sender = tokio::spawn(async move {
        for index in 0..20 {
            let _ = hub.send_and_register_stream(
                &format!("stream-{index}"),
                agent,
                StreamKind::Container,
                action(&index.to_string()),
            );
            tokio::time::sleep(Duration::from_millis(2)).await;
        }
    });
    for _ in 0..5 {
        clients.push(fixture.dial(agent).await);
        tokio::time::sleep(Duration::from_millis(5)).await;
    }
    tokio::time::timeout(SESSION_WAIT, sender)
        .await
        .expect("the sends finish")
        .expect("the sender task");

    for mut client in clients {
        let _ = client.close(None).await;
    }
}

/// A stream registration racing its owning session's disconnect: whichever way each race
/// resolves, no entry survives once every session has torn down.
/// Go: `TestSendAndRegisterStream_NoLeakRacingDisconnect`
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn send_and_register_stream_no_leak_racing_disconnect() {
    const ITERATIONS: usize = 30;

    let fixture = setup(Options::default()).await;
    let agent = fixture.agent_id;

    for index in 0..ITERATIONS {
        let mut client = fixture.dial(agent).await;
        let stream_id = format!("leak-{index}");
        let hub = fixture.hub.clone();
        let register = tokio::spawn(async move {
            let _ = hub.send_and_register_stream(
                &stream_id,
                agent,
                StreamKind::Container,
                action(&stream_id),
            );
        });
        let close = tokio::spawn(async move {
            let _ = client.close(None).await;
        });
        register.await.expect("the registration task");
        close.await.expect("the close task");
    }

    // Every session's teardown finishes before the table is checked.
    fixture
        .hub
        .drain_sessions(tokio::time::Instant::now() + SESSION_WAIT)
        .await
        .expect("drain sessions");
    for index in 0..ITERATIONS {
        let stream_id = format!("leak-{index}");
        assert!(
            fixture.hub.stream_agent_id(&stream_id).is_none(),
            "stream {stream_id:?} leaked after racing its owning session's disconnect"
        );
    }
}
