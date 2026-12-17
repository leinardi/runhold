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

//! Resuming an interrupted digest refresh (maintenance.md §10.14). At startup, once the held
//! intents are reconciled, each run left eligible is claimed and continued by a resumed run over
//! the workset it recorded: only its pending targets, in order and Runhold last, each checked
//! again against what the run planned, and an agent gate the restart left open finished from its
//! recorded baseline. A resumed run that a restart cuts short is reopened, at most
//! [`MAX_ATTEMPTS`] times in all, and a run whose window has passed is closed.

use std::collections::HashMap;
use std::time::Duration;

use service_kit::tokio_util::sync::CancellationToken;

use super::self_refresh::Baseline;
use super::{ActiveRun, RunOptions, Runner};
use crate::audit::TargetType;
use crate::audit::Trigger;
use crate::db::repo::ops_recovery::{self, NewResumedRun, Recoverable};
use crate::db::repo::ops_workset::{self, Target};
use crate::db::repo::services::Service;
use crate::dispatcher::Caller;
use crate::maintenance::lock::{HolderInfo, LockGuard};
use crate::maintenance::model::JobType;
use crate::maintenance::model::TargetRef;
use crate::maintenance::report::{
    RESULT_SKIPPED, RunReport, RunSummary, STATUS_FAILED, STATUS_INTERRUPTED, TargetResult,
};

#[cfg(test)]
mod tests;

/// A resumed run's workset, by service ID.
pub(super) type Plan = HashMap<String, Target>;

/// How many resumed runs one interrupted run may start or reopen.
pub(super) const MAX_ATTEMPTS: i64 = 3;

/// The first pause while the job's lock is held or the inventory is not ready; it doubles up to
/// [`MAX_RETRY`], and the run's window bounds the whole wait.
const FIRST_RETRY: Duration = Duration::from_secs(5);
/// The longest pause between two attempts.
const MAX_RETRY: Duration = Duration::from_secs(60);

/// The detail of a pending target the resumed run found gone.
pub(super) const GONE: &str = "skipped: no longer exists";
/// The detail of a pending target the job no longer selects.
pub(super) const NOT_SELECTED: &str = "skipped: no longer selected";
/// The detail of a target already at the digest the run planned.
pub(super) const ALREADY_PLANNED: &str = "skipped: already at the planned digest";
/// The detail of a target redeployed since the run.
pub(super) const CHANGED: &str = "skipped: changed since the run";
/// The detail of a target whose tag now resolves to another digest than the run planned.
pub(super) const TAG_MOVED: &str = "skipped: tag moved since the run";

/// How an agent service's gate stands in a resumed run.
#[derive(Debug, Clone)]
pub(super) enum ResumedGate {
    /// It passed before the restart.
    Passed,
    /// It cannot pass: the controller's refresh is blocked, for this reason.
    Failed(String),
    /// Its refresh landed before the restart and its gate was still waiting: finish it from the
    /// recorded baseline.
    Waiting {
        /// The baseline recorded before its refresh, with a fresh readiness count.
        baseline: Baseline,
        /// The digest its refresh asked for.
        requested: String,
    },
}

/// Why a recovery did not start a resumed run now.
enum Wait {
    /// It may still: the lock or the inventory is not ready yet.
    Retry,
    /// It never will: the run is closed.
    Closed,
    /// Not on this start: its job is a dry run, and the run stays resumable.
    Deferred,
}

impl Runner {
    /// Starts the recovery on the runner's own tracker, so the shutdown waits for a resumed run
    /// as it does a scheduled one: once `reconciled` ends, the held intents are settled and the
    /// workset's progress with them.
    pub fn start_resume(&self, reconciled: tokio::task::JoinHandle<()>, stop: CancellationToken) {
        let runner = self.clone();
        self.inner.drain.tasks.spawn(async move {
            tokio::select! {
                _ = reconciled => {}
                () = stop.cancelled() => return,
            }
            runner.resume_interrupted(&stop).await;
        });
    }

