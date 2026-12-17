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

//! The recovery's steps: eligibility, the claim, the reopening and the end.

use jiff::Timestamp;
use sqlx::SqlitePool;

use super::*;
use crate::db::repo::ops_history::{self, NewOpsRun};
use crate::db::repo::ops_workset::{self, NewTarget};
use crate::db::testing::memory;

fn at(text: &str) -> Timestamp {
    text.parse().expect("a test timestamp")
}

async fn run(db: &SqlitePool, run_id: &str, status: &str) {
    ops_history::insert_ops_run(
        db,
        &NewOpsRun {
            run_id,
            job_name: "digest-refresh",
            job_type: "digest_refresh",
            trigger: "schedule",
            actor: "scheduler",
            status,
            dry_run: false,
            started_at: at("2026-03-01T10:00:00Z"),
        },
    )
    .await
    .expect("the run");
}

async fn with_pending_target(db: &SqlitePool, run_id: &str) {
    ops_workset::insert_workset(
        db,
        run_id,
        &[NewTarget {
            ordinal: 0,
            target_type: "service",
            target_id: "web",
            target_name: "web",
            planned_ref: "docker.io/library/nginx:latest",
            planned_old_digest: "sha256:old",
        }],
    )
    .await
    .expect("the workset");
}

/// A run's status, recovery and attempts, as text.
async fn column(db: &SqlitePool, run_id: &str, column: &str) -> String {
    let (status, recovery, attempts): (String, String, i64) =
        sqlx::query_as("SELECT status, recovery, attempts FROM ops_history WHERE run_id = ?")
            .bind(run_id)
            .fetch_one(db)
            .await
            .expect("the run");
    match column {
        "status" => status,
        "recovery" => recovery,
        _ => attempts.to_string(),
    }
}

/// Only a run that left work is eligible; one that finished every target, or that kept no
/// workset, is not.
#[tokio::test]
async fn only_a_run_that_left_work_is_eligible() {
    let db = memory().await;
    run(&db, "left-work", "interrupted").await;
    with_pending_target(&db, "left-work").await;
    run(&db, "no-workset", "interrupted").await;
    run(&db, "all-done", "interrupted").await;
    with_pending_target(&db, "all-done").await;
    ops_workset::mark_skipped(&db, "all-done", "service", "web", "skipped")
        .await
        .expect("the skip");
    assert!(mark_eligible(&db, "left-work").await.expect("eligible"));
    assert!(
        !mark_eligible(&db, "no-workset")
            .await
            .expect("not eligible")
    );
    assert!(!mark_eligible(&db, "all-done").await.expect("not eligible"));
    // Every target decided, but a rollout still under way: it still holds a slot to wait out.
    run(&db, "rolling-out", "interrupted").await;
    with_pending_target(&db, "rolling-out").await;
    ops_workset::mark_skipped(&db, "rolling-out", "service", "web", "skipped")
        .await
        .expect("the skip");
    sqlx::query(
        "UPDATE ops_run_targets SET state = 'done', rollout_state = 'waiting' WHERE run_id = ?",
    )
    .bind("rolling-out")
    .execute(&db)
    .await
    .expect("the rollout");
    assert!(mark_eligible(&db, "rolling-out").await.expect("eligible"));
    let listed: Vec<String> = list_recoverable(&db)
        .await
        .expect("the list")
        .into_iter()
        .map(|run| run.run_id)
        .collect();
    assert_eq!(listed, ["left-work", "rolling-out"]);
}

/// The claim and its resumed run are one transaction, and only one contender wins it.
#[tokio::test]
async fn only_one_contender_claims_a_run() {
    let db = memory().await;
    run(&db, "root", "interrupted").await;
    with_pending_target(&db, "root").await;
    assert!(mark_eligible(&db, "root").await.expect("eligible"));
    let first = NewResumedRun {
        run_id: "child-1",
        root: "root",
        started_at: at("2026-03-01T10:05:00Z"),
    };
    let second = NewResumedRun {
        run_id: "child-2",
        ..first
    };
    let (won, lost) = tokio::join!(claim(&db, first), claim(&db, second));
    let outcomes = [won.expect("a claim"), lost.expect("a claim")];
    assert_eq!(
        outcomes.iter().filter(|won| **won).count(),
        1,
        "{outcomes:?}"
    );
    let children: i64 =
        sqlx::query_scalar("SELECT COUNT(*) FROM ops_history WHERE resumed_from = 'root'")
            .fetch_one(&db)
            .await
            .expect("the count");
    assert_eq!(children, 1);
    assert_eq!(column(&db, "root", "recovery").await, RECOVERY_CLAIMED);
    assert_eq!(column(&db, "root", "attempts").await, "1");
}

/// A resumed run a crash left `running` reads `interrupted` after the orphan recovery, and is
/// reopened, counting the attempt, rather than replaced.
#[tokio::test]
async fn a_crashed_resumed_run_is_reopened() {
    let db = memory().await;
    run(&db, "root", "interrupted").await;
    with_pending_target(&db, "root").await;
    mark_eligible(&db, "root").await.expect("eligible");
    let new = NewResumedRun {
        run_id: "child",
        root: "root",
        started_at: at("2026-03-01T10:05:00Z"),
    };
    assert!(claim(&db, new).await.expect("the claim"));
    ops_history::mark_orphaned_ops_runs(&db, at("2026-03-01T10:06:00Z"))
        .await
        .expect("the orphan recovery");
    assert_eq!(column(&db, "child", "status").await, "interrupted");
    assert_eq!(
        open_child(&db, "root").await.expect("the child").as_deref(),
        Some("child")
    );
    assert_eq!(
        reopen(&db, "root").await.expect("the reopening").as_deref(),
        Some("child")
    );
    assert_eq!(column(&db, "child", "status").await, "running");
    assert_eq!(column(&db, "root", "attempts").await, "2");
    finish(&db, "root", RECOVERY_DONE).await.expect("the end");
    assert!(list_recoverable(&db).await.expect("the list").is_empty());
}

/// A root crashed while running is failed, not interrupted: only its eligibility says it may be
/// resumed.
#[tokio::test]
async fn a_crashed_root_fails_and_may_be_resumed() {
    let db = memory().await;
    run(&db, "root", "running").await;
    with_pending_target(&db, "root").await;
    assert_eq!(list_running(&db).await.expect("the list"), ["root"]);
    ops_history::mark_orphaned_ops_runs(&db, at("2026-03-01T10:06:00Z"))
        .await
        .expect("the orphan recovery");
    assert_eq!(column(&db, "root", "status").await, "failed");
    assert!(mark_eligible(&db, "root").await.expect("eligible"));
}
