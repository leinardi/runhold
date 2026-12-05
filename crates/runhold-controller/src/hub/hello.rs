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

//! A session starts with a valid hello (docs/internal/history/rust-port.md, M7 decision 1, and
//! `docs/features/wire-protocol.md`, Versioning): the first message, read before the session is
//! registered, must be a `hello` at [`PROTOCOL_VERSION`]. Anything else is refused with a 1008
//! close frame, and its reason is written to the agent's `last_error` once the socket has closed,
//! unless something newer has spoken for the agent in the meantime.

use std::fmt;
use std::time::Duration;

use futures_util::{Stream, StreamExt as _};
use runhold_protocol::wire::{Envelope, HelloPayload, MessageType, PROTOCOL_VERSION};
use tokio_tungstenite::tungstenite::Message;
use tokio_tungstenite::tungstenite::error::Error as WsError;
use tokio_tungstenite::tungstenite::protocol::frame::CloseFrame;
use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;

use super::session::Session;
use super::{Hub, lock};
use crate::db::repo::agents;

#[cfg(test)]
mod tests;

/// How long the controller waits for a new connection's first message. The agent sends its hello
/// as soon as the socket opens, so a peer silent for this long is not one.
pub const HELLO_TIMEOUT: Duration = Duration::from_secs(10);

/// Why a connection's hello was refused: the reason its 1008 close frame carries, and what the
/// agent's `last_error` then says. Both texts are stable and stay within the close frame's
/// 123-byte reason limit.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum HelloRefusal {
    /// Something other than a hello came first, or nothing came within [`HELLO_TIMEOUT`].
    ExpectedHello,
    /// A hello at another protocol version, a later one included.
    Version(i64),
}

impl fmt::Display for HelloRefusal {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::ExpectedHello => formatter.write_str("expected hello"),
            Self::Version(version) => write!(
                formatter,
                "protocol version {version} not supported; controller speaks {PROTOCOL_VERSION}"
            ),
        }
    }
}

impl HelloRefusal {
    /// The close frame the refused socket is sent: 1008, policy violation.
    #[must_use]
    pub fn close_frame(self) -> CloseFrame {
        CloseFrame {
            code: CloseCode::Policy,
            reason: self.to_string().into(),
        }
    }
}

/// Whether `envelope` is a hello the controller accepts.
///
/// # Errors
///
/// [`HelloRefusal::ExpectedHello`] for another message type or a payload that does not decode,
/// [`HelloRefusal::Version`] for a hello at any version but [`PROTOCOL_VERSION`].
pub fn check_hello(envelope: &Envelope) -> Result<(), HelloRefusal> {
    if envelope.message_type != MessageType::Hello {
        return Err(HelloRefusal::ExpectedHello);
    }
    let hello: HelloPayload = envelope
        .payload()
        .map_err(|_| HelloRefusal::ExpectedHello)?;
    if hello.protocol_version != PROTOCOL_VERSION {
        return Err(HelloRefusal::Version(hello.protocol_version));
    }
    Ok(())
}

/// What a new connection's first message turned out to be.
#[derive(Debug)]
pub(crate) enum First {
    /// A hello the controller accepts.
    Hello(Envelope),
    /// Anything else, or nothing in time.
    Refused(HelloRefusal),
}

/// Reads one first message from `stream`, waiting at most `timeout`: control frames are not
/// messages and are passed over; the frame size limit is the socket's own read limit. A peer that
/// closes, a read error and a message that is not an envelope are all "expected hello".
pub(crate) async fn first_message<S>(stream: &mut S, timeout: Duration) -> First
where
    S: Stream<Item = Result<Message, WsError>> + Unpin,
{
    let read = async {
        loop {
            let bytes = match stream.next().await {
                Some(Ok(Message::Ping(_) | Message::Pong(_) | Message::Frame(_))) => continue,
                Some(Ok(Message::Text(text))) => text.as_bytes().to_vec(),
                Some(Ok(Message::Binary(bytes))) => bytes.to_vec(),
                None | Some(Ok(Message::Close(_)) | Err(_)) => {
                    return First::Refused(HelloRefusal::ExpectedHello);
                }
            };
            let Ok(envelope) = serde_json::from_slice::<Envelope>(&bytes) else {
                return First::Refused(HelloRefusal::ExpectedHello);
            };
            return match check_hello(&envelope) {
                Ok(()) => First::Hello(envelope),
                Err(refusal) => First::Refused(refusal),
            };
        }
    };
    tokio::time::timeout(timeout, read)
        .await
        .unwrap_or(First::Refused(HelloRefusal::ExpectedHello))
}

