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

//! The inventory projected into the unit an operator thinks in (Go's `api/workloads`
//! derivation): a Swarm service, a Compose service or a standalone container. Read-only: the
//! actions a workload offers live on the per-resource routes.

mod group;
mod refresh;
mod snapshot;
mod sort;
mod swarm;

use serde::Serialize;

use crate::projections::release_view::ReleaseJson;

pub use self::snapshot::{Lookups, Snapshot, SnapshotError};
pub use self::sort::sort_workloads;

/// The workload types.
pub const TYPE_SWARM: &str = "swarm";
/// A Compose service on one node.
pub const TYPE_COMPOSE: &str = "compose";
/// A container nothing declares.
pub const TYPE_STANDALONE: &str = "standalone";

/// The aggregate statuses, each one the console's status vocabulary renders.
pub const STATUS_RUNNING: &str = "running";
const STATUS_RESTARTING: &str = "restarting";
const STATUS_PAUSED: &str = "paused";
const STATUS_PENDING: &str = "pending";
const STATUS_EXITED: &str = "exited";
/// Every instance stopped deliberately; a Swarm service scaled to zero is scaled-down instead.
const STATUS_STOPPED: &str = "stopped";
/// Failed.
pub const STATUS_FAILED: &str = "failed";
/// A run-to-completion job whose tasks all finished.
const STATUS_COMPLETE: &str = "complete";
/// A Swarm rollout, forward or back, that Docker paused.
const STATUS_UPDATE_PAUSED: &str = "update-paused";
/// A replicated service scaled to zero: a state an operator chose.
const STATUS_SCALED_DOWN: &str = "scaled-down";

/// Every instance runs one image.
const IMAGE_UNIFORM: &str = "uniform";
/// The instances disagree about their image.
const IMAGE_MIXED: &str = "mixed";

/// One digest a Swarm service's running tasks run, and how many run it.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct RunningDigest {
    /// The task's image digest.
    pub digest: String,
    /// How many running tasks run it.
    pub count: i64,
}

/// How far a Swarm job has run, as `docker service ls` reads it: `completed` of `total`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
pub struct JobProgress {
    /// The tasks that ran to completion.
    pub completed: i64,
    /// The tasks the job runs in all.
    pub total: i64,
}

/// One deployable unit, resolved at projection time (`workload`).
#[derive(Debug, Clone, Default)]
pub struct Workload {
    /// The workload ID clients link to.
    pub id: String,
    /// One of the `TYPE_*` values.
    pub kind: &'static str,
    /// Its name.
    pub name: String,
    /// The Compose project or Swarm stack; empty for neither.
    pub project: String,
    /// One of the statuses.
    pub status: &'static str,
    /// The desired instance count.
    pub replicas_desired: Option<i64>,
    /// The running instance count.
    pub replicas_running: Option<i64>,
    /// A Swarm job's completions; `None` for anything that is not a job.
    pub job_progress: Option<JobProgress>,
    /// The one image every instance runs.
    pub image_ref: String,
    /// Its digest.
    pub image_digest: String,
    /// `uniform` or `mixed`.
    pub image_state: &'static str,
    /// What a mixed workload runs.
    pub image_refs: Vec<String>,
    /// Their digests.
    pub image_digests: Vec<String>,
    /// A Swarm service's running tasks by the digest each runs, sorted by digest: what RUNNING
    /// shows, apart from the declared digest the update state compares and from the rollout.
    pub running_digests: Vec<RunningDigest>,
    /// The image-policy state; empty when nothing was computed.
    pub update_state: &'static str,
    /// What the registry last resolved the reference to, from the same check row.
    pub remote_digest: String,
    /// The badge's decision class.
    pub update_decision: &'static str,
    /// Why the state is what it is.
    pub update_reason: String,
    /// Docker's own rollout state, which clients gate overlapping mutations on.
    pub rollout_state: String,
    /// The condition badges.
    pub flags: Vec<&'static str>,
    /// Where it runs, as hostnames.
    pub nodes: Vec<String>,
    /// The node IDs behind [`Workload::nodes`], which the node filter matches.
    pub node_ids: Vec<String>,
    /// The agents that can reach it.
    pub agent_ids: Vec<String>,
    /// An agent backing it is offline.
    pub stale: bool,
    /// The worst health verdict over the live instances; empty when none has a check.
    pub health: String,
    /// When Docker created it.
    pub created_at: String,
    /// The newest audit event against it or a backing container; a sort key only.
    pub last_action_at: String,
    /// `runhold.group`, read off the declaration.
    pub group: String,
    /// `runhold.description`.
    pub description: String,
    /// `runhold.prune.protect` is set on it or a backing instance.
    pub protected: bool,
    /// Why a digest refresh is unavailable; empty when it is available.
    pub refresh_blocked_reason: String,
    /// What release detection found, under this workload's own policy.
    pub release: Option<ReleaseJson>,
    /// The exact command a refresh would run on its node.
    pub refresh_command: Vec<String>,
    /// The registry a refresh is authorized against, and whether its check needed no credential:
    /// inputs to the refresh decision, carried so the decision and the dispatch rest on the same
    /// check row.
    registry_host: String,
    anonymously_resolved: bool,
    /// The platform the instances agree on; empty when they do not.
    platform: String,
}

