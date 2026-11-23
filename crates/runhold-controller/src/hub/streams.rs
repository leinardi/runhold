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

//! Log streams routed from the agent to the browser (`streams.go`).
//!
//! Each stream is registered against the session its start action went out on: only that
//! session may feed or end it, and only that session's teardown reaps it. The streams of an
//! agent's own logs are capped per agent and overall, and leased: one nobody renewed is reclaimed
//! the next time a slot is wanted, and its agent is told to stop reading.

use std::collections::{BTreeMap, HashMap};
use std::fmt;
use std::sync::{Arc, Mutex};

use jiff::{SignedDuration, Timestamp};
use runhold_protocol::go_json::GoTime;
use runhold_protocol::go_text::quote;
use runhold_protocol::redact;
use runhold_protocol::wire::{
    ActionRequestPayload, ActionType, Envelope, LogLine, LogsChunkPayload, LogsEndPayload,
    MessageType, PayloadError, valid_log_node, valid_swarm_object_id,
};

use super::pending::enqueue;
use super::session::Session;
use super::{Hub, SendError, lock};
use crate::eventbus::{Event, EventType};

#[cfg(test)]
mod tests;

/// How many streams of an agent's own logs the controller keeps open to one agent
/// (`MaxAgentLogStreamsPerAgent`), the agent ring's own reader cap.
pub const MAX_AGENT_LOG_STREAMS_PER_AGENT: usize = 4;

/// The streams of one gated kind across every agent (`maxStreamsPerKind`).
pub const MAX_STREAMS_PER_KIND: usize = 32;

/// How long a stream of an agent's own logs stays registered without a renewal
/// (`AgentStreamLease`).
pub const AGENT_STREAM_LEASE: SignedDuration = SignedDuration::from_secs(90);

/// The `logs.end` reason of a stream reclaimed for want of renewal (`streamEndExpired`).
pub const STREAM_END_EXPIRED: &str = "expired";

/// The `logs.end` reason of a stream whose agent's session went away.
const STREAM_END_AGENT_DISCONNECTED: &str = "agent_disconnected";

/// What a log stream reads (`StreamKind`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum StreamKind {
    /// A container's logs.
    Container,
    /// A Swarm service's logs.
    Service,
    /// The agent's own logs.
    Agent,
}

impl StreamKind {
    /// Go's string constant.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Container => "container",
            Self::Service => "service",
            Self::Agent => "agent",
        }
    }
}

impl fmt::Display for StreamKind {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.as_str())
    }
}

/// Why a stream was not started.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[non_exhaustive]
pub enum StreamError {
    /// The start action could not be queued.
    #[error(transparent)]
    Send(#[from] SendError),
    /// The agent's live session has not said hello, or speaks a protocol older than the stream
    /// needs (`ErrAgentUnsupported`).
    #[error("agent {}: agent does not support this stream", quote(.0))]
    Unsupported(String),
    /// The stream would pass its per-agent or overall cap (`ErrTooManyStreams`).
    #[error("agent {}: too many streams", quote(.0))]
    TooMany(String),
}

/// One registered stream (`streamEntry`).
#[derive(Debug)]
struct Entry {
    agent_id: String,
    /// The session the start action went out on; `None` when the agent had none.
    owner: Option<Arc<Session>>,
    kind: StreamKind,
    /// When the stream is reclaimed unless renewed; `None` for a stream with no lease.
    lease_until: Option<Timestamp>,
}

impl Entry {
    fn owned_by(&self, session: &Arc<Session>) -> bool {
        self.owner
            .as_ref()
            .is_some_and(|owner| Arc::ptr_eq(owner, session))
    }
}

/// A stream removed for want of renewal, kept long enough to tell its agent and its browser.
struct Reclaimed {
    stream_id: String,
    owner: Option<Arc<Session>>,
}

/// The streams by ID (`streams`), under their own lock, taken after the registry's.
#[derive(Debug, Default)]
pub(crate) struct Table {
    entries: Mutex<HashMap<String, Entry>>,
}

/// Removes every leased stream whose lease ran out by `now` (`reclaimExpiredLocked`).
fn reclaim_expired(entries: &mut HashMap<String, Entry>, now: Timestamp) -> Vec<Reclaimed> {
    let expired: Vec<String> = entries
        .iter()
        .filter(|(_, entry)| entry.lease_until.is_some_and(|until| now >= until))
        .map(|(id, _)| id.clone())
        .collect();
    expired
        .into_iter()
        .filter_map(|stream_id| {
            let entry = entries.remove(&stream_id)?;
            Some(Reclaimed {
                stream_id,
                owner: entry.owner,
            })
        })
        .collect()
}

/// The end of a lease taken at `now`.
fn lease_end(now: Timestamp) -> Timestamp {
    now.saturating_add(AGENT_STREAM_LEASE)
        .unwrap_or(Timestamp::MAX)
}

impl Hub {
    /// Records that `stream_id` is served by the agent's live session (`RegisterStream`).
    pub fn register_stream(&self, stream_id: &str, agent_id: &str, kind: StreamKind) {
        let owner = self.current_session(agent_id);
        self.insert_stream(stream_id, agent_id, owner, kind, None);
    }

