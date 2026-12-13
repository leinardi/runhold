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
//! The operation context (`internal/opctx`): who started an operation, captured before it is
//! detached from the request, and the tracker that admits operations and waits for them at
//! shutdown (decision 4 of the M4 plan).
//!
//! An [`Op`] is owned by the task that runs it through settlement, so dropping the request never
//! ends it; dropping the `Op` releases its slot, exactly once. A nested operation (an `Op` made
//! from another with [`Op::nested`]) shares its root's slot, labels and deadline and releases
//! nothing. The shutdown calls [`Tracker::close_admission`], then drains the agent sessions, then
//! [`Tracker::wait`]: a combined close-and-wait before the drain would spend the budget waiting for
//! dispatches only the drain can wake.

use std::collections::BTreeMap;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use service_kit::tokio_util::task::TaskTracker;
use tokio::sync::Notify;
use tokio::time::Instant;

use crate::audit::Trigger;
use crate::auth::identity::{Identity, Source};

#[cfg(test)]
mod tests;

/// The budget of an operation that names none (`DefaultBudget`): a backstop inside the intent's
/// 15-minute expiry.
pub const DEFAULT_BUDGET: Duration = Duration::from_mins(5);

/// Who started an operation (`Op`'s `Actor`, `Trigger` and `RunID`), captured from the request
/// before the operation is detached from it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Caller {
    /// The user or token name; empty for an unauthenticated internal caller.
    pub actor: String,
    /// What started it.
    pub trigger: Trigger,
    /// The maintenance run it belongs to; empty for none.
    pub run_id: String,
}

impl Caller {
    /// The caller `identity` names (`Detach`'s capture); an absent one is an anonymous manual
    /// caller, as Go's zero identity.
    #[must_use]
    pub fn from_identity(identity: Option<&Identity>, run_id: &str) -> Self {
        Self {
            actor: identity
                .map(|identity| identity.actor.clone())
                .unwrap_or_default(),
            trigger: identity.map_or(Trigger::Manual, |identity| trigger_of(identity.source)),
            run_id: run_id.to_owned(),
        }
    }
}

/// The trigger a source of identity records (`TriggerFromSource`).
#[must_use]
pub const fn trigger_of(source: Source) -> Trigger {
    match source {
        Source::ApiToken => Trigger::ApiToken,
        Source::Scheduler => Trigger::Schedule,
        Source::None | Source::ReverseProxy | Source::LocalAdmin => Trigger::Manual,
    }
}

/// The controller is shutting down and admits no new operation (`ErrShuttingDown`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, thiserror::Error)]
#[error("controller is shutting down")]
pub struct ShuttingDown;

/// Operations were still open when [`Tracker::wait`]'s deadline passed (`ErrOperationsOpen`).
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("operations still open ({}): context deadline exceeded", .0.join(", "))]
pub struct OperationsOpen(pub Vec<String>);

/// One root operation's shared state.
#[derive(Debug)]
struct Root {
    id: u64,
    caller: Caller,
    deadline: Instant,
    /// The operation IDs dispatched under it, for the shutdown log.
    labels: Mutex<Vec<String>>,
}

impl Root {
    /// Its operation IDs joined with `+`, or `unlabeled` (`label`).
    fn label(&self) -> String {
        let labels = lock(&self.labels);
        if labels.is_empty() {
            "unlabeled".to_owned()
        } else {
            labels.join("+")
        }
    }
}

/// A detached operation (`opctx.Op`). Dropping the owner releases its slot.
#[derive(Debug)]
pub struct Op {
    root: Arc<Root>,
    /// The tracker the slot is held in; `None` for a nested operation, which holds none.
    slot: Option<Tracker>,
}

impl Op {
    /// Who started it.
    #[must_use]
    pub fn caller(&self) -> &Caller {
        &self.root.caller
    }

    /// When its budget ends; a nested operation's is its root's.
    #[must_use]
    pub fn deadline(&self) -> Instant {
        self.root.deadline
    }

    /// Records `operation_id` against the root operation, so a shutdown that times out names it
    /// (`Label`).
    pub fn label(&self, operation_id: &str) {
        lock(&self.root.labels).push(operation_id.to_owned());
    }

    /// An operation within this one (`Detach` of an operation's context): same caller, deadline
    /// and slot; it neither registers nor releases.
    #[must_use]
    pub fn nested(&self) -> Self {
        Self {
            root: Arc::clone(&self.root),
            slot: None,
        }
    }
}

impl Drop for Op {
    /// `Cancel`: the owner releases its slot, once.
    fn drop(&mut self) {
        if let Some(tracker) = self.slot.take() {
            tracker.release(self.root.id);
        }
    }
}

/// Admission and the shutdown wait (`opctx.Tracker`). Cheap to clone; clones share state.
#[derive(Clone, Default)]
pub struct Tracker {
    inner: Arc<Inner>,
}

