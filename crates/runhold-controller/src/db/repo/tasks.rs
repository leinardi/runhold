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

//! `tasks` (`queries_tasks.go`, `queries/tasks.sql`): the Swarm tasks every manager agent lists.
//! The upsert carries the services' version guard, and keeps the first start it observed: a task
//! runs once, and a later snapshot's start is the time of a later status change.

use std::collections::HashMap;

use sqlx::{SqliteExecutor, SqlitePool};

use super::id_list;
use super::resource_tombstones::{self, Candidate};

#[cfg(test)]
mod tests;

/// One task row (`db.Task`). Times are the agent's text.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Task {
    /// The row's key.
    pub id: i64,
    /// Swarm's task ID.
    pub task_id: String,
    /// The service it belongs to.
    pub service_id: Option<String>,
    /// The node it is scheduled on.
    pub node_id: Option<String>,
    /// The reporting agent.
    pub agent_id: Option<String>,
    /// The replica slot; `None` for a global service's task.
    pub slot: Option<i64>,
    /// The image reference.
    pub image_ref: String,
    /// The image's digest.
    pub image_digest: Option<String>,
    /// The observed state.
    pub current_state: String,
    /// The desired state.
    pub desired_state: String,
    /// The task's error message.
    pub error: Option<String>,
    /// The container's exit code.
    pub exit_code: Option<i64>,
    /// The task's container.
    pub container_id: Option<String>,
    /// When the agent collected it (RFC 3339 UTC).
    pub collected_at: String,
    /// When the task was created.
    pub created_at: Option<String>,
    /// When the task started.
    pub started_at: Option<String>,
    /// When the task finished.
    pub finished_at: Option<String>,
    /// Swarm's raft object version.
    pub version: i64,
}

/// Every task, the latest collected first (`ListTasks`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_tasks(db: impl SqliteExecutor<'_>) -> Result<Vec<Task>, sqlx::Error> {
    sqlx::query_as!(
        Task,
        r#"SELECT id AS "id!", task_id, service_id, node_id, agent_id, slot, image_ref,
                  image_digest, current_state, desired_state, error, exit_code, container_id,
                  collected_at, created_at, started_at, finished_at, version
           FROM tasks
           ORDER BY collected_at DESC"#,
    )
    .fetch_all(db)
    .await
}

/// The tasks of `service_id` that run and are meant to (current and desired state `running`), by
/// task ID: what a rollout gate counts as the service's current replicas.
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_running_tasks_by_service(
    db: impl SqliteExecutor<'_>,
    service_id: &str,
) -> Result<Vec<Task>, sqlx::Error> {
    sqlx::query_as!(
        Task,
        r#"SELECT id AS "id!", task_id, service_id, node_id, agent_id, slot, image_ref,
                  image_digest, current_state, desired_state, error, exit_code, container_id,
                  collected_at, created_at, started_at, finished_at, version
           FROM tasks
           WHERE service_id = ? AND current_state = 'running' AND desired_state = 'running'
           ORDER BY task_id"#,
        service_id,
    )
    .fetch_all(db)
    .await
}

