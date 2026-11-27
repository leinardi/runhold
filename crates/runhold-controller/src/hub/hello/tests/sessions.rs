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

//! The hello rule on a real socket (M7 decision 1): what a refused connection is sent, what it
//! leaves registered, and when its reason reaches `last_error`. The races hold the refused
//! write at [`RefusalGate`] while the competing change lands.

use futures_util::StreamExt as _;
use runhold_protocol::wire::{HeartbeatPayload, HelloPayload, MessageType, PROTOCOL_VERSION};
use sqlx::SqlitePool;
use tokio_tungstenite::tungstenite::Message;

use crate::eventbus::{Event, EventType, Subscription};
use crate::hub::AgentRowChanged;
use crate::hub::hello::RefusalGate;
use crate::hub::testing::{
    Client, Fixture, Options, SESSION_WAIT, envelope, hello, setup, status, sync_session,
    teardown_done, wait_closed, wait_session_gone, write,
};

/// The close frame the hub ended `client` with, as its code and reason.
async fn close_frame(client: &mut Client) -> (u16, String) {
    loop {
        let message = tokio::time::timeout(SESSION_WAIT, client.next())
            .await
            .expect("the hub closes the socket in time");
        match message {
            Some(Ok(Message::Close(Some(frame)))) => {
                // Polled on, so the close is answered, as an agent's socket answers it.
                let _ = tokio::time::timeout(SESSION_WAIT, async {
                    while client.next().await.is_some() {}
                })
                .await;
                return (u16::from(frame.code), frame.reason.as_str().to_owned());
            }
            Some(Ok(Message::Close(None))) => panic!("a close frame without a code"),
            Some(Ok(_)) => {}
            None | Some(Err(_)) => panic!("the socket ended without a close frame"),
        }
    }
}

async fn last_error(db: &SqlitePool, agent_id: &str) -> Option<String> {
    sqlx::query_scalar("SELECT last_error FROM agents WHERE agent_id = ?")
        .bind(agent_id)
        .fetch_one(db)
        .await
        .expect("the agent row")
}

async fn last_seen(db: &SqlitePool, agent_id: &str) -> Option<String> {
    sqlx::query_scalar("SELECT last_seen_at FROM agents WHERE agent_id = ?")
        .bind(agent_id)
        .fetch_one(db)
        .await
        .expect("the agent row")
}

/// Waits for the gated write to be reached, runs `meanwhile`, then lets the write go and waits
/// for it to finish.
async fn through_gate(gate: &RefusalGate, meanwhile: impl std::future::Future<Output = ()>) {
    wait_closed(&gate.reached, "the refused write to reach its gate").await;
    meanwhile.await;
    gate.release.cancel();
    wait_closed(&gate.finished, "the refused write to finish").await;
}

/// Connects without a hello and sends `first` as the first message.
async fn first(fixture: &Fixture, first: &runhold_protocol::wire::Envelope) -> Client {
    let mut client = fixture.dial_silent(fixture.agent_id).await;
    write(&mut client, first).await;
    client
}

const V5: &str = "protocol version 5 not supported; controller speaks 1";

/// The `agent.status_changed` events `events` holds now that announce a row change.
fn row_changes(events: &mut Subscription) -> Vec<Event> {
    let mut found = Vec::new();
    while let Ok(event) = events.try_recv() {
        if event.payload::<AgentRowChanged>().is_some() {
            found.push(event);
        }
    }
    found
}

fn with_bus() -> Options {
    Options {
        with_bus: true,
        ..Options::default()
    }
}

/// A written refusal is announced with the event the console refetches its agents on, the status
/// as stored (finding 248); the write's `finished` fires after the publish, so the subscription
/// holds it by then.
#[tokio::test]
async fn a_written_refusal_is_announced() {
    let fixture = setup(with_bus()).await;
    let mut events = fixture.bus.as_ref().expect("a bus").subscribe();
    let gate = fixture.hub.gate_refusals_for_test();
    let mut client = first(&fixture, &hello(5)).await;
    assert_eq!(close_frame(&mut client).await, (1008, V5.to_owned()));
    through_gate(&gate, async {}).await;
    assert_eq!(
        last_error(&fixture.db, fixture.agent_id).await,
        Some(V5.to_owned())
    );
    let announced = row_changes(&mut events);
    assert_eq!(announced.len(), 1, "{announced:?}");
    let event = &announced[0];
    assert_eq!(event.event_type, EventType::AgentStatusChanged);
    assert_eq!(
        String::from_utf8(event.to_json().expect("the event's JSON")).expect("UTF-8"),
        format!(
            r#"{{"type":"agent.status_changed","payload":{{"agentId":"{}","status":"offline"}}}}"#,
            fixture.agent_id
        )
    );
}

