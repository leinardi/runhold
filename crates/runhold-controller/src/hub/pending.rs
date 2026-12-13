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

//! Actions waiting for their agent's answer (`pending.go`), and the sends (`Send`, `SendWait`,
//! `RegisterAndSend`).
//!
//! An entry is bound to the session its frame went out on and finishes exactly once, through one
//! compare-and-set (decision 4 of the M4 plan): the owner's result, the owner's teardown, or the
//! waiter giving up. An accepted result therefore always wins over a later teardown, timeout or
//! cancellation; a result from any other session leaves the entry pending.

use std::collections::HashMap;
use std::sync::atomic::{AtomicU8, Ordering};
use std::sync::{Arc, Mutex, OnceLock};

use runhold_protocol::wire::{ActionResultPayload, Envelope};
use service_kit::tokio_util::sync::CancellationToken;
use tokio::sync::mpsc::error::TrySendError;

use super::session::Session;
use super::{Hub, SendError, lock};

#[cfg(test)]
mod tests;

/// Which session of an agent may receive a frame.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Recipient {
    /// Whichever is live.
    Any,
    /// Only one whose hello said what the agent runs as.
    NamesItself,
    /// Only one whose hello said the agent executes a pinned digest refresh.
    PinsRefreshes,
}

/// How a pending entry finished.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
#[repr(u8)]
pub enum PendingOutcome {
    /// Nothing has finished it yet.
    Open = 0,
    /// The owning session delivered the agent's answer.
    Result = 1,
    /// The owning session ended before an answer: the action was sent, its effect is unknown.
    Disconnected = 2,
    /// The waiter's action budget expired first.
    Timeout = 3,
    /// The waiter gave up first.
    Canceled = 4,
}

impl PendingOutcome {
    const fn from_u8(value: u8) -> Self {
        match value {
            1 => Self::Result,
            2 => Self::Disconnected,
            3 => Self::Timeout,
            4 => Self::Canceled,
            _ => Self::Open,
        }
    }
}

/// One action request awaiting its result, bound to the session it was sent on.
#[derive(Debug)]
pub struct PendingEntry {
    envelope_id: String,
    /// The session the frame went out on; `None` only for the test barrier, which any current
    /// session may finish.
    owner: Option<Arc<Session>>,
    state: AtomicU8,
    /// Written by the winning finish before [`Self::done`] fires, read only after it.
    result: OnceLock<ActionResultPayload>,
    done: CancellationToken,
}

impl PendingEntry {
    fn new(envelope_id: String, owner: Option<Arc<Session>>) -> Arc<Self> {
        Arc::new(Self {
            envelope_id,
            owner,
            state: AtomicU8::new(PendingOutcome::Open as u8),
            result: OnceLock::new(),
            done: CancellationToken::new(),
        })
    }

    /// The envelope ID the entry waits on.
    #[must_use]
    pub fn envelope_id(&self) -> &str {
        &self.envelope_id
    }

    /// Resolves once the entry has finished, whoever finished it.
    pub async fn done(&self) {
        self.done.cancelled().await;
    }

    /// Whether the entry has finished.
    #[must_use]
    pub fn is_done(&self) -> bool {
        self.done.is_cancelled()
    }

    /// Ends the entry with `outcome` unless something already did, reporting whether this call
    /// won. A waiter giving up calls it with [`PendingOutcome::Timeout`] or
    /// [`PendingOutcome::Canceled`]; when it loses, [`Self::outcome`] has the real outcome.
    pub fn finish(&self, outcome: PendingOutcome) -> bool {
        self.finish_with(outcome, None)
    }

    fn finish_with(&self, outcome: PendingOutcome, result: Option<ActionResultPayload>) -> bool {
        if self
            .state
            .compare_exchange(
                PendingOutcome::Open as u8,
                outcome as u8,
                Ordering::SeqCst,
                Ordering::SeqCst,
            )
            .is_err()
        {
            return false;
        }
        if let Some(result) = result {
            let _ = self.result.set(result);
        }
        self.done.cancel();
        true
    }

    /// Waits for the entry to finish and returns how, with the agent's answer when it is
    /// [`PendingOutcome::Result`].
    pub async fn outcome(&self) -> (PendingOutcome, Option<ActionResultPayload>) {
        self.done.cancelled().await;
        (self.current_outcome(), self.result.get().cloned())
    }

    /// The outcome now, [`PendingOutcome::Open`] while unfinished.
    #[must_use]
    pub fn current_outcome(&self) -> PendingOutcome {
        PendingOutcome::from_u8(self.state.load(Ordering::SeqCst))
    }

    /// The session ID of the session the entry is bound to.
    #[must_use]
    pub fn owner_session_id(&self) -> Option<&str> {
        self.owner.as_deref().map(Session::session_id)
    }
}

