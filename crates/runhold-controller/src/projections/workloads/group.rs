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

//! The containers that are workloads of their own: one Compose service per node, or one
//! standalone container (`containerWorkloads` and `group`).

use std::collections::HashMap;

use runhold_protocol::image;
use runhold_protocol::labels::{self, Defaults};

use super::snapshot::{Lookups, Snapshot};
use super::{
    IMAGE_UNIFORM, STATUS_EXITED, STATUS_FAILED, STATUS_PAUSED, STATUS_PENDING, STATUS_RESTARTING,
    STATUS_RUNNING, STATUS_STOPPED, TYPE_COMPOSE, TYPE_STANDALONE, Workload, add_flag,
    append_unique, apply_images, refresh,
};
use crate::compose_plan;
use crate::db::repo::containers::Container;
use crate::image::checkmodel::{self, CheckTarget, STATE_UPDATE_AVAILABLE};
use crate::image::state;
use crate::inventory::container_state::{self, Reading};
use crate::inventory::workload_id;

/// The container workloads, and the health of each Swarm service's task containers by service
/// (`containerWorkloads`). A task container is an instance of a listed service and a Compose
/// one-off a command, so neither is a workload; a task container's health is its service's.
pub(super) fn container_workloads<'snap>(
    snapshot: &'snap Snapshot,
    lookups: &Lookups<'snap>,
) -> (Vec<Workload>, HashMap<&'snap str, String>) {
    let mut groups: HashMap<String, Group> = HashMap::new();
    let mut order: Vec<String> = Vec::new();
    let mut result = Vec::new();
    let mut swarm_health: HashMap<&'snap str, String> = HashMap::new();
    for container in &snapshot.containers {
        if let Some(service_id) = container
            .swarm_service_id
            .as_deref()
            .filter(|id| !id.is_empty())
        {
            let health = swarm_health.entry(service_id).or_default();
            let worse =
                container_state::worse_health(health, container_state::live_health(container))
                    .to_owned();
            *health = worse;
            continue;
        }
        if container
            .swarm_task_id
            .as_deref()
            .is_some_and(|id| !id.is_empty())
        {
            continue;
        }
        let stored = labels::decode_null_json(container.labels.as_deref()).unwrap_or_default();
        // Docker writes `True`; matched without case since Runhold only reads it.
        if stored
            .get(labels::compose::ONE_OFF)
            .is_some_and(|value| value.eq_ignore_ascii_case("true"))
        {
            continue;
        }
        // Both labels or neither: anything can set the project label alone.
        if !is_compose_service(container) {
            let mut solo = Group::new(standalone(container), String::new());
            solo.add(container, lookups);
            result.push(solo.finish(lookups));
            continue;
        }
        let key = compose_key(container);
        let group = groups.entry(key.clone()).or_insert_with(|| {
            order.push(key);
            // Kept explicitly: orphan classification is per node, never whichever agent
            // landed first in a list.
            Group::new(
                compose(container),
                container.agent_id.clone().unwrap_or_default(),
            )
        });
        group.add(container, lookups);
    }
    // Insertion order, so the projection is deterministic before it is sorted.
    for key in order {
        if let Some(group) = groups.remove(&key) {
            result.push(group.finish(lookups));
        }
    }
    (result, swarm_health)
}

fn compose(container: &Container) -> Workload {
    let project = container.compose_project.clone().unwrap_or_default();
    let service = container.compose_service.clone().unwrap_or_default();
    Workload {
        id: workload_id::compose(
            container.agent_id.as_deref().unwrap_or_default(),
            &project,
            &service,
        ),
        kind: TYPE_COMPOSE,
        name: service,
        project,
        // When Docker created it; the collection time changes every cycle.
        created_at: container.created_at.clone().unwrap_or_default(),
        ..Workload::default()
    }
}

fn standalone(container: &Container) -> Workload {
    Workload {
        id: workload_id::standalone(
            container.agent_id.as_deref().unwrap_or_default(),
            &container.container_id,
        ),
        kind: TYPE_STANDALONE,
        name: container.name.clone(),
        created_at: container.created_at.clone().unwrap_or_default(),
        ..Workload::default()
    }
}

fn is_compose_service(container: &Container) -> bool {
    container
        .compose_project
        .as_deref()
        .is_some_and(|project| !project.is_empty())
        && container
            .compose_service
            .as_deref()
            .is_some_and(|service| !service.is_empty())
}

/// The internal grouping key (`composeKey`): with the agent, since two nodes each running a
/// project called `media` run two unrelated projects.
fn compose_key(container: &Container) -> String {
    format!(
        "{}\0{}\0{}",
        container.agent_id.as_deref().unwrap_or_default(),
        container.compose_project.as_deref().unwrap_or_default(),
        container.compose_service.as_deref().unwrap_or_default(),
    )
}

