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

//! The records a session writes on its own (`auditqueue.go`), without its actor ever waiting on
//! the database.
//!
//! Two rules shape it. Nothing is dropped: these records are the only trace of sessions that
//! have no other persistence. And the actor never blocks: it owns every transition of its
//! session, so a slow auditor must not stall a detach, an end, or a browser's frames. When the
//! queue is full the two conflict, and the tie-break is a one-shot writer per record, visible in
//! [`AuditQueue::one_shot_writers`]. User-driven records (start, attach, end requested) never
//! come here: they are written on the caller's task and fail closed.

use std::sync::atomic::{AtomicI64, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use service_kit::tokio_util::sync::CancellationToken;
use service_kit::tokio_util::task::TaskTracker;
use tokio::sync::mpsc;

use super::{AuditFailure, RecordAudit};
use crate::audit::Event;

/// How many records may wait for the worker (`auditQueueSize`): a burst of ends across every
/// allowed session, not the steady trickle.
pub(super) const AUDIT_QUEUE_SIZE: usize = 1024;

/// One write's bound (`auditAttemptTimeout`), so a stuck write cannot hold everything behind it.
const ATTEMPT_TIMEOUT: Duration = Duration::from_secs(5);

/// Tries per record before it is logged as lost (`auditMaxAttempts`): a transient lock clears
/// well within this, and retrying a real outage forever would only bury it.
pub(super) const MAX_ATTEMPTS: u32 = 3;

/// The wait before the second try, doubled for the third (`auditRetryBackoff`).
const RETRY_BACKOFF: Duration = Duration::from_millis(250);

/// The queue (`auditQueue`); its worker starts with it.
pub(super) struct AuditQueue {
    shared: Arc<Shared>,
    /// `None` once the drain began: the decision to enqueue and the close share this lock.
    records: Mutex<Option<mpsc::Sender<Event>>>,
    worker: TaskTracker,
    one_shots: TaskTracker,
}

/// What the worker and every one-shot writer share.
struct Shared {
    auditor: Arc<dyn RecordAudit>,
    /// Bounds every write; the drain, not this, ends the queue.
    cancel: CancellationToken,
    one_shots: AtomicI64,
}

impl AuditQueue {
    /// Starts the worker, so it must be built on the runtime (`newAuditQueue`).
    pub(super) fn new(cancel: CancellationToken, auditor: Arc<dyn RecordAudit>) -> Self {
        let shared = Arc::new(Shared {
            auditor,
            cancel,
            one_shots: AtomicI64::new(0),
        });
        let (records, mut received) = mpsc::channel::<Event>(AUDIT_QUEUE_SIZE);
        let worker = TaskTracker::new();
        let draining = Arc::clone(&shared);
        // The range ends only after every queued record was written: closing the channel, not
        // a separate signal, is what makes the drain complete.
        worker.spawn(async move {
            while let Some(mut event) = received.recv().await {
                draining.write_with_retry(&mut event).await;
            }
        });
        worker.close();
        Self {
            shared,
            records: Mutex::new(Some(records)),
            worker,
            one_shots: TaskTracker::new(),
        }
    }

    fn records(&self) -> MutexGuard<'_, Option<mpsc::Sender<Event>>> {
        self.records.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Hands `event` to the queue (`Submit`); never waits and never drops: a full queue starts
    /// a one-shot writer for it.
    pub(super) fn submit(&self, event: Event) {
        let records = self.records();
        let Some(sender) = records.as_ref() else {
            drop(records);
            // Nothing waits for this one: the drain already decided what it would wait for. It
            // is still written, and the log says it was not accounted for.
            tracing::error!(
                action = event.action,
                actor = event.actor,
                target_id = event.target_id,
                "terminal audit record submitted after the queue drained; writing it untracked"
            );
            self.start_writer(event, Tracking::Untracked);
            return;
        };
        match sender.try_send(event) {
            Ok(()) => {}
            Err(
                mpsc::error::TrySendError::Full(event) | mpsc::error::TrySendError::Closed(event),
            ) => {
                // Spawned under the lock, so the drain's close cannot slip between the decision
                // and the tracking.
                self.start_writer(event, Tracking::Tracked);
            }
        }
    }

    /// How many overflow writers are in flight (`OneShotWriters`): the debug signal for a
    /// saturated queue.
    pub(super) fn one_shot_writers(&self) -> i64 {
        self.shared.one_shots.load(Ordering::SeqCst)
    }

    /// Stops accepting, waits for the worker to write everything queued and for the overflow
    /// writers in flight, and gives up after `budget` (`Drain`); whether everything was written.
    /// The submitters must have stopped first; a later record is written untracked.
    pub(super) async fn drain(&self, budget: Duration) -> bool {
        let Some(sender) = self.records().take() else {
            return true;
        };
        drop(sender);
        self.one_shots.close();
        let finished = async {
            self.worker.wait().await;
            self.one_shots.wait().await;
        };
        if tokio::time::timeout(budget, finished).await.is_ok() {
            return true;
        }
        tracing::error!(
            budget = ?budget,
            one_shot_writers = self.one_shot_writers(),
            "terminal audit queue did not drain within its budget"
        );
        false
    }

    /// Writes `event` on its own task; a tracked one is waited for by the drain.
    fn start_writer(&self, mut event: Event, tracking: Tracking) {
        let shared = Arc::clone(&self.shared);
        shared.one_shots.fetch_add(1, Ordering::SeqCst);
        let write = async move {
            shared.write_with_retry(&mut event).await;
            shared.one_shots.fetch_sub(1, Ordering::SeqCst);
        };
        match tracking {
            Tracking::Tracked => drop(self.one_shots.spawn(write)),
            Tracking::Untracked => drop(tokio::spawn(write)),
        }
    }
}

/// Whether the drain waits for a writer.
#[derive(Debug, Clone, Copy)]
enum Tracking {
    Tracked,
    Untracked,
}

impl Shared {
    /// Tries `event` until it lands or the tries run out, then logs it (`writeWithRetry`). The
    /// log carries the record's own fields: a terminal record's details are session metadata,
    /// never terminal contents, so a lost record can be rebuilt without leaking output.
    async fn write_with_retry(&self, event: &mut Event) {
        let mut backoff = RETRY_BACKOFF;
        let mut last = None;
        for attempt in 1..=MAX_ATTEMPTS {
            match self.attempt(event).await {
                Ok(()) => return,
                Err(failure) => last = Some(failure),
            }
            // A cancelled audit lifetime fails every remaining try alike; spending the backoff
            // on it only delays the line that says the record was lost.
            if self.cancel.is_cancelled() {
                break;
            }
            if attempt < MAX_ATTEMPTS {
                tokio::select! {
                    () = tokio::time::sleep(backoff) => {}
                    () = self.cancel.cancelled() => {}
                }
                backoff *= 2;
            }
        }
        tracing::error!(
            action = event.action,
            actor = event.actor,
            trigger = event.trigger.as_str(),
            target_type = event.target_type.as_str(),
            target_id = event.target_id,
            node_id = event.node_id,
            result = event.result.as_str(),
            details = event.prev_state,
            err = last.map(|failure| failure.0).unwrap_or_default(),
            "terminal audit record lost"
        );
    }

    /// One write, bounded by its own deadline under the audit lifetime.
    async fn attempt(&self, event: &mut Event) -> Result<(), AuditFailure> {
        let attempt = self.cancel.child_token();
        let _cancel_on_return = attempt.clone().drop_guard();
        tokio::select! {
            written = self.auditor.record(event, &attempt) => written,
            () = tokio::time::sleep(ATTEMPT_TIMEOUT) => Err(AuditFailure::deadline()),
        }
    }
}

#[cfg(test)]
mod tests;
