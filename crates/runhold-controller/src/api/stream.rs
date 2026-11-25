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
 * Adapted from bitgauge/src/handlers/ws.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! The browser's event stream and its tickets (`internal/api/stream`): `GET /api/stream/events`
//! and `POST /api/stream/tickets`. The log-stream answer of the same Go package belongs to the
//! logs routes (M5).

use std::sync::Arc;
use std::time::Duration;

use axum::body::Body;
use clock::Clock;
use futures_util::stream::{SplitSink, SplitStream};
use futures_util::{SinkExt as _, StreamExt as _};
use http::header::CACHE_CONTROL;
use http::{HeaderValue, Request, StatusCode};
use runhold_protocol::go_json::GoTime;
use serde::Serialize;
use service_kit::tokio_util::sync::CancellationToken;
use service_kit::tokio_util::task::TaskTracker;
use tokio::sync::mpsc;
use tokio::time::{Instant, MissedTickBehavior, interval_at, timeout};
use tokio_tungstenite::tungstenite::protocol::frame::CloseFrame;
use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;
use tokio_tungstenite::tungstenite::{Error as WsError, Message, error::CapacityError};

use crate::api::common::{self, Response};
use crate::auth::identity::Identity;
use crate::eventbus::{Bus, Event};
use crate::http::body::{self, json};
use crate::http::upgrade::{self, DEFAULT_READ_LIMIT, Options, Socket, read_limited};
use crate::wsticket::{self, IssueError, Route, Target};

#[cfg(test)]
mod tests;

/// The per-connection outbound buffer (`writeBacklog`).
const WRITE_BACKLOG: usize = 64;

/// The close reason of a connection that cannot keep up (`connectionLagging`).
const CONNECTION_LAGGING: &str = "connection_lagging";

/// How often each connection is sent a liveness beat (`HeartbeatInterval`): per connection, from
/// the write loop, so a beat proves this socket still carries data, not only that the bus
/// publishes. The controller's status advertises the same interval.
pub const HEARTBEAT_INTERVAL: Duration = Duration::from_secs(15);

/// How long a close waits for its frame to be written (coder/websocket's close timeout).
const CLOSE_BUDGET: Duration = Duration::from_secs(5);

/// The largest ticket request (`maxTicketRequestBytes`); a valid one is well under 1 KiB.
pub const MAX_TICKET_REQUEST_BYTES: usize = 4 << 10;

/// The ticket request's fields (`ticketRequest`).
const TICKET_FIELDS: [&str; 3] = ["route", "containerId", "sessionId"];

/// The beat (`heartbeatMsg`): its timestamp is what a client compares with its own clock to call
/// the stream overdue rather than quiet.
#[derive(Serialize)]
struct Heartbeat {
    #[serde(rename = "type")]
    kind: &'static str,
    ts: GoTime,
}

/// An issued ticket's answer (`ticketJSON`).
#[derive(Serialize)]
struct TicketJson<'a> {
    ticket: &'a str,
    route: &'a str,
    #[serde(rename = "expiresAt")]
    expires_at: GoTime,
}

/// `POST /api/stream/tickets` (`TicketHandler`).
#[derive(Clone)]
pub struct Tickets {
    store: wsticket::Store,
    body_deadline: Duration,
}

impl std::fmt::Debug for Tickets {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.debug_struct("Tickets").finish_non_exhaustive()
    }
}

impl Tickets {
    /// The handler issuing from `store`, reading each body within `body_deadline`.
    #[must_use]
    pub const fn new(store: wsticket::Store, body_deadline: Duration) -> Self {
        Self {
            store,
            body_deadline,
        }
    }

    /// Trades the caller's credential for a single-use ticket bound to its identity and the
    /// requested route and target (`Issue`). The role for the route is checked at redemption.
    /// No answer of this route, success or error, is ever cached.
    pub async fn issue(&self, identity: Option<&Identity>, body: Body) -> Response {
        let mut response = self.answer(identity, body).await;
        response
            .headers_mut()
            .insert(CACHE_CONTROL, HeaderValue::from_static("no-store"));
        response
    }

