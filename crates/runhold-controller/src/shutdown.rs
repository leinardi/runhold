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

//! The shutdown sequence (`internal/server/shutdown.go` `RunShutdown`): everything that must
//! settle before the database closes, in one order and on one budget.
//!
//! The order is decision 4 of the M4 plan, the same as Go's:
//!
//! 1. the terminals, on their own sub-budget. Ending one asks its agent over the agent link, so it
//!    must run before the sessions are drained;
//! 2. the maintenance scheduler and the notifier;
//! 3. the HTTP shutdown, cut [`Budgets::reserve`] before the drain deadline, so a hung one can
//!    never use up the steps after it;
//! 4. closing admission, which does not wait. It comes before the drain, so a handler still
//!    running after an HTTP shutdown timeout cannot start a new operation; then the last handoff
//!    pass, which decides every operation still waiting as a run's are (maintenance.md §10.14),
//!    so a refresh started from the API is handed to the next start rather than quarantined;
//! 5. always, even after an HTTP shutdown error, the agent-session drain: each session's teardown
//!    finishes the actions still waiting on it as disconnected;
//! 6. the wait for the operations the drain woke, so each settles its intent;
//! 7. the auditor close, on what remains of the budget.
//!
//! Every step is cut at its deadline here rather than trusted to honour it, which is what Go's
//! contexts asked of each callee. Every failure is kept; the caller exits 1 when any step failed.

use std::fmt;
use std::future::Future;
use std::time::Duration;

use tokio::time::{Instant, timeout_at};

#[cfg(test)]
mod tests;

/// The drain budget (`shutdownGracePeriod`): steps 1 to 7 run inside it. The database close
/// after it is local and outside it.
pub const GRACE: Duration = Duration::from_secs(30);

/// The terminals' share of the budget (`terminal.CloseBudget`): long enough to wait out an
/// agent's late `terminal.end` and still record it.
pub const TERMINAL: Duration = Duration::from_secs(16);

/// What the HTTP shutdown always leaves for the steps after it (`shutdownReserve`).
pub const RESERVE: Duration = Duration::from_secs(5);

/// How long the maintenance step lets the runs' dispatches in flight finish before it cuts them
/// off (maintenance.md §10.14): long enough for a refresh already answered to settle, short enough
/// to leave the drain its share.
pub const MAINTENANCE_IN_FLIGHT: Duration = Duration::from_secs(8);

/// What the maintenance step keeps after the cutoff for the runs to store their reports.
pub const MAINTENANCE_REPORT: Duration = Duration::from_secs(2);

/// How long before a step's deadline a close that reports its own failure stops waiting: its
/// report must land before the sequence cuts the step at the deadline itself, which would drop
/// the close and name only the step (findings 135 and 141). The auditor close interrupts its
/// delivery in flight this much early, and the terminal close ends its audit drain so.
pub const CLOSE_MARGIN: Duration = Duration::from_millis(100);

/// The three durations [`run`] runs on; tests shorten them.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Budgets {
    /// The whole drain budget.
    pub grace: Duration,
    /// The terminals' share of it.
    pub terminal: Duration,
    /// What the HTTP shutdown always leaves for the steps after it.
    pub reserve: Duration,
}

impl Default for Budgets {
    fn default() -> Self {
        Self {
            grace: GRACE,
            terminal: TERMINAL,
            reserve: RESERVE,
        }
    }
}

/// What [`run`] needs from the controller (`ShutdownTarget`), so the order and the budgets can
/// be tested on a fake. Each step is handed its deadline; [`run`] also cuts it there.
pub trait Target: Sync {
    /// Refuses every later maintenance run and every next target of a running one; returns at
    /// once. First, so nothing new starts while the terminals are closed.
    fn close_maintenance_admission(&self);
    /// Ends every live terminal session and records it.
    fn stop_terminal(&self, deadline: Instant) -> impl Future<Output = ()> + Send;
    /// Halts the maintenance scheduler, waiting for an in-flight run.
    fn stop_maintenance(&self, deadline: Instant) -> impl Future<Output = ()> + Send;
    /// Unsubscribes the notification engine and lets its queued records finish.
    fn stop_notifications(&self, deadline: Instant) -> impl Future<Output = ()> + Send;
    /// Stops accepting connections and drains the requests in flight.
    fn shutdown_http(
        &self,
        deadline: Instant,
    ) -> impl Future<Output = Result<(), StepError>> + Send;
    /// Refuses every later operation; returns at once.
    fn close_admission(&self);
    /// Decides every operation still waiting, before the agents are disconnected; returns at once.
    fn hand_off_operations(&self);
    /// Closes every agent session and waits for each teardown.
    fn drain_agent_sessions(
        &self,
        deadline: Instant,
    ) -> impl Future<Output = Result<(), StepError>> + Send;
    /// Waits for every detached operation to settle.
    fn wait_operations(
        &self,
        deadline: Instant,
    ) -> impl Future<Output = Result<(), StepError>> + Send;
    /// Stops the audit sink workers, interrupting a delivery still in flight at the deadline.
    fn close_auditor(
        &self,
        deadline: Instant,
    ) -> impl Future<Output = Result<(), StepError>> + Send;
}

