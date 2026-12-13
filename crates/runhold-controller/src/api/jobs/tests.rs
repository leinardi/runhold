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

//! The jobs routes (`internal/api/jobs/handler_test.go`), and the trigger's audit coverage row
//! (`internal/server/audit_coverage_test.go`'s `maintenance job run`).

use std::collections::HashMap;
use std::sync::Arc;
use std::sync::Mutex;
use std::time::Duration;

use axum::body::Body;
use bytes::Bytes;
use clock::Clock;
use http::{HeaderMap, StatusCode};
use jiff::Timestamp;
use jiff::tz::TimeZone;
use runhold_protocol::go_json::GoTime;
use serde_json::{Value, json};
use sqlx::SqlitePool;

use super::{Handler, Jobs, NextRuns};
use crate::api::testing::read;
use crate::audit::Trigger;
use crate::auth::identity::{Identity, Role, Source};
use crate::config::{Maintenance, PrunePolicy};
use crate::db::repo::ops_history::{self, FinishedOpsRun, NewOpsRun};
use crate::db::testing::memory;
use crate::hub::testing::test_clock;
use crate::maintenance::jobs::{JobDefinition, jobs_from_config};
use crate::maintenance::model::{
    JOB_NAME_DIGEST_REFRESH, JOB_NAME_IMAGE_SCAN, JOB_NAME_PRUNE, JobType,
};
use crate::maintenance::report::{RunReport, RunSummary, TargetResult};
use crate::maintenance::runner::{RunError, RunOptions, Runner};
use crate::maintenance::targets::{JobTargetNode, JobTargets, TargetsError};
use crate::maintenance::testing::FakeChecker;

type Answer = fn() -> Result<RunReport, RunError>;

/// A runner answering canned values (`fakeRunner`).
struct FakeJobs {
    jobs: Vec<JobDefinition>,
    run: Answer,
    run_async: Answer,
    targets: HashMap<String, JobTargets>,
    asked: Mutex<Vec<RunOptions>>,
}

impl Default for FakeJobs {
    fn default() -> Self {
        Self {
            jobs: Vec::new(),
            run: || Ok(report("dry-1", "completed", true)),
            run_async: || Ok(report("async-1", "running", false)),
            targets: HashMap::new(),
            asked: Mutex::new(Vec::new()),
        }
    }
}

impl Jobs for FakeJobs {
    fn jobs(&self) -> Vec<JobDefinition> {
        self.jobs.clone()
    }

    fn run<'call>(
        &'call self,
        _job_name: &'call str,
        options: RunOptions,
    ) -> futures_util::future::BoxFuture<'call, Result<RunReport, RunError>> {
        self.asked.lock().expect("lock").push(options);
        Box::pin(std::future::ready((self.run)()))
    }

    fn run_async<'call>(
        &'call self,
        _job_name: &'call str,
        options: RunOptions,
    ) -> futures_util::future::BoxFuture<'call, Result<RunReport, RunError>> {
        self.asked.lock().expect("lock").push(options);
        Box::pin(std::future::ready((self.run_async)()))
    }

    fn resolve_job_targets(
        &self,
    ) -> futures_util::future::BoxFuture<'_, Result<HashMap<String, JobTargets>, TargetsError>>
    {
        Box::pin(std::future::ready(Ok(self.targets.clone())))
    }
}

/// Next runs from a table (`fakeScheduler`).
#[derive(Default)]
struct FakeNextRuns(HashMap<String, Option<jiff::ZonedDateTime>>);

impl NextRuns for FakeNextRuns {
    fn next_run(&self, job_name: &str) -> Option<Option<jiff::ZonedDateTime>> {
        self.0.get(job_name).cloned()
    }
}

fn report(run_id: &str, status: &'static str, dry_run: bool) -> RunReport {
    let started: Timestamp = "2026-11-18T10:00:00Z".parse().expect("a timestamp");
    RunReport {
        run_id: run_id.to_owned(),
        job_name: JOB_NAME_DIGEST_REFRESH.to_owned(),
        job_type: JobType::DigestRefresh,
        trigger: Trigger::Manual,
        actor: "unknown".to_owned(),
        status,
        dry_run,
        started: GoTime::utc(started),
        ended: GoTime::default(),
        summary: RunSummary::default(),
        targets: Vec::new(),
        notes: Vec::new(),
        skip_reason: String::new(),
        prune_policy: None,
        notify: crate::maintenance::jobs::NotifyPolicy::default(),
    }
}

