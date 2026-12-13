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

//! A run and the controller's shutdown (maintenance.md §10.14): no run starts once it begins, a
//! running one starts no further target, and one it cut short ends `interrupted`.

use std::sync::{Arc, Mutex};

use service_kit::tokio_util::sync::CancellationToken;

use super::*;
use crate::dispatcher::DispatchError;
use crate::maintenance::report::{RESULT_NOT_STARTED, RESULT_UNRESOLVED, RESULT_UPDATED};
use crate::maintenance::testing::success;

fn applying() -> RunOptions {
    RunOptions {
        trigger: Trigger::Schedule,
        actor: "scheduler".to_owned(),
        dry_run: false,
        persist: true,
        override_protect: false,
        caller: Caller::from_identity(None, ""),
        cancel: CancellationToken::new(),
    }
}

fn stale(ids: &[&'static str]) -> FakeChecker {
    FakeChecker::answering(
        ids.iter()
            .map(|id| (*id, check(STATE_UPDATE_AVAILABLE, "sha256:new"))),
    )
}

/// A runner over `db` running one target at a time, whose dispatcher answers through `answer`
/// with the runner itself at hand, so an answer can begin the shutdown.
fn one_at_a_time(
    db: &SqlitePool,
    checker: FakeChecker,
    answer: impl Fn(
        &Runner,
        &crate::dispatcher::Options,
    ) -> Result<runhold_protocol::wire::ActionResultPayload, DispatchError>
    + Send
    + Sync
    + 'static,
) -> Runner {
    let slot: Arc<Mutex<Option<Runner>>> = Arc::default();
    let seen = Arc::clone(&slot);
    let dispatch = Arc::new(FakeDispatch::answering(move |options| {
        let runner = seen.lock().expect("lock").clone().expect("the runner");
        answer(&runner, options)
    }));
    let runner = Runner::new(runner_parts(
        db,
        Arc::new(checker),
        dispatch,
        test_jobs(|config| config.digest_refresh.concurrency = 1),
    ));
    *slot.lock().expect("lock") = Some(runner.clone());
    runner
}

#[tokio::test]
async fn no_run_starts_once_the_shutdown_began() {
    let db = memory().await;
    let runner = Runner::new(runner_parts(
        &db,
        Arc::new(FakeChecker::default()),
        Arc::new(FakeDispatch::succeeding()),
        test_jobs(|_| {}),
    ));
    runner.begin_shutdown();
    let error = runner
        .run(JOB_NAME_DIGEST_REFRESH, applying())
        .await
        .expect_err("refused");
    assert!(matches!(error, RunError::ShuttingDown), "{error}");
    let error = runner
        .run_async(JOB_NAME_DIGEST_REFRESH, applying())
        .await
        .expect_err("refused");
    assert!(matches!(error, RunError::ShuttingDown), "{error}");
    let runs: i64 = sqlx::query_scalar("SELECT COUNT(*) FROM ops_history")
        .fetch_one(&db)
        .await
        .expect("count runs");
    assert_eq!(runs, 0, "a refused start records nothing");
}

/// The shutdown begins while the first target refreshes: it finishes, the next is not started,
/// and the run ends `interrupted`.
#[tokio::test]
async fn a_running_run_starts_no_further_target_and_ends_interrupted() {
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    seed_service(&db, "svc-b", Some("agent-1"), None).await;
    let runner = one_at_a_time(&db, stale(&["svc-a", "svc-b"]), |runner, _| {
        runner.begin_shutdown();
        Ok(success(None))
    });
    let report = runner
        .run(JOB_NAME_DIGEST_REFRESH, applying())
        .await
        .expect("the run");
    let lines: Vec<(&str, &str)> = report
        .targets
        .iter()
        .map(|line| (line.target_id.as_str(), line.result.as_str()))
        .collect();
    assert_eq!(
        lines,
        [("svc-a", RESULT_UPDATED), ("svc-b", RESULT_NOT_STARTED)]
    );
    assert_eq!(report.status, "interrupted");
    assert_eq!((report.summary.updated, report.summary.skipped), (1, 1));
    let row = ops_history::get_ops_run_by_run_id(&db, &report.run_id)
        .await
        .expect("a query")
        .expect("the row");
    assert_eq!(row.status, "interrupted");
    // What it left is resumable at the next start: the target it never started is still pending.
    let recovery: String = sqlx::query_scalar("SELECT recovery FROM ops_history WHERE run_id = ?")
        .bind(&report.run_id)
        .fetch_one(&db)
        .await
        .expect("the recovery");
    assert_eq!(recovery, crate::db::repo::ops_recovery::RECOVERY_ELIGIBLE);
    let workset = crate::db::repo::ops_workset::list_workset(&db, &report.run_id)
        .await
        .expect("the workset");
    let left = workset
        .iter()
        .find(|target| target.target_id == "svc-b")
        .expect("svc-b");
    assert_eq!(left.state, crate::db::repo::ops_workset::STATE_PENDING);
}

/// A dispatch the cutoff decided reads as the decision: handed off or abandoned is unresolved,
/// never sent is not started.
#[tokio::test]
async fn a_cut_dispatch_reads_as_the_decision() {
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    seed_service(&db, "svc-b", Some("agent-1"), None).await;
    let runner = one_at_a_time(&db, stale(&["svc-a", "svc-b"]), |runner, options| {
        runner.begin_shutdown();
        if options.target_id == "svc-a" {
            Err(DispatchError::HandedOff {
                operation_id: "op-a".to_owned(),
            })
        } else {
            Err(DispatchError::NotSent)
        }
    });
    let report = runner
        .run(JOB_NAME_DIGEST_REFRESH, applying())
        .await
        .expect("the run");
    assert_eq!(report.targets[0].result, RESULT_UNRESOLVED);
    assert_eq!(report.targets[1].result, RESULT_NOT_STARTED);
    assert_eq!(report.status, "interrupted");
    // Neither has an outcome to record yet: one never left, the other is the next start's.
    let history: i64 = sqlx::query_scalar("SELECT COUNT(*) FROM image_update_history")
        .fetch_one(&db)
        .await
        .expect("count history rows");
    assert_eq!(history, 0);
}

/// Without a shutdown, a run with every target done is never `interrupted`.
#[tokio::test]
async fn a_run_without_a_shutdown_is_not_interrupted() {
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    let runner = one_at_a_time(&db, stale(&["svc-a"]), |_, _| Ok(success(None)));
    let report = runner
        .run(JOB_NAME_DIGEST_REFRESH, applying())
        .await
        .expect("the run");
    assert_eq!(report.status, "completed");
    assert!(
        runner.active_run_ids().is_empty(),
        "a finished run is not active"
    );
}

/// A dispatch the agent never answers: it waits until the cutoff releases it, then reads as the
/// cutoff's decision for a Swarm refresh.
#[derive(Default)]
pub(super) struct Parked {
    release: tokio::sync::Notify,
    sent: std::sync::atomic::AtomicUsize,
}

impl Dispatch for Parked {
    fn run<'call>(
        &'call self,
        _origin: crate::dispatcher::Origin<'call>,
        options: crate::dispatcher::Options,
    ) -> futures_util::future::BoxFuture<
        'call,
        Result<runhold_protocol::wire::ActionResultPayload, DispatchError>,
    > {
        Box::pin(async move {
            self.sent.fetch_add(1, std::sync::atomic::Ordering::SeqCst);
            self.release.notified().await;
            Err(DispatchError::HandedOff {
                operation_id: format!("op-{}", options.target_id),
            })
        })
    }
}

