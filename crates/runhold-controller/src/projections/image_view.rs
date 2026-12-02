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

//! The tracked-image aggregate the images endpoints serve (`api/imageview`): one row per base
//! reference across services and containers, with the check data, update state, release answer
//! and per-node platforms folded onto it. The per-workload state comes from [`crate::image::state`],
//! the derivation the services and workloads surfaces use.

mod check_data;
#[cfg(test)]
mod tests;

use std::collections::{BTreeMap, HashMap, HashSet};

use runhold_protocol::image;
use runhold_protocol::labels::{self, Defaults, Policy};
use runhold_protocol::platform;
use serde::Serialize;
use sqlx::SqlitePool;

use self::check_data::{apply_check_data, set_node_sizes};
use crate::api::common;
use crate::db::repo::containers::{self, Container, ListFilter};
use crate::db::repo::image_checks::{self, ImageCheck};
use crate::db::repo::image_release_checks::{self, ImageReleaseCheck};
use crate::db::repo::services::{self, Service};
use crate::db::repo::{nodes, tasks};
use crate::image::check::{is_backing, names_no_repository};
use crate::image::checkmodel::{self, CheckTarget};
use crate::image::registry::platform_label;
use crate::image::state;
use crate::inventory::consumers::ConsumerType;
use crate::projections::consumer_view::Consumer;
use crate::projections::release_view::{self, ReleaseJson};

/// A node running a row's image, with the platform and digest it runs (`NodePlatformJSON`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct NodePlatformJson {
    /// The node.
    pub node_id: String,
    /// Its platform in a check row's spelling.
    pub platform: String,
    /// The digest its task runs.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub digest: String,
    /// The size of the image built for this node's platform, when a check sized it.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub size_bytes: Option<i64>,
}

/// One tracked-image row (`ImageJSON`, the spec's `TrackedImage`).
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ImageJson {
    /// The base reference, the row's key.
    pub image_ref: String,
    /// Its registry.
    pub registry: String,
    /// Its repository.
    pub repository: String,
    /// Its tag.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub tag: Option<String>,
    /// The digest the winning workload runs.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub running_digest: Option<String>,
    /// The latest successful resolution's digest.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub remote_digest: Option<String>,
    /// Its index digest.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub index_digest: Option<String>,
    /// The checked platforms; never null.
    pub platforms: Vec<String>,
    /// The nodes running it; never null.
    pub nodes: Vec<NodePlatformJson>,
    /// The folded update state.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub update_state: Option<String>,
    /// Where the winner's policy came from.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub policy_source: Option<String>,
    /// The decision the state implies.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub decision: Option<String>,
    /// The winner's reason.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub reason: Option<String>,
    /// The latest attempt's failure class.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub failure_class: Option<String>,
    /// Its detail.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub failure_detail: Option<String>,
    /// The latest attempt.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub last_check_at: Option<String>,
    /// The latest success.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub last_success_at: Option<String>,
    /// Whether that success matched no credential.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub anonymous: Option<bool>,
    /// The size behind the reported digest; absent when unknown.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub size_bytes: Option<i64>,
    /// The release answer, folded across the row's users.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub release: Option<ReleaseJson>,
    /// The services running it.
    pub used_by_services: Vec<String>,
    /// The containers running it, a service's task containers left out.
    pub used_by_containers: Vec<String>,
    /// Both, by name, services first.
    pub used_by: Vec<Consumer>,
}

/// Why the list could not be built (the reads it makes, in Go's words).
#[derive(Debug, thiserror::Error)]
pub enum ListError {
    /// One read failed.
    #[error("{what}: {source}")]
    Read {
        /// Go's context.
        what: &'static str,
        /// What SQLite answered.
        #[source]
        source: sqlx::Error,
    },
}

fn read(what: &'static str) -> impl FnOnce(sqlx::Error) -> ListError {
    move |source| ListError::Read { what, source }
}

