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

//! The maintenance runner (`runner.go`, split): the engine the scheduler and the manual trigger
//! share (maintenance.md §10.12). It never queues: a run that meets a conflicting one is recorded
//! as skipped.
//!
//! A run's dispatches go through the shared [`Refresher`] and [`Pruner`], as the run's caller
//! (`RunOptions::caller`, Go's context identity) with the run's ID. A run is cancelled through
//! [`RunOptions::cancel`], the scheduler's stop as Go's scheduler cancels its base context: no
//! further target starts, a dispatch under way reads `context canceled` (it settles on the
//! dispatcher's own task, as Go's detached dispatch does), and the writes Go's cancelled context
//! fails are skipped: the run's row and audit events, a refresh's history row and a skip note.
//! What Go still does on its cancelled context is still done: a Swarm refresh's counters and
//! announcement, `job.run_completed`, and a scan's end-of-scan passes.

mod bookkeeping;
mod compose;
mod drain;
mod evaluate;
mod prune;
mod resume;
mod rollout;
mod self_refresh;
mod skip_audit;
#[cfg(test)]
mod tests;
mod workset;

use std::collections::BTreeMap;
use std::sync::Arc;

use clock::Clock;
use jiff::Timestamp;
use runhold_protocol::go_json::GoTime;
use runhold_protocol::labels::Defaults;
use runhold_protocol::selfid::SelfIdentity;
use service_kit::tokio_util::sync::CancellationToken;
use sqlx::SqlitePool;

pub use self::drain::{DrainBudget, RunCutoff, drain_maintenance};
pub(crate) use self::evaluate::evaluation_line;
pub use self::prune::NodePruneError;
pub(crate) use self::skip_audit::ACTION_REFRESH_SKIPPED;
use super::jobs::JobDefinition;
use super::lock::{HolderInfo, LockManager};
use super::model::JobType;
use super::prune::Pruner;
use super::refresh::{Refresher, ReleaseChecker};
use super::report::{PrunePolicySummary, RunReport, RunSummary, STATUS_RUNNING};
use crate::audit::{Auditor, Trigger};
use crate::db::repo::ops_history::{self, NewOpsRun, OpsRunError};
use crate::db::repo::ops_recovery;
use crate::dispatcher::{Caller, Origin};
use crate::eventbus::{Bus, Event, EventType};
use crate::hub::authority::InventoryReadiness;
use crate::image::check::{publish_stale_image_checks, warn_unmatched_registry_hosts};
use crate::inventory::consumers::SessionSource;

/// How one run is asked for (`RunOptions`).
#[derive(Debug, Clone)]
pub struct RunOptions {
    /// What started it.
    pub trigger: Trigger,
    /// Who.
    pub actor: String,
    /// A preview; a scan and a job configured `dry_run` always are one.
    pub dry_run: bool,
    /// Whether `ops_history` records it: every run does but the manual dry-run preview.
    pub persist: bool,
    /// Drops `runhold.prune.protect` for a manual prune run; every other run ignores it.
    pub override_protect: bool,
    /// Who the run's dispatches act as (Go's context identity): its audit rows' trigger and
    /// actor, which for an API token differ from the run's own `manual`.
    pub caller: Caller,
    /// Cancels the run (Go's context): the scheduler's stop. A manual run's is never cancelled,
    /// as Go detaches it from its request.
    pub cancel: CancellationToken,
}

