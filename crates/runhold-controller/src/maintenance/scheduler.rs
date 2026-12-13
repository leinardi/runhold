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
 * Adapted from awtrix-controller/src/scheduler/mod.rs at 5893948e551f, originally MIT, Copyright (c) 2026 Roberto Leinardi.
 */

//! Go's `internal/scheduler`: one cron entry per enabled job, each run through the runner the
//! manual trigger uses (maintenance.md §10.12). It never arbitrates overlap: the runner's locks
//! do, so a tick that loses the race is recorded as a skipped run.
//!
//! Each entry is one task that sleeps until its next fire time, read against the injected
//! [`Clock`] in the maintenance zone, and starts the run as a task of its own: robfig/cron does
//! not skip a tick while the previous run is still going, so neither does this. The next fire
//! time is computed from the wake time, as robfig's is. A test drives it all with a paused
//! runtime and a `TokioClock`.

#[cfg(test)]
mod tests;

use std::collections::HashMap;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use clock::Clock;
use futures_util::future::BoxFuture;
use jiff::ZonedDateTime;
use jiff::tz::TimeZone;
use service_kit::tokio_util::sync::CancellationToken;
use service_kit::tokio_util::task::TaskTracker;
use tokio::time::Instant;

use super::cron::{Schedule, ScheduleError};
use super::jobs::JobDefinition;
use super::report::RunReport;
use super::runner::{RunError, RunOptions, Runner};
use crate::audit::Trigger;
use crate::dispatcher::Caller;
use crate::hub::lock;

/// The actor a scheduled run is recorded as (`identity.SourceScheduler`).
pub const ACTOR_SCHEDULER: &str = "scheduler";

/// What the scheduler runs a job through (the subset of the runner it depends on).
pub trait JobRunner: Send + Sync {
    /// Runs `job_name` once (`Runner.Run`).
    fn run<'call>(
        &'call self,
        job_name: &'call str,
        options: RunOptions,
    ) -> BoxFuture<'call, Result<RunReport, RunError>>;
}

impl JobRunner for Runner {
    fn run<'call>(
        &'call self,
        job_name: &'call str,
        options: RunOptions,
    ) -> BoxFuture<'call, Result<RunReport, RunError>> {
        Box::pin(Runner::run(self, job_name, options))
    }
}

/// A random delay in `[0, max)` (Go's `rand.N`); replaced in tests.
pub type Jitter = Arc<dyn Fn(Duration) -> Duration + Send + Sync>;

/// A schedule that did not parse (`register job %q with schedule %q: %w`).
#[derive(Debug, thiserror::Error)]
#[error(
    "register job {} with schedule {}: {source}",
    runhold_protocol::go_text::quote(.job_name),
    runhold_protocol::go_text::quote(.schedule)
)]
pub struct RegisterError {
    /// The job.
    pub job_name: String,
    /// Its schedule.
    pub schedule: String,
    /// Why it did not parse.
    pub source: ScheduleError,
}

/// In-flight runs outlived the stop's deadline (`stop scheduler: context deadline exceeded`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, thiserror::Error)]
#[error("stop scheduler: context deadline exceeded")]
pub struct StopError;

/// The maintenance scheduler (`Scheduler`).
pub struct Scheduler {
    zone: TimeZone,
    runner: Arc<dyn JobRunner>,
    clock: Arc<dyn Clock>,
    jitter: Jitter,
    entries: Mutex<HashMap<String, Entry>>,
    jitters: Mutex<HashMap<String, Duration>>,
    cancel: CancellationToken,
    /// The token the scheduled runs carry: the shutdown cuts them off through the runner and the
    /// dispatcher instead, so this ends only a run still going when the stop's deadline passes.
    runs: CancellationToken,
    tasks: TaskTracker,
}

/// One enabled job's schedule and its next fire time, `None` until the scheduler starts or when
/// the schedule never fires again.
#[derive(Clone)]
struct Entry {
    schedule: Arc<Schedule>,
    next: Arc<Mutex<Option<ZonedDateTime>>>,
}

impl std::fmt::Debug for Scheduler {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Scheduler")
            .field("zone", &self.zone)
            .finish_non_exhaustive()
    }
}

impl Scheduler {
    /// A scheduler firing in `zone` (`maintenance.timezone`) and running through `runner`.
    #[must_use]
    pub fn new(zone: TimeZone, runner: Arc<dyn JobRunner>, clock: Arc<dyn Clock>) -> Self {
        Self {
            zone,
            runner,
            clock,
            jitter: Arc::new(random_below),
            entries: Mutex::new(HashMap::new()),
            jitters: Mutex::new(HashMap::new()),
            cancel: CancellationToken::new(),
            runs: CancellationToken::new(),
            tasks: TaskTracker::new(),
        }
    }

    /// The same scheduler drawing its jitter from `jitter`.
    #[must_use]
    pub fn with_jitter(mut self, jitter: Jitter) -> Self {
        self.jitter = jitter;
        self
    }

    /// Adds an entry for every enabled job (`Register`), stopping at the first schedule that does
    /// not parse. A disabled job gets no entry, `enabled` gating scheduling only, but every job's
    /// jitter is kept.
    ///
    /// # Errors
    ///
    /// [`RegisterError`] for the first job whose schedule does not parse.
    pub fn register(&self, jobs: &[JobDefinition]) -> Result<(), RegisterError> {
        for job in jobs {
            lock(&self.jitters).insert(job.name.to_owned(), job.jitter);
            if !job.enabled {
                continue;
            }
            let schedule = Schedule::parse(&job.schedule).map_err(|source| RegisterError {
                job_name: job.name.to_owned(),
                schedule: job.schedule.clone(),
                source,
            })?;
            lock(&self.entries).insert(
                job.name.to_owned(),
                Entry {
                    schedule: Arc::new(schedule),
                    next: Arc::new(Mutex::new(None)),
                },
            );
        }
        Ok(())
    }

