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
//! A refresh's rollout holds its run's slot (maintenance.md §10.3): the job's concurrency counts
//! rollouts, a verdict or the timeout frees the slot, and the shutdown's cutoff leaves the wait
//! to a resumed run.

use std::time::Duration;

use runhold_protocol::wire::{
    ActionResultPayload, ActionStatus, ErrorCode, ErrorPayload, ServiceUpdateResult, UpdateLanded,
};

use super::*;
use crate::db::repo::ops_workset;
use crate::hub::testing::wait_for;
use crate::maintenance::report::{RESULT_FAILED, RESULT_UPDATED, STATUS_INTERRUPTED};
use crate::maintenance::testing::{rolling, success};

/// The image the services declare before the refresh.
const OLD_IMAGE: &str = "nginx:latest";
/// The digest the registry resolves the services' tag to: a well-formed one, since the rollout
/// compares parsed references.
const DIGEST: &str = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb";
/// The image the refresh writes.
const NEW_IMAGE: &str =
    "nginx:latest@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb";
/// How long a test waits for the run to reach a step.
const STEP: Duration = Duration::from_secs(10);
/// How long a test watches for a dispatch that must not happen: a real elapsed window over many
/// polls of the wait, which cannot prove absence in less.
const WINDOW: Duration = Duration::from_millis(150);

fn applying(persist: bool) -> RunOptions {
    RunOptions {
        trigger: Trigger::Schedule,
        actor: "scheduler".to_owned(),
        dry_run: false,
        persist,
        override_protect: false,
        caller: Caller::from_identity(None, ""),
        cancel: CancellationToken::new(),
    }
}

/// A runner over `db` that refreshes `ids` one at a time through `dispatch`, its jobs adjusted
/// by `configure`, reading a waited rollout's row every few milliseconds.
fn one_slot(
    db: &SqlitePool,
    ids: &[&'static str],
    dispatch: &Arc<FakeDispatch>,
    configure: impl FnOnce(&mut Maintenance),
) -> Runner {
    one_slot_with(
        db,
        ids,
        Arc::clone(dispatch) as Arc<dyn Dispatch>,
        configure,
    )
}

/// [`one_slot`] through any dispatcher: the real one leases, arms and settles the workset.
fn one_slot_with(
    db: &SqlitePool,
    ids: &[&'static str],
    dispatch: Arc<dyn Dispatch>,
    configure: impl FnOnce(&mut Maintenance),
) -> Runner {
    let checker = FakeChecker::answering(
        ids.iter()
            .map(|id| (*id, check(STATE_UPDATE_AVAILABLE, DIGEST))),
    );
    Runner::new(runner_parts(
        db,
        Arc::new(checker),
        dispatch,
        test_jobs(|config| {
            config.digest_refresh.concurrency = 1;
            configure(config);
        }),
    ))
    .with_rollout_poll(Duration::from_millis(5))
}

/// The real dispatcher over `db`, with one agent, `agent-1`, that answers the next refresh as
/// having written [`NEW_IMAGE`] at version 1; the agent's answer, once sent.
async fn served_rolling(
    db: &SqlitePool,
) -> (
    crate::hub::testing::Fixture,
    Arc<dyn Dispatch>,
    tokio::task::JoinHandle<crate::api::testing::Asked>,
) {
    let (fixture, mut clients) = crate::api::testing::served(db, &["agent-1"]).await;
    let answered =
        crate::api::testing::answer_with(clients.remove(0), rolling(1, OLD_IMAGE, NEW_IMAGE));
    let dispatcher = crate::api::testing::dispatcher(db, fixture.hub.clone());
    (fixture, Arc::new(dispatcher), answered)
}

/// The tracking state of `service`'s workset row.
async fn rollout_state(db: &SqlitePool, service: &str) -> Option<String> {
    sqlx::query_scalar("SELECT rollout_state FROM ops_run_targets WHERE target_id = ?")
        .bind(service)
        .fetch_optional(db)
        .await
        .expect("the workset row")
}

/// A dispatcher whose every refresh wrote [`NEW_IMAGE`] at version 1 and rolls out.
fn rolling_out() -> Arc<FakeDispatch> {
    Arc::new(FakeDispatch::answering(|_| {
        Ok(rolling(1, OLD_IMAGE, NEW_IMAGE))
    }))
}

/// Sets what the inventory last read of `service`: its version, declared image, update state and
/// previous image.
async fn observe(
    db: &SqlitePool,
    service: &str,
    version: i64,
    declared: &str,
    state: &str,
    previous: Option<&str>,
) {
    sqlx::query(
        "UPDATE services SET version = ?, declared_image_ref = ?, update_state = ?, \
         previous_image = ? WHERE service_id = ?",
    )
    .bind(version)
    .bind(declared)
    .bind(state)
    .bind(previous)
    .bind(service)
    .execute(db)
    .await
    .expect("the service's row");
}

/// The services `dispatch` was sent, in order.
fn sent(dispatch: &FakeDispatch) -> Vec<String> {
    dispatch
        .sent()
        .into_iter()
        .map(|sent| sent.target_id)
        .collect()
}

/// Waits until `dispatch` was sent `count` refreshes; the last one's service.
async fn dispatched(dispatch: &FakeDispatch, count: usize) -> String {
    wait_for(STEP, "a dispatch", || dispatch.sent().len() >= count).await;
    sent(dispatch).pop().expect("a dispatch")
}

/// `run`'s report line for `service`.
fn line<'report>(
    report: &'report crate::maintenance::report::RunReport,
    service: &str,
) -> &'report crate::maintenance::report::TargetResult {
    report
        .targets
        .iter()
        .find(|line| line.service_id == service)
        .expect("the service's line")
}