/// Why a run did not complete (`Run`'s error).
#[derive(Debug, thiserror::Error)]
pub enum RunError {
    /// No job of that name is configured (`ErrUnknownJob`).
    #[error("unknown maintenance job: {}", runhold_protocol::go_text::quote(.0))]
    UnknownJob(String),
    /// The controller is shutting down: no run starts (maintenance.md §10.14).
    #[error("the controller is shutting down")]
    ShuttingDown,
    /// A conflicting run holds the lock (`ErrJobLocked`); the refused run was recorded.
    #[error("maintenance job is locked by another run")]
    Locked(Box<RunReport>),
    /// The run was cancelled ([`RunOptions::cancel`]): it announced its end, but its row is left
    /// to the next start's orphan recovery, as a cancelled Go context leaves it.
    #[error("maintenance job {} canceled: context canceled", runhold_protocol::go_text::quote(.0))]
    Canceled(String),
    /// Its `running` row could not be written.
    #[error("insert ops run: {0}")]
    Insert(#[source] sqlx::Error),
    /// Its targets could not be discovered; the run was recorded as failed.
    #[error("discover targets for job {}: {cause}", runhold_protocol::go_text::quote(.job_name))]
    Discovery {
        /// The job.
        job_name: String,
        /// Why.
        cause: String,
        /// The failed run's report.
        report: Box<RunReport>,
    },
    /// It completed but its report was not persisted.
    #[error(
        "job {} completed with status {} but the durable run report was not persisted: {cause}",
        runhold_protocol::go_text::quote(.job_name),
        .report.status
    )]
    NotPersisted {
        /// The job.
        job_name: String,
        /// Why.
        cause: String,
        /// The run's report.
        report: Box<RunReport>,
    },
}

/// The maintenance runner (`Runner`); cheap to clone.
#[derive(Clone)]
pub struct Runner {
    inner: Arc<Inner>,
}

struct Inner {
    db: SqlitePool,
    refresher: Refresher,
    pruner: Pruner,
    defaults: Defaults,
    sessions: Option<Arc<dyn SessionSource>>,
    auditor: Auditor,
    bus: Option<Bus>,
    locks: LockManager,
    clock: Arc<dyn Clock>,
    jobs: BTreeMap<&'static str, JobDefinition>,
    registry_hosts: Vec<String>,
    release_checker: Option<Arc<dyn ReleaseChecker>>,
    self_identity: SelfIdentity,
    readiness: Option<Arc<dyn InventoryReadiness>>,
    /// How long one agent service's gate waits: [`self_refresh::SELF_WAIT`] outside tests.
    self_wait: std::time::Duration,
    /// How often a waited rollout's service row is read: [`rollout::ROLLOUT_POLL`] outside tests.
    rollout_poll: std::time::Duration,
    /// The shutdown's state.
    drain: drain::Drain,
}

impl std::fmt::Debug for Runner {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Runner")
            .field("jobs", &self.inner.jobs.keys())
            .finish_non_exhaustive()
    }
}

/// What a runner is built from (`NewRunner`, `SetRegistryHosts` and `SetReleaseChecker`).
pub struct RunnerParts {
    /// The database.
    pub db: SqlitePool,
    /// What evaluates, applies and records a digest refresh.
    pub refresher: Refresher,
    /// What dispatches a node prune.
    pub pruner: Pruner,
    /// The label policy defaults a Compose target's image state is read with
    /// (`SetComposeInputs`).
    pub defaults: Defaults,
    /// Which agents are connected now; `None` reads every Compose target as not yet reported,
    /// the honest answer for a runner that cannot tell.
    pub sessions: Option<Arc<dyn SessionSource>>,
    /// The audit log.
    pub auditor: Auditor,
    /// The bus a run announces itself on.
    pub bus: Option<Bus>,
    /// The job-type locks.
    pub locks: LockManager,
    /// The wall clock.
    pub clock: Arc<dyn Clock>,
    /// The normalized jobs.
    pub jobs: Vec<JobDefinition>,
    /// `registries[].host`, for the unmatched-host warning after a scan; empty skips it.
    pub registry_hosts: Vec<String>,
    /// The release pass a scan ends with; `None` skips it.
    pub release_checker: Option<Arc<dyn ReleaseChecker>>,
    /// What the controller runs as, detected once at startup, so a digest refresh can find the
    /// controller's own service among its targets.
    pub self_identity: SelfIdentity,
    /// The inventory readiness signal a gate on Runhold's own agents waits for; `None` never
    /// proves one, so a run refreshes nothing after an agent service.
    pub readiness: Option<Arc<dyn InventoryReadiness>>,
}

