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

//! A digest refresh run that dispatches (`runner_test.go`, `bookkeeping_test.go`,
//! `discovery_test.go`, `refusal_test.go` and `runner_audit_test.go`'s rows for them): what
//! it applies, how each answer is counted and reported, and the rows a skipped or failed run
//! leaves.

use std::collections::BTreeMap;
use std::sync::Arc;

use runhold_protocol::wire::{
    ActionResultPayload, ActionStatus, COMPOSE_REFRESH_RESULT_VERSION, ComposeRefreshResult,
    ErrorCode,
};
use serde_json::Value;
use service_kit::tokio_util::sync::CancellationToken;

use super::*;
use crate::db::repo::image_update_history::list_image_update_runs_by_target;
use crate::dispatcher::DispatchError;
use crate::eventbus::{Bus, Event, EventType, Subscription};
use crate::maintenance::refresh::{Refresher, RefresherParts};
use crate::maintenance::report::RunReport;
use crate::maintenance::testing::success;

/// An audit row's action, outcome, error details and run.
type AuditRow = (String, Option<String>, Option<String>, Option<String>);

/// A run's options.
fn options(trigger: Trigger, persist: bool) -> RunOptions {
    RunOptions {
        trigger,
        actor: "scheduler".to_owned(),
        dry_run: false,
        persist,
        override_protect: false,
        caller: Caller::from_identity(None, ""),
        cancel: CancellationToken::new(),
    }
}

/// A checker reading every one of `ids` as having an update to `sha256:new`.
fn stale(ids: &[&'static str]) -> FakeChecker {
    FakeChecker::answering(
        ids.iter()
            .map(|id| (*id, check(STATE_UPDATE_AVAILABLE, "sha256:new"))),
    )
}

/// A runner over `db` with the test jobs, `checker` and `dispatch`.
fn runner_with(db: &SqlitePool, checker: FakeChecker, dispatch: Arc<dyn Dispatch>) -> Runner {
    Runner::new(runner_parts(
        db,
        Arc::new(checker),
        dispatch,
        test_jobs(|_| {}),
    ))
}

/// Go: `TestRunner_Run_DigestRefresh_AppliesEligibleService`
#[tokio::test]
async fn an_eligible_service_is_refreshed() {
    let db = memory().await;
    seed_service(&db, "svc-eligible", Some("agent-1"), None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let report = runner_with(
        &db,
        stale(&["svc-eligible"]),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
    )
    .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Schedule, true))
    .await
    .expect("the run");
    assert_eq!(report.status, "completed");
    assert_eq!(report.summary.updated, 1);
    let sent = dispatch.sent();
    assert_eq!(sent.len(), 1);
    assert_eq!(
        (sent[0].agent_id.as_str(), sent[0].target_id.as_str()),
        ("agent-1", "svc-eligible")
    );
    let caller = sent[0].caller.as_ref().expect("its own operation");
    assert_eq!(caller.run_id, report.run_id, "the dispatch carries its run");
    let run = ops_history::get_ops_run_by_run_id(&db, &report.run_id)
        .await
        .expect("a query")
        .expect("the row");
    assert_eq!(
        (run.status.as_str(), run.trigger.as_str()),
        ("completed", "schedule")
    );
}

/// Go: `TestRunner_Run_DigestRefresh_UnresolvedOutcomeCountsAsFailed`: a refresh nobody can
/// account for lands in the failed bucket, with a sentence saying so.
#[tokio::test]
async fn an_unresolved_refresh_counts_as_failed() {
    let db = memory().await;
    seed_service(&db, "svc-eligible", Some("agent-1"), None).await;
    let dispatch = Arc::new(FakeDispatch::answering(|_| {
        Err(DispatchError::AgentTimeout)
    }));
    // It may have landed, so its rollout holds the slot: the service never moves, and the
    // job's rollout timeout ends the wait.
    let jobs = test_jobs(|config| {
        config.digest_refresh.rollout_timeout = jiff::SignedDuration::from_millis(200);
    });
    let report = Runner::new(runner_parts(
        &db,
        Arc::new(stale(&["svc-eligible"])),
        dispatch,
        jobs,
    ))
    .with_rollout_poll(std::time::Duration::from_millis(10))
    .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Schedule, true))
    .await
    .expect("the run");
    assert_eq!((report.summary.failed, report.summary.updated), (1, 0));
    assert_eq!(report.targets.len(), 1);
    let detail = &report.targets[0].detail;
    assert!(detail.contains("may or may not"), "{detail}");
    assert!(
        detail.ends_with("; rollout then not finished within 200 milliseconds (no update state)"),
        "{detail}"
    );
    let runs = list_image_update_runs_by_target(&db, "service", "svc-eligible")
        .await
        .expect("the history");
    assert_eq!(runs.len(), 1);
    assert_eq!(runs[0].outcome, crate::maintenance::model::OUTCOME_TIMEOUT);
}

