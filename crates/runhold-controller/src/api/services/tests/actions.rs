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

//! The service inspect (`actions_test.go`'s inspect tests) and its live stats (`stats_test.go`).

use runhold_protocol::labels::Defaults;
use sqlx::SqlitePool;

use super::super::Handler;
use crate::api::testing::{
    FakePresence, Read, answer_once, audit_rows, idle_reader, read, reader, served,
};
use crate::db::repo::containers::{self, UpsertContainer};
use crate::db::testing::memory;
use crate::hub::testing::test_clock;

async fn seed_service(db: &SqlitePool, service_id: &str, agent_id: Option<&str>) {
    if let Some(agent_id) = agent_id {
        crate::hub::testing::enroll(db, agent_id, agent_id).await;
    }
    sqlx::query(
        "INSERT INTO services (service_id, agent_id, name, mode, image_ref, collected_at) \
         VALUES (?, ?, ?, 'replicated', 'nginx:latest', '2026-11-20T10:00:00Z')",
    )
    .bind(service_id)
    .bind(agent_id)
    .bind(service_id)
    .execute(db)
    .await
    .expect("seed service");
}

/// A task container of `service_id` (`seedContainer`).
async fn seed_container(
    db: &SqlitePool,
    id: &str,
    service_id: &str,
    status: &str,
    agent: Option<&str>,
) {
    containers::upsert_container(
        db,
        &UpsertContainer {
            container_id: id.to_owned(),
            agent_id: agent.map(str::to_owned),
            name: id.to_owned(),
            image_ref: "nginx:latest".to_owned(),
            status: status.to_owned(),
            swarm_service_id: Some(service_id.to_owned()),
            collected_at: "2026-01-01T00:00:00Z".to_owned(),
            ..UpsertContainer::default()
        },
    )
    .await
    .expect("seed container");
}

fn handler(db: &SqlitePool, reader: crate::api::common::inspect::Reader) -> Handler {
    Handler::new(db.clone(), Defaults::default(), reader, test_clock())
}

/// An inspect is a read through the unaudited path, and it goes to the leader claimant, not to
/// the row's agent, which names the session whose snapshot last upserted the row. The claim is
/// unconfirmed, which a read accepts. Environment values and a log driver's token never leave.
/// Go: `TestServiceInspect_ReturnsTheDocumentUnaudited`
#[tokio::test]
async fn service_inspect_returns_the_document_unaudited() {
    let db = memory().await;
    seed_service(&db, "svc-inspect", Some("agent-svc-former-leader")).await;
    let (fixture, mut clients) = served(&db, &["agent-svc-inspect"]).await;
    let asked = answer_once(
        clients.remove(0),
        concat!(
            r#"{"ID":"svc-inspect","#,
            r#""Spec":{"TaskTemplate":{"ContainerSpec":{"Env":["DB_PASSWORD=hunter2"]},"#,
            r#""LogDriver":{"Name":"splunk","Options":{"splunk-token":"tok","max-size":"10m"}}}},"#,
            r#""PreviousSpec":{"TaskTemplate":{"ContainerSpec":{"Env":["DB_PASSWORD=older"]}}}}"#
        )
        .as_bytes()
        .to_vec(),
    );
    let handler = handler(
        &db,
        reader(
            &db,
            fixture.hub.clone(),
            FakePresence::claimant("agent-svc-inspect"),
        ),
    );
    let answer = read(handler.inspect("svc-inspect").await).await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    assert_eq!(
        answer.body,
        concat!(
            r#"{"ID":"svc-inspect","#,
            r#""PreviousSpec":{"TaskTemplate":{"ContainerSpec":{"Env":["DB_PASSWORD=[redacted]"]}}},"#,
            r#""Spec":{"TaskTemplate":{"ContainerSpec":{"Env":["DB_PASSWORD=[redacted]"]},"#,
            r#""LogDriver":{"Name":"splunk","Options":{"max-size":"10m","splunk-token":"[redacted]"}}}}}"#
        )
    );
    assert_eq!(
        asked.await.expect("the claimant answered").action,
        "inspect.service"
    );
    assert_eq!(audit_rows(&db).await, 0);
}

/// With no connected agent claiming the Swarm leadership there is no manager to ask: the 502
/// every manager-only read gives, not a dispatch to the row's agent.
/// Go: `TestServiceInspect_NoManager`
#[tokio::test]
async fn service_inspect_no_manager() {
    let db = memory().await;
    seed_service(&db, "svc-inspect-no-manager", Some("agent-svc-row")).await;
    let answer = read(
        handler(&db, idle_reader(&db))
            .inspect("svc-inspect-no-manager")
            .await,
    )
    .await;
    assert_eq!(
        (answer.status, answer.code()),
        (502, "no_manager".to_owned())
    );
}

