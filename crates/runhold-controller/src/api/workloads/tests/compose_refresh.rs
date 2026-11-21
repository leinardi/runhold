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

//! What a Compose workload's node says about refreshing it (`workloads_test.go`:
//! `TestComposeRefreshAvailability` and `TestComposeRefreshCommandIsTheOneThatWillRun`).

use runhold_protocol::labels;
use runhold_protocol::wire::PROTOCOL_VERSION_COMPOSE_CAPABILITY;

use super::*;
use crate::compose_plan::cap::{Capability, Invocation, Project};
use crate::db::repo::agents::{self, ComposeCapabilityReport};
use crate::db::testing::memory;
use crate::inventory::consumers::testing::FakeSessions;
use crate::inventory::workload_id;

/// A node that says yes to `media` and holds the credential its image needs
/// (`eligibleCapability`).
fn eligible() -> Capability {
    Capability {
        projects: vec![Project {
            project_name: "media".to_owned(),
            refresh_eligible: true,
            invocation: Some(Invocation {
                plugin: "/usr/libexec/docker/cli-plugins/docker-compose".to_owned(),
                working_dir: "/srv/compose/media".to_owned(),
                config_files: vec!["compose.yaml".to_owned()],
                ..Invocation::default()
            }),
            ..Project::default()
        }],
        ..complete(&["index.docker.io"])
    }
}

/// A complete report with `hosts`' credentials and no project.
fn complete(hosts: &[&str]) -> Capability {
    Capability {
        capability_complete: true,
        credentials_complete: true,
        // Normalized, as `cap::sanitize` stores them: Docker Hub's is index.docker.io.
        credential_hosts: hosts.iter().map(|host| (*host).to_owned()).collect(),
        ..Capability::default()
    }
}

/// Stores a report the way the hub does (`seedComposeCapabilityRow`).
async fn seed_capability(
    db: &SqlitePool,
    protocol: i64,
    capability: Option<&Capability>,
    session: &str,
) {
    agents::set_agent_protocol_version(db, "agent-1", protocol)
        .await
        .expect("set protocol version");
    let Some(capability) = capability else {
        return;
    };
    let encoded = serde_json::to_string(capability).expect("encode capability");
    agents::update_agent_compose_capability(
        db,
        &ComposeCapabilityReport {
            agent_id: "agent-1",
            session_id: session,
            capability_json: &encoded,
            cli_version: "",
            reported_at: now(),
        },
    )
    .await
    .expect("store capability");
}

fn web(id: &str) -> ContainerSeed<'_> {
    ContainerSeed {
        id,
        name: id,
        project: "media",
        service: "web",
        image: "nginx:1",
        status: "running",
        ..ContainerSeed::default()
    }
}

/// `media/web` on `agent-1`, read with `agent-1` live on `session` (`getWorkloadJSON`).
async fn get_web(db: &SqlitePool, session: &str) -> Value {
    let sessions = Arc::new(FakeSessions::default());
    sessions.set("agent-1", session);
    let handler = handler_with(db, None, Some(sessions));
    let answer = read(
        handler
            .get(&workload_id::compose("agent-1", "media", "web"))
            .await,
    )
    .await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    answer.json()
}

/// Go: `TestComposeRefreshAvailability`
#[tokio::test]
async fn compose_refresh_availability() {
    let refused = Capability {
        projects: vec![Project {
            project_name: "media".to_owned(),
            reason: "the pinned Compose plugin is not usable".to_owned(),
            ..Project::default()
        }],
        ..complete(&["index.docker.io"])
    };
    let truncated = Capability {
        capability_complete: false,
        ..complete(&["index.docker.io"])
    };
    let no_credential = Capability {
        projects: vec![Project {
            project_name: "media".to_owned(),
            refresh_eligible: true,
            ..Project::default()
        }],
        ..complete(&[])
    };
    let not_reported = "This node's agent has not reported its Compose capability yet";
    let current = PROTOCOL_VERSION_COMPOSE_CAPABILITY;
    let cases: [(&str, i64, Option<Capability>, &str, &str); 8] = [
        ("eligible", current, Some(eligible()), "session-1", ""),
        (
            "an agent that predates capability reporting",
            0,
            None,
            "",
            "This node's agent predates Compose refresh; upgrade the agent",
        ),
        (
            "an agent that has not reported yet",
            current,
            None,
            "",
            not_reported,
        ),
        (
            "a report from a replaced connection",
            current,
            Some(eligible()),
            "session-old",
            not_reported,
        ),
        (
            "a project the node says it cannot refresh",
            current,
            Some(refused),
            "session-1",
            "The pinned Compose plugin is not usable",
        ),
        (
            "a project the node has no configuration for",
            current,
            Some(complete(&["index.docker.io"])),
            "session-1",
            "The agent has no Compose configuration for this project",
        ),
        (
            "a project missing from a truncated report",
            current,
            Some(truncated),
            "session-1",
            not_reported,
        ),
        (
            "an image whose registry the node holds no credential for",
            current,
            Some(no_credential),
            "session-1",
            "The agent holds no registry credential for index.docker.io",
        ),
    ];
    for (name, protocol, capability, report_session, want) in &cases {
        let db = memory().await;
        seed_agent(&db, "online").await;
        seed_capability(&db, *protocol, capability.as_ref(), report_session).await;
        seed_container(&db, &web("cont-1")).await;
        let workload = get_web(&db, "session-1").await;
        assert_eq!(
            workload["refreshBlockedReason"]
                .as_str()
                .unwrap_or_default(),
            *want,
            "{name}"
        );
    }
}

/// Go: `TestComposeRefreshCommandIsTheOneThatWillRun`
#[tokio::test]
async fn compose_refresh_command_is_the_one_that_will_run() {
    let db = memory().await;
    seed_agent(&db, "online").await;
    seed_capability(
        &db,
        PROTOCOL_VERSION_COMPOSE_CAPABILITY,
        Some(&eligible()),
        "session-1",
    )
    .await;
    seed_container(&db, &web("cont-1")).await;
    seed_container(&db, &web("cont-2")).await;
    // A one-off `compose run` container is not one of the project's instances: counting it would
    // pin --scale to a number that is not what is deployed.
    let one_off = format!(r#"{{"{}":"True"}}"#, labels::compose::ONE_OFF);
    seed_container(
        &db,
        &ContainerSeed {
            labels: &one_off,
            ..web("cont-oneoff")
        },
    )
    .await;
    let workload = get_web(&db, "session-1").await;
    let want = [
        "/usr/libexec/docker/cli-plugins/docker-compose",
        "--project-name",
        "media",
        "--project-directory",
        "/srv/compose/media",
        "--file",
        "/srv/compose/media/compose.yaml",
        "up",
        "--detach",
        "--pull",
        "always",
        "--no-deps",
        "--no-build",
        "--scale",
        "web=2",
        "web",
    ];
    assert_eq!(workload["refreshCommand"], serde_json::json!(want));
}
