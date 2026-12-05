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

//! The terminal routes over real sockets (`internal/api/terminal/handler_test.go`): a real
//! session manager on a fake hub, its handler served on loopback.

use std::net::SocketAddr;
use std::sync::Arc;
use std::time::Duration;

use axum::body::Body;
use futures_util::{SinkExt as _, StreamExt as _};
use http::{Method, Request, StatusCode};
use jiff::{SignedDuration, Timestamp};
use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::{
    Envelope, ErrorCode, MessageType, TerminalEndPayload, TerminalShellProbe,
    TerminalStartedPayload,
};
use serde::Serialize;
use serde_json::Value;
use tokio::net::TcpStream;
use tokio::time::{Instant, timeout};
use tokio_tungstenite::WebSocketStream;
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::tungstenite::client::IntoClientRequest as _;

use super::{Handler, decode_client_frame};
use crate::api::terminal::frames::ClientFrame;
use crate::auth::identity::{Identity, Role, Source};
use crate::config::Terminal;
use crate::db::repo::agents::{InsertAgent, insert_agent};
use crate::db::repo::containers::{UpsertContainer, upsert_container};
use crate::db::repo::nodes::{UpsertNode, upsert_node_rows};
use crate::dispatcher::Tracker;
use crate::http::server::HttpServer;
use crate::http::server::tests::serve;
use crate::hub::testing::{test_clock, wait_for};
use crate::metrics::Noop;
use crate::terminal::tests::{FakeAuditor, FakeHub};
use crate::terminal::{AgentHub, Manager, RecordAudit, SessionState};

/// How long a test waits for the manager and the fake hub (`terminalWait`).
const WAIT: Duration = Duration::from_secs(5);

const AGENT: &str = "stream-test-agent";
const CONTAINER: &str = "stream-test-container";
const SHELL: &str = "/bin/sh";
const NODE: &str = "stream-test-node";

type Client = WebSocketStream<TcpStream>;

/// The handler served on loopback, with its manager, hub and auditor (`newStreamServer`).
pub(crate) struct Server {
    addr: SocketAddr,
    _serving: HttpServer,
    pub(crate) manager: Manager,
    pub(crate) hub: Arc<FakeHub>,
    pub(crate) auditor: Arc<FakeAuditor>,
}

/// The admin every request runs as.
fn admin() -> Identity {
    Identity {
        actor: "admin".to_owned(),
        role: Role::Admin,
        source: Source::LocalAdmin,
    }
}

impl Server {
    pub(crate) async fn new() -> Self {
        Self::with_read_deadline(super::BROWSER_READ_DEADLINE).await
    }

    async fn with_read_deadline(read_deadline: Duration) -> Self {
        let db = crate::db::testing::memory().await;
        insert_agent(
            &db,
            &InsertAgent {
                agent_id: AGENT,
                token_hash: "unused",
                hostname: "stream-test",
                display_name: "stream-test",
                os: "linux",
                arch: "amd64",
                engine_version: "27.0.0",
                swarm_role: "worker",
                enrolled_at: Timestamp::UNIX_EPOCH,
            },
        )
        .await
        .expect("seed agent");
        upsert_node_rows(
            &db,
            &UpsertNode {
                node_id: NODE.to_owned(),
                hostname: format!("{NODE}.local"),
                ..UpsertNode::default()
            },
        )
        .await
        .expect("seed node");
        upsert_container(
            &db,
            &UpsertContainer {
                container_id: CONTAINER.to_owned(),
                agent_id: Some(AGENT.to_owned()),
                node_id: Some(NODE.to_owned()),
                name: CONTAINER.to_owned(),
                image_ref: "alpine:3".to_owned(),
                status: "running".to_owned(),
                ..UpsertContainer::default()
            },
        )
        .await
        .expect("seed container");
        let hub = Arc::new(FakeHub::default());
        let auditor = Arc::new(FakeAuditor::default());
        let manager = Manager::new(
            db,
            Arc::clone(&hub) as Arc<dyn AgentHub>,
            Arc::clone(&auditor) as Arc<dyn RecordAudit>,
            None,
            Terminal {
                enabled: true,
                default_shells: vec![SHELL.to_owned()],
                max_idle: SignedDuration::ZERO,
                max_session_lifetime: SignedDuration::ZERO,
                max_sessions: 8,
                max_sessions_per_owner: 8,
                max_sessions_per_agent: 8,
                require_reauth: false,
                record_metadata: false,
            },
            test_clock(),
            Arc::new(Noop),
        );
        let handler =
            Handler::new(manager.clone(), Tracker::new()).with_read_deadline(read_deadline);
        let router = axum::Router::new().fallback(move |mut request: Request<Body>| {
            let handler = handler.clone();
            async move {
                let path = request.uri().path().to_owned();
                let identity = admin();
                if request.method() == Method::DELETE
                    && let Some(session_id) = path.strip_prefix("/api/terminal/sessions/")
                {
                    return handler.end(Some(&identity), session_id).await;
                }
                if path == "/api/terminal/sessions" {
                    return handler.list().await;
                }
                handler.connect(Some(&identity), &mut request)
            }
        });
        let (addr, server) = serve(router).await;
        Self {
            addr,
            _serving: server,
            manager,
            hub,
            auditor,
        }
    }