/// Go: `TestRunner_Run_DigestRefresh_RefusalIsReportedAsItsReason`: a refusal is a skip named by
/// its reason, never the "no change" sentence of a current workload.
#[tokio::test]
async fn a_refusal_is_reported_as_its_reason() {
    let db = memory().await;
    seed_service(&db, "svc-eligible", Some("agent-1"), None).await;
    let dispatch = Arc::new(FakeDispatch::answering(|_| {
        Ok(ActionResultPayload {
            status: ActionStatus::Failure,
            compose_refresh: Some(ComposeRefreshResult {
                version: COMPOSE_REFRESH_RESULT_VERSION,
                determination: "refused".to_owned(),
                refusal: "no-registry-credential".to_owned(),
                detail: "no usable Docker config on this node".to_owned(),
                ..ComposeRefreshResult::default()
            }),
            ..success(None)
        })
    }));
    let report = runner_with(&db, stale(&["svc-eligible"]), dispatch)
        .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Schedule, true))
        .await
        .expect("the run");
    assert_eq!((report.summary.skipped, report.summary.updated), (1, 0));
    let detail = &report.targets[0].detail;
    assert!(detail.contains("no-registry-credential"), "{detail}");
    assert!(!detail.contains("no change"), "{detail}");
}

/// Go: `TestRunner_Run_PartialStatusOnMixedOutcome`: both targets failed, so the run failed.
#[tokio::test]
async fn a_run_whose_targets_all_failed_failed() {
    let db = memory().await;
    seed_service(&db, "svc-ok", Some("agent-1"), None).await;
    seed_service(&db, "svc-fail", Some("agent-2"), None).await;
    let dispatch = Arc::new(FakeDispatch::answering(|_| {
        Ok(ActionResultPayload {
            status: ActionStatus::Failure,
            ..success(None)
        })
    }));
    let report = runner_with(&db, stale(&["svc-ok", "svc-fail"]), dispatch)
        .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Schedule, false))
        .await
        .expect("the run");
    assert_eq!(report.status, "failed");
    assert_eq!(report.summary.failed, 2);
}

/// Go: `TestRunner_Run_LabelFiltering_Exclude`
#[tokio::test]
async fn an_excluded_label_filters_a_service_out() {
    let db = memory().await;
    seed_service(
        &db,
        "svc-kept",
        Some("agent-1"),
        Some(r#"{"runhold.scope":"core"}"#),
    )
    .await;
    seed_service(
        &db,
        "svc-batch",
        Some("agent-2"),
        Some(r#"{"runhold.scope":"batch"}"#),
    )
    .await;
    let jobs = test_jobs(|config| {
        config.digest_refresh.targets.swarm_services.exclude_labels =
            std::collections::BTreeMap::from([("runhold.scope".to_owned(), "batch".to_owned())]);
    });
    let report = Runner::new(runner_parts(
        &db,
        Arc::new(stale(&["svc-kept", "svc-batch"])),
        Arc::new(FakeDispatch::succeeding()),
        jobs,
    ))
    .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Schedule, false))
    .await
    .expect("the run");
    let ids: Vec<&str> = report
        .targets
        .iter()
        .map(|line| line.service_id.as_str())
        .collect();
    assert_eq!(ids, ["svc-kept"]);
}

