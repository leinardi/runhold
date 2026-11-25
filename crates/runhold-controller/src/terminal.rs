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

//! The controller's browser terminal sessions (`internal/terminal`): the container's agent
//! resolved, the start dispatched through the hub, the session's lifetime, its audit records and
//! the active-session gauge.
//!
//! A session is welded to no browser connection: it starts, is attached and detached any number
//! of times, and ends exactly once. One actor task per session (`session`) owns every state
//! transition; the [`Manager`] owns only the session map, the limits, and the three tokens that
//! bound everything at shutdown ([`Manager::close`], first in the shutdown sequence).
//!
//! - [`attachment`]: one browser connection's handle on a session, and the frames it reads;
//! - [`output_log`]: the 256 KiB replay ring, memory only;
//! - `audit_queue`: the records a session writes on its own, never dropped and never waited on;
//! - `records`: what each audit record says (never a byte of session output).

use std::collections::HashMap;
use std::fmt;
use std::sync::atomic::AtomicBool;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use clock::Clock;
use futures_util::future::BoxFuture;
use jiff::Timestamp;
use runhold_protocol::go_text::quote;
use runhold_protocol::wire::{Envelope, TERMINAL_END_BUDGET};
use service_kit::tokio_util::sync::CancellationToken;
use service_kit::tokio_util::task::TaskTracker;
use sqlx::SqlitePool;
use tokio::sync::{Notify, mpsc, oneshot};

use crate::audit::{Auditor, Event, Trigger};
use crate::auth::identity::{Identity, Source};
use crate::config::Terminal;
use crate::db::repo::containers;
use crate::eventbus::Bus;
use crate::hub::terminal::TerminalSink;
use crate::hub::{Hub, SendError};
use crate::metrics::Recorder;

pub mod attachment;
mod audit_queue;
mod envelopes;
mod manager;
pub mod output_log;
mod records;
mod session;
mod shutdown;
mod timers;

#[cfg(test)]
pub(crate) mod tests;

pub use attachment::{Attachment, Frame};
pub use shutdown::CloseError;

use audit_queue::AuditQueue;
use session::Command;

/// How long a session waits for the agent's first answer to its start (`startupTimeout`): an
/// agent that took the action and died would otherwise strand the browser until the lifetime.
pub const STARTUP_TIMEOUT: Duration = Duration::from_secs(15);

/// What [`Manager::close`] needs to end every session in order and drain their records
/// (`CloseBudget`): its orderly share holds [`ENDING_TIMEOUT`] and the forced-close wait.
pub const CLOSE_BUDGET: Duration = Duration::from_secs(16);

/// The room [`ENDING_TIMEOUT`] leaves for the stop and the end to cross a busy connection.
const ENDING_TRANSIT: Duration = Duration::from_secs(5);

/// How long an ending session waits for the agent's `terminal.end` (`endingTimeout`): well past
/// the agent's own budget for it, so a wait that expires first is rare.
pub const ENDING_TIMEOUT: Duration = TERMINAL_END_BUDGET.saturating_add(ENDING_TRANSIT);

/// How many commands may wait for an actor (`commandBufSize`); the caller still awaits its reply.
const COMMAND_BUFFER: usize = 8;

/// The bound of an audit write a caller waits for and fails on (`syncAuditTimeout`).
const SYNC_AUDIT_TIMEOUT: Duration = Duration::from_secs(5);

/// The end reasons and detach reasons the controller writes: protocol values the browser and the
/// audit trail read.
pub mod reason {
    /// The browser went away.
    pub const CLIENT_DISCONNECTED: &str = "client_disconnected";
    /// The browser sent nothing for the read deadline.
    pub const READ_DEADLINE: &str = "read_deadline";
    /// The browser fell out of the replay ring.
    pub const SLOW_CLIENT: &str = "slow_client";
    /// Another connection took the session over.
    pub const SUPERSEDED: &str = "superseded";
    /// Nobody typed for `terminal.max_idle`.
    pub const IDLE_TIMEOUT: &str = "idle_timeout";
    /// The session outlived `terminal.max_session_lifetime`.
    pub const LIFETIME_EXCEEDED: &str = "lifetime_exceeded";
    /// The agent never answered the start.
    pub const START_TIMEOUT: &str = "start_timeout";
    /// The start could not be dispatched.
    pub const START_FAILED: &str = "start_failed";
    /// The controller is shutting down.
    pub const CONTROLLER_SHUTDOWN: &str = "controller_shutdown";
    /// The hub dropped one of the session's frames.
    pub const CONTROLLER_OVERRUN: &str = "controller_overrun";
    /// An operator ended it.
    pub const ENDED_BY_OPERATOR: &str = "ended_by_operator";
    /// The agent's socket went away.
    pub const AGENT_DISCONNECTED: &str = "agent_disconnected";
    /// The agent's own reason for a stop it carried out.
    pub const AGENT_STOPPED: &str = "stopped";
}

