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

//! `container_test.go`.

use super::{TEST_AGENT_ID, agent, ago, find, has, kinds, options, rfc3339, text};
use crate::db::repo::containers::Container;
use crate::problems::{Kind, Severity, Snapshot, project};

fn containers(containers: Vec<Container>) -> Snapshot {
    Snapshot {
        containers,
        ..Snapshot::default()
    }
}

fn web(status: &str) -> Container {
    Container {
        container_id: "c1".to_owned(),
        name: "web".to_owned(),
        status: status.to_owned(),
        ..Container::default()
    }
}

/// Go: `TestContainerRestartingWindow`
#[test]
fn container_restarting_window() {
    let inside = Container {
        node_id: text("node1"),
        restart_count: 7,
        restart_count_changed_at: rfc3339(ago(5)),
        ..web("running")
    };
    let problem = find(
        &project(&containers(vec![inside.clone()]), &options()),
        Kind::ContainerRestarting,
    );
    assert_eq!(problem.detail, "restarted recently \u{b7} 7 restarts total");
    assert_eq!(problem.node_id, "node1");

    let outside = Container {
        restart_count_changed_at: rfc3339(ago(60)),
        ..inside.clone()
    };
    assert!(
        !has(
            &project(&containers(vec![outside]), &options()),
            Kind::ContainerRestarting
        ),
        "a restart older than the window must not be a current problem"
    );

    // A running total with no observed increase says nothing about when.
    let never = Container {
        restart_count_changed_at: None,
        ..inside
    };
    assert!(
        !has(
            &project(&containers(vec![never]), &options()),
            Kind::ContainerRestarting
        ),
        "a restart count alone must not report a container as restarting"
    );
}

/// The engine reporting the status is evidence on its own.
/// Go: `TestContainerStatusRestartingIsEnough`
#[test]
fn container_status_restarting_is_enough() {
    let problem = find(
        &project(&containers(vec![web("restarting")]), &options()),
        Kind::ContainerRestarting,
    );
    assert_eq!(problem.detail, "container restarting");
}

/// Go: `TestUnhealthyAbsorbsRestarting`
#[test]
fn unhealthy_absorbs_restarting() {
    let container = Container {
        health_status: text("unhealthy"),
        restart_count_changed_at: rfc3339(ago(1)),
        ..web("running")
    };
    let found = project(&containers(vec![container]), &options());
    assert!(
        !has(&found, Kind::ContainerRestarting),
        "one container must produce one row: {:?}",
        kinds(&found)
    );
    let problem = find(&found, Kind::ContainerUnhealthy);
    assert_eq!(problem.detail, "container unhealthy \u{b7} restarting");
    assert_eq!(problem.severity, Severity::Danger);
}

/// Go: `TestOfflineAgentContainersAreNotReported`
#[test]
fn offline_agent_containers_are_not_reported() {
    let snapshot = Snapshot {
        agents: vec![agent(TEST_AGENT_ID, "worker-1", "offline")],
        ..containers(vec![Container {
            agent_id: text(TEST_AGENT_ID),
            health_status: text("unhealthy"),
            ..web("running")
        }])
    };
    let found = project(&snapshot, &options());
    assert!(
        !has(&found, Kind::ContainerUnhealthy),
        "{:?}",
        kinds(&found)
    );
    assert!(
        has(&found, Kind::AgentOffline),
        "the offline agent must still be reported"
    );
}

/// Go: `TestDegradedAgentContainersAreNotReported`
#[test]
fn degraded_agent_containers_are_not_reported() {
    let snapshot = Snapshot {
        agents: vec![agent(TEST_AGENT_ID, "worker-1", "degraded")],
        ..containers(vec![Container {
            agent_id: text(TEST_AGENT_ID),
            health_status: text("unhealthy"),
            ..web("restarting")
        }])
    };
    let found = project(&snapshot, &options());
    assert!(
        !has(&found, Kind::ContainerUnhealthy) && !has(&found, Kind::ContainerRestarting),
        "{:?}",
        kinds(&found)
    );
    assert!(
        has(&found, Kind::AgentDegraded),
        "the degraded agent must still be reported"
    );
}

/// Docker keeps a stopped container's last health verdict.
/// Go: `TestStoppedContainersAreNotReported`
#[test]
fn stopped_containers_are_not_reported() {
    for status in ["exited", "dead", "created", "removing", "paused"] {
        let container = Container {
            health_status: text("unhealthy"),
            restart_count: 7,
            restart_count_changed_at: rfc3339(ago(1)),
            ..web(status)
        };
        let found = project(&containers(vec![container]), &options());
        assert!(found.is_empty(), "{status}: {:?}", kinds(&found));
    }
}

/// Go: `TestOtherHealthStatesAreNotProblems`
#[test]
fn other_health_states_are_not_problems() {
    for health in ["healthy", "starting", "none"] {
        let container = Container {
            health_status: text(health),
            ..web("running")
        };
        let found = project(&containers(vec![container]), &options());
        assert!(found.is_empty(), "{health}: {:?}", kinds(&found));
    }
}
