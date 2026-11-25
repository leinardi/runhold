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

//! The audit queue (`auditqueue_internal_test.go`).

use std::fmt;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use futures_util::future::BoxFuture;
use jiff::Timestamp;
use service_kit::tokio_util::sync::CancellationToken;
use tokio::time::Instant;

use super::{AUDIT_QUEUE_SIZE, AuditQueue, MAX_ATTEMPTS};
use crate::audit::{AuditResult, Event, TargetType, Trigger};
use crate::hub::testing::wait_for;
use crate::terminal::{AuditFailure, RecordAudit};

/// A controllable auditor (`queueAuditor`): fails its first `failures` calls, delays every
/// write, holds every write until released, and keeps what it accepted.
#[derive(Default)]
struct QueueAuditor {
    state: Mutex<State>,
}

#[derive(Default)]
struct State {
    accepted: Vec<Event>,
    attempts: u32,
    failures: u32,
    delay: Option<Duration>,
    released: Option<CancellationToken>,
}

impl fmt::Debug for QueueAuditor {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("QueueAuditor")
            .finish_non_exhaustive()
    }
}

impl QueueAuditor {
    fn state(&self) -> MutexGuard<'_, State> {
        self.state.lock().unwrap_or_else(PoisonError::into_inner)
    }

    fn recorded(&self) -> usize {
        self.state().accepted.len()
    }

    fn attempts(&self) -> u32 {
        self.state().attempts
    }
}

impl RecordAudit for QueueAuditor {
    fn record<'call>(
        &'call self,
        event: &'call mut Event,
        cancel: &'call CancellationToken,
    ) -> BoxFuture<'call, Result<(), AuditFailure>> {
        Box::pin(async move {
            let (failing, delay, released) = {
                let mut state = self.state();
                state.attempts += 1;
                let failing = state.failures > 0;
                if failing {
                    state.failures -= 1;
                }
                (failing, state.delay, state.released.clone())
            };
            if let Some(released) = released {
                tokio::select! {
                    () = released.cancelled() => {}
                    () = cancel.cancelled() => return Err(AuditFailure::canceled()),
                }
            }
            if let Some(delay) = delay {
                tokio::select! {
                    () = tokio::time::sleep(delay) => {}
                    () = cancel.cancelled() => return Err(AuditFailure::canceled()),
                }
            }
            if failing {
                return Err(AuditFailure("audit write failed".to_owned()));
            }
            if cancel.is_cancelled() {
                return Err(AuditFailure::canceled());
            }
            self.state().accepted.push(event.clone());
            Ok(())
        })
    }
}

/// A detach record of `target_id` (`testEvent`).
fn test_event(target_id: &str) -> Event {
    Event {
        operation_id: String::new(),
        run_id: String::new(),
        trigger: Trigger::Manual,
        actor: "admin".to_owned(),
        target_type: TargetType::Container,
        target_id: target_id.to_owned(),
        target_name: String::new(),
        node_id: String::new(),
        action: "terminal.detach".to_owned(),
        prev_state: String::new(),
        result: AuditResult::Success,
        error_details: String::new(),
        started_at: Timestamp::UNIX_EPOCH,
        ended_at: None,
        outcome: None,
    }
}

fn queue(auditor: &Arc<QueueAuditor>) -> AuditQueue {
    AuditQueue::new(
        CancellationToken::new(),
        Arc::clone(auditor) as Arc<dyn RecordAudit>,
    )
}

/// A record surviving a failed write lands on a later try.
/// Go: `TestAuditQueue_RetriesTransientFailure`
#[tokio::test]
async fn audit_queue_retries_transient_failure() {
    let auditor = Arc::new(QueueAuditor::default());
    auditor.state().failures = 2;
    let queue = queue(&auditor);
    queue.submit(test_event("cont-retry"));
    assert!(queue.drain(Duration::from_secs(10)).await);
    assert_eq!(auditor.recorded(), 1);
    assert_eq!(auditor.attempts(), 3, "two failures then success");
}

/// A record that keeps failing is tried no more than the limit, then logged.
/// Go: `TestAuditQueue_GivesUpAfterMaxAttempts`
#[tokio::test]
async fn audit_queue_gives_up_after_max_attempts() {
    let auditor = Arc::new(QueueAuditor::default());
    auditor.state().failures = MAX_ATTEMPTS + 5;
    let queue = queue(&auditor);
    queue.submit(test_event("cont-doomed"));
    assert!(queue.drain(Duration::from_secs(10)).await);
    assert_eq!(auditor.recorded(), 0);
    assert_eq!(auditor.attempts(), MAX_ATTEMPTS);
}