/// Why one step did not finish cleanly.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[non_exhaustive]
pub enum StepError {
    /// The step was still running at its deadline and was cut there.
    #[error("deadline exceeded")]
    TimedOut,
    /// The step reported a failure of its own.
    #[error("{0}")]
    Failed(String),
}

/// The steps that can fail.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Step {
    /// Step 3.
    Http,
    /// Step 5.
    Drain,
    /// Step 6.
    Operations,
    /// Step 7.
    Auditor,
}

impl fmt::Display for Step {
    /// Go's wrapping text for each step's error.
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(match self {
            Self::Http => "server shutdown",
            Self::Drain => "drain agent sessions",
            Self::Operations => "wait for operations",
            Self::Auditor => "close auditor",
        })
    }
}

/// Every step that failed, in the order they ran (Go's `errors.Join`: one line each).
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{}", lines(.failures))]
pub struct ShutdownError {
    /// The failed steps and why.
    pub failures: Vec<(Step, StepError)>,
}

impl ShutdownError {
    /// Whether `step` failed.
    #[must_use]
    pub fn failed(&self, step: Step) -> Option<&StepError> {
        self.failures
            .iter()
            .find_map(|(failed, error)| (*failed == step).then_some(error))
    }
}

fn lines(failures: &[(Step, StepError)]) -> String {
    let lines: Vec<String> = failures
        .iter()
        .map(|(step, error)| format!("{step}: {error}"))
        .collect();
    lines.join("\n")
}

/// Runs the sequence on `budgets`, starting now. Every failure is logged and returned.
///
/// # Errors
///
/// [`ShutdownError`] naming each step that failed or ran out of time; the later steps ran
/// regardless.
pub async fn run<T: Target>(target: &T, budgets: Budgets) -> Result<(), ShutdownError> {
    let deadline = Instant::now() + budgets.grace;

    target.close_maintenance_admission();
    let terminal_deadline = deadline.min(Instant::now() + budgets.terminal);
    let _ = timeout_at(terminal_deadline, target.stop_terminal(terminal_deadline)).await;
    let _ = timeout_at(deadline, target.stop_maintenance(deadline)).await;
    let _ = timeout_at(deadline, target.stop_notifications(deadline)).await;

    let http_deadline = deadline.checked_sub(budgets.reserve).unwrap_or(deadline);
    let mut failures = Vec::new();
    if let Err(error) = cut(http_deadline, target.shutdown_http(http_deadline)).await {
        failures.push((Step::Http, error));
    }

    target.close_admission();
    target.hand_off_operations();

    if let Err(error) = cut(deadline, target.drain_agent_sessions(deadline)).await {
        failures.push((Step::Drain, error));
    }
    if let Err(error) = cut(deadline, target.wait_operations(deadline)).await {
        failures.push((Step::Operations, error));
    }
    if let Err(error) = cut(deadline, target.close_auditor(deadline)).await {
        failures.push((Step::Auditor, error));
    }

    for (step, error) in &failures {
        tracing::error!(err = %format!("{step}: {error}"), "shutdown");
    }
    if failures.is_empty() {
        Ok(())
    } else {
        Err(ShutdownError { failures })
    }
}

/// `step`, cut at `deadline`.
async fn cut(
    deadline: Instant,
    step: impl Future<Output = Result<(), StepError>>,
) -> Result<(), StepError> {
    timeout_at(deadline, step)
        .await
        .unwrap_or(Err(StepError::TimedOut))
}