/// The three jobs a default configuration defines, in name order.
fn default_jobs() -> Vec<JobDefinition> {
    jobs_from_config(&Maintenance::default()).expect("the default jobs")
}

fn job(name: &str) -> JobDefinition {
    default_jobs()
        .into_iter()
        .find(|job| job.name == name)
        .expect("a default job")
}

fn handler(db: &SqlitePool, jobs: FakeJobs, next: FakeNextRuns) -> Handler {
    Handler::new(
        db.clone(),
        Arc::new(jobs),
        Arc::new(next),
        crate::http::body::DEADLINE,
    )
}

async fn insert_run(
    db: &SqlitePool,
    run_id: &str,
    job_name: &str,
    job_type: &str,
    started: Timestamp,
) {
    ops_history::insert_ops_run(
        db,
        &NewOpsRun {
            run_id,
            job_name,
            job_type,
            trigger: "schedule",
            actor: "scheduler",
            status: "running",
            dry_run: false,
            started_at: started,
        },
    )
    .await
    .expect("insert the run");
}

async fn finish_run(db: &SqlitePool, run_id: &str, ended: Timestamp, summary: &str, detail: &str) {
    ops_history::finish_ops_run(
        db,
        &FinishedOpsRun {
            run_id,
            status: "completed",
            ended_at: ended,
            summary_json: summary,
            detail_json: detail,
        },
    )
    .await
    .expect("finish the run");
}

fn items(body: &Value) -> HashMap<String, Value> {
    body["items"]
        .as_array()
        .expect("items")
        .iter()
        .map(|item| {
            (
                item["name"].as_str().expect("a name").to_owned(),
                item.clone(),
            )
        })
        .collect()
}

async fn trigger(
    handler: &Handler,
    identity: Option<&Identity>,
    body: Body,
) -> crate::api::testing::Read {
    read(
        handler
            .run(
                identity,
                JOB_NAME_DIGEST_REFRESH,
                &HeaderMap::new(),
                None,
                body,
            )
            .await,
    )
    .await
}

/// Go: `TestList_ReturnsJobsWithNextRunAndLastRun`
#[tokio::test]
async fn the_list_carries_next_and_last_runs() {
    let db = memory().await;
    let started: Timestamp = "2026-11-18T09:59:00Z".parse().expect("a timestamp");
    insert_run(
        &db,
        "run-1",
        JOB_NAME_DIGEST_REFRESH,
        "digest_refresh",
        started,
    )
    .await;
    finish_run(
        &db,
        "run-1",
        started + Duration::from_secs(1),
        r#"{"scanned":1,"updated":1,"skipped":0,"failed":0}"#,
        "[]",
    )
    .await;
    let mut scan = job(JOB_NAME_IMAGE_SCAN);
    scan.enabled = false;
    let next = jiff::ZonedDateTime::new(
        "2026-11-18T11:00:00Z".parse().expect("a timestamp"),
        TimeZone::UTC,
    );
    let next_runs = FakeNextRuns(HashMap::from([(
        JOB_NAME_DIGEST_REFRESH.to_owned(),
        Some(next),
    )]));
    let jobs = FakeJobs {
        jobs: vec![job(JOB_NAME_DIGEST_REFRESH), scan],
        ..FakeJobs::default()
    };
    let answer = read(handler(&db, jobs, next_runs).list().await).await;
    assert_eq!(answer.status, 200);
    let body = answer.json();
    assert_eq!(body["total"], 2);
    assert_eq!(body["items"][0]["name"], JOB_NAME_DIGEST_REFRESH);
    assert_eq!(body["items"][0]["nextRun"], "2026-11-18T11:00:00Z");
    assert_eq!(body["items"][0]["lastRun"]["runId"], "run-1");
    assert_eq!(body["items"][0]["lastRun"]["status"], "completed");
    assert!(
        body["items"][0]["lastRun"].get("targets").is_none(),
        "no lines in the list"
    );
    assert_eq!(body["items"][1]["name"], JOB_NAME_IMAGE_SCAN);
    assert!(body["items"][1].get("nextRun").is_none());
    assert!(body["items"][1].get("lastRun").is_none());
}

