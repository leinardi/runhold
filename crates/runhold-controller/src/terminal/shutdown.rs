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

//! The drain (`manager_shutdown.go`): every session ended, then their records written, within
//! a bounded budget.

use std::pin::pin;
use std::sync::Arc;
use std::time::Duration;

use futures_util::future::join_all;
use service_kit::tokio_util::sync::CancellationToken;
use tokio::time::{Instant, sleep_until, timeout_at};

use super::session::Request;
use super::{CLOSE_BUDGET, Handle, Manager, reason};
use crate::shutdown::CLOSE_MARGIN;

/// The orderly share of the close budget, in tenths (`closeOrderlyShare`); the audit drain gets
/// the rest.
const ORDERLY_SHARE: u32 = 7;

/// The budget's denominator (`closeTotalShare`).
const TOTAL_SHARE: u32 = 10;

/// The drain finished before every audit record was written; the queue logged each one that did
/// not land (`errAuditDrainIncomplete`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, thiserror::Error)]
#[error("terminal audit records did not drain before shutdown")]
pub struct CloseError;

/// The orderly and the audit shares of what is left until `deadline` (`closeBudgets`), never
/// more than [`CLOSE_BUDGET`].
pub(super) fn budgets(deadline: Instant) -> (Duration, Duration) {
    let budget = CLOSE_BUDGET.min(deadline.saturating_duration_since(Instant::now()));
    let orderly = budget * ORDERLY_SHARE / TOTAL_SHARE;
    (orderly, budget.saturating_sub(orderly))
}

/// The audit drain's budget once the orderly phase is over: its share, but never past
/// [`CLOSE_MARGIN`] before `deadline`, so an orderly phase that overran still leaves the close
/// time to report [`CloseError`] before the shutdown step is cut at `deadline` (finding 141).
fn audit_drain_budget(share: Duration, deadline: Instant) -> Duration {
    let cut = deadline.checked_sub(CLOSE_MARGIN).unwrap_or(deadline);
    share.min(cut.saturating_duration_since(Instant::now()))
}

/// Cancels the audit and lifecycle tokens when dropped, so a close the shutdown step cuts
/// still releases the audit writers and forces the sessions' cleanup (finding 141).
struct CancelOnDrop<'tokens>(&'tokens [&'tokens CancellationToken; 2]);

impl Drop for CancelOnDrop<'_> {
    fn drop(&mut self) {
        for token in self.0 {
            token.cancel();
        }
    }
}

impl Manager {
    /// Ends every session and drains their records, in that order, by `deadline` and within
    /// [`CLOSE_BUDGET`] (`Close`); a second call does nothing.
    ///
    /// The sequence is the point: the ops token first, so nothing new is accepted and no sender
    /// waits on an agent; the accepted starts a moment to settle, each failing its own closing
    /// recheck; every session ended at once, so ten sessions waiting on their agents take one
    /// agent's timeout, not ten; only then the audit drain, and only then the audit lifetime,
    /// since an end record outliving its session is why the queue exists. The lifecycle goes
    /// last, the forced cleanup of whatever the orderly path did not finish.
    ///
    /// # Errors
    ///
    /// [`CloseError`] when the audit records did not all land in time.
    pub async fn close(&self, deadline: Instant) -> Result<(), CloseError> {
        let (orderly, audit_budget) = budgets(deadline);
        {
            let mut registry = self.registry();
            if registry.closing {
                return Ok(());
            }
            registry.closing = true;
        }
        let inner = &self.inner;
        // The audit lifetime first, then the lifecycle, as Go cancels them, whether the close
        // returns or is dropped.
        let tokens = [&inner.audit_closed, &inner.lifecycle];
        let _cancel = CancelOnDrop(&tokens);
        inner.ops.cancel();
        let orderly_deadline = Instant::now() + orderly;
        self.await_pending_starts(orderly_deadline).await;
        self.end_all_sessions().await;
        inner.actors.close();
        if timeout_at(orderly_deadline, inner.actors.wait())
            .await
            .is_err()
        {
            tracing::warn!("terminal sessions did not end within the shutdown budget");
        }
        let drained = inner
            .audit_queue
            .drain(audit_drain_budget(audit_budget, deadline))
            .await;
        if drained { Ok(()) } else { Err(CloseError) }
    }

    /// Waits until no accepted start is still deciding, or `deadline` (`awaitPendingStarts`).
    async fn await_pending_starts(&self, deadline: Instant) {
        loop {
            let mut settled = pin!(self.inner.settled.notified());
            settled.as_mut().enable();
            if self.registry().pending_starts <= 0 {
                return;
            }
            tokio::select! {
                () = settled => {}
                () = sleep_until(deadline) => return,
            }
        }
    }

    /// Asks every session to end, all at once (`endAllSessions`); the budget is the actors'
    /// wait's, not a cancellation of these.
    async fn end_all_sessions(&self) {
        let snapshot: Vec<Arc<Handle>> = self.registry().sessions.values().cloned().collect();
        join_all(snapshot.iter().map(|handle| {
            self.submit(
                handle,
                Request::End {
                    actor: String::new(),
                    reason: reason::CONTROLLER_SHUTDOWN,
                },
            )
        }))
        .await;
    }
}
