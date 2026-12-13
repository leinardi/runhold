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

//! A run's bookkeeping (`bookkeeping.go` and `runner_audit.go`): its `ops_history` row, its
//! audit event and its announcement, for a run that completed, failed or was refused.

use crate::maintenance::report::StoredSummary;
use jiff::Timestamp;
use runhold_protocol::go_json::{self, GoTime};

use super::{ActiveRun, Runner};
use crate::audit::{
    AuditResult, ErrorCode, ErrorOutcome, Event as AuditEvent, Outcome, PruneOutcome,
    ReasonOutcome, ReasonPhase, ReasonSlug, RunOutcome, TargetType,
};
use crate::db::repo::ops_history::{self, FinishedOpsRun, NewOpsRun};
use crate::eventbus::{Event, EventType};
use crate::inventory::protect_override;
use crate::maintenance::jobs::JobDefinition;
use crate::maintenance::lock::HolderInfo;
use crate::maintenance::model::JobType;
use crate::maintenance::prune::prune_outcome_of;
use crate::maintenance::report::{
    RESULT_SKIPPED, RunReport, RunSummary, STATUS_FAILED, STATUS_INTERRUPTED, STATUS_PARTIAL,
    STATUS_SKIPPED, TargetResult,
};
use crate::maintenance::runner::{RunError, RunOptions, effective_dry_run};

const ACTION_JOB_RUN: &str = "job.run";
const ACTION_JOB_DRY_RUN: &str = "job.dry_run";
const ACTION_JOB_SKIP: &str = "job.skip";

impl Runner {
    /// A run that could not get past target discovery (`failRun`): its row is finished as failed,
    /// a failure is audited and `job.run_completed` announces it, so no row stays `running`.
    pub(super) async fn fail_run(&self, run: &ActiveRun<'_>, cause: String) -> RunError {
        let ended = self.inner.clock.now();
        // Go's row and audit writes fail on a cancelled context; its announcement does not.
        let cancelled = run.options.cancel.is_cancelled();
        if run.options.persist
            && !cancelled
            && let Err(error) = self
                .finish_run(
                    run.run_id,
                    STATUS_FAILED,
                    ended,
                    &RunSummary::default(),
                    &[],
                    None,
                )
                .await
        {
            tracing::error!(run_id = run.run_id, err = %error, "finish failed ops run");
        }
        let error_details = format!(
            "discover targets for job {}: {cause}",
            runhold_protocol::go_text::quote(run.job.name)
        );
        let mut event = job_event(run.run_id, run.job, run.options, run.started, ended);
        ACTION_JOB_RUN.clone_into(&mut event.action);
        event.result = AuditResult::Failure;
        event.error_details = error_details;
        // The run itself failed: nothing was evaluated, so there are no counts to report.
        event.outcome = Some(Outcome::Error(ErrorOutcome {
            code: ErrorCode::RunFailed,
            status: 0,
            reason: None,
        }));
        if !cancelled && let Err(error) = self.inner.auditor.record(&mut event).await {
            tracing::warn!(job = run.job.name, err = %error, "record job run failure audit");
        }
        let report = RunReport {
            run_id: run.run_id.to_owned(),
            job_name: run.job.name.to_owned(),
            job_type: run.job.job_type,
            trigger: run.options.trigger,
            actor: run.options.actor.clone(),
            status: STATUS_FAILED,
            dry_run: false,
            started: GoTime::utc(run.started),
            ended: GoTime::utc(ended),
            // Failed: 1 tells the notifier the run itself failed; it keys off the summary.
            summary: RunSummary {
                failed: 1,
                ..RunSummary::default()
            },
            targets: Vec::new(),
            notes: Vec::new(),
            skip_reason: String::new(),
            prune_policy: None,
            notify: run.job.notify.clone(),
        };
        self.publish(&Event::new(EventType::JobRunCompleted, report.clone()));
        RunError::Discovery {
            job_name: run.job.name.to_owned(),
            cause,
            report: Box::new(report),
        }
    }