/// The dispatcher's side of the drain: records the runs it was asked to cut off and releases
/// the parked dispatch, as deciding it would.
pub(super) struct Cutoff {
    pub(super) parked: Option<Arc<Parked>>,
    pub(super) runs: Mutex<Vec<String>>,
}

impl crate::maintenance::runner::RunCutoff for Cutoff {
    fn cut_off_runs(&self, runs: &[String]) -> usize {
        self.runs.lock().expect("lock").extend(runs.iter().cloned());
        if let Some(parked) = &self.parked {
            parked.release.notify_one();
        }
        runs.len()
    }
}

/// A scheduler over `runner` that never started: the drain finds no scheduled run.
pub(super) fn idle_scheduler(runner: &Runner) -> crate::maintenance::scheduler::Scheduler {
    crate::maintenance::scheduler::Scheduler::new(
        jiff::tz::TimeZone::UTC,
        Arc::new(runner.clone()),
        crate::hub::testing::test_clock(),
    )
}

/// The drain's budgets, short enough for a test.
pub(super) const QUICK: crate::maintenance::runner::DrainBudget =
    crate::maintenance::runner::DrainBudget {
        in_flight: std::time::Duration::from_millis(50),
        report: std::time::Duration::from_secs(2),
    };

/// The shutdown finds a run waiting on an unanswered refresh: after the in-flight share the
/// dispatcher decides the run's dispatch, and within the reserve the run stores an
/// `interrupted` report, its cut line unresolved and the target after it not started.
#[tokio::test]
async fn the_drain_cuts_off_a_run_in_flight_and_its_report_is_stored() {
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    seed_service(&db, "svc-b", Some("agent-1"), None).await;
    let parked = Arc::new(Parked::default());
    let runner = Runner::new(runner_parts(
        &db,
        Arc::new(stale(&["svc-a", "svc-b"])),
        Arc::clone(&parked) as Arc<dyn Dispatch>,
        test_jobs(|config| config.digest_refresh.concurrency = 1),
    ));
    let started = runner
        .run_async(JOB_NAME_DIGEST_REFRESH, applying())
        .await
        .expect("the run starts");
    crate::hub::testing::wait_for(std::time::Duration::from_secs(5), "the dispatch", || {
        parked.sent.load(std::sync::atomic::Ordering::SeqCst) == 1
    })
    .await;
    let cutoff = Cutoff {
        parked: Some(Arc::clone(&parked)),
        runs: Mutex::default(),
    };
    let began = tokio::time::Instant::now();
    crate::maintenance::runner::drain_maintenance(
        &idle_scheduler(&runner),
        &runner,
        &cutoff,
        began + std::time::Duration::from_secs(10),
        QUICK,
    )
    .await;
    assert!(began.elapsed() < QUICK.in_flight + QUICK.report);
    assert_eq!(
        cutoff.runs.lock().expect("lock").as_slice(),
        std::slice::from_ref(&started.run_id)
    );
    let row = ops_history::get_ops_run_by_run_id(&db, &started.run_id)
        .await
        .expect("a query")
        .expect("the row");
    assert_eq!(row.status, "interrupted");
    let lines: serde_json::Value =
        serde_json::from_str(row.detail_json.as_deref().expect("the lines")).expect("their JSON");
    let results: Vec<&str> = lines
        .as_array()
        .expect("an array")
        .iter()
        .filter_map(|line| line["result"].as_str())
        .collect();
    assert_eq!(results, [RESULT_UNRESOLVED, RESULT_NOT_STARTED]);
}