/// A registered entry the scheduler has not started yet has Go's zero time as its next run.
#[tokio::test]
async fn an_entry_not_started_reports_the_zero_time() {
    let db = memory().await;
    let next_runs = FakeNextRuns(HashMap::from([(JOB_NAME_DIGEST_REFRESH.to_owned(), None)]));
    let jobs = FakeJobs {
        jobs: vec![job(JOB_NAME_DIGEST_REFRESH)],
        ..FakeJobs::default()
    };
    let body = read(handler(&db, jobs, next_runs).list().await)
        .await
        .json();
    assert_eq!(body["items"][0]["nextRun"], "0001-01-01T00:00:00Z");
}

/// Go: `TestList_ReturnsTargetNodesPerJob`
#[tokio::test]
async fn the_list_carries_each_job_s_target_nodes() {
    let db = memory().await;
    let node = |node_id: &str, state: &str| JobTargetNode {
        node_id: node_id.to_owned(),
        agent_id: String::new(),
        hostname: format!("{node_id}.local"),
        agent_state: state.to_owned(),
    };
    let jobs = FakeJobs {
        jobs: default_jobs(),
        targets: HashMap::from([
            (
                JOB_NAME_DIGEST_REFRESH.to_owned(),
                JobTargets {
                    nodes: vec![node("node-1", "online")],
                    workload_count: None,
                },
            ),
            (JOB_NAME_IMAGE_SCAN.to_owned(), JobTargets::default()),
            (
                JOB_NAME_PRUNE.to_owned(),
                JobTargets {
                    nodes: vec![node("node-2", "offline")],
                    workload_count: None,
                },
            ),
        ]),
        ..FakeJobs::default()
    };
    let body = read(handler(&db, jobs, FakeNextRuns::default()).list().await)
        .await
        .json();
    let by_name = items(&body);
    assert_eq!(
        by_name[JOB_NAME_DIGEST_REFRESH]["targetNodes"],
        json!([{"nodeId": "node-1", "hostname": "node-1.local", "agentState": "online"}])
    );
    assert_eq!(by_name[JOB_NAME_IMAGE_SCAN]["targetNodes"], json!([]));
    assert_eq!(
        by_name[JOB_NAME_PRUNE]["targetNodes"][0]["agentState"],
        "offline"
    );
}

/// Go: `TestList_ReturnsScopeConfigKeyAndWorkloadCount`
#[tokio::test]
async fn the_list_carries_scope_config_key_and_workload_count() {
    let db = memory().await;
    let mut config = Maintenance::default();
    config.digest_refresh.targets.swarm_services.enabled = true;
    config.digest_refresh.targets.compose_containers.enabled = false;
    config
        .digest_refresh
        .targets
        .swarm_services
        .include_labels
        .insert("runhold.scope".to_owned(), "core".to_owned());
    config.digest_refresh.notify.on_failure = true;
    config.prune.targets.nodes = vec!["all".to_owned()];
    let jobs = FakeJobs {
        jobs: jobs_from_config(&config).expect("the jobs"),
        targets: HashMap::from([(
            JOB_NAME_DIGEST_REFRESH.to_owned(),
            JobTargets {
                nodes: Vec::new(),
                workload_count: Some(42),
            },
        )]),
        ..FakeJobs::default()
    };
    let body = read(handler(&db, jobs, FakeNextRuns::default()).list().await)
        .await
        .json();
    let by_name = items(&body);
    let digest = &by_name[JOB_NAME_DIGEST_REFRESH];
    assert_eq!(digest["configKey"], "maintenance.digest_refresh");
    assert_eq!(digest["notifyOnFailure"], true);
    assert_eq!(digest["workloadCount"], 42);
    assert_eq!(
        digest["scope"],
        json!({"swarmServices": {"includeLabels": {"runhold.scope": "core"}, "excludeLabels": {}}})
    );
    let scan = &by_name[JOB_NAME_IMAGE_SCAN];
    assert_eq!(scan["configKey"], "maintenance.image_scan");
    assert_eq!(scan["scope"], json!({}));
    assert!(scan.get("workloadCount").is_none());
    let prune = &by_name[JOB_NAME_PRUNE];
    assert_eq!(prune["configKey"], "maintenance.prune");
    assert_eq!(
        prune["scope"],
        json!({"nodes": {"all": true, "nodeIds": [], "includeLabels": {}, "excludeLabels": {}}})
    );
}