/// Why a terminal call did nothing (Go's sentinel errors, with their texts).
#[derive(Debug, thiserror::Error)]
#[non_exhaustive]
pub enum TerminalError {
    /// `terminal.enabled` is off (`ErrDisabled`).
    #[error("terminal disabled")]
    Disabled,
    /// The inventory has no such container (`ErrContainerNotFound`).
    #[error("container not found")]
    ContainerNotFound,
    /// No agent manages the container (`ErrNoAgent`).
    #[error("no agent is managing this container")]
    NoAgent,
    /// A configured limit is reached (`ErrSessionLimit`).
    #[error("terminal session limit reached")]
    SessionLimit,
    /// The manager is shutting down (`ErrClosing`).
    #[error("terminal manager is closing")]
    Closing,
    /// No live session has the ID (`ErrSessionNotFound`).
    #[error("terminal session not found")]
    SessionNotFound,
    /// The caller is not the session's owner (`ErrNotOwner`).
    #[error("terminal session belongs to another identity")]
    NotOwner,
    /// The agent has not reported the session started (`ErrSessionStarting`).
    #[error("terminal session is still starting")]
    SessionStarting,
    /// The session began ending (`ErrSessionEnding`).
    #[error("terminal session is ending")]
    SessionEnding,
    /// A live attachment exists and was not claimed (`ErrAlreadyAttached`).
    #[error("terminal session is attached elsewhere")]
    AlreadyAttached,
    /// The attachment was replaced or detached (`ErrStaleAttachment`).
    #[error("terminal attachment is no longer current")]
    StaleAttachment,
    /// The session's outbound queue is full; the chunk is dropped (`ErrOutboundFull`).
    #[error("terminal outbound queue is full")]
    OutboundFull,
    /// The client retried with the attachment that was taken from it (`PreviousAbortedError`).
    #[error("previous terminal attachment aborted: {0}")]
    PreviousAborted(String),
    /// The container lookup failed.
    #[error("get container {}: {source}", quote(.container_id))]
    Lookup {
        /// The container asked for.
        container_id: String,
        /// The database's failure.
        #[source]
        source: sqlx::Error,
    },
    /// A user-driven audit record could not be written; nothing was done.
    #[error("record {action} audit: {reason}")]
    Audit {
        /// The record's action.
        action: &'static str,
        /// Why.
        reason: AuditFailure,
    },
    /// The hub refused the start.
    #[error("send terminal start to agent {}: {source}", quote(.agent_id))]
    Send {
        /// The agent.
        agent_id: String,
        /// The hub's refusal.
        #[source]
        source: SendError,
    },
    /// The start could not be encoded.
    #[error("build terminal start envelope: {0}")]
    Build(String),
    /// The caller's deadline passed before the session answered.
    #[error("await terminal command reply: context deadline exceeded")]
    Timeout,
}

/// Why an audit write failed, in the words the record's failure is reported in.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{0}")]
pub struct AuditFailure(pub String);

impl AuditFailure {
    /// The write was abandoned because the audit lifetime ended.
    #[must_use]
    pub fn canceled() -> Self {
        Self("context canceled".to_owned())
    }

    /// The write took longer than its bound.
    #[must_use]
    pub fn deadline() -> Self {
        Self("context deadline exceeded".to_owned())
    }
}

/// Who a session belongs to: the identity pair, not the connection (`Owner`). Only the owner may
/// attach; any admin may end a session. Every local-admin login shares one owner.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub struct Owner {
    /// What vouched for the identity.
    pub source: Source,
    /// The user or token name.
    pub actor: String,
}

impl Owner {
    /// The owner `identity` is.
    #[must_use]
    pub fn of(identity: &Identity) -> Self {
        Self {
            source: identity.source,
            actor: identity.actor.clone(),
        }
    }
}

/// A browser's request for a new session (`StartParams`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct StartParams {
    /// The container.
    pub container_id: String,
    /// A custom command; empty probes `terminal.default_shells` in order.
    pub cmd: String,
    /// The TTY width.
    pub cols: u16,
    /// The TTY height.
    pub rows: u16,
}

