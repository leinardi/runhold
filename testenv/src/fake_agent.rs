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

//! A scripted protocol-1 agent: it enrolls through the API, connects to
//! `/api/agents/connect` with its `agentId:token` bearer, and sends what a test tells it to,
//! built from the Go reference envelopes in `testenv/fixtures/wire/message/`. It answers every
//! `ping` with a `pong` under the ping's envelope id, as the Go agent does
//! (`internal/transport/agent/client.go`, `handlePing`), and records every envelope it receives.

use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use futures_util::SinkExt as _;
use futures_util::stream::{SplitSink, StreamExt as _};
use jiff::Timestamp;
use serde_json::{Map, Value};
use testenv_core::context::Context;
use testenv_core::envid::random_hex;
use testenv_core::redact::Secret;
use tokio::net::TcpStream;
use tokio::task::JoinHandle;
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::tungstenite::client::IntoClientRequest as _;
use tokio_tungstenite::tungstenite::http::HeaderValue;
use tokio_tungstenite::tungstenite::protocol::CloseFrame as WsCloseFrame;
use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;
use tokio_tungstenite::{MaybeTlsStream, WebSocketStream};

use crate::Error;
use crate::api::{Api, EnrollRequest, Enrollment};

/// The Go reference `hello`, `heartbeat` and `inventory.snapshot` envelopes.
const HELLO: &str = include_str!("../fixtures/wire/message/hello.json");
const HEARTBEAT: &str = include_str!("../fixtures/wire/message/heartbeat.json");
const INVENTORY_SNAPSHOT: &str = include_str!("../fixtures/wire/message/inventory.snapshot.json");

type Sink = SplitSink<WebSocketStream<MaybeTlsStream<TcpStream>>, Message>;

/// A connected fake agent.
pub struct FakeAgent {
    /// Its enrollment.
    pub enrollment: Enrollment,
    sink: Arc<tokio::sync::Mutex<Sink>>,
    received: Arc<Mutex<Vec<Value>>>,
    close_frame: Arc<Mutex<Option<CloseFrame>>>,
    reader: JoinHandle<()>,
}

/// The close frame the controller ended the session with: its code and reason.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct CloseFrame {
    /// The close code; 1008 for a refused hello.
    pub code: u16,
    /// The reason.
    pub reason: String,
}

impl std::fmt::Debug for FakeAgent {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("FakeAgent")
            .field("enrollment", &self.enrollment)
            .finish_non_exhaustive()
    }
}

/// A fresh envelope id: a random UUID version 4, as Go's `uuid.NewString`.
///
/// # Errors
///
/// No random source.
pub fn envelope_id() -> Result<String, Error> {
    let hex = random_hex(16).map_err(|error| Error::new(format!("random id: {error}")))?;
    let mut chars: Vec<char> = hex.chars().collect();
    chars[12] = '4';
    chars[16] = match chars[16] {
        '0' | '4' | '8' | 'c' => '8',
        '1' | '5' | '9' | 'd' => '9',
        '2' | '6' | 'a' | 'e' => 'a',
        _ => 'b',
    };
    let hex: String = chars.into_iter().collect();
    Ok(format!(
        "{}-{}-{}-{}-{}",
        &hex[..8],
        &hex[8..12],
        &hex[12..16],
        &hex[16..20],
        &hex[20..]
    ))
}

/// A Go reference envelope's payload.
///
/// # Errors
///
/// The fixture does not parse or has no object payload.
fn fixture_payload(fixture: &str) -> Result<Map<String, Value>, Error> {
    let envelope: Value = serde_json::from_str(fixture)
        .map_err(|error| Error::new(format!("parse wire fixture: {error}")))?;
    match envelope.get("payload") {
        Some(Value::Object(payload)) => Ok(payload.clone()),
        _ => Err(Error::new("wire fixture has no object payload")),
    }
}

/// The `hello` an agent on `hostname` sends: the reference payload (protocol 1, every field
/// present), with the values a healthy Linux agent outside a Swarm reports in place of the
/// generator's field names.
///
/// # Errors
///
/// The fixture does not parse.
pub fn hello_payload(hostname: &str) -> Result<Value, Error> {
    let mut payload = fixture_payload(HELLO)?;
    for (key, value) in [
        ("hostname", hostname),
        ("os", "linux"),
        ("arch", "amd64"),
        ("engineVersion", "27.5.1"),
        ("swarmRole", "none"),
        ("dockerError", ""),
        ("selfNodeId", ""),
        ("version", "fake-agent"),
    ] {
        payload.insert(key.to_owned(), Value::from(value));
    }
    Ok(Value::Object(payload))
}

