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

//! The browser's WebSocket streams, as Go's `withTicket` and `websocket.Dial` reach them
//! (`test/integration/helpers_ticket_test.go`): a single-use ticket from
//! `POST /api/stream/tickets`, as the [`Api`]'s bearer when it has one, then the upgrade with the
//! ticket in its query, never a long-lived credential. A [`Stream`] reads and writes JSON frames:
//! the event stream's `logs.chunk`/`logs.end`/inventory envelopes, the terminal's
//! `started`/`stdout`/`exit` frames and the `stdin`/`resize` it sends.

use std::time::Duration;

use futures_util::{SinkExt as _, StreamExt as _};
use serde_json::Value;
use testenv_core::context::Context;
use testenv_core::redact::Secret;
use tokio::net::TcpStream;
use tokio_tungstenite::tungstenite::{Error as WsError, Message};
use tokio_tungstenite::{MaybeTlsStream, WebSocketStream};

use crate::api::Api;
use crate::wait::go_duration;

/// What a ticket opens, and the upgrade path that goes with it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Route {
    /// `GET /api/stream/events`.
    Events,
    /// `GET /api/stream/terminal?containerId=…`: a new session in a container.
    Terminal {
        /// The container.
        container_id: String,
    },
    /// `GET /api/stream/terminal?sessionId=…`: attach to a running session.
    TerminalSession {
        /// The session.
        session_id: String,
    },
}

impl Route {
    /// The body of `POST /api/stream/tickets` (`StreamTicketRequest`).
    #[must_use]
    pub fn ticket_request(&self) -> Value {
        match self {
            Self::Events => serde_json::json!({"route": "events"}),
            Self::Terminal { container_id } => {
                serde_json::json!({"route": "terminal", "containerId": container_id})
            }
            Self::TerminalSession { session_id } => {
                serde_json::json!({"route": "terminal", "sessionId": session_id})
            }
        }
    }

    /// The upgrade's path and the query the route itself needs.
    fn path_and_query(&self) -> (&'static str, Vec<(&'static str, String)>) {
        match self {
            Self::Events => ("/api/stream/events", Vec::new()),
            Self::Terminal { container_id } => (
                "/api/stream/terminal",
                vec![("containerId", container_id.clone())],
            ),
            Self::TerminalSession { session_id } => (
                "/api/stream/terminal",
                vec![("sessionId", session_id.clone())],
            ),
        }
    }

    /// The `ws://` URL of the upgrade on `api`, with `ticket` and `extra` query parameters
    /// (`cmd`, say), every value percent-encoded.
    ///
    /// # Errors
    ///
    /// The API's base URL does not parse.
    pub fn url(
        &self,
        api: &Api,
        ticket: &Secret,
        extra: &[(&str, &str)],
    ) -> Result<String, String> {
        let (path, query) = self.path_and_query();
        let base = api.base_url().replacen("http", "ws", 1);
        let mut url = reqwest::Url::parse(&format!("{base}{path}"))
            .map_err(|error| format!("parse {base}{path}: {error}"))?;
        {
            let mut pairs = url.query_pairs_mut();
            for (key, value) in &query {
                pairs.append_pair(key, value);
            }
            for (key, value) in extra {
                pairs.append_pair(key, value);
            }
            pairs.append_pair("ticket", ticket.expose());
        }
        Ok(url.into())
    }
}

/// Why an upgrade did not happen.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum DialError {
    /// The controller answered the upgrade with `status` and `body` (a 403 with an `apierr` body,
    /// say), as Go's `websocket.Dial` hands back the response.
    Refused {
        /// The status.
        status: u16,
        /// The body, as text.
        body: String,
    },
    /// Anything else: the ticket, the connection, the context.
    Failed(String),
}

impl std::fmt::Display for DialError {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        match self {
            Self::Refused { status, body } => {
                write!(formatter, "upgrade refused: {status}: {body}")
            }
            Self::Failed(why) => formatter.write_str(why),
        }
    }
}

impl From<DialError> for String {
    fn from(error: DialError) -> Self {
        error.to_string()
    }
}

/// One open stream.
#[derive(Debug)]
pub struct Stream {
    socket: WebSocketStream<MaybeTlsStream<TcpStream>>,
}

impl Api {
    /// Go's `withTicket`: issues a single-use ticket for `route`, as this API's bearer when it
    /// has one. The controller must answer 201.
    ///
    /// # Errors
    ///
    /// The request failed, answered other than 201, or carried no ticket.
    pub async fn stream_ticket(&self, ctx: &Context, route: &Route) -> Result<Secret, String> {
        #[derive(serde::Deserialize)]
        struct Ticket {
            ticket: String,
        }
        let ticket: Ticket = self
            .post_json(
                ctx,
                "/api/stream/tickets",
                Some(&route.ticket_request()),
                &[],
                201,
            )
            .await?;
        Ok(Secret::new(ticket.ticket))
    }
}

