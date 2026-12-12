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

use jiff::{SignedDuration, Timestamp};

use super::*;
use crate::db::testing;

fn at(second: i64) -> Timestamp {
    Timestamp::from_second(second).expect("a timestamp")
}

fn started(
    run_id: &'static str,
    job_name: &'static str,
    job_type: &'static str,
    status: &'static str,
    started_at: Timestamp,
) -> NewOpsRun<'static> {
    NewOpsRun {
        run_id,
        job_name,
        job_type,
        trigger: "manual",
        actor: "admin",
        status,
        dry_run: false,
        started_at,
    }
}

/// Go: `TestInsertFinishAndGetOpsRun`
#[tokio::test]
async fn a_run_is_inserted_finished_and_read() {
    let db = testing::memory().await;
    let begin = at(1_767_225_600);
    let mut run = started(
        "run-1",
        "digest-refresh",
        "digest_refresh",
        "running",
        begin,
    );
    run.trigger = "schedule";
    run.actor = "scheduler";
    insert_ops_run(&db, &run).await.expect("insert");
    let ended = begin + SignedDuration::from_mins(1);
    finish_ops_run(
        &db,
        &FinishedOpsRun {
            run_id: "run-1",
            status: "completed",
            ended_at: ended,
            summary_json: r#"{"scanned":1,"updated":1,"skipped":0,"failed":0}"#,
            detail_json: r#"[{"service":"web"}]"#,
        },
    )
    .await
    .expect("finish");
    let read = get_ops_run_by_run_id(&db, "run-1")
        .await
        .expect("get")
        .expect("the run");
    assert_eq!(read.status, "completed");
    assert_eq!(read.ended_at, Some(ended));
    assert_eq!(read.started_at, begin);
    assert!(!read.dry_run);
    assert_eq!(
        get_ops_run_by_run_id(&db, "missing").await.expect("get"),
        None
    );
}

/// Go: `TestListAndCountOpsRuns_Filters`
#[tokio::test]
async fn runs_are_listed_and_counted_by_filter() {
    let db = testing::memory().await;
    let now = at(1_767_225_600);
    for run in [
        started(
            "run-a",
            "digest-refresh",
            "digest_refresh",
            "completed",
            now,
        ),
        started(
            "run-b",
            "image-scan",
            "scan",
            "completed",
            now + SignedDuration::from_secs(1),
        ),
        started(
            "run-c",
            "digest-refresh",
            "digest_refresh",
            "skipped",
            now + SignedDuration::from_secs(2),
        ),
    ] {
        insert_ops_run(&db, &run).await.expect("insert");
    }
    let runs = list_ops_runs(
        &db,
        &OpsRunFilter {
            job_name: "digest-refresh",
            limit: 10,
            ..OpsRunFilter::default()
        },
    )
    .await
    .expect("list");
    let ids: Vec<&str> = runs.iter().map(|run| run.run_id.as_str()).collect();
    assert_eq!(ids, ["run-c", "run-a"], "the most recent first");
    let scans = count_ops_runs(
        &db,
        &OpsRunFilter {
            job_type: "scan",
            ..OpsRunFilter::default()
        },
    )
    .await
    .expect("count");
    assert_eq!(scans, 1);
    assert_eq!(latest_ops_run_per_job(&db).await.expect("latest").len(), 2);
}

/// Go: `TestMarkOrphanedOpsRuns`
#[tokio::test]
async fn an_orphaned_run_is_failed() {
    let db = testing::memory().await;
    let now = at(1_767_225_600);
    insert_ops_run(
        &db,
        &started(
            "run-orphan",
            "digest-refresh",
            "digest_refresh",
            "running",
            now,
        ),
    )
    .await
    .expect("insert");
    mark_orphaned_ops_runs(&db, now + SignedDuration::from_mins(1))
        .await
        .expect("mark");
    let read = get_ops_run_by_run_id(&db, "run-orphan")
        .await
        .expect("get")
        .expect("the run");
    assert_eq!(read.status, "failed");
    assert_eq!(read.ended_at, Some(now + SignedDuration::from_mins(1)));
}

/// The latest run of one type is the last inserted, whatever its outcome; none before one ran.
#[tokio::test]
async fn the_latest_run_of_a_type_is_the_last_inserted() {
    let db = testing::memory().await;
    assert!(
        latest_ops_run_by_job_type(&db, "scan")
            .await
            .expect("latest")
            .is_none()
    );
    let begin = at(1_767_225_600);
    for (run_id, job_name, job_type, offset) in [
        ("scan-1", "image-scan", "scan", 0),
        ("scan-2", "image-scan", "scan", 60),
        ("refresh-1", "digest-refresh", "digest_refresh", 120),
    ] {
        insert_ops_run(
            &db,
            &started(
                run_id,
                job_name,
                job_type,
                "failed",
                begin + SignedDuration::from_secs(offset),
            ),
        )
        .await
        .expect("insert");
    }
    let latest = latest_ops_run_by_job_type(&db, "scan")
        .await
        .expect("latest")
        .expect("a scan");
    assert_eq!(latest.run_id, "scan-2");
    assert_eq!(latest.status, "failed");
}
/// Migration 0006 rebuilds the table for the `interrupted` status and keeps every row.
#[tokio::test]
async fn migration_0006_keeps_the_runs_and_admits_interrupted() {
    let db = testing::at_version(
        5,
        "INSERT INTO ops_history (run_id, job_name, job_type, trigger, actor, status, started_at, \
         summary_json) VALUES ('run-old', 'digest-refresh', 'digest_refresh', 'schedule', \
         'scheduler', 'partial', '2026-12-01T04:00:00Z', '{\"scanned\":2}');",
    )
    .await;
    crate::db::migrate(&db)
        .await
        .expect("the migration applies");
    let old = get_ops_run_by_run_id(&db, "run-old")
        .await
        .expect("a query")
        .expect("the row survives");
    assert_eq!(old.status, "partial");
    assert_eq!(old.summary_json.as_deref(), Some("{\"scanned\":2}"));
    insert_ops_run(
        &db,
        &started(
            "run-cut",
            "digest-refresh",
            "digest_refresh",
            "interrupted",
            at(1_767_225_600),
        ),
    )
    .await
    .expect("interrupted is a status");
}
