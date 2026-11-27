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

//! The WebSocket to the controller: the dial, the serialized writer and the envelope reader.
//!
//! The agent dials TCP and TLS itself, through the same rustls configuration enrollment uses,
//! and hands the stream to tungstenite's client handshake. No proxy is consulted, as Go's
//! `http.Transport` built without one.

use std::sync::Arc;

use clock::Clock;
use futures_util::stream::{SplitSink, SplitStream};
use futures_util::{SinkExt as _, StreamExt as _};
use runhold_docker::CallContext;
use runhold_protocol::go_json::{self, GoTime};
use runhold_protocol::wire::{Envelope, MAX_MESSAGE_BYTES, Message};
use rustls::ClientConfig;
use rustls::pki_types::ServerName;
use tokio::io::{AsyncRead, AsyncWrite};
use tokio::net::TcpStream;
use tokio_rustls::TlsConnector;
use tokio_tungstenite::WebSocketStream;
use tokio_tungstenite::tungstenite::client::IntoClientRequest as _;
use tokio_tungstenite::tungstenite::http::{HeaderValue, Uri, header};
use tokio_tungstenite::tungstenite::protocol::WebSocketConfig;
use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;
use tokio_tungstenite::tungstenite::{Error as WsError, Message as WsMessage};

use crate::outbound::{Outbound, SendError};

/// The stream under the WebSocket: TCP, or TLS over it.
pub(super) trait Io: AsyncRead + AsyncWrite + Unpin + Send {}

impl<T: AsyncRead + AsyncWrite + Unpin + Send> Io for T {}

pub(super) type Socket = WebSocketStream<Box<dyn Io>>;

/// The agent's credential on the connect request; its text never reaches a log.
#[derive(Clone)]
pub(super) struct Bearer(String);

impl Bearer {
    pub(super) fn new(agent_id: &str, token: &str) -> Self {
        Self(format!("Bearer {agent_id}:{token}"))
    }
}

impl std::fmt::Debug for Bearer {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.write_str("Bearer(..)")
    }
}

/// Where and as whom to connect.
#[derive(Debug, Clone)]
pub(super) struct Dial {
    /// `controller.url` with `/api/agents/connect`.
    pub(super) url: String,
    pub(super) bearer: Bearer,
    pub(super) tls: Arc<ClientConfig>,
}

/// Runs `future` until `cx` ends.
async fn within<T>(
    cx: &CallContext,
    future: impl Future<Output = Result<T, String>>,
) -> Result<T, String> {
    tokio::select! {
        why = cx.done() => Err(why.to_string()),
        result = future => result,
    }
}

/// Dials the controller and completes the handshake, every read capped at
/// `MAX_MESSAGE_BYTES` from the first byte.
pub(super) async fn dial(cx: &CallContext, target: &Dial) -> Result<Socket, String> {
    let uri: Uri = target
        .url
        .parse()
        .map_err(|error| format!("parse {:?}: {error}", target.url))?;
    let tls = match uri.scheme_str() {
        Some("ws" | "http") => false,
        Some("wss" | "https") => true,
        other => return Err(format!("unexpected url scheme: {:?}", other.unwrap_or(""))),
    };
    let host = uri
        .host()
        .ok_or_else(|| format!("no host in {:?}", target.url))?;
    let bare_host = host.trim_start_matches('[').trim_end_matches(']');
    let tcp_port = uri.port_u16().unwrap_or(if tls { 443 } else { 80 });
    // tungstenite names the WebSocket schemes only.
    let ws_url = match uri.scheme_str() {
        Some("https") => target.url.replacen("https://", "wss://", 1),
        Some("http") => target.url.replacen("http://", "ws://", 1),
        _ => target.url.clone(),
    };
    let mut request = ws_url
        .into_client_request()
        .map_err(|error| format!("build request: {error}"))?;
    let mut bearer = HeaderValue::from_str(&target.bearer.0)
        .map_err(|_| "the agent credential is not a valid header value".to_owned())?;
    bearer.set_sensitive(true);
    request.headers_mut().insert(header::AUTHORIZATION, bearer);

    let tcp = within(cx, async {
        TcpStream::connect((bare_host, tcp_port))
            .await
            .map_err(|error| format!("dial tcp {host}:{tcp_port}: {error}"))
    })
    .await?;
    let stream: Box<dyn Io> = if tls {
        let name = ServerName::try_from(bare_host.to_owned()).map_err(|error| error.to_string())?;
        let connector = TlsConnector::from(Arc::clone(&target.tls));
        Box::new(
            within(cx, async {
                connector
                    .connect(name, tcp)
                    .await
                    .map_err(|error| format!("tls: {error}"))
            })
            .await?,
        )
    } else {
        Box::new(tcp)
    };
    let config = WebSocketConfig::default()
        .max_message_size(Some(MAX_MESSAGE_BYTES))
        .max_frame_size(Some(MAX_MESSAGE_BYTES));
    let (socket, _response) = within(cx, async {
        tokio_tungstenite::client_async_with_config(request, stream, Some(config))
            .await
            .map_err(|error| error.to_string())
    })
    .await?;
    Ok(socket)
}

