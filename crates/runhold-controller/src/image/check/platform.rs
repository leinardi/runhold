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

//! Per-platform resolution and the platform sets reconciliation trusts (`platform.go`).

use std::collections::{BTreeSet, HashMap, HashSet};

use runhold_protocol::image::{self, Ref};
use runhold_protocol::labels::Policy;
use runhold_protocol::platform::{self, Platform};

use super::engine::CheckOutcome;
use super::target::checkable_container;
use super::{
    CheckResult, DEFAULT_PLATFORM_ARCH, DEFAULT_PLATFORM_OS, Engine, classify_failure,
    compute_state, default_platform, is_policy_gated, policy_of_null,
};
use crate::db::repo::containers::{self, ListFilter};
use crate::db::repo::{nodes, services, tasks};
use crate::eventbus::{Event, EventType};
use crate::image::checkmodel::{self, CheckTarget};
use crate::image::registry::platform_label;

/// The desired state Swarm gives a task it is stopping or has stopped.
const SHUTDOWN: &str = "shutdown";

/// One platform a target runs, with the digest it runs there (`platformInfo`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct PlatformInfo {
    pub(super) platform: Platform,
    pub(super) running_digest: String,
}

/// A platform set as the `os/arch` strings rows are keyed by (`platformStrings`).
pub(super) fn platform_strings(infos: &[PlatformInfo]) -> Vec<String> {
    infos
        .iter()
        .map(|info| platform_label(&info.platform))
        .collect()
}

/// One resolution pass (`platformPass`).
pub(super) struct PlatformPass<'pass> {
    pub(super) target: &'pass CheckTarget,
    pub(super) policy: &'pass Policy,
    pub(super) resolve_ref: &'pass Ref,
    pub(super) infos: &'pass [PlatformInfo],
    pub(super) base: &'pass CheckResult,
    /// A platform the registry failed for persists and announces nothing.
    pub(super) keep_last_good: bool,
}

/// The payload of `registry.auth_failed`: Go's `map[string]string`, keys sorted.
#[derive(Debug, Clone, serde::Serialize)]
#[serde(rename_all = "camelCase")]
pub(crate) struct AuthFailed {
    pub(crate) image_ref: String,
    pub(crate) registry: String,
}

/// Each platform's outcome in a few words, `<platform>: <outcome>`, joined by `; `.
fn platform_outcomes(outcomes: &[(String, String)]) -> String {
    outcomes
        .iter()
        .map(|(platform, state)| {
            let said = match state.as_str() {
                checkmodel::STATE_UNKNOWN => "running digest unknown, nothing compared",
                checkmodel::STATE_UPDATE_AVAILABLE => "update available",
                checkmodel::STATE_CURRENT => "current",
                checkmodel::STATE_MONITOR => "monitor-only",
                checkmodel::STATE_LOCAL_IMAGE => "local image, nothing compared",
                other => other,
            };
            format!("{platform}: {said}")
        })
        .collect::<Vec<_>>()
        .join("; ")
}

/// The priority of an update state when platforms or workloads are folded: the most actionable
/// wins (`statePriority`). Unknown ranks above update-available, so a platform nobody could
/// compare is never masked by a sibling's update and an unknown image is never refreshed, and
/// below the registry failures, which say why nothing could be checked at all.
pub(super) fn state_priority(state: &str) -> i32 {
    match state {
        checkmodel::STATE_AUTH_FAILED
        | checkmodel::STATE_FORBIDDEN
        | checkmodel::STATE_REGISTRY_ERROR
        | checkmodel::STATE_MANIFEST_MISMATCH
        | checkmodel::STATE_NO_CREDENTIAL => 6,
        checkmodel::STATE_UNKNOWN => 5,
        checkmodel::STATE_UPDATE_AVAILABLE => 4,
        // Above current, below update-available, which has an action behind it.
        checkmodel::STATE_MAJOR_AVAILABLE => 3,
        checkmodel::STATE_CURRENT => 2,
        checkmodel::STATE_MONITOR => 1,
        // Nothing to act on: no registry copy to refresh to.
        checkmodel::STATE_PINNED
        | checkmodel::STATE_SEMVER_PINNED
        | checkmodel::STATE_LOCAL_IMAGE => 0,
        _ => -1,
    }
}

