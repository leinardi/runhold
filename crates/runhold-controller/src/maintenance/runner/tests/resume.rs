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

//! Resuming an interrupted digest refresh (maintenance.md §10.14): only the root's pending
//! targets, each checked against what its run planned, then the recovery's end.

use jiff::SignedDuration;

use super::*;
use crate::db::repo::ops_recovery;
use crate::db::repo::ops_workset::{self, NewTarget};
use crate::hub::authority::{InventoryMark, InventoryReadiness};
use crate::maintenance::report::{RESULT_SKIPPED, RESULT_UPDATED};
use crate::maintenance::runner::resume::{CHANGED, GONE, TAG_MOVED};

const ROOT: &str = "root-run";

/// An inventory that is always ready.
struct Ready;

impl InventoryReadiness for Ready {
    fn current_mark(&self) -> Option<InventoryMark> {
        Some(InventoryMark {
            session_id: "session-1".to_owned(),
            tasks: Arc::default(),
            services: Arc::default(),
            seq: 2,
        })
    }

    fn mark_baseline(&self) -> u64 {
        1
    }

    fn settled_writes(&self) -> Option<u64> {
        Some(0)
    }
}

/// A runner that resumes within `window`, over a ready inventory.
fn resuming(
    db: &SqlitePool,
    checker: FakeChecker,
    dispatch: Arc<dyn Dispatch>,
    window: SignedDuration,
) -> Runner {
    let mut parts = runner_parts(
        db,
        Arc::new(checker),
        dispatch,
        test_jobs(|config| config.digest_refresh.resume_window = window),
    );
    parts.readiness = Some(Arc::new(Ready));
    Runner::new(parts)
}

/// The root run, interrupted at `started` and eligible, with `targets` as its workset:
/// `(service, state, planned new digest)`.
async fn interrupted_root(db: &SqlitePool, started: &str, targets: &[(&str, &str, Option<&str>)]) {
    ops_history::insert_ops_run(
        db,
        &ops_history::NewOpsRun {
            run_id: ROOT,
            job_name: JOB_NAME_DIGEST_REFRESH,
            job_type: "digest_refresh",
            trigger: "schedule",
            actor: "scheduler",
            status: "interrupted",
            dry_run: false,
            started_at: started.parse().expect("a stamp"),
        },
    )
    .await
    .expect("the root");
    let rows: Vec<NewTarget<'_>> = targets
        .iter()
        .zip(0_i64..)
        .map(|((service, _, _), ordinal)| NewTarget {
            ordinal,
            target_type: "service",
            target_id: service,
            target_name: service,
            planned_ref: "docker.io/library/nginx:latest",
            planned_old_digest: "sha256:old",
        })
        .collect();
    ops_workset::insert_workset(db, ROOT, &rows)
        .await
        .expect("the workset");
    for (service, state, planned) in targets {
        sqlx::query(
            "UPDATE ops_run_targets SET state = ?, planned_new_digest = ?, \
             result = CASE WHEN ? = 'done' THEN 'success' END WHERE target_id = ?",
        )
        .bind(state)
        .bind(planned)
        .bind(state)
        .bind(service)
        .execute(db)
        .await
        .expect("the target's progress");
    }
    assert!(
        ops_recovery::mark_eligible(db, ROOT)
            .await
            .expect("eligible")
    );
}

/// The resumed run of the root, and its report's lines as (service, result, detail).
async fn resumed(db: &SqlitePool) -> (String, String, Vec<(String, String, String)>) {
    let (run_id, status, detail): (String, String, Option<String>) = sqlx::query_as(
        "SELECT run_id, status, detail_json FROM ops_history WHERE resumed_from = ?",
    )
    .bind(ROOT)
    .fetch_one(db)
    .await
    .expect("the resumed run");
    let lines: Vec<crate::maintenance::report::TargetResult> =
        serde_json::from_str(&detail.unwrap_or_else(|| "[]".to_owned())).expect("the lines");
    let lines = lines
        .into_iter()
        .map(|line| (line.target_id, line.result, line.detail))
        .collect();
    (run_id, status, lines)
}

