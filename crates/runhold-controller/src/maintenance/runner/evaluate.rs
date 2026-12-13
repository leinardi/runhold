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

//! Evaluating a run's targets (`runner.go`'s `evaluateRefreshTargets`, `evaluateTargets`,
//! `evaluateTarget` and `applyEligibleTarget`, `scan.go`'s `evaluateScanWorkloads` and
//! `evaluateConcurrently`, and the report-line sentences of `compose.go` and `outcome.go`).

use futures_util::StreamExt;
use futures_util::stream;
use tokio::time::Instant;

use super::skip_audit::{RefreshSkip, reason_for_image_state};
use super::{ActiveRun, Runner};
use crate::audit::{ReasonPhase, ReasonSlug};
use crate::db::repo::action_lifecycle::get_action_quarantine;
use crate::db::repo::containers::{ListFilter, list_containers};
use crate::db::repo::services::{Service, list_services};
use crate::dispatcher::DispatchError;
use crate::image::check::Unchecked;
use crate::image::checkmodel::{
    REASON_LOCAL_IMAGE, STATE_AUTH_FAILED, STATE_CURRENT, STATE_FORBIDDEN, STATE_LOCAL_IMAGE,
    STATE_MANIFEST_MISMATCH, STATE_MONITOR, STATE_NO_CREDENTIAL, STATE_PINNED, STATE_SEMVER_PINNED,
};
use crate::maintenance::model::{
    EligibilityClass, JobType, OUTCOME_PARTIAL, OUTCOME_SKIPPED, OUTCOME_TIMEOUT, TargetRef,
    needs_attention,
};
use crate::maintenance::refresh::{self, Applied, Evaluation};
use crate::maintenance::report::{
    RESULT_FAILED, RESULT_SKIPPED, RESULT_UPDATED, RESULT_WOULD_REFRESH, RunSummary, TargetResult,
    shutdown_result,
};
use crate::maintenance::scan::{scan_line, scan_workloads};
use crate::maintenance::self_targets::{ControllerTarget, SelfTargets};
use crate::maintenance::targets::filter_digest_refresh_targets;
use runhold_protocol::wire::ComposeRefreshResult;

/// The concurrency of a job that configures none (`defaultConcurrency`).
const DEFAULT_CONCURRENCY: usize = 4;

impl Runner {
    /// Both halves of a digest-refresh or scan job, merged (`evaluateRefreshTargets`): the
    /// services the job selects, then every other workload for a scan, or the Compose services
    /// for a refresh that enables them.
    pub(super) async fn evaluate_refresh_targets(
        &self,
        run: &ActiveRun<'_>,
    ) -> Result<(Vec<TargetResult>, RunSummary, Vec<String>), String> {
        let job = run.job;
        let mut results = Vec::new();
        let mut summary = RunSummary::default();
        // Resolved once, at the start: who Runhold is must not change between the halves.
        let self_targets = if job.job_type == JobType::DigestRefresh {
            let resolved = self
                .self_targets()
                .await
                .map_err(|error| format!("resolve Runhold's own services: {error}"))?;
            for note in &resolved.notes {
                tracing::warn!(
                    run_id = run.run_id,
                    note,
                    "Runhold's own services not fully resolved"
                );
            }
            resolved
        } else {
            SelfTargets::default()
        };
        // Runhold's own services are taken out first and refreshed after everything else
        // (maintenance.md §10.14): refreshing them restarts the processes doing the work.
        let mut own = Vec::new();
        let mut gate_only = Vec::new();
        if job.job_type != JobType::DigestRefresh || job.targets.swarm_services.enabled {
            let services = list_services(&self.inner.db)
                .await
                .map_err(|error| format!("list services: {error}"))?;
            // An agent service the selector leaves out still gates the controller's refresh: a
            // rollout of it can be under way all the same.
            let agent_rows: Vec<Service> = services
                .iter()
                .filter(|service| {
                    self_targets
                        .agent_services
                        .iter()
                        .any(|agent| agent.service_id == service.service_id)
                })
                .cloned()
                .collect();
            let (services, pending) = match run.plan {
                Some(plan) => super::resume::pending_services(plan, services),
                None => (services, Vec::new()),
            };
            let present: Vec<String> = services
                .iter()
                .map(|service| service.service_id.clone())
                .collect();
            let selected = filter_digest_refresh_targets(services, job);
            let passed_over = self.passed_over(run, &pending, &present, &selected).await;
            let (mine, others): (Vec<_>, Vec<_>) = selected.into_iter().partition(|service| {
                job.job_type == JobType::DigestRefresh
                    && self_targets.is_swarm_self(&service.service_id)
            });
            own = mine;
            gate_only = gate_only_agents(agent_rows, &own, &self_targets);
            // Recorded before anything is dispatched: a run cut short resumes over exactly this.
            // A resumed run continues its root's.
            if run.plan.is_none() {
                self.record_workset(run, &others, &own, &self_targets).await;
            }
            (results, summary) = self.evaluate_targets(run, others).await;
            for line in passed_over {
                summary.add(&line.result);
                results.push(line);
            }
        }
        match job.job_type {
            JobType::Scan => {
                let (more, more_summary) = self.evaluate_scan_workloads().await?;
                results.extend(more);
                summary.merge(more_summary);
            }
            // A resumed run never refreshes Compose: a pull by tag cannot be pinned to the digest
            // its run planned, so its Compose targets are left to the next run.
            JobType::DigestRefresh
                if job.targets.compose_containers.enabled && run.plan.is_none() =>
            {
                let (more, more_summary) =
                    self.evaluate_compose_targets(run, &self_targets).await?;
                results.extend(more);
                summary.merge(more_summary);
            }
            JobType::DigestRefresh | JobType::Prune => {}
        }
        if !own.is_empty() {
            let resumed = run
                .plan
                .map(|plan| self.resumed_gates(plan))
                .unwrap_or_default();
            for line in self
                .evaluate_self_targets(run, own, gate_only, &self_targets, &resumed)
                .await
            {
                summary.add(&line.result);
                results.push(line);
            }
        }
        Ok((results, summary, self_targets.notes))
    }