    /// Removes the stream's entry (`UnregisterStream`).
    pub fn unregister_stream(&self, stream_id: &str) {
        lock(&self.inner.streams.entries).remove(stream_id);
    }

    /// Registers the stream and queues its start action on the agent's live session as one step
    /// under the registry lock, so the stream's owner is the session the action went out on
    /// (`SendAndRegisterStream`). The entry is removed again when the action cannot be queued.
    ///
    /// # Errors
    ///
    /// [`StreamError::Send`] when the agent has no session or its queue refused the action.
    pub fn send_and_register_stream(
        &self,
        stream_id: &str,
        agent_id: &str,
        kind: StreamKind,
        envelope: Envelope,
    ) -> Result<(), StreamError> {
        let registry = lock(&self.inner.registry);
        let Some(session) = registry.sessions.get(agent_id) else {
            return Err(SendError::NotConnected(agent_id.to_owned()).into());
        };
        self.insert_stream(stream_id, agent_id, Some(Arc::clone(session)), kind, None);
        self.enqueue_stream_start(session, stream_id, envelope)
    }

    /// [`Self::send_and_register_stream`] behind a gate checked in the same critical section, on
    /// the session the action goes to (`SendAndRegisterStreamIf`): its hello must have advertised
    /// at least `min_protocol`, the agent must hold fewer than `max_per_agent` streams of `kind`,
    /// and the controller fewer than [`MAX_STREAMS_PER_KIND`]. Leased streams nobody renewed are
    /// reclaimed before counting; the new stream is leased for [`AGENT_STREAM_LEASE`].
    ///
    /// # Errors
    ///
    /// [`StreamError`]: not connected, unsupported, too many, or a refused action.
    pub fn send_and_register_stream_if(
        &self,
        stream_id: &str,
        agent_id: &str,
        kind: StreamKind,
        envelope: Envelope,
        min_protocol: i64,
        max_per_agent: usize,
    ) -> Result<(), StreamError> {
        let registry = lock(&self.inner.registry);
        let session = session_at_least(&registry.sessions, agent_id, min_protocol)?;
        let now = self.clock().now();
        let (reclaimed, refused) = {
            let mut entries = lock(&self.inner.streams.entries);
            let reclaimed = reclaim_expired(&mut entries, now);
            let (per_agent, total) = entries.values().filter(|entry| entry.kind == kind).fold(
                (0_usize, 0_usize),
                |(per_agent, total), entry| {
                    (
                        per_agent + usize::from(entry.agent_id == agent_id),
                        total + 1,
                    )
                },
            );
            let refused = per_agent >= max_per_agent || total >= MAX_STREAMS_PER_KIND;
            if !refused {
                entries.insert(
                    stream_id.to_owned(),
                    Entry {
                        agent_id: agent_id.to_owned(),
                        owner: Some(Arc::clone(session)),
                        kind,
                        lease_until: Some(lease_end(now)),
                    },
                );
            }
            (reclaimed, refused)
        };
        self.end_reclaimed(reclaimed);
        if refused {
            return Err(StreamError::TooMany(agent_id.to_owned()));
        }
        self.enqueue_stream_start(session, stream_id, envelope)
    }

    /// [`Self::send_and_register_stream`] behind only the protocol gate of
    /// [`Self::send_and_register_stream_if`], with no lease and no cap
    /// (`SendAndRegisterStreamAtLeast`).
    ///
    /// # Errors
    ///
    /// [`StreamError`]: not connected, unsupported, or a refused action.
    pub fn send_and_register_stream_at_least(
        &self,
        stream_id: &str,
        agent_id: &str,
        kind: StreamKind,
        envelope: Envelope,
        min_protocol: i64,
    ) -> Result<(), StreamError> {
        let registry = lock(&self.inner.registry);
        let session = session_at_least(&registry.sessions, agent_id, min_protocol)?;
        self.insert_stream(stream_id, agent_id, Some(Arc::clone(session)), kind, None);
        self.enqueue_stream_start(session, stream_id, envelope)
    }