/// The union of every tracked target's platforms for one resolved reference, and whether it is
/// known complete (`platformUnion`).
#[derive(Debug, Clone, Default)]
pub(super) struct PlatformUnion {
    pub(super) platforms: HashSet<String>,
    pub(super) complete: bool,
}

/// Unions, per resolved reference, the platforms each check of a sweep wrote
/// (`platformGroupsFromOutcomes`); one outcome in doubt makes its reference incomplete. The
/// groups come back by reference, the order Go's map iteration leaves undefined.
pub(super) fn platform_groups_from_outcomes(
    outcomes: &[CheckOutcome],
) -> Vec<(String, PlatformUnion)> {
    let mut order: Vec<String> = Vec::new();
    let mut groups: HashMap<String, PlatformUnion> = HashMap::new();
    for outcome in outcomes {
        if outcome.resolved_ref.is_empty() {
            continue;
        }
        let group = groups
            .entry(outcome.resolved_ref.clone())
            .or_insert_with(|| {
                order.push(outcome.resolved_ref.clone());
                PlatformUnion {
                    platforms: HashSet::new(),
                    complete: true,
                }
            });
        if !outcome.authoritative {
            group.complete = false;
        }
        group.platforms.extend(outcome.platforms.iter().cloned());
    }
    order
        .into_iter()
        .filter_map(|resolved| groups.remove(&resolved).map(|group| (resolved, group)))
        .collect()
}

impl Engine {
    /// Persists one platform's result and announces it, reporting whether the row was written
    /// (`recordPlatform`).
    async fn record_platform(
        &self,
        pass: &PlatformPass<'_>,
        result: &CheckResult,
        platform: &str,
    ) -> bool {
        if pass.keep_last_good && !result.failure_class.is_empty() {
            tracing::warn!(
                image = %pass.target.image_ref,
                platform = %platform,
                failure_class = %result.failure_class,
                "image re-check failed; the last check stands",
            );
            return false;
        }
        let persisted = self.persist_check(result, platform).await;
        if let Some(bus) = &self.bus {
            bus.publish(&Event::new(EventType::ImageCheckCompleted, result.clone()));
            if result.failure_class == checkmodel::FAILURE_CLASS_AUTH {
                bus.publish(&Event::new(
                    EventType::RegistryAuthFailed,
                    AuthFailed {
                        image_ref: pass.target.image_ref.clone(),
                        registry: pass.resolve_ref.registry.clone(),
                    },
                ));
            }
        }
        persisted.is_ok()
    }

