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
 */

//! Who settles an operation the controller's shutdown cuts off (maintenance.md §10.14).
//!
//! Each mutation carries a gate its send path and the cutoff both move through one lock, so
//! exactly one of them decides: a leased operation not yet sent is never sent ([`Decision::NotSent`]);
//! one already answered keeps its answer ([`Decision::Settled`]); a Swarm digest refresh still
//! waiting, whose request is kept on its intent, is left to the next start's reconciliation
//! ([`Decision::HandedOff`]); any other one waiting is settled as before when its agent's session
//! ends ([`Decision::Abandoned`]). A caller's report derives from the decision alone, so it can
//! never disagree with what the operation does after it.

use std::collections::{HashMap, HashSet};
use std::sync::{Arc, Mutex, OnceLock, PoisonError};

use tokio::sync::watch;

use crate::hub::{PendingEntry, PendingOutcome};

#[cfg(test)]
mod tests;

/// What the cutoff decided for one operation.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Decision {
    /// Leased but never sent: the lease was released without a quarantine.
    NotSent,
    /// The answer, or the budget, settled it first.
    Settled,
    /// A Swarm digest refresh with no answer yet: it settles nothing more, and the next start
    /// confirms it from the service's spec.
    HandedOff,
    /// Any other operation with no answer: it settles as before, indeterminate and quarantined
    /// once its agent's session ends.
    Abandoned,
}

/// Where one operation stands.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum Phase {
    /// The intent is written; nothing is sent yet.
    Leased,
    /// The request went out, or is about to.
    Sent,
    /// The exchange ended before any cutoff.
    Answered,
    /// Cut before the send.
    NotSent,
    /// Cut while waiting, left to reconciliation.
    HandedOff,
    /// Cut while waiting, left to the disconnect.
    Abandoned,
}

/// One mutation's gate.
#[derive(Debug)]
pub(super) struct Gate {
    run_id: Option<String>,
    hand_off: bool,
    phase: watch::Sender<Phase>,
    /// The hub's entry for the request once it is sent: an answer it accepted is the outcome,
    /// even while the operation has not yet moved past its wait.
    entry: OnceLock<Arc<PendingEntry>>,
    /// Held from the permission to send until the frame is enqueued or refused, and by the
    /// cutoff's decision: the cutoff never finds an operation allowed to send whose frame may
    /// still fail to leave.
    sending: Mutex<()>,
}

impl Gate {
    /// A leased operation's gate; `hand_off` when a cutoff while it waits leaves it to
    /// reconciliation.
    pub(super) fn new(run_id: Option<String>, hand_off: bool) -> Arc<Self> {
        Arc::new(Self {
            run_id,
            hand_off,
            phase: watch::channel(Phase::Leased).0,
            entry: OnceLock::new(),
            sending: Mutex::new(()),
        })
    }

    /// Sends through `send` unless `cut` or a cutoff already decided the operation: `None` when
    /// it may not send. The permission and the enqueue are one step to the cutoff, and the phase
    /// moves only once the enqueue's result is known: to sent when the frame left, to answered
    /// when it did not. No observer, the cutoff or a cancelled caller, ever sees an operation as
    /// sent whose frame then fails to leave.
    pub(super) fn send<T, E>(
        &self,
        cut: bool,
        send: impl FnOnce() -> Result<T, E>,
    ) -> Option<Result<T, E>> {
        let _sending = self.sending.lock().unwrap_or_else(PoisonError::into_inner);
        let mut admitted = false;
        self.phase.send_if_modified(|phase| {
            if *phase != Phase::Leased {
                return false;
            }
            if cut {
                *phase = Phase::NotSent;
                return true;
            }
            // Still leased while the frame is enqueued: nothing has left yet.
            admitted = true;
            false
        });
        if !admitted {
            return None;
        }
        let outcome = send();
        let next = if outcome.is_ok() {
            Phase::Sent
        } else {
            // The exchange is over before it began: the send's failure is its outcome.
            Phase::Answered
        };
        self.phase.send_replace(next);
        Some(outcome)
    }

    /// Ties the gate to the hub's entry for its request, before the request is enqueued, so no
    /// answer can be accepted on an entry the gate does not know.
    pub(super) fn attach(&self, entry: &Arc<PendingEntry>) {
        // Set once per operation: a second send never happens on one gate.
        self.entry.get_or_init(|| Arc::clone(entry));
    }

    /// Whether the hub has accepted the agent's answer.
    fn accepted(&self) -> bool {
        self.entry
            .get()
            .is_some_and(|entry| entry.current_outcome() == PendingOutcome::Result)
    }

    /// [`Self::send`] with a send that always leaves; whether it was allowed to.
    #[cfg(test)]
    pub(super) fn begin_send(&self, cut: bool) -> bool {
        self.send(cut, || Ok::<(), ()>(())).is_some()
    }

