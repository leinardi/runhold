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

use std::collections::HashSet;

use sqlx::SqlitePool;

use super::{UpsertTask, prune_unfinished_tasks_not_in, upsert_task_rows};
use crate::db::testing::memory;

/// The source of the queries, so the plan test explains the very SQL
/// [`list_recent_tasks_by_service`](super::list_recent_tasks_by_service) runs.
const TASKS_SOURCE: &str = include_str!("../tasks.rs");

/// The `WHERE … LIMIT ?` tail of that query, verbatim as the source spells it: the index
/// `idx_tasks_service_transition` serves the `ORDER BY` only while the query spells the index's
/// expression the same way, so an edit here or there breaks the plan test.
const RECENT_BY_SERVICE_TAIL: &str = "WHERE service_id = ?\n           ORDER BY COALESCE(finished_at, started_at, created_at) DESC, id DESC\n           LIMIT ?";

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

/// The SQL of `list_recent_tasks_by_service`, taken from its body in the source.
fn recent_by_service_sql() -> &'static str {
    let start = TASKS_SOURCE
        .find("pub async fn list_recent_tasks_by_service(")
        .expect("tasks.rs defines list_recent_tasks_by_service");
    let body = &TASKS_SOURCE[start..];
    let body = &body[..body.find("\n}\n").expect("the function ends")];
    let open = body.find("r#\"").expect("the query is a raw string") + "r#\"".len();
    let close = body[open..].find("\"#").expect("the raw string ends") + open;
    &body[open..close]
}

/// The details of SQLite's plan for that query, joined.
async fn recent_by_service_plan(db: &SqlitePool) -> String {
    // The statement is this crate's own query text, read from its source, with no input in it.
    let explain = sqlx::AssertSqlSafe(format!("EXPLAIN QUERY PLAN {}", recent_by_service_sql()));
    let rows: Vec<(i64, i64, i64, String)> = sqlx::query_as(explain)
        .bind("svc-1")
        .bind(1_i64)
        .fetch_all(db)
        .await
        .expect("explain query plan");
    rows.into_iter()
        .map(|(_, _, _, detail)| detail)
        .collect::<Vec<_>>()
        .join(" | ")
}

/// The services timeline's task lane orders by an expression, and SQLite uses an expression index
/// only when the query spells the expression as the index does. A divergence still returns the
/// right rows, after sorting the service's whole task history, so the plan is asserted, not the
/// output.
///
/// Go: `TestListRecentTasksByService_UsesTransitionIndex`
#[tokio::test]
async fn list_recent_tasks_by_service_uses_transition_index() {
    let sql = recent_by_service_sql();
    assert!(
        sql.ends_with(RECENT_BY_SERVICE_TAIL),
        "list_recent_tasks_by_service no longer ends with the tail this test explains: {sql}"
    );

    let db = memory().await;
    let plan = recent_by_service_plan(&db).await;
    assert!(
        plan.contains("idx_tasks_service_transition"),
        "plan does not use idx_tasks_service_transition: {plan}"
    );
    assert!(
        !plan.contains("TEMP B-TREE"),
        "plan still sorts in a temp b-tree, index unused for ORDER BY: {plan}"
    );
}

/// The control: without the index, the same query sorts in a temp b-tree, so the absence the test
/// above asserts is the index's doing.
#[tokio::test]
async fn list_recent_tasks_by_service_sorts_without_the_index() {
    let db = memory().await;
    sqlx::query("DROP INDEX idx_tasks_service_transition")
        .execute(&db)
        .await
        .expect("drop the index");
    let plan = recent_by_service_plan(&db).await;
    assert!(
        !plan.contains("idx_tasks_service_transition"),
        "the dropped index is still used: {plan}"
    );
    assert!(
        plan.contains("TEMP B-TREE"),
        "without the index the plan should sort in a temp b-tree: {plan}"
    );
}

async fn task_ids(db: &SqlitePool) -> Vec<String> {
    sqlx::query_scalar("SELECT task_id FROM tasks ORDER BY task_id")
        .fetch_all(db)
        .await
        .unwrap()
}

fn ids(values: &[&str]) -> HashSet<String> {
    values.iter().map(|value| (*value).to_owned()).collect()
}

async fn tombstoned_tasks(db: &SqlitePool) -> Vec<String> {
    sqlx::query_scalar(
        "SELECT resource_id FROM resource_tombstones WHERE kind = 'task' ORDER BY resource_id",
    )
    .fetch_all(db)
    .await
    .unwrap()
}

#[tokio::test]
async fn prune_unfinished_tasks_not_in_removes_only_rows_omitted_twice() {
    let db = memory().await;
    let at = "2026-01-01T00:00:00Z";
    for row in [
        write("task-listed", "running", "running", 3, at),
        write("task-missed-twice", "running", "running", 3, at),
        write("task-missed-twice-pending", "pending", "running", 3, at),
        write("task-missed-once", "running", "running", 3, at),
        write("task-finished", "shutdown", "shutdown", 3, at),
    ] {
        upsert_task_rows(&db, &row).await.unwrap();
    }

    let outcome = prune_unfinished_tasks_not_in(
        &db,
        &["task-listed".to_owned()],
        &ids(&[
            "task-missed-twice",
            "task-missed-twice-pending",
            "task-finished",
        ]),
    )
    .await
    .unwrap();

    let mut removed = outcome.removed.clone();
    removed.sort();
    assert_eq!(removed, ["task-missed-twice", "task-missed-twice-pending"]);
    assert_eq!(
        outcome.missing,
        ids(&["task-missed-once"]),
        "a first omission only marks the task"
    );
    assert_eq!(
        task_ids(&db).await,
        ["task-finished", "task-listed", "task-missed-once"],
        "finished history and a task omitted once must stay"
    );
    assert_eq!(
        tombstoned_tasks(&db).await,
        ["task-missed-twice", "task-missed-twice-pending"],
        "every removed task is tombstoned with it"
    );
}

#[tokio::test]
async fn prune_unfinished_tasks_not_in_lifts_the_tombstone_of_a_listed_task() {
    let db = memory().await;
    let at = "2026-01-01T00:00:00Z";
    upsert_task_rows(&db, &write("task-a", "running", "running", 3, at))
        .await
        .unwrap();
    prune_unfinished_tasks_not_in(&db, &[], &ids(&["task-a"]))
        .await
        .unwrap();
    assert_eq!(tombstoned_tasks(&db).await, ["task-a"], "precondition");

    prune_unfinished_tasks_not_in(&db, &["task-a".to_owned()], &HashSet::new())
        .await
        .unwrap();
    assert!(
        tombstoned_tasks(&db).await.is_empty(),
        "a confirmed leader list holding the task says it exists"
    );
}