/// Who a run acts as (`runIdentity`).
#[derive(Debug, Clone, Copy)]
struct ActiveRun<'run> {
    run_id: &'run str,
    job: &'run JobDefinition,
    options: &'run RunOptions,
    started: Timestamp,
    dry_run: bool,
    /// A resumed run's workset, by service ID: it acts only on these, as they were planned.
    plan: Option<&'run resume::Plan>,
}

impl ActiveRun<'_> {
    /// Where the run's dispatches come from: its caller, carrying the run's ID.
    fn origin(&self) -> Origin<'static> {
        Origin::Caller(Caller {
            run_id: self.run_id.to_owned(),
            ..self.options.caller.clone()
        })
    }

    /// Whether the run drops `runhold.prune.protect`: only a manual prune run may, never a
    /// scheduled one (labels.md).
    fn overrides(&self) -> bool {
        self.options.override_protect
            && self.job.job_type == JobType::Prune
            && self.options.trigger == Trigger::Manual
    }
}

impl Runner {
    /// A runner over `parts`.
    #[must_use]
    pub fn new(parts: RunnerParts) -> Self {
        let jobs = parts.jobs.into_iter().map(|job| (job.name, job)).collect();
        Self {
            inner: Arc::new(Inner {
                db: parts.db,
                refresher: parts.refresher,
                pruner: parts.pruner,
                defaults: parts.defaults,
                sessions: parts.sessions,
                auditor: parts.auditor,
                bus: parts.bus,
                locks: parts.locks,
                clock: parts.clock,
                jobs,
                registry_hosts: parts.registry_hosts,
                release_checker: parts.release_checker,
                self_identity: parts.self_identity,
                readiness: parts.readiness,
                self_wait: self_refresh::SELF_WAIT,
                rollout_poll: rollout::ROLLOUT_POLL,
                drain: drain::Drain::default(),
            }),
        }
    }

    /// The runner with a gate that waits `wait` instead, so a test of a gate that never passes
    /// ends at once; a paused clock cannot stand in, since it also expires the pool's timeouts.
    #[cfg(test)]
    #[must_use]
    pub(crate) fn with_self_wait(mut self, wait: std::time::Duration) -> Self {
        if let Some(inner) = Arc::get_mut(&mut self.inner) {
            inner.self_wait = wait;
        }
        self
    }

    /// The runner with a rollout wait that reads the service row every `poll` instead, so a
    /// test's rollout ends as soon as its row does; a paused clock cannot stand in, as for the gate.
    #[cfg(test)]
    #[must_use]
    pub(crate) fn with_rollout_poll(mut self, poll: std::time::Duration) -> Self {
        if let Some(inner) = Arc::get_mut(&mut self.inner) {
            inner.rollout_poll = poll;
        }
        self
    }

    /// The database, for the target resolution beside the runner.
    pub(super) fn db(&self) -> &SqlitePool {
        &self.inner.db
    }

    /// Runhold's own services among the targets, resolved now (maintenance.md §10.14).
    ///
    /// # Errors
    ///
    /// A failed query.
    pub async fn self_targets(&self) -> Result<super::self_targets::SelfTargets, sqlx::Error> {
        super::self_targets::resolve(
            &self.inner.db,
            self.inner.sessions.as_deref(),
            &self.inner.self_identity,
        )
        .await
    }

    /// What the controller runs as, detected at startup.
    #[must_use]
    pub fn self_identity(&self) -> &SelfIdentity {
        &self.inner.self_identity
    }

    /// The configured jobs, by name (`Jobs`).
    pub fn jobs(&self) -> impl Iterator<Item = &JobDefinition> {
        self.inner.jobs.values()
    }

    /// One configured job (`Job`).
    #[must_use]
    pub fn job(&self, name: &str) -> Option<&JobDefinition> {
        self.inner.jobs.get(name)
    }