/// The latest task of each slot of one service (`ListCurrentTasksByService`): per slot the task
/// not shutting down first, then the latest collected; by slot, slotless last, then task ID.
///
/// A global service's tasks have no slot, so they are grouped by node, the unit Swarm keeps one
/// task of; a task with neither is its own group. Grouping a slotless task by its own ID made
/// every failed or shut-down task of a global service read as current, and the platform check
/// then compared an old task's digest and reported an update that was already running.
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_current_tasks_by_service(
    db: impl SqliteExecutor<'_>,
    service_id: &str,
) -> Result<Vec<Task>, sqlx::Error> {
    sqlx::query_as!(
        Task,
        r#"WITH ranked AS (
               SELECT id, task_id, service_id, node_id, agent_id, slot, image_ref, image_digest,
                      current_state, desired_state, error, exit_code, container_id, collected_at,
                      created_at, started_at, finished_at, version,
                      ROW_NUMBER() OVER (
                          PARTITION BY COALESCE(CAST(slot AS TEXT), 'n_' || node_id, 't_' || task_id) ORDER BY
                          CASE WHEN desired_state != 'shutdown' THEN 0 ELSE 1 END ASC,
                          collected_at DESC
                      ) AS rn
               FROM tasks
               WHERE service_id = ?
           )
           SELECT id AS "id!", task_id AS "task_id!", service_id, node_id, agent_id, slot,
                  image_ref AS "image_ref!", image_digest, current_state AS "current_state!",
                  desired_state AS "desired_state!", error, exit_code, container_id,
                  collected_at AS "collected_at!", created_at, started_at, finished_at,
                  version AS "version!"
           FROM ranked
           WHERE rn = 1
           ORDER BY slot ASC NULLS LAST, task_id ASC"#,
        service_id,
    )
    .fetch_all(db)
    .await
}

/// Every failed or rejected task, the latest to finish first, unfinished ones last
/// (`ListFailedTasks`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_failed_tasks(db: impl SqliteExecutor<'_>) -> Result<Vec<Task>, sqlx::Error> {
    sqlx::query_as!(
        Task,
        r#"SELECT id AS "id!", task_id, service_id, node_id, agent_id, slot, image_ref,
                  image_digest, current_state, desired_state, error, exit_code, container_id,
                  collected_at, created_at, started_at, finished_at, version
           FROM tasks
           WHERE current_state IN ('failed', 'rejected')
           ORDER BY (finished_at IS NULL) ASC, finished_at DESC, created_at DESC, id DESC"#,
    )
    .fetch_all(db)
    .await
}

/// A service's most recently transitioned tasks, at most `limit` (`ListRecentTasksByService`):
/// ordered by the task's own lifecycle walked backwards, since every task of a snapshot shares
/// one collection time.
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_recent_tasks_by_service(
    db: impl SqliteExecutor<'_>,
    service_id: &str,
    limit: i64,
) -> Result<Vec<Task>, sqlx::Error> {
    sqlx::query_as!(
        Task,
        r#"SELECT id AS "id!", task_id, service_id, node_id, agent_id, slot, image_ref,
                  image_digest, current_state, desired_state, error, exit_code, container_id,
                  collected_at, created_at, started_at, finished_at, version
           FROM tasks
           WHERE service_id = ?
           ORDER BY COALESCE(finished_at, started_at, created_at) DESC, id DESC
           LIMIT ?"#,
        service_id,
        limit,
    )
    .fetch_all(db)
    .await
}

/// The tasks scheduled on `node_id`, the latest collected first (`ListTasksByNode`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_tasks_by_node(
    db: impl SqliteExecutor<'_>,
    node_id: &str,
) -> Result<Vec<Task>, sqlx::Error> {
    sqlx::query_as!(
        Task,
        r#"SELECT id AS "id!", task_id, service_id, node_id, agent_id, slot, image_ref,
                  image_digest, current_state, desired_state, error, exit_code, container_id,
                  collected_at, created_at, started_at, finished_at, version
           FROM tasks
           WHERE node_id = ? ORDER BY collected_at DESC"#,
        node_id,
    )
    .fetch_all(db)
    .await
}

/// The tasks in `current_state`, the latest collected first (`ListTasksByState`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_tasks_by_state(
    db: impl SqliteExecutor<'_>,
    current_state: &str,
) -> Result<Vec<Task>, sqlx::Error> {
    sqlx::query_as!(
        Task,
        r#"SELECT id AS "id!", task_id, service_id, node_id, agent_id, slot, image_ref,
                  image_digest, current_state, desired_state, error, exit_code, container_id,
                  collected_at, created_at, started_at, finished_at, version
           FROM tasks
           WHERE current_state = ? ORDER BY collected_at DESC"#,
        current_state,
    )
    .fetch_all(db)
    .await
}

