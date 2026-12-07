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
 */

//! Go: `client_ping_test.go`'s ping tests, and a session against a fake controller.

use std::sync::{Arc, Mutex};
use std::time::Duration;

use futures_util::{SinkExt as _, StreamExt as _};
use runhold_docker::{CallContext, EngineInfo};
use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::{
    ActionRequestPayload, ActionStatus, ActionType, Envelope, HelloPayload, Message, MessageType,
    PingPayload,
};
use serde_json::value::RawValue;
use tokio::net::TcpListener;
use tokio_tungstenite::tungstenite::Message as WsMessage;
use tokio_tungstenite::tungstenite::handshake::server::{ErrorResponse, Request, Response};
use tokio_tungstenite::tungstenite::protocol::CloseFrame;
use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;

use super::{Endpoint, InFlight, Link, NoActions, handle_ping};
use crate::collector::Collector;
use crate::collector::tests::FakeDocker;
use crate::health::Probe;
use crate::outbound::Outbound;
use crate::test_support::{ServiceStreamer, sessions_over};

fn ping(id: &str, payload: &str) -> Envelope {
    Envelope {
        message_type: MessageType::Ping,
        id: id.to_owned(),
        ts: GoTime::default(),
        payload: Some(RawValue::from_string(payload.to_owned()).expect("raw JSON")),
    }
}

/// Go: `TestHandlePing_AnswersWithPongEchoingTheSendTime`
#[tokio::test]
async fn handle_ping_answers_with_pong_echoing_the_send_time() {
    let (reply, sent) = Outbound::recording(None);
    handle_ping(
        &ping("ping-1", r#"{"sentAt":"2026-09-04T10:00:00Z"}"#),
        &reply,
    )
    .await;
    let sent = sent.lock().expect("lock");
    assert_eq!(sent.len(), 1, "exactly one pong");
    let Message::Pong(pong) = &sent[0] else {
        panic!("replied with {:?}", sent[0].message_type());
    };
    assert_eq!(pong.sent_at.rfc3339_nano(), "2026-09-04T10:00:00Z");
}

/// Go: `TestHandlePing_AnswersEvenWhenThePayloadIsUnreadable`
#[tokio::test]
async fn handle_ping_answers_even_when_the_payload_is_unreadable() {
    let (reply, sent) = Outbound::recording(None);
    handle_ping(&ping("ping-2", r#""nonsense""#), &reply).await;
    let sent = sent.lock().expect("lock");
    assert_eq!(sent.len(), 1, "a pong despite the malformed payload");
    assert!(
        matches!(&sent[0], Message::Pong(pong) if *pong == PingPayload::default()),
        "{:?}",
        sent[0]
    );
}

fn tls() -> Arc<rustls::ClientConfig> {
    crate::tls::client_config(&crate::config::Tls {
        ca_file: std::path::PathBuf::new(),
        skip_verify: false,
    })
    .expect("TLS config")
}

/// What the fake controller saw on the upgrade.
#[derive(Debug, Default, Clone)]
struct Upgrade {
    path: String,
    authorization: Option<String>,
}

/// One session through a fake controller: it records the upgrade, then hands the socket to
/// `script`. Returns what the upgrade carried and the link's task.
async fn session<F, Fut>(script: F) -> (Upgrade, tokio::task::JoinHandle<()>, CallContext)
where
    F: FnOnce(tokio_tungstenite::WebSocketStream<tokio::net::TcpStream>) -> Fut + Send + 'static,
    Fut: Future<Output = ()> + Send,
{
    let listener = TcpListener::bind("127.0.0.1:0").await.expect("bind");
    let addr = listener.local_addr().expect("address");
    let seen = Arc::new(Mutex::new(Upgrade::default()));
    let server = {
        let seen = Arc::clone(&seen);
        tokio::spawn(async move {
            let (tcp, _) = listener.accept().await.expect("accept");
            let socket = tokio_tungstenite::accept_hdr_async(tcp, recorder(seen))
                .await
                .expect("upgrade");
            script(socket).await;
        })
    };
    let link = link_to(addr);
    let cx = CallContext::new();
    let running = {
        let cx = cx.clone();
        tokio::spawn(async move { link.run(&cx).await })
    };
    server.await.expect("the script ran");
    let upgrade = seen.lock().expect("lock").clone();
    (upgrade, running, cx)
}

/// A link to the fake controller at `addr`, over an engine that never answers.
fn link_to(addr: std::net::SocketAddr) -> Link {
    let probe = Probe::new(Arc::new(Unreachable));
    let clock: Arc<dyn clock::Clock> = Arc::new(clock::SystemClock);
    let collector = Collector::over(
        Arc::new(FakeDocker::default()),
        probe.clone(),
        Arc::clone(&clock),
    );
    Link::builder(
        Endpoint {
            controller_url: format!("ws://{addr}"),
            agent_id: "agent-1".to_owned(),
            token: "tok-1".to_owned(),
            tls: tls(),
        },
        HelloPayload {
            hostname: "host-a".to_owned(),
            ..HelloPayload::default()
        },
        probe,
        collector,
        Arc::new(NoActions),
        sessions_over(Arc::new(ServiceStreamer::default())),
        clock,
    )
    .build()
}

/// The upgrade callback, recording what the request carried.
#[expect(
    clippy::result_large_err,
    reason = "tungstenite's server callback returns its own error response"
)]
fn recorder(
    seen: Arc<Mutex<Upgrade>>,
) -> impl FnOnce(&Request, Response) -> Result<Response, ErrorResponse> {
    move |request: &Request, response: Response| {
        *seen.lock().expect("lock") = Upgrade {
            path: request.uri().path().to_owned(),
            authorization: request
                .headers()
                .get("authorization")
                .and_then(|value| value.to_str().ok())
                .map(str::to_owned),
        };
        Ok(response)
    }
}

/// An engine that never answers: the collector waits, the heartbeat reports Docker down.
struct Unreachable;

impl crate::health::EngineInfoSource for Unreachable {
    fn info<'call>(
        &'call self,
        _cx: &'call CallContext,
    ) -> futures_util::future::BoxFuture<'call, Result<EngineInfo, String>> {
        Box::pin(async { Err("connection refused".to_owned()) })
    }
}