    /// Marks every run left `running` by a controller that stopped as failed (`RecoverOrphans`);
    /// called once at startup, before the scheduler starts.
    ///
    /// # Errors
    ///
    /// The update's failure.
    pub async fn recover_orphans(&self) -> Result<(), OpsRunError> {
        // A digest refresh the crash cut short may be resumed over what it left (maintenance.md
        // §10.14); the rest only fail. One transaction, so no crashed run ends failed without
        // being made resumable.
        let mut tx = self.inner.db.begin().await?;
        let running = ops_recovery::list_running(&mut *tx).await?;
        ops_history::mark_orphaned_ops_runs(&mut *tx, self.inner.clock.now()).await?;
        for run_id in running {
            ops_recovery::mark_eligible(&mut *tx, &run_id).await?;
        }
        tx.commit().await?;
        Ok(())
    }

    /// Runs `job_name` once and waits for it (`Run`).
    ///
    /// # Errors
    ///
    /// [`RunError`]: an unknown job, a lock conflict (recorded as a skipped run), an engine this
    /// build lacks, or a run whose bookkeeping failed.
    pub async fn run(&self, job_name: &str, options: RunOptions) -> Result<RunReport, RunError> {
        let (job, run_id, started, guard) = match self.begin(job_name, &options).await? {
            Begun::Running(begun) => begun,
            Begun::Skipped(report) => return Err(RunError::Locked(Box::new(report))),
        };
        let report = self
            .run_targets(&ActiveRun {
                run_id: &run_id,
                job: &job,
                options: &options,
                started,
                dry_run: effective_dry_run(&job, &options),
                plan: None,
            })
            .await;
        drop(guard);
        report
    }

    /// Starts `job_name` and returns its `running` report at once, finishing it in the background
    /// (`RunAsync`). The run outlives the request that asked for it; `options.persist` must be
    /// set, or nobody could observe it.
    ///
    /// # Errors
    ///
    /// As [`Runner::run`], up to the run's start.
    pub async fn run_async(
        &self,
        job_name: &str,
        options: RunOptions,
    ) -> Result<RunReport, RunError> {
        // The tracker slot comes before the draining check: a shutdown that begins after it waits
        // for this run, and one that began before it is seen by the check.
        let slot = self.inner.drain.tasks.token();
        let (job, run_id, started, guard) = match self.begin(job_name, &options).await? {
            Begun::Running(begun) => begun,
            Begun::Skipped(report) => return Err(RunError::Locked(Box::new(report))),
        };
        let dry_run = effective_dry_run(&job, &options);
        let report = running_report(&run_id, &job, &options, started, dry_run);
        let runner = self.clone();
        // On the runner's own tracker, so the shutdown waits for it as it does a scheduled run.
        self.inner.drain.tasks.spawn(async move {
            let _slot = slot;
            let _guard = guard;
            let outcome = runner
                .run_targets(&ActiveRun {
                    run_id: &run_id,
                    job: &job,
                    options: &options,
                    started,
                    dry_run,
                    plan: None,
                })
                .await;
            if let Err(error) = outcome {
                tracing::error!(job = job.name, run_id = %run_id, err = %error, "async maintenance job run failed");
            }
        });
        Ok(report)
    }

    /// Looks the job up, takes its lock and records its start; a lock conflict is recorded here.
    async fn begin(&self, job_name: &str, options: &RunOptions) -> Result<Begun, RunError> {
        let Some(job) = self.inner.jobs.get(job_name).cloned() else {
            return Err(RunError::UnknownJob(job_name.to_owned()));
        };
        let dry_run = effective_dry_run(&job, options);
        self.begin_job(job, options, dry_run).await
    }

