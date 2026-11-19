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

//! `GET /api/agents/connect` (`session.go`'s `ConnectHandler` and `runSession`): the agent's
//! bearer `agentId:token` checked before the upgrade, then the session's read loop and the
//! dispatch of each message under the agent's write lock.

use std::sync::Arc;
use std::time::Duration;

use axum::body::Body;
use futures_util::stream::SplitStream;
use futures_util::{SinkExt as _, StreamExt as _};
use http::header::AUTHORIZATION;
use http::{Request, StatusCode};
use runhold_protocol::wire::{ActionResultPayload, Envelope, MAX_MESSAGE_BYTES, MessageType};
use tokio::sync::Mutex;
use tokio::time::timeout;
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::tungstenite::error::{CapacityError, Error as WsError};
use tokio_tungstenite::tungstenite::protocol::frame::CloseFrame;
use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;

use super::link::{Writer, write_loop};
use super::session::Session;
use super::{Hub, lock};
use crate::api::common::Response;
use crate::auth::{agent_token, bearer};
use crate::db::repo::agents;
use crate::http::upgrade::{self, Options, Socket, read_limited};

/// How long a close this side starts may wait for the socket's writer (coder/websocket's own
/// close handshake budget).
const CLOSE_BUDGET: Duration = Duration::from_secs(5);

/// Why the bearer of a connect is not an agent's (`errMissingBearerPrefix`,
/// `errMalformedBearerToken`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, thiserror::Error)]
pub enum BearerError {
    /// No `Bearer` credential.
    #[error("missing bearer prefix")]
    MissingPrefix,
    /// Not `agentId:token`, both non-empty.
    #[error("malformed bearer token")]
    Malformed,
}

/// The agent ID and raw token of an `Authorization` value (`parseBearerToken`): the bearer
/// token split at its first `:`, neither half empty.
///
/// # Errors
///
/// `BearerError` for another scheme or a malformed token.
pub fn parse_bearer_token(authorization: &[u8]) -> Result<(&str, &str), BearerError> {
    let token = bearer::token(authorization).ok_or(BearerError::MissingPrefix)?;
    // A token that is not UTF-8 names no agent row and no digest, as Go's bytes would not.
    let token = std::str::from_utf8(token).map_err(|_| BearerError::Malformed)?;
    match token.split_once(':') {
        Some((agent_id, raw)) if !agent_id.is_empty() && !raw.is_empty() => Ok((agent_id, raw)),
        Some(_) | None => Err(BearerError::Malformed),
    }
}

/// Why handling one message failed; logged, never fatal to the session.
#[derive(Debug, thiserror::Error)]
#[error("{0}")]
pub(crate) struct HandleError(pub(crate) String);

impl HandleError {
    /// `error` under Go's wrapping text.
    pub(crate) fn wrap(context: &str, error: impl std::fmt::Display) -> Self {
        Self(format!("{context}: {error}"))
    }
}

fn unauthorized() -> Response {
    upgrade::plain(StatusCode::UNAUTHORIZED, "unauthorized")
}

impl Hub {
    /// Answers an agent's connect: 401 `unauthorized` unless the bearer is a live agent's
    /// current token, then the upgrade, whose socket runs the session on the hub's tracker.
    pub async fn connect(&self, request: &mut Request<Body>) -> Response {
        let authorization = request
            .headers()
            .get(AUTHORIZATION)
            .map_or(&[][..], http::HeaderValue::as_bytes);
        let Ok((agent_id, raw_token)) = parse_bearer_token(authorization) else {
            return unauthorized();
        };
        let Ok(Some(agent)) = agents::get_agent_by_id(self.db(), agent_id).await else {
            return unauthorized();
        };
        // A revoked agent never authenticates; the sentinel digest cannot verify either.
        if agent.revoked_at.is_some() || !agent_token::verify(raw_token, &agent.token_hash) {
            return unauthorized();
        }
        let agent_id = agent.agent_id;
        let token_hash = agent.token_hash;
        let hub = self.clone();
        let tracker = self.tracker().clone();
        let logged_id = agent_id.clone();
        let response = upgrade::accept(
            request,
            Options {
                read_limit: MAX_MESSAGE_BYTES,
            },
            &tracker,
            move |socket| async move {
                let session_id = uuid::Uuid::new_v4().to_string();
                let (session, queue) = Session::new(agent_id, session_id, token_hash);
                hub.serve(session, queue, socket).await;
            },
        );
        if response.status() != StatusCode::SWITCHING_PROTOCOLS {
            tracing::error!(
                agent_id = logged_id,
                status = response.status().as_u16(),
                "websocket accept failed"
            );
        }
        response
    }