/// A re-attach request (`AttachParams`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct AttachParams {
    /// The session.
    pub session_id: String,
    /// The attachment the client believes it holds; naming the live one replaces it without a
    /// claim, since the client is reconnecting to itself.
    pub previous_attachment_id: String,
    /// Claims a live attachment held by another connection of the same owner; without it a live
    /// attachment is never displaced, which is what makes takeover loops impossible.
    pub takeover: bool,
    /// The TTY width.
    pub cols: u16,
    /// The TTY height.
    pub rows: u16,
}

/// What a live session is doing, as the session list reports it.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SessionState {
    /// The agent has not reported the shell yet.
    Starting,
    /// A browser is attached.
    Attached,
    /// Nobody is attached; the PTY runs on.
    Detached,
    /// A stop was sent and the agent's end is awaited.
    Ending,
}

impl SessionState {
    /// The text the API writes.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Starting => "starting",
            Self::Attached => "attached",
            Self::Detached => "detached",
            Self::Ending => "ending",
        }
    }
}

/// A point-in-time description of a live session (`SessionInfo`); never any output.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SessionInfo {
    /// The session.
    pub id: String,
    /// Its container.
    pub container_id: String,
    /// The container's name.
    pub container_name: String,
    /// The container's node.
    pub node_id: String,
    /// The agent the session runs on.
    pub agent_id: String,
    /// Who started it.
    pub owner: Owner,
    /// The shell the agent resolved; empty while starting.
    pub shell: String,
    /// What it is doing.
    pub state: SessionState,
    /// When it was accepted.
    pub started_at: Timestamp,
    /// When stdin last arrived (initially the start).
    pub last_input_at: Timestamp,
    /// When the current attachment began; `None` until one did.
    pub attached_at: Option<Timestamp>,
    /// When the session was last detached; cleared on each attach.
    pub detached_at: Option<Timestamp>,
    /// How many attachments the session has had.
    pub attach_count: i64,
}

/// The waits the actors run on; tests shorten them.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Timing {
    /// The wait for the agent's first answer.
    pub startup: Duration,
    /// The wait for the agent's `terminal.end` once a stop was sent.
    pub ending: Duration,
}

impl Default for Timing {
    fn default() -> Self {
        Self {
            startup: STARTUP_TIMEOUT,
            ending: ENDING_TIMEOUT,
        }
    }
}

/// What the manager needs from the agent hub (`agentHub`), so its tests can run on a fake.
pub trait AgentHub: Send + Sync + fmt::Debug {
    /// Registers the session's sink and enqueues its `terminal.start` on the agent's live
    /// session, binding the sink to that session.
    ///
    /// # Errors
    ///
    /// [`SendError`] when the agent has no session or refused the frame; nothing is registered.
    fn send_and_register_terminal_sink(
        &self,
        session_id: &str,
        agent_id: &str,
        envelope: Envelope,
    ) -> Result<TerminalSink, SendError>;

    /// Removes the session's sink.
    fn unregister_terminal_sink(&self, session_id: &str);

    /// Queues `envelope` for the agent, waiting for room until `cancel` fires.
    fn send_wait<'call>(
        &'call self,
        cancel: &'call CancellationToken,
        agent_id: &'call str,
        envelope: Envelope,
    ) -> BoxFuture<'call, Result<(), SendError>>;
}

impl AgentHub for Hub {
    fn send_and_register_terminal_sink(
        &self,
        session_id: &str,
        agent_id: &str,
        envelope: Envelope,
    ) -> Result<TerminalSink, SendError> {
        Self::send_and_register_terminal_sink(self, session_id, agent_id, envelope)
    }

    fn unregister_terminal_sink(&self, session_id: &str) {
        Self::unregister_terminal_sink(self, session_id);
    }

    fn send_wait<'call>(
        &'call self,
        cancel: &'call CancellationToken,
        agent_id: &'call str,
        envelope: Envelope,
    ) -> BoxFuture<'call, Result<(), SendError>> {
        Box::pin(Self::send_wait(self, cancel, agent_id, envelope))
    }
}

/// What the manager writes its audit records through (`audit.Auditor`), so its tests can fail or
/// hold a write.
pub trait RecordAudit: Send + Sync + fmt::Debug {
    /// Writes `event`; a write still running when `cancel` fires is abandoned, and one asked for
    /// after it fails at once, as Go's canceled context fails it.
    fn record<'call>(
        &'call self,
        event: &'call mut Event,
        cancel: &'call CancellationToken,
    ) -> BoxFuture<'call, Result<(), AuditFailure>>;
}

