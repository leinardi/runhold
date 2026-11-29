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

//! A Swarm service as a workload (`swarmWorkload`, `swarmStatus` and the job reading).

use std::collections::HashMap;

use jiff::Timestamp;
use runhold_protocol::labels::{self, Defaults};

use super::snapshot::{Lookups, TASK_STATE_COMPLETE};
use super::{
    JobProgress, RunningDigest, STATUS_COMPLETE, STATUS_EXITED, STATUS_FAILED, STATUS_PENDING,
    STATUS_RUNNING, STATUS_SCALED_DOWN, STATUS_UPDATE_PAUSED, TYPE_SWARM, Workload, append_unique,
    apply_images, refresh,
};
use crate::db::repo::services::Service;
use crate::db::repo::tasks::Task;
use crate::db::stamp;
use crate::image::{checkmodel, state};
use crate::inventory::{rollout, task_failure, workload_id};
use crate::projections::service_view::{self, Conditions};

/// Docker's paused rollout states, forward and back.
pub(super) const ROLLOUT_PAUSED: &str = "paused";
const ROLLOUT_ROLLBACK_PAUSED: &str = "rollback_paused";

/// Swarm's task states between created and running (`preRunningStates`).
const PRE_RUNNING: [&str; 7] = [
    "new",
    "pending",
    "assigned",
    "accepted",
    "ready",
    "preparing",
    "starting",
];

/// One service (`swarmWorkload`). The update state is the image policy's, not Docker's rollout
/// status, which is carried separately: conflating them would call a service mid-rollout
/// outdated.
pub(super) fn workload(service: &Service, lookups: &Lookups<'_>) -> Workload {
    let live = lookups
        .tasks_by_service
        .get(service.service_id.as_str())
        .map_or(&[][..], Vec::as_slice);
    let resolved = state::resolved_image_ref(service, &lookups.defaults);
    let check = state::worst_check(lookups.checks(&resolved));
    let release = lookups.release(&resolved);
    let derived = state::derive(service, check, release, &lookups.defaults);
    let mut workload = Workload {
        remote_digest: check
            .and_then(|check| check.remote_digest.clone())
            .unwrap_or_default(),
        // Bare: the deep links shipped before the prefixed kinds keep working.
        id: workload_id::swarm(&service.service_id),
        kind: TYPE_SWARM,
        name: service.name.clone(),
        // The stack namespace is the Swarm analog of a Compose project.
        project: service.stack.clone().unwrap_or_default(),
        status: status(service, lookups),
        update_state: derived.state,
        rollout_state: service.update_state.clone().unwrap_or_default(),
        release: refresh::release_for(
            release,
            service.labels.as_deref().unwrap_or_default(),
            &lookups.defaults,
        ),
        // Swarm's own creation time, never the collection time.
        created_at: service.created_at.clone().unwrap_or_default(),
        replicas_desired: service.replicas_desired,
        replicas_running: service.replicas_running,
        ..Workload::default()
    };
    if !derived.state.is_empty() {
        workload.update_decision =
            checkmodel::decision_for_state(derived.state, &derived.reason).as_str();
    }
    workload.update_reason = derived.reason;
    // The images come from the tasks, not the spec: a half-finished rollout is when they differ.
    let mut refs = Vec::with_capacity(live.len());
    let mut digests = Vec::with_capacity(live.len());
    let mut container_ids = Vec::with_capacity(live.len());
    for task in live {
        if let Some(container_id) = task.container_id.as_deref() {
            container_ids.push(container_id);
        }
        refs.push(task.image_ref.clone());
        if let Some(digest) = &task.image_digest {
            digests.push(digest.clone());
        }
        if let Some(node_id) = task.node_id.as_deref() {
            append_unique(&mut workload.nodes, &lookups.node_display(node_id));
            append_unique(&mut workload.node_ids, node_id);
            // The agent on the node running the task, not the manager that reported it.
            append_unique(
                &mut workload.agent_ids,
                lookups.node_agent.get(node_id).copied().unwrap_or_default(),
            );
        }
    }
    if workload.node_ids.is_empty() {
        for node_id in last_attempt_node_ids(service, live, lookups) {
            append_unique(&mut workload.nodes, &lookups.node_display(node_id));
            append_unique(&mut workload.node_ids, node_id);
        }
    }
    if refs.is_empty() {
        // Nothing running yet still declares an image.
        refs.push(service.image_ref.clone());
        if let Some(digest) = &service.image_digest {
            digests.push(digest.clone());
        }
    }
    apply_images(&mut workload, &refs, &digests);
    // Every task of the service, whatever Swarm wants of it: mid-rollout the old task is already
    // desired shutdown while it still runs, and it is the one RUNNING has to show.
    let all = lookups
        .all_tasks_by_service
        .get(service.service_id.as_str())
        .map_or(&[][..], Vec::as_slice);
    workload.running_digests = running_digests(all);
    workload.job_progress = job_progress(service);
    // An action on the service and one on any of its task containers both count.
    let on_service = lookups.latest_action("service", [service.service_id.as_str()]);
    let on_containers = lookups.latest_action("container", container_ids);
    on_service
        .max(on_containers)
        .clone_into(&mut workload.last_action_at);
    // The service row's own agent is its reporter, a manager, so it is not added.
    workload.stale = lookups.any_agent_offline(&workload.agent_ids);
    let policy = labels::read(
        &labels::decode_null_json(service.labels.as_deref()).unwrap_or_default(),
        &Defaults::default(),
    );
    workload.protected = policy.prune_protected;
    workload.group = policy.group;
    workload.description = policy.description;
    workload.flags = service_view::flags(
        std::mem::take(&mut workload.flags),
        &Conditions {
            update_state: workload.update_state,
            rollback: rollout::is_rollback(service),
            labels: service.labels.as_deref(),
            agent_offline: workload.stale,
        },
    );
    workload.refresh_blocked_reason = refresh::blocked_reason(&workload, lookups);
    workload
}