    /// The service half, at most `limit` at a time, sorted by service name (`evaluateTargets`).
    async fn evaluate_targets(
        &self,
        run: &ActiveRun<'_>,
        services: Vec<Service>,
    ) -> (Vec<TargetResult>, RunSummary) {
        // A cancelled run starts no further target; the ones under way finish on the cancelled
        // token, as Go's in-flight targets end on its cancelled context.
        let mut results: Vec<TargetResult> = stream::iter(services)
            .take_while(|_| std::future::ready(!run.options.cancel.is_cancelled()))
            .map(|service| async move { self.evaluate_target(run, &service).await })
            .buffer_unordered(concurrency(run.job.concurrency))
            .collect()
            .await;
        let mut summary = RunSummary::default();
        for line in &results {
            summary.add(&line.result);
        }
        results.sort_by(|first, second| first.service.cmp(&second.service));
        (results, summary)
    }

    /// One service's line (`evaluateTarget`), applied when it is eligible and the run is no dry
    /// run. No node: a service's tasks run wherever Swarm put them, and its agent is the manager
    /// that reported it; a skip row records the node empty, as a service action does.
    pub(super) async fn evaluate_target(
        &self,
        run: &ActiveRun<'_>,
        service: &Service,
    ) -> TargetResult {
        let line = self.decide_target(run, service).await;
        self.record_line(run, &line).await;
        line
    }