/// Go: `TestRunner_Run_DigestRefresh_ServiceUpdateRefusal`: an agent's refusal of one service's
/// refresh, through the real dispatcher, kept as its message in the history and the report and
/// as its code on the audit row the run links to; the other service still refreshes.
#[tokio::test]
async fn a_service_update_refusal_is_kept_everywhere_it_belongs() {
    const REFUSAL: &str = "service update is not supported for this service: its spec \
                           attaches networks through the deprecated top-level Networks field, \
                           which an update would drop; redeploy the service from its definition";
    let db = memory().await;
    let (fixture, mut clients) =
        crate::api::testing::served(&db, &["agent-legacy", "agent-ok"]).await;
    seed_service(&db, "svc-legacy", Some("agent-legacy"), None).await;
    seed_service(&db, "svc-ok", Some("agent-ok"), None).await;
    let applied = crate::api::testing::answer_with(clients.remove(1), success(None));
    let refused = crate::api::testing::fail_once(
        clients.remove(0),
        ErrorCode::ServiceUpdateUnsupported,
        REFUSAL,
    );
    let dispatcher = crate::api::testing::dispatcher(&db, fixture.hub.clone());
    let report = runner_with(&db, stale(&["svc-legacy", "svc-ok"]), Arc::new(dispatcher))
        .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Schedule, true))
        .await
        .expect("the run");
    for (name, asked) in [("refused", refused), ("applied", applied)] {
        let asked = asked.await.expect("the agent answered");
        assert_eq!(
            asked.action, "service.image_digest_refresh_pinned",
            "{name}"
        );
    }
    assert_eq!((report.summary.updated, report.summary.failed), (1, 1));
    let legacy = report
        .targets
        .iter()
        .find(|line| line.service_id == "svc-legacy")
        .expect("the refused line");
    assert!(legacy.detail.contains(REFUSAL), "{}", legacy.detail);
    let runs = list_image_update_runs_by_target(&db, "service", "svc-legacy")
        .await
        .expect("the history");
    assert_eq!(runs.len(), 1);
    assert!(crate::maintenance::model::needs_attention(&runs[0].outcome));
    assert_eq!(runs[0].failure_detail.as_deref(), Some(REFUSAL));
    assert_eq!(runs[0].new_digest, None);
    let (run_id, outcome): (Option<String>, Option<String>) =
        sqlx::query_as("SELECT run_id, outcome FROM audit_events WHERE target_id = 'svc-legacy'")
            .fetch_one(&db)
            .await
            .expect("the refusal's row");
    assert_eq!(run_id.as_deref(), Some(report.run_id.as_str()));
    let outcome: Value = serde_json::from_str(&outcome.expect("an outcome")).expect("JSON");
    assert_eq!(
        outcome["error"]["code"], "service_update_unsupported",
        "{outcome}"
    );
    let ok = list_image_update_runs_by_target(&db, "service", "svc-ok")
        .await
        .expect("the history");
    assert_eq!(ok.len(), 1);
    assert_eq!(ok[0].outcome, crate::maintenance::model::OUTCOME_APPLIED);
}

/// Go: `TestRunner_Run_Skipped_AuditEventCarriesRunID`: a real run refused by the lock records
/// `job.skip` under its own run, the closed slug as its outcome and the sentence as its error.
#[tokio::test]
async fn a_locked_run_s_skip_row_carries_its_run() {
    let harness = Harness::new(FakeChecker::default()).await;
    let _held = harness
        .locks
        .try_acquire(
            JobType::DigestRefresh,
            HolderInfo {
                run_id: "already-running".to_owned(),
                job_name: JOB_NAME_DIGEST_REFRESH.to_owned(),
                trigger: "schedule".to_owned(),
                since: Timestamp::UNIX_EPOCH,
            },
        )
        .expect("the first lock");
    let error = harness
        .runner
        .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Manual, true))
        .await
        .expect_err("locked");
    let RunError::Locked(report) = &error else {
        panic!("a lock conflict, got {error}");
    };
    let rows: Vec<AuditRow> =
        sqlx::query_as("SELECT action, outcome, error_details, run_id FROM audit_events")
            .fetch_all(&harness.db)
            .await
            .expect("the rows");
    assert_eq!(rows.len(), 1, "{rows:?}");
    assert_eq!(rows[0].0, "job.skip");
    let outcome: Value =
        serde_json::from_str(rows[0].1.as_deref().expect("an outcome")).expect("JSON");
    assert_eq!(outcome["reason"]["reason"], "job-locked", "{outcome}");
    assert!(rows[0].2.as_deref().is_some_and(|text| !text.is_empty()));
    assert_eq!(rows[0].3.as_deref(), Some(report.run_id.as_str()));
}