    /// One accepted connection, tracked from the upgrade until its teardown has finished, so
    /// the drain can wait for it. A connection arriving once the drain started is refused.
    pub(crate) async fn serve(
        &self,
        session: Arc<Session>,
        queue: tokio::sync::mpsc::Receiver<runhold_protocol::wire::Envelope>,
        socket: Socket,
    ) {
        {
            let mut registry = lock(&self.inner.registry);
            if registry.draining {
                return;
            }
            registry.conns.push(Arc::clone(&session));
        }
        self.run_session(&session, queue, socket).await;
        lock(&self.inner.registry)
            .conns
            .retain(|tracked| !Arc::ptr_eq(tracked, &session));
        self.inner.conn_left.notify_waiters();
    }

    /// The session from registration to teardown (`runSession`). Refused registration means
    /// the socket never became the agent's session: nothing to tear down.
    async fn run_session(
        &self,
        session: &Arc<Session>,
        queue: tokio::sync::mpsc::Receiver<runhold_protocol::wire::Envelope>,
        socket: Socket,
    ) {
        if !self.become_online(session).await {
            return;
        }
        let agent_id = session.agent_id();
        tracing::info!(agent_id, "agent connected");
        let (sink, mut stream) = socket.split();
        let writer: Writer = Arc::new(Mutex::new(sink));
        let writing =
            self.tracker()
                .spawn(write_loop(Arc::clone(session), queue, Arc::clone(&writer)));
        let probing = {
            let hub = self.clone();
            let session = Arc::clone(session);
            self.tracker()
                .spawn(async move { hub.ping_loop(session).await })
        };
        self.read_loop(session, &mut stream, &writer).await;
        session.done().cancel();
        // The socket closes here, before the teardown, as Go's CloseNow does: the loops end on
        // the session's end and drop the halves.
        let _ = writing.await;
        let _ = probing.await;
        drop(stream);
        drop(writer);
        // Evicted before the scoped cleanup, so no helper can register on this session after
        // the sweeps below; a superseded session sweeps its own streams but not the agent's
        // status.
        let is_current = self.become_offline_if_current(session).await;
        self.cleanup_agent_streams(session);
        self.cleanup_agent_terminal_sessions(session);
        // After done: a send racing this sweep fails its enqueue instead of registering an
        // entry the sweep has passed. Each action this session carried learns it went away.
        self.finish_session_entries(session);
        if !is_current {
            tracing::info!(
                agent_id,
                "session superseded by a newer connection; skipping offline transition"
            );
        }
        tracing::info!(agent_id, "agent disconnected");
    }

    async fn read_loop(
        &self,
        session: &Arc<Session>,
        stream: &mut SplitStream<Socket>,
        writer: &Writer,
    ) {
        let agent_id = session.agent_id();
        loop {
            let next = tokio::select! {
                biased;
                () = session.closing().cancelled() => {
                    tracing::warn!(
                        agent_id,
                        err = "failed to get reader: use of closed network connection",
                        "read message error"
                    );
                    return;
                }
                next = stream.next() => next,
            };
            let bytes = match next {
                None
                | Some(
                    Ok(Message::Close(_)) | Err(WsError::ConnectionClosed | WsError::AlreadyClosed),
                ) => return,
                Some(Ok(Message::Ping(_) | Message::Pong(_) | Message::Frame(_))) => continue,
                Some(Ok(Message::Text(text))) => text.as_bytes().to_vec(),
                // wsjson.Read decodes a binary message as it does a text one.
                Some(Ok(Message::Binary(bytes))) => bytes.to_vec(),
                Some(Err(WsError::Capacity(CapacityError::MessageTooLong { .. }))) => {
                    close(writer, read_limited(MAX_MESSAGE_BYTES)).await;
                    tracing::warn!(
                        agent_id,
                        err = %format!(
                            "failed to read JSON message: read limited at {} bytes",
                            MAX_MESSAGE_BYTES + 1
                        ),
                        "read message error"
                    );
                    return;
                }
                Some(Err(error)) => {
                    tracing::warn!(
                        agent_id,
                        err = %format!("failed to read JSON message: {error}"),
                        "read message error"
                    );
                    return;
                }
            };
            let envelope: Envelope = match serde_json::from_slice(&bytes) {
                Ok(envelope) => envelope,
                Err(error) => {
                    close(
                        writer,
                        CloseFrame {
                            code: CloseCode::Invalid,
                            reason: "failed to unmarshal JSON".into(),
                        },
                    )
                    .await;
                    tracing::warn!(
                        agent_id,
                        err = %format!(
                            "failed to read JSON message: failed to unmarshal JSON: {error}"
                        ),
                        "read message error"
                    );
                    return;
                }
            };
            if !self.accept(session, &envelope).await {
                return;
            }
        }
    }