    /// [`Self::evaluate_target`]'s line, before the workset records it.
    async fn decide_target(&self, run: &ActiveRun<'_>, service: &Service) -> TargetResult {
        let start = Instant::now();
        let target = TargetRef::service(service);
        let mut line = TargetResult::new(&target, &service.image_ref);
        line.old_digest = service.image_digest.clone().unwrap_or_default();
        if self.is_draining() {
            return super::drain::not_started(line);
        }
        if service.agent_id.is_none() {
            RESULT_SKIPPED.clone_into(&mut line.result);
            "agent offline".clone_into(&mut line.detail);
            line.duration_ms = elapsed_ms(start);
            let skip = RefreshSkip::new(ReasonPhase::Preflight, ReasonSlug::AgentOffline);
            self.note_refresh_skip(run, &target, "", skip).await;
            return line;
        }
        // Its last mutation may still be running on the node, so the next tick must not fire a
        // second one beside it; the report says why it was passed over.
        if let Some(reason) = self.quarantine_reason("service", &service.service_id).await {
            RESULT_SKIPPED.clone_into(&mut line.result);
            line.detail = quarantine_skip_detail(&reason);
            line.duration_ms = elapsed_ms(start);
            let skip = RefreshSkip {
                detail: line.detail.clone(),
                ..RefreshSkip::new(ReasonPhase::Blocked, ReasonSlug::Quarantined)
            };
            self.note_refresh_skip(run, &target, "", skip).await;
            return line;
        }
        // A resumed run refreshes a target only toward what its run planned.
        let planned = run.plan.and_then(|plan| plan.get(&service.service_id));
        if let Some(detail) =
            planned.and_then(|planned| super::resume::revalidate(planned, service))
        {
            RESULT_SKIPPED.clone_into(&mut line.result);
            detail.clone_into(&mut line.detail);
            line.duration_ms = elapsed_ms(start);
            return line;
        }
        match self.inner.refresher.evaluate(service, false).await {
            Ok(evaluation)
                if evaluation.class == EligibilityClass::Eligible
                    && planned.is_some_and(|planned| {
                        planned
                            .planned_new_digest
                            .as_deref()
                            .is_some_and(|digest| digest != evaluation.check.remote_digest)
                    }) =>
            {
                RESULT_SKIPPED.clone_into(&mut line.result);
                super::resume::TAG_MOVED.clone_into(&mut line.detail);
            }
            Ok(evaluation) if evaluation.class == EligibilityClass::Eligible && !run.dry_run => {
                evaluation
                    .check
                    .remote_digest
                    .clone_into(&mut line.new_digest);
                let applied = self
                    .inner
                    .refresher
                    .apply_until(
                        run.origin(),
                        service,
                        &evaluation,
                        &run.options.actor,
                        &run.options.cancel,
                    )
                    .await;
                apply_line(&applied, &mut line);
            }
            Ok(evaluation) => {
                if let Some(skip) = evaluation_line(&evaluation, &mut line) {
                    self.note_refresh_skip(run, &target, "", skip).await;
                }
            }
            Err(error) => {
                RESULT_FAILED.clone_into(&mut line.result);
                line.detail = error.to_string();
            }
        }
        line.duration_ms = elapsed_ms(start);
        line
    }