/// Go: `TestRunner_Run_Failed_AuditEventCarriesRunID`: a run that never reached its targets
/// records its `job.run` failure under its run, as `error/run_failed`.
#[tokio::test]
async fn a_failed_run_s_row_carries_its_run() {
    let harness = Harness::new(FakeChecker::default()).await;
    sqlx::query("DROP TABLE services")
        .execute(&harness.db)
        .await
        .expect("drop services");
    let error = harness
        .runner
        .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Schedule, true))
        .await
        .expect_err("discovery fails");
    let RunError::Discovery { report, .. } = &error else {
        panic!("a discovery failure, got {error}");
    };
    let rows: Vec<(String, String, Option<String>, Option<String>)> =
        sqlx::query_as("SELECT action, result, outcome, run_id FROM audit_events")
            .fetch_all(&harness.db)
            .await
            .expect("the rows");
    assert_eq!(rows.len(), 1, "{rows:?}");
    assert_eq!(
        (rows[0].0.as_str(), rows[0].1.as_str()),
        ("job.run", "failure")
    );
    let outcome: Value =
        serde_json::from_str(rows[0].2.as_deref().expect("an outcome")).expect("JSON");
    assert_eq!(outcome["error"]["code"], "run_failed", "{outcome}");
    assert_eq!(rows[0].3.as_deref(), Some(report.run_id.as_str()));
}

/// A persisted run whose token is cancelled before it begins is refused before it writes
/// anything, as Go's insert fails on a cancelled context (finding 174's shutdown decision).
#[tokio::test]
async fn a_cancelled_persisted_run_writes_nothing() {
    let harness = Harness::new(FakeChecker::default()).await;
    let cancel = CancellationToken::new();
    cancel.cancel();
    let error = harness
        .runner
        .run(
            JOB_NAME_DIGEST_REFRESH,
            RunOptions {
                cancel,
                ..options(Trigger::Schedule, true)
            },
        )
        .await
        .expect_err("cancelled");
    assert!(matches!(error, RunError::Canceled(_)), "{error}");
    let rows: i64 = sqlx::query_scalar("SELECT COUNT(*) FROM ops_history")
        .fetch_one(&harness.db)
        .await
        .expect("count runs");
    assert_eq!(rows, 0);
    assert!(harness.job_audit().await.is_empty());
}

/// Go: `TestRunner_Run_ScanJob_CanceledCallerContext_StillWarnsUnmatchedHost`: a run whose
/// token is cancelled before it starts still checks the configured registry hosts, as Go runs
/// the check on a context detached from the caller's.
#[tokio::test]
async fn a_cancelled_scan_still_warns_of_an_unmatched_host() {
    let (logs, _guard) = capture_logs();
    let harness = Harness::with(
        memory().await,
        FakeChecker::default(),
        FakeReleases::default(),
        test_jobs(|_| {}),
        vec!["ghrc.io".to_owned()],
    );
    let cancel = CancellationToken::new();
    cancel.cancel();
    let _ = harness
        .runner
        .run(
            JOB_NAME_IMAGE_SCAN,
            RunOptions {
                cancel,
                ..options(Trigger::Manual, false)
            },
        )
        .await;
    assert!(
        logs.text().contains("matches no tracked image"),
        "{}",
        logs.text()
    );
}

/// The parts of a runner over `db` whose runner and refresher announce on `bus`.
fn announcing(
    db: &SqlitePool,
    checker: FakeChecker,
    dispatch: Arc<dyn Dispatch>,
    bus: &Bus,
) -> Runner {
    let checker: Arc<dyn Checker> = Arc::new(checker);
    let mut parts = runner_parts(
        db,
        Arc::clone(&checker),
        Arc::clone(&dispatch),
        test_jobs(|_| {}),
    );
    parts.refresher = Refresher::new(RefresherParts {
        db: db.clone(),
        checker,
        dispatch,
        bus: Some(bus.clone()),
        metrics: Arc::new(crate::metrics::Noop),
        clock: crate::hub::testing::test_clock(),
    });
    parts.bus = Some(bus.clone());
    Runner::new(parts)
}

/// Every event `events` holds now.
fn drained(events: &mut Subscription) -> Vec<Event> {
    std::iter::from_fn(|| events.try_recv().ok()).collect()
}