    /// Resumes, reopens or closes every digest refresh a stopped controller left to recover.
    /// Called once at startup, after the held intents are reconciled; `stop` ends the wait for
    /// a lock or an inventory, leaving the rest to the next start.
    pub async fn resume_interrupted(&self, stop: &CancellationToken) {
        let recoverable = match ops_recovery::list_recoverable(&self.inner.db).await {
            Ok(recoverable) => recoverable,
            Err(error) => {
                tracing::error!(err = %error, "list the runs to resume");
                return;
            }
        };
        for root in recoverable {
            if stop.is_cancelled() || self.is_draining() {
                return;
            }
            self.recover(&root, stop).await;
        }
    }

    /// One run's recovery: closed when its window passed or its attempts ran out, else resumed
    /// once the job's lock and a ready inventory allow it.
    async fn recover(&self, root: &Recoverable, stop: &CancellationToken) {
        let Some(job) = self
            .inner
            .jobs
            .get(root.job_name.as_str())
            .filter(|job| job.job_type == JobType::DigestRefresh)
            .cloned()
        else {
            self.close(
                root,
                ops_recovery::RECOVERY_EXPIRED,
                "its job is no longer configured",
            )
            .await;
            return;
        };
        let mut pause = FIRST_RETRY;
        let guard = loop {
            match self.admit(root, &job).await {
                Ok(guard) => break guard,
                Err(Wait::Closed | Wait::Deferred) => return,
                Err(Wait::Retry) => {}
            }
            tokio::select! {
                () = stop.cancelled() => return,
                () = self.admission().cancelled() => return,
                () = tokio::time::sleep(pause) => {}
            }
            pause = (pause * 2).min(MAX_RETRY);
        };
        let run_id = uuid::Uuid::new_v4().to_string();
        let started = self.inner.clock.now();
        let child = if root.recovery == ops_recovery::RECOVERY_ELIGIBLE {
            let new = NewResumedRun {
                run_id: &run_id,
                root: &root.run_id,
                started_at: started,
            };
            match ops_recovery::claim(&self.inner.db, new).await {
                Ok(true) => Some(run_id),
                Ok(false) => None,
                Err(error) => {
                    tracing::error!(run_id = root.run_id, err = %error, "claim a run to resume");
                    None
                }
            }
        } else {
            ops_recovery::reopen(&self.inner.db, &root.run_id)
                .await
                .unwrap_or_else(|error| {
                    tracing::error!(run_id = root.run_id, err = %error, "reopen a resumed run");
                    None
                })
        };
        let Some(child) = child else {
            return;
        };
        // Boxed: a whole run is too large a future to keep inline in the recovery's.
        let report = Box::pin(self.run_resumed(root, &job, &child, stop)).await;
        drop(guard);
        match report {
            Ok(report) if report.status == STATUS_INTERRUPTED => {
                tracing::info!(
                    run_id = child,
                    "resumed run interrupted; the next start reopens it"
                );
            }
            Ok(_) => {
                self.finish_recovery(root, ops_recovery::RECOVERY_DONE)
                    .await;
            }
            // A stop leaves the child running and the root claimed: the next start reopens it.
            Err(super::RunError::Canceled(_)) => {
                tracing::info!(
                    run_id = child,
                    "resumed run stopped; the next start reopens it"
                );
            }
            Err(error) => {
                tracing::error!(run_id = child, err = %error, "resumed run failed");
                self.finish_recovery(root, ops_recovery::RECOVERY_DONE)
                    .await;
            }
        }
    }

