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

//! The agent hub (`internal/transport/hub`): every agent's WebSocket session on the controller
//! side, what each agent says over it, and what the controller sends back.
//!
//! - [`session`]: the session, its registration as the agent's live one and its teardown, both
//!   under the agent's own write lock;
//! - `connect`: `GET /api/agents/connect`, the bearer check, the read loop and the dispatch of
//!   each message; [`hello`]: the first message, which must be a hello at the one protocol
//!   version;
//! - `link`: the write loop and the liveness probe;
//! - [`pending`]: an action waiting for its agent's answer, bound to the session it was sent on
//!   (decision 4 of the M4 plan);
//! - [`intake`], [`inventory`], [`authority`], [`node_binding`], [`docker_events`]: what the
//!   agent reports, persisted;
//! - [`streams`] and [`terminal`]: log streams and terminal frames routed to their consumers;
//! - `revoke` and `drain`: a withdrawn credential fenced off, and every session closed at
//!   shutdown.

use std::collections::{BTreeMap, HashMap};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use clock::Clock;
use runhold_protocol::go_text::quote;
use service_kit::tokio_util::task::TaskTracker;
use sqlx::SqlitePool;
use tokio::sync::Notify;

use crate::eventbus::{Bus, Event, EventType};
use crate::metrics::Recorder;

pub mod authority;
mod connect;
pub mod docker_events;
mod drain;
pub mod hello;
pub mod intake;
pub mod inventory;
mod link;
pub mod node_binding;
pub mod pending;
mod revoke;
pub mod session;
pub mod streams;
pub mod terminal;

#[cfg(test)]
pub(crate) mod testing;

pub use connect::parse_bearer_token;
pub use pending::{PendingEntry, PendingOutcome, Recipient};

use session::Session;

/// The per-agent outbound buffer (`sessionSendBufSize`).
pub const SESSION_SEND_BUFFER: usize = 64;

/// The probe cadence of a hub built without a ping configuration (`defaultPingInterval`), the
/// configuration's default.
pub const DEFAULT_PING_INTERVAL: Duration = Duration::from_secs(30);

/// How long a probe waits for its pong by default (`defaultPingTimeout`).
pub const DEFAULT_PING_TIMEOUT: Duration = Duration::from_secs(10);

/// The payload key of a status in every `*.status_changed` event (`payloadKeyStatus`).
pub(crate) const PAYLOAD_KEY_STATUS: &str = "status";

/// The payload key of the status before (`payloadKeyPreviousStatus`).
pub(crate) const PAYLOAD_KEY_PREVIOUS_STATUS: &str = "previousStatus";

/// The payload key of a resource's name, also the allowed Docker actor attribute
/// (`payloadKeyName`).
pub(crate) const PAYLOAD_KEY_NAME: &str = "name";

/// The payload of an `agent.status_changed` that announces a change to the agent's row with its
/// status unchanged (a refused hello's reason in `last_error`, finding 248): the console
/// refetches its agent views on any `agent.status_changed`. On the wire it is the status event's
/// `{"agentId","status"}`; its own type keeps it from the notifier, which reads the
/// `BTreeMap` payload of a status transition and would take an `offline` here for a new one,
/// restarting the agent's `agent.offline` alert.
#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct AgentRowChanged {
    /// The agent whose row changed.
    pub(crate) agent_id: String,
    /// Its stored status, unchanged.
    pub(crate) status: String,
}

/// The `agent.status_changed` event [`AgentRowChanged`] describes.
pub(crate) fn agent_row_changed(agent_id: &str, status: &str) -> Event {
    Event::new(
        EventType::AgentStatusChanged,
        AgentRowChanged {
            agent_id: agent_id.to_owned(),
            status: status.to_owned(),
        },
    )
}

/// How many consecutive probes may go unanswered before the socket is closed
/// (`maxMissedPongs`): one miss is routinely a read loop busy with a large write.
pub const MAX_MISSED_PONGS: u32 = 2;

