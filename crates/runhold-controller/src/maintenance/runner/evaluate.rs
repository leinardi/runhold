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

//! Evaluating a run's targets (`runner.go`'s `evaluateRefreshTargets`, `evaluateTargets` and
//! `evaluateTarget`, `scan.go`'s `evaluateScanWorkloads` and `evaluateConcurrently`, and the
//! report-line sentences of `compose.go` and `outcome.go`).
//!
//! Every run this build carries out is a dry run (the runner refuses the others), so a line here
//! is a preview: a target is never applied, and no `refresh.skipped` row is written, as Go writes
//! none for a dry run.

use futures_util::StreamExt;
use futures_util::stream;
use tokio::time::Instant;

use super::{ActiveRun, Runner};
use crate::db::repo::action_lifecycle::get_action_quarantine;
use crate::db::repo::containers::{ListFilter, list_containers};
use crate::db::repo::services::{Service, list_services};
use crate::image::checkmodel::{
    STATE_AUTH_FAILED, STATE_CURRENT, STATE_FORBIDDEN, STATE_MANIFEST_MISMATCH, STATE_MONITOR,
    STATE_NO_CREDENTIAL, STATE_PINNED, STATE_SEMVER_PINNED,
};
use crate::maintenance::model::{EligibilityClass, JobType, TargetRef};
use crate::maintenance::refresh::{self, Evaluation};
use crate::maintenance::report::{
    RESULT_FAILED, RESULT_SKIPPED, RESULT_WOULD_REFRESH, RunSummary, TargetResult,
};
use crate::maintenance::scan::{scan_line, scan_workloads};
use crate::maintenance::targets::filter_digest_refresh_targets;

/// The concurrency of a job that configures none (`defaultConcurrency`).
const DEFAULT_CONCURRENCY: usize = 4;

impl Runner {
    /// Both halves of a digest-refresh or scan job, merged (`evaluateRefreshTargets`): the
    /// services the job selects, then, for a scan, every other workload.
    pub(super) async fn evaluate_refresh_targets(
        &self,
        run: &ActiveRun<'_>,
    ) -> Result<(Vec<TargetResult>, RunSummary), String> {
        let job = run.job;
        let mut results = Vec::new();
        let mut summary = RunSummary::default();
        if job.job_type != JobType::DigestRefresh || job.targets.swarm_services.enabled {
            let services = list_services(&self.inner.db)
                .await
                .map_err(|error| format!("list services: {error}"))?;
            let services = filter_digest_refresh_targets(services, job);
            (results, summary) = self.evaluate_targets(job.concurrency, services).await;
        }
        if job.job_type == JobType::Scan {
            let (more, more_summary) = self.evaluate_scan_workloads().await?;
            results.extend(more);
            summary.merge(more_summary);
        }
        Ok((results, summary))
    }

    /// The service half, at most `limit` at a time, sorted by service name (`evaluateTargets`).
    async fn evaluate_targets(
        &self,
        limit: usize,
        services: Vec<Service>,
    ) -> (Vec<TargetResult>, RunSummary) {
        let limit = if limit < 1 {
            DEFAULT_CONCURRENCY
        } else {
            limit
        };
        let mut results: Vec<TargetResult> = stream::iter(services)
            .map(|service| async move { self.evaluate_target(&service).await })
            .buffer_unordered(limit)
            .collect()
            .await;
        let mut summary = RunSummary::default();
        for line in &results {
            summary.add(&line.result);
        }
        results.sort_by(|first, second| first.service.cmp(&second.service));
        (results, summary)
    }

    /// One service's line (`evaluateTarget`). No node: a service's tasks run wherever Swarm put
    /// them, and its agent is the manager that reported it.
    async fn evaluate_target(&self, service: &Service) -> TargetResult {
        let start = Instant::now();
        let mut line = TargetResult::new(&TargetRef::service(service), &service.image_ref);
        line.old_digest = service.image_digest.clone().unwrap_or_default();
        if service.agent_id.is_none() {
            RESULT_SKIPPED.clone_into(&mut line.result);
            "agent offline".clone_into(&mut line.detail);
        } else if let Some(reason) = self.quarantine_reason("service", &service.service_id).await {
            // Its last mutation may still be running on the node; the report says why it was
            // passed over.
            RESULT_SKIPPED.clone_into(&mut line.result);
            line.detail = quarantine_skip_detail(&reason);
        } else {
            match refresh::evaluate(self.inner.checker.as_ref(), service, false).await {
                Ok(evaluation) => evaluation_line(&evaluation, &mut line),
                Err(error) => {
                    RESULT_FAILED.clone_into(&mut line.result);
                    line.detail = error.to_string();
                }
            }
        }
        line.duration_ms = elapsed_ms(start);
        line
    }