    /// Resolves and persists every platform of `pass`, folding the worst into the aggregate,
    /// and reports whether every row was written (`resolvePlatforms`).
    pub(super) async fn resolve_platforms(&self, pass: &PlatformPass<'_>) -> (CheckResult, bool) {
        let mut aggregate = pass.base.clone();
        aggregate.update_state.clear();
        let mut all_persisted = true;
        let mut outcomes: Vec<(String, String)> = Vec::with_capacity(pass.infos.len());
        for info in pass.infos {
            let mut result = pass.base.clone();
            result.platform = platform_label(&info.platform);
            match self
                .registry
                .resolve_digest(pass.resolve_ref, &info.platform)
                .await
            {
                Err(error) => {
                    let class = classify_failure(&error);
                    class.clone_into(&mut result.failure_class);
                    result.failure_detail = error.to_string();
                    checkmodel::failure_state(class).clone_into(&mut result.update_state);
                    result.reason = checkmodel::failure_reason(class, &pass.resolve_ref.registry);
                }
                Ok(remote) => {
                    // The platform's own running digest, else the target's.
                    let running = if info.running_digest.is_empty() {
                        pass.target.running_digest.as_str()
                    } else {
                        info.running_digest.as_str()
                    };
                    let (state, reason) =
                        compute_state(pass.policy, running, &remote, &pass.target.image_ref);
                    result.update_state = state;
                    result.reason = reason;
                    result.remote_digest = remote.digest;
                    result.index_digest = remote.index_digest;
                    result.anonymous = remote.anonymous;
                    result.size_bytes = remote.size_bytes;
                }
            }
            if !self
                .record_platform(pass, &result, &platform_label(&info.platform))
                .await
            {
                all_persisted = false;
            }
            outcomes.push((result.platform.clone(), result.update_state.clone()));
            if state_priority(&result.update_state) > state_priority(&aggregate.update_state) {
                aggregate.update_state.clone_from(&result.update_state);
                aggregate.platform.clone_from(&result.platform);
                aggregate.remote_digest.clone_from(&result.remote_digest);
                aggregate.index_digest.clone_from(&result.index_digest);
                aggregate.anonymous = result.anonymous;
                // The size travels with the digest it belongs to.
                aggregate.size_bytes = result.size_bytes;
                aggregate.failure_class.clone_from(&result.failure_class);
                aggregate.failure_detail.clone_from(&result.failure_detail);
                aggregate.reason.clone_from(&result.reason);
            }
        }
        // An unknown platform outranks a sibling's update, so the reason names every platform's own
        // outcome: a real update elsewhere is still said, beside what could not be compared.
        if aggregate.update_state == checkmodel::STATE_UNKNOWN && outcomes.len() > 1 {
            aggregate.reason = platform_outcomes(&outcomes);
        }
        aggregate.decision = Some(checkmodel::decision_for_state(
            &aggregate.update_state,
            &aggregate.reason,
        ));
        (aggregate, all_persisted)
    }

    /// The platform set to check a target against, and whether it is authoritative
    /// (`platformsFor`): a target's own platforms as given, else inferred from its tasks, else
    /// the default platform, never authoritative.
    pub(super) async fn platforms_for(&self, target: &CheckTarget) -> (Vec<PlatformInfo>, bool) {
        if !target.platforms.is_empty() {
            let infos = target
                .platforms
                .iter()
                .map(|supplied| PlatformInfo {
                    platform: supplied.platform.clone(),
                    running_digest: supplied.running_digest.clone(),
                })
                .collect();
            return (infos, target.platforms_complete);
        }
        match self.infer_platforms(&target.id).await {
            Ok(inferred) => inferred,
            Err(error) => {
                tracing::warn!(
                    service = %target.id,
                    err = %error,
                    "platform inference failed; using default",
                );
                let fallback = PlatformInfo {
                    platform: Platform {
                        os: DEFAULT_PLATFORM_OS.to_owned(),
                        arch: DEFAULT_PLATFORM_ARCH.to_owned(),
                        variant: String::new(),
                    },
                    running_digest: target.running_digest.clone(),
                };
                (vec![fallback], false)
            }
        }
    }

    /// The platforms a service runs, from its current tasks and their nodes, and whether every
    /// task was resolved to one (`inferPlatforms`).
    pub(super) async fn infer_platforms(
        &self,
        service_id: &str,
    ) -> Result<(Vec<PlatformInfo>, bool), String> {
        let mut tasks = tasks::list_current_tasks_by_service(&self.db, service_id)
            .await
            .map_err(|error| {
                format!(
                    "list tasks for service {}: {error}",
                    runhold_protocol::go_text::quote(service_id)
                )
            })?;
        // A platform takes the digest of the first task seen on it, so a task Swarm still runs
        // goes ahead of one it is shutting down: a node or slot left with only an old task must
        // not decide the digest a live task on the same platform runs. The sort is stable, so
        // the query's order holds within each half.
        tasks.sort_by_key(|task| task.desired_state == SHUTDOWN);
        let mut seen = HashSet::new();
        let mut complete = true;
        let mut infos = Vec::new();
        for task in &tasks {
            let Some(node_id) = task.node_id.as_deref().filter(|id| !id.is_empty()) else {
                complete = false;
                continue;
            };
            let Ok(Some(node)) = nodes::get_node_by_id(&self.db, node_id).await else {
                complete = false;
                continue;
            };
            if node.os.is_empty() || node.arch.is_empty() {
                complete = false;
                continue;
            }
            // x86_64 and amd64 are one platform; only the OCI spelling matches an index entry.
            let normalized = platform::normalize(&node.os, &node.arch);
            if !seen.insert(platform_label(&normalized)) {
                continue;
            }
            infos.push(PlatformInfo {
                platform: normalized,
                running_digest: task.image_digest.clone().unwrap_or_default(),
            });
        }
        if infos.is_empty() {
            return Err(format!(
                "no running tasks with node platform data for service {}",
                runhold_protocol::go_text::quote(service_id)
            ));
        }
        Ok((infos, complete))
    }