/// With one slot, the second refresh waits until the first one's rollout is terminal, a rollback
/// under way included.
#[tokio::test]
async fn one_slot_holds_the_next_refresh_until_the_rollout_ends() {
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    seed_service(&db, "svc-b", Some("agent-1"), None).await;
    let dispatch = rolling_out();
    let runner = one_slot(&db, &["svc-a", "svc-b"], &dispatch, |_| {});
    let run =
        tokio::spawn(async move { runner.run(JOB_NAME_DIGEST_REFRESH, applying(true)).await });
    let first = dispatched(&dispatch, 1).await;
    tokio::time::sleep(WINDOW).await;
    assert_eq!(sent(&dispatch).len(), 1, "the first rollout holds the slot");
    observe(
        &db,
        &first,
        2,
        NEW_IMAGE,
        "rollback_started",
        Some(OLD_IMAGE),
    )
    .await;
    tokio::time::sleep(WINDOW).await;
    assert_eq!(
        sent(&dispatch).len(),
        1,
        "a rollback under way still holds it"
    );
    observe(&db, &first, 3, NEW_IMAGE, "completed", Some(OLD_IMAGE)).await;
    let second = dispatched(&dispatch, 2).await;
    assert_ne!(first, second);
    observe(&db, &second, 2, NEW_IMAGE, "completed", Some(OLD_IMAGE)).await;
    let report = run.await.expect("the task").expect("the run");
    assert_eq!(report.status, "completed");
    assert_eq!(report.summary.updated, 2);
    for service in ["svc-a", "svc-b"] {
        let line = line(&report, service);
        assert_eq!(line.result, RESULT_UPDATED, "{service}: {}", line.detail);
        assert_eq!(line.new_digest, DIGEST, "{service}");
    }
}

/// A rollout Swarm rolled back fails its line and frees the slot, and the verdict is recorded on
/// the workset so no resumed run waits on it again.
#[tokio::test]
async fn a_rolled_back_rollout_fails_its_line() {
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    // Already rolled back when the run first reads it: the rollback is all it ever sees.
    observe(
        &db,
        "svc-a",
        3,
        OLD_IMAGE,
        "rollback_completed",
        Some(NEW_IMAGE),
    )
    .await;
    let (_fixture, dispatch, answered) = served_rolling(&db).await;
    let report = one_slot_with(&db, &["svc-a"], dispatch, |_| {})
        .run(JOB_NAME_DIGEST_REFRESH, applying(true))
        .await
        .expect("the run");
    answered.await.expect("the agent answered");
    let line = line(&report, "svc-a");
    assert_eq!(
        (
            line.result.as_str(),
            line.detail.as_str(),
            line.new_digest.as_str()
        ),
        (RESULT_FAILED, "the rollout rolled back", "")
    );
    let row = crate::db::testing::workset_row(&db, &report.run_id, "svc-a").await;
    assert_eq!(row.rollout_state, ops_workset::ROLLOUT_DONE);
    assert_eq!(row.rollout_result.as_deref(), Some(RESULT_FAILED));
    assert_eq!(row.rollout_run_id.as_deref(), Some(report.run_id.as_str()));
}