impl RecordAudit for Auditor {
    fn record<'call>(
        &'call self,
        event: &'call mut Event,
        cancel: &'call CancellationToken,
    ) -> BoxFuture<'call, Result<(), AuditFailure>> {
        Box::pin(async move {
            if cancel.is_cancelled() {
                return Err(AuditFailure::canceled());
            }
            tokio::select! {
                () = cancel.cancelled() => Err(AuditFailure::canceled()),
                written = Self::record(self, event) => {
                    written.map_err(|error| AuditFailure(error.to_string()))
                }
            }
        })
    }
}

/// The trigger a session's owner records (`triggerFromSource`): an API token, or a person.
#[must_use]
pub const fn trigger_of(source: Source) -> Trigger {
    match source {
        Source::ApiToken => Trigger::ApiToken,
        Source::None | Source::ReverseProxy | Source::LocalAdmin | Source::Scheduler => {
            Trigger::Manual
        }
    }
}

/// Starts, tracks and ends terminal sessions (`Manager`). Cheap to clone; clones share state.
///
/// Its lock covers the map, the limit counters, the pending starts and the closing flag, never
/// a wait on a session, an agent or the database.
#[derive(Clone)]
pub struct Manager {
    inner: Arc<Inner>,
}

impl fmt::Debug for Manager {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.debug_struct("Manager").finish_non_exhaustive()
    }
}

/// What every session and the manager share.
struct Inner {
    db: SqlitePool,
    hub: Arc<dyn AgentHub>,
    auditor: Arc<dyn RecordAudit>,
    bus: Option<Bus>,
    config: Terminal,
    clock: Arc<dyn Clock>,
    metrics: Arc<dyn Recorder>,
    timing: Timing,
    /// Cancelled last, as forced cleanup: the actors and the stops select on it.
    lifecycle: CancellationToken,
    /// Cancelled first at close: the starts and the senders' waits on the hub.
    ops: CancellationToken,
    /// Cancelled once the audit queue drained: every audit write is bounded by it.
    audit_closed: CancellationToken,
    audit_queue: AuditQueue,
    actors: TaskTracker,
    registry: Mutex<Registry>,
    /// Woken when the last pending start settles.
    settled: Notify,
}

/// The manager's locked state.
#[derive(Default)]
struct Registry {
    sessions: HashMap<String, Arc<Handle>>,
    owners: HashMap<Owner, i64>,
    agents: HashMap<String, i64>,
    pending_starts: i64,
    closing: bool,
}

/// The manager's handle on one session.
struct Handle {
    facts: Arc<Facts>,
    commands: mpsc::Sender<Command>,
    /// Cancelled as the actor exits.
    ended: CancellationToken,
}

/// What a session is, fixed at its start.
struct Facts {
    id: String,
    agent_id: String,
    node_id: String,
    container_id: String,
    container_name: String,
    owner: Owner,
    trigger: Trigger,
    started_at: Timestamp,
    /// The browser asked for its own command.
    custom: bool,
    /// Whether the reservation was given back, read and written under the registry lock.
    released: AtomicBool,
}

impl Manager {
    /// A manager starting sessions through `hub` on the containers in `db`, auditing through
    /// `auditor`, announcing on `bus`; its audit queue's worker starts here, so it must be built
    /// on the runtime.
    #[must_use]
    pub fn new(
        db: SqlitePool,
        hub: Arc<dyn AgentHub>,
        auditor: Arc<dyn RecordAudit>,
        bus: Option<Bus>,
        config: Terminal,
        clock: Arc<dyn Clock>,
        metrics: Arc<dyn Recorder>,
    ) -> Self {
        Self::with_timing(
            db,
            hub,
            auditor,
            bus,
            config,
            clock,
            metrics,
            Timing::default(),
        )
    }