    /// Unions the platforms of every container target resolving to `resolved_ref` into
    /// `shared`, and reports whether that set can be trusted (`addComposePlatforms`).
    async fn add_compose_platforms(
        &self,
        resolved_ref: &str,
        shared: &mut BTreeSet<String>,
    ) -> bool {
        let containers = match containers::list_containers(&self.db, ListFilter::All).await {
            Ok(containers) => containers,
            Err(error) => {
                tracing::warn!(
                    image = %resolved_ref,
                    err = %error,
                    "list containers for platform reconciliation failed",
                );
                return false;
            }
        };
        let mut complete = true;
        for container in containers.iter().filter(|row| checkable_container(row)) {
            let target = CheckTarget::from_container(container);
            // A local image is checked against no registry, so it keeps no platform's row alive.
            if target.local_image {
                continue;
            }
            let Ok(parsed) = image::parse(&target.image_ref) else {
                if target.image_ref == resolved_ref {
                    complete = false;
                }
                continue;
            };
            let policy = policy_of_null(container.labels.as_deref(), &self.defaults);
            let (other_resolve_ref, other_resolved) =
                checkmodel::determine_resolve_ref_for_target(&target, &policy, parsed);
            if other_resolved != resolved_ref {
                continue;
            }
            if is_policy_gated(&other_resolve_ref, &policy) {
                shared.insert(default_platform());
                continue;
            }
            if target.platforms.is_empty() || !target.platforms_complete {
                shared.insert(default_platform());
                complete = false;
                continue;
            }
            for supplied in &target.platforms {
                shared.insert(platform_label(&supplied.platform));
            }
        }
        complete
    }

    /// The union of the platforms every other tracked target resolving to `resolved_ref` runs,
    /// and whether discovery was complete (`sharedResolvedRefPlatforms`).
    pub(super) async fn shared_resolved_ref_platforms(
        &self,
        exclude_service_id: &str,
        resolved_ref: &str,
    ) -> (BTreeSet<String>, bool) {
        let mut shared = BTreeSet::new();
        let svcs = match services::list_services(&self.db).await {
            Ok(svcs) => svcs,
            Err(error) => {
                tracing::warn!(
                    image = %resolved_ref,
                    err = %error,
                    "list services for platform reconciliation failed",
                );
                return (shared, false);
            }
        };
        let mut complete = self.add_compose_platforms(resolved_ref, &mut shared).await;
        for other in svcs
            .iter()
            .filter(|svc| svc.service_id != exclude_service_id)
        {
            let Ok(parsed) = image::parse(&other.image_ref) else {
                if other.image_ref == resolved_ref {
                    complete = false;
                }
                continue;
            };
            let policy = policy_of_null(other.labels.as_deref(), &self.defaults);
            let (other_resolve_ref, other_resolved) =
                checkmodel::determine_resolve_ref(other, &policy, parsed);
            if other_resolved != resolved_ref {
                continue;
            }
            // A gated sibling's one row is the default platform's, whatever it runs.
            if is_policy_gated(&other_resolve_ref, &policy) {
                shared.insert(default_platform());
                continue;
            }
            match self.infer_platforms(&other.service_id).await {
                Ok((infos, other_complete)) => {
                    if !other_complete {
                        complete = false;
                    }
                    shared.extend(infos.iter().map(|info| platform_label(&info.platform)));
                }
                Err(_) => complete = false,
            }
        }
        (shared, complete)
    }
}