async fn recovery(db: &SqlitePool) -> String {
    sqlx::query_scalar("SELECT recovery FROM ops_history WHERE run_id = ?")
        .bind(ROOT)
        .fetch_one(db)
        .await
        .expect("the root")
}

/// A resumed run refreshes only what its root left pending and still as it planned: a done
/// target is not touched, one redeployed since or gone is skipped with why, and the recovery
/// ends done.
#[tokio::test]
async fn a_resumed_run_finishes_only_what_its_run_left() {
    let db = memory().await;
    for service in ["svc-done", "svc-pending", "svc-moved", "svc-retagged"] {
        seed_service(&db, service, Some("agent-1"), None).await;
    }
    sqlx::query("UPDATE services SET image_ref = 'nginx:1.27' WHERE service_id = 'svc-retagged'")
        .execute(&db)
        .await
        .expect("retag");
    sqlx::query("UPDATE services SET image_digest = 'sha256:other' WHERE service_id = 'svc-moved'")
        .execute(&db)
        .await
        .expect("redeploy");
    interrupted_root(
        &db,
        "2026-11-18T09:00:00Z",
        &[
            ("svc-done", "done", Some("sha256:new")),
            ("svc-pending", "pending", None),
            ("svc-moved", "pending", None),
            ("svc-retagged", "pending", None),
            ("svc-gone", "pending", None),
        ],
    )
    .await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let runner = resuming(
        &db,
        FakeChecker::answering([
            ("svc-done", check(STATE_UPDATE_AVAILABLE, "sha256:new")),
            ("svc-pending", check(STATE_UPDATE_AVAILABLE, "sha256:new")),
            ("svc-moved", check(STATE_UPDATE_AVAILABLE, "sha256:new")),
            ("svc-retagged", check(STATE_UPDATE_AVAILABLE, "sha256:new")),
        ]),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        SignedDuration::from_hours(24 * 365 * 10),
    );
    runner.resume_interrupted(&CancellationToken::new()).await;
    let sent: Vec<String> = dispatch
        .sent()
        .into_iter()
        .map(|sent| sent.target_id)
        .collect();
    assert_eq!(sent, ["svc-pending"]);
    let (_, status, lines) = resumed(&db).await;
    assert_eq!(status, "completed", "{lines:?}");
    let line = |id: &str| {
        lines
            .iter()
            .find(|line| line.0 == id)
            .unwrap_or_else(|| panic!("no line for {id}: {lines:?}"))
            .clone()
    };
    assert_eq!(line("svc-pending").1, RESULT_UPDATED);
    assert_eq!(
        (line("svc-moved").1, line("svc-moved").2),
        (RESULT_SKIPPED.to_owned(), CHANGED.to_owned())
    );
    assert_eq!(line("svc-retagged").2, CHANGED);
    assert_eq!(line("svc-gone").2, GONE);
    assert!(lines.iter().all(|line| line.0 != "svc-done"), "{lines:?}");
    assert_eq!(recovery(&db).await, ops_recovery::RECOVERY_DONE);
}

/// A target whose tag now resolves to another digest than its run planned is not refreshed
/// toward the new one.
#[tokio::test]
async fn a_tag_that_moved_since_the_run_is_not_refreshed() {
    let db = memory().await;
    seed_service(&db, "svc-released", Some("agent-1"), None).await;
    interrupted_root(
        &db,
        "2026-11-18T09:00:00Z",
        &[("svc-released", "pending", Some("sha256:planned"))],
    )
    .await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    resuming(
        &db,
        FakeChecker::answering([(
            "svc-released",
            check(STATE_UPDATE_AVAILABLE, "sha256:later"),
        )]),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        SignedDuration::from_hours(24 * 365 * 10),
    )
    .resume_interrupted(&CancellationToken::new())
    .await;
    assert!(dispatch.sent().is_empty());
    let (_, _, lines) = resumed(&db).await;
    assert_eq!(lines[0].2, TAG_MOVED, "{lines:?}");
}