/// The reference `heartbeat` payload, healthy and without its optional report: the generator's
/// placeholder report would describe Compose projects and a disk that do not exist.
///
/// # Errors
///
/// The fixture does not parse.
pub fn heartbeat_payload() -> Result<Value, Error> {
    let mut payload = fixture_payload(HEARTBEAT)?;
    payload.insert("dockerError".to_owned(), Value::from(""));
    payload.remove("report");
    Ok(Value::Object(payload))
}

/// The reference `inventory.snapshot` payload, collected now.
///
/// # Errors
///
/// The fixture does not parse.
pub fn inventory_snapshot_payload() -> Result<Value, Error> {
    let mut payload = fixture_payload(INVENTORY_SNAPSHOT)?;
    payload.insert(
        "collectedAt".to_owned(),
        Value::from(Timestamp::now().to_string()),
    );
    Ok(Value::Object(payload))
}

fn envelope(kind: &str, id: &str, payload: &Value) -> Value {
    serde_json::json!({
        "type": kind,
        "id": id,
        "ts": Timestamp::now().to_string(),
        "payload": payload,
    })
}

async fn send_on(sink: &tokio::sync::Mutex<Sink>, envelope: &Value) -> Result<(), Error> {
    sink.lock()
        .await
        .send(Message::text(envelope.to_string()))
        .await
        .map_err(|error| Error::new(format!("send {}: {error}", envelope["type"])))
}

impl FakeAgent {
    /// Enrolls through `api` with `bootstrap_token` as `request` describes, then connects.
    ///
    /// # Errors
    ///
    /// The enrollment or the WebSocket handshake failed, or `ctx` ended.
    pub async fn enroll_and_connect(
        ctx: &Context,
        api: &Api,
        bootstrap_token: &Secret,
        request: &EnrollRequest,
    ) -> Result<Self, Error> {
        let enrollment = api
            .enroll(ctx, bootstrap_token, request)
            .await
            .map_err(Error::new)?;
        Self::connect(ctx, api.base_url(), enrollment).await
    }

    /// Connects as the agent `enrollment` names to the controller at `base_url` (`http://`).
    ///
    /// # Errors
    ///
    /// The WebSocket handshake failed or `ctx` ended.
    pub async fn connect(
        ctx: &Context,
        base_url: &str,
        enrollment: Enrollment,
    ) -> Result<Self, Error> {
        let url = format!(
            "{}/api/agents/connect",
            base_url.replacen("http://", "ws://", 1)
        );
        let mut request = url
            .as_str()
            .into_client_request()
            .map_err(|error| Error::new(format!("connect request {url}: {error}")))?;
        let bearer = format!(
            "Bearer {}:{}",
            enrollment.agent_id,
            enrollment.agent_token.expose()
        );
        let value = HeaderValue::from_str(&bearer)
            .map_err(|_| Error::new("the agent token is not a header value"))?;
        request.headers_mut().insert("Authorization", value);
        let (socket, _) = ctx
            .run(tokio_tungstenite::connect_async(request))
            .await
            .map_err(|ended| Error::new(format!("connect {url}: {ended}")))?
            .map_err(|error| Error::new(format!("connect {url}: {error}")))?;
        let (sink, mut stream) = socket.split();
        let sink = Arc::new(tokio::sync::Mutex::new(sink));
        let received = Arc::new(Mutex::new(Vec::new()));
        let close_frame = Arc::new(Mutex::new(None));
        let reader = {
            let (sink, received, close_frame) = (
                Arc::clone(&sink),
                Arc::clone(&received),
                Arc::clone(&close_frame),
            );
            tokio::spawn(async move {
                while let Some(Ok(message)) = stream.next().await {
                    if let Message::Close(Some(frame)) = &message {
                        *close_frame.lock().unwrap_or_else(PoisonError::into_inner) =
                            Some(CloseFrame {
                                code: u16::from(frame.code),
                                reason: frame.reason.as_str().to_owned(),
                            });
                    }
                    let Message::Text(text) = message else {
                        continue;
                    };
                    let Ok(envelope) = serde_json::from_str::<Value>(text.as_str()) else {
                        continue;
                    };
                    if envelope["type"] == "ping" {
                        let pong = serde_json::json!({
                            "type": "pong",
                            "id": envelope["id"],
                            "ts": Timestamp::now().to_string(),
                            "payload": envelope["payload"],
                        });
                        let _ = send_on(&sink, &pong).await;
                    }
                    received
                        .lock()
                        .unwrap_or_else(PoisonError::into_inner)
                        .push(envelope);
                }
            })
        };
        Ok(Self {
            enrollment,
            sink,
            received,
            close_frame,
            reader,
        })
    }