/// A rollout that does not end within the job's timeout fails its line and frees the slot for
/// the next refresh; a run that keeps no workset waits all the same.
#[tokio::test]
async fn the_timeout_fails_the_line_and_frees_the_slot() {
    for persist in [true, false] {
        let db = memory().await;
        seed_service(&db, "svc-a", Some("agent-1"), None).await;
        seed_service(&db, "svc-b", Some("agent-1"), None).await;
        let dispatch = rolling_out();
        let report = one_slot(&db, &["svc-a", "svc-b"], &dispatch, |config| {
            config.digest_refresh.rollout_timeout = jiff::SignedDuration::from_millis(100);
        })
        .run(JOB_NAME_DIGEST_REFRESH, applying(persist))
        .await
        .expect("the run");
        assert_eq!(sent(&dispatch).len(), 2, "persist {persist}");
        for service in ["svc-a", "svc-b"] {
            let line = line(&report, service);
            assert_eq!(line.result, RESULT_FAILED, "{service}");
            assert_eq!(
                line.detail, "rollout not finished within 100 milliseconds (no update state)",
                "{service}"
            );
            assert_eq!(line.new_digest, "", "{service}");
        }
    }
}

/// Nothing to wait for: a spec the agent read as not rolling out, and a refusal an older agent
/// names as having sent nothing. Both refreshes go out at once, with no row ever moving.
#[tokio::test]
async fn a_refresh_with_nothing_to_roll_out_is_not_waited_on() {
    let refused = || {
        Ok(ActionResultPayload {
            status: ActionStatus::Failure,
            error: Some(ErrorPayload {
                code: ErrorCode::SpecChanged,
                message: "the service's spec changed".to_owned(),
            }),
            ..ActionResultPayload::default()
        })
    };
    let answers: [(Arc<FakeDispatch>, &str); 2] = [
        (
            Arc::new(FakeDispatch::answering(|_| Ok(success(None)))),
            RESULT_UPDATED,
        ),
        // A refusal of a spec changed since the check reads as a skip.
        (
            Arc::new(FakeDispatch::answering(move |_| refused())),
            "skipped",
        ),
    ];
    for (dispatch, result) in answers {
        let db = memory().await;
        seed_service(&db, "svc-a", Some("agent-1"), None).await;
        seed_service(&db, "svc-b", Some("agent-1"), None).await;
        let report = one_slot(&db, &["svc-a", "svc-b"], &dispatch, |_| {})
            .run(JOB_NAME_DIGEST_REFRESH, applying(true))
            .await
            .expect("the run");
        assert_eq!(sent(&dispatch).len(), 2);
        for service in ["svc-a", "svc-b"] {
            assert_eq!(line(&report, service).result, result, "{service}");
        }
    }
}

/// A Docker answer the agent lost may have landed: the slot is held until the rollout ends, and
/// the line keeps its own failure, with how the rollout ended after it.
#[tokio::test]
async fn a_lost_docker_answer_holds_the_slot_and_keeps_its_failure() {
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    let dispatch = Arc::new(FakeDispatch::answering(|_| {
        Ok(ActionResultPayload {
            status: ActionStatus::Failure,
            error: Some(ErrorPayload {
                code: ErrorCode::Internal,
                message: "the engine did not answer the update".to_owned(),
            }),
            service_update: Some(ServiceUpdateResult {
                landed: UpdateLanded::Maybe,
                ..ServiceUpdateResult::default()
            }),
            ..ActionResultPayload::default()
        })
    }));
    let runner = one_slot(&db, &["svc-a"], &dispatch, |_| {});
    let run =
        tokio::spawn(async move { runner.run(JOB_NAME_DIGEST_REFRESH, applying(true)).await });
    dispatched(&dispatch, 1).await;
    tokio::time::sleep(WINDOW).await;
    assert!(!run.is_finished(), "the rollout holds the slot");
    observe(&db, "svc-a", 2, NEW_IMAGE, "completed", Some(OLD_IMAGE)).await;
    let report = run.await.expect("the task").expect("the run");
    let line = line(&report, "svc-a");
    assert_eq!(line.result, RESULT_FAILED);
    assert!(
        line.detail.contains("the engine did not answer the update")
            && line.detail.ends_with("; rollout then completed"),
        "{}",
        line.detail
    );
}

