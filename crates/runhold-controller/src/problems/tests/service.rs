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

//! `service_test.go`.

use super::{TEST_DIGEST, TEST_SERVICE_ID, ago, find, has, kinds, options, rfc3339, service, text};
use crate::db::repo::services::Service;
use crate::db::repo::tasks::Task;
use crate::db::stamp;
use crate::problems::{Kind, Severity, Snapshot, project};

fn services(services: Vec<Service>, failed_tasks: Vec<Task>) -> Snapshot {
    Snapshot {
        services,
        failed_tasks,
        ..Snapshot::default()
    }
}

fn failed_task(finished_at: Option<String>) -> Task {
    Task {
        task_id: "t1".to_owned(),
        service_id: text(TEST_SERVICE_ID),
        current_state: "failed".to_owned(),
        finished_at,
        ..Task::default()
    }
}

/// Go: `TestReplicaDeficit`
#[test]
fn replica_deficit() {
    let snapshot = services(
        vec![Service {
            replicas_running: Some(1),
            ..service(TEST_DIGEST)
        }],
        vec![Task {
            error: text("no suitable node"),
            ..failed_task(rfc3339(ago(1)))
        }],
    );
    let problem = find(&project(&snapshot, &options()), Kind::ReplicaDeficit);
    assert_eq!(
        problem.detail,
        "1/2 replicas running \u{b7} no suitable node"
    );
    assert_eq!(problem.severity, Severity::Danger);
}

/// A global service's desired count is one task per eligible node.
/// Go: `TestGlobalServiceDeficit`
#[test]
fn global_service_deficit() {
    let short = Service {
        mode: "global".to_owned(),
        replicas_desired: Some(3),
        replicas_running: Some(2),
        ..service(TEST_DIGEST)
    };
    let problem = find(
        &project(&services(vec![short.clone()], Vec::new()), &options()),
        Kind::ReplicaDeficit,
    );
    assert_eq!(problem.detail, "2/3 replicas running");

    let full = Service {
        replicas_running: Some(3),
        ..short
    };
    assert!(!has(
        &project(&services(vec![full], Vec::new()), &options()),
        Kind::ReplicaDeficit
    ));
}

/// Go: `TestJobModesAreNotDeficits`
#[test]
fn job_modes_are_not_deficits() {
    for mode in ["replicated-job", "global-job"] {
        let job = Service {
            mode: mode.to_owned(),
            replicas_running: Some(0),
            ..service(TEST_DIGEST)
        };
        assert!(
            !has(
                &project(&services(vec![job], Vec::new()), &options()),
                Kind::ReplicaDeficit
            ),
            "{mode}"
        );
    }
}

/// A service mid-rollback is short of replicas because it is rolling back: one row.
/// Go: `TestActiveRollbackReplacesDeficit`
#[test]
fn active_rollback_replaces_deficit() {
    let rolling = Service {
        replicas_running: Some(1),
        update_state: text("rollback_started"),
        update_started_at: rfc3339(ago(10)),
        ..service(TEST_DIGEST)
    };
    let found = project(&services(vec![rolling], Vec::new()), &options());
    assert!(!has(&found, Kind::ReplicaDeficit), "{:?}", kinds(&found));
    let problem = find(&found, Kind::RollbackActive);
    assert_eq!(
        problem.detail,
        "rollback started \u{b7} 1/2 replicas running"
    );
    assert_eq!(problem.since, stamp::rfc3339(ago(10)));
}

/// Go: `TestCompletedRollbackIsNotAProblem`
#[test]
fn completed_rollback_is_not_a_problem() {
    let done = Service {
        update_state: text("rollback_completed"),
        ..service(TEST_DIGEST)
    };
    let found = project(&services(vec![done], Vec::new()), &options());
    assert!(found.is_empty(), "{:?}", kinds(&found));
}

/// Go: `TestTaskFailedOnlyWhenRecentAndAtStrength`
#[test]
fn task_failed_only_when_recent_and_at_strength() {
    let recent = Task {
        node_id: text("node1"),
        error: text("OOMKilled"),
        ..failed_task(rfc3339(ago(5)))
    };
    let found = project(
        &services(vec![service(TEST_DIGEST)], vec![recent.clone()]),
        &options(),
    );
    let problem = find(&found, Kind::TaskFailed);
    assert_eq!(problem.detail, "1 failed task \u{b7} OOMKilled");
    assert_eq!(problem.node_id, "node1");

    // An hour later it is history.
    let old = Task {
        finished_at: rfc3339(ago(120)),
        ..recent.clone()
    };
    assert!(!has(
        &project(&services(vec![service(TEST_DIGEST)], vec![old]), &options()),
        Kind::TaskFailed
    ));

    // A failure with no finish time dates nothing, so it cannot be called recent.
    let undated = Task {
        finished_at: None,
        ..recent
    };
    assert!(!has(
        &project(
            &services(vec![service(TEST_DIGEST)], vec![undated]),
            &options()
        ),
        Kind::TaskFailed
    ));
}

/// A service short of replicas reports the deficit, which already carries the reason.
/// Go: `TestTaskFailedNotReportedAlongsideDeficit`
#[test]
fn task_failed_not_reported_alongside_deficit() {
    let short = Service {
        replicas_running: Some(0),
        ..service(TEST_DIGEST)
    };
    let found = project(
        &services(vec![short], vec![failed_task(rfc3339(ago(1)))]),
        &options(),
    );
    assert!(!has(&found, Kind::TaskFailed), "{:?}", kinds(&found));
}