/// A run cancelled while its refresh is under way announces what Go's cancelled context still
/// announces (finding 181): the refresh, cut short, as `digest_refresh.failed` with a `timeout`
/// outcome, and `job.run_completed` with the line. Unlike Go, it records the refresh's history
/// row, since the refresh was dispatched (maintenance.md §10.14); it writes no audit row and
/// leaves the run's row `running`.
#[tokio::test]
async fn a_cancelled_run_still_announces_its_refresh_and_its_end() {
    let db = memory().await;
    seed_service(&db, "svc-eligible", Some("agent-1"), None).await;
    let cancel = CancellationToken::new();
    let shutdown = cancel.clone();
    // The shutdown lands while the refresh is in flight.
    let dispatch: Arc<dyn Dispatch> = Arc::new(FakeDispatch::answering(move |_| {
        shutdown.cancel();
        Ok(success(None))
    }));
    let bus = Bus::new();
    let mut events = bus.subscribe();
    let error = announcing(&db, stale(&["svc-eligible"]), dispatch, &bus)
        .run(
            JOB_NAME_DIGEST_REFRESH,
            RunOptions {
                cancel,
                ..options(Trigger::Schedule, true)
            },
        )
        .await
        .expect_err("cancelled");
    assert!(matches!(error, RunError::Canceled(_)), "{error}");
    let events = drained(&mut events);
    let types: Vec<EventType> = events.iter().map(|event| event.event_type).collect();
    assert_eq!(
        types,
        [
            EventType::JobRunStarted,
            EventType::DigestRefreshFailed,
            EventType::JobRunCompleted
        ]
    );
    let refresh = events[1]
        .payload::<BTreeMap<&str, String>>()
        .expect("the refresh payload");
    assert_eq!(refresh["serviceId"], "svc-eligible");
    assert_eq!(refresh["outcome"], "timeout");
    let report = events[2].payload::<RunReport>().expect("the run report");
    assert_eq!(report.status, "failed");
    assert_eq!((report.summary.scanned, report.summary.failed), (1, 1));
    assert_eq!(report.targets[0].result, "failed");
    let history = list_image_update_runs_by_target(&db, "service", "svc-eligible")
        .await
        .expect("the history");
    assert_eq!(history.len(), 1, "{history:?}");
    assert_eq!(
        history[0].outcome,
        crate::maintenance::model::OUTCOME_TIMEOUT
    );
    let audit: i64 =
        sqlx::query_scalar("SELECT COUNT(*) FROM audit_events WHERE target_type = 'job'")
            .fetch_one(&db)
            .await
            .expect("count audit rows");
    assert_eq!(audit, 0);
    let run = ops_history::get_ops_run_by_run_id(&db, &report.run_id)
        .await
        .expect("a query")
        .expect("the row");
    assert_eq!(run.status, "running", "left to the orphan recovery");
}

/// A run cancelled before it discovers its targets announces the failed end Go's `failRun`
/// announces when its discovery query fails on the cancelled context.
#[tokio::test]
async fn a_run_cancelled_before_discovery_announces_a_failed_end() {
    let db = memory().await;
    seed_service(&db, "svc-eligible", Some("agent-1"), None).await;
    let cancel = CancellationToken::new();
    cancel.cancel();
    let bus = Bus::new();
    let mut events = bus.subscribe();
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let error = announcing(
        &db,
        stale(&["svc-eligible"]),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        &bus,
    )
    .run(
        JOB_NAME_DIGEST_REFRESH,
        RunOptions {
            cancel,
            // Not persisted: a persisted run's insert is refused first, as Go's fails.
            ..options(Trigger::Schedule, false)
        },
    )
    .await
    .expect_err("cancelled");
    assert!(matches!(error, RunError::Canceled(_)), "{error}");
    let events = drained(&mut events);
    let types: Vec<EventType> = events.iter().map(|event| event.event_type).collect();
    assert_eq!(
        types,
        [EventType::JobRunStarted, EventType::JobRunCompleted]
    );
    let report = events[1].payload::<RunReport>().expect("the run report");
    assert_eq!(report.status, "failed");
    assert_eq!(report.summary.failed, 1);
    assert!(report.targets.is_empty());
    assert!(
        dispatch.sent().is_empty(),
        "nothing dispatched after the cancellation"
    );
}