#[derive(Default)]
struct Inner {
    state: Mutex<State>,
    /// Notified each time the open set becomes empty.
    zero: Notify,
    next_id: AtomicU64,
    tasks: TaskTracker,
    /// The writes an operation leaves running beside it (a sent request's record), which
    /// [`Tracker::wait`] lets finish before the database closes.
    markers: TaskTracker,
    /// A test's pause before the lock is taken (`WithAdmissionHook`).
    before_admit: Option<Box<dyn Fn() + Send + Sync>>,
}

#[derive(Debug, Default)]
struct State {
    closed: bool,
    open: BTreeMap<u64, Arc<Root>>,
}

impl std::fmt::Debug for Tracker {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Tracker")
            .field("state", &*lock(&self.inner.state))
            .finish_non_exhaustive()
    }
}

impl Tracker {
    /// A tracker admitting operations.
    #[must_use]
    pub fn new() -> Self {
        Self::default()
    }

    /// A tracker that runs `hook` before each registration takes the lock (`WithAdmissionHook`).
    #[cfg(test)]
    pub(crate) fn with_admission_hook(hook: impl Fn() + Send + Sync + 'static) -> Self {
        Self {
            inner: Arc::new(Inner {
                before_admit: Some(Box::new(hook)),
                ..Inner::default()
            }),
        }
    }

    /// Detaches an operation for `caller` with `budget` (`Detach`); a zero budget is
    /// [`DEFAULT_BUDGET`]. The registration and the closed check share one lock, so a
    /// registration after [`Self::close_admission`] is impossible, not merely unlikely.
    ///
    /// # Errors
    ///
    /// [`ShuttingDown`] once admission is closed; nothing is detached.
    pub fn detach(&self, caller: Caller, budget: Duration) -> Result<Op, ShuttingDown> {
        let budget = if budget.is_zero() {
            DEFAULT_BUDGET
        } else {
            budget
        };
        if let Some(hook) = &self.inner.before_admit {
            hook();
        }
        let root = Arc::new(Root {
            id: self.inner.next_id.fetch_add(1, Ordering::Relaxed),
            caller,
            deadline: Instant::now() + budget,
            labels: Mutex::default(),
        });
        let mut state = lock(&self.inner.state);
        if state.closed {
            return Err(ShuttingDown);
        }
        state.open.insert(root.id, Arc::clone(&root));
        drop(state);
        Ok(Op {
            root,
            slot: Some(self.clone()),
        })
    }

    /// Runs `operation` as a task on the tracker, apart from the request that started it.
    pub(crate) fn spawn<F>(&self, operation: F)
    where
        F: std::future::Future<Output = ()> + Send + 'static,
    {
        self.inner.tasks.spawn(operation);
    }

    /// Runs `write` beside the operation that started it, and makes [`Self::wait`] wait for it.
    pub(crate) fn spawn_marker<F>(&self, write: F)
    where
        F: std::future::Future<Output = ()> + Send + 'static,
    {
        self.inner.markers.spawn(write);
    }

    /// Refuses every later registration; returns at once (`CloseAdmission`).
    pub fn close_admission(&self) {
        lock(&self.inner.state).closed = true;
    }

    /// Waits until no operation is open and every write they left running has finished, or
    /// `deadline` passes (`Wait`).
    ///
    /// # Errors
    ///
    /// [`OperationsOpen`] naming each operation still open at the deadline; its intent stays for
    /// the startup sweep.
    pub async fn wait(&self, deadline: Instant) -> Result<(), OperationsOpen> {
        self.wait_open(deadline).await?;
        self.inner.markers.close();
        if tokio::time::timeout_at(deadline, self.inner.markers.wait())
            .await
            .is_err()
        {
            return Err(OperationsOpen(vec![
                "the record of a sent request".to_owned(),
            ]));
        }
        Ok(())
    }

    /// Waits until no operation is open, or `deadline` passes.
    async fn wait_open(&self, deadline: Instant) -> Result<(), OperationsOpen> {
        loop {
            let emptied = self.inner.zero.notified();
            tokio::pin!(emptied);
            emptied.as_mut().enable();
            if lock(&self.inner.state).open.is_empty() {
                return Ok(());
            }
            tokio::select! {
                () = emptied => {}
                () = tokio::time::sleep_until(deadline) => {
                    let open = self.open_operations();
                    return if open.is_empty() { Ok(()) } else { Err(OperationsOpen(open)) };
                }
            }
        }
    }

    /// The label of every open operation, sorted (`OpenOperations`).
    #[must_use]
    pub fn open_operations(&self) -> Vec<String> {
        let roots: Vec<Arc<Root>> = lock(&self.inner.state).open.values().cloned().collect();
        let mut labels: Vec<String> = roots.iter().map(|root| root.label()).collect();
        labels.sort();
        labels
    }

    fn release(&self, id: u64) {
        let mut state = lock(&self.inner.state);
        if state.open.remove(&id).is_some() && state.open.is_empty() {
            self.inner.zero.notify_waiters();
        }
    }
}

fn lock<T>(mutex: &Mutex<T>) -> MutexGuard<'_, T> {
    mutex.lock().unwrap_or_else(PoisonError::into_inner)
}