/// A run whose window has passed is closed as expired, and nothing is resumed.
#[tokio::test]
async fn a_run_past_its_window_expires() {
    let db = memory().await;
    seed_service(&db, "svc-pending", Some("agent-1"), None).await;
    interrupted_root(
        &db,
        "2000-01-01T00:00:00Z",
        &[("svc-pending", "pending", None)],
    )
    .await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    resuming(
        &db,
        FakeChecker::answering([]),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        SignedDuration::from_hours(1),
    )
    .resume_interrupted(&CancellationToken::new())
    .await;
    assert!(dispatch.sent().is_empty());
    assert_eq!(recovery(&db).await, ops_recovery::RECOVERY_EXPIRED);
}

/// A resumed run cut short as often as it may be is closed as exhausted, and the resumed run the
/// last restart left is failed with the reason.
#[tokio::test]
async fn a_run_resumed_too_often_is_exhausted() {
    let db = memory().await;
    seed_service(&db, "svc-pending", Some("agent-1"), None).await;
    interrupted_root(
        &db,
        "2026-11-18T09:00:00Z",
        &[("svc-pending", "pending", None)],
    )
    .await;
    let new = ops_recovery::NewResumedRun {
        run_id: "child",
        root: ROOT,
        started_at: "2026-11-18T09:10:00Z".parse().expect("a stamp"),
    };
    assert!(ops_recovery::claim(&db, new).await.expect("the claim"));
    sqlx::query("UPDATE ops_history SET attempts = 3 WHERE run_id = ?")
        .bind(ROOT)
        .execute(&db)
        .await
        .expect("the attempts");
    sqlx::query("UPDATE ops_history SET status = 'interrupted' WHERE run_id = 'child'")
        .execute(&db)
        .await
        .expect("the child");
    let dispatch = Arc::new(FakeDispatch::succeeding());
    resuming(
        &db,
        FakeChecker::answering([]),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        SignedDuration::from_hours(24 * 365 * 10),
    )
    .resume_interrupted(&CancellationToken::new())
    .await;
    assert!(dispatch.sent().is_empty());
    assert_eq!(recovery(&db).await, ops_recovery::RECOVERY_EXHAUSTED);
    let (status, summary): (String, Option<String>) =
        sqlx::query_as("SELECT status, summary_json FROM ops_history WHERE run_id = 'child'")
            .fetch_one(&db)
            .await
            .expect("the child");
    assert_eq!(status, "failed");
    assert!(summary.unwrap_or_default().contains("resumed as often"));
}

/// Resuming turned off, a zero window, closes the run as expired.
#[tokio::test]
async fn resuming_off_closes_the_run() {
    let db = memory().await;
    seed_service(&db, "svc-pending", Some("agent-1"), None).await;
    interrupted_root(
        &db,
        "2026-11-18T09:00:00Z",
        &[("svc-pending", "pending", None)],
    )
    .await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    resuming(
        &db,
        FakeChecker::answering([]),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        SignedDuration::ZERO,
    )
    .resume_interrupted(&CancellationToken::new())
    .await;
    assert!(dispatch.sent().is_empty());
    assert_eq!(recovery(&db).await, ops_recovery::RECOVERY_EXPIRED);
}

/// A run a crash left `running` fails, and is eligible to resume over what it left.
#[tokio::test]
async fn a_crashed_run_may_be_resumed() {
    let db = memory().await;
    interrupted_root(
        &db,
        "2026-11-18T09:00:00Z",
        &[("svc-pending", "pending", None)],
    )
    .await;
    sqlx::query("UPDATE ops_history SET status = 'running', recovery = 'none' WHERE run_id = ?")
        .bind(ROOT)
        .execute(&db)
        .await
        .expect("a crashed run");
    let runner = resuming(
        &db,
        FakeChecker::answering([]),
        Arc::new(FakeDispatch::succeeding()),
        SignedDuration::from_hours(1),
    );
    runner.recover_orphans().await.expect("the recovery");
    assert_eq!(recovery(&db).await, ops_recovery::RECOVERY_ELIGIBLE);
}