/// Every task Swarm still retains for `service_id`, so a replaced or failed attempt stays
/// visible: the tasks Swarm still wants first, then by slot, then the newest attempt first by the
/// latest moment its lifecycle reached (`ListServiceTaskHistory`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_service_task_history(
    db: impl SqliteExecutor<'_>,
    service_id: &str,
) -> Result<Vec<Task>, sqlx::Error> {
    sqlx::query_as!(
        Task,
        r#"SELECT id AS "id!", task_id, service_id, node_id, agent_id, slot, image_ref,
                  image_digest, current_state, desired_state, error, exit_code, container_id,
                  collected_at, created_at, started_at, finished_at, version
           FROM tasks
           WHERE service_id = ?
           ORDER BY
               CASE WHEN desired_state != 'shutdown' THEN 0 ELSE 1 END ASC,
               slot ASC NULLS LAST,
               COALESCE(finished_at, started_at, created_at) DESC,
               task_id ASC"#,
        service_id,
    )
    .fetch_all(db)
    .await
}

/// The task `task_id` (`GetTaskByID`), `None` when there is none.
///
/// # Errors
///
/// What SQLite answers.
pub async fn get_task_by_id(
    db: impl SqliteExecutor<'_>,
    task_id: &str,
) -> Result<Option<Task>, sqlx::Error> {
    sqlx::query_as!(
        Task,
        r#"SELECT id AS "id!", task_id, service_id, node_id, agent_id, slot, image_ref,
                  image_digest, current_state, desired_state, error, exit_code, container_id,
                  collected_at, created_at, started_at, finished_at, version
           FROM tasks WHERE task_id = ? LIMIT 1"#,
        task_id,
    )
    .fetch_optional(db)
    .await
}

/// One Swarm task's current and desired state (`db.TaskState`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct TaskState {
    /// Where the task is.
    pub current: String,
    /// Where Swarm wants it.
    pub desired: String,
}

/// Every task's current and desired state by task ID (`TaskStatesByID`, `ListTaskStates`),
/// without the rest of each row.
///
/// # Errors
///
/// What SQLite answers.
pub async fn task_states_by_id(
    db: impl SqliteExecutor<'_>,
) -> Result<HashMap<String, TaskState>, sqlx::Error> {
    let rows =
        sqlx::query!("SELECT tasks.task_id, tasks.current_state, tasks.desired_state FROM tasks")
            .fetch_all(db)
            .await?;
    Ok(rows
        .into_iter()
        .map(|row| {
            let state = TaskState {
                current: row.current_state,
                desired: row.desired_state,
            };
            (row.task_id, state)
        })
        .collect())
}

/// How many distinct services have a task Swarm wants running on each node, by node ID
/// (`CountServicesByNode`); a node with none is absent rather than zero. Retained shutdown and
/// replaced tasks do not count, so a service rescheduled elsewhere stops counting here.
///
/// # Errors
///
/// What SQLite answers.
pub async fn count_services_by_node(
    db: impl SqliteExecutor<'_>,
) -> Result<HashMap<String, i64>, sqlx::Error> {
    let rows = sqlx::query!(
        r#"SELECT node_id, COUNT(DISTINCT service_id) AS "service_count!: i64"
           FROM tasks
           WHERE node_id IS NOT NULL AND node_id != ''
             AND service_id IS NOT NULL
             AND desired_state = 'running'
           GROUP BY node_id"#,
    )
    .fetch_all(db)
    .await?;
    Ok(rows
        .into_iter()
        .map(|row| (row.node_id.unwrap_or_default(), row.service_count))
        .collect())
}

