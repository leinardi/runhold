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

//! `agent_test.go`.

use super::{TEST_AGENT_ID, agent, ago, find, kinds, options, text};
use crate::db::repo::agents::Agent;
use crate::db::stamp;
use crate::problems::{Kind, Severity, Snapshot, project};

const DOCKER_ERROR: &str = "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?";

fn agents(agents: Vec<Agent>) -> Snapshot {
    Snapshot {
        agents,
        ..Snapshot::default()
    }
}

/// `degradedAgent`.
fn degraded_agent(last_error: &str) -> Agent {
    Agent {
        display_name: "Kitchen NUC".to_owned(),
        node_id: text("node1"),
        last_error: text(last_error),
        last_seen_at: Some(super::now() - jiff::SignedDuration::from_secs(5)),
        ..agent(TEST_AGENT_ID, "worker-1", "degraded")
    }
}

/// Go: `TestAgentOffline`
#[test]
fn agent_offline() {
    let offline_at = ago(20);
    let snapshot = agents(vec![Agent {
        display_name: "Kitchen NUC".to_owned(),
        node_id: text("node1"),
        offline_since: Some(offline_at),
        last_seen_at: Some(ago(60)),
        ..agent(TEST_AGENT_ID, "worker-1", "offline")
    }]);
    let problem = find(&project(&snapshot, &options()), Kind::AgentOffline);
    assert_eq!(problem.title, "Kitchen NUC", "the operator-facing name");
    assert_eq!(problem.node_id, "node1");
    // The disconnect instant: the last heartbeat can be a whole interval earlier.
    assert_eq!(problem.since, stamp::rfc3339(offline_at));
}

/// Go: `TestOnlineAgentIsNotAProblem`
#[test]
fn online_agent_is_not_a_problem() {
    let snapshot = agents(vec![agent(TEST_AGENT_ID, "worker-1", "online")]);
    assert!(project(&snapshot, &options()).is_empty());
}

/// Go: `TestAgentDegraded`
#[test]
fn agent_degraded() {
    let snapshot = agents(vec![degraded_agent(DOCKER_ERROR)]);
    let problem = find(&project(&snapshot, &options()), Kind::AgentDegraded);
    assert_eq!(problem.severity, Severity::Warn);
    assert!(
        problem.detail.contains("docker daemon unreachable")
            && problem.detail.contains(DOCKER_ERROR),
        "detail = {:?}",
        problem.detail
    );
    // Nothing dates the start of a degraded state, and the heartbeat keeps moving.
    assert_eq!(problem.since, "");
    assert_eq!(problem.node_id, "node1");
    assert_eq!(problem.title, "Kitchen NUC");
}

/// Go: `TestAgentDegradedWithoutLastError`
#[test]
fn agent_degraded_without_last_error() {
    for last_error in ["", "   "] {
        let snapshot = agents(vec![Agent {
            last_error: text(last_error),
            ..degraded_agent("")
        }]);
        let problem = find(&project(&snapshot, &options()), Kind::AgentDegraded);
        assert_eq!(
            problem.detail, "docker daemon unreachable",
            "{last_error:?}"
        );
    }
}

/// Go: `TestAgentDegradedRedactsCredentials`
#[test]
fn agent_degraded_redacts_credentials() {
    let snapshot = agents(vec![degraded_agent(
        r#"error during connect: Get "tcp://user:hunter2@host:2376/v1.47/_ping": dial tcp: lookup host: no such host"#,
    )]);
    let problem = find(&project(&snapshot, &options()), Kind::AgentDegraded);
    assert!(
        !problem.detail.contains("hunter2") && !problem.detail.contains("user:"),
        "detail leaks credentials: {:?}",
        problem.detail
    );
    assert!(
        problem.detail.contains("tcp://***@host:2376"),
        "detail = {:?}",
        problem.detail
    );
}

/// Go: `TestAgentDegradedDetailIsTruncated`
#[test]
fn agent_degraded_detail_is_truncated() {
    let long = format!("{}\n\t{}", "\u{e9}".repeat(200), "x".repeat(300));
    let snapshot = agents(vec![degraded_agent(&long)]);
    let problem = find(&project(&snapshot, &options()), Kind::AgentDegraded);
    let cut = problem
        .detail
        .strip_suffix('\u{2026}')
        .unwrap_or_else(|| panic!("detail = {:?}, want an ellipsis", problem.detail));
    assert!(cut.chars().count() <= 160, "{} chars", cut.chars().count());
    assert!(
        !problem.detail.contains(['\r', '\n', '\t']),
        "{:?}",
        problem.detail
    );
}

/// Go: `TestAgentDegradedCollapsesLineBreaks`
#[test]
fn agent_degraded_collapses_line_breaks() {
    let snapshot = agents(vec![degraded_agent("first line\r\n\tsecond line")]);
    let problem = find(&project(&snapshot, &options()), Kind::AgentDegraded);
    assert_eq!(
        problem.detail,
        "docker daemon unreachable: first line second line"
    );
}

/// The cold start: Docker was never up, so no node row exists for the agent.
/// Go: `TestAgentDegradedNoNodeBinding`
#[test]
fn agent_degraded_no_node_binding() {
    let snapshot = agents(vec![Agent {
        node_id: None,
        ..degraded_agent(DOCKER_ERROR)
    }]);
    let problem = find(&project(&snapshot, &options()), Kind::AgentDegraded);
    assert_eq!(problem.node_id, "");
    assert_eq!(
        (problem.target_type.as_str(), problem.target_id.as_str()),
        ("agent", TEST_AGENT_ID)
    );
}

/// Go: `TestDegradedAndOfflineAreDistinctRows`
#[test]
fn degraded_and_offline_are_distinct_rows() {
    let snapshot = agents(vec![
        Agent {
            agent_id: "agent0".to_owned(),
            display_name: "A degraded host".to_owned(),
            ..degraded_agent(DOCKER_ERROR)
        },
        Agent {
            display_name: "Z offline host".to_owned(),
            ..agent(TEST_AGENT_ID, "worker-1", "offline")
        },
    ]);
    let found = project(&snapshot, &options());
    assert_eq!(kinds(&found), [Kind::AgentOffline, Kind::AgentDegraded]);
    assert_ne!(found[0].id, found[1].id);
}

/// Go: `TestUnknownAgentStatusIsNotAProblem`
#[test]
fn unknown_agent_status_is_not_a_problem() {
    let snapshot = agents(vec![agent(TEST_AGENT_ID, "worker-1", "weird")]);
    let found = project(&snapshot, &options());
    assert!(found.is_empty(), "{:?}", kinds(&found));
}
