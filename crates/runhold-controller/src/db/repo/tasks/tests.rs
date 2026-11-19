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
 *
 */

//! `ListTasks` and `GetTaskByID` move with M5's handlers, so the rows are read back directly.

use sqlx::SqlitePool;

use super::{UpsertTask, upsert_task_rows};
use crate::db::testing::memory;

/// A task row as the reads the tests need see it.
#[derive(Debug, sqlx::FromRow)]
struct TaskRow {
    current_state: String,
    started_at: Option<String>,
    finished_at: Option<String>,
}

async fn task(db: &SqlitePool, task_id: &str) -> TaskRow {
    sqlx::query_as("SELECT current_state, started_at, finished_at FROM tasks WHERE task_id = ?")
        .bind(task_id)
        .fetch_one(db)
        .await
        .expect("read task")
}

fn write(task_id: &str, current: &str, desired: &str, version: i64, at: &str) -> UpsertTask {
    UpsertTask {
        task_id: task_id.to_owned(),
        image_ref: "alpine:3.19".to_owned(),
        current_state: current.to_owned(),
        desired_state: desired.to_owned(),
        version,
        collected_at: at.to_owned(),
        ..UpsertTask::default()
    }
}

/// Go: `TestUpsertAndListTasks`
#[tokio::test]
async fn upsert_and_list_tasks() {
    let db = memory().await;
    let row = UpsertTask {
        image_ref: "nginx:latest".to_owned(),
        ..write("task-001", "running", "running", 0, "2026-01-01T00:00:00Z")
    };
    upsert_task_rows(&db, &row).await.unwrap();

    let states: Vec<String> = sqlx::query_scalar("SELECT current_state FROM tasks")
        .fetch_all(&db)
        .await
        .unwrap();
    assert_eq!(states, ["running"]);
}

/// Go: `TestUpsertTaskRows_VersionOverridesSkewedClock`
#[tokio::test]
async fn upsert_task_rows_version_overrides_skewed_clock() {
    let db = memory().await;
    let finished = UpsertTask {
        finished_at: Some("2026-01-01T00:09:00Z".to_owned()),
        ..write(
            "task-skew",
            "complete",
            "shutdown",
            3,
            "2026-01-01T00:10:00Z",
        )
    };
    upsert_task_rows(&db, &finished).await.unwrap();

    // A delayed manager's older observation, collected later, must not resurrect the task.
    let stale = write("task-skew", "running", "running", 2, "2026-01-01T00:15:00Z");
    assert_eq!(upsert_task_rows(&db, &stale).await.unwrap(), 0);

    let stored = task(&db, "task-skew").await;
    assert_eq!(stored.current_state, "complete");
    assert_eq!(stored.finished_at.as_deref(), Some("2026-01-01T00:09:00Z"));
}

/// Go: `TestUpsertTask_FirstObservedStartStands`
#[tokio::test]
async fn upsert_task_first_observed_start_stands() {
    const FIRST_START: &str = "2026-01-01T00:01:00Z";
    let db = memory().await;
    let writes = [
        UpsertTask {
            started_at: Some(FIRST_START.to_owned()),
            ..write(
                "task-start",
                "running",
                "running",
                1,
                "2026-01-01T00:02:00Z",
            )
        },
        UpsertTask {
            started_at: Some("2026-01-01T00:04:00Z".to_owned()),
            ..write(
                "task-start",
                "running",
                "running",
                2,
                "2026-01-01T00:05:00Z",
            )
        },
        write(
            "task-start",
            "shutdown",
            "shutdown",
            3,
            "2026-01-01T00:09:00Z",
        ),
    ];
    for (index, row) in writes.iter().enumerate() {
        upsert_task_rows(&db, row).await.unwrap();
        assert_eq!(
            task(&db, "task-start").await.started_at.as_deref(),
            Some(FIRST_START),
            "after write {index}"
        );
    }
}