/// The one writer of a session: every message is written whole, one at a time, and fails once
/// the session ends.
pub(super) struct Writer {
    sink: tokio::sync::Mutex<SplitSink<Socket, WsMessage>>,
    cx: CallContext,
    clock: Arc<dyn Clock>,
}

impl Writer {
    pub(super) fn new(
        sink: SplitSink<Socket, WsMessage>,
        cx: CallContext,
        clock: Arc<dyn Clock>,
    ) -> Arc<Self> {
        Arc::new(Self {
            sink: tokio::sync::Mutex::new(sink),
            cx,
            clock,
        })
    }

    /// Writes `message` in an envelope with `id`, as Go's `wsjson.Write`: the JSON and a newline.
    async fn write(&self, id: String, message: Message) -> Result<(), SendError> {
        let marshal =
            |error: &dyn std::fmt::Display| SendError(format!("marshal payload: {error}"));
        let payload = message.to_raw_value().map_err(|error| marshal(&error))?;
        let envelope = Envelope {
            message_type: message.message_type(),
            id,
            ts: GoTime::utc(self.clock.now()),
            payload,
        };
        let mut text = go_json::to_string(&envelope).map_err(|error| marshal(&error))?;
        text.push('\n');
        let written = tokio::select! {
            why = self.cx.done() => Err(why.to_string()),
            written = async {
                let mut sink = self.sink.lock().await;
                sink.send(WsMessage::text(text)).await.map_err(|error| error.to_string())
            } => written,
        };
        written.map_err(|error| SendError(format!("write envelope: {error}")))
    }

    /// Sends each message in an envelope of its own, with a fresh version 4 UUID.
    pub(super) fn outbound(self: &Arc<Self>) -> Outbound {
        let writer = Arc::clone(self);
        Outbound::new(move |message| {
            let writer = Arc::clone(&writer);
            Box::pin(async move {
                writer
                    .write(uuid::Uuid::new_v4().to_string(), message)
                    .await
            })
        })
    }

    /// Sends in envelopes carrying `id`, which is how the controller pairs a reply with its
    /// request.
    pub(super) fn reply_to(self: &Arc<Self>, id: &str) -> Outbound {
        let (writer, id) = (Arc::clone(self), id.to_owned());
        Outbound::new(move |message| {
            let (writer, id) = (Arc::clone(&writer), id.clone());
            Box::pin(async move { writer.write(id, message).await })
        })
    }
}

/// What the read side yields.
pub(super) enum Read {
    /// An envelope.
    Envelope(Box<Envelope>),
    /// The session ended without a fault: a close frame, or `cx` ended.
    Closed,
    /// The controller refused the session with a 1008 close frame (M7 decision 1): its hello
    /// was not at the protocol version the controller speaks. The reason is the frame's.
    Refused(String),
}

/// The next envelope. A message that is not a JSON text envelope ends the session, as Go's
/// `wsjson.Read`; a close is not a fault.
pub(super) async fn read(
    cx: &CallContext,
    stream: &mut SplitStream<Socket>,
) -> Result<Read, String> {
    loop {
        let next = tokio::select! {
            _ = cx.done() => return Ok(Read::Closed),
            next = stream.next() => next,
        };
        match next {
            Some(Ok(WsMessage::Close(Some(frame)))) if frame.code == CloseCode::Policy => {
                return Ok(Read::Refused(frame.reason.as_str().to_owned()));
            }
            None | Some(Ok(WsMessage::Close(_)) | Err(WsError::ConnectionClosed)) => {
                return Ok(Read::Closed);
            }
            Some(Ok(WsMessage::Text(text))) => {
                return serde_json::from_str(text.as_str())
                    .map(|envelope| Read::Envelope(Box::new(envelope)))
                    .map_err(|error| format!("read: failed to unmarshal JSON: {error}"));
            }
            Some(Ok(WsMessage::Binary(_))) => {
                return Err("read: expected text message but got binary".to_owned());
            }
            Some(Ok(WsMessage::Ping(_) | WsMessage::Pong(_) | WsMessage::Frame(_))) => {}
            Some(Err(error)) => return Err(format!("read: {error}")),
        }
    }
}