/// A refusal whose write is skipped (a live incumbent speaks for the agent) announces nothing.
#[tokio::test]
async fn a_skipped_refusal_is_not_announced() {
    let fixture = setup(with_bus()).await;
    let mut incumbent = fixture.dial(fixture.agent_id).await;
    sync_session(&fixture.hub, &mut incumbent).await;
    let mut events = fixture.bus.as_ref().expect("a bus").subscribe();
    let gate = fixture.hub.gate_refusals_for_test();
    let mut refused = first(&fixture, &hello(5)).await;
    assert_eq!(close_frame(&mut refused).await, (1008, V5.to_owned()));
    through_gate(&gate, async {}).await;
    assert_eq!(last_error(&fixture.db, fixture.agent_id).await, None);
    assert!(row_changes(&mut events).is_empty());
}

#[tokio::test]
async fn a_hello_at_one_registers_and_its_messages_are_dispatched() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    sync_session(&fixture.hub, &mut client).await;
    assert_eq!(status(&fixture.db, fixture.agent_id).await, "online");
    assert_eq!(last_error(&fixture.db, fixture.agent_id).await, None);
}

#[tokio::test]
async fn a_hello_at_another_version_is_refused_and_recorded() {
    for version in [0, 2, 5] {
        let fixture = setup(Options::default()).await;
        let gate = fixture.hub.gate_refusals_for_test();
        let mut client = first(&fixture, &hello(version)).await;
        let reason = format!(
            "protocol version {version} not supported; controller speaks {PROTOCOL_VERSION}"
        );
        assert_eq!(close_frame(&mut client).await, (1008, reason.clone()));
        through_gate(&gate, async {}).await;
        assert_eq!(fixture.hub.current_session_id(fixture.agent_id), None);
        assert_eq!(
            last_error(&fixture.db, fixture.agent_id).await,
            Some(reason),
            "{version}"
        );
        // Refusing a connection is not a transition of the agent's.
        assert_eq!(status(&fixture.db, fixture.agent_id).await, "offline");
    }
}

#[tokio::test]
async fn a_heartbeat_first_is_refused_and_not_dispatched() {
    let fixture = setup(Options::default()).await;
    let gate = fixture.hub.gate_refusals_for_test();
    let heartbeat = envelope(
        MessageType::Heartbeat,
        "hb-1",
        &HeartbeatPayload {
            docker_available: true,
            ..HeartbeatPayload::default()
        },
    );
    let mut client = first(&fixture, &heartbeat).await;
    assert_eq!(
        close_frame(&mut client).await,
        (1008, "expected hello".to_owned())
    );
    through_gate(&gate, async {}).await;
    assert_eq!(fixture.hub.current_session_id(fixture.agent_id), None);
    assert_eq!(last_seen(&fixture.db, fixture.agent_id).await, None);
    assert_eq!(
        last_error(&fixture.db, fixture.agent_id).await,
        Some("expected hello".to_owned())
    );
}

#[tokio::test]
async fn an_incumbent_survives_a_refused_connection() {
    let fixture = setup(Options::default()).await;
    let mut incumbent = fixture.dial(fixture.agent_id).await;
    let session = fixture.hub.current_session_id(fixture.agent_id);
    let gate = fixture.hub.gate_refusals_for_test();
    let mut refused = first(&fixture, &hello(5)).await;
    assert_eq!(close_frame(&mut refused).await, (1008, V5.to_owned()));
    through_gate(&gate, async {}).await;
    assert_eq!(fixture.hub.current_session_id(fixture.agent_id), session);
    sync_session(&fixture.hub, &mut incumbent).await;
    assert_eq!(status(&fixture.db, fixture.agent_id).await, "online");
    assert_eq!(last_error(&fixture.db, fixture.agent_id).await, None);
}

