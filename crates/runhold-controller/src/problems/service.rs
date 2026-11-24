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

//! What is wrong with the Swarm services themselves (`service.go`): a replica shortfall, a
//! rollback in progress, or tasks failing under a service otherwise at strength.
//!
//! The three are exclusive per service: a service mid-rollback is short of replicas because it
//! is rolling back, and the rollback is the row that says what is happening.

use std::collections::HashMap;

use super::{Kind, Options, Problem, Severity, Snapshot};
use crate::audit::TargetType;
use crate::db::repo::services::Service;
use crate::db::repo::tasks::Task;
use crate::db::stamp;
use crate::inventory::{rollout, task_failure};

/// The service rows (`serviceProblems`).
pub(super) fn problems(snapshot: &Snapshot, options: &Options) -> Vec<Problem> {
    let failures = group_failed_tasks(&snapshot.failed_tasks);
    let mut found = Vec::with_capacity(snapshot.services.len());
    for service in &snapshot.services {
        let counts = replica_counts(service);
        let service_failures = failures
            .get(service.service_id.as_str())
            .map_or(&[][..], Vec::as_slice);
        if let Some(phase) = rollout::phase(service)
            && rollout::is_active(service.update_state.as_deref().unwrap_or_default())
        {
            found.push(rollback_problem(service, phase, counts));
            continue;
        }
        if counts.deficit {
            found.push(deficit_problem(service, counts, service_failures));
            continue;
        }
        let recent = task_failure::recent(service_failures, options.now);
        if !recent.is_empty() {
            found.push(task_failed_problem(service, &recent));
        }
    }
    found
}

/// A service's replica position (`replicaCounts`).
#[derive(Debug, Clone, Copy)]
struct Counts {
    running: i64,
    desired: i64,
    deficit: bool,
}

/// `replicaCounts`. Run-to-completion job modes are never a deficit: a finished job runs fewer
/// tasks than it declares by design.
fn replica_counts(service: &Service) -> Counts {
    let running = service.replicas_running.unwrap_or_default();
    let desired = service.replicas_desired.unwrap_or_default();
    let job = matches!(service.mode.as_str(), "replicated-job" | "global-job");
    Counts {
        running,
        desired,
        deficit: !job && desired > 0 && running < desired,
    }
}

/// `replicaText`.
fn replica_text(counts: Counts) -> String {
    format!("{}/{} replicas running", counts.running, counts.desired)
}

/// `rollbackProblem`.
fn rollback_problem(service: &Service, phase: &str, counts: Counts) -> Problem {
    let mut detail = format!("rollback {phase}");
    if counts.deficit {
        detail.push_str(" \u{b7} ");
        detail.push_str(&replica_text(counts));
    }
    let since = super::null_string_time(service.update_started_at.as_deref());
    row(
        service,
        Kind::RollbackActive,
        Severity::Danger,
        detail,
        String::new(),
        since,
    )
}

/// `deficitProblem`.
fn deficit_problem(service: &Service, counts: Counts, failures: &[Task]) -> Problem {
    let mut detail = replica_text(counts);
    if let Some(reason) = first_failure_reason(failures) {
        detail.push_str(" \u{b7} ");
        detail.push_str(reason);
    }
    row(
        service,
        Kind::ReplicaDeficit,
        Severity::Danger,
        detail,
        String::new(),
        String::new(),
    )
}

/// A service at strength still failing tasks (`taskFailedProblem`): Swarm replaces them as fast
/// as they die, which no replica count shows.
fn task_failed_problem(service: &Service, recent: &[Task]) -> Problem {
    let mut detail = format!("{} failed task", recent.len());
    if recent.len() != 1 {
        detail.push('s');
    }
    if let Some(reason) = first_failure_reason(recent) {
        detail.push_str(" \u{b7} ");
        detail.push_str(reason);
    }
    let (since, node_id) = newest_failure(recent);
    row(
        service,
        Kind::TaskFailed,
        Severity::Warn,
        detail,
        node_id,
        since,
    )
}

fn row(
    service: &Service,
    kind: Kind,
    severity: Severity,
    detail: String,
    node_id: String,
    since: String,
) -> Problem {
    let target_type = TargetType::Service.as_str();
    Problem {
        id: super::problem_id(kind, target_type, &service.service_id),
        kind,
        severity,
        title: service.name.clone(),
        detail,
        target_type: target_type.to_owned(),
        target_id: service.service_id.clone(),
        node_id,
        since,
    }
}

/// `groupFailedTasks`: by service, in the query's order; a task with no service is skipped.
fn group_failed_tasks(tasks: &[Task]) -> HashMap<&str, Vec<Task>> {
    let mut by_service: HashMap<&str, Vec<Task>> = HashMap::new();
    for task in tasks {
        if let Some(service_id) = task.service_id.as_deref().filter(|id| !id.is_empty()) {
            by_service.entry(service_id).or_default().push(task.clone());
        }
    }
    by_service
}

/// `firstFailureReason`.
fn first_failure_reason(tasks: &[Task]) -> Option<&str> {
    tasks
        .iter()
        .find_map(|task| task.error.as_deref().filter(|error| !error.is_empty()))
}

/// The latest failure time and the node it was on (`newestFailure`), so the row dates itself by
/// the latest evidence rather than by whichever row the query returned first.
fn newest_failure(tasks: &[Task]) -> (String, String) {
    let mut newest = None;
    let mut node_id = String::new();
    for task in tasks {
        let Some(finished) = super::parse_time(task.finished_at.as_deref()) else {
            continue;
        };
        if newest.is_some_and(|newest| finished <= newest) {
            continue;
        }
        newest = Some(finished);
        node_id = task.node_id.clone().unwrap_or_default();
    }
    (newest.map(stamp::rfc3339).unwrap_or_default(), node_id)
}