    /// Takes `job`'s lock and records its start, `dry_run` as it will run.
    async fn begin_job(
        &self,
        job: JobDefinition,
        options: &RunOptions,
        dry_run: bool,
    ) -> Result<Begun, RunError> {
        if self.is_draining() {
            return Err(RunError::ShuttingDown);
        }
        let run_id = uuid::Uuid::new_v4().to_string();
        let started = self.inner.clock.now();
        let holder = HolderInfo {
            run_id: run_id.clone(),
            job_name: job.name.to_owned(),
            trigger: options.trigger.as_str().to_owned(),
            since: started,
        };
        let guard = match self.inner.locks.try_acquire(job.job_type, holder) {
            Ok(guard) => guard,
            Err(holder) => {
                let report = self
                    .record_skipped_run(&run_id, &job, options, started, &holder)
                    .await;
                return Ok(Begun::Skipped(report));
            }
        };
        if options.persist {
            // Go's insert fails on a cancelled context.
            if options.cancel.is_cancelled() {
                return Err(RunError::Canceled(job.name.to_owned()));
            }
            ops_history::insert_ops_run(
                &self.inner.db,
                &NewOpsRun {
                    run_id: &run_id,
                    job_name: job.name,
                    job_type: job.job_type.as_str(),
                    trigger: options.trigger.as_str(),
                    actor: &options.actor,
                    status: STATUS_RUNNING,
                    dry_run,
                    started_at: started,
                },
            )
            .await
            .map_err(RunError::Insert)?;
        }
        self.publish(&Event::new(
            EventType::JobRunStarted,
            BTreeMap::from([
                ("jobName", job.name.to_owned()),
                ("jobType", job.job_type.as_str().to_owned()),
                ("runId", run_id.clone()),
                ("trigger", options.trigger.as_str().to_owned()),
            ]),
        ));
        Ok(Begun::Running((job, run_id, started, guard)))
    }

    /// Discovers and evaluates a job's targets, then records, audits and announces the outcome
    /// (`runTargets`). A scan ends with its release pass, the stale-check announcement and the
    /// unmatched-host warning, in that order, after its own bookkeeping, as Go's deferred calls do,
    /// cancelled or not.
    async fn run_targets(&self, run: &ActiveRun<'_>) -> Result<RunReport, RunError> {
        let _active = self.inner.drain.enter(run.run_id);
        let work = async {
            if run.job.job_type == JobType::Prune {
                let nodes = self.discover_prune_targets(run).await?;
                let (targets, summary) = self
                    .evaluate_prune_targets(run, nodes, run.overrides())
                    .await;
                Ok((targets, summary, Vec::new()))
            } else {
                self.evaluate_refresh_targets(run).await
            }
        };
        let report = if run.options.cancel.is_cancelled() {
            // Go's discovery query fails on a cancelled context, which ends the run in `failRun`.
            Err(self
                .fail_run(run, crate::dispatcher::StopReason::Canceled.to_string())
                .await)
        } else {
            match work.await {
                Ok((targets, summary, notes)) => {
                    self.complete_run(run, targets, summary, notes).await
                }
                Err(cause) => Err(self.fail_run(run, cause).await),
            }
        };
        // A cancelled run still announced its end above, as Go's does after its writes fail; the
        // row is left `running` for the next start's orphan recovery.
        let report = if run.options.cancel.is_cancelled() {
            Err(RunError::Canceled(run.job.name.to_owned()))
        } else {
            report
        };
        self.after_scan(run.job).await;
        report
    }