    /// Finishes a run's row (`finishRun`). `None` targets are Go's nil slice, written `null`.
    pub(super) async fn finish_run(
        &self,
        run_id: &str,
        status: &str,
        ended: Timestamp,
        summary: &RunSummary,
        notes: &[String],
        targets: Option<&[TargetResult]>,
    ) -> Result<(), FinishError> {
        let (summary_json, detail_json) = finished_json(run_id, summary, notes, targets);
        ops_history::finish_ops_run(
            &self.inner.db,
            &FinishedOpsRun {
                run_id,
                status,
                ended_at: ended,
                summary_json: &summary_json,
                detail_json: &detail_json,
            },
        )
        .await
        .map_err(|source| FinishError {
            run_id: run_id.to_owned(),
            source,
        })
    }

    /// Finishes an interrupted run's row and makes it resumable in one transaction: a stop
    /// between the two would leave it `interrupted` with nothing to resume it.
    pub(super) async fn finish_resumable(
        &self,
        run_id: &str,
        ended: Timestamp,
        summary: &RunSummary,
        notes: &[String],
        targets: &[TargetResult],
    ) -> Result<(), FinishError> {
        let (summary_json, detail_json) = finished_json(run_id, summary, notes, Some(targets));
        let row = FinishedOpsRun {
            run_id,
            status: super::super::report::STATUS_INTERRUPTED,
            ended_at: ended,
            summary_json: &summary_json,
            detail_json: &detail_json,
        };
        let written = async {
            let mut tx = self.inner.db.begin().await?;
            ops_history::finish_ops_run(&mut *tx, &row).await?;
            crate::db::repo::ops_recovery::mark_eligible(&mut *tx, run_id).await?;
            tx.commit().await
        };
        written.await.map_err(|source| FinishError {
            run_id: run_id.to_owned(),
            source,
        })
    }

    /// A run a conflicting one refused (`recordSkippedRun`): recorded as skipped with the holder
    /// named, audited as `job.skip`, announced as `job.run_skipped`. A scan attempt still ends
    /// with the unmatched-host warning, but not with the stale announcement: staleness is about
    /// checks this attempt never touched, and a scan in flight may be resolving it.
    pub(super) async fn record_skipped_run(
        &self,
        run_id: &str,
        job: &JobDefinition,
        options: &RunOptions,
        started: Timestamp,
        holder: &HolderInfo,
    ) -> RunReport {
        let reason = format!(
            "skipped: a {} job run ({}, trigger={}) is already active",
            job.job_type.as_str(),
            holder.run_id,
            holder.trigger
        );
        let ended = self.inner.clock.now();
        let dry_run = effective_dry_run(job, options);
        if options.persist {
            self.persist_skipped_run(run_id, job, options, started, ended, dry_run, &reason)
                .await;
        }
        let mut event = job_event(run_id, job, options, started, ended);
        ACTION_JOB_SKIP.clone_into(&mut event.action);
        event.result = AuditResult::Success;
        // The slug is what the console phrases the row from; the sentence, which names the
        // holder, is free text and goes where free text belongs.
        event.error_details.clone_from(&reason);
        event.outcome = Some(Outcome::Reason(ReasonOutcome {
            phase: ReasonPhase::Blocked,
            reason: ReasonSlug::JobLocked,
            registry_host: String::new(),
        }));
        if let Err(error) = self.inner.auditor.record(&mut event).await {
            tracing::warn!(job = job.name, err = %error, "record job skip audit");
        }
        let report = RunReport {
            run_id: run_id.to_owned(),
            job_name: job.name.to_owned(),
            job_type: job.job_type,
            trigger: options.trigger,
            actor: options.actor.clone(),
            status: STATUS_SKIPPED,
            dry_run,
            started: GoTime::utc(started),
            ended: GoTime::utc(ended),
            summary: RunSummary::default(),
            targets: Vec::new(),
            notes: Vec::new(),
            skip_reason: reason,
            prune_policy: None,
            notify: job.notify.clone(),
        };
        self.publish(&Event::new(EventType::JobRunSkipped, report.clone()));
        self.warn_unmatched(job).await;
        report
    }