/// The next text frame, as Go's `wsjson` wrote it: an envelope and a newline.
async fn next_envelope(
    socket: &mut tokio_tungstenite::WebSocketStream<tokio::net::TcpStream>,
) -> Envelope {
    loop {
        let frame = tokio::time::timeout(Duration::from_secs(5), socket.next())
            .await
            .expect("a frame in time")
            .expect("the socket is open")
            .expect("a frame");
        if let WsMessage::Text(text) = frame {
            assert!(text.as_str().ends_with("}\n"), "{text}");
            return serde_json::from_str(text.as_str()).expect("an envelope");
        }
    }
}

/// The session opens with the hello on `/api/agents/connect`, authorised as `agentId:token`,
/// then heartbeats at once; every envelope has its own version 4 UUID.
#[tokio::test]
async fn a_session_starts_with_the_hello_then_a_heartbeat() {
    let first = Arc::new(Mutex::new(Vec::new()));
    let (upgrade, running, cx) = {
        let first = Arc::clone(&first);
        session(move |mut socket| async move {
            for _ in 0..2 {
                let envelope = next_envelope(&mut socket).await;
                first.lock().expect("lock").push(envelope);
            }
        })
        .await
    };
    assert_eq!(upgrade.path, "/api/agents/connect");
    assert_eq!(
        upgrade.authorization.as_deref(),
        Some("Bearer agent-1:tok-1")
    );
    let first = first.lock().expect("lock").clone();
    assert_eq!(
        first
            .iter()
            .map(|envelope| envelope.message_type.clone())
            .collect::<Vec<_>>(),
        [MessageType::Hello, MessageType::Heartbeat]
    );
    let Message::Hello(hello) = first[0].message().expect("a hello") else {
        panic!("not a hello");
    };
    assert_eq!(hello.hostname, "host-a");
    for envelope in &first {
        let id = uuid::Uuid::parse_str(&envelope.id).expect("a UUID");
        assert_eq!(id.get_version_num(), 4);
    }
    assert_ne!(first[0].id, first[1].id);
    cx.cancel();
    running.await.expect("the link stops");
}

