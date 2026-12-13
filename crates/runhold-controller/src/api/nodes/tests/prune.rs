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
//! `POST /api/nodes/{id}/prune` (`handler_test.go`'s `TestNodePrune*`), over a real runner whose
//! prunes go through a fake dispatch.

use std::sync::Arc;

use axum::body::Body;
use http::HeaderMap;
use jiff::Timestamp;

use super::*;
use crate::api::testing::Read;
use crate::api::testing::actions::admin;
use crate::config::{Maintenance, PrunePolicy, PruneTargets};
use crate::db::repo::ops_history;
use crate::maintenance::jobs::{JobDefinition, jobs_from_config};
use crate::maintenance::lock::HolderInfo;
use crate::maintenance::model::{JOB_NAME_PRUNE, JobType};
use crate::maintenance::refresh::Dispatch;
use crate::maintenance::runner::Runner;
use crate::maintenance::testing::{FakeChecker, FakeDispatch, runner_parts, seed_node};

const NODE_ID: &str = "node-1";

/// The prune job over every node, pruning containers (`newTestPruneJobs`).
fn prune_jobs() -> Vec<JobDefinition> {
    let mut config = Maintenance::default();
    config.prune.enabled = true;
    config.prune.schedule = "30 4 * * 0".to_owned();
    config.prune.targets = PruneTargets {
        nodes: vec!["all".to_owned()],
        ..PruneTargets::default()
    };
    config.prune.policy = PrunePolicy {
        until: jiff::SignedDuration::ZERO,
        containers: true,
        networks: false,
        images: false,
        build_cache: false,
        all_images: false,
        volumes: false,
        volume_prune_acknowledgement: String::new(),
    };
    jobs_from_config(&config).expect("the prune jobs")
}

/// The handlers over `db` with a runner over `jobs` dispatching through `dispatch`.
fn pruning(db: &SqlitePool, dispatch: &Arc<FakeDispatch>, jobs: Vec<JobDefinition>) -> Handler {
    pruning_with(db, dispatch, jobs).0
}

/// [`pruning`] and the runner's job locks.
fn pruning_with(
    db: &SqlitePool,
    dispatch: &Arc<FakeDispatch>,
    jobs: Vec<JobDefinition>,
) -> (Handler, crate::maintenance::lock::LockManager) {
    let parts = runner_parts(
        db,
        Arc::new(FakeChecker::default()),
        Arc::clone(dispatch) as Arc<dyn Dispatch>,
        jobs,
    );
    let locks = parts.locks.clone();
    (handler(db).with_planner(Runner::new(parts)), locks)
}

/// `POST /api/nodes/node-1/prune` with `body` as the admin (`postPrune`).
async fn post(handler: &Handler, body: &'static str) -> Read {
    let identity = admin();
    read(
        handler
            .prune(
                Some(&identity),
                NODE_ID,
                &HeaderMap::new(),
                None,
                Body::from(body),
            )
            .await,
    )
    .await
}

/// Polls until `run_id` leaves `running` (`waitForOpsRun`).
async fn wait_for_run(db: &SqlitePool, run_id: &str) -> ops_history::OpsRun {
    let deadline = tokio::time::Instant::now() + Duration::from_secs(3);
    loop {
        if let Some(run) = ops_history::get_ops_run_by_run_id(db, run_id)
            .await
            .expect("a query")
            && run.status != "running"
        {
            return run;
        }
        assert!(
            tokio::time::Instant::now() < deadline,
            "run {run_id} never ended"
        );
        tokio::time::sleep(Duration::from_millis(10)).await;
    }
}

/// The protect override the last prune dispatch to the node carried.
fn protect_override(dispatch: &FakeDispatch) -> String {
    dispatch
        .sent()
        .into_iter()
        .rfind(|sent| sent.target_id == NODE_ID)
        .and_then(|sent| sent.params.get("protect_override").cloned())
        .unwrap_or_default()
}

