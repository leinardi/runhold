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

//! The maintenance routes' audit rows (`TestMutatingRoutesProduceAuditEvents`'s service refresh
//! digest, node prune plan, node prune run, Compose workload refresh digest and maintenance job
//! run cases), through a live server and the fake agent.

use std::sync::Arc;

use sqlx::SqlitePool;

use runhold_protocol::labels::compose;
use runhold_protocol::wire::{
    AGENT_REPORT_VERSION, AgentReport, COMPOSE_CAPABILITY_VERSION,
    COMPOSE_PROJECTS_SNAPSHOT_VERSION, COMPOSE_REFRESH_RESULT_VERSION, ComposeCapability,
    ComposeInstanceResult, ComposeProjectCapability, ComposeProjectDeclarations,
    ComposeProjectInvocation, ComposeProjectsSnapshot, ComposeRefreshResult, HeartbeatPayload,
    MountRef, ObjectRef, PROTOCOL_VERSION,
};

use super::*;
use crate::api::Services;
use crate::config::Maintenance;
use crate::image::check::CheckResult;
use crate::image::checkmodel::STATE_UPDATE_AVAILABLE;
use crate::inventory::workload_id;
use crate::maintenance::jobs::jobs_from_config;
use crate::maintenance::refresh::{Checker, Dispatch};
use crate::maintenance::runner::Runner;
use crate::maintenance::testing::{FakeChecker, refresher, runner_parts};

const COMPOSE_PROJECT: &str = "audit-compose";
const COMPOSE_SERVICE: &str = "web";
const COMPOSE_CONTAINER: &str = "cont-audit-compose";

/// The digest the fake agent reports a Compose refresh landed on (`auditTestLandedDigest`).
const LANDED_DIGEST: &str =
    "sha256:2222222222222222222222222222222222222222222222222222222222222222";

/// The digest the registry is said to resolve the service's tag to.
const REMOTE_DIGEST: &str =
    "sha256:1111111111111111111111111111111111111111111111111111111111111111";

/// What the fake agent observed after a Compose refresh: refreshed, on [`LANDED_DIGEST`].
pub(super) fn landed() -> ComposeRefreshResult {
    ComposeRefreshResult {
        version: COMPOSE_REFRESH_RESULT_VERSION,
        determination: "refreshed".to_owned(),
        digest: LANDED_DIGEST.to_owned(),
        instances: vec![ComposeInstanceResult {
            number: 1,
            refreshed: true,
            settled: true,
            ..ComposeInstanceResult::default()
        }],
        ..ComposeRefreshResult::default()
    }
}

/// The handlers' services with the maintenance engines dispatching through the live dispatcher:
/// the default configuration's jobs, and a checker reading the seeded service as having an update
/// (Go's live server asks the real registry, which a unit test does not).
fn maintenance_services(db: &SqlitePool) -> Services {
    let mut services = Services::for_tests(db.clone(), crate::http::body::DEADLINE);
    let checker: Arc<dyn Checker> = Arc::new(FakeChecker::answering([(
        SERVICE,
        CheckResult {
            update_state: STATE_UPDATE_AVAILABLE.to_owned(),
            remote_digest: REMOTE_DIGEST.to_owned(),
            ..CheckResult::default()
        },
    )]));
    let dispatch: Arc<dyn Dispatch> = Arc::new(services.dispatcher.clone());
    let refresher = refresher(db, Arc::clone(&checker), Arc::clone(&dispatch));
    let mut parts = runner_parts(
        db,
        checker,
        dispatch,
        jobs_from_config(&Maintenance::default()).expect("the default jobs"),
    );
    parts.refresher = refresher.clone();
    parts.auditor = services.auditor.clone();
    parts.sessions = Some(Arc::new(services.hub.clone()));
    let runner = Runner::new(parts);
    services.services = services.services.clone().with_refresher(refresher.clone());
    services.workloads = services
        .workloads
        .clone()
        .with_refresh(services.dispatcher.clone(), refresher);
    services.nodes = services.nodes.clone().with_planner(runner.clone());
    services.jobs = crate::api::jobs::Handler::new(
        db.clone(),
        Arc::new(runner.clone()),
        Arc::clone(&services.scheduler) as Arc<dyn crate::api::jobs::NextRuns>,
        crate::http::body::DEADLINE,
    );
    services.runner = runner;
    services
}