    /// One decoded message: dropped (and the loop ended) from a superseded or revoked session,
    /// a pong recorded at once, anything else handled under the agent's write lock. `false`
    /// ends the read loop.
    async fn accept(&self, session: &Arc<Session>, envelope: &Envelope) -> bool {
        let agent_id = session.agent_id();
        let kind = envelope.message_type.as_str();
        // The read has the message in hand even if a reconnect closed this socket meanwhile.
        if !self.is_current(session) {
            tracing::info!(
                agent_id,
                r#type = kind,
                "dropping message from a session superseded by a newer connection"
            );
            return false;
        }
        // A pong touches no database: what the probe asks is whether this socket carries
        // messages, not how fast the controller persists a snapshot.
        if envelope.message_type == MessageType::Pong {
            session.record_pong();
            return true;
        }
        let write_lock = self.write_lock(agent_id);
        let held = write_lock.lock().await;
        if !self.is_current(session) {
            tracing::info!(
                agent_id,
                r#type = kind,
                "dropping message from a session superseded while awaiting the write lock"
            );
            return false;
        }
        // A revocation commits under this lock and marks the session first.
        if session.is_revoked() {
            tracing::info!(
                agent_id,
                r#type = kind,
                "dropping message from a revoked session"
            );
            return false;
        }
        let handled = self.handle_message(session, envelope).await;
        drop(held);
        if let Err(error) = handled {
            tracing::warn!(agent_id, r#type = kind, err = %error, "handle message error");
        }
        true
    }

    /// Dispatches one message by type (`handleMessage`). Callers hold the agent's write lock;
    /// a revoked session's message reaches no write and no result.
    pub(crate) async fn handle_message(
        &self,
        session: &Arc<Session>,
        envelope: &Envelope,
    ) -> Result<(), HandleError> {
        if session.is_revoked() {
            return Err(HandleError("session revoked".to_owned()));
        }
        match &envelope.message_type {
            MessageType::Heartbeat => self.handle_heartbeat(session, envelope).await?,
            MessageType::InventorySnapshot => self
                .handle_inventory_snapshot(session, envelope)
                .await
                .map_err(|error| HandleError::wrap("handle inventory snapshot", error))?,
            MessageType::InventoryDelta => self
                .handle_inventory_delta(session, envelope)
                .await
                .map_err(|error| HandleError::wrap("handle inventory delta", error))?,
            MessageType::DockerEvent => self
                .handle_docker_event(session, envelope)
                .await
                .map_err(|error| HandleError::wrap("handle docker event", error))?,
            MessageType::ActionResult => {
                let result: ActionResultPayload = envelope
                    .payload()
                    .map_err(|error| HandleError::wrap("unmarshal action result", error))?;
                self.complete_pending(session, &envelope.id, result);
            }
            MessageType::LogsChunk => self.handle_logs_chunk(session, envelope),
            MessageType::LogsEnd => self.handle_logs_end(session, envelope),
            MessageType::TerminalOutput
            | MessageType::TerminalStarted
            | MessageType::TerminalEnd => self.route_terminal_frame(session, envelope),
            MessageType::ComposeProjectsSnapshot => {
                self.handle_compose_declarations(session, envelope).await;
            }
            MessageType::Hello => self.handle_hello(session, envelope).await,
            // Controller-to-agent only, recorded before the lock (pong), or not sent by agents.
            MessageType::ActionRequest
            | MessageType::TerminalInput
            | MessageType::TerminalResize
            | MessageType::Pong
            | MessageType::Error
            | MessageType::Ping
            | MessageType::Unknown(_) => {}
        }
        Ok(())
    }
}

/// Closes the socket with `frame`, waiting at most [`CLOSE_BUDGET`] for its writer.
async fn close(writer: &Writer, frame: CloseFrame) {
    let _ = timeout(CLOSE_BUDGET, async {
        let mut sink = writer.lock().await;
        let _ = sink.send(Message::Close(Some(frame))).await;
    })
    .await;
}
