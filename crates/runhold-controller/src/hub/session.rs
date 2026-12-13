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

//! One agent's WebSocket session (`session.go`'s `session`), and its registration as the agent's
//! live session and its teardown, both under the agent's write lock.

use std::sync::atomic::{AtomicBool, AtomicI64, AtomicU8, Ordering};
use std::sync::{Arc, Mutex, MutexGuard};

use runhold_protocol::wire::{CAPABILITY_PINNED_REFRESH, Envelope};
use service_kit::tokio_util::sync::CancellationToken;
use tokio::sync::mpsc;
use tokio::time::Instant;

use super::{Hub, lock};
use crate::db::repo::agents;

#[cfg(test)]
mod tests;

/// [`Session::close_cause`]: the socket is open.
const OPEN: u8 = 0;
/// The controller is shutting down: the socket closes with a going-away frame.
const SHUTDOWN: u8 = 1;
/// A revocation, a newer connection or a failed probe: the socket is dropped without a frame.
const FORCED: u8 = 2;

/// What only the session's own read loop reads and writes: the facts it last wrote, so an
/// unchanged repeat costs no write. Each is set only after its write succeeded, and a fresh
/// session starts with none, so a reconnect writes each once. The one exception is
/// [`Self::last_published_status`], which records an event, not a write.
#[derive(Debug, Default)]
pub(crate) struct LoopState {
    /// The Docker health [`Hub::update_docker_health`] last wrote, as its status and redacted
    /// error; `None` until a write succeeds.
    pub(crate) last_stored: Option<(String, String)>,
    /// The status [`Hub::update_docker_health`] last published; empty on the first call. Set
    /// when the event is published, whether the write succeeded or not, as Go does.
    pub(crate) last_published_status: String,
    /// The highest snapshot generation accepted from this session; any real first one is >= 1.
    pub(crate) last_generation: i64,
    /// The sanitized Compose capability last written, as encoded.
    pub(crate) last_capability: Option<Vec<u8>>,
    /// The telemetry row last written, its collection time included.
    pub(crate) last_telemetry: Option<super::intake::TelemetryRow>,
    /// The node binding last applied.
    pub(crate) last_binding: super::node_binding::Applied,
    /// A mid-session hello this session refused, and the registration count when it arrived:
    /// written to the agent's `last_error` once the session has torn down.
    pub(crate) refused: Option<(super::hello::HelloRefusal, u64)>,
}

/// One agent connection.
#[derive(Debug)]
pub struct Session {
    agent_id: String,
    /// The controller-assigned identity of this one connection, never an agent-supplied epoch:
    /// it fences node-binding claims and snapshot generations to this connection.
    id: String,
    /// The agent's stored credential digest as read at authentication, re-checked under the
    /// agent's write lock before registering. Never the token.
    token_hash: String,
    send: mpsc::Sender<Envelope>,
    /// Cancelled when the read loop exits (`done`).
    done: CancellationToken,
    /// Cancelled to force the socket closed (`conn.CloseNow`).
    close: CancellationToken,
    /// Why the socket is closing, one of [`OPEN`], [`SHUTDOWN`] and [`FORCED`]: a single state
    /// that only moves forward, so a forced close can never be read as a shutdown.
    close_cause: AtomicU8,
    /// The drain's deadline, set with [`SHUTDOWN`]: the going-away frame must not spend the
    /// time the teardown still needs.
    shutdown_deadline: Mutex<Option<Instant>>,
    /// When the session started: the probe's times are offsets from it, on tokio's clock.
    started: Instant,
    /// When the last pong arrived, in nanoseconds since [`Self::started`]; -1 for none.
    last_pong_at: AtomicI64,
    /// Set by a revocation under the agent's write lock; checked under it before anything the
    /// session says is acted on.
    revoked: AtomicBool,
    /// Whether this connection's hello said what the agent runs as. Only such an agent refuses a
    /// Compose refresh that would replace it, so only its session may be sent one.
    names_itself: AtomicBool,
    /// Whether this connection's hello listed [`CAPABILITY_PINNED_REFRESH`]. An older agent
    /// answers a pinned refresh as an unknown action, so only such a session may be sent one.
    pins_refreshes: AtomicBool,
    state: Mutex<LoopState>,
}

impl Session {
    /// A new session of `agent_id`, accepted on the credential digest `token_hash`, and the
    /// receiving end of its send buffer.
    pub(crate) fn new(
        agent_id: String,
        session_id: String,
        token_hash: String,
    ) -> (Arc<Self>, mpsc::Receiver<Envelope>) {
        Self::with_capacity(agent_id, session_id, token_hash, super::SESSION_SEND_BUFFER)
    }