    /// [`Self::new`] with its waits given.
    #[must_use]
    #[expect(
        clippy::too_many_arguments,
        reason = "the wiring's collaborators, each a distinct dependency; a builder would only \
                  rename them"
    )]
    pub fn with_timing(
        db: SqlitePool,
        hub: Arc<dyn AgentHub>,
        auditor: Arc<dyn RecordAudit>,
        bus: Option<Bus>,
        config: Terminal,
        clock: Arc<dyn Clock>,
        metrics: Arc<dyn Recorder>,
        timing: Timing,
    ) -> Self {
        let audit_closed = CancellationToken::new();
        let audit_queue = AuditQueue::new(audit_closed.clone(), Arc::clone(&auditor));
        Self {
            inner: Arc::new(Inner {
                db,
                hub,
                auditor,
                bus,
                config,
                clock,
                metrics,
                timing,
                lifecycle: CancellationToken::new(),
                ops: CancellationToken::new(),
                audit_closed,
                audit_queue,
                actors: TaskTracker::new(),
                registry: Mutex::default(),
                settled: Notify::new(),
            }),
        }
    }

    /// Whether `terminal.enabled` is on.
    #[must_use]
    pub fn enabled(&self) -> bool {
        self.inner.config.enabled
    }

    /// Resolves the container's agent, records the acceptance, dispatches `terminal.start`, and
    /// returns the first attachment (`Start`). The reservation comes before the record, so two
    /// starts cannot both pass a limit; the record before the dispatch, so an accepted session is
    /// never invisible; and the closing check sits in the dispatch's critical section, so a
    /// start can never slip past a close that already took its snapshot.
    ///
    /// # Errors
    ///
    /// [`TerminalError`] naming why nothing was started.
    pub async fn start(
        &self,
        identity: &Identity,
        params: StartParams,
    ) -> Result<Attachment, TerminalError> {
        if !self.inner.config.enabled {
            return Err(TerminalError::Disabled);
        }
        let container = containers::get_container_by_id(&self.inner.db, &params.container_id)
            .await
            .map_err(|source| TerminalError::Lookup {
                container_id: params.container_id.clone(),
                source,
            })?
            .ok_or(TerminalError::ContainerNotFound)?;
        let agent_id = container
            .agent_id
            .clone()
            .filter(|agent| !agent.is_empty())
            .ok_or(TerminalError::NoAgent)?;
        let owner = Owner::of(identity);
        let mut reservation = self.reserve(&owner, &agent_id)?;
        let session_id = uuid::Uuid::new_v4().to_string();
        self.record_start_audit(&owner, &params, &session_id, &container)
            .await?;
        reservation.keep();
        let facts = Facts {
            id: session_id,
            agent_id,
            node_id: container.node_id.clone().unwrap_or_default(),
            container_id: container.container_id.clone(),
            container_name: container.name.clone(),
            trigger: trigger_of(owner.source),
            owner,
            started_at: self.inner.clock.now(),
            custom: !params.cmd.is_empty(),
            released: AtomicBool::new(false),
        };
        let (handle, attachment, dispatched) = self.new_session(facts);
        self.dispatch_start(&handle, dispatched, &params)?;
        Ok(attachment)
    }

    /// Locks the registry. Every critical section is a few map operations that cannot leave it
    /// half-changed, so a lock poisoned elsewhere is still consistent.
    fn registry(&self) -> MutexGuard<'_, Registry> {
        self.inner
            .registry
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
    }
}

/// A start's slot against the three limits (`reserve`): given back on drop unless the session
/// took it over, and counted as pending until the start settles either way (`startSettled`).
struct Reservation {
    manager: Manager,
    owner: Owner,
    agent_id: String,
    kept: bool,
}

impl Reservation {
    /// The session owns the counts from here; its end gives them back.
    const fn keep(&mut self) {
        self.kept = true;
    }
}

impl Drop for Reservation {
    fn drop(&mut self) {
        let mut registry = self.manager.registry();
        registry.pending_starts -= 1;
        if !self.kept {
            registry.release(&self.owner, &self.agent_id);
        }
        let settled = registry.pending_starts <= 0;
        drop(registry);
        if settled {
            self.manager.inner.settled.notify_waiters();
        }
    }
}

impl Registry {
    /// Gives back one owner's and one agent's count (`decCountsLocked`).
    fn release(&mut self, owner: &Owner, agent_id: &str) {
        if let Some(count) = self.owners.get_mut(owner) {
            *count -= 1;
            if *count <= 0 {
                self.owners.remove(owner);
            }
        }
        if let Some(count) = self.agents.get_mut(agent_id) {
            *count -= 1;
            if *count <= 0 {
                self.agents.remove(agent_id);
            }
        }
    }
}

/// Whether `count` has reached `limit` (a negative limit is refused by the configuration).
fn at_limit(count: usize, limit: i64) -> bool {
    i64::try_from(count).unwrap_or(i64::MAX) >= limit
}

/// What the actor waits for between its spawn and its dispatch.
enum Dispatch {
    /// The start reached the hub: the sink to read.
    Sent(TerminalSink),
    /// Nothing was dispatched, for this reason.
    Failed(&'static str),
}

type DispatchSender = oneshot::Sender<Dispatch>;