/// The shutdown's cutoff during the only wait ends the run `interrupted`, so it resumes: the
/// line keeps its dispatch's reading, and the workset row is still waited on.
#[tokio::test]
async fn a_wait_the_cutoff_ends_leaves_the_run_interrupted() {
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    let (_fixture, dispatch, answered) = served_rolling(&db).await;
    let runner = one_slot_with(&db, &["svc-a"], dispatch, |_| {});
    let cutting = runner.clone();
    let run =
        tokio::spawn(async move { runner.run(JOB_NAME_DIGEST_REFRESH, applying(true)).await });
    answered.await.expect("the agent answered");
    // Settled as written: the runner has the answer, or is about to, and waits on the rollout.
    let deadline = tokio::time::Instant::now() + STEP;
    while rollout_state(&db, "svc-a").await.as_deref() != Some(ops_workset::ROLLOUT_WAITING) {
        assert!(
            tokio::time::Instant::now() < deadline,
            "the refresh was never settled"
        );
        tokio::time::sleep(Duration::from_millis(5)).await;
    }
    cutting.begin_shutdown();
    cutting.cut_off();
    let report = run.await.expect("the task").expect("the run");
    assert_eq!(report.status, STATUS_INTERRUPTED);
    let line = line(&report, "svc-a");
    assert_eq!(line.result, RESULT_UPDATED);
    assert!(
        line.detail.ends_with("rollout not confirmed (run stopped)"),
        "{}",
        line.detail
    );
    let row = crate::db::testing::workset_row(&db, &report.run_id, "svc-a").await;
    assert_eq!(row.rollout_state, ops_workset::ROLLOUT_WAITING);
    // The rollout is all the run left, and it is enough to resume it.
    let recovery: String = sqlx::query_scalar("SELECT recovery FROM ops_history WHERE run_id = ?")
        .bind(&report.run_id)
        .fetch_one(&db)
        .await
        .expect("the run");
    assert_eq!(recovery, "eligible");
}

/// A rollout whose verdict is known when the shutdown begins leaves nothing to resume: the run
/// is not `interrupted` on its account.
#[tokio::test]
async fn a_verdict_reached_during_the_drain_does_not_interrupt_the_run() {
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    // Another deploy declared a third image and finished: not this refresh's rollout.
    observe(&db, "svc-a", 2, "nginx:1.28", "completed", Some(OLD_IMAGE)).await;
    let slot: Arc<std::sync::Mutex<Option<Runner>>> = Arc::default();
    let seen = Arc::clone(&slot);
    let dispatch = Arc::new(FakeDispatch::answering(move |_| {
        if let Some(runner) = seen.lock().expect("lock").as_ref() {
            runner.begin_shutdown();
        }
        Ok(rolling(1, OLD_IMAGE, NEW_IMAGE))
    }));
    let runner = one_slot(&db, &["svc-a"], &dispatch, |_| {});
    *slot.lock().expect("lock") = Some(runner.clone());
    let report = runner
        .run(JOB_NAME_DIGEST_REFRESH, applying(true))
        .await
        .expect("the run");
    assert_ne!(report.status, STATUS_INTERRUPTED);
    let line = line(&report, "svc-a");
    assert_eq!(
        (line.result.as_str(), line.detail.as_str()),
        (
            RESULT_FAILED,
            "rollout unconfirmed: another update ran during the rollout"
        )
    );
}

/// A success whose settlement could not be recorded still says what the agent wrote: the wait
/// follows the written version, and the line keeps the incomplete record's own reading.
#[tokio::test]
async fn an_unrecorded_success_is_tracked_from_the_agent_s_answer() {
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    // Already showing the new image, completed, but at the written version itself: an older
    // rollout's end, which only the floor tells apart.
    observe(&db, "svc-a", 1, NEW_IMAGE, "completed", Some(OLD_IMAGE)).await;
    let dispatch = Arc::new(FakeDispatch::answering(|_| {
        Err(crate::dispatcher::DispatchError::AuditIncomplete {
            operation_id: "op-1".to_owned(),
            answer: Some(Box::new(rolling(1, OLD_IMAGE, NEW_IMAGE))),
        })
    }));
    let runner = one_slot(&db, &["svc-a"], &dispatch, |_| {});
    let run =
        tokio::spawn(async move { runner.run(JOB_NAME_DIGEST_REFRESH, applying(true)).await });
    dispatched(&dispatch, 1).await;
    tokio::time::sleep(WINDOW).await;
    assert!(
        !run.is_finished(),
        "a row at the written version is not the rollout"
    );
    observe(&db, "svc-a", 2, NEW_IMAGE, "completed", Some(OLD_IMAGE)).await;
    let report = run.await.expect("the task").expect("the run");
    let line = line(&report, "svc-a");
    // The incomplete record's own reading, as the dispatch alone gives it.
    let (result, detail) = crate::maintenance::dispatched::dispatch_line(
        "svc-a",
        Err(&crate::dispatcher::DispatchError::AuditIncomplete {
            operation_id: "op-1".to_owned(),
            answer: Some(Box::new(rolling(1, OLD_IMAGE, NEW_IMAGE))),
        }),
    );
    assert_ne!(result, RESULT_UPDATED);
    assert_eq!(
        (line.result.as_str(), line.detail.as_str()),
        (result, format!("{detail}; rollout then completed").as_str())
    );
}

