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

//! The workloads an image scan checks beside the Swarm services (`scan.go`), and the Compose
//! grouping they are drawn with (`compose.go`'s `composeTarget`, `composeTargets` and `fold`).
//! Compose refresh, which acts on the same groups, is M5 phase 10's.

#[cfg(test)]
mod tests;

use std::collections::HashMap;

use runhold_protocol::image::digest_of;
use runhold_protocol::platform::Platform;

use super::model::TargetRef;
use super::refresh::{EvaluateError, Evaluation};
use super::report::{RESULT_FAILED, RESULT_SKIPPED, TargetResult};
use crate::audit::TargetType;
use crate::db::repo::containers::Container;
use crate::image::check::{is_backing, names_no_repository};
use crate::image::checkmodel::{self, CheckTarget, TargetPlatform};
use crate::inventory::workload_id;

/// A scanned workload whose instances disagree (`scanSkipMixed`).
pub const SCAN_SKIP_MIXED: &str =
    "skipped: the instances run different images; there is no single digest to compare";
/// A scanned workload whose reference names no repository (`scanSkipNoRepository`).
pub const SCAN_SKIP_NO_REPOSITORY: &str =
    "skipped: the image names no registry repository to check";

const STATUS_RUNNING: &str = "running";

/// One Compose service on one agent (`composeTarget`), grouped from its containers.
#[derive(Debug, Clone)]
pub struct ComposeTarget<'rows> {
    /// The agent that reports it.
    pub agent_id: String,
    /// Its project.
    pub project: String,
    /// Its service.
    pub service: String,
    /// Its workload ID.
    pub id: String,
    /// The running containers, which `up` is pinned to.
    pub instances: Vec<&'rows Container>,
    /// Every container backing it, stopped ones included: the set the fold reads.
    pub backing: Vec<&'rows Container>,
    /// The reference every container runs.
    pub image_ref: String,
    /// The digest every container runs.
    pub image_digest: String,
    /// `os/arch` when every container agrees, empty otherwise.
    pub platform: String,
    /// Whether the containers disagree about the reference or the digest.
    pub mixed: bool,
    /// How many of its containers are not running.
    pub stopped: usize,
    /// The labels of the first container that reported any.
    pub labels: String,
}

/// The fleet's Compose containers grouped by (agent, project, service), ordered by workload ID
/// (`composeTargets`): two nodes each running a project called "media" run two projects.
#[must_use]
pub fn compose_targets(containers: &[Container]) -> Vec<ComposeTarget<'_>> {
    let mut backing: HashMap<(&str, &str, &str), Vec<&Container>> = HashMap::new();
    let mut order = Vec::new();
    for container in containers {
        let (Some(agent), Some(project), Some(service)) = (
            container.agent_id.as_deref(),
            container
                .compose_project
                .as_deref()
                .filter(|text| !text.is_empty()),
            container
                .compose_service
                .as_deref()
                .filter(|text| !text.is_empty()),
        ) else {
            continue;
        };
        if !is_backing(container) {
            continue;
        }
        let key = (agent, project, service);
        let group = backing.entry(key).or_insert_with(|| {
            order.push(key);
            Vec::new()
        });
        group.push(container);
    }
    let mut targets: Vec<ComposeTarget<'_>> = order
        .into_iter()
        .map(|key @ (agent, project, service)| {
            let backing = backing.remove(&key).unwrap_or_default();
            let instances = backing
                .iter()
                .copied()
                .filter(|container| container.status == STATUS_RUNNING)
                .collect();
            let mut target = ComposeTarget {
                agent_id: agent.to_owned(),
                project: project.to_owned(),
                service: service.to_owned(),
                id: workload_id::compose(agent, project, service),
                instances,
                backing,
                image_ref: String::new(),
                image_digest: String::new(),
                platform: String::new(),
                mixed: false,
                stopped: 0,
                labels: String::new(),
            };
            target.fold();
            target
        })
        .collect();
    targets.sort_by(|first, second| first.id.cmp(&second.id));
    targets
}