/// One aggregate row per base reference, by reference (`List`); a release read that fails leaves
/// the rows without their release answer.
///
/// # Errors
///
/// A read of the checks, services, containers, tasks or nodes failed.
pub async fn list(db: &SqlitePool, defaults: &Defaults) -> Result<Vec<ImageJson>, ListError> {
    let checks = image_checks::list_image_checks(db)
        .await
        .map_err(read("list image checks"))?;
    let services = services::list_services(db)
        .await
        .map_err(read("list services"))?;
    let containers = containers::list_containers(db, ListFilter::All)
        .await
        .map_err(read("list containers"))?;
    let nodes = nodes_by_image(db).await?;
    let releases = match image_release_checks::list_image_release_checks(db).await {
        Ok(releases) => releases,
        Err(error) => {
            common::log_degraded("list image release checks", &error);
            Vec::new()
        }
    };
    let releases: HashMap<String, ImageReleaseCheck> = releases
        .into_iter()
        .map(|row| (row.image_ref.clone(), row))
        .collect();
    Ok(build_image_aggregates(
        &checks,
        &services,
        &containers,
        nodes,
        &releases,
        defaults,
    ))
}

/// Each row's nodes: the nodes running one of its Swarm tasks, with the node's platform and the
/// task's digest, one entry per node and digest (`nodesByImage`).
async fn nodes_by_image(
    db: &SqlitePool,
) -> Result<HashMap<String, Vec<NodePlatformJson>>, ListError> {
    let tasks = tasks::list_tasks(db)
        .await
        .map_err(read("build nodes-by-image: list tasks"))?;
    let nodes = nodes::list_nodes(db)
        .await
        .map_err(read("build nodes-by-image: list nodes"))?;
    let by_id: HashMap<&str, _> = nodes
        .iter()
        .map(|node| (node.node_id.as_str(), node))
        .collect();
    let mut seen = HashSet::new();
    let mut result: HashMap<String, Vec<NodePlatformJson>> = HashMap::new();
    for task in &tasks {
        let Some(node_id) = task.node_id.as_deref().filter(|id| !id.is_empty()) else {
            continue;
        };
        let row = image::base_ref_of(&task.image_ref);
        let digest = task.image_digest.clone().unwrap_or_default();
        // One row spans every digest of its tag; a node mid-rollout runs two.
        if !seen.insert(format!("{row}\0{node_id}\0{digest}")) {
            continue;
        }
        let Some(node) = by_id
            .get(node_id)
            .filter(|node| !node.os.is_empty() && !node.arch.is_empty())
        else {
            continue;
        };
        result.entry(row).or_default().push(NodePlatformJson {
            node_id: node_id.to_owned(),
            platform: platform_label(&platform::normalize(&node.os, &node.arch)),
            digest,
            size_bytes: None,
        });
    }
    Ok(result)
}

/// One workload's claim on a row (`contributor`).
#[derive(Debug, Clone)]
struct Contributor<'rows> {
    target: CheckTarget,
    resolved_ref: String,
    checks: Vec<&'rows ImageCheck>,
    release: Option<&'rows ImageReleaseCheck>,
    /// A container running the image without being a workload: a task's, or a one-off.
    stateless: bool,
}

/// The aggregate rows (`buildImageAggregates`).
fn build_image_aggregates(
    checks: &[ImageCheck],
    services: &[Service],
    containers: &[Container],
    nodes: HashMap<String, Vec<NodePlatformJson>>,
    releases: &HashMap<String, ImageReleaseCheck>,
    defaults: &Defaults,
) -> Vec<ImageJson> {
    let mut agg: BTreeMap<String, ImageJson> = BTreeMap::new();
    let mut listed_services: HashMap<String, HashSet<String>> = HashMap::new();
    for svc in services {
        let img = get_or_create(&mut agg, &svc.image_ref);
        img.used_by_services.push(svc.service_id.clone());
        img.used_by.push(Consumer {
            consumer_type: ConsumerType::Service.as_str(),
            id: svc.service_id.clone(),
            name: svc.name.clone(),
        });
        // Shown, never compared: each workload's state is derived from its own digest.
        if img.running_digest.is_none()
            && let Some(digest) = svc
                .image_digest
                .as_deref()
                .filter(|digest| !digest.is_empty())
        {
            img.running_digest = Some(digest.to_owned());
        }
        let row = img.image_ref.clone();
        listed_services
            .entry(row)
            .or_default()
            .insert(svc.service_id.clone());
    }
    add_container_rows(&mut agg, containers, &listed_services);
    let mut checks_by_resolved: HashMap<&str, Vec<&ImageCheck>> = HashMap::new();
    for check in checks {
        checks_by_resolved
            .entry(check.image_ref.as_str())
            .or_default()
            .push(check);
    }
    for (row, entries) in nodes {
        get_or_create(&mut agg, &row).nodes = entries;
    }
    let by_row = contributors_by_row(
        services,
        containers,
        &checks_by_resolved,
        releases,
        defaults,
    );
    for (row, contributors) in &by_row {
        if let Some(img) = agg.get_mut(row) {
            apply_contributors(img, contributors, defaults);
            apply_release(img, contributors, releases, defaults);
        }
    }
    agg.into_values().collect()
}