    /// Starts every registered entry (`Start`). Must be called within a tokio runtime.
    pub fn start(self: &Arc<Self>) {
        let entries: Vec<(String, Entry)> = lock(&self.entries)
            .iter()
            .map(|(name, entry)| (name.clone(), entry.clone()))
            .collect();
        for (name, entry) in entries {
            let scheduler = Arc::clone(self);
            self.tasks
                .spawn(async move { scheduler.drive(name, entry).await });
        }
    }

    /// One entry's loop: sleep to the next fire time, start the run, compute the next.
    async fn drive(self: Arc<Self>, name: String, entry: Entry) {
        let mut from = self.clock.now().to_zoned_datetime(self.zone.clone());
        loop {
            let next = entry.schedule.next(&from);
            lock(&entry.next).clone_from(&next);
            // A schedule that never fires again keeps its entry, as robfig's does.
            let Some(due) = next else { return };
            loop {
                let delay = Duration::try_from(due.timestamp().duration_since(self.clock.now()))
                    .unwrap_or(Duration::ZERO);
                tokio::select! {
                    biased;
                    () = self.cancel.cancelled() => return,
                    () = tokio::time::sleep(delay) => {}
                }
                // A wall clock stepped back since the sleep began has not reached the fire time.
                if self.clock.now() >= due.timestamp() {
                    break;
                }
            }
            let scheduler = Arc::clone(&self);
            let job = name.clone();
            self.tasks
                .spawn(async move { scheduler.run_job(&job).await });
            from = self.clock.now().to_zoned_datetime(self.zone.clone());
        }
    }

    /// One scheduled run (`runJob`): the job's jitter, unless the scheduler stops first, then the
    /// run as the scheduler. A lock conflict is expected whenever a manual run won the race, and
    /// the runner already recorded it.
    async fn run_job(&self, job_name: &str) {
        let max = lock(&self.jitters)
            .get(job_name)
            .copied()
            .unwrap_or_default();
        if !max.is_zero() {
            tokio::select! {
                biased;
                () = self.cancel.cancelled() => return,
                () = tokio::time::sleep((self.jitter)(max)) => {}
            }
        }
        let options = RunOptions {
            trigger: Trigger::Schedule,
            actor: ACTOR_SCHEDULER.to_owned(),
            dry_run: false,
            persist: true,
            override_protect: false,
            caller: Caller {
                actor: ACTOR_SCHEDULER.to_owned(),
                trigger: Trigger::Schedule,
                run_id: String::new(),
            },
            // Not the scheduler's own token: the shutdown lets a run in flight finish what it can
            // and store its report (maintenance.md §10.14) before anything cancels it.
            cancel: self.runs.clone(),
        };
        match self.runner.run(job_name, options).await {
            Ok(_) | Err(RunError::Locked(_)) => {}
            Err(error) => tracing::error!(job = job_name, err = %error, "scheduled job run failed"),
        }
    }

    /// Stops every entry and waits for the runs in flight, up to `deadline` (`Stop`). A jitter
    /// wait not yet over is abandoned, and its run never starts.
    ///
    /// # Errors
    ///
    /// [`StopError`] when a run was still going at `deadline`.
    pub async fn stop(&self, deadline: Instant) -> Result<(), StopError> {
        self.stop_admitting();
        self.wait(deadline).await
    }

    /// Stops every entry, so no further run starts; a run in flight goes on.
    pub fn stop_admitting(&self) {
        self.cancel.cancel();
        self.tasks.close();
    }

    /// Waits for the runs in flight up to `deadline`, then cancels any still going.
    ///
    /// # Errors
    ///
    /// [`StopError`] when a run was still going at `deadline`.
    pub async fn wait(&self, deadline: Instant) -> Result<(), StopError> {
        let waited = tokio::time::timeout_at(deadline, self.tasks.wait()).await;
        if waited.is_err() {
            self.runs.cancel();
        }
        waited.map_err(|_| StopError)
    }

    /// Waits for the runs in flight up to `deadline`, cancelling nothing; whether they all
    /// ended.
    pub async fn settle(&self, deadline: Instant) -> bool {
        tokio::time::timeout_at(deadline, self.tasks.wait())
            .await
            .is_ok()
    }

    /// A job's next fire time (`NextRun`): `None` for a job with no entry (unknown or disabled),
    /// `Some(None)` before the scheduler starts or for a schedule that never fires, which Go
    /// reports as its zero time.
    #[must_use]
    pub fn next_run(&self, job_name: &str) -> Option<Option<ZonedDateTime>> {
        let entries = lock(&self.entries);
        let entry = entries.get(job_name)?;
        let next = lock(&entry.next).clone();
        Some(next)
    }
}

/// A uniformly random duration in `[0, max)` (`rand.N`); zero when no randomness is available,
/// which only shortens a delay meant to spread starts.
fn random_below(max: Duration) -> Duration {
    let nanos = u64::try_from(max.as_nanos()).unwrap_or(u64::MAX);
    if nanos == 0 {
        return Duration::ZERO;
    }
    Duration::from_nanos(getrandom::u64().map_or(0, |random| random % nanos))
}