impl ComposeTarget<'_> {
    /// Reduces the backing containers to what they agree on (`fold`).
    fn fold(&mut self) {
        self.stopped = self.backing.len() - self.instances.len();
        for container in &self.backing {
            let platform = match (&container.platform_os, &container.platform_arch) {
                (Some(os), Some(arch)) => format!("{os}/{arch}"),
                _ => String::new(),
            };
            let digest = container.image_digest.clone().unwrap_or_default();
            // From whichever container has them: the engine reports none for some, and a seed
            // without labels would leave the policy unread.
            if self.labels.is_empty()
                && let Some(labels) = &container.labels
            {
                labels.clone_into(&mut self.labels);
            }
            // Seeded on an empty reference, as Go is, so a container reporting none seeds again.
            if self.image_ref.is_empty() {
                container.image_ref.clone_into(&mut self.image_ref);
                self.image_digest = digest;
                self.platform = platform;
                continue;
            }
            if self.image_ref != container.image_ref || self.image_digest != digest {
                self.mixed = true;
            }
            if self.platform != platform {
                self.platform.clear();
            }
        }
    }

    /// Its audit identity (`composeTargetRef`).
    #[must_use]
    pub fn target_ref(&self) -> TargetRef {
        TargetRef {
            target_type: TargetType::ComposeService,
            id: self.id.clone(),
            name: format!("{}/{}", self.project, self.service),
        }
    }

    /// The node its first running instance is on (`composeNode`).
    #[must_use]
    pub fn node(&self) -> String {
        self.instances
            .first()
            .map(|container| node_of(container))
            .unwrap_or_default()
    }

    /// The node its containers run on, a running one asked first (`composeBackingNode`).
    #[must_use]
    pub fn backing_node(&self) -> String {
        let node = self.node();
        if !node.is_empty() {
            return node;
        }
        self.backing
            .first()
            .map(|container| node_of(container))
            .unwrap_or_default()
    }

    /// What the registry is asked about it (`composeCheckTarget`).
    #[must_use]
    pub fn check_target(&self) -> CheckTarget {
        CheckTarget {
            id: self.id.clone(),
            name: format!("{}/{}", self.project, self.service),
            image_ref: self.image_ref.clone(),
            running_digest: digest_of(&self.image_digest).to_owned(),
            labels: self.labels.clone(),
            // Every backing container, stopped ones too: one pulled instance is enough for the
            // registry to hold the image.
            local_image: checkmodel::all_local(self.backing.iter().copied()),
            ..CheckTarget::default()
        }
    }
}

/// A container's node, empty off Swarm (`nodeOf`).
#[must_use]
pub fn node_of(container: &Container) -> String {
    container.node_id.clone().unwrap_or_default()
}

/// A workload the scan checks that is no Swarm service (`scanWorkload`).
#[derive(Debug, Clone)]
pub struct ScanWorkload {
    /// Its audit identity.
    pub target: TargetRef,
    /// The agent that reports it, which resolves the job's target nodes.
    pub agent_id: String,
    /// The Swarm node its container runs on, empty off Swarm.
    pub node: String,
    /// Its reference.
    pub image_ref: String,
    /// The bare digest it runs.
    pub digest: String,
    /// What the registry is asked; unused when `skip` is set.
    pub check: CheckTarget,
    /// Why it is reported without a check.
    pub skip: &'static str,
}

/// Every workload that is no Swarm service, drawn as the workloads projection draws them
/// (`scanWorkloads`): one per Compose service, then every standalone container.
#[must_use]
pub fn scan_workloads(containers: &[Container]) -> Vec<ScanWorkload> {
    let mut workloads: Vec<ScanWorkload> = compose_targets(containers)
        .iter()
        .map(compose_scan_workload)
        .collect();
    workloads.extend(
        containers
            .iter()
            .filter(|container| is_standalone(container))
            .map(standalone_scan_workload),
    );
    workloads
}