    /// [`Self::new`] with a send buffer of `capacity`.
    pub(crate) fn with_capacity(
        agent_id: String,
        session_id: String,
        token_hash: String,
        capacity: usize,
    ) -> (Arc<Self>, mpsc::Receiver<Envelope>) {
        let (send, receive) = mpsc::channel(capacity);
        let session = Arc::new(Self {
            agent_id,
            id: session_id,
            token_hash,
            send,
            done: CancellationToken::new(),
            close: CancellationToken::new(),
            close_cause: AtomicU8::new(OPEN),
            shutdown_deadline: Mutex::new(None),
            started: Instant::now(),
            last_pong_at: AtomicI64::new(-1),
            revoked: AtomicBool::new(false),
            names_itself: AtomicBool::new(false),
            pins_refreshes: AtomicBool::new(false),
            state: Mutex::default(),
        });
        (session, receive)
    }

    /// The agent this session belongs to.
    #[must_use]
    pub fn agent_id(&self) -> &str {
        &self.agent_id
    }

    /// The connection's controller-assigned identity.
    #[must_use]
    pub fn session_id(&self) -> &str {
        &self.id
    }

    /// Whether this connection's hello said what the agent runs as.
    #[must_use]
    pub fn names_itself(&self) -> bool {
        self.names_itself.load(Ordering::SeqCst)
    }

    /// Records whether this connection's hello said what the agent runs as.
    pub(crate) fn set_names_itself(&self, names_itself: bool) {
        self.names_itself.store(names_itself, Ordering::SeqCst);
    }

    /// Whether this connection's hello said the agent executes a pinned digest refresh.
    #[must_use]
    pub fn pins_refreshes(&self) -> bool {
        self.pins_refreshes.load(Ordering::SeqCst)
    }

    /// Records the actions this connection's hello said the agent understands.
    pub(crate) fn set_capabilities(&self, capabilities: &[String]) {
        let pins = capabilities
            .iter()
            .any(|capability| capability == CAPABILITY_PINNED_REFRESH);
        self.pins_refreshes.store(pins, Ordering::SeqCst);
    }

    /// The read loop's own state.
    pub(crate) fn state(&self) -> MutexGuard<'_, LoopState> {
        lock(&self.state)
    }

    /// Cancelled once the read loop has exited.
    pub(crate) fn done(&self) -> &CancellationToken {
        &self.done
    }

    /// Whether the read loop has exited.
    pub(crate) fn is_done(&self) -> bool {
        self.done.is_cancelled()
    }

    /// Cancelled once the socket was forced closed.
    pub(crate) fn closing(&self) -> &CancellationToken {
        &self.close
    }

    /// Forces the socket closed (`conn.CloseNow`): no close handshake, the read loop ends. It
    /// outranks a shutdown already under way: the socket is dropped without the going-away frame.
    pub(crate) fn close_now(&self) {
        self.close_cause.store(FORCED, Ordering::SeqCst);
        self.close.cancel();
    }

    /// Closes the socket because the controller is shutting down, by `deadline`: the read loop
    /// sends a going-away close frame before it ends and does not wait for the agent's answer. Only
    /// an open session becomes a shutdown: one already forced closed (a revocation, a newer
    /// connection, a failed probe) keeps its silent drop.
    pub(crate) fn close_for_shutdown(&self, deadline: Instant) {
        *lock(&self.shutdown_deadline) = Some(deadline);
        let _ =
            self.close_cause
                .compare_exchange(OPEN, SHUTDOWN, Ordering::SeqCst, Ordering::SeqCst);
        self.close.cancel();
    }

    /// Whether the socket is closing for a shutdown, and nothing has forced it closed since.
    pub(crate) fn is_shutting_down(&self) -> bool {
        self.close_cause.load(Ordering::SeqCst) == SHUTDOWN
    }

    /// The drain's deadline while [`Self::is_shutting_down`], else none.
    pub(crate) fn shutdown_deadline(&self) -> Option<Instant> {
        if self.is_shutting_down() {
            *lock(&self.shutdown_deadline)
        } else {
            None
        }
    }

    /// The sending end of the session's buffer.
    pub(crate) fn sender(&self) -> &mpsc::Sender<Envelope> {
        &self.send
    }

    /// The probe's clock: nanoseconds since the session started.
    pub(crate) fn elapsed_nanos(&self) -> i64 {
        i64::try_from(self.started.elapsed().as_nanos()).unwrap_or(i64::MAX)
    }

    /// Records a pong arriving now.
    pub(crate) fn record_pong(&self) {
        self.last_pong_at
            .store(self.elapsed_nanos(), Ordering::SeqCst);
    }

    /// When the last pong arrived, on the probe's clock.
    pub(crate) fn last_pong_at(&self) -> i64 {
        self.last_pong_at.load(Ordering::SeqCst)
    }

    /// Whether the agent's credential was withdrawn while this session lived.
    pub(crate) fn is_revoked(&self) -> bool {
        self.revoked.load(Ordering::SeqCst)
    }

    /// Marks the session revoked. A revoked socket is a forced close, even when a shutdown began
    /// first: its peer is dropped without the going-away frame.
    pub(crate) fn mark_revoked(&self) {
        self.revoked.store(true, Ordering::SeqCst);
        self.close_cause.store(FORCED, Ordering::SeqCst);
    }
}

