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

//! The Compose half of a digest-refresh job (`compose.go`'s `evaluateComposeTargets`,
//! `composeInputs`, `evaluateComposeTarget`, `applyComposeTarget` and their sentences).
//!
//! Infrastructure-as-code safety: a Compose refresh asks the agent to re-pull the reference the service already
//! declares and recreate its running instances on it, bound to the facts the controller decided
//! against; the agent refuses on any mismatch, and no Compose file, tag or setting is written.

use std::collections::HashMap;

use runhold_protocol::labels::{Defaults, decode_json};
use runhold_protocol::wire::{
    ActionResultPayload, ActionType, COMPOSE_REFRESH_REQUEST_VERSION, ComposeRefreshRequest,
};
use tokio::time::Instant;

use super::evaluate::{elapsed_ms, quarantine_skip_detail, skip_reason};
use super::skip_audit::{RefreshSkip, busy_skip_reason, reason_for_image_state};
use super::{ActiveRun, Runner};
use crate::audit::{ReasonPhase, ReasonSlug, TargetType};
use crate::compose_plan::cap::{self, Availability, Capability};
use crate::compose_plan::{self, Facts};
use crate::db::repo::agents::list_agents;
use crate::db::repo::containers::{Container, ListFilter, list_containers};
use crate::db::repo::image_checks::{ImageCheck, list_image_checks};
use crate::dispatcher::{COMPOSE_REFRESH_TIMEOUT, DispatchError, Options, OutcomeFn};
use crate::image::checkmodel::STATE_UPDATE_AVAILABLE;
use crate::image::state::{derive_for_target, resolved_ref_for_target, worst_check};
use crate::maintenance::jobs::matches_labels;
use crate::maintenance::model::{
    ComposeSettlement, DispatchRecord, OUTCOME_PARTIAL, OUTCOME_SKIPPED, OUTCOME_TIMEOUT,
    compose_outcome_of, needs_attention, outcome_of_dispatch,
};
use crate::maintenance::refresh::run_until;
use crate::maintenance::report::{
    RESULT_FAILED, RESULT_SKIPPED, RESULT_UPDATED, RESULT_WOULD_REFRESH, RunSummary, TargetResult,
    shutdown_result,
};
use crate::maintenance::scan::{ComposeTarget, compose_targets, node_of};
use crate::maintenance::self_targets::{CONTROLLER_UNIDENTIFIED, SelfTargets};

/// Why a Compose target that holds a Runhold process is passed over (maintenance.md §10.14).
pub(crate) const SELF_REFRESH_DETAIL: &str = "skipped: this workload runs Runhold itself, and a refresh must not replace the process \
     carrying it out";

/// Everything the Compose half reads, once per run rather than per target (`composeInputs`).
struct Inputs<'run> {
    containers: Vec<Container>,
    self_targets: &'run SelfTargets,
    capabilities: HashMap<String, Capability>,
    report_session: HashMap<String, String>,
    checks_by_ref: HashMap<String, Vec<ImageCheck>>,
    defaults: Defaults,
}

impl Inputs<'_> {
    fn checks(&self, image_ref: &str) -> &[ImageCheck] {
        self.checks_by_ref.get(image_ref).map_or(&[], Vec::as_slice)
    }
}

impl Runner {
    /// The Compose half (`evaluateComposeTargets`), one target at a time: a refresh is a child
    /// process that may run for minutes and holds its node's Compose CLI, and the job's
    /// concurrency is about registry checks, not about how many `compose up` one node hosts. A
    /// cancelled run stops before its next target, keeping what it evaluated.
    pub(super) async fn evaluate_compose_targets(
        &self,
        run: &ActiveRun<'_>,
        self_targets: &SelfTargets,
    ) -> Result<(Vec<TargetResult>, RunSummary), String> {
        let inputs = self.compose_inputs(self_targets).await?;
        let selector = &run.job.targets.compose_containers;
        let mut results = Vec::new();
        let mut summary = RunSummary::default();
        for target in compose_targets(&inputs.containers) {
            if run.options.cancel.is_cancelled() {
                break;
            }
            let labels = decode_json(&target.labels).unwrap_or_default();
            if !matches_labels(&labels, &selector.include_labels, &selector.exclude_labels) {
                continue;
            }
            let line = self.evaluate_compose_target(run, &inputs, &target).await;
            summary.add(&line.result);
            results.push(line);
        }
        Ok((results, summary))
    }