/// What [`upsert_task_rows`] writes (`UpsertTaskParams`). Times are the agent's text.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct UpsertTask {
    /// Swarm's task ID.
    pub task_id: String,
    /// The service it belongs to.
    pub service_id: Option<String>,
    /// The node it is scheduled on.
    pub node_id: Option<String>,
    /// The reporting agent.
    pub agent_id: Option<String>,
    /// The replica slot; `None` for a global service's task.
    pub slot: Option<i64>,
    /// The image reference.
    pub image_ref: String,
    /// The image's digest.
    pub image_digest: Option<String>,
    /// The observed state.
    pub current_state: String,
    /// The desired state.
    pub desired_state: String,
    /// The task's error message.
    pub error: Option<String>,
    /// The container's exit code.
    pub exit_code: Option<i64>,
    /// The task's container.
    pub container_id: Option<String>,
    /// When the agent collected it (RFC 3339 UTC).
    pub collected_at: String,
    /// Swarm's raft object version.
    pub version: i64,
    /// When the task was created.
    pub created_at: Option<String>,
    /// When the task started; the first one stored stands.
    pub started_at: Option<String>,
    /// When the task finished.
    pub finished_at: Option<String>,
}

/// Inserts or updates a task (`UpsertTaskRows`), returning the rows affected: 0 when the guard
/// skipped a stale write.
///
/// # Errors
///
/// What SQLite answers.
pub async fn upsert_task_rows(
    db: impl SqliteExecutor<'_>,
    task: &UpsertTask,
) -> Result<u64, sqlx::Error> {
    let done = sqlx::query!(
        "INSERT INTO tasks (
             task_id, service_id, node_id, agent_id, slot, image_ref, image_digest,
             current_state, desired_state, error, exit_code, container_id, collected_at, version,
             created_at, started_at, finished_at
         ) VALUES (
             ?, ?, ?, ?, ?, ?, ?,
             ?, ?, ?, ?, ?, ?, ?,
             ?, ?, ?
         )
         ON CONFLICT(task_id) DO UPDATE SET
             service_id    = excluded.service_id,
             node_id       = excluded.node_id,
             agent_id      = excluded.agent_id,
             slot          = excluded.slot,
             image_ref     = excluded.image_ref,
             image_digest  = excluded.image_digest,
             current_state = excluded.current_state,
             desired_state = excluded.desired_state,
             error         = excluded.error,
             exit_code     = excluded.exit_code,
             container_id  = excluded.container_id,
             collected_at  = excluded.collected_at,
             version       = excluded.version,
             created_at    = excluded.created_at,
             started_at    = COALESCE(tasks.started_at, excluded.started_at),
             finished_at   = excluded.finished_at
         WHERE (
                 (excluded.version = 0 OR tasks.version = 0)
                 AND excluded.collected_at >= tasks.collected_at
               )
            OR (
                 excluded.version > 0 AND tasks.version > 0
                 AND (
                       excluded.version > tasks.version
                    OR (excluded.version = tasks.version
                        AND excluded.collected_at >= tasks.collected_at)
                 )
               )",
        task.task_id,
        task.service_id,
        task.node_id,
        task.agent_id,
        task.slot,
        task.image_ref,
        task.image_digest,
        task.current_state,
        task.desired_state,
        task.error,
        task.exit_code,
        task.container_id,
        task.collected_at,
        task.version,
        task.created_at,
        task.started_at,
        task.finished_at,
    )
    .execute(db)
    .await?;
    Ok(done.rows_affected())
}
/// The nodes holding a service task Swarm still wants (`ListServiceTaskNodeIDs`): desired
/// running, or complete for a job's; a node a service moved away from is not listed.
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_service_task_node_ids(
    db: impl SqliteExecutor<'_>,
) -> Result<Vec<String>, sqlx::Error> {
    sqlx::query_scalar!(
        r#"SELECT DISTINCT node_id AS "node_id!" FROM tasks
           WHERE node_id IS NOT NULL AND node_id != ''
             AND service_id IS NOT NULL
             AND desired_state IN ('running', 'complete')
           ORDER BY node_id"#,
    )
    .fetch_all(db)
    .await
}

