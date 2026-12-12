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

//! One Compose digest refresh from the dispatched action to a terminal outcome (Go's
//! `refresh.go`), and the deadline ladder it runs under.

use std::collections::BTreeMap;
use std::sync::Arc;
use std::time::Duration;

use runhold_docker::{CallContext, ContextError};
use runhold_protocol::labels::compose;

use super::exec::{CLI_BUDGET, Escalation, Invocation, REAP_WAIT, TERMINATE_GRACE, execute};
use super::gate::{Claim, Gate};
use super::instances::{check_instances, collect_instances, container_number};
use super::outcome::{Outcome, decide};
use super::postcondition::{BeforeState, Node, POSTCONDITION_WAIT, SETTLE_INTERVAL, Watch, verify};
use super::preflight::{
    Admission, Binding, Options, Target, check_declared_resources, label, preflight,
};
use super::quiescence::Quiescence;
use super::refusal::{Error, Reason, quoted, refuse, short};
use super::resources::IDENTITY_FIELD_SEPARATOR;
use crate::compose::probe::Environment;

/// The outermost deadline the agent itself enforces on one refresh (`AgentBudget`).
///
/// The order of the deadlines is the architecture: the controller's dispatcher sends no
/// cancellation and simply stops waiting, so a controller deadline that fired first would record
/// a timeout while `compose up` was still pulling and recreating. The ladder is preflight (30 s) +
/// CLI budget (10 min) + postcondition wait (2 min) < agent budget (13 min) < dispatcher (14 min) <
/// intent expiry (15 min): the agent, which can look at the node afterwards, decides the
/// operation is over.
pub const AGENT_BUDGET: Duration = Duration::from_mins(13);

/// Bounds everything before the command (`PreflightBudget`): the preflight's CLI probes and the
/// re-check's. Without it the slack would be spent by whichever phase was slow, and the phase
/// that pays is the postcondition wait, where a reported success becomes a quarantine.
pub const PREFLIGHT_BUDGET: Duration = Duration::from_secs(30);

// The ladder's inner rungs are asserted at compile time rather than documented and hoped for: an
// edit that pushed the CLI budget, the kill escalation and the postcondition wait past the
// agent's own budget fails the build instead of silently inverting the order.
const _: () = assert!(
    AGENT_BUDGET.as_millis()
        >= PREFLIGHT_BUDGET.as_millis()
            + CLI_BUDGET.as_millis()
            + TERMINATE_GRACE.as_millis()
            + REAP_WAIT.as_millis()
            + POSTCONDITION_WAIT.as_millis()
);

/// Every duration one refresh runs with (Go's `Budget`, `Grace`, `Reap`, `Wait`, `Poll` and
/// `PreflightBudget` overrides). Production uses [`Timings::default`], the constants; a test
/// shortens them to reach a forced kill or an expired wait without a ten-minute clock.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Timings {
    /// The command's budget and kill escalation.
    pub escalation: Escalation,
    /// How long the postcondition watches ([`POSTCONDITION_WAIT`]).
    pub wait: Duration,
    /// How often it re-observes ([`SETTLE_INTERVAL`]).
    pub poll: Duration,
    /// The budget of everything before the command ([`PREFLIGHT_BUDGET`]).
    pub preflight: Duration,
}

impl Default for Timings {
    fn default() -> Self {
        Self {
            escalation: Escalation::default(),
            wait: POSTCONDITION_WAIT,
            poll: SETTLE_INTERVAL,
            preflight: PREFLIGHT_BUDGET,
        }
    }
}

/// One Compose digest refresh (Go's `Request`).
#[derive(Clone)]
pub struct Request {
    /// The preflight's view of this node.
    pub options: Options,
    /// What the controller dispatched; see [`bind`](super::bind).
    pub target: Target,
    /// The facts the controller decided against.
    pub binding: Binding,
    /// How the operation observes the world before and after the command.
    pub node: Arc<dyn Node>,
    /// Refuses a second refresh of the same target rather than queueing it; one per agent.
    pub gate: Gate,
    /// The endpoint the agent's own Docker client resolved, which the child is pinned to.
    pub docker_host: String,
    /// How long a force-killed operation is watched before the agent gives up.
    pub quiescence: Quiescence,
    /// The durations it runs with.
    pub timings: Timings,
}