/// Each job names the zone its schedule fires in, so a console in another zone can mark the
/// cadence's times (QA-205): UTC by default, else the zone `maintenance.timezone` names.
#[tokio::test]
async fn the_list_names_each_schedule_s_zone() {
    let db = memory().await;
    let default_body = read(
        handler(
            &db,
            FakeJobs {
                jobs: default_jobs(),
                ..FakeJobs::default()
            },
            FakeNextRuns::default(),
        )
        .list()
        .await,
    )
    .await
    .json();
    assert_eq!(items(&default_body)[JOB_NAME_PRUNE]["timezone"], "UTC");

    let mut config = Maintenance::default();
    "Europe/Berlin".clone_into(&mut config.timezone);
    let jobs = FakeJobs {
        jobs: jobs_from_config(&config).expect("the jobs"),
        ..FakeJobs::default()
    };
    let body = read(handler(&db, jobs, FakeNextRuns::default()).list().await)
        .await
        .json();
    for name in [JOB_NAME_DIGEST_REFRESH, JOB_NAME_IMAGE_SCAN, JOB_NAME_PRUNE] {
        assert_eq!(items(&body)[name]["timezone"], "Europe/Berlin", "{name}");
    }
}

/// Go: `TestList_ReturnsPrunePolicyOnlyForThePruneJob`
#[tokio::test]
async fn only_the_prune_job_carries_a_prune_policy() {
    let db = memory().await;
    let mut prune = job(JOB_NAME_PRUNE);
    prune.prune_policy = PrunePolicy {
        until: jiff::SignedDuration::from_hours(168),
        containers: true,
        networks: true,
        images: true,
        build_cache: true,
        all_images: false,
        volumes: false,
        volume_prune_acknowledgement: String::new(),
    };
    let jobs = FakeJobs {
        jobs: vec![job(JOB_NAME_DIGEST_REFRESH), prune],
        ..FakeJobs::default()
    };
    let body = read(handler(&db, jobs, FakeNextRuns::default()).list().await)
        .await
        .json();
    assert!(body["items"][0].get("prunePolicy").is_none());
    let policy = &body["items"][1]["prunePolicy"];
    assert_eq!(policy["until"], "168h");
    assert_eq!(policy["containers"], true);
    assert_eq!(policy["volumes"], false);
}