/// A send that did not reach the agent's session.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[non_exhaustive]
pub enum SendError {
    /// The agent has no session (`ErrAgentNotConnected`).
    #[error("send to agent {}: agent not connected", quote(.0))]
    NotConnected(String),
    /// The session closed before the frame was queued (`ErrAgentSessionClosed`).
    #[error("send to agent {}: agent session closed", quote(.0))]
    SessionClosed(String),
    /// The session's buffer is full; transient (`ErrAgentSendBufferFull`).
    #[error("send to agent {}: agent send buffer full", quote(.0))]
    BufferFull(String),
    /// The caller gave up before the frame was queued (`context.Canceled`).
    #[error("send to agent {}: context canceled", quote(.0))]
    Canceled(String),
    /// The frame needs a session that said what the agent runs as, and this one did not.
    #[error("send to agent {}: its session has not said what it runs as", quote(.0))]
    Unidentified(String),
    /// The frame is a pinned digest refresh, and this session's agent predates it.
    #[error("send to agent {}: agent too old for a pinned refresh", quote(.0))]
    NoPinnedRefresh(String),
    /// The frame could not be encoded.
    #[error("send to agent {}: {reason}", quote(.agent_id))]
    Encode {
        /// The agent.
        agent_id: String,
        /// Why.
        reason: String,
    },
}

/// The liveness probe's cadence (`WithPingConfig`).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct PingConfig {
    /// How often each session is probed.
    pub interval: Duration,
    /// How long one probe waits for its pong.
    pub timeout: Duration,
}

impl Default for PingConfig {
    fn default() -> Self {
        Self {
            interval: DEFAULT_PING_INTERVAL,
            timeout: DEFAULT_PING_TIMEOUT,
        }
    }
}

impl PingConfig {
    /// `interval` and `timeout`, a zero keeping the default, and a timeout at or above the
    /// interval clamped to half of it, so a probe is never still waiting when the next is due
    /// (`WithPingConfig`).
    #[must_use]
    pub fn new(interval: Duration, timeout: Duration) -> Self {
        let mut config = Self::default();
        if !interval.is_zero() {
            config.interval = interval;
        }
        if !timeout.is_zero() {
            config.timeout = timeout;
        }
        if config.timeout >= config.interval {
            config.timeout = config.interval / 2;
        }
        config
    }
}

/// The agent hub. Cheap to clone: every clone is the same hub.
#[derive(Clone)]
pub struct Hub {
    inner: Arc<Inner>,
}

impl std::fmt::Debug for Hub {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.debug_struct("Hub").finish_non_exhaustive()
    }
}

/// The sessions and the accepted connections (`hub.mu`'s fields).
#[derive(Default)]
struct Registry {
    /// Each agent's live session.
    sessions: HashMap<String, Arc<Session>>,
    /// Every accepted connection, from just after the upgrade until its teardown has finished:
    /// a session registers only once its loop runs, so the session map can miss one in flight.
    conns: Vec<Arc<Session>>,
    /// Set once by the drain and never cleared: a connection accepted afterwards is refused.
    draining: bool,
    /// How many sessions have registered: the clock a refused hello is judged against.
    registrations: u64,
    /// Each agent's latest registration on [`Self::registrations`]'s clock, so a refused
    /// connection's late write can tell that a newer session has spoken for the agent.
    registered: HashMap<String, u64>,
}

struct Inner {
    db: SqlitePool,
    bus: Option<Bus>,
    clock: Arc<dyn Clock>,
    metrics: Arc<dyn Recorder>,
    ping: PingConfig,
    registry: Mutex<Registry>,
    /// Woken whenever a connection leaves [`Registry::conns`].
    conn_left: Notify,
    /// The per-agent write locks (`writeLocks`): never removed; bounded by the agents ever seen.
    write_locks: Mutex<HashMap<String, Arc<tokio::sync::Mutex<()>>>>,
    pending: pending::Table,
    streams: streams::Table,
    terminals: terminal::Table,
    authority: authority::State,
    /// Where every socket's task runs, apart from the HTTP server's drain (finding 115).
    tracker: TaskTracker,
    /// A test's hold on the refused-hello write, when one is set.
    #[cfg(test)]
    refusal_gate: Mutex<Option<hello::RefusalGate>>,
}

/// Locks `mutex`. Every critical section in the hub is a few map operations that cannot leave
/// the map half-changed, so a lock poisoned by a panic elsewhere is still consistent.
pub(crate) fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(PoisonError::into_inner)
}