    /// Whether a target is quarantined, and why (`quarantineReason`). A failed lookup is not a
    /// block: the dispatch fails closed on its own, and a database hiccup must not silently skip
    /// a maintenance window.
    async fn quarantine_reason(&self, target_type: &str, target_id: &str) -> Option<String> {
        match get_action_quarantine(&self.inner.db, target_type, target_id).await {
            Ok(quarantine) => quarantine.map(|quarantine| quarantine.reason),
            Err(error) => {
                tracing::warn!(target_type, target_id, err = %error, "check action quarantine");
                None
            }
        }
    }

    /// The workloads the service half does not reach, checked as one sweep
    /// (`evaluateScanWorkloads`); a checked line carries the sweep's duration.
    async fn evaluate_scan_workloads(&self) -> Result<(Vec<TargetResult>, RunSummary), String> {
        let containers = list_containers(&self.inner.db, ListFilter::All)
            .await
            .map_err(|error| format!("list containers: {error}"))?;
        let workloads = scan_workloads(&containers);
        let checked: Vec<usize> = (0..workloads.len())
            .filter(|&index| workloads[index].skip.is_empty())
            .collect();
        let targets: Vec<_> = checked
            .iter()
            .map(|&index| workloads[index].check.clone())
            .collect();
        let start = Instant::now();
        let evaluations = refresh::evaluate_images(self.inner.checker.as_ref(), &targets).await;
        let elapsed = elapsed_ms(start);
        let mut evaluation_of = vec![None; workloads.len()];
        for (index, evaluation) in checked.into_iter().zip(&evaluations) {
            evaluation_of[index] = Some(evaluation);
        }
        let mut summary = RunSummary::default();
        let mut results: Vec<TargetResult> = workloads
            .iter()
            .zip(evaluation_of)
            .map(|(workload, evaluation)| {
                let mut line = scan_line(workload, evaluation);
                if evaluation.is_some() {
                    line.duration_ms = elapsed;
                }
                summary.add(&line.result);
                line
            })
            .collect();
        results.sort_by(|first, second| first.target_name.cmp(&second.target_name));
        Ok((results, summary))
    }
}

fn elapsed_ms(start: Instant) -> i64 {
    i64::try_from(start.elapsed().as_millis()).unwrap_or(i64::MAX)
}

/// The line of an evaluation that is not applied: a dry run's would-refresh, or why nothing
/// happens (`evaluationLine`), one mapping for every kind of target.
pub(crate) fn evaluation_line(evaluation: &Evaluation, line: &mut TargetResult) {
    let state = evaluation.check.update_state.as_str();
    let (result, detail) = match evaluation.class {
        EligibilityClass::Eligible => {
            evaluation
                .check
                .remote_digest
                .clone_into(&mut line.new_digest);
            (
                RESULT_WOULD_REFRESH,
                "would refresh to new digest".to_owned(),
            )
        }
        EligibilityClass::NoRemoteDigest => (
            RESULT_FAILED,
            "registry unreachable; cannot resolve remote digest".to_owned(),
        ),
        EligibilityClass::RegistryFailure => (
            RESULT_FAILED,
            registry_failure_detail(state, &evaluation.check.reason).to_owned(),
        ),
        EligibilityClass::Pinned | EligibilityClass::PolicyBlocked => (
            RESULT_SKIPPED,
            format!("skipped: {}", policy_blocked_detail(state)),
        ),
        EligibilityClass::DigestOnlyPinned => (RESULT_SKIPPED, "skipped: pinned digest".to_owned()),
        EligibilityClass::NotEligible => (RESULT_SKIPPED, not_eligible_detail(state)),
    };
    line.result = result.to_owned();
    line.detail = detail;
}

/// A registry failure's sentence (`registryFailureDetail`); a missing credential's is the
/// engine's own reason, which names the host.
fn registry_failure_detail<'text>(state: &str, reason: &'text str) -> &'text str {
    match state {
        STATE_AUTH_FAILED => "registry auth failed",
        STATE_FORBIDDEN => "registry access forbidden",
        STATE_MANIFEST_MISMATCH => "manifest mismatch",
        STATE_NO_CREDENTIAL => reason,
        _ => "registry error",
    }
}

fn policy_blocked_detail(state: &str) -> &'static str {
    match state {
        STATE_PINNED => "pinned",
        STATE_SEMVER_PINNED => "semver-pinned",
        STATE_MONITOR => "monitor-only",
        _ => "policy blocked",
    }
}

/// A state no other class names (`notEligibleDetail`): only a current image is up to date.
fn not_eligible_detail(state: &str) -> String {
    if state == STATE_CURRENT {
        return "up to date".to_owned();
    }
    format!("skipped: {}", skip_reason(state, ""))
}

/// An image state as a run report's sentence (`skipReason`).
fn skip_reason(state: &str, reason: &str) -> String {
    if !reason.is_empty() {
        return reason.to_owned();
    }
    if state.is_empty() {
        return "no image check has resolved this workload's image yet".to_owned();
    }
    format!("image state is {state}")
}

/// A quarantined target's sentence (`quarantineSkipDetail`).
fn quarantine_skip_detail(reason: &str) -> String {
    format!(
        "skipped: quarantined after an unresolved outcome ({reason}); acknowledge it to unblock"
    )
}
