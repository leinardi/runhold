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

//! The terminal routes through the whole router, a live agent on the hub
//! (`internal/server/terminal_stream_test.go`). The viewer's refusal is beside the other ticket
//! tests, which hold the token configuration it needs.

use std::sync::Arc;
use std::time::Duration;

use futures_util::StreamExt as _;
use runhold_protocol::wire::{
    ActionRequestPayload, Envelope, HelloPayload, MessageType, TerminalOutputPayload,
    TerminalStartedPayload,
};
use tokio::net::TcpStream;
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::tungstenite::client::IntoClientRequest as _;
use tokio_tungstenite::{WebSocketStream, client_async};

use super::agent_flow::{Live, live, live_with, wait_registered};
use super::*;
use crate::api::common::query_value;
use crate::db::repo::agents;
use crate::db::repo::containers::{UpsertContainer, upsert_container};
use crate::db::testing::memory;
use crate::hub::testing::{Client, envelope, read, write};

const WAIT: Duration = Duration::from_secs(10);

type Browser = WebSocketStream<TcpStream>;

/// `path` with a ticket for it, issued to the passthrough admin (`withTicket`).
async fn with_ticket(live: &Live, path: &str) -> String {
    let (_, query) = path.split_once('?').unwrap_or((path, ""));
    let body = match query_value(Some(query), "sessionId") {
        Some(session) => serde_json::json!({"route": "terminal", "sessionId": session}),
        None => serde_json::json!({
            "route": "terminal",
            "containerId": query_value(Some(query), "containerId").unwrap_or_default(),
        }),
    };
    let answer = send(
        &live.router,
        request("POST", "/api/stream/tickets")
            .header("content-type", "application/json")
            .body(Body::from(body.to_string()))
            .expect("a request"),
    )
    .await;
    assert_eq!(answer.status, StatusCode::CREATED, "{}", answer.body);
    let ticket: Value = serde_json::from_str(&answer.body).expect("a ticket");
    format!(
        "{path}&ticket={}",
        ticket["ticket"].as_str().expect("a ticket")
    )
}

/// Dials `path`: the socket, or the status the upgrade was refused with.
async fn dial(live: &Live, path: &str) -> Result<Browser, u16> {
    let stream = TcpStream::connect(live.addr).await.expect("a connection");
    let request = format!("ws://{}{path}", live.addr)
        .into_client_request()
        .expect("a request");
    match client_async(request, stream).await {
        Ok((client, _)) => Ok(client),
        Err(tokio_tungstenite::tungstenite::Error::Http(response)) => {
            Err(response.status().as_u16())
        }
        Err(error) => panic!("dial {path}: {error}"),
    }
}

/// The browser's next frame as JSON.
async fn read_frame(browser: &mut Browser) -> Value {
    loop {
        let message = tokio::time::timeout(WAIT, browser.next())
            .await
            .expect("a frame in time")
            .expect("an open socket")
            .expect("a message");
        if let Message::Text(text) = message {
            return serde_json::from_str(text.as_str()).expect("a JSON frame");
        }
    }
}

/// An enrolled agent on its socket, said hello, and its container in the inventory.
async fn agent_with_container(live: &Live, container: &str) -> (String, Client) {
    let (agent_id, token) = live.enroll().await;
    let mut client = live.dial(&agent_id, &token).await;
    let hello = HelloPayload {
        hostname: "test-host".to_owned(),
        os: "linux".to_owned(),
        arch: "amd64".to_owned(),
        engine_version: "26.0.0".to_owned(),
        swarm_role: "manager".to_owned(),
        protocol_version: runhold_protocol::wire::PROTOCOL_VERSION,
        ..HelloPayload::default()
    };
    write(
        &mut client,
        &envelope(MessageType::Hello, "hello-1", &hello),
    )
    .await;
    wait_registered(live, &agent_id).await;
    upsert_container(
        &live.db,
        &UpsertContainer {
            container_id: container.to_owned(),
            agent_id: Some(agent_id.clone()),
            name: container.to_owned(),
            image_ref: "alpine:3".to_owned(),
            status: "running".to_owned(),
            ..UpsertContainer::default()
        },
    )
    .await
    .expect("seed container");
    (agent_id, client)
}

/// The session ID of the next `terminal.start` the agent receives.
async fn started_session(client: &mut Client) -> String {
    loop {
        let dispatched = read(client, WAIT).await;
        if dispatched.message_type != MessageType::ActionRequest {
            continue;
        }
        let request: ActionRequestPayload = dispatched.payload().expect("an action request");
        let session_id = request
            .params
            .get("session_id")
            .cloned()
            .unwrap_or_default();
        assert!(!session_id.is_empty(), "a start without a session");
        return session_id;
    }
}

/// `DELETE /api/terminal/sessions/{session_id}`'s status (`deleteTerminalSession`).
async fn delete_session(live: &Live, session_id: &str) -> StatusCode {
    call(
        &live.router,
        "DELETE",
        &format!("/api/terminal/sessions/{session_id}"),
    )
    .await
    .status
}

