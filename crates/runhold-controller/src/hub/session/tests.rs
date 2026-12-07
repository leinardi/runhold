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

//! Registration and teardown across reconnects (`session_test.go`, `bearer_internal_test.go`,
//! `revoke_internal_test.go`).

use std::time::Duration;

use futures_util::StreamExt as _;
use runhold_protocol::wire::{Envelope, MessageType};
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::tungstenite::protocol::CloseFrame;
use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;

use super::super::connect::{BearerError, parse_bearer_token};
use super::super::testing::{
    Options, closed_within, enroll, setup, status, teardown_done, wait_closed,
};
use super::Session;

fn action(id: &str) -> Envelope {
    Envelope {
        message_type: MessageType::ActionRequest,
        id: id.to_owned(),
        ..Envelope::default()
    }
}

/// A superseded session's teardown leaves the replacement registered and the agent online.
/// Go: `TestConnect_SupersededSessionDoesNotReportAgentOffline`
#[tokio::test]
async fn connect_superseded_session_does_not_report_agent_offline() {
    let fixture = setup(Options::default()).await;
    let agent = "test-agent-gauge-superseded";
    enroll(&fixture.db, agent, "gauge-superseded-host").await;
    let mut stale = fixture.dial(agent).await;
    let stale_torn_down = teardown_done(&fixture.hub, agent);
    let _current = fixture.dial(agent).await;
    let _ = stale.close(None).await;
    wait_closed(&stale_torn_down, "the superseded session's teardown").await;
    fixture
        .hub
        .send(agent, action("post-reconnect"))
        .expect("the replacement session is still registered");
    assert_eq!(status(&fixture.db, agent).await, "online");
    assert_eq!(fixture.gauges.connected(agent), 1);
}

/// A reconnect force-closes the superseded socket, which the test never closes itself.
/// Go: `TestConnect_ReconnectClosesStaleSession`
#[tokio::test]
async fn connect_reconnect_closes_stale_session() {
    let fixture = setup(Options::default()).await;
    let mut stale = fixture.dial(fixture.agent_id).await;
    let _current = fixture.dial(fixture.agent_id).await;
    assert!(
        closed_within(&mut stale, Duration::from_secs(2)).await,
        "the stale session was not closed on reconnect"
    );
}

/// The last session standing owns the offline transition.
/// Go: `TestConnect_CurrentSessionReportsAgentOffline`
#[tokio::test]
async fn connect_current_session_reports_agent_offline() {
    let fixture = setup(Options::default()).await;
    let agent = "test-agent-gauge-current";
    enroll(&fixture.db, agent, "gauge-current-host").await;
    let mut client = fixture.dial(agent).await;
    let torn_down = teardown_done(&fixture.hub, agent);
    let _ = client.close(None).await;
    wait_closed(&torn_down, "the session's teardown").await;
    assert!(
        fixture.hub.send(agent, action("post-close")).is_err(),
        "the session must be unregistered"
    );
    assert_eq!(status(&fixture.db, agent).await, "offline");
    assert_eq!(fixture.gauges.connected(agent), 0);
}

/// An agent that closes its session with 1000 reads 1000 back, the close handshake completed, not
/// a connection dropped under it (finding 249). Fails without the read loop's flush: the answer
/// stays queued and the socket ends with no close frame (1006).
#[tokio::test]
async fn connect_agent_close_is_answered_with_its_code() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    client
        .close(Some(CloseFrame {
            code: CloseCode::Normal,
            reason: "agent shutting down".into(),
        }))
        .await
        .expect("the close is sent");
    let answer = loop {
        match tokio::time::timeout(Duration::from_secs(5), client.next())
            .await
            .expect("an answer in time")
        {
            Some(Ok(Message::Close(frame))) => break frame,
            Some(Ok(_)) => {}
            other => panic!("the socket ended without answering the close: {other:?}"),
        }
    };
    let answer = answer.expect("a close frame with a code");
    assert_eq!(u16::from(answer.code), 1000);
    assert_eq!(answer.reason.as_str(), "agent shutting down");
}

/// One bearer-parsing case: its name, the header, and what parsing gives.
type BearerCase = (
    &'static str,
    &'static str,
    Result<(&'static str, &'static str), BearerError>,
);

