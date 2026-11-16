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

//! How the agent looks at the node after `up` and names what it sees (Go's `postcondition.go`).

use std::collections::BTreeMap;
use std::time::Duration;

use futures_util::future::BoxFuture;
use runhold_docker::{CallContext, Client, ContainerHealth, ContainerInfo};
use runhold_protocol::image;
use runhold_protocol::labels::compose;
use tokio::time::Instant;

use super::instances::{STATUS_RUNNING, container_number};
use super::outcome::{Cause, Determination};
use super::preflight::{Facts, Target, label};
use super::resources::{ResourceSnapshot, snapshot_from};
use crate::engine::Failure;

/// How long the agent watches the node after `up` before deciding it cannot say what happened
/// (`PostconditionWait`): the quiescence window plus room for instances to come back and a
/// healthcheck's first probes to run. The second rung of the deadline ladder.
pub const POSTCONDITION_WAIT: Duration = Duration::from_mins(2);

/// How often the node is re-observed while waiting for the instances to come back
/// (`settleInterval`).
pub const SETTLE_INTERVAL: Duration = Duration::from_secs(2);

/// Docker's healthcheck states: `starting` is neither a pass nor a failure, and the one state
/// worth waiting out.
const HEALTH_STARTING: &str = "starting";
const HEALTH_HEALTHY: &str = "healthy";
const HEALTH_UNHEALTHY: &str = "unhealthy";

/// What a [`Node`] answers.
pub type Answer<'call, T> = BoxFuture<'call, Result<T, Failure>>;

/// How the refresh looks at the world (Go's `Node`): what is on this engine now, and the one
/// question a list response cannot answer, whether an instance came back.
///
/// The agent wires [`runhold_docker::Client`]; tests wire a fake, so every branch of the outcome
/// matrix is reachable without a daemon.
pub trait Node: Send + Sync {
    /// The engine's current containers, networks and volumes, read at one moment.
    fn observe<'call>(&'call self, cx: &'call CallContext) -> Answer<'call, Facts>;
    /// One container's healthcheck state; only asked of the target service's containers.
    fn health<'call>(
        &'call self,
        cx: &'call CallContext,
        container_id: &'call str,
    ) -> Answer<'call, ContainerHealth>;
}

impl Node for Client {
    /// Go's `observeEngine`: the containers, networks and volumes, each failure named.
    fn observe<'call>(&'call self, cx: &'call CallContext) -> Answer<'call, Facts> {
        Box::pin(async move {
            let containers = self
                .list_containers(cx)
                .await
                .map_err(|error| Failure::new(error.kind(), format!("list containers: {error}")))?;
            let networks = self
                .list_networks(cx)
                .await
                .map_err(|error| Failure::new(error.kind(), format!("list networks: {error}")))?;
            let volumes = self
                .list_volumes(cx)
                .await
                .map_err(|error| Failure::new(error.kind(), format!("list volumes: {error}")))?;
            Ok(Facts {
                containers,
                networks,
                volumes,
            })
        })
    }

    fn health<'call>(
        &'call self,
        cx: &'call CallContext,
        container_id: &'call str,
    ) -> Answer<'call, ContainerHealth> {
        Box::pin(async move {
            self.inspect_container_health(cx, container_id)
                .await
                .map_err(|error| {
                    Failure::new(error.kind(), format!("inspect container health: {error}"))
                })
        })
    }
}

/// What one instance of the service looks like after `up` (Go's `InstanceOutcome`).
///
/// Refreshed and settled fail separately: an instance can come back on a new digest and never
/// become healthy, or be healthy on the digest it already had.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct InstanceOutcome {
    /// The container.
    pub container_id: String,
    /// Compose's own container number, which ties an instance to the one it replaced (IDs do not
    /// survive a recreate); 0 when it carries none.
    pub number: i64,
    /// The reference it runs.
    pub image_ref: String,
    /// The digest observed now, never the one expected.
    pub digest: String,
    /// Whether its digest moved away from what it was before `up`.
    pub refreshed: bool,
    /// Whether it came back: running, and healthy where a healthcheck exists.
    pub settled: bool,
    /// Docker's own health status, empty when no healthcheck is declared.
    pub health: String,
}