    async fn compose_inputs<'run>(
        &self,
        self_targets: &'run SelfTargets,
    ) -> Result<Inputs<'run>, String> {
        let db = &self.inner.db;
        let containers = list_containers(db, ListFilter::All)
            .await
            .map_err(|error| format!("list containers: {error}"))?;
        let agents = list_agents(db)
            .await
            .map_err(|error| format!("list agents: {error}"))?;
        let checks = list_image_checks(db)
            .await
            .map_err(|error| format!("list image checks: {error}"))?;
        let mut checks_by_ref: HashMap<String, Vec<ImageCheck>> = HashMap::new();
        for check in checks {
            checks_by_ref
                .entry(check.image_ref.clone())
                .or_default()
                .push(check);
        }
        Ok(Inputs {
            capabilities: compose_plan::capabilities(&agents),
            report_session: agents
                .iter()
                .filter_map(|agent| {
                    agent
                        .compose_capability_session
                        .clone()
                        .map(|session| (agent.agent_id.clone(), session))
                })
                .collect(),
            containers,
            self_targets,
            checks_by_ref,
            defaults: self.inner.defaults.clone(),
        })
    }

    /// One Compose workload's fate, dispatched when it may be (`evaluateComposeTarget`). Every
    /// refusal is a skip with its reason, and a `refresh.skipped` row when it is news: a run that
    /// silently passed over half the fleet would look like one where everything was current.
    async fn evaluate_compose_target(
        &self,
        run: &ActiveRun<'_>,
        inputs: &Inputs<'_>,
        target: &ComposeTarget<'_>,
    ) -> TargetResult {
        let start = Instant::now();
        let reference = target.target_ref();
        let mut line = TargetResult::new(&reference, &target.image_ref);
        line.node = target.backing_node();
        line.old_digest.clone_from(&target.image_digest);
        if self.is_draining() {
            return super::drain::not_started(line);
        }
        let facts = match self.compose_refusal(inputs, target) {
            Ok(facts) => facts,
            Err((detail, phase, reason)) => {
                // The sentence stays in the report: skipReason and availabilityDetail can both
                // return a registry's own answer.
                let skip = RefreshSkip::new(phase, reason);
                self.note_refresh_skip(run, &reference, &target.node(), skip)
                    .await;
                return finish(line, RESULT_SKIPPED, detail, start);
            }
        };
        // Its last mutation may still be running on the node: a second `compose up` must not
        // start beside it, which the scheduler, retrying with no human in the loop, would do.
        if let Some(quarantine) = self
            .quarantine_reason(TargetType::ComposeService.as_str(), &target.id)
            .await
        {
            let detail = quarantine_skip_detail(&quarantine);
            let skip = RefreshSkip {
                detail: detail.clone(),
                ..RefreshSkip::new(ReasonPhase::Blocked, ReasonSlug::Quarantined)
            };
            self.note_refresh_skip(run, &reference, &target.node(), skip)
                .await;
            return finish(line, RESULT_SKIPPED, detail, start);
        }
        // A dry run's own would-refresh is not audited: a preview is not an event.
        if run.dry_run {
            return finish(
                line,
                RESULT_WOULD_REFRESH,
                "would refresh to the digest the tag now resolves to".to_owned(),
                start,
            );
        }
        self.apply_compose_target(run, target, &facts, line, start)
            .await
    }

    /// Why a target may not be refreshed, in Go's order, or the registry facts it may be
    /// refreshed against.
    fn compose_refusal(
        &self,
        inputs: &Inputs<'_>,
        target: &ComposeTarget<'_>,
    ) -> Result<Facts, (String, ReasonPhase, ReasonSlug)> {
        // Refreshing a container that holds Runhold would stop the process carrying the run or
        // the refresh out; the agent refuses it too, this says so without dispatching.
        if inputs.self_targets.holds_compose_self(
            target
                .instances
                .iter()
                .map(|cont| cont.container_id.as_str()),
        ) {
            return Err((
                SELF_REFRESH_DETAIL.to_owned(),
                ReasonPhase::Preflight,
                ReasonSlug::SelfRefresh,
            ));
        }
        if inputs.self_targets.controller_unidentified {
            return Err((
                format!("skipped: {CONTROLLER_UNIDENTIFIED}"),
                ReasonPhase::Preflight,
                ReasonSlug::SelfRefresh,
            ));
        }
        if target.mixed {
            return Err((
                "skipped: the instances run different images; there is no single digest to \
                 refresh"
                    .to_owned(),
                ReasonPhase::Preflight,
                ReasonSlug::MixedImages,
            ));
        }
        if target.stopped > 0 {
            // `up` would start a stopped instance rather than refresh it, so the agent refuses
            // the whole operation; said here, with the reason, rather than dispatched and refused.
            return Err((
                "skipped: not every instance is running, and a refresh must not start one"
                    .to_owned(),
                ReasonPhase::Preflight,
                ReasonSlug::InstanceStopped,
            ));
        }
        let check_target = target.check_target();
        let resolved = resolved_ref_for_target(&check_target, &inputs.defaults);
        // No release row: a refresh is a digest question, and a newer major changes nothing it
        // decides.
        let derived = derive_for_target(
            &check_target,
            worst_check(inputs.checks(&resolved)),
            None,
            &inputs.defaults,
        );
        if derived.state != STATE_UPDATE_AVAILABLE {
            return Err((
                format!("skipped: {}", skip_reason(derived.state, &derived.reason)),
                ReasonPhase::Policy,
                reason_for_image_state(derived.state),
            ));
        }
        // The checks are the resolved reference's; the host is the running one's, the registry
        // the pull contacts.
        let facts = compose_plan::registry_facts(
            inputs.checks(&resolved),
            &target.image_ref,
            &target.platform,
        )
        .filter(|_| !target.platform.is_empty())
        .ok_or_else(|| {
            (
                "skipped: the engine did not report one platform and registry for this workload"
                    .to_owned(),
                ReasonPhase::Preflight,
                ReasonSlug::NoSinglePlatform,
            )
        })?;
        // An agent that did not say what it runs as predates its own refusal to replace itself,
        // so nothing proves this refresh would not recreate the agent carrying it out; nor does
        // anything for one the run's resolution never saw (it connected later), whose next
        // session may be such an agent.
        if !inputs.self_targets.known_agents.contains(&target.agent_id) {
            return Err((
                "skipped: agent too old to prove it is not refreshing itself".to_owned(),
                ReasonPhase::Preflight,
                ReasonSlug::AgentIneligible,
            ));
        }
        let current_session = self.current_session(&target.agent_id);
        let (availability, reason) = cap::target_availability(
            &cap::Query {
                capability: inputs.capabilities.get(&target.agent_id),
                report_session: inputs
                    .report_session
                    .get(&target.agent_id)
                    .map_or("", String::as_str),
                current_session: &current_session,
                project_name: &target.project,
            },
            &cap::Target {
                registry_host: facts.registry_host.clone(),
                anonymously_resolved: facts.anonymously_resolved,
            },
        );
        if availability != Availability::Eligible {
            return Err((
                format!("skipped: {}", availability_detail(availability, &reason)),
                ReasonPhase::Preflight,
                ReasonSlug::AgentIneligible,
            ));
        }
        Ok(facts)
    }

    /// Dispatches the refresh and records what it did (`applyComposeTarget`).
    async fn apply_compose_target(
        &self,
        run: &ActiveRun<'_>,
        target: &ComposeTarget<'_>,
        facts: &Facts,
        line: TargetResult,
        start: Instant,
    ) -> TargetResult {
        let Some(instance) = target.instances.first().copied() else {
            // Unreachable: a target with a stopped instance was refused, and one with none has
            // nothing to refresh.
            return finish(
                line,
                RESULT_SKIPPED,
                "workload has no instances".to_owned(),
                start,
            );
        };
        let started_at = self.inner.clock.now();
        let outcome_fn: OutcomeFn = std::sync::Arc::new(|result: &ActionResultPayload| {
            compose_outcome_of(Some(result)).map_err(|error| error.to_string())
        });
        let options = Options {
            target_name: format!("{}/{}", target.project, target.service),
            node_id: node_of(instance),
            compose_refresh: Some(ComposeRefreshRequest {
                version: COMPOSE_REFRESH_REQUEST_VERSION,
                project: target.project.clone(),
                service: target.service.clone(),
                binding: compose_plan::binding(instance, facts),
            }),
            timeout: COMPOSE_REFRESH_TIMEOUT,
            quarantine_on_indeterminate: true,
            // The agent is the only party that looked at the node afterwards.
            outcome_fn: Some(outcome_fn),
            ..Options::new(
                &target.agent_id,
                ActionType::ComposeDigestRefresh,
                TargetType::ComposeService,
                &target.id,
            )
        };
        let answer = run_until(
            self.inner.refresher.dispatch(),
            run.origin(),
            options,
            &run.options.cancel,
        )
        .await;
        let outcome = outcome_of_dispatch(answer.as_ref());
        let compose = answer
            .as_ref()
            .ok()
            .and_then(|result| result.compose_refresh.clone());
        let blocked = match &answer {
            Err(
                error
                @ (DispatchError::TargetBusy { .. } | DispatchError::TargetQuarantined { .. }),
            ) => Some((error.to_string(), busy_skip_reason(error))),
            _ => None,
        };
        let cause = compose.as_ref().map(|compose| compose.cause.clone());
        let cut = answer.as_ref().err().and_then(cut_line);
        let settlement = ComposeSettlement {
            record: DispatchRecord {
                target: target.target_ref(),
                image_ref: target.image_ref.clone(),
                old_digest: target.image_digest.clone(),
                actor: run.options.actor.clone(),
                started_at,
                answer,
            },
            instance: Some(instance.clone()),
        };
        self.record_compose_history(&settlement).await;
        if let Some((result, detail, how)) = cut {
            let mut line = finish(line, result, detail, start);
            line.cut = Some(how);
            return line;
        }
        if let Some((text, reason)) = blocked {
            // Blocked between resolution and dispatch: nothing was sent, so a skip, audited here
            // since no intent exists for anything downstream to record.
            let skip = RefreshSkip::new(ReasonPhase::Blocked, reason);
            self.note_refresh_skip(run, &target.target_ref(), &target.node(), skip)
                .await;
            return finish(line, RESULT_SKIPPED, format!("skipped: {text}"), start);
        }
        if needs_attention(outcome) {
            let detail = compose_attention_detail(outcome, cause.as_deref().unwrap_or_default());
            return finish(line, RESULT_FAILED, detail, start);
        }
        if outcome == OUTCOME_SKIPPED {
            // "Nothing to do" and "refused to run" share this outcome; the report says which, as
            // the history row this operation just wrote does.
            let detail = crate::maintenance::dispatched::compose_skip_detail(compose.as_ref());
            return finish(line, RESULT_SKIPPED, detail, start);
        }
        let mut line = finish(
            line,
            RESULT_UPDATED,
            "refreshed to new digest".to_owned(),
            start,
        );
        if let Some(compose) = compose {
            line.new_digest = compose.digest;
        }
        line
    }

    /// The agent's live session, empty when it is not connected or this runner cannot tell
    /// (`currentSession`): a capability report not tied to a connection is no evidence about now.
    fn current_session(&self, agent_id: &str) -> String {
        self.inner
            .sessions
            .as_ref()
            .and_then(|sessions| sessions.current_session_id(agent_id))
            .unwrap_or_default()
    }
}