impl std::fmt::Debug for Request {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Request")
            .field("options", &self.options)
            .field("target", &self.target)
            .field("binding", &self.binding)
            .field("gate", &self.gate)
            .field("docker_host", &self.docker_host)
            .field("quiescence", &self.quiescence)
            .field("timings", &self.timings)
            .finish_non_exhaustive()
    }
}

/// Runs one Compose digest refresh and reports what happened (`Refresh`).
///
/// 1. Claim the target, or refuse a duplicate outright rather than letting it queue.
/// 2. Preflight against what the node looks like now.
/// 3. Observe the node again and re-run the declared-resource gate immediately before the
///    command: a project network removed in that gap would make `up` create one.
/// 4. Run the one allowlisted command, under a bounded budget and its own process group.
/// 5. Look at the node afterwards and name the outcome from what is there, not from the exit
///    status.
///
/// The work runs on a task of its own that holds the claim, and this awaits it: dropping the
/// caller's future must neither free the claim while the command still runs nor abandon the
/// command's escalation halfway. The agent's own deadline is applied here, whatever context the
/// caller passes.
///
/// # Errors
///
/// An [`Outcome`] is always a terminal state, a refusal included. An error means the operation
/// could not be carried out at all (the agent is shutting down, the engine stopped answering
/// before anything ran) and says nothing about the project.
pub async fn refresh(cx: &CallContext, request: Request) -> Result<Outcome, Error> {
    let claim = match request.gate.acquire(&request.target) {
        Ok(claim) => claim,
        Err(refusal) => return Ok(Outcome::refused(&refusal)),
    };
    let cx = cx.with_timeout(AGENT_BUDGET);
    let task = tokio::spawn(async move { run(&cx, &request, claim).await });
    match task.await {
        Ok(outcome) => outcome,
        Err(joined) if joined.is_panic() => std::panic::resume_unwind(joined.into_panic()),
        // Only a runtime shutting down cancels the task: the operation was interrupted.
        Err(_) => Err(Error::Failed(ContextError::Canceled.text().to_owned())),
    }
}

/// The refresh after the claim; the claim is released when this returns.
async fn run(cx: &CallContext, request: &Request, _claim: Claim) -> Result<Outcome, Error> {
    let (admission, before) = match admit(cx, request).await {
        Ok(admitted) => admitted,
        Err(error) => return refusal_outcome(error),
    };
    let invocation = Invocation {
        plugin: admission.plugin,
        project: request.options.project.clone(),
        service: request.target.service.clone(),
        scale: admission.scale,
        docker_host: request.docker_host.clone(),
        docker_config_dir: request
            .options
            .docker_config
            .as_ref()
            .map_or_else(String::new, |config| config.dir().to_owned()),
        escalation: request.timings.escalation,
    };
    let execution = match execute(cx, &invocation).await {
        Ok(execution) => execution,
        Err(refusal) => return Ok(Outcome::refused(&refusal)),
    };
    if execution.indeterminate() {
        // Watching bounds how long the agent waits before reporting; it cannot upgrade a forced
        // kill to a known outcome, because work already handed to the daemon carries on.
        request
            .quiescence
            .wait(cx, || fingerprint(cx, request))
            .await;
        return Ok(decide(&execution, None));
    }
    let watch = Watch {
        wait: request.timings.wait,
        poll: request.timings.poll,
    };
    let post = verify(cx, request.node.as_ref(), &request.target, &before, watch).await;
    Ok(decide(&execution, Some(post)))
}

/// Everything before the command, under its own deadline (`admit`): the preflight and the
/// freeze re-check spend real time in child processes, none of which has a deadline of its own.
async fn admit(cx: &CallContext, request: &Request) -> Result<(Admission, BeforeState), Error> {
    let cx = cx.with_timeout(request.timings.preflight);
    let facts = request.node.observe(&cx).await.map_err(|error| {
        Error::Failed(format!("observe the node before the preflight: {error}"))
    })?;
    let admission = preflight(
        &cx,
        &request.options,
        &request.target,
        &request.binding,
        &facts,
    )
    .await?;
    refuse_self(&request.options.environment, &admission)?;
    let before = freeze(&cx, request, &admission).await?;
    Ok((admission, before))
}