/// The pending entries by envelope ID, and the test seam between registering and enqueueing.
#[derive(Default)]
pub(crate) struct Table {
    entries: Mutex<HashMap<String, Arc<PendingEntry>>>,
    before_enqueue: OnceLock<Box<dyn Fn() + Send + Sync>>,
}

impl Table {
    fn insert(&self, entry: &Arc<PendingEntry>) {
        lock(&self.entries).insert(entry.envelope_id.clone(), Arc::clone(entry));
    }

    fn get(&self, envelope_id: &str) -> Option<Arc<PendingEntry>> {
        lock(&self.entries).get(envelope_id).cloned()
    }

    #[cfg(test)]
    pub(crate) fn len(&self) -> usize {
        lock(&self.entries).len()
    }
}

/// Queues `envelope` on `session` without waiting (`enqueue`): a closed session never reports a
/// successful send, since nothing would ever flush the frame.
pub(crate) fn enqueue(session: &Session, envelope: Envelope) -> Result<(), SendError> {
    let agent = || session.agent_id().to_owned();
    if session.is_done() {
        return Err(SendError::SessionClosed(agent()));
    }
    match session.sender().try_send(envelope) {
        Ok(()) => Ok(()),
        Err(TrySendError::Full(_)) => Err(SendError::BufferFull(agent())),
        Err(TrySendError::Closed(_)) => Err(SendError::SessionClosed(agent())),
    }
}

impl Hub {
    /// Registers a pending entry for `envelope` and enqueues it on the agent's live session, as
    /// one step under the registry lock (`RegisterAndSend`): the entry's owner is always the
    /// session the frame went out on. When the enqueue fails nothing reached the agent, so the
    /// entry is removed. Otherwise the caller calls [`Self::release_pending`] when done.
    ///
    /// # Errors
    ///
    /// [`SendError`] when the agent has no session, or its session refused the frame.
    pub fn register_and_send(
        &self,
        agent_id: &str,
        envelope: Envelope,
    ) -> Result<Arc<PendingEntry>, SendError> {
        self.register_and_send_to(agent_id, envelope, Recipient::Any)
    }

    /// [`Self::register_and_send`], to a session that meets `recipient`. The session is checked
    /// under the same lock that picks it, so the frame never reaches a connection that replaced
    /// the one a caller judged.
    ///
    /// # Errors
    ///
    /// [`SendError`] when the agent has no session, its session does not meet `recipient`, or it
    /// refused the frame.
    pub fn register_and_send_to(
        &self,
        agent_id: &str,
        envelope: Envelope,
        recipient: Recipient,
    ) -> Result<Arc<PendingEntry>, SendError> {
        self.register_and_send_with(agent_id, envelope, recipient, |_| {})
    }

    /// [`Self::register_and_send_to`], handing the entry to `registered` before the frame is
    /// enqueued: no answer can reach the entry before `registered` has run.
    ///
    /// # Errors
    ///
    /// As [`Self::register_and_send_to`].
    pub fn register_and_send_with(
        &self,
        agent_id: &str,
        envelope: Envelope,
        recipient: Recipient,
        registered: impl FnOnce(&Arc<PendingEntry>),
    ) -> Result<Arc<PendingEntry>, SendError> {
        let registry = lock(&self.inner.registry);
        let Some(session) = registry.sessions.get(agent_id) else {
            return Err(SendError::NotConnected(agent_id.to_owned()));
        };
        match recipient {
            Recipient::Any => {}
            Recipient::NamesItself => {
                if !session.names_itself() {
                    return Err(SendError::Unidentified(agent_id.to_owned()));
                }
            }
            Recipient::PinsRefreshes => {
                if !session.pins_refreshes() {
                    return Err(SendError::NoPinnedRefresh(agent_id.to_owned()));
                }
            }
        }
        let entry = PendingEntry::new(envelope.id.clone(), Some(Arc::clone(session)));
        self.inner.pending.insert(&entry);
        registered(&entry);
        if let Some(hook) = self.inner.pending.before_enqueue.get() {
            hook();
        }
        if let Err(error) = enqueue(session, envelope) {
            drop(registry);
            self.release_pending(&entry);
            return Err(error);
        }
        Ok(entry)
    }

    /// Removes `entry` from the table if it is still the one registered under its envelope ID; a
    /// result arriving afterwards is logged and dropped (`ReleasePending`).
    pub fn release_pending(&self, entry: &Arc<PendingEntry>) {
        let mut entries = lock(&self.inner.pending.entries);
        if entries
            .get(&entry.envelope_id)
            .is_some_and(|registered| Arc::ptr_eq(registered, entry))
        {
            entries.remove(&entry.envelope_id);
        }
    }