/// The agent's Compose capability for the seeded project and the project's declarations
/// (`seedComposeCapability`), and the project's one running instance in the snapshot.
fn with_compose(seeding: &mut Seeding) {
    seeding.hello.protocol_version = PROTOCOL_VERSION;
    let collected_at = seeding.snapshot.collected_at.clone();
    if let Some(containers) = seeding.snapshot.containers.as_mut() {
        containers.push(ContainerRecord {
            container_id: COMPOSE_CONTAINER.to_owned(),
            name: "audit-compose-web-1".to_owned(),
            image_ref: "nginx:1".to_owned(),
            image_digest: format!("nginx@sha256:{}", "a".repeat(64)),
            status: "running".to_owned(),
            platform_os: "linux".to_owned(),
            platform_arch: "amd64".to_owned(),
            compose_project: COMPOSE_PROJECT.to_owned(),
            compose_service: COMPOSE_SERVICE.to_owned(),
            networks: Some(Vec::<ObjectRef>::new()),
            mounts: Some(Vec::<MountRef>::new()),
            labels: Some(
                [
                    (compose::PROJECT, COMPOSE_PROJECT),
                    (compose::SERVICE, COMPOSE_SERVICE),
                    (compose::CONTAINER_NUMBER, "1"),
                ]
                .into_iter()
                .map(|(key, value)| (key.to_owned(), value.to_owned()))
                .collect(),
            ),
            collected_at,
            ..ContainerRecord::default()
        });
    }
    let heartbeat = HeartbeatPayload {
        docker_available: true,
        report: AgentReport {
            version: AGENT_REPORT_VERSION,
            // Repeated from the hello: the node binding is re-derived from each report.
            self_node_id: NODE.to_owned(),
            compose: Some(ComposeCapability {
                version: COMPOSE_CAPABILITY_VERSION,
                cli_version: "v2.40.0".to_owned(),
                capability_complete: true,
                credentials_complete: true,
                credential_hosts: vec!["docker.io".to_owned()],
                projects: vec![ComposeProjectCapability {
                    project_name: COMPOSE_PROJECT.to_owned(),
                    refresh_eligible: true,
                    invocation: Some(ComposeProjectInvocation {
                        plugin: "/usr/libexec/docker/cli-plugins/docker-compose".to_owned(),
                        working_dir: "/srv/compose/audit".to_owned(),
                        config_files: vec!["compose.yaml".to_owned()],
                        ..ComposeProjectInvocation::default()
                    }),
                    ..ComposeProjectCapability::default()
                }],
                ..ComposeCapability::default()
            }),
            ..AgentReport::default()
        },
        ..HeartbeatPayload::default()
    };
    let declarations = ComposeProjectsSnapshot {
        version: COMPOSE_PROJECTS_SNAPSHOT_VERSION,
        generation: 1,
        complete: true,
        projects: vec![ComposeProjectDeclarations {
            project: COMPOSE_PROJECT.to_owned(),
            services: vec![COMPOSE_SERVICE.to_owned()],
            ..ComposeProjectDeclarations::default()
        }],
        ..ComposeProjectsSnapshot::default()
    };
    seeding.after = vec![
        (
            MessageType::Heartbeat,
            serde_json::to_value(heartbeat).expect("a heartbeat"),
        ),
        (
            MessageType::ComposeProjectsSnapshot,
            serde_json::to_value(declarations).expect("the declarations"),
        ),
    ];
}

/// Polls `query` until it lists at least `more_than + 1` events, one of them a success; the
/// events.
async fn events_after(live: &Live, query: &str, more_than: usize) -> Vec<Value> {
    let deadline = tokio::time::Instant::now() + WAIT;
    loop {
        let answer = call(&live.router, "GET", query).await;
        let listed: Value = serde_json::from_str(&answer.body).expect("JSON");
        let events = listed["events"].as_array().cloned().unwrap_or_default();
        if events.len() > more_than && events.iter().any(|event| event["result"] == "success") {
            return events;
        }
        assert!(
            tokio::time::Instant::now() < deadline,
            "{query} never listed a new success: {listed}"
        );
        tokio::time::sleep(Duration::from_millis(20)).await;
    }
}