/// A shutdown that begins while a scan discovers its workloads checks none of them: each that
/// would have been checked reads not started, so the run ends interrupted, not completed.
#[tokio::test]
async fn a_scan_the_shutdown_reaches_checks_no_workload() {
    let db = memory().await;
    crate::maintenance::testing::seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    crate::maintenance::testing::seed_container(
        &db,
        "c-standalone",
        crate::maintenance::testing::Seeded {
            image: "nginx:latest",
            node: "node-1",
            ..crate::maintenance::testing::Seeded::default()
        },
    )
    .await;
    let runner = Runner::new(runner_parts(
        &db,
        Arc::new(FakeChecker::default()),
        Arc::new(FakeDispatch::succeeding()),
        test_jobs(|_| {}),
    ));
    runner.begin_shutdown();
    let (lines, summary) = runner
        .evaluate_scan_workloads()
        .await
        .expect("the workloads");
    assert!(!lines.is_empty(), "the standalone container is a workload");
    assert!(
        lines.iter().all(|line| line.result == RESULT_NOT_STARTED),
        "{lines:?}"
    );
    assert_eq!(summary.updated, 0);
}

/// A check still waiting on the registry at the cutoff ends there: its workload reads unresolved,
/// so the run ends interrupted rather than waiting past its report's time.
#[tokio::test]
async fn a_scan_check_the_cutoff_ends_reads_unresolved() {
    let db = memory().await;
    crate::maintenance::testing::seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    crate::maintenance::testing::seed_container(
        &db,
        "c-waiting",
        crate::maintenance::testing::Seeded {
            image: "nginx:latest",
            node: "node-1",
            ..crate::maintenance::testing::Seeded::default()
        },
    )
    .await;
    let runner = Runner::new(runner_parts(
        &db,
        Arc::new(FakeChecker {
            cut_off: true,
            ..FakeChecker::default()
        }),
        Arc::new(FakeDispatch::succeeding()),
        test_jobs(|_| {}),
    ));

    let (lines, summary) = runner
        .evaluate_scan_workloads()
        .await
        .expect("the workloads");

    assert_eq!(lines.len(), 1, "{lines:?}");
    assert_eq!(
        lines[0].result,
        crate::maintenance::report::RESULT_UNRESOLVED,
        "{lines:?}"
    );
    assert_eq!(summary.failed, 1);
}

/// A shutdown that begins once the scan's checks are under way starts no check still queued: the
/// workload already checked keeps its line, and the rest read not started, so the run ends
/// interrupted rather than completed.
#[tokio::test]
async fn a_shutdown_during_the_scan_starts_no_queued_check() {
    let db = memory().await;
    crate::maintenance::testing::seed_node(&db, "node-1", Some(("agent-1", "online")), None).await;
    for (id, image) in [("c-first", "nginx:latest"), ("c-second", "redis:7")] {
        crate::maintenance::testing::seed_container(
            &db,
            id,
            crate::maintenance::testing::Seeded {
                image,
                node: "node-1",
                ..crate::maintenance::testing::Seeded::default()
            },
        )
        .await;
    }
    let checker = Arc::new(FakeChecker::default());
    let runner = Runner::new(runner_parts(
        &db,
        Arc::clone(&checker) as Arc<dyn crate::maintenance::refresh::Checker>,
        Arc::new(FakeDispatch::succeeding()),
        test_jobs(|_| {}),
    ));
    *checker
        .shutdown_on_first_check
        .lock()
        .expect("lock poisoned") = Some(runner.clone());

    let (lines, _) = runner
        .evaluate_scan_workloads()
        .await
        .expect("the workloads");

    assert_eq!(lines.len(), 2, "{lines:?}");
    let not_started = lines
        .iter()
        .filter(|line| line.result == RESULT_NOT_STARTED)
        .count();
    assert_eq!(
        not_started, 1,
        "only the queued check was kept from starting: {lines:?}"
    );
    assert_eq!(checker.image_checks.lock().expect("lock").len(), 1);
}