/// The containers backing one workload, and the scaffolding that decides its aggregate answers
/// (`group`).
struct Group {
    workload: Workload,
    refs: Vec<String>,
    digests: Vec<String>,
    running: i64,
    total: i64,
    failed: bool,
    /// The instances whose image the agent reported with no repo digest.
    local: i64,
    /// The instances that ended the way a deliberate stop ends one.
    stopped: i64,
    /// The first instance's labels: the declaration's, identical across replicas.
    labels: String,
    /// The node a Compose service runs on; empty for a standalone container.
    compose_agent_id: String,
    platform_seen: bool,
    /// The Docker container states in play, counted.
    states: HashMap<String, i64>,
    /// The instances folded in, whose audit rows count towards the last action.
    container_ids: Vec<String>,
}

impl Group {
    fn new(workload: Workload, compose_agent_id: String) -> Self {
        Self {
            workload,
            refs: Vec::new(),
            digests: Vec::new(),
            running: 0,
            total: 0,
            failed: false,
            local: 0,
            stopped: 0,
            labels: String::new(),
            compose_agent_id,
            platform_seen: false,
            states: HashMap::new(),
            container_ids: Vec::new(),
        }
    }

    /// Folds one container in (`add`).
    fn add(&mut self, container: &Container, lookups: &Lookups<'_>) {
        self.total += 1;
        if checkmodel::has_no_repo_digests(container) {
            self.local += 1;
        }
        self.refs.push(container.image_ref.clone());
        self.container_ids.push(container.container_id.clone());
        if self.labels.is_empty()
            && let Some(stored) = &container.labels
        {
            stored.clone_into(&mut self.labels);
        }
        // Bare: the repository prefix would make two containers on one image read as mixed.
        let digest = image::digest_of(container.image_digest.as_deref().unwrap_or_default());
        if !digest.is_empty() {
            self.digests.push(digest.to_owned());
        }
        *self.states.entry(container.status.clone()).or_default() += 1;
        let worse = container_state::worse_health(
            &self.workload.health,
            container_state::live_health(container),
        )
        .to_owned();
        self.workload.health = worse;
        // The containers list's own reading, so an OOM kill or an error exit is failed on both.
        match container_state::classify(container, "", "") {
            Reading::Running => self.running += 1,
            Reading::Failed => self.failed = true,
            Reading::Stopped => self.stopped += 1,
            Reading::Restarting
            | Reading::Paused
            | Reading::Pending
            | Reading::Complete
            | Reading::Replaced => {}
        }
        let stored = labels::decode_null_json(container.labels.as_deref()).unwrap_or_default();
        if labels::is_protected(&stored) {
            self.workload.protected = true;
        }
        if let Some(node_id) = container.node_id.as_deref().filter(|id| !id.is_empty()) {
            append_unique(&mut self.workload.nodes, &lookups.node_display(node_id));
            append_unique(&mut self.workload.node_ids, node_id);
        }
        if let Some(agent_id) = container.agent_id.as_deref() {
            append_unique(&mut self.workload.agent_ids, agent_id);
        }
        self.fold_platform(container);
    }

    /// Keeps the platform the instances agree on, empty when they do not (`foldPlatform`): a
    /// check row is keyed by platform, and the wrong one answers a different question.
    fn fold_platform(&mut self, container: &Container) {
        let platform = match (
            container.platform_os.as_deref(),
            container.platform_arch.as_deref(),
        ) {
            (Some(os), Some(arch)) if !os.is_empty() && !arch.is_empty() => format!("{os}/{arch}"),
            _ => String::new(),
        };
        if self.platform_seen && self.workload.platform != platform {
            self.workload.platform.clear();
            return;
        }
        self.platform_seen = true;
        self.workload.platform = platform;
    }

    /// The fields that need every instance folded in (`finish`).
    fn finish(mut self, lookups: &Lookups<'_>) -> Workload {
        self.workload.replicas_desired = Some(self.total);
        self.workload.replicas_running = Some(self.running);
        self.workload.status = self.status();
        let policy = labels::read(
            &labels::decode_json(&self.labels).unwrap_or_default(),
            &Defaults::default(),
        );
        self.workload.group = policy.group;
        self.workload.description = policy.description;
        let (refs, digests) = (
            std::mem::take(&mut self.refs),
            std::mem::take(&mut self.digests),
        );
        apply_images(&mut self.workload, &refs, &digests);
        self.apply_update_state(lookups);
        self.workload.stale = lookups.any_agent_offline(&self.workload.agent_ids);
        // A Compose refresh is recorded against the workload ID itself, so that key counts too.
        let mut last =
            lookups.latest_action("container", self.container_ids.iter().map(String::as_str));
        if self.workload.kind == TYPE_COMPOSE {
            last = last.max(lookups.latest_action("compose_service", [self.workload.id.as_str()]));
        }
        last.clone_into(&mut self.workload.last_action_at);
        if self.workload.stale {
            add_flag(&mut self.workload.flags, "agent-offline");
        }
        // Only the configured project model can settle this; every unprovable case is false.
        if lookups.compose_authority.as_ref().is_some_and(|authority| {
            authority.orphaned_compose_container(
                &self.compose_agent_id,
                &self.workload.project,
                &self.workload.name,
            )
        }) {
            add_flag(&mut self.workload.flags, "orphaned-compose-container");
        }
        self.apply_registry_facts(lookups);
        self.workload.refresh_blocked_reason = refresh::blocked_reason(&self.workload, lookups);
        if self.workload.refresh_blocked_reason.is_empty() && self.workload.kind == TYPE_COMPOSE {
            self.workload.refresh_command =
                refresh::compose_command(&self.workload, lookups, self.running);
        }
        self.workload
    }