/// A read that hangs does not hold the slot past the deadline: the wait ends at the job's
/// rollout timeout while the read is still waiting for the database.
#[tokio::test]
async fn a_hung_read_still_ends_at_the_deadline() {
    use crate::maintenance::runner::rollout::{Dispatched, ImageId, Tracked, Verdict, Waited};
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    let dispatch = rolling_out();
    let runner = one_slot(&db, &["svc-a"], &dispatch, |_| {});
    let jobs = test_jobs(|config| {
        config.digest_refresh.rollout_timeout = jiff::SignedDuration::from_millis(100);
    });
    let job = jobs
        .iter()
        .find(|job| job.name == JOB_NAME_DIGEST_REFRESH)
        .expect("the job");
    let options = applying(true);
    let run = ActiveRun {
        run_id: "run-1",
        job,
        options: &options,
        started: crate::hub::testing::test_clock().now(),
        dry_run: false,
        plan: None,
    };
    let tracked = Tracked {
        floor: Some(1),
        old: ImageId::of(OLD_IMAGE),
        new: ImageId::of(NEW_IMAGE),
        foreign: false,
        dispatch: Dispatched::Applied,
    };
    // The pool's only connection, held: every read waits for it.
    let held = db.acquire().await.expect("the connection");
    let waited = tokio::time::timeout(
        Duration::from_secs(5),
        runner.wait_for_rollout(&run, "svc-a", tracked),
    )
    .await
    .expect("the wait ends at its deadline, not the read's");
    drop(held);
    assert!(
        matches!(waited, Waited::Over(Verdict::TimedOut { state: None, .. })),
        "{waited:?}"
    );
}

/// The real dispatcher with every dispatch's timeout cut to [`QUICK`], so an agent that never
/// answers times out within a test; a `settled` flag set once each dispatch has returned.
pub(super) struct Quick {
    inner: crate::dispatcher::Dispatcher,
    pub(super) returned: Arc<std::sync::atomic::AtomicBool>,
}

/// [`Quick`]'s dispatch timeout.
const QUICK: Duration = Duration::from_millis(200);

impl Dispatch for Quick {
    fn run<'call>(
        &'call self,
        origin: crate::dispatcher::Origin<'call>,
        mut options: crate::dispatcher::Options,
    ) -> futures_util::future::BoxFuture<
        'call,
        Result<ActionResultPayload, crate::dispatcher::DispatchError>,
    > {
        options.timeout = QUICK;
        Box::pin(async move {
            let answer = Dispatch::run(&self.inner, origin, options).await;
            self.returned
                .store(true, std::sync::atomic::Ordering::SeqCst);
            answer
        })
    }
}

/// [`Quick`] over `db`, with one agent, `agent-1`, that reads the next request and never answers;
/// the agent's socket, held open, once the request has reached it.
pub(super) async fn quick(
    db: &SqlitePool,
) -> (
    crate::hub::testing::Fixture,
    Quick,
    tokio::task::JoinHandle<crate::hub::testing::Client>,
) {
    let (fixture, mut clients) = crate::api::testing::served(db, &["agent-1"]).await;
    let mut client = clients.remove(0);
    let asked = tokio::spawn(async move {
        loop {
            let envelope =
                crate::hub::testing::read(&mut client, crate::hub::testing::SESSION_WAIT).await;
            if envelope.message_type == runhold_protocol::wire::MessageType::ActionRequest {
                return client;
            }
        }
    });
    let quick = Quick {
        inner: crate::api::testing::dispatcher(db, fixture.hub.clone()),
        returned: Arc::default(),
    };
    (fixture, quick, asked)
}

