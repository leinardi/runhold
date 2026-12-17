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

//! A run the controller's shutdown cuts short (maintenance.md §10.14): no run starts once the
//! shutdown begins and no running one starts another target; after the in-flight share of the
//! budget the dispatcher decides each unanswered dispatch, and the cutoff here ends the waits a
//! dispatch does not own (the self gate), so every run can store its report as `interrupted`.

use std::collections::BTreeSet;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Mutex, PoisonError};
use std::time::Duration;

use service_kit::tokio_util::sync::CancellationToken;
use service_kit::tokio_util::task::TaskTracker;
use tokio::time::Instant;

use super::Runner;
use crate::dispatcher::Dispatcher;
use crate::image::check::SweepStops;
use crate::maintenance::report::{Cut, RESULT_NOT_STARTED, RESULT_UNRESOLVED, TargetResult};
use crate::maintenance::scheduler::Scheduler;

/// Why a target the shutdown kept from starting was not refreshed.
pub(crate) const NOT_STARTED_DETAIL: &str = "not started: the controller is stopping";

/// The runner's side of the shutdown.
#[derive(Debug, Default)]
pub(super) struct Drain {
    draining: AtomicBool,
    /// Cancelled with [`Self::draining`], for the waits that start work one piece at a time.
    admission: CancellationToken,
    cutoff: CancellationToken,
    /// The runs started from the API, which nothing else waits for.
    pub(super) tasks: TaskTracker,
    active: Mutex<BTreeSet<String>>,
}

/// A run's place among the active ones, left when dropped.
pub(super) struct Active<'drain> {
    drain: &'drain Drain,
    run_id: String,
}

impl Drop for Active<'_> {
    fn drop(&mut self) {
        self.drain
            .active
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .remove(&self.run_id);
    }
}

impl Drain {
    /// Records `run_id` as running until the guard drops.
    pub(super) fn enter(&self, run_id: &str) -> Active<'_> {
        self.active
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .insert(run_id.to_owned());
        Active {
            drain: self,
            run_id: run_id.to_owned(),
        }
    }
}

impl Runner {
    /// Starts the shutdown: every later start is refused, and no running run starts another
    /// target.
    pub fn begin_shutdown(&self) {
        self.inner.drain.draining.store(true, Ordering::SeqCst);
        self.inner.drain.admission.cancel();
        self.inner.drain.tasks.close();
    }

    /// What ends a sweep at the shutdown: its admission, then its cutoff.
    pub(super) fn sweep_stops(&self) -> SweepStops<'_> {
        SweepStops {
            admission: &self.inner.drain.admission,
            cutoff: &self.inner.drain.cutoff,
        }
    }

    /// Cancelled once the shutdown began: nothing new may start.
    pub(super) fn admission(&self) -> &CancellationToken {
        &self.inner.drain.admission
    }

    /// Cancelled at [`Runner::cut_off`]: what ends a wait no dispatch owns.
    pub(super) fn cutoff(&self) -> &CancellationToken {
        &self.inner.drain.cutoff
    }

    /// Whether the shutdown has begun.
    #[must_use]
    pub fn is_draining(&self) -> bool {
        self.inner.drain.draining.load(Ordering::SeqCst)
    }

    /// The runs still going, by run ID: the ones whose dispatches the shutdown cuts off.
    #[must_use]
    pub fn active_run_ids(&self) -> Vec<String> {
        self.inner
            .drain
            .active
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .iter()
            .cloned()
            .collect()
    }

    /// Ends every wait a dispatch does not own, once the dispatcher has decided the runs'
    /// dispatches.
    pub fn cut_off(&self) {
        self.inner.drain.cutoff.cancel();
    }

    /// Waits for the runs started from the API, up to `deadline`; whether they all ended.
    pub async fn wait_api_runs(&self, deadline: Instant) -> bool {
        tokio::time::timeout_at(deadline, self.inner.drain.tasks.wait())
            .await
            .is_ok()
    }

    /// Resolves once [`Runner::cut_off`] is called.
    pub(super) async fn cut(&self) {
        self.inner.drain.cutoff.cancelled().await;
    }
}

/// Why a target the shutdown's cutoff ended has no answer.
pub(crate) const CUT_DETAIL: &str = "cut off: the controller stopped before it answered";

/// `line` as a target the shutdown's cutoff ended before it answered.
pub(super) fn cut_short(line: TargetResult) -> TargetResult {
    cut_with(line, CUT_DETAIL)
}

/// `line` as an unanswered target the shutdown's cutoff ended, with its own `detail`.
pub(super) fn cut_with(mut line: TargetResult, detail: &str) -> TargetResult {
    RESULT_UNRESOLVED.clone_into(&mut line.result);
    detail.clone_into(&mut line.detail);
    line.cut = Some(Cut::HandedOff);
    line
}

/// `line` as a target the shutdown kept from starting.
pub(super) fn not_started(mut line: TargetResult) -> TargetResult {
    RESULT_NOT_STARTED.clone_into(&mut line.result);
    NOT_STARTED_DETAIL.clone_into(&mut line.detail);
    line.cut = Some(Cut::NotStarted);
    line
}

/// What the maintenance drain asks of the dispatcher: decide the unanswered dispatches of the
/// runs still going, and say how many it decided.
pub trait RunCutoff: Sync {
    /// Decides every operation of `runs` still waiting.
    fn cut_off_runs(&self, runs: &[String]) -> usize;
}

impl RunCutoff for Dispatcher {
    fn cut_off_runs(&self, runs: &[String]) -> usize {
        Dispatcher::cut_off_runs(self, runs).len()
    }
}

/// How the maintenance drain shares its time.
#[derive(Debug, Clone, Copy)]
pub struct DrainBudget {
    /// How long the dispatches in flight may finish before they are cut off.
    pub in_flight: Duration,
    /// What is kept after the cutoff for the runs to store their reports.
    pub report: Duration,
}

/// The maintenance share of the shutdown (maintenance.md §10.14): no run starts and no running
/// one starts another target; the dispatches in flight get [`DrainBudget::in_flight`] to finish,
/// then the dispatcher decides the rest and the runner ends its other waits, and the runs get
/// [`DrainBudget::report`] to store their reports. Nothing waits past `deadline`.
pub async fn drain_maintenance(
    scheduler: &Scheduler,
    runner: &Runner,
    cutoff: &impl RunCutoff,
    deadline: Instant,
    budget: DrainBudget,
) {
    runner.begin_shutdown();
    scheduler.stop_admitting();
    let in_flight = deadline.min(Instant::now() + budget.in_flight);
    let (runs_settled, api_settled) =
        tokio::join!(scheduler.settle(in_flight), runner.wait_api_runs(in_flight));
    if !(runs_settled && api_settled) {
        let runs = runner.active_run_ids();
        let decided = cutoff.cut_off_runs(&runs);
        tracing::info!(
            runs = runs.len(),
            operations = decided,
            "shutdown: cut off the maintenance runs in flight"
        );
        runner.cut_off();
    }
    let report = deadline.min(Instant::now() + budget.report);
    let (stopped, api_settled) = tokio::join!(scheduler.wait(report), runner.wait_api_runs(report));
    if let Err(error) = stopped {
        tracing::error!(err = %error, "stop maintenance scheduler");
    }
    if !api_settled {
        tracing::error!("stop maintenance: a run started from the API was still going");
    }
}