    /// Queues `envelope` for the agent without waiting (`Send`); a full buffer drops it.
    ///
    /// # Errors
    ///
    /// [`SendError`] when the agent has no session, its session closed, or its buffer is full.
    pub fn send(&self, agent_id: &str, envelope: Envelope) -> Result<(), SendError> {
        let Some(session) = self.current_session(agent_id) else {
            return Err(SendError::NotConnected(agent_id.to_owned()));
        };
        enqueue(&session, envelope)
    }

    /// Queues `envelope` for the agent, waiting for room in its buffer until the session closes
    /// or `cancel` fires (`SendWait`); never drops the frame on a full buffer. A caller cancelled
    /// before the call, or a session closed before it, never has its frame sent.
    ///
    /// # Errors
    ///
    /// [`SendError`] when the agent has no session, the session closed, or `cancel` fired.
    pub async fn send_wait(
        &self,
        cancel: &CancellationToken,
        agent_id: &str,
        envelope: Envelope,
    ) -> Result<(), SendError> {
        let Some(session) = self.current_session(agent_id) else {
            return Err(SendError::NotConnected(agent_id.to_owned()));
        };
        let agent = || agent_id.to_owned();
        if cancel.is_cancelled() {
            return Err(SendError::Canceled(agent()));
        }
        if session.is_done() {
            return Err(SendError::SessionClosed(agent()));
        }
        tokio::select! {
            biased;
            () = session.done().cancelled() => Err(SendError::SessionClosed(agent())),
            () = cancel.cancelled() => Err(SendError::Canceled(agent())),
            permit = session.sender().reserve() => match permit {
                Ok(permit) => {
                    permit.send(envelope);
                    Ok(())
                }
                Err(_) => Err(SendError::SessionClosed(agent())),
            },
        }
    }

    /// Finishes the entry for `envelope_id` with `result`, only when `session` is the session the
    /// action was sent on (`completePending`). Any other result is logged and dropped.
    pub(crate) fn complete_pending(
        &self,
        session: &Arc<Session>,
        envelope_id: &str,
        result: ActionResultPayload,
    ) {
        let (agent_id, session_id) = (session.agent_id(), session.session_id());
        let Some(entry) = self.inner.pending.get(envelope_id) else {
            tracing::info!(
                operation_id = envelope_id,
                agent_id,
                session_id,
                "dropping action result nobody is waiting for"
            );
            return;
        };
        if let Some(owner) = &entry.owner
            && !Arc::ptr_eq(owner, session)
        {
            tracing::warn!(
                operation_id = envelope_id,
                agent_id,
                session_id,
                owner_session_id = owner.session_id(),
                "dropping action result from a session the action was not sent on"
            );
            return;
        }
        if !entry.finish_with(PendingOutcome::Result, Some(result)) {
            tracing::info!(
                operation_id = envelope_id,
                agent_id,
                session_id,
                outcome = entry.current_outcome() as u8,
                "dropping action result for an action that already ended"
            );
        }
    }

    /// Ends every entry `session` owns as disconnected (`finishSessionEntries`). It runs in the
    /// teardown after the session's done fired, so no entry can be registered on it after the
    /// sweep: a send losing that race fails its enqueue and removes its own entry.
    pub(crate) fn finish_session_entries(&self, session: &Arc<Session>) {
        let owned: Vec<Arc<PendingEntry>> = lock(&self.inner.pending.entries)
            .values()
            .filter(|entry| {
                entry
                    .owner
                    .as_ref()
                    .is_some_and(|owner| Arc::ptr_eq(owner, session))
            })
            .cloned()
            .collect();
        for entry in owned {
            entry.finish(PendingOutcome::Disconnected);
        }
    }

    /// Registers an entry owned by the agent's live session without sending anything, for a
    /// test whose fake agent writes the result itself (`RegisterPendingForTest`).
    #[cfg(test)]
    pub(crate) fn register_pending_for_test(
        &self,
        agent_id: &str,
        envelope_id: &str,
    ) -> Option<Arc<PendingEntry>> {
        let session = self.current_session(agent_id)?;
        let entry = PendingEntry::new(envelope_id.to_owned(), Some(session));
        self.inner.pending.insert(&entry);
        Some(entry)
    }

    /// Registers an entry any session may finish, for the sync barrier
    /// (`RegisterBarrierForTest`).
    #[cfg(test)]
    pub(crate) fn register_barrier_for_test(&self, envelope_id: &str) -> Arc<PendingEntry> {
        let entry = PendingEntry::new(envelope_id.to_owned(), None);
        self.inner.pending.insert(&entry);
        entry
    }

    /// Installs the hook [`Self::register_and_send`] runs between registering and enqueueing
    /// (`SetBeforeEnqueueForTest`). Set before any send.
    #[cfg(test)]
    pub(crate) fn set_before_enqueue_for_test(&self, hook: impl Fn() + Send + Sync + 'static) {
        let _ = self.inner.pending.before_enqueue.set(Box::new(hook));
    }
}