/// A ping is answered in an envelope carrying its ID; an action is answered by the executor,
/// with the request's ID; a type the agent does not handle is ignored.
#[tokio::test]
async fn a_session_answers_pings_and_actions_with_the_request_id() {
    let replies = Arc::new(Mutex::new(Vec::new()));
    let (_, running, cx) = {
        let replies = Arc::clone(&replies);
        session(move |mut socket| async move {
            let request = ActionRequestPayload {
                operation_id: "op-1".to_owned(),
                action: ActionType::from("container.restart"),
                target_id: "c1".to_owned(),
                ..ActionRequestPayload::default()
            };
            let frames = [
                ping("ping-1", r#"{"sentAt":"2026-09-04T10:00:00Z"}"#),
                Envelope::new(
                    MessageType::from("nonsense.type"),
                    "x-1".to_owned(),
                    GoTime::default(),
                    &serde_json::json!({}),
                )
                .expect("envelope"),
                Envelope::new(
                    MessageType::ActionRequest,
                    "req-1".to_owned(),
                    GoTime::default(),
                    &request,
                )
                .expect("envelope"),
            ];
            for frame in frames {
                let text = serde_json::to_string(&frame).expect("JSON");
                socket.send(WsMessage::text(text)).await.expect("send");
            }
            while replies.lock().expect("lock").len() < 2 {
                let envelope = next_envelope(&mut socket).await;
                if matches!(
                    envelope.message_type,
                    MessageType::Pong | MessageType::ActionResult
                ) {
                    replies.lock().expect("lock").push(envelope);
                }
            }
        })
        .await
    };
    let replies = replies.lock().expect("lock").clone();
    let pong = replies
        .iter()
        .find(|envelope| envelope.message_type == MessageType::Pong)
        .expect("a pong");
    assert_eq!(pong.id, "ping-1");
    let result = replies
        .iter()
        .find(|envelope| envelope.message_type == MessageType::ActionResult)
        .expect("a result");
    assert_eq!(result.id, "req-1");
    let Message::ActionResult(result) = result.message().expect("a result") else {
        panic!("not a result");
    };
    assert_eq!(result.operation_id, "op-1");
    assert_eq!(result.status, ActionStatus::Failure);
    assert_eq!(
        result.error.map(|error| error.message).as_deref(),
        Some("unknown action \"container.restart\"")
    );
    cx.cancel();
    running.await.expect("the link stops");
}

/// Finished action requests are reaped while the session runs: after many requests, the set holds
/// only the one still running and the latest.
#[tokio::test]
async fn finished_action_requests_do_not_accumulate() {
    let mut actions = InFlight::default();
    actions.spawn(std::future::pending());
    for _ in 0..100 {
        actions.spawn(async {});
        // Lets the request just spawned run to its end on this single-threaded runtime.
        tokio::task::yield_now().await;
    }
    assert_eq!(actions.len(), 2, "the running request and the latest");
}

/// A sink a test reads back.
#[derive(Clone, Default)]
struct Buffer(Arc<Mutex<Vec<u8>>>);

impl std::io::Write for Buffer {
    fn write(&mut self, payload: &[u8]) -> std::io::Result<usize> {
        self.0.lock().expect("lock").extend_from_slice(payload);
        Ok(payload.len())
    }

    fn flush(&mut self) -> std::io::Result<()> {
        Ok(())
    }
}

/// A controller shutting down closes with 1001: the agent logs the orderly end at info, reports
/// no transport fault, and dials again.
#[test]
fn a_controller_shutdown_is_an_orderly_end() {
    let buffer = Buffer::default();
    let log = crate::config::Log {
        format: crate::config::LogFormat::Json,
        level: crate::config::LogLevel::Info,
        include_time: false,
    };
    let dispatch = crate::logger::build(log, crate::logger::Output::new(buffer.clone(), None));
    let _guard = tracing_setup::testing::set_default(&dispatch);
    let runtime = tokio::runtime::Builder::new_current_thread()
        .enable_all()
        .build()
        .expect("a runtime");
    runtime.block_on(async {
        let listener = TcpListener::bind("127.0.0.1:0").await.expect("bind");
        let link = link_to(listener.local_addr().expect("address"));
        let cx = CallContext::new();
        let running = {
            let cx = cx.clone();
            tokio::spawn(async move { link.run(&cx).await })
        };
        let (tcp, _) = listener.accept().await.expect("accept");
        let mut socket = tokio_tungstenite::accept_async(tcp).await.expect("upgrade");
        let hello = next_envelope(&mut socket).await;
        assert_eq!(hello.message_type, MessageType::Hello);
        socket
            .close(Some(CloseFrame {
                code: CloseCode::Away,
                reason: "controller shutting down".into(),
            }))
            .await
            .expect("the close is sent");
        while socket.next().await.is_some() {}
        let (_tcp, _) = tokio::time::timeout(Duration::from_secs(10), listener.accept())
            .await
            .expect("the agent dials again")
            .expect("accept");
        cx.cancel();
        running.await.expect("the link stops");
    });
    let logged = String::from_utf8(buffer.0.lock().expect("lock").clone()).expect("UTF-8");
    let closed = logged
        .lines()
        .find(|line| line.contains("controller closed the session"))
        .unwrap_or_else(|| panic!("no orderly end logged: {logged}"));
    assert!(closed.contains(r#""level":"INFO""#), "{closed}");
    assert!(
        !logged.contains("agent transport disconnected"),
        "a shutdown is not a transport fault: {logged}"
    );
}

/// A controller that refuses the hello with 1008 (M7 decision 1) is logged at error with its
/// reason, and dialled again only after the backoff, as any other ended session.
#[test]
fn a_refused_session_is_logged_and_retried_after_the_backoff() {
    const REASON: &str = "protocol version 1 not supported; controller speaks 2";
    let buffer = Buffer::default();
    let log = crate::config::Log {
        format: crate::config::LogFormat::Json,
        level: crate::config::LogLevel::Info,
        include_time: false,
    };
    let dispatch = crate::logger::build(log, crate::logger::Output::new(buffer.clone(), None));
    let _guard = tracing_setup::testing::set_default(&dispatch);
    let runtime = tokio::runtime::Builder::new_current_thread()
        .enable_all()
        .build()
        .expect("a runtime");
    let gap = runtime.block_on(async {
        let listener = TcpListener::bind("127.0.0.1:0").await.expect("bind");
        let link = link_to(listener.local_addr().expect("address"));
        let cx = CallContext::new();
        let running = {
            let cx = cx.clone();
            tokio::spawn(async move { link.run(&cx).await })
        };
        let (tcp, _) = listener.accept().await.expect("accept");
        let mut socket = tokio_tungstenite::accept_async(tcp).await.expect("upgrade");
        let hello = next_envelope(&mut socket).await;
        assert_eq!(hello.message_type, MessageType::Hello);
        socket
            .close(Some(CloseFrame {
                code: CloseCode::Policy,
                reason: REASON.into(),
            }))
            .await
            .expect("the close is sent");
        while socket.next().await.is_some() {}
        let refused = tokio::time::Instant::now();
        let (_tcp, _) = tokio::time::timeout(Duration::from_secs(10), listener.accept())
            .await
            .expect("the agent dials again")
            .expect("accept");
        let gap = refused.elapsed();
        cx.cancel();
        running.await.expect("the link stops");
        gap
    });
    assert!(
        gap >= super::BACKOFF_MIN,
        "redialled after {gap:?}, before the {:?} backoff",
        super::BACKOFF_MIN
    );
    let logged = String::from_utf8(buffer.0.lock().expect("lock").clone()).expect("UTF-8");
    let refusal = logged
        .lines()
        .find(|line| line.contains("controller refused the session"))
        .unwrap_or_else(|| panic!("no refusal logged: {logged}"));
    assert!(refusal.contains(r#""level":"ERROR""#), "{refusal}");
    assert!(
        refusal.contains(&format!(r#""reason":"{REASON}""#)),
        "{refusal}"
    );
    assert!(
        !logged.contains("agent transport disconnected"),
        "a refusal is not a transport fault: {logged}"
    );
}
