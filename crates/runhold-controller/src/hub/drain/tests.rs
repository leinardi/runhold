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

//! The drain at shutdown (`drain_test.go`).

use std::time::Duration;

use tokio::time::Instant;

use super::super::testing::{Options, closed_within, setup, status};
use super::DrainError;
use crate::db::repo::agents::{self, ComposeCapabilityReport};

/// The drain returns only once each session's teardown finished: the offline write and the
/// capability clear after it.
/// Go: `TestDrainSessions_WaitsForSessionTeardown`
#[tokio::test]
async fn drain_sessions_waits_for_session_teardown() {
    let fixture = setup(Options::default()).await;
    let _client = fixture.dial(fixture.agent_id).await;
    agents::update_agent_compose_capability(
        &fixture.db,
        &ComposeCapabilityReport {
            agent_id: fixture.agent_id,
            session_id: "drain-test-session",
            capability_json: r#"{"supported":true}"#,
            cli_version: "2.29.0",
            reported_at: "2026-11-18T10:00:00Z".parse().unwrap(),
        },
    )
    .await
    .expect("seed the compose capability");
    fixture
        .hub
        .drain_sessions(Instant::now() + Duration::from_secs(10))
        .await
        .expect("DrainSessions");
    assert_eq!(
        status(&fixture.db, fixture.agent_id).await,
        "offline",
        "the drain returned before the offline write"
    );
    let capability: Option<String> =
        sqlx::query_scalar("SELECT compose_capability FROM agents WHERE agent_id = ?")
            .bind(fixture.agent_id)
            .fetch_one(&fixture.db)
            .await
            .unwrap();
    assert_eq!(
        capability, None,
        "the drain returned before the teardown's capability clear"
    );
}

/// A drain closes each agent's socket with 1001, so the agent reads an orderly restart rather than
/// a dropped connection.
#[tokio::test]
async fn drain_sessions_says_going_away() {
    use futures_util::StreamExt as _;
    use tokio_tungstenite::tungstenite::Message;
    use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;

    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    fixture
        .hub
        .drain_sessions(Instant::now() + Duration::from_secs(10))
        .await
        .expect("DrainSessions");
    let frame = loop {
        match tokio::time::timeout(Duration::from_secs(10), client.next())
            .await
            .expect("the hub closes the socket in time")
        {
            Some(Ok(Message::Close(frame))) => break frame,
            Some(Ok(_)) => {}
            None | Some(Err(_)) => panic!("the socket ended without a close frame"),
        }
    };
    let frame = frame.expect("a close frame with a code");
    assert_eq!(frame.code, CloseCode::Away);
    assert_eq!(frame.reason.as_str(), "controller shutting down");
}

/// A connection drained before its hello arrived hears the shutdown too.
#[tokio::test]
async fn drain_sessions_says_going_away_before_the_hello() {
    use futures_util::StreamExt as _;
    use tokio_tungstenite::tungstenite::Message;
    use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;

    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial_silent(fixture.agent_id).await;
    crate::hub::testing::wait_for(
        Duration::from_secs(10),
        "the hub to accept the silent connection",
        || fixture.hub.connection_count() == 1,
    )
    .await;
    fixture
        .hub
        .drain_sessions(Instant::now() + Duration::from_secs(10))
        .await
        .expect("DrainSessions");
    let frame = loop {
        match tokio::time::timeout(Duration::from_secs(10), client.next())
            .await
            .expect("the hub closes the socket in time")
        {
            Some(Ok(Message::Close(frame))) => break frame,
            Some(Ok(_)) => {}
            None | Some(Err(_)) => panic!("the socket ended without a close frame"),
        }
    };
    assert_eq!(
        frame.expect("a close frame with a code").code,
        CloseCode::Away
    );
}

/// A drain too close to its deadline drops the sockets without the frame: the teardown keeps the
/// time the frame's write could have spent.
#[tokio::test]
async fn drain_sessions_skips_the_frame_near_the_deadline() {
    use futures_util::StreamExt as _;
    use tokio_tungstenite::tungstenite::Message;

    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    fixture
        .hub
        .drain_sessions(Instant::now() + Duration::from_secs(2))
        .await
        .expect("DrainSessions");
    loop {
        match tokio::time::timeout(Duration::from_secs(10), client.next())
            .await
            .expect("the hub closes the socket in time")
        {
            Some(Ok(Message::Close(frame))) => panic!("a close frame near the deadline: {frame:?}"),
            Some(Ok(_)) => {}
            None | Some(Err(_)) => break,
        }
    }
}

/// A connection after the drain started is closed at once.
/// Go: `TestDrainSessions_RefusesConnectionAfterDrainStarted`
#[tokio::test]
async fn drain_sessions_refuses_connection_after_drain_started() {
    let fixture = setup(Options::default()).await;
    fixture
        .hub
        .drain_sessions(Instant::now() + Duration::from_secs(10))
        .await
        .expect("DrainSessions on an idle hub");
    let Ok(mut client) = fixture
        .dial_with(&format!("Bearer {}:rawtoken", fixture.agent_id))
        .await
    else {
        return;
    };
    assert!(
        closed_within(&mut client, Duration::from_secs(5)).await,
        "a connection made after the drain started stayed open"
    );
}

/// A teardown blocked on the database outlasts the deadline: the drain reports it.
/// Go: `TestDrainSessions_ReturnsErrorWhenContextExpires`
#[tokio::test]
async fn drain_sessions_returns_error_when_context_expires() {
    let fixture = setup(Options::default()).await;
    let _client = fixture.dial(fixture.agent_id).await;
    // The pool holds one connection: a transaction held here blocks every teardown write.
    let blocking = fixture.db.begin().await.expect("a blocking transaction");
    let drained = fixture
        .hub
        .drain_sessions(Instant::now() + Duration::from_millis(300))
        .await;
    assert_eq!(drained, Err(DrainError));
    assert_eq!(
        DrainError.to_string(),
        "wait for agent sessions to drain: context deadline exceeded"
    );
    drop(blocking);
    let _ = fixture
        .hub
        .drain_sessions(Instant::now() + Duration::from_secs(5))
        .await;
}