/// A service redeployed between the run's check and its dispatch is refused by the agent's pin:
/// a skip in the report and the history, never a failure that pages someone, and the audit row
/// keeps the agent's code.
#[tokio::test]
async fn a_service_redeployed_since_the_check_is_skipped() {
    const MOVED: &str = "spec image \"app:2\" is no longer the checked \"app:1\"";
    let db = memory().await;
    let (fixture, mut clients) = crate::api::testing::served(&db, &["agent-moved"]).await;
    seed_service(&db, "svc-moved", Some("agent-moved"), None).await;
    let refused = crate::api::testing::fail_once(clients.remove(0), ErrorCode::SpecChanged, MOVED);
    let dispatcher = crate::api::testing::dispatcher(&db, fixture.hub.clone());
    let report = runner_with(&db, stale(&["svc-moved"]), Arc::new(dispatcher))
        .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Schedule, true))
        .await
        .expect("the run");
    refused.await.expect("the agent answered");
    assert_eq!(
        (report.summary.skipped, report.summary.failed),
        (1, 0),
        "{:?}",
        report.targets
    );
    assert!(
        report.targets[0].detail.contains(MOVED),
        "{}",
        report.targets[0].detail
    );
    let runs = list_image_update_runs_by_target(&db, "service", "svc-moved")
        .await
        .expect("the history");
    assert_eq!(runs.len(), 1);
    assert_eq!(runs[0].outcome, crate::maintenance::model::OUTCOME_SKIPPED);
    let (outcome,): (Option<String>,) =
        sqlx::query_as("SELECT outcome FROM audit_events WHERE target_id = 'svc-moved'")
            .fetch_one(&db)
            .await
            .expect("the refusal's row");
    let outcome: Value = serde_json::from_str(&outcome.expect("an outcome")).expect("JSON");
    assert_eq!(outcome["error"]["code"], "spec_changed", "{outcome}");
}

/// A refresh records its workset before dispatching: each service in its order, a refreshed one
/// done by its settlement with the digest it asked for, one passed over without a dispatch
/// skipped with its line.
#[tokio::test]
async fn a_run_records_its_workset_and_its_progress() {
    use crate::db::repo::ops_workset;
    let db = memory().await;
    let (fixture, mut clients) = crate::api::testing::served(&db, &["agent-ok"]).await;
    seed_service(&db, "svc-ok", Some("agent-ok"), None).await;
    seed_service(&db, "svc-gone", None, None).await;
    let applied = crate::api::testing::answer_with(clients.remove(0), success(None));
    let dispatcher = crate::api::testing::dispatcher(&db, fixture.hub.clone());
    let report = runner_with(&db, stale(&["svc-ok", "svc-gone"]), Arc::new(dispatcher))
        .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Schedule, true))
        .await
        .expect("the run");
    applied.await.expect("the agent answered");
    let workset = ops_workset::list_workset(&db, &report.run_id)
        .await
        .expect("the workset");
    let order: Vec<&str> = workset
        .iter()
        .map(|target| target.target_id.as_str())
        .collect();
    assert_eq!(order, ["svc-gone", "svc-ok"]);
    let gone = &workset[0];
    assert_eq!(gone.state, ops_workset::STATE_SKIPPED);
    assert_eq!(gone.result.as_deref(), Some("skipped"));
    let ok = &workset[1];
    assert_eq!(ok.state, ops_workset::STATE_DONE);
    assert_eq!(ok.result.as_deref(), Some("success"));
    assert_eq!(ok.planned_new_digest.as_deref(), Some("sha256:new"));
    assert_eq!(ok.planned_ref, "docker.io/library/nginx:latest");
}

/// A preview, or a run that keeps no row, records no workset: there is nothing to resume.
#[tokio::test]
async fn an_unpersisted_run_records_no_workset() {
    let db = memory().await;
    seed_service(&db, "svc-eligible", Some("agent-1"), None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    runner_with(&db, stale(&["svc-eligible"]), dispatch)
        .run(JOB_NAME_DIGEST_REFRESH, options(Trigger::Manual, false))
        .await
        .expect("the run");
    let rows: i64 = sqlx::query_scalar("SELECT COUNT(*) FROM ops_run_targets")
        .fetch_one(&db)
        .await
        .expect("the count");
    assert_eq!(rows, 0);
}