#[tokio::test]
async fn a_later_hello_at_one_restates_the_agent() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let degraded = HelloPayload {
        docker_available: false,
        docker_error: "engine unreachable".to_owned(),
        protocol_version: PROTOCOL_VERSION,
        ..HelloPayload::default()
    };
    write(
        &mut client,
        &envelope(MessageType::Hello, "hello-2", &degraded),
    )
    .await;
    sync_session(&fixture.hub, &mut client).await;
    assert_eq!(status(&fixture.db, fixture.agent_id).await, "degraded");
    assert_eq!(
        last_error(&fixture.db, fixture.agent_id).await,
        Some("engine unreachable".to_owned())
    );
}

#[tokio::test]
async fn a_later_hello_at_another_version_ends_the_session() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let gate = fixture.hub.gate_refusals_for_test();
    let torn_down = teardown_done(&fixture.hub, fixture.agent_id);
    write(&mut client, &hello(5)).await;
    assert_eq!(close_frame(&mut client).await, (1008, V5.to_owned()));
    through_gate(&gate, async {}).await;
    wait_closed(&torn_down, "the refused session's teardown").await;
    wait_session_gone(&fixture.hub, fixture.agent_id).await;
    // Written after the teardown's offline write, which clears the column.
    assert_eq!(status(&fixture.db, fixture.agent_id).await, "offline");
    assert_eq!(
        last_error(&fixture.db, fixture.agent_id).await,
        Some(V5.to_owned())
    );
}

#[tokio::test]
async fn a_reconnect_during_the_close_keeps_its_state() {
    let fixture = setup(Options::default()).await;
    let gate = fixture.hub.gate_refusals_for_test();
    let mut refused = first(&fixture, &hello(5)).await;
    assert_eq!(close_frame(&mut refused).await, (1008, V5.to_owned()));
    let mut reconnect = None;
    through_gate(&gate, async {
        reconnect = Some(fixture.dial(fixture.agent_id).await);
    })
    .await;
    let mut reconnect = reconnect.expect("the reconnect");
    sync_session(&fixture.hub, &mut reconnect).await;
    assert_eq!(status(&fixture.db, fixture.agent_id).await, "online");
    assert_eq!(last_error(&fixture.db, fixture.agent_id).await, None);
}

#[tokio::test]
async fn a_reconnect_that_ended_during_the_close_still_wins() {
    let fixture = setup(Options::default()).await;
    let gate = fixture.hub.gate_refusals_for_test();
    let mut refused = first(&fixture, &hello(5)).await;
    assert_eq!(close_frame(&mut refused).await, (1008, V5.to_owned()));
    through_gate(&gate, async {
        // A session that registered and went away after the refused one opened has spoken for
        // the agent later: its offline state stands.
        let client = fixture.dial(fixture.agent_id).await;
        drop(client);
        wait_session_gone(&fixture.hub, fixture.agent_id).await;
    })
    .await;
    assert_eq!(last_error(&fixture.db, fixture.agent_id).await, None);
}

#[tokio::test]
async fn a_mid_session_refusal_loses_to_a_reconnect() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let gate = fixture.hub.gate_refusals_for_test();
    write(&mut client, &hello(5)).await;
    assert_eq!(close_frame(&mut client).await, (1008, V5.to_owned()));
    let mut reconnect = None;
    through_gate(&gate, async {
        reconnect = Some(fixture.dial(fixture.agent_id).await);
    })
    .await;
    sync_session(&fixture.hub, reconnect.as_mut().expect("the reconnect")).await;
    assert_eq!(status(&fixture.db, fixture.agent_id).await, "online");
    assert_eq!(last_error(&fixture.db, fixture.agent_id).await, None);
}

#[tokio::test]
async fn a_rotated_or_revoked_credential_during_the_close_is_not_written_over() {
    let changes = [
        (
            "a rotation",
            "UPDATE agents SET token_hash = 'rotated' WHERE agent_id = ?",
        ),
        (
            "a revocation",
            "UPDATE agents SET revoked_at = '2026-11-18T10:00:00Z' WHERE agent_id = ?",
        ),
    ];
    for (what, change) in changes {
        let fixture = setup(Options::default()).await;
        let gate = fixture.hub.gate_refusals_for_test();
        let mut refused = first(&fixture, &hello(5)).await;
        assert_eq!(close_frame(&mut refused).await, (1008, V5.to_owned()));
        through_gate(&gate, async {
            sqlx::query(change)
                .bind(fixture.agent_id)
                .execute(&fixture.db)
                .await
                .expect("the credential changes");
        })
        .await;
        assert_eq!(
            last_error(&fixture.db, fixture.agent_id).await,
            None,
            "{what}"
        );
    }
}