    /// Whether `root` may be resumed now: within its window and its attempts, with the job's
    /// lock free and a ready inventory to judge its targets by.
    async fn admit(
        &self,
        root: &Recoverable,
        job: &crate::maintenance::jobs::JobDefinition,
    ) -> Result<LockGuard, Wait> {
        let now = self.inner.clock.now();
        let window = jiff::SignedDuration::try_from(job.resume_window).unwrap_or_default();
        if window.is_zero() || now >= root.started_at.saturating_add(window).unwrap_or(now) {
            self.close(
                root,
                ops_recovery::RECOVERY_EXPIRED,
                "its resume window ended",
            )
            .await;
            return Err(Wait::Closed);
        }
        if root.attempts >= MAX_ATTEMPTS {
            self.close(
                root,
                ops_recovery::RECOVERY_EXHAUSTED,
                "it was resumed as often as it may be",
            )
            .await;
            return Err(Wait::Closed);
        }
        // A dry-run job changes nothing, and a resumed run exists only to change what its run
        // left: the run stays resumable, for a later start within its window.
        if job.dry_run {
            tracing::info!(
                run_id = root.run_id,
                "not resuming a run while its job is a dry run"
            );
            return Err(Wait::Deferred);
        }
        let ready = self
            .inner
            .readiness
            .as_ref()
            .is_some_and(|readiness| readiness.current_mark().is_some());
        if !ready {
            return Err(Wait::Retry);
        }
        let holder = HolderInfo {
            run_id: root.run_id.clone(),
            job_name: job.name.to_owned(),
            trigger: root.trigger.clone(),
            since: now,
        };
        self.inner
            .locks
            .try_acquire(job.job_type, holder)
            .map_err(|_| Wait::Retry)
    }

    /// Closes `root`'s recovery as `recovery`, and fails a resumed run a restart left open,
    /// with `reason` in its report.
    async fn close(&self, root: &Recoverable, recovery: &str, reason: &str) {
        tracing::info!(
            run_id = root.run_id,
            recovery,
            reason,
            "interrupted run not resumed"
        );
        match ops_recovery::open_child(&self.inner.db, &root.run_id).await {
            Ok(Some(child)) => {
                let note = format!("not resumed: {reason}");
                let finished = self
                    .finish_run(
                        &child,
                        STATUS_FAILED,
                        self.inner.clock.now(),
                        &RunSummary::default(),
                        &[note],
                        None,
                    )
                    .await;
                if let Err(error) = finished {
                    tracing::warn!(run_id = child, err = %error, "close a resumed run");
                }
            }
            Ok(None) => {}
            Err(error) => tracing::warn!(run_id = root.run_id, err = %error, "find a resumed run"),
        }
        self.finish_recovery(root, recovery).await;
    }

    async fn finish_recovery(&self, root: &Recoverable, recovery: &str) {
        if let Err(error) = ops_recovery::finish(&self.inner.db, &root.run_id, recovery).await {
            tracing::warn!(run_id = root.run_id, err = %error, "record a recovery's end");
        }
    }

    /// The resumed run `child` of `root`, over `root`'s workset, as `root`'s actor.
    async fn run_resumed(
        &self,
        root: &Recoverable,
        job: &crate::maintenance::jobs::JobDefinition,
        child: &str,
        stop: &CancellationToken,
    ) -> Result<RunReport, super::RunError> {
        let workset = ops_workset::list_workset(&self.inner.db, &root.run_id)
            .await
            .map_err(super::RunError::Insert)?;
        let plan: Plan = workset
            .into_iter()
            .map(|target| (target.target_id.clone(), target))
            .collect();
        let trigger = root.trigger.parse().unwrap_or(Trigger::Schedule);
        let options = RunOptions {
            trigger,
            actor: root.actor.clone(),
            dry_run: false,
            persist: true,
            override_protect: false,
            caller: Caller {
                actor: root.actor.clone(),
                trigger,
                run_id: child.to_owned(),
            },
            cancel: stop.child_token(),
        };
        tracing::info!(
            run_id = child,
            resumed_from = root.run_id,
            "resuming an interrupted run"
        );
        self.run_targets(&ActiveRun {
            run_id: child,
            job,
            options: &options,
            started: self.inner.clock.now(),
            dry_run: false,
            plan: Some(&plan),
        })
        .await
    }

    /// The lines of a resumed run's pending targets it will not refresh: gone since, or no longer
    /// selected by the job. Recorded, so the next attempt does not ask again.
    pub(super) async fn passed_over(
        &self,
        run: &ActiveRun<'_>,
        pending: &[&Target],
        present: &[String],
        selected: &[Service],
    ) -> Vec<TargetResult> {
        let mut lines = Vec::new();
        for target in pending {
            if selected
                .iter()
                .any(|service| service.service_id == target.target_id)
            {
                continue;
            }
            let gone = !present.contains(&target.target_id);
            let reference = TargetRef {
                target_type: TargetType::Service,
                id: target.target_id.clone(),
                name: target.target_name.clone(),
            };
            let mut line = TargetResult::new(&reference, &target.planned_ref);
            target.planned_old_digest.clone_into(&mut line.old_digest);
            RESULT_SKIPPED.clone_into(&mut line.result);
            (if gone { GONE } else { NOT_SELECTED }).clone_into(&mut line.detail);
            self.record_line(run, &line).await;
            lines.push(line);
        }
        lines
    }