    /// Records that the exchange ended, unless a cutoff decided first; the phase that holds.
    pub(super) fn answered(&self) -> Phase {
        self.phase.send_if_modified(|phase| {
            if *phase == Phase::Sent {
                *phase = Phase::Answered;
                true
            } else {
                false
            }
        });
        *self.phase.borrow()
    }

    /// The cutoff's decision, taken once: a later call returns the same one.
    fn decide(&self) -> Decision {
        // Never between the permission to send and the enqueue's result.
        let _sending = self.sending.lock().unwrap_or_else(PoisonError::into_inner);
        let mut decision = Decision::Settled;
        let hand_off = self.hand_off;
        self.phase.send_if_modified(|phase| {
            let next = match *phase {
                Phase::Leased | Phase::NotSent => Phase::NotSent,
                // Answered, though the operation has not moved past its wait yet: the answer
                // settles it, whatever the action, so the caller is told the outcome.
                Phase::Sent if self.accepted() => Phase::Answered,
                Phase::Sent if hand_off => Phase::HandedOff,
                Phase::Sent | Phase::Abandoned => Phase::Abandoned,
                Phase::HandedOff => Phase::HandedOff,
                Phase::Answered => Phase::Answered,
            };
            decision = match next {
                Phase::NotSent => Decision::NotSent,
                Phase::HandedOff => Decision::HandedOff,
                Phase::Abandoned => Decision::Abandoned,
                Phase::Leased | Phase::Sent | Phase::Answered => Decision::Settled,
            };
            let changed = next != *phase;
            *phase = next;
            changed
        });
        decision
    }

    /// Resolves once the request has left, or is on its way, and its exchange is not over yet:
    /// never for an operation that was not sent or whose send failed.
    pub(super) async fn left(&self) {
        let mut seen = self.phase.subscribe();
        let left = seen
            .wait_for(|now| matches!(now, Phase::Sent | Phase::HandedOff | Phase::Abandoned))
            .await
            .is_ok();
        if !left {
            std::future::pending::<()>().await;
        }
    }

    /// Resolves once the cutoff reaches `phase`; never otherwise.
    pub(super) async fn reached(&self, phase: Phase) {
        let mut seen = self.phase.subscribe();
        if seen.wait_for(|now| *now == phase).await.is_err() {
            std::future::pending::<()>().await;
        }
    }
}

/// The cutoff's state: which runs, or whether everything, are cut, and the live gates.
#[derive(Debug, Default)]
pub(super) struct Arbiter {
    cut: Mutex<Cut>,
    live: Mutex<HashMap<String, Arc<Gate>>>,
}

#[derive(Debug, Default)]
struct Cut {
    all: bool,
    runs: HashSet<String>,
}

impl Arbiter {
    /// Whether an operation of `run_id` may no longer be sent.
    pub(super) fn is_cut(&self, run_id: Option<&str>) -> bool {
        let cut = self.cut.lock().unwrap_or_else(PoisonError::into_inner);
        cut.all || run_id.is_some_and(|run_id| cut.runs.contains(run_id))
    }

    /// Makes `gate` visible to the cutoff. Done before the send path reads [`Self::is_cut`], so
    /// a cutoff either sees the gate or set its flag before the read.
    pub(super) fn register(&self, operation_id: &str, gate: &Arc<Gate>) {
        self.live
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .insert(operation_id.to_owned(), Arc::clone(gate));
    }

    /// Forgets a finished operation.
    pub(super) fn unregister(&self, operation_id: &str) {
        self.live
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .remove(operation_id);
    }

    /// Cuts the operations of `run_ids`, those live now and any they lease later.
    pub(super) fn cut_runs(&self, run_ids: &[String]) -> Vec<(String, Decision)> {
        self.cut
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .runs
            .extend(run_ids.iter().cloned());
        self.decide(|gate| {
            gate.run_id
                .as_ref()
                .is_some_and(|run_id| run_ids.contains(run_id))
        })
    }

    /// Cuts every operation, those live now and any leased later.
    pub(super) fn cut_all(&self) -> Vec<(String, Decision)> {
        self.cut.lock().unwrap_or_else(PoisonError::into_inner).all = true;
        self.decide(|_| true)
    }

    fn decide(&self, matches: impl Fn(&Gate) -> bool) -> Vec<(String, Decision)> {
        let live: Vec<(String, Arc<Gate>)> = self
            .live
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .iter()
            .filter(|(_, gate)| matches(gate))
            .map(|(id, gate)| (id.clone(), Arc::clone(gate)))
            .collect();
        live.into_iter()
            .map(|(id, gate)| (id, gate.decide()))
            .collect()
    }
}