/// The service digest refresh, the node prune preview and run, the Compose workload refresh and
/// a real job run record their rows: the refresh a `refreshed` digest outcome, the preview and the
/// run each a `node.prune` dispatch, the run and the job its `job.run` row.
/// Go: `TestMutatingRoutesProduceAuditEvents`
#[tokio::test]
#[expect(
    clippy::too_many_lines,
    reason = "one live server driven through the four routes, each row asserted where it lands"
)]
pub(in crate::http::router::tests) async fn the_maintenance_actions_produce_their_audit_rows() {
    let db = crate::db::testing::memory().await;
    let live =
        super::super::agent_flow::live_with(db.clone(), maintenance_services(&db), |router| router)
            .await;
    let (live, agent_id) = seeded_on(live, with_compose).await;

    // The service digest refresh: its row carries the digest it refreshed to.
    let answer = call(
        &live.router,
        "POST",
        &format!("/api/services/{SERVICE}/refresh-digest"),
    )
    .await;
    assert_eq!(answer.status, StatusCode::ACCEPTED, "{}", answer.body);
    let accepted: Value = serde_json::from_str(&answer.body).expect("JSON");
    let operation_id = accepted["operationId"].as_str().expect("an operation");
    let audit = call(&live.router, "GET", &format!("/api/audit/{operation_id}")).await;
    let event: Value = serde_json::from_str(&audit.body).expect("JSON");
    assert_eq!(event["action"], "service.image_digest_refresh", "{event}");
    assert_eq!(event["result"], "success", "{event}");
    assert_eq!(event["targetType"], "service", "{event}");
    assert_eq!(event["outcome"]["kind"], "digest", "{event}");
    assert_eq!(event["outcome"]["digest"]["change"], "refreshed", "{event}");

    // The node prune preview: 200 with its line, and the dispatch audited.
    let node_prunes = format!("/api/audit?target_id={NODE}&action=node.prune");
    let plan = call(
        &live.router,
        "POST",
        &format!("/api/nodes/{NODE}/prune/plan"),
    )
    .await;
    assert_eq!(plan.status, StatusCode::OK, "{}", plan.body);
    let previews = events_after(&live, &node_prunes, 0).await.len();

    // The node prune run: 202 with its run, a new dispatch, and the run's own row under the
    // prune job.
    let run = send(
        &live.router,
        request("POST", &format!("/api/nodes/{NODE}/prune"))
            .header("content-type", "application/json")
            .body(Body::from("{}"))
            .expect("a request"),
    )
    .await;
    assert_eq!(run.status, StatusCode::ACCEPTED, "{}", run.body);
    let accepted: Value = serde_json::from_str(&run.body).expect("JSON");
    assert_eq!(accepted["status"], "running", "{accepted}");
    assert!(accepted["runId"].as_str().is_some_and(|id| !id.is_empty()));
    events_after(&live, &node_prunes, previews).await;
    events_after(&live, "/api/audit?target_id=prune&action=job.run", 0).await;

    // The Compose workload refresh: the exact command, and a row whose outcome is the agent's
    // own observation.
    let workload = workload_id::compose(&agent_id, COMPOSE_PROJECT, COMPOSE_SERVICE);
    let deadline = tokio::time::Instant::now() + WAIT;
    while call(&live.router, "GET", &format!("/api/workloads/{workload}"))
        .await
        .status
        != StatusCode::OK
    {
        assert!(
            tokio::time::Instant::now() < deadline,
            "the workload never appeared"
        );
        tokio::time::sleep(Duration::from_millis(20)).await;
    }
    let refresh = call(
        &live.router,
        "POST",
        &format!("/api/workloads/{workload}/refresh-digest"),
    )
    .await;
    assert_eq!(refresh.status, StatusCode::ACCEPTED, "{}", refresh.body);
    let accepted: Value = serde_json::from_str(&refresh.body).expect("JSON");
    assert!(
        accepted["operationId"]
            .as_str()
            .is_some_and(|id| !id.is_empty())
    );
    let scale = format!("{COMPOSE_SERVICE}=1");
    assert_eq!(
        accepted["command"],
        serde_json::json!([
            "/usr/libexec/docker/cli-plugins/docker-compose",
            "--project-name",
            COMPOSE_PROJECT,
            "--project-directory",
            "/srv/compose/audit",
            "--file",
            "/srv/compose/audit/compose.yaml",
            "up",
            "--detach",
            "--pull",
            "always",
            "--no-deps",
            "--no-build",
            "--scale",
            scale,
            COMPOSE_SERVICE,
        ])
    );
    let events = events_after(
        &live,
        &format!("/api/audit?target_id={workload}&action=compose.image_digest_refresh"),
        0,
    )
    .await;
    assert_eq!(events.len(), 1, "{events:?}");
    let event = &events[0];
    assert_eq!(event["targetType"], "compose_service", "{event}");
    assert_eq!(
        event["targetName"],
        format!("{COMPOSE_PROJECT}/{COMPOSE_SERVICE}"),
        "{event}"
    );
    assert_eq!(event["outcome"]["digest"]["change"], "refreshed", "{event}");
    assert_eq!(event["outcome"]["digest"]["to"], LANDED_DIGEST, "{event}");
    assert_eq!(
        event["outcome"]["digest"]["instances"]["total"], 1,
        "{event}"
    );
    assert_eq!(
        event["outcome"]["digest"]["instances"]["refreshed"], 1,
        "{event}"
    );

    // A real job run: 202 `running`, then its `job.run` row.
    let job = send(
        &live.router,
        request("POST", "/api/jobs/digest-refresh/run")
            .header("content-type", "application/json")
            .body(Body::from(r#"{"dryRun":false}"#))
            .expect("a request"),
    )
    .await;
    assert_eq!(job.status, StatusCode::ACCEPTED, "{}", job.body);
    let accepted: Value = serde_json::from_str(&job.body).expect("JSON");
    assert_eq!(accepted["status"], "running", "{accepted}");
    events_after(
        &live,
        "/api/audit?target_id=digest-refresh&action=job.run",
        0,
    )
    .await;
}

/// Through the checked router, the refusals of the four routes answer in the contract's shape: an
/// unknown service, workload or node, a workload that is not a Compose one, a malformed prune body
/// and a node whose agent is offline.
#[tokio::test]
async fn the_maintenance_refusals_answer_in_the_contract_s_shape() {
    use crate::http::auth::Authenticator;
    use crate::http::router::tests::{checked, request, send};
    use crate::http::router::{App, TableOptions, route_table};

    let db = crate::db::testing::memory().await;
    crate::maintenance::testing::seed_node(&db, "node-offline", Some(("agent-1", "offline")), None)
        .await;
    let router = checked(App::new(
        route_table(&TableOptions::default()),
        Authenticator::None,
        maintenance_services(&db),
    ));
    let compose = workload_id::compose("agent-1", "media", "web");
    for (path, body, status, code) in [
        ("/api/services/missing/refresh-digest", "", 404, "not_found"),
        (
            "/api/workloads/svc-1/refresh-digest",
            "",
            400,
            "unsupported_target",
        ),
        (
            &*format!("/api/workloads/{compose}/refresh-digest"),
            "",
            404,
            "not_found",
        ),
        ("/api/nodes/missing/prune/plan", "", 404, "not_found"),
        ("/api/nodes/missing/prune", "{}", 404, "not_found"),
        (
            "/api/nodes/missing/prune",
            r#"{"override":"#,
            400,
            "invalid_body",
        ),
        ("/api/nodes/node-offline/prune", "{}", 409, "agent_offline"),
    ] {
        let answer = send(
            &router,
            request("POST", path)
                .header("content-type", "application/json")
                .body(Body::from(body.to_owned()))
                .expect("a request"),
        )
        .await;
        assert_eq!(answer.status.as_u16(), status, "{path}: {answer:?}");
        assert_eq!(answer.code(), code, "{path}");
    }
}