    /// Sends one envelope of type `kind` with a fresh id.
    ///
    /// # Errors
    ///
    /// No random source for the id, or the socket refused the frame.
    pub async fn send(&self, kind: &str, payload: &Value) -> Result<(), Error> {
        send_on(&self.sink, &envelope(kind, &envelope_id()?, payload)).await
    }

    /// Sends the `hello` a Go agent on `hostname` sends.
    ///
    /// # Errors
    ///
    /// See [`FakeAgent::send`].
    pub async fn hello(&self, hostname: &str) -> Result<(), Error> {
        self.send("hello", &hello_payload(hostname)?).await
    }

    /// Sends the `hello` of an agent on `hostname` that speaks `protocol_version`: the
    /// controller refuses any but 1, with a 1008 close frame naming the version.
    ///
    /// # Errors
    ///
    /// See [`FakeAgent::send`].
    pub async fn hello_at(&self, hostname: &str, protocol_version: i64) -> Result<(), Error> {
        let mut payload = hello_payload(hostname)?;
        payload["protocolVersion"] = Value::from(protocol_version);
        self.send("hello", &payload).await
    }

    /// Sends the reference heartbeat.
    ///
    /// # Errors
    ///
    /// See [`FakeAgent::send`].
    pub async fn heartbeat(&self) -> Result<(), Error> {
        self.send("heartbeat", &heartbeat_payload()?).await
    }

    /// Sends the reference inventory snapshot, collected now.
    ///
    /// # Errors
    ///
    /// See [`FakeAgent::send`].
    pub async fn inventory_snapshot(&self) -> Result<(), Error> {
        self.send("inventory.snapshot", &inventory_snapshot_payload()?)
            .await
    }

    /// Every envelope received so far, in order.
    #[must_use]
    pub fn received(&self) -> Vec<Value> {
        self.received
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .clone()
    }

    /// The close frame the controller sent, once it has.
    #[must_use]
    pub fn close_frame(&self) -> Option<CloseFrame> {
        self.close_frame
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .clone()
    }

    /// Whether the socket has closed: the reader stops at the end of the stream.
    #[must_use]
    pub fn is_closed(&self) -> bool {
        self.reader.is_finished()
    }

    /// Closes the socket with 1000, as the agent does on shutdown, and returns the close frame the
    /// controller answered with.
    ///
    /// # Errors
    ///
    /// The close could not be sent, or the socket ended within `wait` without an answer: the
    /// controller dropped the connection instead of completing the handshake (1006).
    pub async fn close_normally(self, wait: Duration) -> Result<CloseFrame, Error> {
        let frame = WsCloseFrame {
            code: CloseCode::Normal,
            reason: "".into(),
        };
        self.sink
            .lock()
            .await
            .send(Message::Close(Some(frame)))
            .await
            .map_err(|error| Error::new(format!("send the close: {error}")))?;
        let mut reader = self.reader;
        if tokio::time::timeout(wait, &mut reader).await.is_err() {
            reader.abort();
        }
        self.close_frame
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .clone()
            .ok_or_else(|| Error::new("the controller did not answer the close"))
    }

    /// Closes the socket.
    pub async fn close(self) {
        let _ = self.sink.lock().await.close().await;
        self.reader.abort();
    }
}

#[cfg(test)]
mod tests {
    use super::{envelope_id, heartbeat_payload, hello_payload, inventory_snapshot_payload};

    /// An envelope id is a version 4 UUID.
    #[test]
    fn envelope_ids_are_uuid_v4() {
        for _ in 0..64 {
            let id = envelope_id().unwrap();
            let groups: Vec<&str> = id.split('-').collect();
            assert_eq!(
                groups.iter().map(|group| group.len()).collect::<Vec<_>>(),
                [8, 4, 4, 4, 12],
                "{id}"
            );
            assert!(groups[2].starts_with('4'), "{id}");
            assert!(groups[3].starts_with(['8', '9', 'a', 'b']), "{id}");
        }
    }

    /// The payloads come from the Go reference envelopes: the hello speaks the controller's
    /// protocol, version 1 since the reset (difference 9).
    #[test]
    fn payloads_come_from_the_go_fixtures() {
        let hello = hello_payload("manager-0").unwrap();
        assert_eq!(hello["hostname"], "manager-0");
        assert_eq!(hello["protocolVersion"], 1);
        assert!(heartbeat_payload().unwrap().is_object());
        let snapshot = inventory_snapshot_payload().unwrap();
        assert!(snapshot["collectedAt"].as_str().unwrap().ends_with('Z'));
    }
}