    fn insert_stream(
        &self,
        stream_id: &str,
        agent_id: &str,
        owner: Option<Arc<Session>>,
        kind: StreamKind,
        lease_until: Option<Timestamp>,
    ) {
        lock(&self.inner.streams.entries).insert(
            stream_id.to_owned(),
            Entry {
                agent_id: agent_id.to_owned(),
                owner,
                kind,
                lease_until,
            },
        );
    }

    /// Extends a leased stream's lease and reports whether the stream is still registered; a
    /// stream with no lease is left as it is (`RenewStream`).
    #[must_use]
    pub fn renew_stream(&self, stream_id: &str) -> bool {
        let now = self.clock().now();
        let mut entries = lock(&self.inner.streams.entries);
        let Some(entry) = entries.get_mut(stream_id) else {
            return false;
        };
        if entry.lease_until.is_some() {
            entry.lease_until = Some(lease_end(now));
        }
        true
    }

    /// Tells each reclaimed stream's agent to stop, freeing its reader slot, and ends the stream
    /// for any browser still listening (`endReclaimed`). A stop that cannot be queued is dropped:
    /// the agent's own idle reaping frees the slot then.
    fn end_reclaimed(&self, reclaimed: Vec<Reclaimed>) {
        for stream in reclaimed {
            if let Some(owner) = &stream.owner
                && let Ok(stop) = self.logs_stop_envelope(&stream.stream_id)
            {
                let _refused = enqueue(owner, stop);
            }
            self.publish(&Event::new(
                EventType::LogsEnd,
                LogsEndPayload {
                    stream_id: stream.stream_id,
                    reason: STREAM_END_EXPIRED.to_owned(),
                    ..LogsEndPayload::default()
                },
            ));
        }
    }

    /// The `logs.stop` action for `stream_id` (`logsStopEnvelope`).
    pub(crate) fn logs_stop_envelope(&self, stream_id: &str) -> Result<Envelope, PayloadError> {
        Envelope::new(
            MessageType::ActionRequest,
            uuid::Uuid::new_v4().to_string(),
            GoTime::utc(self.clock().now()),
            &ActionRequestPayload {
                action: ActionType::LogsStop,
                params: BTreeMap::from([("stream_id".to_owned(), stream_id.to_owned())]),
                ..ActionRequestPayload::default()
            },
        )
    }

    /// Queues a registered stream's start action, removing the entry when it cannot be queued.
    fn enqueue_stream_start(
        &self,
        session: &Session,
        stream_id: &str,
        envelope: Envelope,
    ) -> Result<(), StreamError> {
        enqueue(session, envelope).map_err(|error| {
            self.unregister_stream(stream_id);
            StreamError::Send(error)
        })
    }

    /// The agent serving `stream_id` (`StreamAgentID`).
    #[must_use]
    pub fn stream_agent_id(&self, stream_id: &str) -> Option<String> {
        lock(&self.inner.streams.entries)
            .get(stream_id)
            .map(|entry| entry.agent_id.clone())
    }

    /// What `stream_id` reads (`StreamKind`).
    #[must_use]
    pub fn stream_kind(&self, stream_id: &str) -> Option<StreamKind> {
        lock(&self.inner.streams.entries)
            .get(stream_id)
            .map(|entry| entry.kind)
    }

    /// The kind of `stream_id` when `session` is the session it was started on (`ownedStream`):
    /// a frame from any other session is dropped, so an agent cannot feed or end a stream it was
    /// never asked for, and a superseded session cannot feed its replacement's.
    fn owned_stream(&self, session: &Arc<Session>, stream_id: &str) -> Option<StreamKind> {
        lock(&self.inner.streams.entries)
            .get(stream_id)
            .filter(|entry| entry.agent_id == session.agent_id() && entry.owned_by(session))
            .map(|entry| entry.kind)
    }

