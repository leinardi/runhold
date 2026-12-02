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

//! The container half of the target set and what makes two targets one question (`target.go`).

use std::collections::HashSet;

use runhold_protocol::image;
use runhold_protocol::labels::{self, Defaults, Policy};
use sqlx::SqlitePool;

use super::policy_of;
use crate::db::repo::containers::{self, Container, ListFilter};
use crate::image::checkmodel::{self, CheckTarget};
use crate::image::registry::platform_label;

/// One target per distinct container image, platform and update policy (`containerTargets`):
/// replicas of one image are one question, and a list failure yields no container targets rather
/// than failing the sweep.
pub(super) async fn container_targets(db: &SqlitePool, defaults: &Defaults) -> Vec<CheckTarget> {
    let rows = match containers::list_containers(db, ListFilter::All).await {
        Ok(rows) => rows,
        Err(error) => {
            tracing::warn!(err = %error, "list containers for image checks failed");
            return Vec::new();
        }
    };
    let mut seen = HashSet::with_capacity(rows.len());
    rows.iter()
        .filter(|row| checkable_container(row))
        .map(CheckTarget::from_container)
        .filter(|target| seen.insert(target_key(target, defaults)))
        .collect()
}

/// Whether a container's image is the container path's to answer for (`checkableContainer`): not
/// a Swarm task's, not one naming no repository, not a `docker compose run` leftover.
pub(super) fn checkable_container(container: &Container) -> bool {
    let non_empty = |value: &Option<String>| value.as_deref().is_some_and(|text| !text.is_empty());
    if non_empty(&container.swarm_service_id) || non_empty(&container.swarm_task_id) {
        return false;
    }
    if names_no_repository(container) {
        return false;
    }
    !is_compose_one_off(container)
}

/// Whether a container's reference names no image anyone could pull (`NamesNoRepository`): Docker
/// reports the image ID when the image lost its tag, and that string parses as
/// `docker.io/library/sha256:<hex>`.
#[must_use]
pub fn names_no_repository(container: &Container) -> bool {
    if container
        .image_id
        .as_deref()
        .is_some_and(|id| !id.is_empty() && container.image_ref == id)
    {
        return true;
    }
    image::is_image_id(&container.image_ref)
}

/// Whether a container is a `docker compose run` one-off (`isComposeOneOff`); Docker writes
/// `True`, matched without case.
pub(crate) fn is_compose_one_off(container: &Container) -> bool {
    labels::decode_null_json_strict(container.labels.as_deref())
        .unwrap_or_default()
        .get(labels::compose::ONE_OFF)
        .is_some_and(|value| value.eq_ignore_ascii_case("true"))
}

/// Whether a container is a workload's own instance rather than a task's or a one-off's
/// (`composeplan.IsBacking`).
pub(crate) fn is_backing(container: &Container) -> bool {
    container
        .swarm_service_id
        .as_deref()
        .unwrap_or_default()
        .is_empty()
        && container
            .swarm_task_id
            .as_deref()
            .unwrap_or_default()
            .is_empty()
        && !is_compose_one_off(container)
}

/// What makes two targets the same question (`targetKey`): the resolved reference, the platform
/// set, the update policy and whether the image is local; a reference that does not parse keys on
/// itself. A local build and a pulled image of one name are two questions: only the second goes
/// to the registry.
fn target_key(target: &CheckTarget, defaults: &Defaults) -> String {
    let Ok(parsed) = image::parse(&target.image_ref) else {
        return format!("{}\0{}", target.image_ref, platform_key(target));
    };
    let policy = policy_of(&target.labels, defaults);
    let (_, resolved) = checkmodel::determine_resolve_ref_for_target(target, &policy, parsed);
    format!(
        "{resolved}\0{}\0{}\0{}",
        platform_key(target),
        policy_key(&policy),
        target.local_image
    )
}

/// [`target_key`] plus the running digests: the same question and the same answer
/// (`questionKey`).
pub(super) fn question_key(target: &CheckTarget, defaults: &Defaults) -> String {
    let mut running: Vec<String> = target
        .platforms
        .iter()
        .map(|supplied| {
            format!(
                "{}={}",
                platform_label(&supplied.platform),
                supplied.running_digest
            )
        })
        .collect();
    running.sort();
    format!(
        "{}\0{}\0{}",
        target_key(target, defaults),
        target.running_digest,
        running.join(",")
    )
}

/// The update policy's part of a key (`policyKey`).
fn policy_key(policy: &Policy) -> String {
    format!("{}\0{}", policy.update.as_str(), policy.declared_image)
}

/// A target's platform set, sorted, for deduplication (`platformKey`).
fn platform_key(target: &CheckTarget) -> String {
    let mut parts: Vec<String> = target
        .platforms
        .iter()
        .map(|supplied| platform_label(&supplied.platform))
        .collect();
    parts.sort();
    parts.join(",")
}