impl Stream {
    /// Opens `route` on `api` with a fresh ticket, `extra` query parameters added.
    ///
    /// # Errors
    ///
    /// [`DialError::Refused`] when the controller answered the upgrade with an HTTP status;
    /// [`DialError::Failed`] when the ticket could not be issued, the connection failed or `ctx`
    /// ended.
    pub async fn open(
        ctx: &Context,
        api: &Api,
        route: &Route,
        extra: &[(&str, &str)],
    ) -> Result<Self, DialError> {
        let ticket = api
            .stream_ticket(ctx, route)
            .await
            .map_err(DialError::Failed)?;
        let url = route.url(api, &ticket, extra).map_err(DialError::Failed)?;
        let shown = url.replace(ticket.expose(), "[redacted]");
        match ctx.run(tokio_tungstenite::connect_async(url)).await {
            Err(ended) => Err(DialError::Failed(format!("dial {shown}: {ended}"))),
            Ok(Ok((socket, _))) => Ok(Self { socket }),
            Ok(Err(WsError::Http(response))) => Err(DialError::Refused {
                status: response.status().as_u16(),
                body: response
                    .body()
                    .as_deref()
                    .map(|body| String::from_utf8_lossy(body).into_owned())
                    .unwrap_or_default(),
            }),
            Ok(Err(error)) => Err(DialError::Failed(format!("dial {shown}: {error}"))),
        }
    }

    /// Opens the event stream (`/api/stream/events`).
    ///
    /// # Errors
    ///
    /// See [`Stream::open`].
    pub async fn events(ctx: &Context, api: &Api) -> Result<Self, DialError> {
        Self::open(ctx, api, &Route::Events, &[]).await
    }

    /// Sends `value` as one text frame.
    ///
    /// # Errors
    ///
    /// The socket refused the frame.
    pub async fn send_json(&mut self, value: &Value) -> Result<(), String> {
        self.socket
            .send(Message::text(value.to_string()))
            .await
            .map_err(|error| format!("send {value}: {error}"))
    }

    /// The next JSON frame within `timeout`, or `None` once the peer has closed the stream.
    /// Pings and pongs are skipped; a binary frame is read as JSON as well.
    ///
    /// # Errors
    ///
    /// Nothing arrived within `timeout`, `ctx` ended, the socket failed, or a frame was not JSON.
    pub async fn next_json(
        &mut self,
        ctx: &Context,
        timeout: Duration,
    ) -> Result<Option<Value>, String> {
        self.next_before(ctx, tokio::time::Instant::now() + timeout)
            .await?
            .ok_or_else(|| format!("no frame within {}", go_duration(timeout)))
    }

    /// The next JSON frame before `deadline`: `Ok(None)` when the deadline came first,
    /// `Ok(Some(None))` when the peer closed.
    async fn next_before(
        &mut self,
        ctx: &Context,
        deadline: tokio::time::Instant,
    ) -> Result<Option<Option<Value>>, String> {
        let next = async {
            loop {
                let bytes = match self.socket.next().await {
                    None | Some(Ok(Message::Close(_))) => return Ok(None),
                    Some(Err(error)) => return Err(format!("read frame: {error}")),
                    Some(Ok(Message::Text(text))) => text.as_bytes().to_vec(),
                    Some(Ok(Message::Binary(bytes))) => bytes.to_vec(),
                    Some(Ok(_)) => continue,
                };
                return serde_json::from_slice(&bytes).map(Some).map_err(|error| {
                    format!("frame {:?}: {error}", String::from_utf8_lossy(&bytes))
                });
            }
        };
        match ctx.run(tokio::time::timeout_at(deadline, next)).await {
            Err(ended) => Err(format!("read frame: {ended}")),
            Ok(Err(_)) => Ok(None),
            Ok(Ok(frame)) => frame.map(Some),
        }
    }

    /// Reads frames until `pick` returns `Some` for one, within `timeout` overall, and returns
    /// what it picked; every frame read on the way is handed to `pick` first.
    ///
    /// # Errors
    ///
    /// The stream closed or failed first, `timeout` elapsed (with the number of frames read), or
    /// `ctx` ended.
    pub async fn read_until<T>(
        &mut self,
        ctx: &Context,
        timeout: Duration,
        mut pick: impl FnMut(&Value) -> Option<T>,
    ) -> Result<T, String> {
        let deadline = tokio::time::Instant::now() + timeout;
        let mut read = 0_usize;
        loop {
            let frame = match self.next_before(ctx, deadline).await {
                Err(error) => return Err(format!("{error} (after {read} frames)")),
                Ok(None) => {
                    return Err(format!(
                        "no frame picked within {} ({read} frames read)",
                        go_duration(timeout)
                    ));
                }
                Ok(Some(None)) => {
                    return Err(format!("the stream closed after {read} frames"));
                }
                Ok(Some(Some(frame))) => frame,
            };
            read += 1;
            if let Some(picked) = pick(&frame) {
                return Ok(picked);
            }
        }
    }