/// Everything about the target the postcondition compares against (`beforeState`).
#[derive(Clone, Debug, Default)]
pub(super) struct BeforeState {
    pub(super) scale: usize,
    pub(super) image_ref: String,
    /// The digest each instance ran before the command, by Compose container number.
    pub(super) digests: BTreeMap<i64, String>,
    pub(super) resources: ResourceSnapshot,
}

/// What the agent observed after `up`, reduced to a determination (Go's `Postcondition`).
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Postcondition {
    /// What happened.
    pub determination: Determination,
    /// Why, when it was not a plain refresh or no-op.
    pub cause: Option<Cause>,
    /// The per-instance observations.
    pub instances: Vec<InstanceOutcome>,
    /// The digest every instance agreed on, empty otherwise: a single value would be a claim
    /// about instances that do not share one.
    pub digest: String,
}

impl Postcondition {
    fn of(determination: Determination, cause: Cause, instances: Vec<InstanceOutcome>) -> Self {
        Self {
            determination,
            cause: Some(cause),
            instances,
            digest: String::new(),
        }
    }
}

/// How long the postcondition watches, and how often (Go's `Wait` and `Poll` overrides).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(super) struct Watch {
    pub(super) wait: Duration,
    pub(super) poll: Duration,
}

/// Observes the node after `up` and names what it sees (`verify`).
///
/// The checks run in order of severity: a project resource created, deleted or replaced is an
/// unauthorized change even if every instance came back perfectly.
pub(super) async fn verify(
    cx: &CallContext,
    node: &dyn Node,
    target: &Target,
    before: &BeforeState,
    watch: Watch,
) -> Postcondition {
    let Some((facts, instances)) = wait_for_instances(cx, node, target, before.scale, watch).await
    else {
        // Nothing could be observed at all: the operation's effect is unknown, which is not a
        // failure verdict.
        return Postcondition::of(
            Determination::Unevaluated,
            Cause::NodeUnobservable,
            Vec::new(),
        );
    };
    let after = snapshot_from(&facts, &target.project, &before.resources);
    if let Some(cause) = before.resources.changed(&after) {
        return Postcondition::of(Determination::Unauthorized, cause, Vec::new());
    }
    if instances.len() > before.scale {
        // `up` was asked for exactly the observed count: a larger one is a scale change nobody
        // authorized.
        return Postcondition::of(
            Determination::Unauthorized,
            Cause::InstanceCountChanged,
            instances,
        );
    }
    if instances.len() < before.scale {
        // An instance missing at the end of the wait cannot be judged: gone, or about to be
        // recreated by work the daemon has not finished.
        return Postcondition::of(
            Determination::Unevaluated,
            Cause::InstancesMissing,
            instances,
        );
    }
    classify_instances(before, instances)
}

/// Turns the per-instance observations into one determination (`classifyInstances`). A digest
/// that cannot be read on either side is unevaluated, never unchanged.
fn classify_instances(before: &BeforeState, mut instances: Vec<InstanceOutcome>) -> Postcondition {
    let (mut refreshed, mut stale) = (0, 0);
    for index in 0..instances.len() {
        let Some(instance) = instances.get_mut(index) else {
            continue;
        };
        let previous = before
            .digests
            .get(&instance.number)
            .map_or("", String::as_str);
        if previous.is_empty() || instance.digest.is_empty() {
            return Postcondition::of(
                Determination::Unevaluated,
                Cause::DigestUnobservable,
                instances,
            );
        }
        if !same_base_reference(&before.image_ref, &instance.image_ref) {
            return Postcondition::of(
                Determination::Unauthorized,
                Cause::ImageReferenceChanged,
                instances,
            );
        }
        instance.refreshed = instance.digest != previous;
        // An instance that did not come back counts as neither refreshed nor unchanged.
        if instance.settled {
            if instance.refreshed {
                refreshed += 1;
            } else {
                stale += 1;
            }
        }
    }
    let total = instances.len();
    let digest = consensus_digest(&instances);
    let (determination, cause) = if refreshed == total {
        (Determination::Refreshed, None)
    } else if stale == total {
        (Determination::Unchanged, None)
    } else {
        (Determination::Mixed, Some(Cause::InstancesDiffer))
    };
    Postcondition {
        determination,
        cause,
        instances,
        digest,
    }
}