/// Refuses a refresh that could replace the agent running it (maintenance.md §10.14): `up` would
/// stop this process halfway through the operation it is carrying out, and nothing would be
/// left to report the outcome, so the target would be quarantined by a refresh that may have
/// worked. Checked after the preflight froze the instances and before anything is pulled; the
/// re-check before the command refuses if that set changes. A containerized agent that could not
/// name its container cannot show the set excludes it, so it refuses too.
pub(super) fn refuse_self(environment: &Environment, admission: &Admission) -> Result<(), Error> {
    let own = environment.container_id.as_str();
    if environment.containerized && own.is_empty() {
        return Err(refuse(
            Reason::SelfRefresh,
            "the agent runs in a container it could not identify, so it cannot show this \
             refresh would not replace it"
                .to_owned(),
        )
        .into());
    }
    let is_own = |id: &String| {
        !own.is_empty() && !id.is_empty() && (own.starts_with(id.as_str()) || id.starts_with(own))
    };
    if admission.container_ids.iter().any(is_own) {
        return Err(refuse(
            Reason::SelfRefresh,
            format!(
                "container {} is this agent's own; a refresh must not replace the agent running it",
                short(own)
            ),
        )
        .into());
    }
    Ok(())
}

/// Takes the before-image the postcondition is judged against, re-running the declared-resource
/// gate in the same breath (`freeze`). The node is observed again: every value here is one whose
/// change between admission and execution would make the comparison afterwards meaningless.
async fn freeze(
    cx: &CallContext,
    request: &Request,
    admission: &Admission,
) -> Result<BeforeState, Error> {
    let facts =
        request.node.observe(cx).await.map_err(|error| {
            Error::Failed(format!("observe the node before the command: {error}"))
        })?;
    let resources = check_declared_resources(cx, &request.options, &request.target, &facts).await?;
    let target = &request.target;
    let instances = collect_instances(
        &facts,
        &request.options.project.project_name,
        &target.service,
    )?;
    let observed = check_instances(&instances)?;
    // The instances the preflight froze must still be the ones there: otherwise `up` would run
    // against a set nobody checked, with `--scale` pinned to a count no longer deployed.
    if observed.ids != admission.container_ids {
        return Err(refuse(
            Reason::InstancesChanged,
            format!(
                "the instances backing {}/{} changed between the preflight and the command",
                quoted(&target.project),
                quoted(&target.service)
            ),
        )
        .into());
    }
    let mut digests = BTreeMap::new();
    for cont in &instances {
        // check_instances refuses an unusable number, so this never skips; skipping rather than
        // defaulting keeps it so, since 0 for two instances would compare each with the other.
        let Some(number) = container_number(label(cont.labels.as_ref(), compose::CONTAINER_NUMBER))
        else {
            continue;
        };
        // A digest unreadable now is one the comparison afterwards would have no answer for; an
        // empty one is real (a failed per-image inspect, an image with no repo digest).
        if cont.image_digest.is_empty() {
            return Err(refuse(
                Reason::DigestUnreadable,
                format!(
                    "container {} reports no image digest, so a refresh could not tell whether \
                     its digest moved",
                    short(&cont.container_id)
                ),
            )
            .into());
        }
        digests.insert(number, cont.image_digest.clone());
    }
    Ok(BeforeState {
        scale: admission.scale,
        image_ref: observed.image_ref,
        digests,
        resources,
    })
}

/// One sample of the target's containers, reduced to a string (`fingerprint`): a shape, not a
/// fact about the operation.
async fn fingerprint(cx: &CallContext, request: &Request) -> Result<String, Error> {
    let facts = request
        .node
        .observe(cx)
        .await
        .map_err(|error| Error::Failed(format!("sample the node: {error}")))?;
    let mut seen: Vec<String> = facts
        .containers
        .iter()
        .filter(|cont| {
            let labels = cont.labels.as_ref();
            label(labels, compose::PROJECT) == request.target.project
                && label(labels, compose::SERVICE) == request.target.service
        })
        .map(|cont| {
            format!(
                "{}{IDENTITY_FIELD_SEPARATOR}{}",
                cont.container_id, cont.status
            )
        })
        .collect();
    seen.sort_unstable();
    Ok(seen.join("\n"))
}

/// Turns a refusal into a terminal outcome and leaves anything else an error (`refusalOutcome`):
/// a reason is a verdict the rest of Runhold records, while an agent shutting down says nothing
/// about the project.
fn refusal_outcome(error: Error) -> Result<Outcome, Error> {
    match error {
        Error::Refused(refusal) => Ok(Outcome::refused(&refusal)),
        Error::Failed(_) => Err(error),
    }
}
