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
async fn seed_capability(db: &SqlitePool, capability: Option<&Capability>, session: &str) {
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
    let cases: [(&str, Option<Capability>, &str, &str); 7] = [
        ("eligible", Some(eligible()), "session-1", ""),
        ("an agent that has not reported yet", None, "", not_reported),
        (
            "a report from a replaced connection",
            Some(eligible()),
            "session-old",
            not_reported,
        ),
        (
            "a project the node says it cannot refresh",
            Some(refused),
            "session-1",
            "The pinned Compose plugin is not usable",
        ),
        (
            "a project the node has no configuration for",
            Some(complete(&["index.docker.io"])),
            "session-1",
            "The agent has no Compose configuration for this project",
        ),
        (
            "a project missing from a truncated report",
            Some(truncated),
            "session-1",
            not_reported,
        ),
        (
            "an image whose registry the node holds no credential for",
            Some(no_credential),
            "session-1",
            "The agent holds no registry credential for index.docker.io",
        ),
    ];
    for (name, capability, report_session, want) in &cases {
        let db = memory().await;
        seed_agent(&db, "online").await;
        seed_capability(&db, capability.as_ref(), report_session).await;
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
    seed_capability(&db, Some(&eligible()), "session-1").await;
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

/// QA-172 (Q-1): a Compose workload whose running digest could not be read reads unknown and its
/// refresh is blocked with the reason, which the refresh route answers as its refusal before
/// anything is planned or dispatched; the same workload with a running digest is offered.
#[tokio::test]
async fn an_unknown_running_digest_blocks_the_compose_refresh() {
    for (name, digest, state, blocked) in [
        (
            "no running digest",
            "",
            "unknown",
            "Its running digest could not be read, so nothing was compared and there is nothing \
             to refresh to",
        ),
        ("an older digest", "sha256:old", "update-available", ""),
    ] {
        let db = memory().await;
        seed_agent(&db, "online").await;
        seed_capability(&db, Some(&eligible()), "session-1").await;
        seed_container(
            &db,
            &ContainerSeed {
                image_digest: digest,
                platform: Some(("linux", "amd64")),
                ..web("cont-1")
            },
        )
        .await;
        sqlx::query(
            "INSERT INTO image_checks (image_ref, platform, remote_digest, last_check_at, \
             last_success_at) VALUES ('nginx:1', 'linux/amd64', 'sha256:new', 100, 100)",
        )
        .execute(&db)
        .await
        .expect("seed the check");
        let workload = get_web(&db, "session-1").await;
        assert_eq!(workload["updateState"], state, "{name}");
        assert_eq!(
            workload["refreshBlockedReason"]
                .as_str()
                .unwrap_or_default(),
            blocked,
            "{name}"
        );
    }
}
/// QA-172 (Q-1): the refresh route refuses a Compose workload whose running digest could not be
/// read with the workload's own blocked reason, before anything is claimed or dispatched: no audit
/// row, no history row. The same workload on a known older digest goes past the refusal and
/// reaches the dispatcher, which records its intent, so the counts would see a dispatch.
#[tokio::test]
async fn the_compose_refresh_route_refuses_an_unknown_running_digest() {
    use crate::api::testing::{dispatcher, idle_hub};
    use crate::image::check::CheckResult;
    use crate::maintenance::testing::{FakeChecker, FakeDispatch, refresher};

    for (name, digest, refused) in [
        ("no running digest", "", true),
        ("an older digest", "sha256:old", false),
    ] {
        let db = memory().await;
        seed_agent(&db, "online").await;
        seed_capability(&db, Some(&eligible()), "session-1").await;
        seed_container(
            &db,
            &ContainerSeed {
                image_digest: digest,
                platform: Some(("linux", "amd64")),
                ..web("cont-1")
            },
        )
        .await;
        sqlx::query(
            "INSERT INTO image_checks (image_ref, platform, remote_digest, last_check_at, \
             last_success_at) VALUES ('nginx:1', 'linux/amd64', 'sha256:new', 100, 100)",
        )
        .execute(&db)
        .await
        .expect("seed the check");
        let sessions = Arc::new(FakeSessions::default());
        sessions.set("agent-1", "session-1");
        let unused = FakeChecker::answering([("unused", CheckResult::default())]);
        let handler = handler_with(&db, None, Some(sessions)).with_refresh(
            dispatcher(&db, idle_hub(&db)),
            refresher(&db, Arc::new(unused), Arc::new(FakeDispatch::succeeding())),
        );
        let answer = read(
            handler
                .refresh_digest(None, &workload_id::compose("agent-1", "media", "web"))
                .await,
        )
        .await;
        let audited: i64 = sqlx::query_scalar("SELECT COUNT(*) FROM audit_events")
            .fetch_one(&db)
            .await
            .expect("count audit rows");
        let history: i64 = sqlx::query_scalar("SELECT COUNT(*) FROM image_update_history")
            .fetch_one(&db)
            .await
            .expect("count history rows");
        if refused {
            assert_eq!(answer.status, 409, "{name}: {}", answer.body);
            assert_eq!(answer.code(), "refresh_blocked", "{name}");
            assert_eq!(
                answer.json()["message"],
                "Its running digest could not be read, so nothing was compared and there is \
                 nothing to refresh to",
                "{name}"
            );
            assert_eq!(
                (audited, history),
                (0, 0),
                "{name}: nothing claimed or dispatched"
            );
        } else {
            assert_eq!(answer.status, 202, "{name}: {}", answer.body);
            assert_eq!(audited, 1, "{name}: the dispatch records its intent");
        }
    }
}