    /// Opens the socket with `query` (`dialStream`).
    pub(crate) async fn dial(&self, query: &str) -> Client {
        let stream = TcpStream::connect(self.addr).await.expect("a connection");
        let request = format!("ws://{}/?{query}", self.addr)
            .into_client_request()
            .expect("a request");
        let (client, _) = tokio_tungstenite::client_async(request, stream)
            .await
            .unwrap_or_else(|error| panic!("dial {query}: {error}"));
        client
    }

    /// The agent's frame of `message_type` for whichever session registered, built for its ID;
    /// returns the ID (`deliver`).
    async fn deliver<T: Serialize>(
        &self,
        message_type: MessageType,
        build: impl FnOnce(&str) -> T,
    ) -> String {
        let mut session_id = String::new();
        wait_for(WAIT, "a terminal sink to be registered", || {
            match self.hub.registered().into_iter().next() {
                Some(id) => {
                    session_id = id;
                    true
                }
                None => false,
            }
        })
        .await;
        let envelope = Envelope::new(
            message_type,
            String::new(),
            GoTime::utc(Timestamp::UNIX_EPOCH),
            &build(&session_id),
        )
        .expect("an agent envelope");
        assert!(self.hub.deliver(&session_id, envelope));
        session_id
    }

    /// The agent's started for the registered session (`deliverStarted`).
    pub(crate) async fn deliver_started(&self) -> String {
        self.deliver(MessageType::TerminalStarted, |session_id| {
            TerminalStartedPayload {
                session_id: session_id.to_owned(),
                shell: SHELL.to_owned(),
                tried: Vec::new(),
            }
        })
        .await
    }

    /// Sends `method` to `path` and returns the status and the body.
    pub(crate) async fn call(&self, method: &str, path: &str) -> (StatusCode, String) {
        let stream = TcpStream::connect(self.addr).await.expect("a connection");
        let (mut sender, connection) =
            hyper::client::conn::http1::handshake(hyper_util::rt::TokioIo::new(stream))
                .await
                .expect("a handshake");
        tokio::spawn(connection);
        let request = Request::builder()
            .method(method)
            .uri(path)
            .header("host", "localhost")
            .body(Body::empty())
            .expect("a request");
        let response = sender.send_request(request).await.expect("a response");
        let status = response.status();
        let body = http_body_util::BodyExt::collect(response.into_body())
            .await
            .expect("a body")
            .to_bytes();
        (status, String::from_utf8_lossy(&body).into_owned())
    }

    /// Waits for the only session to be detached.
    async fn wait_for_detached(&self) {
        let deadline = Instant::now() + WAIT;
        loop {
            let sessions = self.manager.sessions(Instant::now() + WAIT).await;
            if sessions.len() == 1 && sessions[0].state == SessionState::Detached {
                return;
            }
            assert!(Instant::now() < deadline, "the session never went detached");
            tokio::time::sleep(Duration::from_millis(5)).await;
        }
    }
}