    async fn answer(&self, identity: Option<&Identity>, body: Body) -> Response {
        let Some(identity) = identity else {
            return common::unauthenticated();
        };
        let deadline = Instant::now() + self.body_deadline;
        let read = json::read_value(body, MAX_TICKET_REQUEST_BYTES, deadline).await;
        // Too large or not, a body Go's decoder refuses is one answer here.
        let fields = read
            .value
            .and_then(|value| json::decode_strings(&value, TICKET_FIELDS));
        let Ok([route, container_id, session_id]) =
            fields.map(|fields| fields.map(Option::unwrap_or_default))
        else {
            let refused = common::error(
                StatusCode::BAD_REQUEST,
                "invalid_body",
                "invalid request body",
            );
            return if read.close {
                body::closing(refused)
            } else {
                refused
            };
        };
        let target = Target {
            route: Route::from_text(&route),
            container_id,
            session_id,
        };
        match self.store.issue(identity, &target) {
            Ok(issued) => common::json_status(
                StatusCode::CREATED,
                "issue stream ticket",
                &TicketJson {
                    ticket: &issued.ticket,
                    route: &route,
                    expires_at: GoTime::utc(issued.expires_at),
                },
            ),
            Err(IssueError::InvalidTarget) => common::error(
                StatusCode::BAD_REQUEST,
                "invalid_target",
                "route must be events or terminal; terminal needs exactly one of containerId and \
                 sessionId, events neither",
            ),
            Err(IssueError::TooManyOutstanding) => common::error(
                StatusCode::TOO_MANY_REQUESTS,
                "too_many_tickets",
                "too many unredeemed tickets; retry after the outstanding ones expire",
            ),
            Err(error) => common::internal("issue stream ticket", &error),
        }
    }
}

/// `GET /api/stream/events` (`Handler`): every bus event, and a beat, to each connection.
#[derive(Clone)]
pub struct Events {
    bus: Bus,
    clock: Arc<dyn Clock>,
    heartbeat: Duration,
    tracker: TaskTracker,
    closed: CancellationToken,
}

impl std::fmt::Debug for Events {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Events")
            .field("heartbeat", &self.heartbeat)
            .finish_non_exhaustive()
    }
}

impl Events {
    /// The stream of `bus`, beating every [`HEARTBEAT_INTERVAL`] with the time from `clock`.
    #[must_use]
    pub fn new(bus: Bus, clock: Arc<dyn Clock>) -> Self {
        Self::with_heartbeat(bus, clock, HEARTBEAT_INTERVAL)
    }

    /// The stream beating every `heartbeat` (`NewWithHeartbeatInterval`), so a test can see a beat
    /// without waiting out the real interval.
    #[must_use]
    pub fn with_heartbeat(bus: Bus, clock: Arc<dyn Clock>, heartbeat: Duration) -> Self {
        Self {
            bus,
            clock,
            heartbeat,
            tracker: TaskTracker::new(),
            closed: CancellationToken::new(),
        }
    }

    /// Upgrades the request and streams on the socket (`EventsHandler`). The socket's task runs
    /// on this handler's own tracker: as in Go, nothing waits for an event stream at shutdown.
    pub fn connect(&self, request: &mut Request<Body>) -> Response {
        let events = self.clone();
        // Subscribed before the upgrade answers, so an event published once the client has its
        // 101 reaches it.
        let subscription = self.bus.subscribe();
        let response = upgrade::accept(
            request,
            Options {
                read_limit: DEFAULT_READ_LIMIT,
            },
            &self.tracker,
            move |socket| async move { events.serve(socket, subscription).await },
        );
        if response.status() != StatusCode::SWITCHING_PROTOCOLS {
            tracing::warn!(
                status = response.status().as_u16(),
                "stream: websocket accept failed"
            );
        }
        response
    }

    /// Ends every open stream, as closing the server ends Go's hijacked connections.
    pub fn close_all(&self) {
        self.closed.cancel();
    }

    async fn serve(self, socket: Socket, mut subscription: crate::eventbus::Subscription) {
        let (mut sink, stream) = socket.split();
        let (send, mut queued) = mpsc::channel::<Event>(WRITE_BACKLOG);
        let lagging = CancellationToken::new();
        let mut reading = tokio::spawn(read_loop(stream));
        let fanning = {
            let lagging = lagging.clone();
            tokio::spawn(async move {
                while let Some(event) = subscription.recv().await {
                    if send.try_send(event).is_err() {
                        lagging.cancel();
                        return;
                    }
                }
            })
        };
        let start = Instant::now() + self.heartbeat;
        let mut beats = interval_at(start, self.heartbeat);
        beats.set_missed_tick_behavior(MissedTickBehavior::Delay);
        // After a close frame the peer's answer is awaited, as coder/websocket's `Close` awaits
        // it; any other end drops the socket at once (`CloseNow`).
        let mut await_peer = false;
        loop {
            let frame = tokio::select! {
                () = self.closed.cancelled() => break,
                ended = &mut reading => {
                    if let Ok(Some(frame)) = ended {
                        close(&mut sink, frame).await;
                    } else {
                        // The answer to the peer's close, queued by the read, goes out.
                        let _ = timeout(CLOSE_BUDGET, sink.flush()).await;
                    }
                    break;
                }
                () = lagging.cancelled() => {
                    close(
                        &mut sink,
                        CloseFrame { code: CloseCode::Policy, reason: CONNECTION_LAGGING.into() },
                    )
                    .await;
                    await_peer = true;
                    break;
                }
                _ = beats.tick() => heartbeat(self.clock.now()),
                event = queued.recv() => match event {
                    Some(event) => match event.to_json() {
                        Ok(bytes) => Some(bytes),
                        Err(error) => {
                            tracing::warn!(err = %error, "stream: marshal event");
                            continue;
                        }
                    },
                    None => break,
                },
            };
            let Some(mut bytes) = frame else { continue };
            bytes.push(b'\n');
            let Ok(text) = String::from_utf8(bytes) else {
                continue;
            };
            if sink.send(Message::text(text)).await.is_err() {
                break;
            }
        }
        fanning.abort();
        if !await_peer || timeout(CLOSE_BUDGET, &mut reading).await.is_err() {
            reading.abort();
        }
    }
}