/// Removes the terminal tasks (`complete`, `failed`, `shutdown`, `rejected`, `orphaned`,
/// `remove`) that finished before `cutoff` (`DeleteStaleTasks`). A running or pending task is
/// never pruned, whatever its age. Age is when the task finished, else when it was created:
/// `collected_at` is refreshed on every snapshot, even for a long-finished task Docker still
/// returns. The cutoff is written as Go's `Format(time.RFC3339)`.
///
/// # Errors
///
/// What SQLite answers.
pub async fn delete_stale_tasks(
    db: impl SqliteExecutor<'_>,
    cutoff: jiff::Timestamp,
) -> Result<(), sqlx::Error> {
    let cutoff = crate::db::stamp::rfc3339(cutoff);
    sqlx::query!(
        "DELETE FROM tasks
         WHERE current_state IN ('complete', 'failed', 'shutdown', 'rejected', 'orphaned', 'remove')
           AND COALESCE(finished_at, created_at, collected_at) < ?",
        cutoff
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Removes and tombstones, in one transaction, the unfinished tasks (any state but `complete`,
/// `failed`, `shutdown`, `rejected`, `orphaned` and `remove`) that `keep` omits and whose
/// Swarm version is below `listed_version`, and lifts the tombstone of every task `keep` lists,
/// returning the IDs removed. Tasks are cluster-wide, so this is not scoped by agent: the caller
/// passes only a confirmed leader's complete task list and the highest Swarm version in it.
///
/// Swarm drops a task from its list once the task falls out of its history, and an upsert alone
/// never notices: a task whose last state change the controller missed (a controller or agent
/// restart in between) would stay running for good and be counted as a replica. A finished task
/// is history, kept past Swarm's own until [`delete_stale_tasks`] ages it out.
///
/// An omission alone proves nothing: another manager may already have reported a task created
/// after this list was taken, and the list may have waited behind others before it was applied.
/// Swarm's versions settle it without any clock: every object's version is the index of the one
/// cluster-wide store at its last change, and one list is read from one view of that store. A
/// list holding a task at a higher version was read after the omitted task's last change, so the
/// task would be in it unless Swarm had dropped it. A task with no version (0) is never removed.
/// The tombstone keeps a follower's delayed list from inserting it back, and a confirmed leader
/// list that still holds a task is Swarm's word that it exists, so its tombstone is lifted.
///
/// # Errors
///
/// What SQLite answers; on any error nothing is deleted.
pub async fn prune_unfinished_tasks_not_in(
    pool: &SqlitePool,
    keep: &[String],
    listed_version: i64,
) -> Result<Vec<String>, sqlx::Error> {
    let keep = id_list(keep)?;
    let mut tx = pool.begin().await?;
    resource_tombstones::lift_tombstones(&mut tx, "task", &keep).await?;
    let gone = sqlx::query_as!(
        Candidate,
        r#"SELECT task_id AS "id!", version, collected_at FROM tasks
           WHERE current_state NOT IN
                 ('complete', 'failed', 'shutdown', 'rejected', 'orphaned', 'remove')
             AND task_id NOT IN (SELECT value FROM json_each(?))
             AND version > 0 AND version < ?"#,
        keep,
        listed_version,
    )
    .fetch_all(&mut *tx)
    .await?;
    let removed: Vec<String> = gone.iter().map(|candidate| candidate.id.clone()).collect();
    if !gone.is_empty() {
        let ids = resource_tombstones::candidate_ids(&gone)?;
        sqlx::query!(
            "DELETE FROM tasks WHERE task_id IN (SELECT value FROM json_each(?))",
            ids,
        )
        .execute(&mut *tx)
        .await?;
        resource_tombstones::tombstone_all(&mut tx, "task", gone).await?;
    }
    tx.commit().await?;
    Ok(removed)
}