    #[expect(
        clippy::too_many_arguments,
        reason = "one row's columns; a struct would only rename them"
    )]
    async fn persist_skipped_run(
        &self,
        run_id: &str,
        job: &JobDefinition,
        options: &RunOptions,
        started: Timestamp,
        ended: Timestamp,
        dry_run: bool,
        reason: &str,
    ) {
        let inserted = ops_history::insert_ops_run(
            &self.inner.db,
            &NewOpsRun {
                run_id,
                job_name: job.name,
                job_type: job.job_type.as_str(),
                trigger: options.trigger.as_str(),
                actor: &options.actor,
                status: STATUS_SKIPPED,
                dry_run,
                started_at: started,
            },
        )
        .await;
        if let Err(error) = inserted {
            tracing::warn!(run_id, err = %error, "insert skipped ops run");
            return;
        }
        // A skipped run evaluates no target, so its reason has nowhere else to live in the row:
        // one synthetic line (data-model.md §10.11).
        let line = TargetResult {
            result: RESULT_SKIPPED.to_owned(),
            detail: reason.to_owned(),
            ..TargetResult::default()
        };
        if let Err(error) = self
            .finish_run(
                run_id,
                STATUS_SKIPPED,
                ended,
                &RunSummary::default(),
                &[],
                Some(&[line]),
            )
            .await
        {
            tracing::warn!(run_id, err = %error, "finish skipped ops run");
        }
    }

    /// A finished run's audit event (`recordRunAudit`): `job.dry_run` for a preview, the summary
    /// as its prior state (sinks export it verbatim) and the counts as its outcome.
    pub(super) async fn record_run_audit(
        &self,
        run: &ActiveRun<'_>,
        ended: Timestamp,
        status: &str,
        summary: &RunSummary,
        targets: &[TargetResult],
    ) {
        let mut event = job_event(run.run_id, run.job, run.options, run.started, ended);
        let action = if run.dry_run {
            ACTION_JOB_DRY_RUN
        } else {
            ACTION_JOB_RUN
        };
        action.clone_into(&mut event.action);
        event.result = match status {
            // Cut short by the shutdown: what it left undone needs looking at, as a failure does.
            STATUS_FAILED | STATUS_INTERRUPTED => AuditResult::Failure,
            STATUS_PARTIAL => AuditResult::Partial,
            _ => AuditResult::Success,
        };
        event.prev_state = go_json::to_string(summary).unwrap_or_else(|error| {
            tracing::warn!(job = run.job.name, err = %error, "marshal run summary for audit");
            String::new()
        });
        event.outcome = Some(run_outcome(run.job.job_type, summary, targets, run.dry_run));
        if let Err(error) = self.inner.auditor.record(&mut event).await {
            tracing::warn!(job = run.job.name, err = %error, "record job run audit");
        }
    }

    /// The `prune.protect_override` event a manual prune run that drops the protect label owes
    /// (`recordProtectOverrideAudit`, labels.md), beside its own run event.
    pub(super) async fn record_protect_override_audit(
        &self,
        run: &ActiveRun<'_>,
        ended: Timestamp,
    ) {
        let mut event = job_event(run.run_id, run.job, run.options, run.started, ended);
        protect_override::ACTION.clone_into(&mut event.action);
        event.result = AuditResult::Success;
        event.outcome = Some(Outcome::Reason(ReasonOutcome {
            phase: ReasonPhase::Cleared,
            reason: ReasonSlug::ProtectOverridden,
            registry_host: String::new(),
        }));
        if let Err(error) = self.inner.auditor.record(&mut event).await {
            tracing::warn!(job = run.job.name, err = %error, "record prune protect override audit");
        }
    }
}