/// Everything that runs each row's image, services then containers, each under its own
/// resolved reference (`contributorsByRow`).
fn contributors_by_row<'rows>(
    services: &[Service],
    containers: &[Container],
    checks: &HashMap<&str, Vec<&'rows ImageCheck>>,
    releases: &'rows HashMap<String, ImageReleaseCheck>,
    defaults: &Defaults,
) -> HashMap<String, Vec<Contributor<'rows>>> {
    let mut by_row: HashMap<String, Vec<Contributor<'rows>>> = HashMap::new();
    let mut add = |target: CheckTarget, stateless: bool| {
        let resolved_ref = state::resolved_ref_for_target(&target, defaults);
        // A local image reads none of its reference's rows: they are a registry's answers, and a
        // pulled image of the same name may own them.
        let local = target.local_image;
        let entry = Contributor {
            checks: if local {
                Vec::new()
            } else {
                checks
                    .get(resolved_ref.as_str())
                    .cloned()
                    .unwrap_or_default()
            },
            release: if local {
                None
            } else {
                releases.get(&resolved_ref)
            },
            resolved_ref,
            target,
            stateless,
        };
        by_row
            .entry(image::base_ref_of(&entry.target.image_ref))
            .or_default()
            .push(entry);
    };
    for svc in services {
        add(CheckTarget::from_service(svc), false);
    }
    for container in containers {
        if names_no_repository(container) {
            continue;
        }
        add(
            CheckTarget::from_container(container),
            !is_backing(container),
        );
    }
    by_row
}

/// The priority of a row's state; the most actionable wins (`imageStatePriority`).
fn image_state_priority(state: &str) -> i32 {
    match state {
        checkmodel::STATE_AUTH_FAILED
        | checkmodel::STATE_FORBIDDEN
        | checkmodel::STATE_REGISTRY_ERROR
        | checkmodel::STATE_MANIFEST_MISMATCH
        | checkmodel::STATE_NO_CREDENTIAL => 6,
        // As the platform fold ranks it: never masked by a contributor's update.
        checkmodel::STATE_UNKNOWN => 5,
        checkmodel::STATE_UPDATE_AVAILABLE => 4,
        checkmodel::STATE_MAJOR_AVAILABLE => 3,
        checkmodel::STATE_CURRENT => 2,
        checkmodel::STATE_MONITOR => 1,
        checkmodel::STATE_PINNED
        | checkmodel::STATE_SEMVER_PINNED
        | checkmodel::STATE_LOCAL_IMAGE => 0,
        _ => -1,
    }
}