impl Workload {
    /// The platform its instances agree on; empty when they do not.
    pub(crate) fn platform(&self) -> &str {
        &self.platform
    }

    /// The registry facts its refresh decision rests on, for the dispatch to carry.
    pub(crate) fn registry_facts(&self) -> crate::compose_plan::Facts {
        crate::compose_plan::Facts {
            registry_host: self.registry_host.clone(),
            anonymously_resolved: self.anonymously_resolved,
        }
    }
}

/// The workload list of one snapshot (`derive`): the Swarm services, then the containers that
/// are workloads of their own.
#[must_use]
pub fn derive(snapshot: &Snapshot, lookups: &Lookups<'_>) -> Vec<Workload> {
    let (containers, swarm_health) = group::container_workloads(snapshot, lookups);
    let mut result = Vec::with_capacity(snapshot.services.len() + containers.len());
    for service in &snapshot.services {
        let mut workload = swarm::workload(service, lookups);
        swarm_health
            .get(service.service_id.as_str())
            .map_or("", String::as_str)
            .clone_into(&mut workload.health);
        result.push(workload);
    }
    result.extend(containers);
    result
}

/// The one image every instance runs, or the fact that they disagree (`applyImages`): mixed
/// lists what runs and raises image-digest-drift.
fn apply_images(workload: &mut Workload, refs: &[String], digests: &[String]) {
    let unique_refs = unique_sorted(refs.iter().map(String::as_str));
    let unique_digests = unique_sorted(digests.iter().map(String::as_str));
    if unique_refs.len() <= 1 && unique_digests.len() <= 1 {
        workload.image_state = IMAGE_UNIFORM;
        if let Some(only) = unique_refs.into_iter().next() {
            workload.image_ref = only;
        }
        if let Some(only) = unique_digests.into_iter().next() {
            workload.image_digest = only;
        }
        return;
    }
    workload.image_state = IMAGE_MIXED;
    workload.image_refs = unique_refs;
    workload.image_digests = unique_digests;
    add_flag(&mut workload.flags, "image-digest-drift");
}

/// Adds `flag` once.
fn add_flag(flags: &mut Vec<&'static str>, flag: &'static str) {
    if !flags.contains(&flag) {
        flags.push(flag);
    }
}

/// Adds a non-empty `value` once (`appendUnique`).
fn append_unique(values: &mut Vec<String>, value: &str) {
    if !value.is_empty() && !values.iter().any(|known| known == value) {
        values.push(value.to_owned());
    }
}

/// The distinct non-empty values, sorted (`uniqueSorted`).
#[must_use]
pub fn unique_sorted<'value>(values: impl IntoIterator<Item = &'value str>) -> Vec<String> {
    let mut result: Vec<String> = Vec::new();
    for value in values {
        if !value.is_empty() && !result.iter().any(|known| known == value) {
            result.push(value.to_owned());
        }
    }
    result.sort();
    result
}