/// Terminals off refuse before the upgrade with a plain 403, not a frame.
/// Go: `TestTerminalStream_Disabled403`
#[tokio::test]
async fn terminal_stream_disabled_403() {
    let db = memory().await;
    let mut services = Services::for_tests(db.clone(), crate::http::body::DEADLINE);
    let disabled = crate::terminal::Manager::new(
        db.clone(),
        Arc::new(services.hub.clone()),
        Arc::new(services.auditor.clone()),
        None,
        crate::config::Terminal {
            enabled: false,
            ..Services::test_terminal()
        },
        Arc::clone(&services.clock),
        Arc::new(crate::metrics::Noop),
    );
    services.terminal =
        crate::api::terminal::Handler::new(disabled, crate::dispatcher::Tracker::new());
    let live = live_with(db, services, |router| router).await;
    let path = with_ticket(&live, "/api/stream/terminal?containerId=whatever").await;
    assert!(matches!(dial(&live, &path).await, Err(403)));
}

/// Past the upgrade an unknown container is a frame, not a status.
/// Go: `TestTerminalStream_MissingContainer_ErrorFrame`
#[tokio::test]
async fn terminal_stream_missing_container_error_frame() {
    let live = live().await;
    let path = with_ticket(&live, "/api/stream/terminal?containerId=does-not-exist").await;
    let mut browser = dial(&live, &path).await.expect("an upgrade");
    let frame = read_frame(&mut browser).await;
    assert_eq!(frame["type"], "error");
    assert_eq!(frame["code"], "not_found");
}

/// An unknown session, through the real route, is a frame.
/// Go: `TestTerminalStream_UnknownSession_ErrorFrame`
#[tokio::test]
async fn terminal_stream_unknown_session_error_frame() {
    let live = live().await;
    let path = with_ticket(&live, "/api/stream/terminal?sessionId=does-not-exist").await;
    let mut browser = dial(&live, &path).await.expect("an upgrade");
    let frame = read_frame(&mut browser).await;
    assert_eq!(frame["type"], "error");
    assert_eq!(frame["code"], "session_not_found");
}

/// A browser that stops reading cannot hold up anything else its node reports: the agent floods
/// output into a socket nobody drains, and its heartbeat still lands.
/// Go: `TestTerminalStream_StalledBrowserDoesNotStallTheAgent`
#[tokio::test]
async fn terminal_stream_stalled_browser_does_not_stall_the_agent() {
    const CONTAINER: &str = "stalled-browser-container";
    let live = live().await;
    let (agent_id, mut client) = agent_with_container(&live, CONTAINER).await;
    let path = with_ticket(
        &live,
        &format!("/api/stream/terminal?containerId={CONTAINER}&cols=80&rows=24"),
    )
    .await;
    let _browser = dial(&live, &path).await.expect("an upgrade");
    let session_id = started_session(&mut client).await;
    let started = TerminalStartedPayload {
        session_id: session_id.clone(),
        shell: "/bin/sh".to_owned(),
        tried: Vec::new(),
    };
    write(
        &mut client,
        &envelope(MessageType::TerminalStarted, "started-1", &started),
    )
    .await;
    let chunk = vec![0; 16 * 1024];
    for index in 0..64 {
        let output = TerminalOutputPayload {
            session_id: session_id.clone(),
            data: Some(chunk.clone()),
        };
        write(
            &mut client,
            &envelope(
                MessageType::TerminalOutput,
                &format!("out-{index}"),
                &output,
            ),
        )
        .await;
    }
    let last_seen = || async {
        agents::get_agent_by_id(&live.db, &agent_id)
            .await
            .expect("the agent row")
            .expect("the agent")
            .last_seen_at
    };
    let before = last_seen().await;
    // A real gap, so the heartbeat is stamped strictly after the reading above.
    tokio::time::sleep(Duration::from_millis(50)).await;
    let heartbeat = Envelope {
        message_type: MessageType::Heartbeat,
        id: "beat-1".to_owned(),
        ts: runhold_protocol::go_json::GoTime::default(),
        payload: None,
    };
    write(&mut client, &heartbeat).await;
    let deadline = tokio::time::Instant::now() + WAIT;
    while last_seen().await <= before {
        assert!(
            tokio::time::Instant::now() < deadline,
            "the heartbeat never landed while a browser stopped reading its terminal"
        );
        tokio::time::sleep(Duration::from_millis(20)).await;
    }
}

/// An unknown session is 404, a live one 204 whose socket learns an operator ended it, and a
/// second end while the first is in flight 409, not a second stop.
/// Go: `TestTerminalSessions_EndLifecycle`
#[tokio::test]
async fn terminal_sessions_end_lifecycle() {
    const CONTAINER: &str = "end-session-container";
    let live = live().await;
    let (_agent_id, mut client) = agent_with_container(&live, CONTAINER).await;
    assert_eq!(
        delete_session(&live, "no-such-session").await,
        StatusCode::NOT_FOUND
    );
    let path = with_ticket(
        &live,
        &format!("/api/stream/terminal?containerId={CONTAINER}&cols=80&rows=24"),
    )
    .await;
    let mut browser = dial(&live, &path).await.expect("an upgrade");
    let session_id = started_session(&mut client).await;
    let started = TerminalStartedPayload {
        session_id: session_id.clone(),
        shell: "/bin/sh".to_owned(),
        tried: Vec::new(),
    };
    write(
        &mut client,
        &envelope(MessageType::TerminalStarted, "started-1", &started),
    )
    .await;
    assert_eq!(read_frame(&mut browser).await["type"], "started");
    assert_eq!(
        delete_session(&live, &session_id).await,
        StatusCode::NO_CONTENT
    );
    let exit = read_frame(&mut browser).await;
    assert_eq!(exit["type"], "exit");
    assert_eq!(exit["reason"], "ended_by_operator");
    // The agent has not answered the stop, so the session is still ending.
    assert_eq!(
        delete_session(&live, &session_id).await,
        StatusCode::CONFLICT
    );
}
