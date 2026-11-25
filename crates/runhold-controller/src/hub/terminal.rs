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

//! Terminal frames routed from the agent to the terminal manager (`terminal.go`).
//!
//! Each terminal session has a sink: the queue of the agent's `terminal.output`, `.started` and
//! `.end` envelopes for it, and the agent it lives on. Routing runs on the agent's read loop, so
//! it never waits: a frame that does not fit is dropped and the sink's overflow fires once, and
//! the manager ends a session whose output has a hole in it.
//!
//! The queue is bounded in bytes, not frames (decision 6 of the M4 plan, finding 94): each
//! envelope is charged what it retains, the raw payload as received (output in it is base64)
//! plus its ID plus [`ENVELOPE_OVERHEAD`], against [`SINK_BUDGET`]. Go's 64-frame channel ended a
//! healthy session when a fast agent sent many small frames; 64 of the largest frames still fit
//! here, and tiny ones cannot exhaust memory either, since each costs at least the overhead.

use std::collections::HashMap;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};

use runhold_protocol::wire::Envelope;
use serde::Deserialize;
use service_kit::tokio_util::sync::CancellationToken;
use tokio::sync::mpsc;

use super::pending::enqueue;
use super::session::Session;
use super::{Hub, SendError, lock};

#[cfg(test)]
mod tests;

/// The fixed charge of one queued envelope beyond its payload and ID: the struct and its type tag.
pub const ENVELOPE_OVERHEAD: usize = 256;

/// The most one real frame is charged: a 32 KiB output chunk is 43,692 base64 bytes before its
/// JSON wrapper, IDs and overhead (a test pins the largest real envelope under it).
pub const MAX_FRAME_CHARGE: usize = 48 * 1024;

/// What one sink's queue may hold: Go's worst case, 64 of the largest frames (`TerminalSinkBufSize`).
pub const SINK_BUDGET: usize = 64 * MAX_FRAME_CHARGE;

/// What `envelope` is charged while queued.
#[must_use]
pub fn charge(envelope: &Envelope) -> usize {
    envelope
        .payload
        .as_ref()
        .map_or(0, |payload| payload.get().len())
        + envelope.id.len()
        + ENVELOPE_OVERHEAD
}

/// The bytes a sink's queued envelopes are charged, shared by its two ends.
#[derive(Debug, Default)]
struct Budget {
    used: AtomicUsize,
}

impl Budget {
    /// Charges `cost` unless it would pass [`SINK_BUDGET`]; never waits.
    fn try_charge(&self, cost: usize) -> bool {
        self.used
            .fetch_update(Ordering::SeqCst, Ordering::SeqCst, |used| {
                used.checked_add(cost).filter(|total| *total <= SINK_BUDGET)
            })
            .is_ok()
    }

    fn release(&self, cost: usize) {
        self.used.fetch_sub(cost, Ordering::SeqCst);
    }
}

/// The manager's end of a sink: the routed envelopes, in order.
#[derive(Debug)]
pub struct Frames {
    receive: mpsc::UnboundedReceiver<(Envelope, usize)>,
    budget: Arc<Budget>,
}

impl Frames {
    /// The next routed envelope, its charge released; `None` once the sink is gone and drained.
    pub async fn recv(&mut self) -> Option<Envelope> {
        let (envelope, cost) = self.receive.recv().await?;
        self.budget.release(cost);
        Some(envelope)
    }

    /// The bytes queued and not taken yet.
    #[must_use]
    pub fn queued_bytes(&self) -> usize {
        self.budget.used.load(Ordering::SeqCst)
    }
}

/// What a registered sink hands its owner.
#[derive(Debug)]
pub struct TerminalSink {
    /// The routed envelopes.
    pub frames: Frames,
    /// Fires when the agent's socket goes away; never queued, so never dropped.
    pub disconnect: CancellationToken,
    /// Fires the first time a frame is dropped for lack of room.
    pub overflow: CancellationToken,
}

/// The hub's end of a sink (`terminalSink`).
#[derive(Debug)]
struct Sink {
    agent_id: String,
    send: mpsc::UnboundedSender<(Envelope, usize)>,
    budget: Arc<Budget>,
    /// The session the agent was on when the sink was registered: a superseded session reaps
    /// only its own terminals.
    owner: Option<Arc<Session>>,
    disconnect: CancellationToken,
    overflow: CancellationToken,
}

impl Sink {
    fn new(agent_id: &str, owner: Option<Arc<Session>>) -> (Self, TerminalSink) {
        let (send, receive) = mpsc::unbounded_channel();
        let budget = Arc::new(Budget::default());
        let disconnect = CancellationToken::new();
        let overflow = CancellationToken::new();
        let sink = Self {
            agent_id: agent_id.to_owned(),
            send,
            budget: Arc::clone(&budget),
            owner,
            disconnect: disconnect.clone(),
            overflow: overflow.clone(),
        };
        let handed = TerminalSink {
            frames: Frames { receive, budget },
            disconnect,
            overflow,
        };
        (sink, handed)
    }

    /// Queues `envelope` if its charge fits, else drops it and fires the overflow.
    fn route(&self, envelope: Envelope) {
        let cost = charge(&envelope);
        if !self.budget.try_charge(cost) {
            self.overflow.cancel();
            return;
        }
        if self.send.send((envelope, cost)).is_err() {
            // The manager dropped its end: nothing will read the frame.
            self.budget.release(cost);
        }
    }
}

/// The agent's end of a sink with no hub around it, for the terminal manager's tests (Go's
/// `fakeHub` channels).
#[cfg(test)]
#[derive(Debug)]
pub(crate) struct Feed(Sink);