impl Hub {
    /// Makes `session` the agent's live one without a socket or a database write, for a test of
    /// the hub's bookkeeping alone.
    #[cfg(test)]
    pub(crate) fn install_session_for_test(&self, session: &Arc<Session>) {
        lock(&self.inner.registry)
            .sessions
            .insert(session.agent_id().to_owned(), Arc::clone(session));
    }

    /// The number of pending entries.
    #[cfg(test)]
    pub(crate) fn pending_count_for_test(&self) -> usize {
        self.inner.pending.len()
    }

    /// Installs `session` as the agent's live session and marks the agent online, under the
    /// agent's write lock (`becomeOnline`). A previous session still on record is forced closed,
    /// so it stops ingesting. Refused, and `false`, when the credential the socket authenticated
    /// on is no longer the agent's: a revocation or a re-enrollment committed in between.
    pub(crate) async fn become_online(&self, session: &Arc<Session>) -> bool {
        let write_lock = self.write_lock(session.agent_id());
        let _held = write_lock.lock().await;
        if !self.credential_still_valid(session).await {
            return false;
        }
        let previous = {
            let mut registry = lock(&self.inner.registry);
            registry.registrations += 1;
            let registration = registry.registrations;
            registry
                .registered
                .insert(session.agent_id().to_owned(), registration);
            registry
                .sessions
                .insert(session.agent_id().to_owned(), Arc::clone(session))
        };
        if let Some(previous) = previous {
            previous.close_now();
        }
        let now = self.clock().now();
        if let Err(error) =
            agents::update_agent_status(self.db(), session.agent_id(), "online", "", now).await
        {
            tracing::warn!(agent_id = session.agent_id(), err = %error, "set agent online");
        }
        // A new connection invalidates what the previous one said about Compose capability;
        // cleared under the same lock, so no report from this session can be overwritten by it.
        if let Err(error) =
            agents::clear_agent_compose_capability(self.db(), session.agent_id()).await
        {
            tracing::warn!(agent_id = session.agent_id(), err = %error, "clear compose capability");
        }
        self.publish_agent_status(session.agent_id(), "online");
        self.metrics().set_agent_connected(session.agent_id(), true);
        true
    }

    /// Whether the credential `session` authenticated on is still the agent's
    /// (`credentialStillValid`). Callers hold the agent's write lock. A read failure answers no.
    pub(crate) async fn credential_still_valid(&self, session: &Session) -> bool {
        let agent_id = session.agent_id();
        match agents::get_agent_by_id(self.db(), agent_id).await {
            Err(error) => {
                tracing::warn!(agent_id, err = %error, "re-read agent credential");
                false
            }
            Ok(None) => {
                tracing::warn!(
                    agent_id,
                    err = "sql: no rows in result set",
                    "re-read agent credential"
                );
                false
            }
            Ok(Some(current)) if current.revoked_at.is_some() => {
                tracing::info!(agent_id, "refusing a session for a revoked agent");
                false
            }
            // Compared for equality: what must be ruled out is the row having moved on.
            Ok(Some(current)) if current.token_hash != session.token_hash => {
                tracing::info!(
                    agent_id,
                    "refusing a session whose credential has been replaced"
                );
                false
            }
            Ok(Some(_)) => true,
        }
    }

    /// Drops `session` from the session map only while it is the agent's live one, reporting
    /// whether it was (`unregisterIfCurrent`): a dead session's teardown must never remove its
    /// replacement.
    pub(crate) fn unregister_if_current(&self, session: &Arc<Session>) -> bool {
        let mut registry = lock(&self.inner.registry);
        let current = registry
            .sessions
            .get(session.agent_id())
            .is_some_and(|current| Arc::ptr_eq(current, session));
        if current {
            registry.sessions.remove(session.agent_id());
        }
        current
    }

    /// Evicts `session` and, only when it was the live one, marks the agent offline, under the
    /// agent's write lock (`becomeOfflineIfCurrent`), so a reconnect's online write can never be
    /// clobbered by this teardown's offline write.
    pub(crate) async fn become_offline_if_current(&self, session: &Arc<Session>) -> bool {
        let write_lock = self.write_lock(session.agent_id());
        let _held = write_lock.lock().await;
        self.revoke_cluster_wide_authority_if_held_by(session);
        if !self.unregister_if_current(session) {
            return false;
        }
        let agent_id = session.agent_id();
        let now = self.clock().now();
        if let Err(error) =
            agents::update_agent_status(self.db(), agent_id, "offline", "", now).await
        {
            tracing::warn!(agent_id, err = %error, "set agent offline");
        }
        // Capability belongs to a session, and this one has ended.
        if let Err(error) = agents::clear_agent_compose_capability(self.db(), agent_id).await {
            tracing::warn!(agent_id, err = %error, "clear compose capability");
        }
        self.publish_agent_status(agent_id, "offline");
        self.metrics().set_agent_connected(agent_id, false);
        true
    }
}
