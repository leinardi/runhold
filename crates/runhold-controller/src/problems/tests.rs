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

//! `internal/problems`'s tests: the shared fixtures (`problems_test.go`) and, one module per Go
//! file, each rule's tests.

mod agent;
mod container;
mod disk;
mod prune;
mod refresh;
mod registry;
mod service;

use jiff::{SignedDuration, Timestamp};
use runhold_protocol::labels::Defaults;

use super::{Kind, Options, Problem, Snapshot, project};
use crate::db::repo::agent_telemetry::AgentTelemetry;
use crate::db::repo::agents::Agent;
use crate::db::repo::containers::Container;
use crate::db::repo::image_checks::ImageCheck;
use crate::db::repo::image_update_history::ImageUpdateHistory;
use crate::db::repo::nodes::Node;
use crate::db::repo::services::Service;
use crate::db::stamp;
use crate::image::checkmodel::CheckTarget;
use crate::image::state;

const TEST_IMAGE_REF: &str = "nginx:latest";
const TEST_DIGEST: &str = "sha256:aaaa";
const TEST_OLD_DIGEST: &str = "sha256:bbbb";
const TEST_SERVICE_ID: &str = "svc1";
const TEST_AGENT_ID: &str = "agent1";

/// `testNow`.
fn now() -> Timestamp {
    "2026-09-04T12:00:00Z".parse().expect("a timestamp")
}

/// `testNow` minus `minutes`.
fn ago(minutes: i64) -> Timestamp {
    now() - SignedDuration::from_mins(minutes)
}

/// `testOptions`.
fn options() -> Options {
    Options {
        now: now(),
        disk_warn_percent: 85,
        disk_critical_percent: 95,
        disk_stale_after: SignedDuration::from_mins(30),
        restart_window: SignedDuration::from_mins(15),
        ..Options::default()
    }
}

/// `text`: an empty value is NULL.
fn text(value: &str) -> Option<String> {
    (!value.is_empty()).then(|| value.to_owned())
}

/// `rfc3339`.
fn rfc3339(at: Timestamp) -> Option<String> {
    text(&stamp::rfc3339(at))
}

/// A healthy replicated service running [`TEST_IMAGE_REF`] at `digest` (`service`).
fn service(digest: &str) -> Service {
    Service {
        service_id: TEST_SERVICE_ID.to_owned(),
        name: "api".to_owned(),
        mode: "replicated".to_owned(),
        replicas_desired: Some(2),
        replicas_running: Some(2),
        image_ref: TEST_IMAGE_REF.to_owned(),
        image_digest: text(digest),
        ..Service::default()
    }
}