/// The digests the service's running tasks run, with their counts, sorted by digest. A task not
/// yet running is left out: mid-rollout, its digest is the one the old task has not yet left.
fn running_digests(tasks: &[&Task]) -> Vec<RunningDigest> {
    let mut counted: Vec<RunningDigest> = Vec::new();
    for task in tasks
        .iter()
        .filter(|task| task.current_state == STATUS_RUNNING)
    {
        let Some(digest) = task
            .image_digest
            .as_deref()
            .filter(|digest| !digest.is_empty())
        else {
            continue;
        };
        match counted.iter_mut().find(|known| known.digest == digest) {
            Some(known) => known.count += 1,
            None => counted.push(RunningDigest {
                digest: digest.to_owned(),
                count: 1,
            }),
        }
    }
    counted.sort_by(|left, right| left.digest.cmp(&right.digest));
    counted
}

/// The nodes of a service's newest placed attempts, for a service with no live task on a node
/// (`lastAttemptNodeIDs`): the detail page names the node the failed attempt ran on. A service
/// that wants nothing running names nothing; only placed attempts compete for a slot.
fn last_attempt_node_ids<'snap>(
    service: &Service,
    live: &[&Task],
    lookups: &Lookups<'snap>,
) -> Vec<&'snap str> {
    let wants_to_run =
        !live.is_empty() || service.replicas_desired.is_some_and(|desired| desired > 0);
    if !wants_to_run {
        return Vec::new();
    }
    let placed: Vec<&'snap Task> = lookups
        .all_tasks_by_service
        .get(service.service_id.as_str())
        .into_iter()
        .flatten()
        .copied()
        .filter(|task| task.node_id.as_deref().is_some_and(|node| !node.is_empty()))
        .collect();
    let mut node_ids: Vec<&'snap str> = Vec::new();
    for task in newest_attempts(&placed, is_global(service)) {
        let node_id = task.node_id.as_deref().unwrap_or_default();
        if !node_id.is_empty() && !node_ids.contains(&node_id) {
            node_ids.push(node_id);
        }
    }
    node_ids
}