    /// Closes the stream with a normal close frame, without waiting for the peer's.
    pub async fn close(mut self) {
        let _ = self.socket.close(None).await;
    }
}

/// Go's encoding of a `[]byte` field (a terminal frame's `data`): standard base64, padded.
#[must_use]
pub fn encode_bytes(bytes: &[u8]) -> String {
    const ALPHABET: &[u8; 64] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut text = String::with_capacity(bytes.len().div_ceil(3) * 4);
    for chunk in bytes.chunks(3) {
        let triple = chunk.iter().enumerate().fold(0_u32, |acc, (index, byte)| {
            acc | u32::from(*byte) << (16 - 8 * index)
        });
        for index in 0..4 {
            if index <= chunk.len() {
                let sextet = (triple >> (18 - 6 * index)) & 0x3f;
                text.push(char::from(ALPHABET[sextet as usize]));
            } else {
                text.push('=');
            }
        }
    }
    text
}

/// Decodes a Go `[]byte` field: standard base64, padded.
///
/// # Errors
///
/// A character outside the alphabet or a length that is not a multiple of four.
pub fn decode_bytes(text: &str) -> Result<Vec<u8>, String> {
    let value = |byte: u8| -> Result<u32, String> {
        let sextet = match byte {
            b'A'..=b'Z' => byte - b'A',
            b'a'..=b'z' => byte - b'a' + 26,
            b'0'..=b'9' => byte - b'0' + 52,
            b'+' => 62,
            b'/' => 63,
            other => return Err(format!("base64 {text:?}: invalid byte {other:#04x}")),
        };
        Ok(u32::from(sextet))
    };
    if !text.len().is_multiple_of(4) {
        return Err(format!(
            "base64 {text:?}: length {} is not a multiple of 4",
            text.len()
        ));
    }
    let mut bytes = Vec::with_capacity(text.len() / 4 * 3);
    for quad in text.as_bytes().chunks(4) {
        let padding = quad.iter().rev().take_while(|byte| **byte == b'=').count();
        let mut triple = 0_u32;
        for (index, byte) in quad[..4 - padding].iter().enumerate() {
            triple |= value(*byte)? << (18 - 6 * index);
        }
        let [_, high, middle, low] = triple.to_be_bytes();
        bytes.extend_from_slice(&[high, middle, low][..3 - padding]);
    }
    Ok(bytes)
}

#[cfg(test)]
mod tests {
    use std::time::Duration;

    use futures_util::{SinkExt as _, StreamExt as _};
    use serde_json::json;
    use testenv_core::context::Context;
    use testenv_core::redact::Secret;
    use tokio::net::TcpListener;
    use tokio_tungstenite::tungstenite::Message;

    use super::{DialError, Route, Stream, decode_bytes, encode_bytes};
    use crate::api::Api;
    use crate::http_stub::{Response, StubServer};

    /// The ticket request and the upgrade URL say the route the way the controller reads them,
    /// every value percent-encoded and the ticket last.
    #[test]
    fn routes_say_their_ticket_and_url() {
        let api = Api::new("http://127.0.0.1:8080").unwrap();
        let ticket = Secret::new("t1");
        assert_eq!(Route::Events.ticket_request(), json!({"route": "events"}));
        assert_eq!(
            Route::Events.url(&api, &ticket, &[]).unwrap(),
            "ws://127.0.0.1:8080/api/stream/events?ticket=t1"
        );
        let terminal = Route::Terminal {
            container_id: "abc".to_owned(),
        };
        assert_eq!(
            terminal.ticket_request(),
            json!({"route": "terminal", "containerId": "abc"})
        );
        assert_eq!(
            terminal.url(&api, &ticket, &[("cmd", "echo a&b")]).unwrap(),
            "ws://127.0.0.1:8080/api/stream/terminal?containerId=abc&cmd=echo+a%26b&ticket=t1"
        );
        let attach = Route::TerminalSession {
            session_id: "s1".to_owned(),
        };
        assert_eq!(
            attach.ticket_request(),
            json!({"route": "terminal", "sessionId": "s1"})
        );
    }