    /// The check target the update state and the registry facts are read for.
    fn target(&self) -> CheckTarget {
        CheckTarget {
            id: self.workload.id.clone(),
            name: self.workload.name.clone(),
            image_ref: self.workload.image_ref.clone(),
            running_digest: self.workload.image_digest.clone(),
            labels: self.labels.clone(),
            // As the scan reads it: local only when every instance is.
            local_image: self.total > 0 && self.local == self.total,
            ..CheckTarget::default()
        }
    }

    /// Which registry the workload pulls from, and whether the check that last resolved its image
    /// needed a credential (`applyRegistryFacts`): the checks are the resolved reference's, the
    /// host the running one's, since the pull contacts the registry the container names.
    fn apply_registry_facts(&mut self, lookups: &Lookups<'_>) {
        if self.workload.image_state != IMAGE_UNIFORM || self.workload.image_ref.is_empty() {
            return;
        }
        let target = self.target();
        // A local image was pulled from no registry; another workload's check names its host.
        if target.local_image {
            return;
        }
        let resolved = state::resolved_ref_for_target(&target, &lookups.defaults);
        let Some(facts) = compose_plan::registry_facts(
            lookups.checks(&resolved),
            &self.workload.image_ref,
            &self.workload.platform,
        ) else {
            return;
        };
        self.workload.registry_host = facts.registry_host;
        self.workload.anonymously_resolved = facts.anonymously_resolved;
    }

    /// The image status from the same cached checks a Swarm service reads (`applyUpdateState`);
    /// only when every instance runs one image, since a mixed group has no single answer.
    fn apply_update_state(&mut self, lookups: &Lookups<'_>) {
        if self.workload.image_state != IMAGE_UNIFORM || self.workload.image_ref.is_empty() {
            return;
        }
        let target = self.target();
        // One resolution, two lookups: the check and release rows are keyed the same way. A local
        // image reads neither: they are a registry's answers about a pulled image of its name.
        let resolved = state::resolved_ref_for_target(&target, &lookups.defaults);
        let (check, release) = if target.local_image {
            (None, None)
        } else {
            (
                state::worst_check(lookups.checks(&resolved)),
                lookups.release(&resolved),
            )
        };
        let derived = state::derive_for_target(&target, check, release, &lookups.defaults);
        self.workload.update_state = derived.state;
        self.workload.remote_digest = check
            .and_then(|check| check.remote_digest.clone())
            .unwrap_or_default();
        self.workload.release = if target.local_image {
            None
        } else {
            refresh::release_for(release, &target.labels, &lookups.defaults)
        };
        if !derived.state.is_empty() {
            self.workload.update_decision =
                checkmodel::decision_for_state(derived.state, &derived.reason).as_str();
        }
        self.workload.update_reason = derived.reason;
        if derived.state == STATE_UPDATE_AVAILABLE {
            add_flag(&mut self.workload.flags, "image-digest-drift");
        }
    }

    /// The aggregate over the instances (`status`): each answer is something different to do,
    /// so the non-running states stay apart, and nothing running is exited, not failed.
    fn status(&self) -> &'static str {
        let count = |state: &str| self.states.get(state).copied().unwrap_or_default();
        if self.failed {
            STATUS_FAILED
        } else if self.total == 0 {
            STATUS_EXITED
        } else if count(STATUS_RESTARTING) > 0 {
            // A container Docker keeps restarting must not hide behind its siblings.
            STATUS_RESTARTING
        } else if count(STATUS_PAUSED) == self.total {
            STATUS_PAUSED
        } else if self.running == 0 && count(STATUS_EXITED) < self.total {
            STATUS_PENDING
        } else if self.running == 0 && self.stopped == self.total {
            STATUS_STOPPED
        } else if self.running == 0 {
            STATUS_EXITED
        } else if self.running < self.total {
            STATUS_PENDING
        } else {
            STATUS_RUNNING
        }
    }
}