    /// The gates of the agent services a resumed run's root already refreshed or judged.
    pub(super) fn resumed_gates(&self, plan: &Plan) -> HashMap<String, ResumedGate> {
        let mark = self
            .inner
            .readiness
            .as_ref()
            .map_or(0, |readiness| readiness.mark_baseline());
        plan.values()
            .filter_map(|target| {
                resumed_gate(target, mark).map(|gate| (target.target_id.clone(), gate))
            })
            .collect()
    }
}

/// How `target`'s gate stands; `None` for a target with none, or one still to dispatch, whose
/// gate the resumed run judges afresh.
fn resumed_gate(target: &Target, mark: u64) -> Option<ResumedGate> {
    // Never sent: whatever a gate says of it describes no refresh, and the resumed run sends it.
    // And a target with no gate recorded at all is no agent dependency: an application's.
    if target.state == ops_workset::STATE_PENDING
        || (target.gate_state == ops_workset::GATE_NONE && target.gate_baseline.is_none())
    {
        return None;
    }
    match target.gate_state.as_str() {
        ops_workset::GATE_PASSED => return Some(ResumedGate::Passed),
        ops_workset::GATE_FAILED => {
            return Some(ResumedGate::Failed(
                "its gate failed before the restart".to_owned(),
            ));
        }
        _ => {}
    }
    match target.state.as_str() {
        ops_workset::STATE_DISPATCHED => Some(ResumedGate::Failed(
            "its refresh before the restart is still unresolved".to_owned(),
        )),
        ops_workset::STATE_DONE if target.result.as_deref() != Some("success") => {
            Some(ResumedGate::Failed(format!(
                "its refresh before the restart did not succeed ({})",
                target.result.as_deref().unwrap_or("unknown")
            )))
        }
        ops_workset::STATE_DONE => {
            let baseline = target
                .gate_baseline
                .as_deref()
                .and_then(|baseline| serde_json::from_str::<Baseline>(baseline).ok());
            match (baseline, &target.planned_new_digest) {
                (Some(mut baseline), Some(requested)) => {
                    baseline.mark = mark;
                    Some(ResumedGate::Waiting {
                        baseline,
                        requested: requested.clone(),
                    })
                }
                _ => Some(ResumedGate::Failed(
                    "its gate baseline before the restart was not recorded".to_owned(),
                )),
            }
        }
        _ => None,
    }
}

/// The services a resumed run still has to decide: those its workset holds pending, and the
/// pending targets themselves, so the run can say which of them it no longer finds.
pub(super) fn pending_services(
    plan: &Plan,
    services: Vec<Service>,
) -> (Vec<Service>, Vec<&Target>) {
    let mut pending: Vec<&Target> = plan
        .values()
        .filter(|target| target.state == ops_workset::STATE_PENDING)
        .collect();
    pending.sort_by_key(|target| target.ordinal);
    let services = services
        .into_iter()
        .filter(|service| {
            pending
                .iter()
                .any(|target| target.target_id == service.service_id)
        })
        .collect();
    (services, pending)
}

/// Checks a resumed run's pending `service` against what its run planned: the line's detail
/// when it must not be refreshed, `None` when it may.
pub(super) fn revalidate(planned: &Target, service: &Service) -> Option<&'static str> {
    let reference = runhold_protocol::image::base_ref_of(service.spec_ref());
    let digest = service.image_digest.as_deref().unwrap_or_default();
    if reference != planned.planned_ref {
        return Some(CHANGED);
    }
    if digest == planned.planned_old_digest {
        return None;
    }
    if planned.planned_new_digest.as_deref() == Some(digest) {
        return Some(ALREADY_PLANNED);
    }
    Some(CHANGED)
}