/// Whether two references name the same repository and tag (`sameBaseReference`); the digest is
/// deliberately not compared.
fn same_base_reference(before: &str, after: &str) -> bool {
    let (Ok(first), Ok(second)) = (image::parse(before), image::parse(after)) else {
        return false;
    };
    first.registry == second.registry
        && first.repository == second.repository
        && first.tag == second.tag
}

/// The digest every instance runs, or empty when they do not all run one (`consensusDigest`).
fn consensus_digest(instances: &[InstanceOutcome]) -> String {
    let Some(first) = instances.first() else {
        return String::new();
    };
    if instances
        .iter()
        .all(|instance| instance.digest == first.digest)
    {
        first.digest.clone()
    } else {
        String::new()
    }
}

/// Polls until the service's instances have come back, or the wait runs out
/// (`waitForInstances`); answers the last successful observation, `None` when there was none.
///
/// "Come back" is exactly the frozen count, all running, none still starting a healthcheck. An
/// unhealthy instance ends the wait: it is an observation, and waiting for it to change would
/// turn a fact Runhold can report into an unknown it cannot.
async fn wait_for_instances(
    cx: &CallContext,
    node: &dyn Node,
    target: &Target,
    scale: usize,
    watch: Watch,
) -> Option<(Facts, Vec<InstanceOutcome>)> {
    let wait = non_zero(watch.wait, POSTCONDITION_WAIT);
    let poll = non_zero(watch.poll, SETTLE_INTERVAL);
    let deadline = Instant::now() + wait;
    let mut last = None;
    loop {
        if let Ok(facts) = node.observe(cx).await {
            let instances = observe_instances(cx, node, &facts, target).await;
            let back = instances.len() == scale && all_back(&instances);
            last = Some((facts, instances));
            if back {
                return last;
            }
        }
        if Instant::now() >= deadline {
            return last;
        }
        tokio::select! {
            _ = cx.done() => return last,
            () = tokio::time::sleep(poll) => {}
        }
    }
}

fn non_zero(value: Duration, default: Duration) -> Duration {
    if value.is_zero() { default } else { value }
}

/// Whether every instance reached a state worth judging (`allBack`): running, and past the
/// starting phase of its healthcheck if it has one.
fn all_back(instances: &[InstanceOutcome]) -> bool {
    instances.iter().all(|instance| {
        instance.health != HEALTH_STARTING
            && (instance.settled || instance.health == HEALTH_UNHEALTHY)
    })
}

/// The target service's containers as per-instance observations, sorted by number then ID
/// (`observeInstances`).
async fn observe_instances(
    cx: &CallContext,
    node: &dyn Node,
    facts: &Facts,
    target: &Target,
) -> Vec<InstanceOutcome> {
    let mut instances = Vec::with_capacity(facts.containers.len());
    for cont in &facts.containers {
        let labels = cont.labels.as_ref();
        if !cont.swarm_task_id.is_empty()
            || !cont.swarm_service_id.is_empty()
            || label(labels, compose::PROJECT) != target.project
            || label(labels, compose::SERVICE) != target.service
            || label(labels, compose::ONE_OFF).eq_ignore_ascii_case("true")
        {
            continue;
        }
        instances.push(observe_instance(cx, node, cont).await);
    }
    instances.sort_by(|first, second| {
        first
            .number
            .cmp(&second.number)
            .then_with(|| first.container_id.cmp(&second.container_id))
    });
    instances
}

/// One container's observation (`observeInstance`). Health is asked per container, since list
/// responses do not carry it; a health that cannot be read leaves the instance unsettled, since an
/// unanswered question is not an affirmative answer.
async fn observe_instance(
    cx: &CallContext,
    node: &dyn Node,
    cont: &ContainerInfo,
) -> InstanceOutcome {
    let mut instance = InstanceOutcome {
        container_id: cont.container_id.clone(),
        number: container_number(label(cont.labels.as_ref(), compose::CONTAINER_NUMBER))
            .unwrap_or(0),
        image_ref: cont.image_ref.clone(),
        digest: cont.image_digest.clone(),
        ..InstanceOutcome::default()
    };
    if cont.status != STATUS_RUNNING {
        return instance;
    }
    let Ok(health) = node.health(cx, &cont.container_id).await else {
        return instance;
    };
    instance.settled = health.running && (!health.configured || health.status == HEALTH_HEALTHY);
    instance.health = health.status;
    instance
}