/// Whether a container is a workload of its own (`isStandalone`): both Compose labels or neither.
fn is_standalone(container: &Container) -> bool {
    let empty = |value: &Option<String>| value.as_deref().unwrap_or_default().is_empty();
    is_backing(container)
        && (empty(&container.compose_project) || empty(&container.compose_service))
}

fn compose_scan_workload(target: &ComposeTarget<'_>) -> ScanWorkload {
    let mut workload = ScanWorkload {
        target: target.target_ref(),
        agent_id: target.agent_id.clone(),
        node: target.backing_node(),
        image_ref: target.image_ref.clone(),
        digest: digest_of(&target.image_digest).to_owned(),
        check: CheckTarget::default(),
        skip: "",
    };
    if target.mixed {
        workload.skip = SCAN_SKIP_MIXED;
    } else if target
        .backing
        .iter()
        .any(|container| names_no_repository(container))
    {
        workload.skip = SCAN_SKIP_NO_REPOSITORY;
    } else {
        workload.check = target.check_target();
        (workload.check.platforms, workload.check.platforms_complete) =
            backing_platforms(&target.backing);
    }
    workload
}

/// The platforms a Compose service's containers run, each once, and whether every container
/// reported one (`backingPlatforms`).
fn backing_platforms(backing: &[&Container]) -> (Vec<TargetPlatform>, bool) {
    let mut platforms = Vec::new();
    let mut seen: Vec<Platform> = Vec::new();
    let mut complete = true;
    for container in backing {
        let os = container.platform_os.as_deref().unwrap_or_default();
        let arch = container.platform_arch.as_deref().unwrap_or_default();
        if os.is_empty() || arch.is_empty() {
            complete = false;
            continue;
        }
        let platform = Platform {
            os: os.to_owned(),
            arch: arch.to_owned(),
            variant: String::new(),
        };
        if seen.contains(&platform) {
            continue;
        }
        seen.push(platform.clone());
        platforms.push(TargetPlatform {
            platform,
            running_digest: digest_of(container.image_digest.as_deref().unwrap_or_default())
                .to_owned(),
        });
    }
    let complete = complete && !platforms.is_empty();
    (platforms, complete)
}

fn standalone_scan_workload(container: &Container) -> ScanWorkload {
    let mut workload = ScanWorkload {
        target: TargetRef {
            target_type: TargetType::Container,
            id: container.container_id.clone(),
            name: container.name.clone(),
        },
        agent_id: container.agent_id.clone().unwrap_or_default(),
        node: node_of(container),
        image_ref: container.image_ref.clone(),
        digest: digest_of(container.image_digest.as_deref().unwrap_or_default()).to_owned(),
        check: CheckTarget::default(),
        skip: "",
    };
    if names_no_repository(container) {
        workload.skip = SCAN_SKIP_NO_REPOSITORY;
    } else {
        workload.check = CheckTarget::from_container(container);
    }
    workload
}

/// One scanned workload's line (`scanLine`): why it went unchecked, or what its check found.
#[must_use]
pub fn scan_line(
    workload: &ScanWorkload,
    evaluation: Option<&Result<Evaluation, EvaluateError>>,
) -> TargetResult {
    let mut line = TargetResult::new(&workload.target, &workload.image_ref);
    workload.node.clone_into(&mut line.node);
    workload.digest.clone_into(&mut line.old_digest);
    match evaluation {
        None => {
            RESULT_SKIPPED.clone_into(&mut line.result);
            workload.skip.clone_into(&mut line.detail);
        }
        Some(Err(error)) => {
            RESULT_FAILED.clone_into(&mut line.result);
            line.detail = error.to_string();
        }
        Some(Ok(evaluation)) => {
            // A scan is a preview: its skips are never audited.
            let _skip = super::runner::evaluation_line(evaluation, &mut line);
        }
    }
    line
}