/// Go: `TestNodePruneAcceptedReturnsTheRun`: answered with the run it started, which the
/// operator polls, not with its outcome; the body's override reaches the runner, as a persisted
/// manual run.
#[tokio::test]
async fn an_accepted_prune_answers_its_run() {
    let db = memory().await;
    seed_node(&db, NODE_ID, Some(("agent-1", "online")), None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let answer = post(
        &pruning(&db, &dispatch, prune_jobs()),
        r#"{"override":true}"#,
    )
    .await;
    assert_eq!(answer.status, 202, "{}", answer.body);
    let body = answer.json();
    assert_eq!(body["status"], "running", "{body}");
    let run_id = body["runId"].as_str().expect("a run ID").to_owned();
    let run = wait_for_run(&db, &run_id).await;
    assert_eq!(run.trigger, "manual");
    assert_eq!(protect_override(&dispatch), "true");
}

/// Go: `TestNodePruneEmptyBodyIsNoOverride`: an empty body is the ordinary request.
#[tokio::test]
async fn an_empty_body_is_no_override() {
    let db = memory().await;
    seed_node(&db, NODE_ID, Some(("agent-1", "online")), None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let answer = post(&pruning(&db, &dispatch, prune_jobs()), "").await;
    assert_eq!(answer.status, 202, "{}", answer.body);
    wait_for_run(&db, answer.json()["runId"].as_str().expect("a run ID")).await;
    assert_eq!(protect_override(&dispatch), "false");
}

/// Go: `TestNodePruneConflictsAreDistinguished`: an operator retries a locked prune and fixes an
/// offline agent, so each refusal says which it is.
#[tokio::test]
async fn the_conflicts_are_distinguished() {
    let dispatch = Arc::new(FakeDispatch::succeeding());

    let db = memory().await;
    seed_node(&db, NODE_ID, Some(("agent-1", "online")), None).await;
    let (locked, locks) = pruning_with(&db, &dispatch, prune_jobs());
    let _held = locks
        .try_acquire(
            JobType::Prune,
            HolderInfo {
                run_id: "other-run".to_owned(),
                job_name: JOB_NAME_PRUNE.to_owned(),
                trigger: "schedule".to_owned(),
                since: Timestamp::UNIX_EPOCH,
            },
        )
        .expect("the prune lock");
    let answer = post(&locked, "{}").await;
    assert_eq!(
        (answer.status, answer.code()),
        (409, "job_locked".to_owned())
    );

    let db = memory().await;
    seed_node(&db, NODE_ID, Some(("agent-1", "offline")), None).await;
    let answer = post(&pruning(&db, &dispatch, prune_jobs()), "{}").await;
    assert_eq!(
        (answer.status, answer.code()),
        (409, "agent_offline".to_owned())
    );

    let db = memory().await;
    seed_node(&db, NODE_ID, Some(("agent-1", "online")), None).await;
    let answer = post(&pruning(&db, &dispatch, Vec::new()), "{}").await;
    assert_eq!(
        (answer.status, answer.code()),
        (409, "no_prune_job".to_owned())
    );

    assert!(dispatch.sent().is_empty());
}

/// Go: `TestNodePruneUnknownNodeIsNotFound`
#[tokio::test]
async fn an_unknown_node_is_not_found() {
    let db = memory().await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let answer = post(&pruning(&db, &dispatch, prune_jobs()), "{}").await;
    assert_eq!(answer.status, 404, "{}", answer.body);
}

/// Go: `TestNodePruneMalformedBodyIsRejected`: a body neither empty nor JSON is refused, not
/// read as the default, and never reaches the runner.
#[tokio::test]
async fn a_malformed_body_is_refused() {
    let db = memory().await;
    seed_node(&db, NODE_ID, Some(("agent-1", "online")), None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let answer = post(&pruning(&db, &dispatch, prune_jobs()), r#"{"override":"#).await;
    assert_eq!(answer.status, 400, "{}", answer.body);
    assert!(dispatch.sent().is_empty());
}

/// A node prune refused because the controller is stopping answers `503 shutting_down`, as the
/// job route does, never a 500.
#[test]
fn a_node_prune_refused_by_the_shutdown_is_a_503() {
    let answer =
        super::super::prune::node_prune_error(&crate::maintenance::runner::NodePruneError::Run(
            crate::maintenance::runner::RunError::ShuttingDown,
        ));
    assert_eq!(answer.status(), http::StatusCode::SERVICE_UNAVAILABLE);
}