/// The next frame as JSON (`readFrame`).
pub(crate) async fn read_frame(client: &mut Client) -> Value {
    loop {
        let message = timeout(Duration::from_secs(10), client.next())
            .await
            .expect("a frame in time")
            .expect("an open socket")
            .expect("a message");
        if let Message::Text(text) = message {
            return serde_json::from_str(text.as_str()).expect("a JSON frame");
        }
    }
}

fn probes(trace: &[(&str, bool)]) -> Vec<TerminalShellProbe> {
    trace
        .iter()
        .map(|(path, found)| TerminalShellProbe {
            path: (*path).to_owned(),
            found: *found,
        })
        .collect()
}

fn probes_json(trace: &[(&str, bool)]) -> Value {
    Value::Array(
        trace
            .iter()
            .map(|(path, found)| serde_json::json!({"path": path, "found": found}))
            .collect(),
    )
}

/// Past the upgrade there is no status left, so an unknown session is a frame.
/// Go: `TestStream_UnknownSessionIsAnErrorFrame`
#[tokio::test]
async fn stream_unknown_session_is_an_error_frame() {
    let server = Server::new().await;
    let mut client = server.dial("sessionId=no-such-session").await;
    let frame = read_frame(&mut client).await;
    assert_eq!(frame["type"], "error");
    assert_eq!(frame["code"], "session_not_found");
}

/// A stranger is refused, a takeover wins, the displaced client is told why, and its retry
/// with the stale ID gets that reason back.
/// Go: `TestStream_AttachFencingOverRealSockets`
#[tokio::test]
async fn stream_attach_fencing_over_real_sockets() {
    let server = Server::new().await;
    let mut first = server
        .dial(&format!("containerId={CONTAINER}&cols=80&rows=24"))
        .await;
    let session_id = server.deliver_started().await;
    let started = read_frame(&mut first).await;
    assert_eq!(started["type"], "started", "{started}");
    let first_attachment = started["attachmentId"]
        .as_str()
        .expect("an attachment")
        .to_owned();

    let mut second = server.dial(&format!("sessionId={session_id}")).await;
    let refused = read_frame(&mut second).await;
    assert_eq!(refused["code"], "already_attached", "{refused}");

    let mut third = server
        .dial(&format!(
            "sessionId={session_id}&takeover=true&cols=80&rows=24"
        ))
        .await;
    let attached = read_frame(&mut third).await;
    assert_eq!(attached["type"], "attached", "{attached}");

    let displaced = read_frame(&mut first).await;
    assert_eq!(displaced["type"], "exit", "{displaced}");
    assert_eq!(displaced["reason"], "superseded");

    let mut retry = server
        .dial(&format!(
            "sessionId={session_id}&previousAttachmentId={first_attachment}"
        ))
        .await;
    let told = read_frame(&mut retry).await;
    assert_eq!(told["type"], "error", "{told}");
    assert_eq!(told["code"], "superseded");
}

/// A client naming the attachment it holds replaces itself, with no claim.
/// Go: `TestStream_SameClientReconnectIsAdmittedWithoutTakeover`
#[tokio::test]
async fn stream_same_client_reconnect_is_admitted_without_takeover() {
    let server = Server::new().await;
    let mut first = server
        .dial(&format!("containerId={CONTAINER}&cols=80&rows=24"))
        .await;
    let session_id = server.deliver_started().await;
    let started = read_frame(&mut first).await;
    assert_eq!(started["type"], "started");
    let mut second = server
        .dial(&format!(
            "sessionId={session_id}&previousAttachmentId={}&cols=80&rows=24",
            started["attachmentId"].as_str().expect("an attachment")
        ))
        .await;
    let attached = read_frame(&mut second).await;
    assert_eq!(attached["type"], "attached", "{attached}");
    assert_ne!(attached["attachmentId"], started["attachmentId"]);
}