impl Hub {
    /// Writes a refused connection's reason to the agent's `last_error`, once its socket has
    /// closed, under the agent's write lock. Skipped, so the newer state stands, when the agent
    /// has a live session (a healthy incumbent, or a reconnect that won the race), when a session
    /// of the agent registered after `since` (the registration count when the refused connection
    /// opened, or when the refusing hello arrived), or when the credential the refused socket
    /// authenticated with is no longer the agent's (a rotation or a revocation). The status is not
    /// touched. A failed write is logged: the reason is a diagnosis, not a fact others build on.
    /// A write that lands is announced on the bus ([`crate::hub::AgentRowChanged`]); a skipped
    /// or failed one is not.
    pub(crate) async fn record_refusal(
        &self,
        session: &Session,
        refusal: HelloRefusal,
        since: u64,
    ) {
        #[cfg(test)]
        let gate = self.pass_refusal_gate().await;
        self.write_refusal(session, refusal, since).await;
        #[cfg(test)]
        if let Some(gate) = gate {
            gate.finished.cancel();
        }
    }

    async fn write_refusal(&self, session: &Session, refusal: HelloRefusal, since: u64) {
        let agent_id = session.agent_id();
        let write_lock = self.write_lock(agent_id);
        let _held = write_lock.lock().await;
        let superseded = {
            let registry = lock(&self.inner.registry);
            registry.sessions.contains_key(agent_id)
                || registry
                    .registered
                    .get(agent_id)
                    .is_some_and(|&registered| registered > since)
        };
        if superseded {
            tracing::info!(
                agent_id,
                reason = %refusal,
                "a newer session spoke for the agent; not recording the refused hello"
            );
            return;
        }
        if !self.credential_still_valid(session).await {
            return;
        }
        if let Err(error) =
            agents::set_agent_last_error(self.db(), agent_id, &refusal.to_string()).await
        {
            tracing::warn!(agent_id, err = %error, "record refused hello");
            return;
        }
        self.announce_refusal(agent_id).await;
    }

    /// Announces a written refusal, still under the agent's write lock so the status it reads is
    /// the one the reason was written beside: an open console refetches the agent and shows the
    /// reason without a reload.
    async fn announce_refusal(&self, agent_id: &str) {
        if self.bus().is_none() {
            return;
        }
        match agents::get_agent_by_id(self.db(), agent_id).await {
            Ok(Some(agent)) => self.publish_agent_row_changed(agent_id, &agent.status),
            Ok(None) => {}
            Err(error) => tracing::warn!(agent_id, err = %error, "announce refused hello"),
        }
    }

    /// The number of sessions ever registered on this hub: the clock [`Self::record_refusal`]
    /// compares registrations against.
    pub(crate) fn registrations(&self) -> u64 {
        lock(&self.inner.registry).registrations
    }
}

/// A test's hold on [`Hub::record_refusal`]: `reached` fires once a refused socket has closed
/// and its write is about to run, which then waits for `release`; `finished` fires once the
/// write has run or been skipped.
#[cfg(test)]
#[derive(Debug, Clone, Default)]
pub(crate) struct RefusalGate {
    pub(crate) reached: service_kit::tokio_util::sync::CancellationToken,
    pub(crate) release: service_kit::tokio_util::sync::CancellationToken,
    pub(crate) finished: service_kit::tokio_util::sync::CancellationToken,
}

#[cfg(test)]
impl Hub {
    /// Holds the next refused connection's write at the gate until the test releases it.
    pub(crate) fn gate_refusals_for_test(&self) -> RefusalGate {
        let gate = RefusalGate::default();
        *lock(&self.inner.refusal_gate) = Some(gate.clone());
        gate
    }

    async fn pass_refusal_gate(&self) -> Option<RefusalGate> {
        let gate = lock(&self.inner.refusal_gate).take()?;
        gate.reached.cancel();
        gate.release.cancelled().await;
        Some(gate)
    }
}