impl Runner {
    /// Records a Compose refresh's history row, even when the run was cancelled, once the
    /// refresh was sent: it is how the next run and an operator learn what it did. One never sent
    /// did nothing, so it records nothing.
    async fn record_compose_history(&self, settlement: &ComposeSettlement) {
        if matches!(
            settlement.record.answer,
            Err(DispatchError::NotSent | DispatchError::NotSentUnreleased { .. })
        ) {
            return;
        }
        if let Err(error) = self
            .inner
            .refresher
            .settle_compose_refresh(settlement, self.cutoff())
            .await
        {
            tracing::warn!(
                target_id = %settlement.record.target.id,
                err = %error,
                "record compose refresh history"
            );
        }
    }
}

/// The result and detail of a dispatch the controller's shutdown cut off, and how it was cut;
/// `None` for any other.
fn cut_line(
    error: &DispatchError,
) -> Option<(&'static str, String, crate::maintenance::report::Cut)> {
    shutdown_result(error).map(|(result, how)| (result, error.to_string(), how))
}

fn finish(mut line: TargetResult, result: &str, detail: String, start: Instant) -> TargetResult {
    result.clone_into(&mut line.result);
    line.detail = detail;
    line.duration_ms = elapsed_ms(start);
    line
}

/// What happened to a refresh that needs looking at (`composeAttentionDetail`), from the
/// agent's closed vocabulary, never from CLI output.
fn compose_attention_detail(outcome: &str, cause: &str) -> String {
    if !cause.is_empty() {
        return format!("{outcome}: {cause}");
    }
    match outcome {
        OUTCOME_TIMEOUT => {
            "outcome unknown: the refresh may or may not have taken effect".to_owned()
        }
        OUTCOME_PARTIAL => {
            "partially applied: some instances refreshed and some did not".to_owned()
        }
        _ => "the refresh did not happen".to_owned(),
    }
}

/// A capability answer as a report's sentence (`availabilityDetail`).
fn availability_detail(availability: Availability, reason: &str) -> String {
    match availability {
        Availability::Ineligible if !reason.is_empty() => reason.to_owned(),
        Availability::Ineligible => "this node cannot refresh this Compose project".to_owned(),
        Availability::NotReported => {
            "this node's agent has not reported its Compose capability yet".to_owned()
        }
        // Never reached: asked only when the answer was not eligible, and answered honestly.
        Availability::Eligible => "this node can refresh this Compose project".to_owned(),
    }
}