/// A run's outcome phrase (`runOutcome`): a prune job's is a prune's, summed over its targets,
/// so it reads what was (or would be) reclaimed, as each node's own event does; any other job's,
/// and a prune run no target of which reported a prune, is what the run covered.
fn run_outcome(
    job_type: JobType,
    summary: &RunSummary,
    targets: &[TargetResult],
    dry_run: bool,
) -> Outcome {
    if job_type == JobType::Prune
        && let Some(pruned) = prune_run_outcome(targets, dry_run)
    {
        return pruned;
    }
    let count = |value: usize| i64::try_from(value).unwrap_or(i64::MAX);
    Outcome::Run(RunOutcome {
        dry_run,
        scanned: count(summary.scanned),
        updated: count(summary.updated),
        skipped: count(summary.skipped),
        failed: count(summary.failed),
    })
}

/// Each target's prune outcome summed (`pruneRunOutcome`); `None` when no target carried one.
/// The bytes saturate rather than wrap, as one target's are clamped.
fn prune_run_outcome(targets: &[TargetResult], dry_run: bool) -> Option<Outcome> {
    let mut total = PruneOutcome {
        dry_run,
        ..PruneOutcome::default()
    };
    let mut reported = false;
    for prune in targets.iter().filter_map(|target| target.prune.as_ref()) {
        reported = true;
        let arm = prune_outcome_of(prune, dry_run);
        total.removed = total.removed.wrapping_add(arm.removed);
        total.containers = total.containers.wrapping_add(arm.containers);
        total.networks = total.networks.wrapping_add(arm.networks);
        total.images = total.images.wrapping_add(arm.images);
        total.build_cache = total.build_cache.wrapping_add(arm.build_cache);
        total.volumes = total.volumes.wrapping_add(arm.volumes);
        total.protected_skipped = total.protected_skipped.wrapping_add(arm.protected_skipped);
        total.reclaimed_bytes = total.reclaimed_bytes.saturating_add(arm.reclaimed_bytes);
    }
    reported.then_some(Outcome::Prune(total))
}

/// The audit event about a job run, its action, result and outcome still to be set.
fn job_event(
    run_id: &str,
    job: &JobDefinition,
    options: &RunOptions,
    started: Timestamp,
    ended: Timestamp,
) -> AuditEvent {
    AuditEvent {
        operation_id: String::new(),
        // A preview is never saved, so its event names no run: a run ID there would point the
        // Activity log at a report that answers 404 (QA-164). A saved dry run (a scan, a job
        // configured dry_run) keeps its ID and its report link.
        run_id: if options.persist {
            run_id.to_owned()
        } else {
            String::new()
        },
        trigger: options.trigger,
        actor: options.actor.clone(),
        target_type: TargetType::Job,
        target_id: job.name.to_owned(),
        target_name: job.name.to_owned(),
        node_id: String::new(),
        action: String::new(),
        prev_state: String::new(),
        result: AuditResult::Success,
        error_details: String::new(),
        started_at: started,
        ended_at: Some(ended),
        outcome: None,
    }
}

/// A run's row could not be finished (`finish ops run %s: %w`).
#[derive(Debug, thiserror::Error)]
#[error("finish ops run {run_id}: {source}")]
pub(super) struct FinishError {
    run_id: String,
    source: sqlx::Error,
}

/// A finished run's summary and lines as their columns store them; a value that cannot be written
/// is logged and stored empty.
fn finished_json(
    run_id: &str,
    summary: &RunSummary,
    notes: &[String],
    targets: Option<&[TargetResult]>,
) -> (String, String) {
    let stored = StoredSummary {
        summary: *summary,
        notes: notes.to_vec(),
    };
    let summary_json = go_json::to_string(&stored).unwrap_or_else(|error| {
        tracing::warn!(run_id, err = %error, "marshal run summary");
        String::new()
    });
    let detail_json = go_json::to_string(&targets).unwrap_or_else(|error| {
        tracing::warn!(run_id, err = %error, "marshal run detail");
        String::new()
    });
    (summary_json, detail_json)
}