/// A service whose `runhold.declared-image` label points its check at another registry, so its
/// declared and resolved references differ (`declaredImageService`).
fn declared_image_service() -> Service {
    Service {
        labels: text(r#"{"runhold.declared-image":"registry.example.com/team/nginx:latest"}"#),
        ..service(TEST_OLD_DIGEST)
    }
}

/// The reference the engine stores `service`'s check under, computed as the projection looks
/// it up (`resolvedRef`).
fn resolved_ref(service: &Service) -> String {
    state::resolved_ref_for_target(&CheckTarget::from_service(service), &Defaults::default())
}

/// `successfulCheck`.
fn successful_check(image_ref: &str) -> ImageCheck {
    ImageCheck {
        image_ref: image_ref.to_owned(),
        platform: "linux/amd64".to_owned(),
        remote_digest: text(TEST_DIGEST),
        last_check_at: ago(1).as_second(),
        last_success_at: Some(ago(1).as_second()),
        ..ImageCheck::default()
    }
}

/// `failedCheck`.
fn failed_check(image_ref: &str, class: &str, detail: &str) -> ImageCheck {
    ImageCheck {
        image_ref: image_ref.to_owned(),
        platform: "linux/amd64".to_owned(),
        failure_class: text(class),
        failure_detail: text(detail),
        last_check_at: ago(1).as_second(),
        last_success_at: Some(ago(60).as_second()),
        ..ImageCheck::default()
    }
}

/// `failedRefresh`.
fn failed_refresh(
    target_type: &str,
    target_id: &str,
    failure_class: &str,
    started_at: Timestamp,
) -> ImageUpdateHistory {
    ImageUpdateHistory {
        id: "run1".to_owned(),
        target_type: target_type.to_owned(),
        target_id: target_id.to_owned(),
        target_name: text("api"),
        image_ref: TEST_IMAGE_REF.to_owned(),
        outcome: "failed".to_owned(),
        failure_class: text(failure_class),
        actor: "scheduler".to_owned(),
        started_at: started_at.as_second(),
        ..ImageUpdateHistory::default()
    }
}

/// An agent row with only what the projection reads set, as Go's `db.Agent{…}` literals.
fn agent(agent_id: &str, hostname: &str, status: &str) -> Agent {
    Agent {
        agent_id: agent_id.to_owned(),
        token_hash: String::new(),
        hostname: hostname.to_owned(),
        display_name: String::new(),
        os: String::new(),
        arch: String::new(),
        engine_version: String::new(),
        swarm_role: String::new(),
        status: status.to_owned(),
        enrolled_at: Timestamp::UNIX_EPOCH,
        last_seen_at: None,
        last_error: None,
        node_id: None,
        offline_since: None,
        revoked_at: None,
        protocol_version: 0,
        compose_cli_version: None,
        compose_capability: None,
        compose_capability_session: None,
        compose_capability_at: None,
        agent_version: String::new(),
    }
}

/// A node bound to `agent_id`.
fn node(node_id: &str, agent_id: &str, hostname: &str) -> Node {
    Node {
        node_id: node_id.to_owned(),
        agent_id: text(agent_id),
        hostname: hostname.to_owned(),
        ..Node::default()
    }
}

/// A disk reading taken now (`reading`).
fn reading(available: bool, total: i64, used: i64) -> AgentTelemetry {
    AgentTelemetry {
        agent_id: TEST_AGENT_ID.to_owned(),
        disk_available: available,
        docker_root_dir: "/var/lib/docker".to_owned(),
        disk_total_bytes: available.then_some(total),
        disk_used_bytes: available.then_some(used),
        collected_at: stamp::rfc3339(now()),
        ..AgentTelemetry::default()
    }
}

fn kinds(found: &[Problem]) -> Vec<Kind> {
    found.iter().map(|problem| problem.kind).collect()
}

fn has(found: &[Problem], kind: Kind) -> bool {
    found.iter().any(|problem| problem.kind == kind)
}

fn find(found: &[Problem], kind: Kind) -> Problem {
    found
        .iter()
        .find(|problem| problem.kind == kind)
        .cloned()
        .unwrap_or_else(|| panic!("no {kind:?} problem in {:?}", kinds(found)))
}

/// Danger rows come first, and the order within a band is the projection's, not the query's.
/// Go: `TestOrderingIsDeterministic`
#[test]
fn ordering_is_deterministic() {
    // The disk reading comes from a second agent, still reporting: an offline agent's telemetry
    // is frozen and deliberately not projected.
    let snapshot = Snapshot {
        services: vec![Service {
            replicas_running: Some(0),
            ..service(TEST_DIGEST)
        }],
        agents: vec![
            agent(TEST_AGENT_ID, "worker-1", "offline"),
            agent("agent2", "worker-2", "online"),
        ],
        nodes: vec![
            node("node1", TEST_AGENT_ID, "worker-1"),
            node("node2", "agent2", "worker-2"),
        ],
        telemetry: vec![AgentTelemetry {
            agent_id: "agent2".to_owned(),
            ..reading(true, 100, 99)
        }],
        containers: vec![Container {
            container_id: "c1".to_owned(),
            name: "web".to_owned(),
            status: "running".to_owned(),
            health_status: text("unhealthy"),
            ..Container::default()
        }],
        ..Snapshot::default()
    };
    assert_eq!(
        kinds(&project(&snapshot, &options())),
        [
            Kind::ReplicaDeficit,
            Kind::ContainerUnhealthy,
            Kind::NodeDiskPressure,
            Kind::AgentOffline,
        ]
    );
}

/// Go: `TestEmptySnapshot`
#[test]
fn empty_snapshot() {
    let found = project(&Snapshot::default(), &options());
    assert!(found.is_empty(), "{:?}", kinds(&found));
}