    /// A `logs.chunk` from `session`, published when it feeds a stream that session owns
    /// (`handleLogsChunk`).
    pub(crate) fn handle_logs_chunk(&self, session: &Arc<Session>, envelope: &Envelope) {
        if self.bus().is_none() {
            return;
        }
        let Ok(mut chunk) = envelope.payload::<LogsChunkPayload>() else {
            return;
        };
        let Some(kind) = self.owned_stream(session, &chunk.stream_id) else {
            return;
        };
        for line in chunk.lines.iter_mut().flatten() {
            // The agent redacts its own output before retaining it; this is the second line, for
            // a build that did not. A workload's output passes as it was written.
            if kind == StreamKind::Agent {
                line.line = redact::credentials(&line.line);
            }
            sanitize_attribution(line, kind);
        }
        self.publish(&Event::new(EventType::LogsChunk, chunk));
    }

    /// A `logs.end` from `session`: when the session owns the stream, the stream is unregistered
    /// and its end published (`handleLogsEnd`).
    pub(crate) fn handle_logs_end(&self, session: &Arc<Session>, envelope: &Envelope) {
        let Ok(end) = envelope.payload::<LogsEndPayload>() else {
            return;
        };
        if self.owned_stream(session, &end.stream_id).is_none() {
            return;
        }
        self.unregister_stream(&end.stream_id);
        self.publish(&Event::new(EventType::LogsEnd, end));
    }

    /// Ends every stream `session` owns as its socket goes away (`cleanupAgentStreams`); a
    /// superseded session never reaps its replacement's.
    pub(crate) fn cleanup_agent_streams(&self, session: &Arc<Session>) {
        let orphaned: Vec<String> = {
            let mut entries = lock(&self.inner.streams.entries);
            let owned: Vec<String> = entries
                .iter()
                .filter(|(_, entry)| entry.owned_by(session))
                .map(|(id, _)| id.clone())
                .collect();
            for id in &owned {
                entries.remove(id);
            }
            owned
        };
        for stream_id in orphaned {
            self.publish(&Event::new(
                EventType::LogsEnd,
                LogsEndPayload {
                    stream_id,
                    reason: STREAM_END_AGENT_DISCONNECTED.to_owned(),
                    ..LogsEndPayload::default()
                },
            ));
        }
    }

    /// Registers an entry exactly as given, for a test of the routing alone.
    #[cfg(test)]
    pub(crate) fn insert_stream_for_test(
        &self,
        stream_id: &str,
        agent_id: &str,
        owner: Option<&Arc<Session>>,
        kind: StreamKind,
    ) {
        self.insert_stream(stream_id, agent_id, owner.cloned(), kind, None);
    }

    /// Whether `stream_id` is registered with a lease.
    #[cfg(test)]
    pub(crate) fn stream_is_leased_for_test(&self, stream_id: &str) -> bool {
        lock(&self.inner.streams.entries)
            .get(stream_id)
            .is_some_and(|entry| entry.lease_until.is_some())
    }

    /// The session `stream_id` is bound to.
    #[cfg(test)]
    pub(crate) fn stream_owner_for_test(&self, stream_id: &str) -> Option<Arc<Session>> {
        lock(&self.inner.streams.entries)
            .get(stream_id)
            .and_then(|entry| entry.owner.clone())
    }

    /// How many streams are registered.
    #[cfg(test)]
    pub(crate) fn stream_count_for_test(&self) -> usize {
        lock(&self.inner.streams.entries).len()
    }
}

/// The agent's live session when its hello advertised at least `min_protocol`
/// (`sessionAtLeastLocked`). The session decides, not the stored row: after a downgrade the row
/// still says what the previous build spoke.
fn session_at_least<'registry>(
    sessions: &'registry HashMap<String, Arc<Session>>,
    agent_id: &str,
    min_protocol: i64,
) -> Result<&'registry Arc<Session>, StreamError> {
    let session = sessions
        .get(agent_id)
        .ok_or_else(|| SendError::NotConnected(agent_id.to_owned()))?;
    let (hello_seen, version) = session.hello();
    if !hello_seen || version < min_protocol {
        return Err(StreamError::Unsupported(agent_id.to_owned()));
    }
    Ok(session)
}

/// Keeps a line's task, slot and node only on a service stream, and there only in the shape the
/// agent was meant to send (`sanitizeAttribution`): they end up in a browser, and an agent is not
/// trusted to shape what a browser shows.
fn sanitize_attribution(line: &mut LogLine, kind: StreamKind) {
    if kind != StreamKind::Service {
        line.task.clear();
        line.slot = 0;
        line.node.clear();
        return;
    }
    if !valid_swarm_object_id(&line.task) {
        line.task.clear();
        line.slot = 0;
    }
    if line.slot < 0 || line.task.is_empty() {
        line.slot = 0;
    }
    if !valid_log_node(&line.node) {
        line.node.clear();
    }
}