/// The started frame carries the probe trace, and a resume is told the same.
/// Go: `TestStream_ShellProbeTraceSurvivesAResume`
#[tokio::test]
async fn stream_shell_probe_trace_survives_a_resume() {
    const TRACE: &[(&str, bool)] = &[("/bin/bash", false), ("/bin/sh", true)];
    let server = Server::new().await;
    let mut first = server
        .dial(&format!("containerId={CONTAINER}&cols=80&rows=24"))
        .await;
    let session_id = server
        .deliver(MessageType::TerminalStarted, |session_id| {
            TerminalStartedPayload {
                session_id: session_id.to_owned(),
                shell: "/bin/sh".to_owned(),
                tried: probes(TRACE),
            }
        })
        .await;
    let started = read_frame(&mut first).await;
    assert_eq!(started["type"], "started");
    assert_eq!(started["custom"], false);
    assert_eq!(started["tried"], probes_json(TRACE));
    let mut second = server
        .dial(&format!(
            "sessionId={session_id}&previousAttachmentId={}&cols=80&rows=24",
            started["attachmentId"].as_str().expect("an attachment")
        ))
        .await;
    let attached = read_frame(&mut second).await;
    assert_eq!(attached["type"], "attached");
    assert_eq!(attached["custom"], false);
    assert_eq!(attached["tried"], probes_json(TRACE));
}

/// A session started with its own command says so, on a resume too, with no trace.
/// Go: `TestStream_CustomCommandIsMarkedCustom`
#[tokio::test]
async fn stream_custom_command_is_marked_custom() {
    let server = Server::new().await;
    let mut first = server
        .dial(&format!(
            "containerId={CONTAINER}&cmd=%2Fbin%2Fash&cols=80&rows=24"
        ))
        .await;
    let session_id = server
        .deliver(MessageType::TerminalStarted, |session_id| {
            TerminalStartedPayload {
                session_id: session_id.to_owned(),
                shell: "/bin/ash".to_owned(),
                tried: Vec::new(),
            }
        })
        .await;
    let started = read_frame(&mut first).await;
    assert_eq!(started["type"], "started");
    assert_eq!(started["custom"], true);
    assert!(started.get("tried").is_none(), "{started}");
    let mut second = server
        .dial(&format!(
            "sessionId={session_id}&previousAttachmentId={}&cols=80&rows=24",
            started["attachmentId"].as_str().expect("an attachment")
        ))
        .await;
    let attached = read_frame(&mut second).await;
    assert_eq!(attached["type"], "attached");
    assert_eq!(attached["custom"], true);
    assert!(attached.get("tried").is_none(), "{attached}");
}

/// When no candidate starts, the error frame lists every one tried.
/// Go: `TestStream_ShellNotFoundCarriesTheProbeTrace`
#[tokio::test]
async fn stream_shell_not_found_carries_the_probe_trace() {
    const TRACE: &[(&str, bool)] = &[("/bin/bash", false), ("/bin/sh", false)];
    let server = Server::new().await;
    let mut client = server
        .dial(&format!("containerId={CONTAINER}&cols=80&rows=24"))
        .await;
    server
        .deliver(MessageType::TerminalEnd, |session_id| TerminalEndPayload {
            session_id: session_id.to_owned(),
            reason: "shell_not_found".to_owned(),
            code: ErrorCode::ShellNotFound,
            message: "tried /bin/bash, /bin/sh: not found".to_owned(),
            tried: probes(TRACE),
            ..TerminalEndPayload::default()
        })
        .await;
    let frame = read_frame(&mut client).await;
    assert_eq!(frame["type"], "error");
    assert_eq!(frame["code"], ErrorCode::ShellNotFound.as_str());
    assert_eq!(frame["tried"], probes_json(TRACE));
}

/// A socket whose peer went silent is noticed, and the session survives it, detached.
/// Go: `TestStream_ReadDeadlineDetachesWithoutEnding`
#[tokio::test]
async fn stream_read_deadline_detaches_without_ending() {
    let server = Server::with_read_deadline(Duration::from_millis(150)).await;
    let mut client = server
        .dial(&format!("containerId={CONTAINER}&cols=80&rows=24"))
        .await;
    server.deliver_started().await;
    let started = read_frame(&mut client).await;
    assert_eq!(started["type"], "started");
    server.wait_for_detached().await;
}