/// Go: `TestParseBearerToken`
#[test]
fn parse_bearer_token_reads_agent_id_and_token() {
    let cases: [BearerCase; 10] = [
        (
            "canonical",
            "Bearer agent-1:secret",
            Ok(("agent-1", "secret")),
        ),
        (
            "lower_case_scheme",
            "bearer agent-1:secret",
            Ok(("agent-1", "secret")),
        ),
        (
            "upper_case_scheme",
            "BEARER agent-1:secret",
            Ok(("agent-1", "secret")),
        ),
        (
            "padded_token",
            "Bearer  agent-1:secret ",
            Ok(("agent-1", "secret")),
        ),
        ("empty", "", Err(BearerError::MissingPrefix)),
        (
            "other_scheme",
            "Basic agent-1:secret",
            Err(BearerError::MissingPrefix),
        ),
        ("no_credential", "Bearer ", Err(BearerError::MissingPrefix)),
        (
            "no_separator",
            "Bearer agent-1",
            Err(BearerError::Malformed),
        ),
        ("empty_agent", "Bearer :secret", Err(BearerError::Malformed)),
        (
            "empty_token",
            "Bearer agent-1:",
            Err(BearerError::Malformed),
        ),
    ];
    for (name, header, want) in cases {
        assert_eq!(parse_bearer_token(header.as_bytes()), want, "{name}");
    }
}

/// A revoked session's message reaches no write: the heartbeat's last-seen stays unset.
/// Go: `TestHandleMessage_RevokedSessionWritesNothing`
#[tokio::test]
async fn handle_message_revoked_session_writes_nothing() {
    let fixture = setup(Options::default()).await;
    let agent = "agent-revoked-flag";
    enroll(&fixture.db, agent, "flag-test-host").await;
    let (session, _queue) = Session::new(
        agent.to_owned(),
        "session-revoked-flag".to_owned(),
        String::new(),
    );
    session.mark_revoked();
    let heartbeat = Envelope {
        message_type: MessageType::Heartbeat,
        id: "heartbeat-from-a-revoked-session".to_owned(),
        payload: Some(serde_json::value::RawValue::from_string("{}".to_owned()).unwrap()),
        ..Envelope::default()
    };
    let handled = fixture.hub.handle_message(&session, &heartbeat).await;
    assert_eq!(handled.unwrap_err().to_string(), "session revoked");
    let last_seen: Option<String> =
        sqlx::query_scalar("SELECT last_seen_at FROM agents WHERE agent_id = ?")
            .bind(agent)
            .fetch_one(&fixture.db)
            .await
            .unwrap();
    assert_eq!(last_seen, None, "nothing is written for a revoked session");
}

/// The going-away courtesy is for a session the shutdown itself ends. The close's cause only moves
/// forward: a socket forced closed before the drain keeps its silent drop, and a forced close or a
/// revocation that lands after the drain began still wins.
#[test]
fn a_forced_close_wins_over_the_shutdown_courtesy() {
    let deadline = tokio::time::Instant::now() + std::time::Duration::from_secs(10);
    let session = |id: &str| Session::new("agent".to_owned(), id.to_owned(), String::new()).0;

    let forced_before = session("forced-before");
    forced_before.close_now();
    forced_before.close_for_shutdown(deadline);
    assert!(
        !forced_before.is_shutting_down(),
        "an earlier forced close lost to the shutdown"
    );

    let forced_after = session("forced-after");
    forced_after.close_for_shutdown(deadline);
    forced_after.close_now();
    assert!(
        !forced_after.is_shutting_down(),
        "a later forced close lost to the shutdown"
    );
    assert_eq!(forced_after.shutdown_deadline(), None);

    let revoked = session("revoked");
    revoked.close_for_shutdown(deadline);
    revoked.mark_revoked();
    assert!(
        !revoked.is_shutting_down(),
        "a revoked peer would be sent the frame"
    );

    let drained = session("drained");
    drained.close_for_shutdown(deadline);
    assert!(drained.is_shutting_down());
    assert_eq!(drained.shutdown_deadline(), Some(deadline));
    assert!(drained.closing().is_cancelled());
}