    /// Whether a target is quarantined, and why (`quarantineReason`). A failed lookup is not a
    /// block: the dispatch fails closed on its own, and a database hiccup must not silently skip
    /// a maintenance window.
    pub(super) async fn quarantine_reason(
        &self,
        target_type: &str,
        target_id: &str,
    ) -> Option<String> {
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
    pub(super) async fn evaluate_scan_workloads(
        &self,
    ) -> Result<(Vec<TargetResult>, RunSummary), String> {
        let containers = list_containers(&self.inner.db, ListFilter::All)
            .await
            .map_err(|error| format!("list containers: {error}"))?;
        let workloads = scan_workloads(&containers);
        // The shutdown began during discovery: nothing more is checked, and each workload that
        // would have been reads not started, so the run ends interrupted rather than completed.
        if self.is_draining() {
            let mut summary = RunSummary::default();
            let mut results: Vec<TargetResult> = workloads
                .iter()
                .map(|workload| {
                    let line = scan_line(workload, None);
                    let line = if workload.skip.is_empty() {
                        super::drain::not_started(line)
                    } else {
                        line
                    };
                    summary.add(&line.result);
                    line
                })
                .collect();
            results.sort_by(|first, second| first.target_name.cmp(&second.target_name));
            return Ok((results, summary));
        }
        let checked: Vec<usize> = (0..workloads.len())
            .filter(|&index| workloads[index].skip.is_empty())
            .collect();
        let targets: Vec<_> = checked
            .iter()
            .map(|&index| workloads[index].check.clone())
            .collect();
        let start = Instant::now();
        let evaluations =
            refresh::evaluate_images(self.inner.refresher.checker(), &targets, self.sweep_stops())
                .await;
        let elapsed = elapsed_ms(start);
        let mut evaluation_of = vec![None; workloads.len()];
        // A check the shutdown kept from starting, or cut off: its workload says which.
        let mut cut = vec![None; workloads.len()];
        for (index, evaluation) in checked.into_iter().zip(&evaluations) {
            match evaluation {
                Ok(evaluation) => evaluation_of[index] = Some(evaluation),
                Err(why) => cut[index] = Some(*why),
            }
        }
        let mut summary = RunSummary::default();
        let mut results: Vec<TargetResult> = workloads
            .iter()
            .zip(evaluation_of)
            .zip(cut)
            .map(|((workload, evaluation), cut)| {
                let mut line = scan_line(workload, evaluation);
                match cut {
                    Some(Unchecked::NotStarted) => line = super::drain::not_started(line),
                    Some(Unchecked::Cut) => line = super::drain::cut_short(line),
                    None if evaluation.is_some() => line.duration_ms = elapsed,
                    None => {}
                }
                summary.add(&line.result);
                line
            })
            .collect();
        results.sort_by(|first, second| first.target_name.cmp(&second.target_name));
        Ok((results, summary))
    }
}

/// A job's concurrency, or the default for one that configures none.
pub(super) const fn concurrency(limit: usize) -> usize {
    if limit < 1 {
        DEFAULT_CONCURRENCY
    } else {
        limit
    }
}

pub(super) fn elapsed_ms(start: Instant) -> i64 {
    i64::try_from(start.elapsed().as_millis()).unwrap_or(i64::MAX)
}

/// The line of an evaluation that is not applied: a dry run's would-refresh, or why nothing
/// happens (`evaluationLine`), one mapping for every kind of target. Answers the skip the audit
/// log carries, when there is one: the state slug only, since a missing credential's sentence is
/// the engine's own text, which can name a registry URL.
pub(crate) fn evaluation_line(
    evaluation: &Evaluation,
    line: &mut TargetResult,
) -> Option<RefreshSkip> {
    let state = evaluation.check.update_state.as_str();
    let (result, detail, skip) = match evaluation.class {
        EligibilityClass::Eligible => {
            evaluation
                .check
                .remote_digest
                .clone_into(&mut line.new_digest);
            (
                RESULT_WOULD_REFRESH,
                "would refresh to new digest".to_owned(),
                None,
            )
        }
        EligibilityClass::NoRemoteDigest => (
            RESULT_FAILED,
            "registry unreachable; cannot resolve remote digest".to_owned(),
            None,
        ),
        EligibilityClass::RegistryFailure => (
            RESULT_FAILED,
            registry_failure_detail(state, &evaluation.check.reason).to_owned(),
            Some(RefreshSkip::new(
                ReasonPhase::Preflight,
                reason_for_image_state(state),
            )),
        ),
        EligibilityClass::Pinned | EligibilityClass::PolicyBlocked => (
            RESULT_SKIPPED,
            format!("skipped: {}", policy_blocked_detail(state)),
            Some(RefreshSkip::new(
                ReasonPhase::Policy,
                reason_for_image_state(state),
            )),
        ),
        EligibilityClass::DigestOnlyPinned => {
            (RESULT_SKIPPED, "skipped: pinned digest".to_owned(), None)
        }
        EligibilityClass::NotEligible => (RESULT_SKIPPED, not_eligible_detail(state), None),
        // Nothing was compared, so nothing is refreshed; the reason names each platform's outcome.
        EligibilityClass::RunningDigestUnknown => (
            RESULT_SKIPPED,
            format!("skipped: {}", evaluation.check.reason),
            Some(RefreshSkip::new(
                ReasonPhase::Preflight,
                reason_for_image_state(state),
            )),
        ),
    };
    line.result = result.to_owned();
    line.detail = detail;
    skip
}

/// The line of an applied Swarm refresh (`applyEligibleTarget`'s classification).
fn apply_line(applied: &Applied, line: &mut TargetResult) {
    let Applied { result, error } = applied;
    let (verdict, detail) = match error {
        // Cut off by the controller's shutdown: never sent, or sent and left unanswered.
        Some(error) if shutdown_result(&error.source).is_some() => (
            shutdown_result(&error.source).unwrap_or(RESULT_FAILED),
            error.source.to_string(),
        ),
        // Blocked between resolution and dispatch (a manual action won the lease, or an outcome
        // settled indeterminate): nothing was sent, so a skip, not a failure that pages someone.
        Some(error)
            if matches!(
                error.source,
                DispatchError::TargetBusy { .. } | DispatchError::TargetQuarantined { .. }
            ) =>
        {
            (RESULT_SKIPPED, format!("skipped: {error}"))
        }
        // A partial or unresolved refresh counts as failed: the buckets answer "did this run need
        // someone". Ahead of the error branch, since a timeout is both, and its error text says
        // least of what an operator needs.
        _ if needs_attention(result.outcome) => (RESULT_FAILED, attention_detail(applied)),
        // Already current, or refused by the agent: the report says which.
        _ if result.outcome == OUTCOME_SKIPPED => (
            RESULT_SKIPPED,
            result.result.error.as_ref().map_or_else(
                || compose_skip_detail(result.result.compose_refresh.as_ref()),
                |refusal| {
                    format!(
                        "skipped: changed since the run checked it: {}",
                        refusal.message
                    )
                },
            ),
        ),
        // Unreachable today: every error maps to an outcome above. Kept so a future one cannot
        // fall through to the success branch.
        Some(error) => (RESULT_FAILED, error.to_string()),
        None => {
            result.new_digest.clone_into(&mut line.new_digest);
            (RESULT_UPDATED, "refreshed to new digest".to_owned())
        }
    };
    verdict.clone_into(&mut line.result);
    line.detail = detail;
}

/// Why a dispatched refresh did nothing (`composeSkipDetail`), from the agent's closed
/// vocabulary: "already current" and "refused" are both skips, and only the first means the
/// deployed digest is what the tag resolves to.
pub(super) fn compose_skip_detail(compose: Option<&ComposeRefreshResult>) -> String {
    match compose {
        Some(compose) if !compose.refusal.is_empty() => {
            if compose.detail.is_empty() {
                format!("skipped: {}", compose.refusal)
            } else {
                format!("skipped: {}: {}", compose.refusal, compose.detail)
            }
        }
        _ => "no change: the deployed digest is already what the tag resolves to".to_owned(),
    }
}

/// The sentence of an applied refresh that needs looking at (`attentionDetail`): an unresolved
/// outcome in words first, since "agent action timed out" does not say the refresh may have
/// landed anyway.
fn attention_detail(applied: &Applied) -> String {
    let result = &applied.result;
    if result.outcome == OUTCOME_TIMEOUT {
        return "outcome unknown: the refresh may or may not have taken effect".to_owned();
    }
    if let Some(failure) = result
        .result
        .error
        .as_ref()
        .filter(|failure| !failure.message.is_empty())
    {
        return failure.message.clone();
    }
    if let Some(error) = &applied.error {
        return error.to_string();
    }
    if result.outcome == OUTCOME_PARTIAL {
        return "partially applied: some instances refreshed and some did not".to_owned();
    }
    "the refresh did not happen".to_owned()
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
    if state == STATE_LOCAL_IMAGE {
        return format!("skipped: {REASON_LOCAL_IMAGE}");
    }
    format!("skipped: {}", skip_reason(state, ""))
}

/// An image state as a run report's sentence (`skipReason`).
pub(super) fn skip_reason(state: &str, reason: &str) -> String {
    if !reason.is_empty() {
        return reason.to_owned();
    }
    if state.is_empty() {
        return "no image check has resolved this workload's image yet".to_owned();
    }
    format!("image state is {state}")
}

/// A quarantined target's sentence (`quarantineSkipDetail`).
pub(super) fn quarantine_skip_detail(reason: &str) -> String {
    format!(
        "skipped: quarantined after an unresolved outcome ({reason}); acknowledge it to unblock"
    )
}

/// The agent services the selector left out that still gate the controller's refresh: only
/// when the controller itself is among the run's own targets.
fn gate_only_agents(
    agent_rows: Vec<Service>,
    own: &[Service],
    self_targets: &SelfTargets,
) -> Vec<Service> {
    let controller_targeted = own.iter().any(|service| {
        self_targets.controller == Some(ControllerTarget::Service(service.service_id.clone()))
    });
    if !controller_targeted {
        return Vec::new();
    }
    agent_rows
        .into_iter()
        .filter(|row| {
            !own.iter()
                .any(|service| service.service_id == row.service_id)
        })
        .collect()
}
