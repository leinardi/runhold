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
//! This build runs the image scan and a digest refresh's Swarm dry run. A run that would dispatch
//! (a digest refresh that applies, a Compose refresh, a prune) needs M5 phase 10's engines and is
//! refused before it takes the lock, with [`RunError::Unported`]; the API answers it 501.

mod bookkeeping;
mod evaluate;
#[cfg(test)]
mod tests;

use std::collections::BTreeMap;
use std::sync::Arc;

use clock::Clock;
use jiff::Timestamp;
use runhold_protocol::go_json::GoTime;
use sqlx::SqlitePool;

pub(crate) use self::evaluate::evaluation_line;
use super::jobs::JobDefinition;
use super::lock::{HolderInfo, LockManager};
use super::model::JobType;
use super::refresh::{Checker, ReleaseChecker};
use super::report::{PrunePolicySummary, RunReport, RunSummary, STATUS_RUNNING};
use crate::audit::{Auditor, Trigger};
use crate::db::repo::ops_history::{self, NewOpsRun, OpsRunError};
use crate::eventbus::{Bus, Event, EventType};
use crate::image::check::{publish_stale_image_checks, warn_unmatched_registry_hosts};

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
}

/// Why a run did not complete (`Run`'s error).
#[derive(Debug, thiserror::Error)]
pub enum RunError {
    /// No job of that name is configured (`ErrUnknownJob`).
    #[error("unknown maintenance job: {}", runhold_protocol::go_text::quote(.0))]
    UnknownJob(String),
    /// A conflicting run holds the lock (`ErrJobLocked`); the refused run was recorded.
    #[error("maintenance job is locked by another run")]
    Locked(Box<RunReport>),
    /// The run needs an engine this build does not have yet (M5 phase 10).
    #[error("running the {job_type} job {} is not implemented yet", runhold_protocol::go_text::quote(.job_name))]
    Unported {
        /// The job.
        job_name: String,
        /// Its type's text.
        job_type: &'static str,
    },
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
    checker: Arc<dyn Checker>,
    auditor: Auditor,
    bus: Option<Bus>,
    locks: LockManager,
    clock: Arc<dyn Clock>,
    jobs: BTreeMap<&'static str, JobDefinition>,
    registry_hosts: Vec<String>,
    release_checker: Option<Arc<dyn ReleaseChecker>>,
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
    /// What evaluates an image.
    pub checker: Arc<dyn Checker>,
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
}

/// Who a run acts as (`runIdentity`).
#[derive(Debug, Clone, Copy)]
struct ActiveRun<'run> {
    run_id: &'run str,
    job: &'run JobDefinition,
    options: &'run RunOptions,
    started: Timestamp,
    dry_run: bool,
}

impl Runner {
    /// A runner over `parts`.
    #[must_use]
    pub fn new(parts: RunnerParts) -> Self {
        let jobs = parts.jobs.into_iter().map(|job| (job.name, job)).collect();
        Self {
            inner: Arc::new(Inner {
                db: parts.db,
                checker: parts.checker,
                auditor: parts.auditor,
                bus: parts.bus,
                locks: parts.locks,
                clock: parts.clock,
                jobs,
                registry_hosts: parts.registry_hosts,
                release_checker: parts.release_checker,
            }),
        }
    }

    /// The database, for the target resolution beside the runner.
    pub(super) fn db(&self) -> &SqlitePool {
        &self.inner.db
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
        ops_history::mark_orphaned_ops_runs(&self.inner.db, self.inner.clock.now()).await?;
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
        let (job, run_id, started, guard) = match self.begin(job_name, &options).await? {
            Begun::Running(begun) => begun,
            Begun::Skipped(report) => return Err(RunError::Locked(Box::new(report))),
        };
        let dry_run = effective_dry_run(&job, &options);
        let report = RunReport {
            run_id: run_id.clone(),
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
            skip_reason: String::new(),
            prune_policy: None,
            notify: job.notify.clone(),
        };
        let runner = self.clone();
        tokio::spawn(async move {
            let _guard = guard;
            let outcome = runner
                .run_targets(&ActiveRun {
                    run_id: &run_id,
                    job: &job,
                    options: &options,
                    started,
                    dry_run,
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
        refuse_unported(&job, options)?;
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
            ops_history::insert_ops_run(
                &self.inner.db,
                &NewOpsRun {
                    run_id: &run_id,
                    job_name: job.name,
                    job_type: job.job_type.as_str(),
                    trigger: options.trigger.as_str(),
                    actor: &options.actor,
                    status: STATUS_RUNNING,
                    dry_run: effective_dry_run(&job, options),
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
    /// unmatched-host warning, in that order, after its own bookkeeping, as Go's deferred calls do.
    async fn run_targets(&self, run: &ActiveRun<'_>) -> Result<RunReport, RunError> {
        let outcome = self.evaluate_refresh_targets(run).await;
        let report = match outcome {
            Ok((targets, summary)) => self.complete_run(run, targets, summary).await,
            Err(cause) => Err(self.fail_run(run, cause).await),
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
    ) -> Result<RunReport, RunError> {
        let status = super::report::run_status(&summary);
        let ended = self.inner.clock.now();
        let mut finish_error = None;
        if run.options.persist
            && let Err(error) = self
                .finish_run(run.run_id, status, ended, &summary, Some(&targets))
                .await
        {
            tracing::error!(run_id = run.run_id, err = %error, "finish ops run");
            finish_error = Some(error.to_string());
        }
        self.record_run_audit(run, ended, status, &summary).await;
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

/// Refuses a run this build cannot carry out: one that would dispatch a digest refresh, a
/// Compose refresh or a prune, whose engines are M5 phase 10's.
fn refuse_unported(job: &JobDefinition, options: &RunOptions) -> Result<(), RunError> {
    let dispatches = match job.job_type {
        JobType::Scan => false,
        JobType::Prune => true,
        JobType::DigestRefresh => {
            !effective_dry_run(job, options) || job.targets.compose_containers.enabled
        }
    };
    if dispatches {
        return Err(RunError::Unported {
            job_name: job.name.to_owned(),
            job_type: job.job_type.as_str(),
        });
    }
    Ok(())
}
