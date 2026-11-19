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

//! The liveness probe (`ping_test.go`, `sendping_internal_test.go`).

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use futures_util::StreamExt as _;
use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::{
    Envelope, HelloPayload, MessageType, PROTOCOL_VERSION_PING_PONG, PingPayload,
};
use tokio_tungstenite::tungstenite::Message;

use super::super::session::Session;
use super::super::testing::{
    Client, Fixture, Options, SESSION_WAIT, envelope, setup, wait_for, write,
};
use super::super::{PingConfig, SendError};
use super::send_ping;

fn ping(id: &str) -> Envelope {
    Envelope {
        message_type: MessageType::Ping,
        id: id.to_owned(),
        ..Envelope::default()
    }
}

async fn with_ping(interval_ms: u64, timeout_ms: u64) -> Fixture {
    setup(Options {
        ping: Some(PingConfig::new(
            Duration::from_millis(interval_ms),
            Duration::from_millis(timeout_ms),
        )),
        with_bus: false,
    })
    .await
}

/// Dials and says hello at `protocol_version` (`announcePingPong`).
async fn announce(fixture: &Fixture, protocol_version: i64) -> Client {
    let mut client = fixture.dial(fixture.agent_id).await;
    let hello = HelloPayload {
        hostname: "hub-test-host".to_owned(),
        docker_available: true,
        protocol_version,
        ..HelloPayload::default()
    };
    write(&mut client, &envelope(MessageType::Hello, "hello", &hello)).await;
    client
}

/// Answers every ping, or every other one with `alternate`; flags each ping seen.
fn answer_pings(mut client: Client, alternate: bool, seen: Arc<AtomicBool>) {
    tokio::spawn(async move {
        let mut answer = true;
        while let Some(Ok(message)) = client.next().await {
            let Message::Text(text) = message else {
                continue;
            };
            let Ok(received) = serde_json::from_str::<Envelope>(&text) else {
                continue;
            };
            if received.message_type != MessageType::Ping {
                continue;
            }
            seen.store(true, Ordering::SeqCst);
            if answer {
                let pong = Envelope {
                    message_type: MessageType::Pong,
                    id: received.id,
                    ..Envelope::default()
                };
                write(&mut client, &pong).await;
            }
            if alternate {
                answer = !answer;
            }
        }
    });
}

/// An agent that answers no ping is closed after two misses, and only pings were sent to it.
/// Go: `TestPingLoop_ClosesSessionOfSilentAgent`
#[tokio::test]
async fn ping_loop_closes_session_of_silent_agent() {
    let fixture = with_ping(100, 40).await;
    let mut client = announce(&fixture, PROTOCOL_VERSION_PING_PONG).await;
    let closed = tokio::time::timeout(Duration::from_secs(10), async {
        while let Some(Ok(message)) = client.next().await {
            if let Message::Text(text) = message {
                let received: Envelope = serde_json::from_str(&text).unwrap();
                assert_eq!(
                    received.message_type,
                    MessageType::Ping,
                    "only pings on an idle session"
                );
            }
        }
    })
    .await;
    assert!(
        closed.is_ok(),
        "the hub never closed the session of an agent that answered no pings"
    );
    wait_for(
        SESSION_WAIT,
        "the closed session to be unregistered",
        || fixture.hub.send(fixture.agent_id, ping("probe")).is_err(),
    )
    .await;
}

/// Go: `TestPingLoop_KeepsSessionOfAnsweringAgent`
#[tokio::test]
async fn ping_loop_keeps_session_of_answering_agent() {
    let fixture = with_ping(100, 50).await;
    let client = announce(&fixture, PROTOCOL_VERSION_PING_PONG).await;
    let seen = Arc::new(AtomicBool::new(false));
    answer_pings(client, false, Arc::clone(&seen));
    wait_for(
        Duration::from_secs(5),
        "a ping to a connected agent",
        || seen.load(Ordering::SeqCst),
    )
    .await;
    tokio::time::sleep(Duration::from_millis(600)).await;
    fixture
        .hub
        .send(fixture.agent_id, ping("still-connected"))
        .expect("the session of an answering agent stays open");
}

/// Go: `TestPingLoop_ToleratesASingleMissedPong`
#[tokio::test]
async fn ping_loop_tolerates_a_single_missed_pong() {
    let fixture = with_ping(200, 100).await;
    let client = announce(&fixture, PROTOCOL_VERSION_PING_PONG).await;
    answer_pings(client, true, Arc::new(AtomicBool::new(false)));
    tokio::time::sleep(Duration::from_secs(2)).await;
    fixture
        .hub
        .send(fixture.agent_id, ping("still-connected"))
        .expect("a session that missed alternate pongs stays open");
}

/// Go: `TestPingLoop_LeavesPreV07AgentsAlone`
#[tokio::test]
async fn ping_loop_leaves_pre_v07_agents_alone() {
    let fixture = with_ping(100, 40).await;
    let mut client = announce(&fixture, 0).await;
    let probed = Arc::new(AtomicBool::new(false));
    let watching = Arc::clone(&probed);
    tokio::spawn(async move {
        while let Some(Ok(message)) = client.next().await {
            if let Message::Text(text) = message
                && serde_json::from_str::<Envelope>(&text)
                    .is_ok_and(|received| received.message_type == MessageType::Ping)
            {
                watching.store(true, Ordering::SeqCst);
            }
        }
    });
    tokio::time::sleep(Duration::from_secs(1)).await;
    assert!(
        !probed.load(Ordering::SeqCst),
        "an agent below PROTOCOL_VERSION_PING_PONG was sent a ping"
    );
    fixture
        .hub
        .send(fixture.agent_id, ping("still-connected"))
        .expect("the session of a pre-v0.7 agent stays open");
}

/// Go: `TestSendPing_DistinguishesAFullBufferFromAClosedSession`
#[tokio::test]
async fn send_ping_distinguishes_a_full_buffer_from_a_closed_session() {
    let (session, mut queue) = Session::with_capacity(
        "agent-sendping".to_owned(),
        "s".to_owned(),
        String::new(),
        1,
    );
    let now = GoTime::utc("2026-11-18T10:00:00Z".parse().unwrap());
    send_ping(&session, "probe-1".to_owned(), now).expect("the first probe on an idle session");
    let queued = queue.try_recv().expect("a queued probe");
    assert_eq!(queued.message_type, MessageType::Ping);
    let payload: PingPayload = queued.payload().unwrap();
    assert!(!payload.sent_at.is_zero(), "the ping carries its sentAt");
    // Saturate: one slot, one unread envelope.
    session.sender().try_send(ping("filler")).unwrap();
    assert_eq!(
        send_ping(&session, "probe-2".to_owned(), now),
        Err(SendError::BufferFull("agent-sendping".to_owned()))
    );
    session.done().cancel();
    assert_eq!(
        send_ping(&session, "probe-3".to_owned(), now),
        Err(SendError::SessionClosed("agent-sendping".to_owned()))
    );
}