/// Go: `TestRun_DryRun_Returns200WithReport`
#[tokio::test]
async fn a_dry_run_answers_its_report() {
    let db = memory().await;
    let jobs = FakeJobs {
        run: || {
            let mut dry = report("dry-1", "completed", true);
            dry.ended = GoTime::utc("2026-11-18T10:00:01Z".parse().expect("a timestamp"));
            dry.targets = vec![TargetResult {
                service_id: "svc-1".to_owned(),
                service: "svc".to_owned(),
                image: "nginx:1".to_owned(),
                result: "would_refresh".to_owned(),
                ..TargetResult::default()
            }];
            Ok(dry)
        },
        ..FakeJobs::default()
    };
    let handler = handler(&db, jobs, FakeNextRuns::default());
    let answer = trigger(&handler, None, Body::from(r#"{"dryRun":true}"#)).await;
    assert_eq!(answer.status, 200);
    let body = answer.json();
    assert_eq!(body["runId"], "dry-1");
    assert_eq!(body["dryRun"], true);
    assert_eq!(body["startedAt"], "2026-11-18T10:00:00Z");
    assert_eq!(body["endedAt"], "2026-11-18T10:00:01Z");
    assert_eq!(body["targets"][0]["result"], "would_refresh");
}

/// Go: `TestRun_DryRun_ChunkedBody_StillHonored`
#[tokio::test]
async fn a_chunked_dry_run_body_is_still_read() {
    let db = memory().await;
    let handler = handler(&db, FakeJobs::default(), FakeNextRuns::default());
    let chunks = futures_util::stream::iter([
        Ok::<_, std::io::Error>(Bytes::from_static(b"{\"dryRun\"")),
        Ok(Bytes::from_static(b":true}")),
    ]);
    let answer = trigger(&handler, None, Body::from_stream(chunks)).await;
    assert_eq!(answer.status, 200);
    assert_eq!(answer.json()["runId"], "dry-1");
}

/// Go: `TestRun_Real_Returns202`: with no body, a persisted run as the caller, or `unknown`.
#[tokio::test]
async fn a_real_run_answers_202() {
    let db = memory().await;
    let jobs = Arc::new(FakeJobs::default());
    let handler = Handler::new(
        db.clone(),
        Arc::clone(&jobs) as Arc<dyn Jobs>,
        Arc::new(FakeNextRuns::default()),
        crate::http::body::DEADLINE,
    );
    let answer = read(
        handler
            .run(
                None,
                JOB_NAME_DIGEST_REFRESH,
                &HeaderMap::new(),
                None,
                Body::empty(),
            )
            .await,
    )
    .await;
    assert_eq!(answer.status, 202);
    assert_eq!(
        answer.json(),
        json!({"runId": "async-1", "status": "running"})
    );
    let admin = Identity {
        actor: "admin-1".to_owned(),
        role: Role::Admin,
        source: Source::LocalAdmin,
    };
    let answer = read(
        handler
            .run(
                Some(&admin),
                JOB_NAME_DIGEST_REFRESH,
                &HeaderMap::new(),
                None,
                Body::from(" \n"),
            )
            .await,
    )
    .await;
    assert_eq!(answer.status, 202, "a blank body is no options");
    let asked = jobs.asked.lock().expect("lock");
    assert_eq!(asked[0].actor, "unknown");
    assert_eq!(asked[1].actor, "admin-1");
    assert!(
        asked
            .iter()
            .all(|options| options.persist && !options.dry_run)
    );
    assert!(
        asked
            .iter()
            .all(|options| options.trigger == Trigger::Manual)
    );
}

/// A body that is not one JSON value of the request's shape is refused.
#[tokio::test]
async fn a_malformed_body_is_refused() {
    let db = memory().await;
    let handler = handler(&db, FakeJobs::default(), FakeNextRuns::default());
    for body in ["{", "{\"dryRun\":\"yes\"}", "[true]"] {
        let answer = trigger(&handler, None, Body::from(body)).await;
        assert_eq!(answer.status, 400, "{body}");
        assert_eq!(answer.code(), "invalid_body", "{body}");
    }
}

/// Go: `TestRun_UnknownJob_Returns404`
#[tokio::test]
async fn an_unknown_job_answers_404() {
    let db = memory().await;
    let jobs = FakeJobs {
        run_async: || Err(RunError::UnknownJob("nope".to_owned())),
        ..FakeJobs::default()
    };
    let answer = trigger(
        &handler(&db, jobs, FakeNextRuns::default()),
        None,
        Body::empty(),
    )
    .await;
    assert_eq!(answer.status, 404);
}

/// Go: `TestRun_Locked_Returns409`
#[tokio::test]
async fn a_locked_job_answers_409() {
    let db = memory().await;
    let jobs = FakeJobs {
        run_async: || {
            Err(RunError::Locked(Box::new(report(
                "skipped-1",
                "skipped",
                false,
            ))))
        },
        ..FakeJobs::default()
    };
    let answer = trigger(
        &handler(&db, jobs, FakeNextRuns::default()),
        None,
        Body::empty(),
    )
    .await;
    assert_eq!(answer.status, 409);
    assert_eq!(answer.code(), "job_locked");
    assert_eq!(
        answer.json()["message"],
        "a conflicting maintenance job is already running"
    );
}

/// Go: `TestRun_ViewerRole_Returns403` and `TestRun_AdminRole_PassesRBACAndReaches202`: the
/// trigger sits in the admin group, whose role check the router's group tests prove refuses a
/// viewer and admits an admin.
#[test]
fn the_trigger_is_admin_only() {
    use crate::http::router::{Group, Handler as Route, TableOptions, route_table};
    let table = route_table(&TableOptions::default());
    let trigger = table
        .iter()
        .find(|route| route.handler == Route::JobsRun)
        .expect("the trigger route");
    assert_eq!(trigger.pattern, "/api/jobs/{jobName}/run");
    assert_eq!(trigger.group, Group::Admin);
    for read_route in [
        Route::JobsList,
        Route::MaintenanceRunsList,
        Route::MaintenanceRunsGet,
    ] {
        let route = table
            .iter()
            .find(|route| route.handler == read_route)
            .expect("a route");
        assert_eq!(route.group, Group::Protected, "{}", route.pattern);
    }
}

/// Go: `TestListRuns_FiltersAndPaginates`
#[tokio::test]
async fn the_run_list_filters_and_paginates() {
    let db = memory().await;
    let base: Timestamp = "2026-11-18T10:00:00Z".parse().expect("a timestamp");
    insert_run(
        &db,
        "run-a",
        JOB_NAME_DIGEST_REFRESH,
        "digest_refresh",
        base,
    )
    .await;
    insert_run(
        &db,
        "run-b",
        JOB_NAME_IMAGE_SCAN,
        "scan",
        base + Duration::from_secs(1),
    )
    .await;
    let handler = handler(&db, FakeJobs::default(), FakeNextRuns::default());
    let body = read(handler.list_runs(Some("jobType=scan")).await)
        .await
        .json();
    assert_eq!(body["total"], 1);
    assert_eq!(body["items"].as_array().expect("items").len(), 1);
    assert_eq!(body["items"][0]["runId"], "run-b");
    let body = read(handler.list_runs(Some("limit=1")).await).await.json();
    assert_eq!(body["total"], 2, "the total ignores the page");
    assert_eq!(body["items"][0]["runId"], "run-b", "newest first");
}

/// Go: `TestGetRun_ReturnsFullReportWithTargets`
#[tokio::test]
async fn a_run_carries_its_lines_with_their_identity_recovered() {
    let db = memory().await;
    let started: Timestamp = "2026-11-18T10:00:00Z".parse().expect("a timestamp");
    insert_run(
        &db,
        "run-full",
        JOB_NAME_DIGEST_REFRESH,
        "digest_refresh",
        started,
    )
    .await;
    finish_run(
        &db,
        "run-full",
        started + Duration::from_secs(1),
        r#"{"scanned":1,"updated":1,"skipped":0,"failed":0}"#,
        r#"[{"serviceId":"svc-1","service":"svc","image":"nginx:1","result":"updated","durationMs":10}]"#,
    )
    .await;
    let handler = handler(&db, FakeJobs::default(), FakeNextRuns::default());
    let answer = read(handler.get_run("run-full").await).await;
    assert_eq!(answer.status, 200);
    let body = answer.json();
    assert_eq!(body["runId"], "run-full");
    assert_eq!(body["summary"]["updated"], 1);
    let line = &body["targets"][0];
    assert_eq!(line["serviceId"], "svc-1");
    assert_eq!(line["targetType"], "service");
    assert_eq!(line["targetId"], "svc-1");
    assert_eq!(line["targetName"], "svc");
}

/// A resumed run names the run it continues, in the list and alone; any other run omits it.
#[tokio::test]
async fn a_resumed_run_names_its_root() {
    let db = memory().await;
    let started: Timestamp = "2026-11-18T10:00:00Z".parse().expect("a timestamp");
    insert_run(
        &db,
        "root",
        JOB_NAME_DIGEST_REFRESH,
        "digest_refresh",
        started,
    )
    .await;
    insert_run(
        &db,
        "child",
        JOB_NAME_DIGEST_REFRESH,
        "digest_refresh",
        started + Duration::from_secs(1),
    )
    .await;
    sqlx::query("UPDATE ops_history SET resumed_from = 'root' WHERE run_id = 'child'")
        .execute(&db)
        .await
        .expect("link the child");
    let handler = handler(&db, FakeJobs::default(), FakeNextRuns::default());
    let body = read(handler.get_run("child").await).await.json();
    assert_eq!(body["resumedFrom"], "root");
    let body = read(handler.get_run("root").await).await.json();
    assert!(body.get("resumedFrom").is_none(), "{body}");
    let body = read(handler.list_runs(None).await).await.json();
    assert_eq!(body["items"][0]["resumedFrom"], "root");
    assert!(body["items"][1].get("resumedFrom").is_none());
}

/// Go: `TestGetRun_BackfillsTargetIdentityByJobType`
#[tokio::test]
async fn a_prune_line_is_recovered_as_a_node() {
    let db = memory().await;
    let started: Timestamp = "2026-11-18T10:00:00Z".parse().expect("a timestamp");
    insert_run(&db, "run-prune", JOB_NAME_PRUNE, "prune", started).await;
    finish_run(
        &db,
        "run-prune",
        started + Duration::from_secs(1),
        r#"{"scanned":1,"updated":0,"skipped":1,"failed":0}"#,
        concat!(
            r#"[{"serviceId":"node-1","service":"castor","node":"node-1","image":"","#,
            r#""result":"skipped","durationMs":10},"#,
            r#"{"result":"skipped","detail":"another run holds the lock","durationMs":0}]"#
        ),
    )
    .await;
    let handler = handler(&db, FakeJobs::default(), FakeNextRuns::default());
    let body = read(handler.get_run("run-prune").await).await.json();
    let lines = body["targets"].as_array().expect("targets");
    assert_eq!(lines.len(), 2);
    assert_eq!(lines[0]["targetType"], "node");
    assert_eq!(lines[0]["targetId"], "node-1");
    assert_eq!(lines[0]["targetName"], "castor");
    assert!(
        lines[1].get("targetType").is_none(),
        "the run-level line names no target"
    );
    assert!(lines[1].get("targetId").is_none());
}

/// Go: `TestGetRun_NotFound_Returns404`
#[tokio::test]
async fn an_unknown_run_answers_404() {
    let db = memory().await;
    let handler = handler(&db, FakeJobs::default(), FakeNextRuns::default());
    assert_eq!(
        read(handler.get_run("does-not-exist").await).await.status,
        404
    );
}

/// Services over `db` whose jobs are the default configuration's, run by a fake checker.
pub(crate) fn services_with_jobs(db: &SqlitePool) -> crate::api::Services {
    let mut services = crate::api::Services::for_tests(db.clone(), crate::http::body::DEADLINE);
    let clock: Arc<dyn Clock> = test_clock();
    let runner = Runner::new(crate::maintenance::testing::runner_parts(
        db,
        Arc::new(FakeChecker::default()),
        Arc::new(crate::maintenance::testing::FakeDispatch::succeeding()),
        default_jobs(),
    ));
    let scheduler = Arc::new(crate::maintenance::scheduler::Scheduler::new(
        TimeZone::UTC,
        Arc::new(runner.clone()),
        clock,
    ));
    services.jobs = Handler::new(
        db.clone(),
        Arc::new(runner.clone()),
        Arc::clone(&scheduler) as Arc<dyn NextRuns>,
        crate::http::body::DEADLINE,
    );
    services.runner = runner;
    services.scheduler = scheduler;
    services
}

/// Go: `TestMutatingRoutesProduceAuditEvents` (`maintenance job run`): through the router, a
/// real digest refresh run answers 202 `running`, and `GET /api/audit` lists its `job.run` row
/// once it ends; with no services it has no target, so it ends at once.
#[tokio::test]
pub(crate) async fn a_triggered_run_is_audited() {
    use crate::http::auth::Authenticator;
    use crate::http::router::tests::{call, checked, request, send};
    use crate::http::router::{App, TableOptions, route_table};

    let db = memory().await;
    let router = checked(App::new(
        route_table(&TableOptions::default()),
        Authenticator::None,
        services_with_jobs(&db),
    ));
    let answer = send(
        &router,
        request("POST", "/api/jobs/digest-refresh/run")
            .header("content-type", "application/json")
            .body(Body::from(r#"{"dryRun":false}"#))
            .expect("a request"),
    )
    .await;
    assert_eq!(answer.status, StatusCode::ACCEPTED, "{answer:?}");
    let accepted: Value = serde_json::from_str(&answer.body).expect("a JSON body");
    assert_eq!(accepted["status"], "running");
    let run_id = accepted["runId"].as_str().expect("a run ID").to_owned();
    let mut listed = Value::Null;
    for _ in 0..200 {
        let audit = call(
            &router,
            "GET",
            "/api/audit?target_id=digest-refresh&action=job.run",
        )
        .await;
        listed = serde_json::from_str(&audit.body).expect("a JSON body");
        if listed["events"]
            .as_array()
            .is_some_and(|events| !events.is_empty())
        {
            break;
        }
        tokio::time::sleep(Duration::from_millis(10)).await;
    }
    let event = &listed["events"][0];
    assert_eq!(event["runId"], run_id.as_str(), "{listed}");
    assert_eq!(event["trigger"], "manual");
    assert_eq!(event["targetType"], "job");
    let run = call(&router, "GET", &format!("/api/maintenance/runs/{run_id}")).await;
    assert_eq!(run.status, StatusCode::OK, "{run:?}");
    let run: Value = serde_json::from_str(&run.body).expect("a JSON body");
    assert_eq!(run["status"], "completed");
    assert_eq!(run["dryRun"], false);
}

/// Through the router, whose responses are checked against the contract: the list with every
/// default job, a dry run's report, and the run history.
#[tokio::test]
async fn the_routes_answer_in_the_contract_s_shape() {
    use crate::http::auth::Authenticator;
    use crate::http::router::tests::{call, checked, request, send};
    use crate::http::router::{App, TableOptions, route_table};

    let db = memory().await;
    crate::hub::testing::enroll(&db, "agent-1", "node-1.local").await;
    crate::api::testing::seed(
        &db,
        &[
            "INSERT INTO nodes (node_id, agent_id, hostname, role, availability, status, \
             engine_version, os, arch, collected_at) VALUES ('node-1', 'agent-1', \
             'node-1.local', 'manager', 'active', 'ready', '27.0.0', 'linux', 'amd64', \
             '2026-11-18T10:00:00Z')",
            "INSERT INTO services (service_id, agent_id, name, mode, image_ref, collected_at) \
             VALUES ('svc-1', 'agent-1', 'svc', 'replicated', 'nginx:latest', \
             '2026-11-18T10:00:00Z')",
        ],
    )
    .await;
    let router = checked(App::new(
        route_table(&TableOptions::default()),
        Authenticator::None,
        services_with_jobs(&db),
    ));
    let list = call(&router, "GET", "/api/jobs").await;
    assert_eq!(list.status, StatusCode::OK, "{list:?}");
    let list: Value = serde_json::from_str(&list.body).expect("a JSON body");
    assert_eq!(list["total"], 3);
    let by_name = items(&list);
    assert_eq!(by_name[JOB_NAME_IMAGE_SCAN]["workloadCount"], 1);
    assert_eq!(
        by_name[JOB_NAME_PRUNE]["targetNodes"][0]["nodeId"],
        "node-1"
    );
    let dry = send(
        &router,
        request("POST", "/api/jobs/digest-refresh/run")
            .header("content-type", "application/json")
            .body(Body::from(r#"{"dryRun":true}"#))
            .expect("a request"),
    )
    .await;
    assert_eq!(dry.status, StatusCode::OK, "{dry:?}");
    let dry: Value = serde_json::from_str(&dry.body).expect("a JSON body");
    assert_eq!(dry["dryRun"], true);
    assert_eq!(dry["status"], "completed");
    assert_eq!(dry["targets"][0]["targetId"], "svc-1");
    assert_eq!(dry["targets"][0]["detail"], "up to date");
    let runs = call(&router, "GET", "/api/maintenance/runs?limit=10").await;
    assert_eq!(runs.status, StatusCode::OK, "{runs:?}");
    let runs: Value = serde_json::from_str(&runs.body).expect("a JSON body");
    assert_eq!(runs["total"], 0, "a dry-run preview is not persisted");
    // A real prune run is accepted as any other job's.
    let prune = call(&router, "POST", "/api/jobs/prune/run").await;
    assert_eq!(prune.status, StatusCode::ACCEPTED, "{prune:?}");
}

/// Through the checked router: a malformed trigger body answers `400 invalid_body`, and a failed
/// read answers `500` on every route (finding 180).
#[tokio::test]
async fn the_failures_answer_in_the_contract_s_shape() {
    use crate::http::auth::Authenticator;
    use crate::http::router::tests::{call, checked, request, send};
    use crate::http::router::{App, TableOptions, route_table};

    let db = memory().await;
    let router = checked(App::new(
        route_table(&TableOptions::default()),
        Authenticator::None,
        services_with_jobs(&db),
    ));
    let malformed = send(
        &router,
        request("POST", "/api/jobs/digest-refresh/run")
            .header("content-type", "application/json")
            .body(Body::from("{"))
            .expect("a request"),
    )
    .await;
    assert_eq!(malformed.status, StatusCode::BAD_REQUEST, "{malformed:?}");
    assert_eq!(malformed.code(), "invalid_body");
    // A failed read answers 500 on each route.
    sqlx::query("DROP TABLE services")
        .execute(&db)
        .await
        .expect("drop services");
    let failed = send(
        &router,
        request("POST", "/api/jobs/digest-refresh/run")
            .header("content-type", "application/json")
            .body(Body::from(r#"{"dryRun":true}"#))
            .expect("a request"),
    )
    .await;
    assert_eq!(
        failed.status,
        StatusCode::INTERNAL_SERVER_ERROR,
        "{failed:?}"
    );
    sqlx::query("DROP TABLE ops_history")
        .execute(&db)
        .await
        .expect("drop ops_history");
    for path in [
        "/api/jobs",
        "/api/maintenance/runs",
        "/api/maintenance/runs/0b0e1c3a-6a3e-4c55-9d2a-5f7e1d2c3b4a",
    ] {
        let failed = call(&router, "GET", path).await;
        assert_eq!(
            failed.status,
            StatusCode::INTERNAL_SERVER_ERROR,
            "{path}: {failed:?}"
        );
        assert_eq!(failed.code(), "internal_error", "{path}");
    }
}