/// A service's aggregate state from its replica counts (`swarmStatus`). Scaled to zero is not
/// a failure.
fn status(service: &Service, lookups: &Lookups<'_>) -> &'static str {
    let all = lookups
        .all_tasks_by_service
        .get(service.service_id.as_str())
        .map_or(&[][..], Vec::as_slice);
    // A job is read from its newest attempts: Swarm moves a failed job task to desired shutdown.
    if is_job(service) {
        return job_status(service, all);
    }
    // A paused rollout outranks its tasks: the failures are usually why Docker paused it.
    let rollout_state = service.update_state.as_deref().unwrap_or_default();
    if rollout_state == ROLLOUT_PAUSED || rollout_state == ROLLOUT_ROLLBACK_PAUSED {
        return STATUS_UPDATE_PAUSED;
    }
    let live = lookups
        .tasks_by_service
        .get(service.service_id.as_str())
        .map_or(&[][..], Vec::as_slice);
    if live.iter().any(|task| task.current_state == "failed") {
        return STATUS_FAILED;
    }
    let running = service.replicas_running.unwrap_or_default();
    let desired = service.replicas_desired.unwrap_or_default();
    if desired == 0 && running > 0 {
        STATUS_RUNNING
    } else if desired == 0 {
        // A replicated service was scaled to zero; a global one has no eligible node.
        if is_global(service) {
            STATUS_EXITED
        } else {
            STATUS_SCALED_DOWN
        }
    } else if running == 0 && starting_up(live) && !failed_recently(all, lookups.now) {
        STATUS_PENDING
    } else if running == 0 {
        STATUS_FAILED
    } else if running < desired {
        STATUS_PENDING
    } else {
        STATUS_RUNNING
    }
}

/// Whether there are live tasks and every one is still before running (`startingUp`).
fn starting_up(live: &[&Task]) -> bool {
    !live.is_empty()
        && live
            .iter()
            .all(|task| PRE_RUNNING.contains(&task.current_state.as_str()))
}

/// Whether a task failed or was rejected inside the crash-loop window (`failedRecently`).
fn failed_recently(tasks: &[&Task], now: Timestamp) -> bool {
    tasks
        .iter()
        .any(|task| task_failure::is_failure(task) && task_failure::finished_recently(task, now))
}

/// A job's state from the newest attempt per slot, or per node for a global job (`jobStatus`):
/// a failed attempt is terminal and does not expire, and a retry that succeeded replaces it.
fn job_status(service: &Service, tasks: &[&Task]) -> &'static str {
    let newest = newest_attempts(tasks, is_global(service));
    let (mut complete, mut starting, mut running) = (0, 0, false);
    for task in &newest {
        if task_failure::is_failure(task) {
            return STATUS_FAILED;
        }
        if task.current_state == STATUS_RUNNING {
            running = true;
        } else if task.current_state == TASK_STATE_COMPLETE {
            complete += 1;
        } else if PRE_RUNNING.contains(&task.current_state.as_str()) {
            starting += 1;
        }
    }
    if newest.is_empty() {
        STATUS_EXITED
    } else if running {
        STATUS_RUNNING
    } else if complete == newest.len() {
        STATUS_COMPLETE
    } else if starting > 0 {
        STATUS_PENDING
    } else {
        STATUS_EXITED
    }
}

/// A job's completions, as `docker service ls` counts them (`0/1 (1/1 completed)`): the replicas
/// count alone reads a finished job as 0/1, or 0/0 for a global one. The completed count is the
/// daemon's for the job's current run: the stored tasks also keep an earlier run's, so counting them
/// would read a job that is re-running as complete. A replicated job's total is its spec's
/// `TotalCompletions`, which the collector stores as the desired count; a global job's desired count
/// is the daemon's, the nodes still to complete, so its total adds the completed. A service row
/// collected before the count was has none, and reads 0 completed until it is collected again.
fn job_progress(service: &Service) -> Option<JobProgress> {
    if !is_job(service) {
        return None;
    }
    let desired = service.replicas_desired.unwrap_or_default();
    let completed = service.completed_tasks.unwrap_or_default();
    let total = if is_global(service) {
        desired.saturating_add(completed)
    } else {
        desired
    };
    Some(JobProgress { completed, total })
}

/// The newest task per slot, or per node when `by_node` (`newestAttempts`), in first-seen
/// order. An unset slot is slot 0, where a job runs every attempt; a global task with no node is
/// its own attempt.
pub(super) fn newest_attempts<'task>(tasks: &[&'task Task], by_node: bool) -> Vec<&'task Task> {
    let mut newest: HashMap<String, &'task Task> = HashMap::new();
    let mut order = Vec::new();
    for task in tasks {
        let key = if by_node {
            match task.node_id.as_deref().filter(|node| !node.is_empty()) {
                Some(node_id) => format!("node:{node_id}"),
                None => format!("task:{}", task.task_id),
            }
        } else {
            format!("slot:{}", task.slot.unwrap_or_default())
        };
        match newest.get(&key) {
            Some(current) if !newer_attempt(task, current) => {}
            Some(_) => {
                newest.insert(key, task);
            }
            None => {
                order.push(key.clone());
                newest.insert(key, task);
            }
        }
    }
    order.iter().map(|key| newest[key]).collect()
}

/// Whether `candidate` was created after `current` (`newerAttempt`); a tie at the stored second
/// goes to the later row ID, never to the raft version an older task keeps raising.
fn newer_attempt(candidate: &Task, current: &Task) -> bool {
    let parse = |task: &Task| stamp::parse(task.created_at.as_deref().unwrap_or_default()).ok();
    match (parse(candidate), parse(current)) {
        (Some(candidate_at), Some(current_at)) if candidate_at != current_at => {
            candidate_at > current_at
        }
        (Some(_), None) => true,
        (None, Some(_)) => false,
        _ => candidate.id > current.id,
    }
}

/// A job runs to completion (`isJobMode`).
fn is_job(service: &Service) -> bool {
    service.mode.ends_with("-job")
}

/// One task per node (`isGlobalMode`).
fn is_global(service: &Service) -> bool {
    service.mode.starts_with("global")
}