/// Past the buffer every record gets its own writer, and all are written once released.
/// Go: `TestAuditQueue_QueueFullSpawnsOneShotAndLosesNothing`
#[tokio::test]
async fn audit_queue_queue_full_spawns_one_shot_and_loses_nothing() {
    const OVERFLOW_BY: usize = 25;
    let auditor = Arc::new(QueueAuditor::default());
    let released = CancellationToken::new();
    auditor.state().released = Some(released.clone());
    let queue = queue(&auditor);
    // The worker takes the first record and blocks on it, freeing one slot.
    queue.submit(test_event("cont-first"));
    wait_for(
        Duration::from_secs(5),
        "the worker to take a record",
        || auditor.attempts() >= 1,
    )
    .await;
    let total = AUDIT_QUEUE_SIZE + OVERFLOW_BY;
    for index in 1..total {
        queue.submit(test_event(&format!("cont-{index}")));
    }
    assert!(
        queue.one_shot_writers() >= i64::try_from(OVERFLOW_BY - 1).expect("a count"),
        "one-shot writers {}",
        queue.one_shot_writers()
    );
    released.cancel();
    assert!(queue.drain(Duration::from_secs(30)).await);
    assert_eq!(auditor.recorded(), total);
    assert_eq!(queue.one_shot_writers(), 0);
}

/// Submitting never waits, even when every write takes a while.
/// Go: `TestAuditQueue_SubmitNeverBlocksOnASlowAuditor`
#[tokio::test]
async fn audit_queue_submit_never_blocks_on_a_slow_auditor() {
    const SUBMISSIONS: usize = 50;
    let auditor = Arc::new(QueueAuditor::default());
    auditor.state().delay = Some(Duration::from_millis(100));
    let queue = queue(&auditor);
    let start = Instant::now();
    for index in 0..SUBMISSIONS {
        queue.submit(test_event(&format!("cont-{index}")));
    }
    assert!(start.elapsed() <= Duration::from_millis(500));
    assert!(queue.drain(Duration::from_secs(30)).await);
    assert_eq!(auditor.recorded(), SUBMISSIONS);
}

/// A drain that cannot finish says so rather than hanging or claiming success.
/// Go: `TestAuditQueue_DrainReportsBudgetExhaustion`
#[tokio::test]
async fn audit_queue_drain_reports_budget_exhaustion() {
    let auditor = Arc::new(QueueAuditor::default());
    let released = CancellationToken::new();
    auditor.state().released = Some(released.clone());
    let queue = queue(&auditor);
    queue.submit(test_event("cont-stuck"));
    assert!(!queue.drain(Duration::from_millis(200)).await);
    released.cancel();
}

/// A record submitted after the audit lifetime ended is tried once and logged, not retried.
/// Go: `TestAuditQueue_CancelledContextStopsRetrying`
#[tokio::test]
async fn audit_queue_cancelled_context_stops_retrying() {
    let cancel = CancellationToken::new();
    cancel.cancel();
    let auditor = Arc::new(QueueAuditor::default());
    let queue = AuditQueue::new(cancel, Arc::clone(&auditor) as Arc<dyn RecordAudit>);
    queue.submit(test_event("cont-after-cancel"));
    assert!(queue.drain(Duration::from_secs(10)).await);
    assert_eq!(auditor.recorded(), 0);
    assert_eq!(auditor.attempts(), 1, "a cancelled lifetime is not retried");
}

/// A record arriving after the drain is still written, untracked.
/// Go: `TestAuditQueue_SubmitAfterDrainStillWrites`
#[tokio::test]
async fn audit_queue_submit_after_drain_still_writes() {
    let auditor = Arc::new(QueueAuditor::default());
    let queue = queue(&auditor);
    assert!(queue.drain(Duration::from_secs(10)).await);
    queue.submit(test_event("cont-late"));
    wait_for(
        Duration::from_secs(5),
        "the late record to be written",
        || auditor.recorded() == 1,
    )
    .await;
}

/// A second drain neither fails nor reports failure.
/// Go: `TestAuditQueue_DrainIsIdempotent`
#[tokio::test]
async fn audit_queue_drain_is_idempotent() {
    let queue = queue(&Arc::new(QueueAuditor::default()));
    assert!(queue.drain(Duration::from_secs(10)).await);
    assert!(queue.drain(Duration::from_secs(10)).await);
}