impl Hub {
    /// A hub writing to `db`, publishing on `bus` when there is one, reading the time from
    /// `clock`, and probing each session as `ping` says.
    #[must_use]
    pub fn new(
        db: SqlitePool,
        bus: Option<Bus>,
        clock: Arc<dyn Clock>,
        metrics: Arc<dyn Recorder>,
        ping: PingConfig,
    ) -> Self {
        Self {
            inner: Arc::new(Inner {
                db,
                bus,
                clock,
                metrics,
                ping,
                registry: Mutex::default(),
                conn_left: Notify::new(),
                write_locks: Mutex::default(),
                pending: pending::Table::default(),
                streams: streams::Table::default(),
                terminals: terminal::Table::default(),
                authority: authority::State::default(),
                tracker: TaskTracker::new(),
                #[cfg(test)]
                refusal_gate: Mutex::default(),
            }),
        }
    }

    /// The database every write goes to.
    pub(crate) fn db(&self) -> &SqlitePool {
        &self.inner.db
    }

    /// The bus events are published on, when there is one.
    pub(crate) fn bus(&self) -> Option<&Bus> {
        self.inner.bus.as_ref()
    }

    /// The injected clock.
    pub(crate) fn clock(&self) -> &dyn Clock {
        self.inner.clock.as_ref()
    }

    /// The metric calls.
    pub(crate) fn metrics(&self) -> &dyn Recorder {
        self.inner.metrics.as_ref()
    }

    /// The agent's live session, if it has one. Taken under the registry lock alone, so it is
    /// never nested inside another hub lock.
    pub(crate) fn current_session(&self, agent_id: &str) -> Option<Arc<Session>> {
        lock(&self.inner.registry).sessions.get(agent_id).cloned()
    }

    /// Whether the agent's live connection executes a pinned digest refresh; `false` with none.
    #[must_use]
    pub fn pins_refreshes(&self, agent_id: &str) -> bool {
        self.current_session(agent_id)
            .is_some_and(|session| session.pins_refreshes())
    }

    /// The controller-assigned identity of the agent's live connection (`CurrentSessionID`), the
    /// read side of the coverage algorithm's session fence. Never persisted: a session identity
    /// means something only while its connection lives.
    #[must_use]
    pub fn current_session_id(&self, agent_id: &str) -> Option<String> {
        self.current_session(agent_id)
            .map(|session| session.session_id().to_owned())
    }

    /// Whether `session` is still the agent's registered one (`isCurrentSession`).
    pub(crate) fn is_current(&self, session: &Arc<Session>) -> bool {
        lock(&self.inner.registry)
            .sessions
            .get(session.agent_id())
            .is_some_and(|current| Arc::ptr_eq(current, session))
    }

    /// The mutex serializing, for one agent across its sessions, the handling of each message
    /// and the online and offline transitions (`agentWriteLock`).
    pub(crate) fn write_lock(&self, agent_id: &str) -> Arc<tokio::sync::Mutex<()>> {
        let mut locks = lock(&self.inner.write_locks);
        Arc::clone(locks.entry(agent_id.to_owned()).or_default())
    }

    /// Publishes `event` when the hub has a bus.
    pub(crate) fn publish(&self, event: &Event) {
        if let Some(bus) = self.bus() {
            bus.publish(event);
        }
    }

    /// Announces the agent's connection status (`publishAgentStatus`).
    pub(crate) fn publish_agent_status(&self, agent_id: &str, status: &str) {
        if self.bus().is_none() {
            return;
        }
        let payload: BTreeMap<&str, String> = BTreeMap::from([
            ("agentId", agent_id.to_owned()),
            (PAYLOAD_KEY_STATUS, status.to_owned()),
        ]);
        self.publish(&Event::new(EventType::AgentStatusChanged, payload));
    }

    /// Announces a change to the agent's row that left its status as it was
    /// ([`AgentRowChanged`]): the console refetches the agent and shows the change.
    pub(crate) fn publish_agent_row_changed(&self, agent_id: &str, status: &str) {
        self.publish(&agent_row_changed(agent_id, status));
    }

    /// Announces that the agent's credential was withdrawn (`publishAgentRevoked`): subscribers
    /// that read a vanished agent as an outage tell an intentional removal from a failure.
    pub(crate) fn publish_agent_revoked(&self, agent_id: &str) {
        if self.bus().is_none() {
            return;
        }
        let payload: BTreeMap<&str, String> = BTreeMap::from([("agentId", agent_id.to_owned())]);
        self.publish(&Event::new(EventType::AgentRevoked, payload));
    }

    /// The tracker every socket's task runs on.
    pub(crate) fn tracker(&self) -> &TaskTracker {
        &self.inner.tracker
    }
}