/// Folds a row's contributors into its state (`applyContributors`): each one's state from its own
/// digest and check, the most actionable winning, and the winner's check data shown; a row with
/// no state still shows the first contributor's checks.
fn apply_contributors(img: &mut ImageJson, contributors: &[Contributor<'_>], defaults: &Defaults) {
    let mut winner: Option<&Contributor<'_>> = None;
    let mut fallback: Option<&Contributor<'_>> = None;
    for entry in contributors {
        if fallback.is_none() && !entry.checks.is_empty() {
            fallback = Some(entry);
        }
        if entry.stateless {
            continue;
        }
        let owned: Vec<ImageCheck> = entry.checks.iter().map(|check| (*check).clone()).collect();
        let derived = state::derive_for_target(
            &entry.target,
            state::worst_check(&owned),
            entry.release,
            defaults,
        );
        if derived.state.is_empty()
            || image_state_priority(derived.state)
                <= image_state_priority(img.update_state.as_deref().unwrap_or_default())
        {
            continue;
        }
        winner = Some(entry);
        img.update_state = Some(derived.state.to_owned());
        img.decision = Some(
            checkmodel::decision_for_state(derived.state, &derived.reason)
                .as_str()
                .to_owned(),
        );
        img.policy_source = Some(derived.policy_source);
        img.reason = (!derived.reason.is_empty()).then_some(derived.reason);
    }
    let Some(winner) = winner.or(fallback) else {
        return;
    };
    let data = apply_check_data(&winner.checks);
    img.platforms = data.platforms;
    img.remote_digest = data.remote_digest;
    img.index_digest = data.index_digest;
    img.anonymous = data.anonymous;
    img.failure_class = data.failure_class;
    img.failure_detail = data.failure_detail;
    img.last_check_at = data.last_check_at;
    img.last_success_at = data.last_success_at;
    img.size_bytes = data.size_bytes;
    set_node_sizes(img, &winner.checks);
    // The digest the state was derived from, so the row never contradicts its verdict.
    let running = image::digest_of(&winner.target.running_digest);
    if !running.is_empty() {
        img.running_digest = Some(running.to_owned());
    }
}

/// Folds the release row the row's users resolve to onto it (`applyReleaseToAggregates`,
/// `rememberResolved`): the first resolved reference, replaced by a later one while it has no row.
fn apply_release(
    img: &mut ImageJson,
    contributors: &[Contributor<'_>],
    releases: &HashMap<String, ImageReleaseCheck>,
    defaults: &Defaults,
) {
    let mut chosen: Option<&str> = None;
    let mut policies: Vec<Policy> = Vec::with_capacity(contributors.len());
    // A local contributor has no release: its tag names nothing in the registry.
    for entry in contributors
        .iter()
        .filter(|entry| !entry.target.local_image)
    {
        policies.push(labels::read(
            &labels::decode_json(&entry.target.labels).unwrap_or_default(),
            defaults,
        ));
        if chosen.is_none_or(|current| !releases.contains_key(current)) {
            chosen = Some(&entry.resolved_ref);
        }
    }
    let Some(row) = chosen.and_then(|resolved| releases.get(resolved)) else {
        return;
    };
    img.release = Some(release_view::aggregate(Some(row), &policies));
}

/// Adds each container to its image's row; a Swarm task's container is not listed beside its own
/// service (`addContainerRows`).
fn add_container_rows(
    agg: &mut BTreeMap<String, ImageJson>,
    containers: &[Container],
    listed_services: &HashMap<String, HashSet<String>>,
) {
    for container in containers {
        // An image ID as a reference names nothing anyone could pull.
        if names_no_repository(container) {
            continue;
        }
        let img = get_or_create(agg, &container.image_ref);
        if img.running_digest.is_none()
            && let Some(digest) = container
                .image_digest
                .as_deref()
                .filter(|digest| !digest.is_empty())
        {
            img.running_digest = Some(image::digest_of(digest).to_owned());
        }
        if let Some(service_id) = container.swarm_service_id.as_deref()
            && listed_services
                .get(&img.image_ref)
                .is_some_and(|listed| listed.contains(service_id))
        {
            continue;
        }
        img.used_by_containers.push(container.container_id.clone());
        img.used_by.push(Consumer {
            consumer_type: ConsumerType::Container.as_str(),
            id: container.container_id.clone(),
            name: container.name.clone(),
        });
    }
}

/// The row of `image_ref`'s base reference, created with its parsed parts (`getOrCreateAggregate`).
fn get_or_create<'agg>(
    agg: &'agg mut BTreeMap<String, ImageJson>,
    image_ref: &str,
) -> &'agg mut ImageJson {
    let row = image::base_ref_of(image_ref);
    agg.entry(row.clone()).or_insert_with(|| {
        let mut img = ImageJson {
            image_ref: row.clone(),
            ..ImageJson::default()
        };
        if let Ok(parsed) = image::parse(&row) {
            img.registry = parsed.registry;
            img.repository = parsed.repository;
            if parsed.has_tag {
                img.tag = Some(parsed.tag);
            }
        }
        img
    })
}