/// The request is recorded before the session is touched: a record that cannot be written
/// leaves it running, and the caller is told.
/// Go: `TestEndSession_AuditFailureChangesNothing`
#[tokio::test]
async fn end_session_audit_failure_changes_nothing() {
    let server = Server::new().await;
    server.auditor.fail_next("terminal.end_requested", u32::MAX);
    let mut client = server
        .dial(&format!("containerId={CONTAINER}&cols=80&rows=24"))
        .await;
    let session_id = server.deliver_started().await;
    assert_eq!(read_frame(&mut client).await["type"], "started");
    let (status, _) = server
        .call("DELETE", &format!("/api/terminal/sessions/{session_id}"))
        .await;
    assert_eq!(status, StatusCode::INTERNAL_SERVER_ERROR);
    let sessions = server.manager.sessions(Instant::now() + WAIT).await;
    assert!(
        sessions.len() == 1 && sessions[0].state == SessionState::Attached,
        "{sessions:?}"
    );
}

/// A live session is listed with the facts an operator needs, under the published keys, and no
/// output.
/// Go: `TestListSessions_ReportsLiveSessions`
#[tokio::test]
async fn list_sessions_reports_live_sessions() {
    let server = Server::new().await;
    let mut client = server
        .dial(&format!("containerId={CONTAINER}&cols=80&rows=24"))
        .await;
    server.deliver_started().await;
    assert_eq!(read_frame(&mut client).await["type"], "started");
    let (status, body) = server.call("GET", "/api/terminal/sessions").await;
    assert_eq!(status, StatusCode::OK);
    let list: Value = serde_json::from_str(&body).expect("a list");
    assert_eq!(list["total"], 1, "{list}");
    let item = &list["items"][0];
    for key in [
        "sessionId",
        "containerId",
        "containerName",
        "nodeId",
        "agentId",
        "owner",
        "state",
        "shell",
        "startedAt",
        "lastInputAt",
        "attachedAt",
        "attachCount",
    ] {
        assert!(
            item.get(key).is_some(),
            "listed session lacks {key}: {item}"
        );
    }
    for key in ["source", "actor"] {
        assert!(item["owner"].get(key).is_some(), "owner lacks {key}");
    }
    assert!(item["sessionId"].as_str().is_some_and(|id| !id.is_empty()));
    assert_eq!(item["containerId"], CONTAINER);
    assert_eq!(item["containerName"], CONTAINER);
    assert_eq!(item["agentId"], AGENT);
    assert_eq!(item["nodeId"], NODE);
    assert_eq!(item["state"], "attached");
    assert_eq!(item["shell"], SHELL);
    assert_eq!(item["attachCount"], 1);
    assert!(item.get("detachedAt").is_none(), "{item}");
}

/// A detached session keeps when it was last attached and says when it was detached.
/// Go: `TestListSessions_ReportsDetachedSessions`
#[tokio::test]
async fn list_sessions_reports_detached_sessions() {
    let server = Server::new().await;
    let mut client = server
        .dial(&format!("containerId={CONTAINER}&cols=80&rows=24"))
        .await;
    server.deliver_started().await;
    assert_eq!(read_frame(&mut client).await["type"], "started");
    drop(client);
    server.wait_for_detached().await;
    let detached = server
        .manager
        .sessions(Instant::now() + WAIT)
        .await
        .remove(0);
    assert!(detached.attached_at.is_some());
    assert!(detached.detached_at.is_some());
}