/// A resumed run the controller's stop cuts short keeps its root claimed, so the next start
/// reopens it rather than calling the recovery done.
#[tokio::test]
async fn a_stopped_resumed_run_stays_reopenable() {
    let db = memory().await;
    seed_service(&db, "svc-pending", Some("agent-1"), None).await;
    interrupted_root(
        &db,
        "2026-11-18T09:00:00Z",
        &[("svc-pending", "pending", None)],
    )
    .await;
    let stop = CancellationToken::new();
    let stopping = stop.clone();
    // The stop lands while the refresh is out.
    let dispatch = Arc::new(FakeDispatch::answering(move |_| {
        stopping.cancel();
        Ok(crate::maintenance::testing::success(None))
    }));
    resuming(
        &db,
        FakeChecker::answering([("svc-pending", check(STATE_UPDATE_AVAILABLE, "sha256:new"))]),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        SignedDuration::from_hours(24 * 365 * 10),
    )
    .resume_interrupted(&stop)
    .await;
    assert_eq!(dispatch.sent().len(), 1);
    assert_eq!(recovery(&db).await, ops_recovery::RECOVERY_CLAIMED);
}

/// A run is not resumed while its job is configured as a dry run: a resumed run exists only to
/// change what its run left. It stays resumable.
#[tokio::test]
async fn a_run_is_not_resumed_while_its_job_is_a_dry_run() {
    let db = memory().await;
    seed_service(&db, "svc-pending", Some("agent-1"), None).await;
    interrupted_root(
        &db,
        "2026-11-18T09:00:00Z",
        &[("svc-pending", "pending", None)],
    )
    .await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let mut parts = runner_parts(
        &db,
        Arc::new(FakeChecker::answering([(
            "svc-pending",
            check(STATE_UPDATE_AVAILABLE, "sha256:new"),
        )])),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        test_jobs(|config| {
            config.digest_refresh.resume_window = SignedDuration::from_hours(24 * 365 * 10);
            config.digest_refresh.dry_run = true;
        }),
    );
    parts.readiness = Some(Arc::new(Ready));
    Runner::new(parts)
        .resume_interrupted(&CancellationToken::new())
        .await;
    assert!(dispatch.sent().is_empty());
    assert_eq!(recovery(&db).await, ops_recovery::RECOVERY_ELIGIBLE);
}

/// The image the root's refresh wrote, for the rollout tests: a well-formed digest, since the
/// rollout compares parsed references.
const WRITTEN: &str =
    "nginx:latest@sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc";

/// Records on the root's `service` row a rollout in `state` from a refresh written at version 1,
/// with the dispatch's own line when it is ambiguous.
async fn tracked(db: &SqlitePool, service: &str, state: &str, ambiguous: Option<(&str, &str)>) {
    sqlx::query(
        "UPDATE ops_run_targets SET rollout_state = ?, rollout_floor = CASE WHEN ? = 'waiting' \
         THEN 1 END, rollout_old_image = 'nginx:latest', rollout_new_image = ?, \
         rollout_dispatch_result = ?, rollout_dispatch_detail = ? WHERE target_id = ?",
    )
    .bind(state)
    .bind(state)
    .bind(WRITTEN)
    .bind(ambiguous.map(|(result, _)| result))
    .bind(ambiguous.map(|(_, detail)| detail))
    .bind(service)
    .execute(db)
    .await
    .expect("the tracked rollout");
}