    /// Go's `[]byte` base64 round-trips, padding included.
    #[test]
    fn bytes_round_trip_as_go_encodes_them() {
        for (bytes, text) in [
            (&b""[..], ""),
            (b"f", "Zg=="),
            (b"fo", "Zm8="),
            (b"foo", "Zm9v"),
            (b"exit\n", "ZXhpdAo="),
            (&[0xff, 0xfe, 0x00][..], "//4A"),
        ] {
            assert_eq!(encode_bytes(bytes), text);
            assert_eq!(decode_bytes(text).unwrap(), bytes);
        }
        assert!(decode_bytes("abc").is_err());
        assert!(decode_bytes("ab!=").is_err());
    }

    /// A refused ticket is a failure with the controller's answer.
    #[tokio::test]
    async fn a_refused_ticket_fails_the_dial() {
        let server = StubServer::start(|_| {
            Response::json(403, &json!({"code": "forbidden", "message": "forbidden"}))
        })
        .await
        .unwrap();
        let api = Api::new(&server.base_url()).unwrap();
        let error = Stream::events(&Context::background(), &api)
            .await
            .unwrap_err();
        assert!(
            matches!(&error, DialError::Failed(why) if why.contains("answered 403, want 201")),
            "{error}"
        );
    }

    /// An upgrade the server answers with a plain HTTP status is refused with that status and
    /// body; an accepted one reads JSON frames until the peer closes.
    #[tokio::test]
    async fn dials_reads_and_reports_refusals() {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let ws_port = listener.local_addr().unwrap().port();
        tokio::spawn(async move {
            let (stream, _) = listener.accept().await.unwrap();
            let mut socket = tokio_tungstenite::accept_async(stream).await.unwrap();
            let got = socket.next().await.unwrap().unwrap();
            socket
                .send(Message::text(
                    json!({"type": "echo", "got": got.to_text().unwrap()}).to_string(),
                ))
                .await
                .unwrap();
            socket
                .send(Message::text(json!({"type": "logs.end"}).to_string()))
                .await
                .unwrap();
            socket.close(None).await.unwrap();
        });
        // The ticket comes from the stub; the upgrade goes to the WebSocket listener, which is
        // where the stub's base URL would send it if both were one server.
        let tickets = StubServer::start(|_| {
            Response::json(
                201,
                &json!({"ticket": "t", "route": "events", "expiresAt": "2026-01-01T00:00:00Z"}),
            )
        })
        .await
        .unwrap();
        let ctx = Context::background();
        let api = Api::new(&tickets.base_url()).unwrap();
        let ticket = api.stream_ticket(&ctx, &Route::Events).await.unwrap();
        assert_eq!(ticket.expose(), "t");

        // The stub answers every request, the upgrade included, with 201 and a JSON body.
        let refused = Stream::events(&ctx, &api).await.unwrap_err();
        assert!(
            matches!(&refused, DialError::Refused { status: 201, body } if body.contains("ticket")),
            "{refused}"
        );

        let ws_api = Api::new(&format!("http://127.0.0.1:{ws_port}")).unwrap();
        let url = Route::Events.url(&ws_api, &ticket, &[]).unwrap();
        let (socket, _) = tokio_tungstenite::connect_async(url).await.unwrap();
        let mut stream = Stream { socket };
        stream.send_json(&json!({"type": "ping"})).await.unwrap();
        let echoed = stream
            .read_until(&ctx, Duration::from_secs(5), |frame| {
                (frame["type"] == "echo").then(|| frame["got"].as_str().unwrap().to_owned())
            })
            .await
            .unwrap();
        assert_eq!(echoed, r#"{"type":"ping"}"#);
        let end = stream
            .next_json(&ctx, Duration::from_secs(5))
            .await
            .unwrap();
        assert_eq!(end.unwrap()["type"], "logs.end");
        let closed = stream
            .read_until(&ctx, Duration::from_secs(5), |_| Some(()))
            .await
            .unwrap_err();
        assert_eq!(closed, "the stream closed after 0 frames");
    }

    /// A stream that stays silent fails the read at the timeout.
    #[tokio::test]
    async fn a_silent_stream_times_out() {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let port = listener.local_addr().unwrap().port();
        let server = tokio::spawn(async move {
            let (stream, _) = listener.accept().await.unwrap();
            let socket = tokio_tungstenite::accept_async(stream).await.unwrap();
            tokio::time::sleep(Duration::from_secs(5)).await;
            drop(socket);
        });
        let (socket, _) = tokio_tungstenite::connect_async(format!("ws://127.0.0.1:{port}/"))
            .await
            .unwrap();
        let mut stream = Stream { socket };
        let error = stream
            .read_until(&Context::background(), Duration::from_millis(200), |_| {
                Some(())
            })
            .await
            .unwrap_err();
        assert_eq!(error, "no frame picked within 200ms (0 frames read)");
        let error = stream
            .next_json(&Context::background(), Duration::from_millis(100))
            .await
            .unwrap_err();
        assert_eq!(error, "no frame within 100ms");
        server.abort();
    }
}