/// The end route records the request against the container, then ends the session: 204, and
/// the row (`verifyTerminalEndRequestedAudit`, the route's audit-coverage row).
#[tokio::test]
pub(crate) async fn end_session_records_the_request_and_ends() {
    let server = Server::new().await;
    let _client = server
        .dial(&format!("containerId={CONTAINER}&cols=80&rows=24"))
        .await;
    let mut session_id = String::new();
    wait_for(WAIT, "the session to register", || {
        match server.hub.registered().into_iter().next() {
            Some(id) => {
                session_id = id;
                true
            }
            None => false,
        }
    })
    .await;
    let (status, _) = server
        .call("DELETE", &format!("/api/terminal/sessions/{session_id}"))
        .await;
    assert_eq!(status, StatusCode::NO_CONTENT);
    let row = server
        .auditor
        .last_of("terminal.end_requested")
        .expect("a terminal.end_requested row");
    assert_eq!(row.target_id, CONTAINER);
    assert_eq!(row.actor, "admin");
    assert_eq!(row.result, crate::audit::AuditResult::Success);
    wait_for(WAIT, "the stop to reach the agent", || {
        server
            .hub
            .send_waits()
            .iter()
            .any(crate::terminal::tests::is_stop)
    })
    .await;
}

/// The browser's frames decode as `json.Unmarshal` decodes them into a `clientFrame` (the
/// answers are Go's, from the portgen run named in docs/internal/history/rust-port.md).
#[test]
fn client_frames_decode_as_go_decodes_them() {
    let frame = |kind: &str, data: Option<&[u8]>, cols: u16, rows: u16| ClientFrame {
        kind: kind.to_owned(),
        data: data.map(<[u8]>::to_vec),
        cols,
        rows,
    };
    for (input, want) in [
        (
            r#"{"type":"stdin","data":"bHM="}"#,
            Some(frame("stdin", Some(b"ls"), 0, 0)),
        ),
        (
            r#"{"type":"resize","cols":100,"rows":40}"#,
            Some(frame("resize", None, 100, 40)),
        ),
        (r#"{"TYPE":"ping"}"#, Some(frame("ping", None, 0, 0))),
        (r#"{"type":"a","type":"b"}"#, Some(frame("b", None, 0, 0))),
        (
            r#"{"type":null,"other":[1,{"x":2}]}"#,
            Some(frame("", None, 0, 0)),
        ),
        ("null", Some(frame("", None, 0, 0))),
        (r#"{"data":[104,105]}"#, Some(frame("", Some(b"hi"), 0, 0))),
        (r#"{"data":""}"#, Some(frame("", Some(b""), 0, 0))),
        (r#"{"cols":65535}"#, Some(frame("", None, 65535, 0))),
        (r#"{"cols":65536}"#, None),
        (r#"{"cols":-1}"#, None),
        (r#"{"cols":1.5}"#, None),
        (r#"{"cols":1e2}"#, None),
        (r#"{"cols":"80"}"#, None),
        (r#"{"type":1}"#, None),
        (r#"{"data":"not base64!"}"#, None),
        (r#"{"data":"bHM"}"#, None),
        (r#"{"data":[256]}"#, None),
        ("[]", None),
        (r#""stdin""#, None),
        ("{} {}", None),
        ("{", None),
        (r#"{"data":[null,1]}"#, Some(frame("", Some(&[0, 1]), 0, 0))),
        (r#"{"data":"bH\nM="}"#, Some(frame("", Some(b"ls"), 0, 0))),
        (r#"{"ſtdin":1,"tyPe":"x"}"#, Some(frame("x", None, 0, 0))),
    ] {
        assert_eq!(decode_client_frame(input.as_bytes()), want, "{input}");
    }
}

/// A `stdin` frame from the browser reaches the agent, and a `ping` is answered with a pong.
#[tokio::test]
async fn stream_forwards_stdin_and_answers_ping() {
    let server = Server::new().await;
    let mut client = server
        .dial(&format!("containerId={CONTAINER}&cols=80&rows=24"))
        .await;
    server.deliver_started().await;
    assert_eq!(read_frame(&mut client).await["type"], "started");
    client
        .send(Message::text(r#"{"type":"stdin","data":"bHM="}"#))
        .await
        .expect("a stdin frame");
    client
        .send(Message::text(r#"{"type":"ping"}"#))
        .await
        .expect("a ping frame");
    assert_eq!(read_frame(&mut client).await["type"], "pong");
    wait_for(WAIT, "the input to reach the agent", || {
        server.hub.send_waits().iter().any(|envelope| {
            envelope.message_type == MessageType::TerminalInput
                && envelope
                    .payload::<runhold_protocol::wire::TerminalInputPayload>()
                    .is_ok_and(|payload| payload.data.as_deref() == Some(b"ls".as_slice()))
        })
    })
    .await;
}

/// A frame Go's decoder refuses closes the socket 1007, as `wsjson.Read` closes it, and only
/// detaches the session.
#[tokio::test]
async fn stream_undecodable_frame_closes_1007_and_detaches() {
    let server = Server::new().await;
    let mut client = server
        .dial(&format!("containerId={CONTAINER}&cols=80&rows=24"))
        .await;
    server.deliver_started().await;
    assert_eq!(read_frame(&mut client).await["type"], "started");
    client
        .send(Message::text(r#"{"type":"resize","cols":"wide"}"#))
        .await
        .expect("a frame");
    let close = loop {
        match timeout(Duration::from_secs(5), client.next())
            .await
            .expect("a close in time")
        {
            Some(Ok(Message::Close(frame))) => break frame,
            Some(Ok(_)) => {}
            other => panic!("socket ended without a close: {other:?}"),
        }
    };
    let close = close.expect("a close frame");
    assert_eq!(u16::from(close.code), 1007);
    assert_eq!(close.reason.as_str(), "failed to unmarshal JSON");
    server.wait_for_detached().await;
}

/// The browser's own close is answered with its echo, as `wsjson.Read` (coder/websocket) answers
/// it inside the read, so a detach ends with a clean close (1000 and its reason) rather than the
/// browser's 1006; the session is only detached (the QA round of M5 phase 13).
#[tokio::test]
async fn stream_browser_close_is_echoed_and_detaches() {
    let server = Server::new().await;
    let mut client = server
        .dial(&format!("containerId={CONTAINER}&cols=80&rows=24"))
        .await;
    server.deliver_started().await;
    assert_eq!(read_frame(&mut client).await["type"], "started");
    client
        .send(Message::Close(Some(
            tokio_tungstenite::tungstenite::protocol::CloseFrame {
                code: tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode::Normal,
                reason: "bye".into(),
            },
        )))
        .await
        .expect("the close");
    let echo = loop {
        match timeout(Duration::from_secs(5), client.next())
            .await
            .expect("an echo in time")
        {
            Some(Ok(Message::Close(frame))) => break frame,
            Some(Ok(_)) => {}
            other => panic!("socket ended without echoing the close: {other:?}"),
        }
    };
    let echo = echo.expect("a close frame");
    assert_eq!(u16::from(echo.code), 1000);
    assert_eq!(echo.reason.as_str(), "bye");
    server.wait_for_detached().await;
}

/// The routes refuse before the upgrade when terminals are off: 403 `terminal_disabled`, and an
/// empty list.
#[tokio::test]
async fn disabled_terminals_are_refused_before_the_upgrade() {
    let db = crate::db::testing::memory().await;
    let manager = Manager::new(
        db,
        Arc::new(FakeHub::default()),
        Arc::new(FakeAuditor::default()),
        None,
        Terminal {
            enabled: false,
            ..crate::config::ControllerConfig::default().terminal
        },
        test_clock(),
        Arc::new(Noop),
    );
    let handler = Handler::new(manager, Tracker::new());
    let mut request = Request::get("/api/stream/terminal?containerId=c1")
        .body(Body::empty())
        .expect("a request");
    let refused = handler.connect(Some(&admin()), &mut request);
    assert_eq!(refused.status(), StatusCode::FORBIDDEN);
    let ended = handler.end(Some(&admin()), "s1").await;
    assert_eq!(ended.status(), StatusCode::FORBIDDEN);
    let listed = handler.list().await;
    assert_eq!(listed.status(), StatusCode::OK);
    let body = http_body_util::BodyExt::collect(listed.into_body())
        .await
        .expect("a body")
        .to_bytes();
    assert_eq!(body.as_ref(), b"{\"items\":[],\"total\":0}\n");
}