/// `service`'s rollout, as the inventory last read it, completed on the written image.
async fn rolled_out(db: &SqlitePool, service: &str) {
    sqlx::query(
        "UPDATE services SET version = 2, declared_image_ref = ?, update_state = 'completed', \
         previous_image = 'nginx:latest' WHERE service_id = ?",
    )
    .bind(WRITTEN)
    .bind(service)
    .execute(db)
    .await
    .expect("the rollout");
}

/// The rollout tracking of `service`'s root row: its state and the run that recorded the verdict.
async fn rollout_of(db: &SqlitePool, service: &str) -> (String, Option<String>) {
    sqlx::query_as("SELECT rollout_state, rollout_run_id FROM ops_run_targets WHERE target_id = ?")
        .bind(service)
        .fetch_one(db)
        .await
        .expect("the root's row")
}

/// With one slot, a resumed run first waits out the rollout its root left: the pending target is
/// dispatched only once that rollout is terminal, and the verdict is recorded as the resumed
/// run's.
#[tokio::test]
async fn a_resumed_run_waits_on_its_root_s_rollout_before_the_pending_targets() {
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    seed_service(&db, "svc-b", Some("agent-1"), None).await;
    interrupted_root(
        &db,
        "2026-11-18T09:00:00Z",
        &[
            ("svc-a", "done", Some("sha256:new")),
            ("svc-b", "pending", None),
        ],
    )
    .await;
    tracked(&db, "svc-a", ops_workset::ROLLOUT_WAITING, None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    // One slot: the root's rollout takes it first.
    let mut parts = runner_parts(
        &db,
        Arc::new(FakeChecker::answering([(
            "svc-b",
            check(STATE_UPDATE_AVAILABLE, "sha256:new"),
        )])),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        test_jobs(|config| {
            config.digest_refresh.resume_window = SignedDuration::from_hours(24 * 365 * 10);
            config.digest_refresh.concurrency = 1;
        }),
    );
    parts.readiness = Some(Arc::new(Ready));
    let runner = Runner::new(parts).with_rollout_poll(std::time::Duration::from_millis(5));
    let resume = tokio::spawn(async move {
        Box::pin(runner.resume_interrupted(&CancellationToken::new())).await;
    });
    // A real elapsed window over many polls of the wait: nothing may be sent within it.
    tokio::time::sleep(std::time::Duration::from_millis(150)).await;
    assert!(
        dispatch.sent().is_empty(),
        "the root's rollout holds the slot"
    );
    rolled_out(&db, "svc-a").await;
    resume.await.expect("the recovery");
    let sent: Vec<String> = dispatch
        .sent()
        .into_iter()
        .map(|sent| sent.target_id)
        .collect();
    assert_eq!(sent, ["svc-b"]);
    let (child, status, lines) = resumed(&db).await;
    assert_eq!(status, "completed");
    for service in ["svc-a", "svc-b"] {
        let line = lines
            .iter()
            .find(|line| line.0 == service)
            .expect("the line");
        assert_eq!(line.1, RESULT_UPDATED, "{service}: {}", line.2);
    }
    assert_eq!(
        rollout_of(&db, "svc-a").await,
        (ops_workset::ROLLOUT_DONE.to_owned(), Some(child))
    );
}

/// A resumed wait on an ambiguous dispatch keeps its line: the stored dispatch result and
/// detail, with how the rollout ended after them. A row armed and never settled reads as an
/// unknown outcome, one the startup reconciliation confirmed (no written version, no dispatch
/// line) as the refresh it was, and a verdict already recorded is never waited on again.
#[tokio::test]
async fn a_resumed_wait_keeps_the_dispatch_s_own_line() {
    let db = memory().await;
    for service in ["svc-lost", "svc-armed", "svc-judged", "svc-confirmed"] {
        seed_service(&db, service, Some("agent-1"), None).await;
        rolled_out(&db, service).await;
    }
    interrupted_root(
        &db,
        "2026-11-18T09:00:00Z",
        &[
            ("svc-lost", "done", Some("sha256:new")),
            ("svc-armed", "dispatched", Some("sha256:new")),
            ("svc-judged", "done", Some("sha256:new")),
            ("svc-confirmed", "done", Some("sha256:new")),
        ],
    )
    .await;
    // As `reconcile`'s confirmation settles a handed-off refresh: waited on, with no version.
    tracked(&db, "svc-confirmed", ops_workset::ROLLOUT_WAITING, None).await;
    sqlx::query(
        "UPDATE ops_run_targets SET rollout_floor = NULL WHERE target_id = 'svc-confirmed'",
    )
    .execute(&db)
    .await
    .expect("no written version");
    tracked(
        &db,
        "svc-lost",
        ops_workset::ROLLOUT_WAITING,
        Some(("failed", "the engine did not answer the update")),
    )
    .await;
    tracked(&db, "svc-armed", ops_workset::ROLLOUT_ARMED, None).await;
    tracked(&db, "svc-judged", ops_workset::ROLLOUT_DONE, None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    Box::pin(
        resuming(
            &db,
            FakeChecker::answering([]),
            Arc::clone(&dispatch) as Arc<dyn Dispatch>,
            SignedDuration::from_hours(24 * 365 * 10),
        )
        .with_rollout_poll(std::time::Duration::from_millis(5))
        .resume_interrupted(&CancellationToken::new()),
    )
    .await;
    assert!(dispatch.sent().is_empty());
    let (_, _, lines) = resumed(&db).await;
    let line = |service: &str| {
        lines
            .iter()
            .find(|line| line.0 == service)
            .map(|line| (line.1.clone(), line.2.clone()))
    };
    assert_eq!(
        line("svc-lost"),
        Some((
            "failed".to_owned(),
            "the engine did not answer the update; rollout then completed".to_owned()
        ))
    );
    assert_eq!(
        line("svc-armed"),
        Some((
            "failed".to_owned(),
            format!(
                "{}; rollout then completed",
                crate::maintenance::dispatched::OUTCOME_UNKNOWN_DETAIL
            )
        ))
    );
    assert_eq!(
        line("svc-confirmed"),
        Some(("updated".to_owned(), "refreshed to new digest".to_owned()))
    );
    assert_eq!(
        line("svc-judged"),
        None,
        "a verdict is never waited on again"
    );
}

/// A resumed run a restart cut short is reopened, and its report still names the verdicts it
/// recorded before the restart.
#[tokio::test]
async fn a_reopened_run_reports_the_verdicts_it_recorded() {
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    interrupted_root(
        &db,
        "2026-11-18T09:00:00Z",
        // svc-b keeps the root eligible, as the rollout did before the restart.
        &[
            ("svc-a", "done", Some("sha256:new")),
            ("svc-b", "pending", None),
        ],
    )
    .await;
    let child = "child-run";
    assert!(
        ops_recovery::claim(
            &db,
            ops_recovery::NewResumedRun {
                run_id: child,
                root: ROOT,
                started_at: "2026-11-18T09:30:00Z".parse().expect("a stamp"),
            },
        )
        .await
        .expect("claimed")
    );
    tracked(&db, "svc-a", ops_workset::ROLLOUT_WAITING, None).await;
    assert_eq!(
        ops_workset::set_rollout_done(
            &db,
            child,
            "service",
            "svc-a",
            None,
            "failed",
            "the rollout rolled back"
        )
        .await
        .expect("the verdict"),
        1
    );
    let dispatch = Arc::new(FakeDispatch::succeeding());
    Box::pin(
        resuming(
            &db,
            FakeChecker::answering([]),
            Arc::clone(&dispatch) as Arc<dyn Dispatch>,
            SignedDuration::from_hours(24 * 365 * 10),
        )
        .resume_interrupted(&CancellationToken::new()),
    )
    .await;
    let (run_id, _, lines) = resumed(&db).await;
    assert_eq!(run_id, child);
    assert!(
        dispatch.sent().is_empty(),
        "a recorded verdict is not waited on again"
    );
    assert!(
        lines.contains(&(
            "svc-a".to_owned(),
            "failed".to_owned(),
            "the rollout rolled back".to_owned()
        )),
        "{lines:?}"
    );
}

/// An outstanding rollout holds one slot, not all of them: with slots to spare, the pending
/// target is dispatched while the root's rollout is still waited on.
#[tokio::test]
async fn an_outstanding_rollout_holds_only_its_own_slot() {
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    seed_service(&db, "svc-b", Some("agent-1"), None).await;
    interrupted_root(
        &db,
        "2026-11-18T09:00:00Z",
        &[
            ("svc-a", "done", Some("sha256:new")),
            ("svc-b", "pending", None),
        ],
    )
    .await;
    tracked(&db, "svc-a", ops_workset::ROLLOUT_WAITING, None).await;
    let dispatch = Arc::new(FakeDispatch::succeeding());
    let mut parts = runner_parts(
        &db,
        Arc::new(FakeChecker::answering([(
            "svc-b",
            check(STATE_UPDATE_AVAILABLE, "sha256:new"),
        )])),
        Arc::clone(&dispatch) as Arc<dyn Dispatch>,
        test_jobs(|config| {
            config.digest_refresh.resume_window = SignedDuration::from_hours(24 * 365 * 10);
            config.digest_refresh.concurrency = 2;
        }),
    );
    parts.readiness = Some(Arc::new(Ready));
    let runner = Runner::new(parts).with_rollout_poll(std::time::Duration::from_millis(5));
    let resume = tokio::spawn(async move {
        Box::pin(runner.resume_interrupted(&CancellationToken::new())).await;
    });
    crate::hub::testing::wait_for(
        std::time::Duration::from_secs(10),
        "the pending target's dispatch",
        || !dispatch.sent().is_empty(),
    )
    .await;
    assert!(!resume.is_finished(), "svc-a's rollout is still waited on");
    rolled_out(&db, "svc-a").await;
    resume.await.expect("the recovery");
    let (_, status, lines) = resumed(&db).await;
    assert_eq!(status, "completed");
    assert_eq!(lines.len(), 2, "{lines:?}");
}

/// A dispatch whose settlement could not be recorded leaves its row armed. Cut during the wait,
/// the run is interrupted, and the resumed run treats the armed row as a rollout to wait out,
/// with an unknown outcome.
#[tokio::test]
async fn a_refresh_whose_settlement_failed_is_waited_on_when_resumed() {
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    let (_fixture, dispatch, asked) = super::rollout::quick(&db).await;
    let returned = Arc::clone(&dispatch.returned);
    let digest = WRITTEN.rsplit('@').next().expect("the written digest");
    let runner = Runner::new(runner_parts(
        &db,
        Arc::new(FakeChecker::answering([(
            "svc-a",
            check(STATE_UPDATE_AVAILABLE, digest),
        )])),
        Arc::new(dispatch),
        test_jobs(|config| {
            config.digest_refresh.resume_window = SignedDuration::from_hours(24 * 365 * 10);
        }),
    ))
    .with_rollout_poll(std::time::Duration::from_millis(5));
    let cutting = runner.clone();
    let run = tokio::spawn(async move {
        runner
            .run(
                JOB_NAME_DIGEST_REFRESH,
                RunOptions {
                    trigger: Trigger::Schedule,
                    actor: "scheduler".to_owned(),
                    dry_run: false,
                    persist: true,
                    override_protect: false,
                    caller: Caller::from_identity(None, ""),
                    cancel: CancellationToken::new(),
                },
            )
            .await
    });
    let _client = asked.await.expect("the request reached the agent");
    // The intent is recorded; its settlement, after the timeout, is refused.
    sqlx::query(
        "CREATE TRIGGER refuse_audit BEFORE INSERT ON audit_events \
         BEGIN SELECT RAISE(ABORT, 'refused'); END",
    )
    .execute(&db)
    .await
    .expect("make the audit append fail");
    crate::hub::testing::wait_for(
        std::time::Duration::from_secs(10),
        "the dispatch to time out",
        || returned.load(std::sync::atomic::Ordering::SeqCst),
    )
    .await;
    cutting.begin_shutdown();
    cutting.cut_off();
    let report = run.await.expect("the task").expect("the run");
    assert_eq!(report.status, "interrupted");
    let (state, _) = rollout_of(&db, "svc-a").await;
    assert_eq!(state, ops_workset::ROLLOUT_ARMED);
    sqlx::query("DROP TRIGGER refuse_audit")
        .execute(&db)
        .await
        .expect("let the audit append succeed");
    rolled_out(&db, "svc-a").await;
    let mut parts = runner_parts(
        &db,
        Arc::new(FakeChecker::answering([])),
        Arc::new(FakeDispatch::succeeding()),
        test_jobs(|config| {
            config.digest_refresh.resume_window = SignedDuration::from_hours(24 * 365 * 10);
        }),
    );
    parts.readiness = Some(Arc::new(Ready));
    Box::pin(
        Runner::new(parts)
            .with_rollout_poll(std::time::Duration::from_millis(5))
            .resume_interrupted(&CancellationToken::new()),
    )
    .await;
    let detail: Option<String> =
        sqlx::query_scalar("SELECT detail_json FROM ops_history WHERE resumed_from = ?")
            .bind(&report.run_id)
            .fetch_one(&db)
            .await
            .expect("the resumed run");
    let lines: Vec<crate::maintenance::report::TargetResult> =
        serde_json::from_str(&detail.unwrap_or_default()).expect("the lines");
    let lines: Vec<(&str, &str)> = lines
        .iter()
        .map(|line| (line.result.as_str(), line.detail.as_str()))
        .collect();
    assert_eq!(
        lines,
        [(
            "failed",
            format!(
                "{}; rollout then completed",
                crate::maintenance::dispatched::OUTCOME_UNKNOWN_DETAIL
            )
            .as_str()
        )]
    );
}

/// A row armed when the resumed run began, which a settlement then moves to waiting as written
/// (the reconciliation's retry, or a sweep), is read as that settlement says once its rollout ends:
/// a confirmed refresh whose rollout completed reads `updated`, not an unknown outcome.
#[tokio::test]
async fn a_settlement_during_the_wait_decides_the_line() {
    let db = memory().await;
    seed_service(&db, "svc-a", Some("agent-1"), None).await;
    interrupted_root(
        &db,
        "2026-11-18T09:00:00Z",
        &[("svc-a", "dispatched", Some("sha256:new"))],
    )
    .await;
    tracked(&db, "svc-a", ops_workset::ROLLOUT_ARMED, None).await;
    let runner = resuming(
        &db,
        FakeChecker::answering([]),
        Arc::new(FakeDispatch::succeeding()),
        SignedDuration::from_hours(24 * 365 * 10),
    )
    .with_rollout_poll(std::time::Duration::from_millis(5));
    let resume = tokio::spawn(async move {
        Box::pin(runner.resume_interrupted(&CancellationToken::new())).await;
    });
    // A real elapsed window, for the resumed run to begin waiting on the armed row.
    tokio::time::sleep(std::time::Duration::from_millis(150)).await;
    assert!(!resume.is_finished(), "the rollout is waited on");
    // As the confirmation settles it: waited on, as written, with no dispatch line.
    sqlx::query(
        "UPDATE ops_run_targets SET rollout_state = 'waiting', rollout_floor = NULL \
         WHERE target_id = 'svc-a'",
    )
    .execute(&db)
    .await
    .expect("the settlement");
    rolled_out(&db, "svc-a").await;
    resume.await.expect("the recovery");
    let (_, _, lines) = resumed(&db).await;
    assert_eq!(
        lines,
        [(
            "svc-a".to_owned(),
            "updated".to_owned(),
            "refreshed to new digest".to_owned()
        )]
    );
}