/// The row lookup comes before routing, so an unknown service is a 404 even while a manager is
/// there to ask.
/// Go: `TestServiceInspect_NotFound`
#[tokio::test]
async fn service_inspect_not_found() {
    let db = memory().await;
    let reader = crate::api::common::inspect::Reader {
        router: FakePresence::claimant("agent-svc-manager").router(),
        ..idle_reader(&db)
    };
    let answer = read(handler(&db, reader).inspect("svc-does-not-exist").await).await;
    assert_eq!(answer.status, 404);
}

/// `GET /api/services/{id}/stats`, answered 200 for `service_id`.
async fn stats(handler: &Handler, service_id: &str) -> serde_json::Value {
    let answer: Read = read(handler.stats(service_id).await).await;
    assert_eq!(answer.status, 200, "{}", answer.body);
    let body = answer.json();
    assert_eq!(body["serviceId"], service_id);
    body
}

/// Go: `TestServiceStats_NotFound`
#[tokio::test]
async fn service_stats_not_found() {
    let db = memory().await;
    let answer = read(handler(&db, idle_reader(&db)).stats("nope").await).await;
    assert_eq!(answer.status, 404);
}

/// A service with no running replica answers 200 with null readings.
/// Go: `TestServiceStats_NoRunningContainers`
#[tokio::test]
async fn service_stats_no_running_containers() {
    let db = memory().await;
    seed_service(&db, "svc-idle", None).await;
    seed_container(&db, "ctr-stopped", "svc-idle", "exited", None).await;
    let body = stats(&handler(&db, idle_reader(&db)), "svc-idle").await;
    assert_eq!(
        (body["containers"].as_u64(), body["sampled"].as_u64()),
        (Some(0), Some(0))
    );
    assert!(
        body["cpuPercent"].is_null() && body["memoryBytes"].is_null(),
        "{body}"
    );
}

/// A running replica whose agent is unknown is counted but not sampled: a partial aggregate, not
/// an idle service.
/// Go: `TestServiceStats_RunningContainerWithoutAgent_CountedButNotSampled`
#[tokio::test]
async fn service_stats_running_container_without_agent_counted_but_not_sampled() {
    let db = memory().await;
    seed_service(&db, "svc-orphan", None).await;
    seed_container(&db, "ctr-running", "svc-orphan", "running", None).await;
    let body = stats(&handler(&db, idle_reader(&db)), "svc-orphan").await;
    assert_eq!(
        (body["containers"].as_u64(), body["sampled"].as_u64()),
        (Some(1), Some(0))
    );
    assert!(body["cpuPercent"].is_null(), "{body}");
}

/// A replica whose engine could not confirm per-container accounting still contributes, and is
/// counted in `unconfirmed`; a failed replica contributes nothing and is not counted as sampled.
/// Go: `TestServiceStats_UnconfirmedReplicas`
#[tokio::test]
async fn service_stats_unconfirmed_replicas() {
    let db = memory().await;
    seed_service(&db, "svc-mixed", None).await;
    let (fixture, mut clients) = served(&db, &["agent-svc"]).await;
    for id in ["ctr-ok", "ctr-none", "ctr-gone"] {
        seed_container(&db, id, "svc-mixed", "running", Some("agent-svc")).await;
    }
    let asked = answer_once(
        clients.remove(0),
        concat!(
            r#"[{"containerId":"ctr-ok","memoryBytes":100,"accounting":"confirmed"},"#,
            r#"{"containerId":"ctr-none","memoryBytes":50,"accounting":"cgroup_driver_none"},"#,
            r#"{"containerId":"ctr-gone","err":"no such container"}]"#
        )
        .as_bytes()
        .to_vec(),
    );
    let handler = handler(
        &db,
        reader(&db, fixture.hub.clone(), FakePresence::no_sessions()),
    );
    let body = stats(&handler, "svc-mixed").await;
    assert_eq!(
        (
            body["containers"].as_u64(),
            body["sampled"].as_u64(),
            body["unconfirmed"].as_u64()
        ),
        (Some(3), Some(2), Some(1)),
        "{body}"
    );
    assert_eq!(body["memoryBytes"].as_u64(), Some(150), "{body}");
    let asked = asked.await.expect("the agent answered");
    assert_eq!(
        (asked.action.as_str(), asked.target_id.as_str()),
        ("stats.containers", "svc-mixed")
    );
}
