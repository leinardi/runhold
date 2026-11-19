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

//! The session's write loop and its liveness probe (`session.go`'s `writeLoop`, `pingLoop`,
//! `sendPing` and `awaitPong`).

use std::sync::Arc;
use std::time::Duration;

use futures_util::SinkExt as _;
use futures_util::stream::SplitSink;
use runhold_protocol::go_json::{self, GoTime};
use runhold_protocol::wire::{
    Envelope, MessageType, PROTOCOL_VERSION_PING_PONG, PayloadError, PingPayload,
};
use tokio::sync::{Mutex, mpsc};
use tokio::time::{MissedTickBehavior, interval_at, sleep};
use tokio_tungstenite::tungstenite::Message;

use super::pending::enqueue;
use super::session::Session;
use super::{Hub, MAX_MISSED_PONGS, SendError};
use crate::http::upgrade::Socket;

#[cfg(test)]
mod tests;

/// The writing half of a session's socket, shared with the read loop, which closes it.
pub(crate) type Writer = Arc<Mutex<SplitSink<Socket, Message>>>;

/// An envelope as Go's `wsjson.Write` sends it: `json.Encoder`'s encoding, newline included.
pub(crate) fn frame(envelope: &Envelope) -> Result<Message, serde_json::Error> {
    let mut text = go_json::to_string(envelope)?;
    text.push('\n');
    Ok(Message::text(text))
}

/// Drains the session's buffer to the socket until the session ends or a write fails
/// (`writeLoop`).
pub(crate) async fn write_loop(
    session: Arc<Session>,
    mut queue: mpsc::Receiver<Envelope>,
    writer: Writer,
) {
    loop {
        let envelope = tokio::select! {
            biased;
            () = session.done().cancelled() => return,
            () = session.closing().cancelled() => return,
            envelope = queue.recv() => match envelope {
                Some(envelope) => envelope,
                None => return,
            },
        };
        let written = match frame(&envelope) {
            Ok(message) => {
                let mut sink = writer.lock().await;
                tokio::select! {
                    biased;
                    () = session.closing().cancelled() => return,
                    sent = sink.send(message) => sent.map_err(|error| error.to_string()),
                }
            }
            Err(error) => Err(format!("failed to marshal JSON: {error}")),
        };
        if let Err(error) = written {
            tracing::warn!(
                agent_id = session.agent_id(),
                err = %format!("failed to write JSON message: {error}"),
                "write message error"
            );
            return;
        }
    }
}

/// Queues one liveness probe (`sendPing`), telling a full buffer (a miss) from a closed session
/// (nothing to report).
pub(crate) fn send_ping(
    session: &Session,
    envelope_id: String,
    sent_at: GoTime,
) -> Result<(), SendError> {
    let envelope = Envelope::new(
        MessageType::Ping,
        envelope_id,
        sent_at,
        &PingPayload { sent_at },
    )
    .map_err(|error: PayloadError| SendError::Encode {
        agent_id: session.agent_id().to_owned(),
        reason: error.to_string(),
    })?;
    enqueue(session, envelope)
}

impl Hub {
    /// Probes one session's liveness for as long as it lives, closing the socket after
    /// [`MAX_MISSED_PONGS`] consecutive unanswered probes (`pingLoop`). It writes no status: the
    /// teardown decides whether the agent goes offline.
    pub(crate) async fn ping_loop(&self, session: Arc<Session>) {
        let ping = self.inner.ping;
        let mut ticks = interval_at(tokio::time::Instant::now() + ping.interval, ping.interval);
        ticks.set_missed_tick_behavior(MissedTickBehavior::Skip);
        let mut missed = 0;
        loop {
            tokio::select! {
                biased;
                () = session.done().cancelled() => return,
                _ = ticks.tick() => {}
            }
            // A pre-v0.7 agent would discard the ping; one that said nothing yet is probed.
            let (hello_seen, version) = session.hello();
            if hello_seen && version < PROTOCOL_VERSION_PING_PONG {
                missed = 0;
                continue;
            }
            let sent_at = session.elapsed_nanos();
            let stamp = GoTime::utc(self.clock().now());
            let sent = send_ping(&session, uuid::Uuid::new_v4().to_string(), stamp);
            if matches!(sent, Err(SendError::SessionClosed(_))) {
                return;
            }
            let answered = sent.is_ok() && await_pong(&session, ping.timeout, sent_at).await;
            if answered {
                missed = 0;
                continue;
            }
            missed += 1;
            if missed < MAX_MISSED_PONGS {
                continue;
            }
            tracing::warn!(
                agent_id = session.agent_id(),
                missed,
                ping_interval = ?ping.interval,
                ping_timeout = ?ping.timeout,
                "agent missed consecutive liveness pongs; closing session"
            );
            session.close_now();
            return;
        }
    }
}

/// Waits `timeout` for a pong that arrived after `sent_at` (`awaitPong`). A session already
/// closing reports answered: it is going away by its own path.
async fn await_pong(session: &Session, timeout: Duration, sent_at: i64) -> bool {
    tokio::select! {
        biased;
        () = session.done().cancelled() => return true,
        () = sleep(timeout) => {}
    }
    session.last_pong_at() >= sent_at
}