/// A dispatch that times out may have landed: the dispatcher settles it as waited on, the run
/// waits out its rollout and records the verdict, and nothing is left for a restart to resume.
#[tokio::test]
async fn a_dispatch_timeout_is_waited_on_and_never_again() {
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    let (_fixture, dispatch, _asked) = quick(&db).await;
    let returned = Arc::clone(&dispatch.returned);
    let runner = one_slot_with(&db, &["svc-a"], Arc::new(dispatch), |_| {});
    let run =
        tokio::spawn(async move { runner.run(JOB_NAME_DIGEST_REFRESH, applying(true)).await });
    wait_for(STEP, "the dispatch to time out", || {
        returned.load(std::sync::atomic::Ordering::SeqCst)
    })
    .await;
    // Rolled out on the image the refresh asked for, after the dispatch: with no written version
    // to tell it apart, only a completed rollout of the new image is believed.
    observe(&db, "svc-a", 2, NEW_IMAGE, "completed", Some(OLD_IMAGE)).await;
    let report = run.await.expect("the task").expect("the run");
    let line = line(&report, "svc-a");
    assert_eq!(line.result, RESULT_FAILED);
    assert!(
        line.detail.contains("may or may not") && line.detail.ends_with("; rollout then completed"),
        "{}",
        line.detail
    );
    let row = crate::db::testing::workset_row(&db, &report.run_id, "svc-a").await;
    assert_eq!(row.rollout_state, ops_workset::ROLLOUT_DONE);
    assert_eq!(row.rollout_dispatch_result.as_deref(), Some(RESULT_FAILED));
    assert_eq!(row.rollout_run_id.as_deref(), Some(report.run_id.as_str()));
    assert!(
        !crate::db::repo::ops_recovery::mark_eligible(&db, &report.run_id)
            .await
            .expect("the check"),
        "nothing left to resume"
    );
}

/// A query after the wait holds the slot for a bounded time only: with the pool's only connection
/// busy, it gives up rather than wait out the pool's own acquire timeout.
#[tokio::test]
async fn a_busy_pool_does_not_hold_the_slot_after_the_wait() {
    let db = memory().await;
    let dispatch = rolling_out();
    let runner = one_slot(&db, &["svc-a"], &dispatch, |_| {});
    let jobs = test_jobs(|_| {});
    let job = jobs
        .iter()
        .find(|job| job.name == JOB_NAME_DIGEST_REFRESH)
        .expect("the job");
    let options = applying(true);
    let run = ActiveRun {
        run_id: "run-1",
        job,
        options: &options,
        started: crate::hub::testing::test_clock().now(),
        dry_run: false,
        plan: None,
    };
    let held = db.acquire().await.expect("the connection");
    let pool = db.clone();
    let answered = tokio::time::timeout(
        Duration::from_secs(15),
        runner.bounded(&run, async move {
            ops_workset::get_target(&pool, "run-1", "service", "svc-a").await
        }),
    )
    .await
    .expect("the query gives up before the pool's acquire timeout");
    drop(held);
    assert!(answered.is_err(), "{answered:?}");
}

/// The slot a timed-out rollout holds is released once its verdict write gives up, not when the
/// pool's only connection frees: the line, collected as the slot frees, is done well before the
/// connection is let go. A run that keeps no workset records nothing more for the line, so its
/// duration is how long the slot was held.
#[tokio::test]
async fn a_timed_out_rollout_frees_its_slot_while_the_pool_is_busy() {
    const HOLD: Duration = Duration::from_secs(9);
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    let dispatch = rolling_out();
    let runner = one_slot(&db, &["svc-a"], &dispatch, |config| {
        config.digest_refresh.rollout_timeout = jiff::SignedDuration::from_millis(1500);
    });
    let run =
        tokio::spawn(async move { runner.run(JOB_NAME_DIGEST_REFRESH, applying(false)).await });
    dispatched(&dispatch, 1).await;
    // A real elapsed window for the dispatch's own writes, so the connection is taken while the
    // run waits on the rollout, which reads on its own tasks.
    tokio::time::sleep(Duration::from_millis(500)).await;
    let held = db.acquire().await.expect("the connection");
    tokio::time::sleep(HOLD).await;
    drop(held);
    let report = run.await.expect("the task").expect("the run");
    let line = line(&report, "svc-a");
    assert_eq!(line.result, RESULT_FAILED, "{}", line.detail);
    let held_for = Duration::from_millis(u64::try_from(line.duration_ms).expect("a duration"));
    assert!(
        held_for < HOLD,
        "the slot was held {held_for:?}, until the connection was let go"
    );
}