/// The beat at `now`.
fn heartbeat(now: jiff::Timestamp) -> Option<Vec<u8>> {
    runhold_protocol::go_json::to_vec(&Heartbeat {
        kind: "stream.heartbeat",
        ts: GoTime::utc(now),
    })
    .ok()
}

/// Writes `frame`, waiting at most [`CLOSE_BUDGET`].
async fn close(sink: &mut SplitSink<Socket, Message>, frame: CloseFrame) {
    let _ = timeout(CLOSE_BUDGET, sink.send(Message::Close(Some(frame)))).await;
}

/// Reads the browser's subscribe messages (`subscribeMsg`), which change nothing yet: every
/// event goes to every connection. Ends with the close to write: 1007 for a message
/// `json.Unmarshal` refuses, as `wsjson.Read` closes, 1009 for one over the read limit, none when
/// the peer closed or the socket broke.
async fn read_loop(mut stream: SplitStream<Socket>) -> Option<CloseFrame> {
    while let Some(next) = stream.next().await {
        let message = match next {
            Ok(Message::Text(text)) => text.as_bytes().to_vec(),
            // wsjson.Read decodes a binary message as it does a text one.
            Ok(Message::Binary(bytes)) => bytes.to_vec(),
            Ok(Message::Ping(_) | Message::Pong(_) | Message::Frame(_)) => continue,
            Err(WsError::Capacity(CapacityError::MessageTooLong { .. })) => {
                return Some(read_limited(DEFAULT_READ_LIMIT));
            }
            Ok(Message::Close(_)) | Err(_) => return None,
        };
        if !subscribe_message_ok(&message) {
            return Some(CloseFrame {
                code: CloseCode::Invalid,
                reason: "failed to unmarshal JSON".into(),
            });
        }
    }
    None
}

/// Whether `json.Unmarshal` decodes `message` into a `subscribeMsg` (`type` a string, `channels`
/// a list of strings, any other key ignored) without an error.
fn subscribe_message_ok(message: &[u8]) -> bool {
    if !json::is_single_value(message) {
        return false;
    }
    let mut cursor = json::Cursor::new(message);
    cursor.skip_space();
    match cursor.peek() {
        Some(b'n') => return true,
        Some(b'{') => cursor.advance(1),
        _ => return false,
    }
    cursor.skip_space();
    if cursor.peek() == Some(b'}') {
        return true;
    }
    loop {
        cursor.skip_space();
        let Ok(key) = cursor.string() else {
            return false;
        };
        cursor.skip_space();
        cursor.advance(1);
        cursor.skip_space();
        let fits = match json::field(&key, &["type", "channels"]) {
            Some(0) => string_or_null(&mut cursor),
            Some(_) => match cursor.peek() {
                Some(b'n') => {
                    cursor.advance(4);
                    true
                }
                Some(b'[') => strings(&mut cursor),
                _ => false,
            },
            None => cursor.skip_value().is_ok(),
        };
        if !fits {
            return false;
        }
        cursor.skip_space();
        match cursor.peek() {
            Some(b',') => cursor.advance(1),
            _ => return true,
        }
    }
}

/// A string or `null` at the cursor, stepped past.
fn string_or_null(cursor: &mut json::Cursor<'_>) -> bool {
    match cursor.peek() {
        Some(b'"') => cursor.string().is_ok(),
        Some(b'n') => {
            cursor.advance(4);
            true
        }
        _ => false,
    }
}

/// An array of strings or `null`s at the cursor, stepped past.
fn strings(cursor: &mut json::Cursor<'_>) -> bool {
    cursor.advance(1);
    cursor.skip_space();
    if cursor.peek() == Some(b']') {
        cursor.advance(1);
        return true;
    }
    loop {
        cursor.skip_space();
        if !string_or_null(cursor) {
            return false;
        }
        cursor.skip_space();
        match cursor.peek() {
            Some(b',') => cursor.advance(1),
            Some(b']') => {
                cursor.advance(1);
                return true;
            }
            _ => return false,
        }
    }
}