#[cfg(test)]
impl Feed {
    /// A sink for `agent_id`, bound to no session, and the manager's end of it.
    pub(crate) fn new(agent_id: &str) -> (Self, TerminalSink) {
        let (sink, handed) = Sink::new(agent_id, None);
        (Self(sink), handed)
    }

    /// Routes `envelope` as the read loop would.
    pub(crate) fn deliver(&self, envelope: Envelope) {
        self.0.route(envelope);
    }

    /// Fires the disconnect, as the agent's socket going away does.
    pub(crate) fn disconnect(&self) {
        self.0.disconnect.cancel();
    }

    /// Fires the overflow, as a dropped frame does.
    pub(crate) fn overflow(&self) {
        self.0.overflow.cancel();
    }
}

/// The sinks by terminal session ID (`termSinks`).
#[derive(Debug, Default)]
pub(crate) struct Table {
    sinks: Mutex<HashMap<String, Sink>>,
}

/// The one field routing reads from a terminal payload.
#[derive(Deserialize)]
struct Ident {
    #[serde(rename = "sessionId", default)]
    session_id: String,
}

impl Hub {
    /// Routes the session's frames from `agent_id` to the returned sink, owned by the agent's
    /// live session (`RegisterTerminalSink`). Called before the `terminal.start` is dispatched.
    #[must_use]
    pub fn register_terminal_sink(&self, session_id: &str, agent_id: &str) -> TerminalSink {
        let owner = self.current_session(agent_id);
        let (sink, handed) = Sink::new(agent_id, owner);
        lock(&self.inner.terminals.sinks).insert(session_id.to_owned(), sink);
        handed
    }

    /// Removes the session's sink; nothing when there is none (`UnregisterTerminalSink`).
    pub fn unregister_terminal_sink(&self, session_id: &str) {
        lock(&self.inner.terminals.sinks).remove(session_id);
    }

    /// Registers the session's sink and enqueues its `terminal.start` on the agent's live
    /// session, as one step under the registry lock, binding the sink to the session the frame
    /// went out on (`SendAndRegisterTerminalSink`). On a failed send the sink is removed.
    ///
    /// # Errors
    ///
    /// [`SendError`] when the agent has no session or it refused the frame.
    pub fn send_and_register_terminal_sink(
        &self,
        session_id: &str,
        agent_id: &str,
        envelope: Envelope,
    ) -> Result<TerminalSink, SendError> {
        let registry = lock(&self.inner.registry);
        let Some(session) = registry.sessions.get(agent_id) else {
            return Err(SendError::NotConnected(agent_id.to_owned()));
        };
        let (sink, handed) = Sink::new(agent_id, Some(Arc::clone(session)));
        lock(&self.inner.terminals.sinks).insert(session_id.to_owned(), sink);
        if let Err(error) = enqueue(session, envelope) {
            drop(registry);
            self.unregister_terminal_sink(session_id);
            return Err(error);
        }
        Ok(handed)
    }

    /// The agent the session's sink routes from (`TerminalSessionAgentID`).
    #[must_use]
    pub fn terminal_session_agent_id(&self, session_id: &str) -> Option<String> {
        lock(&self.inner.terminals.sinks)
            .get(session_id)
            .map(|sink| sink.agent_id.clone())
    }

    /// Forwards a terminal frame `from` an agent's session to the terminal session's sink, if
    /// one is registered and bound to that agent session (`routeTerminalFrame`). Never waits: a
    /// frame that does not fit is dropped and the overflow fires.
    ///
    /// A frame naming a terminal session another agent session owns is dropped (finding 132):
    /// Go routed by the session ID alone, so any enrolled agent that learned an ID could write
    /// into another node's terminal, or end it.
    pub(crate) fn route_terminal_frame(&self, from: &Arc<Session>, envelope: &Envelope) {
        let Some(payload) = envelope.payload.as_ref() else {
            return;
        };
        let Ok(ident) = serde_json::from_str::<Ident>(payload.get()) else {
            return;
        };
        if ident.session_id.is_empty() {
            return;
        }
        let sinks = lock(&self.inner.terminals.sinks);
        let Some(sink) = sinks.get(&ident.session_id) else {
            return;
        };
        if !sink
            .owner
            .as_ref()
            .is_some_and(|owner| Arc::ptr_eq(owner, from))
        {
            drop(sinks);
            tracing::warn!(
                agent_id = from.agent_id(),
                session_id = ident.session_id,
                "terminal frame from an agent session that does not own the terminal session; \
                 dropped"
            );
            return;
        }
        sink.route(envelope.clone());
    }

    /// Ends every terminal session `session` owns as its socket goes away
    /// (`cleanupAgentTerminalSessions`): each sink is removed and its disconnect fires, so the
    /// manager runs its end-of-session bookkeeping. A superseded session never reaps the
    /// replacement's.
    pub(crate) fn cleanup_agent_terminal_sessions(&self, session: &Arc<Session>) {
        let orphaned: Vec<Sink> = {
            let mut sinks = lock(&self.inner.terminals.sinks);
            let owned: Vec<String> = sinks
                .iter()
                .filter(|(_, sink)| {
                    sink.owner
                        .as_ref()
                        .is_some_and(|owner| Arc::ptr_eq(owner, session))
                })
                .map(|(id, _)| id.clone())
                .collect();
            owned.iter().filter_map(|id| sinks.remove(id)).collect()
        };
        for sink in orphaned {
            sink.disconnect.cancel();
        }
    }
}