    /// A completed run's bookkeeping: its row, its audit event and its announcement.
    async fn complete_run(
        &self,
        run: &ActiveRun<'_>,
        targets: Vec<super::report::TargetResult>,
        summary: RunSummary,
        notes: Vec<String>,
    ) -> Result<RunReport, RunError> {
        // Cut short by the shutdown: a target it kept from being sent, left without an answer, or
        // whose rollout it stopped waiting for. Read from where the shutdown decided each target,
        // never from the line's result: an ambiguous dispatch whose rollout then ended is over.
        let cut = targets.iter().any(|line| line.cut.is_some());
        let status = if cut && self.is_draining() {
            super::report::STATUS_INTERRUPTED
        } else {
            super::report::run_status(&summary)
        };
        let ended = self.inner.clock.now();
        let mut finish_error = None;
        // Go's row and audit writes fail on a cancelled context; its announcement below does not.
        let cancelled = run.options.cancel.is_cancelled();
        // A first run the shutdown cut short may be resumed over what it left (maintenance.md
        // §10.14); a resumed one is reopened from its root instead.
        let resumable = status == super::report::STATUS_INTERRUPTED
            && run.plan.is_none()
            && Self::tracks_workset(run);
        if run.options.persist && !cancelled {
            let finished = if resumable {
                self.finish_resumable(run.run_id, ended, &summary, &notes, &targets)
                    .await
            } else {
                self.finish_run(run.run_id, status, ended, &summary, &notes, Some(&targets))
                    .await
            };
            if let Err(error) = finished {
                tracing::error!(run_id = run.run_id, err = %error, "finish ops run");
                finish_error = Some(error.to_string());
            }
        }
        if !cancelled {
            self.record_run_audit(run, ended, status, &summary, &targets)
                .await;
            if run.overrides() {
                self.record_protect_override_audit(run, ended).await;
            }
        }
        let report = RunReport {
            run_id: run.run_id.to_owned(),
            job_name: run.job.name.to_owned(),
            job_type: run.job.job_type,
            trigger: run.options.trigger,
            actor: run.options.actor.clone(),
            status,
            dry_run: run.dry_run,
            started: GoTime::utc(run.started),
            ended: GoTime::utc(ended),
            summary,
            targets,
            notes,
            skip_reason: String::new(),
            prune_policy: (run.job.job_type == JobType::Prune)
                .then(|| PrunePolicySummary::new(&run.job.prune_policy)),
            notify: run.job.notify.clone(),
        };
        self.publish(&Event::new(EventType::JobRunCompleted, report.clone()));
        match finish_error {
            Some(cause) => Err(RunError::NotPersisted {
                job_name: run.job.name.to_owned(),
                cause,
                report: Box::new(report),
            }),
            None => Ok(report),
        }
    }

    /// The release pass and the stale-check announcement a scan run ends with, then the
    /// unmatched-host warning every scan attempt ends with. Each runs to its end whoever asked
    /// for the run: none of them is the caller's work.
    async fn after_scan(&self, job: &JobDefinition) {
        if job.job_type != JobType::Scan {
            return;
        }
        if let Some(checker) = &self.inner.release_checker {
            match checker.check_releases().await {
                Ok(summary) => tracing::info!(
                    job = job.name,
                    checked = summary.checked,
                    majorAvailable = summary.major_available,
                    "release check complete"
                ),
                Err(error) => {
                    tracing::warn!(job = job.name, err = %error, "release check for scan run failed");
                }
            }
        }
        publish_stale_image_checks(
            &self.inner.db,
            self.inner.bus.as_ref(),
            job.stale_after,
            self.inner.clock.now(),
        )
        .await;
        self.warn_unmatched(job).await;
    }

    /// The unmatched-registry-host warning (images.md §9.10.1), after a scan attempt's own
    /// bookkeeping, a lock-refused one included.
    async fn warn_unmatched(&self, job: &JobDefinition) {
        if job.job_type == JobType::Scan {
            warn_unmatched_registry_hosts(&self.inner.db, &self.inner.registry_hosts).await;
        }
    }

    fn publish(&self, event: &Event) {
        if let Some(bus) = &self.inner.bus {
            bus.publish(event);
        }
    }
}

enum Begun {
    Running((JobDefinition, String, Timestamp, super::lock::LockGuard)),
    Skipped(RunReport),
}

/// Whether a run changes nothing: asked to, configured to, or a scan.
fn effective_dry_run(job: &JobDefinition, options: &RunOptions) -> bool {
    options.dry_run || job.dry_run || job.job_type == JobType::Scan
}

/// A run's report the moment it starts, before any target (`RunAsync`'s answer).
fn running_report(
    run_id: &str,
    job: &JobDefinition,
    options: &RunOptions,
    started: Timestamp,
    dry_run: bool,
) -> RunReport {
    RunReport {
        run_id: run_id.to_owned(),
        job_name: job.name.to_owned(),
        job_type: job.job_type,
        trigger: options.trigger,
        actor: options.actor.clone(),
        status: STATUS_RUNNING,
        dry_run,
        started: GoTime::utc(started),
        ended: GoTime::default(),
        summary: RunSummary::default(),
        targets: Vec::new(),
        notes: Vec::new(),
        skip_reason: String::new(),
        prune_policy: None,
        notify: job.notify.clone(),
    }
}
