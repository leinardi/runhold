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

//! `ops_history` (`queries_ops_history.go`, `queries/ops_history.sql`): one row per maintenance
//! job run, the run reports the jobs routes serve. Stamps are Go's `RFC3339`, whole seconds.

use jiff::Timestamp;
use sqlx::SqliteExecutor;

use crate::db::stamp::{self, StampError};

#[cfg(test)]
mod tests;

/// One run (`db.OpsHistory`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct OpsRun {
    /// The row's key.
    pub id: i64,
    /// The run's UUID.
    pub run_id: String,
    /// The job's name.
    pub job_name: String,
    /// `digest_refresh`, `prune` or `scan`.
    pub job_type: String,
    /// `manual`, `schedule` or `api_token`.
    pub trigger: String,
    /// Who started it.
    pub actor: String,
    /// `running`, `completed`, `failed`, `partial`, `skipped` or `interrupted`.
    pub status: String,
    /// Whether it changed nothing on purpose.
    pub dry_run: bool,
    /// When it started.
    pub started_at: Timestamp,
    /// When it ended, once it has.
    pub ended_at: Option<Timestamp>,
    /// The summary, JSON.
    pub summary_json: Option<String>,
    /// The per-target lines, JSON.
    pub detail_json: Option<String>,
    /// A resumed run's root: the run whose workset it continues.
    pub resumed_from: Option<String>,
}

/// A run started (`InsertOpsRunParams`).
#[derive(Debug, Clone, Copy)]
pub struct NewOpsRun<'a> {
    /// The run's UUID.
    pub run_id: &'a str,
    /// The job's name.
    pub job_name: &'a str,
    /// Its type.
    pub job_type: &'a str,
    /// What started it.
    pub trigger: &'a str,
    /// Who.
    pub actor: &'a str,
    /// Its first status.
    pub status: &'a str,
    /// Whether it is a dry run.
    pub dry_run: bool,
    /// When it started.
    pub started_at: Timestamp,
}

/// A run finished (`FinishOpsRunParams`); an empty JSON text is stored as `NULL`.
#[derive(Debug, Clone, Copy)]
pub struct FinishedOpsRun<'a> {
    /// The run's UUID.
    pub run_id: &'a str,
    /// Its terminal status.
    pub status: &'a str,
    /// When it ended.
    pub ended_at: Timestamp,
    /// The summary.
    pub summary_json: &'a str,
    /// The lines.
    pub detail_json: &'a str,
}

/// The filters of the runs list and its count (`OpsHistoryFilterParams`); an empty filter is
/// none, as Go's `toNullString` reads it.
#[derive(Debug, Clone, Copy, Default)]
pub struct OpsRunFilter<'a> {
    /// The job's name.
    pub job_name: &'a str,
    /// The job's type.
    pub job_type: &'a str,
    /// The status.
    pub status: &'a str,
    /// Runs started at or after.
    pub since: Option<Timestamp>,
    /// The page size.
    pub limit: i64,
    /// The page start.
    pub offset: i64,
}

/// Why a run could not be read.
#[derive(Debug, thiserror::Error)]
pub enum OpsRunError {
    /// What SQLite answered.
    #[error(transparent)]
    Db(#[from] sqlx::Error),
    /// A stored stamp does not read (`parse started_at %q`, `parse ended_at %q`).
    #[error("parse {column} {}: {source}", runhold_protocol::go_text::quote(&.source.0))]
    Stamp {
        /// The column.
        column: &'static str,
        /// The stamp.
        source: StampError,
    },
}

fn present(text: &str) -> Option<&str> {
    (!text.is_empty()).then_some(text)
}

/// A row as SQLite holds it, its stamps still text.
struct Row {
    id: i64,
    run_id: String,
    job_name: String,
    job_type: String,
    trigger: String,
    actor: String,
    status: String,
    dry_run: i64,
    started_at: String,
    ended_at: Option<String>,
    summary_json: Option<String>,
    detail_json: Option<String>,
    resumed_from: Option<String>,
}

impl TryFrom<Row> for OpsRun {
    type Error = OpsRunError;

    /// `opsHistoryFromRow`.
    fn try_from(row: Row) -> Result<Self, Self::Error> {
        let started_at = stamp::parse(&row.started_at).map_err(|source| OpsRunError::Stamp {
            column: "started_at",
            source,
        })?;
        let ended_at = row
            .ended_at
            .as_deref()
            .map(stamp::parse)
            .transpose()
            .map_err(|source| OpsRunError::Stamp {
                column: "ended_at",
                source,
            })?;
        Ok(Self {
            id: row.id,
            run_id: row.run_id,
            job_name: row.job_name,
            job_type: row.job_type,
            trigger: row.trigger,
            actor: row.actor,
            status: row.status,
            dry_run: row.dry_run != 0,
            started_at,
            ended_at,
            summary_json: row.summary_json,
            detail_json: row.detail_json,
            resumed_from: row.resumed_from,
        })
    }
}

fn rows(rows: Vec<Row>) -> Result<Vec<OpsRun>, OpsRunError> {
    rows.into_iter().map(OpsRun::try_from).collect()
}

/// Records a run's start (`InsertOpsRun`).
///
/// # Errors
///
/// What SQLite answers: the job type, trigger and status are `CHECK`ed, the run ID unique.
pub async fn insert_ops_run(
    db: impl SqliteExecutor<'_>,
    run: &NewOpsRun<'_>,
) -> Result<(), sqlx::Error> {
    let started_at = stamp::rfc3339(run.started_at);
    let dry_run = i64::from(run.dry_run);
    sqlx::query!(
        r#"INSERT INTO ops_history (
               run_id, job_name, job_type, trigger, actor, status, dry_run, started_at
           ) VALUES (?, ?, ?, ?, ?, ?, ?, ?)"#,
        run.run_id,
        run.job_name,
        run.job_type,
        run.trigger,
        run.actor,
        run.status,
        dry_run,
        started_at,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Records a run's end (`FinishOpsRun`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn finish_ops_run(
    db: impl SqliteExecutor<'_>,
    run: &FinishedOpsRun<'_>,
) -> Result<(), sqlx::Error> {
    let ended_at = stamp::rfc3339(run.ended_at);
    let summary = present(run.summary_json);
    let detail = present(run.detail_json);
    sqlx::query!(
        r#"UPDATE ops_history
           SET status = ?, ended_at = ?, summary_json = ?, detail_json = ?
           WHERE run_id = ?"#,
        run.status,
        ended_at,
        summary,
        detail,
        run.run_id,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// One run by its ID (`GetOpsRunByRunID`); `None` when there is none.
///
/// # Errors
///
/// [`OpsRunError`].
pub async fn get_ops_run_by_run_id(
    db: impl SqliteExecutor<'_>,
    run_id: &str,
) -> Result<Option<OpsRun>, OpsRunError> {
    let row = sqlx::query_as!(
        Row,
        r#"SELECT id AS "id!", run_id, job_name, job_type, trigger, actor, status, dry_run,
                  started_at, ended_at, summary_json, detail_json, resumed_from
           FROM ops_history
           WHERE run_id = ?
           LIMIT 1"#,
        run_id,
    )
    .fetch_optional(db)
    .await?;
    row.map(OpsRun::try_from).transpose()
}

/// The runs `filter` admits, the most recent first (`ListOpsRuns`).
///
/// # Errors
///
/// [`OpsRunError`].
pub async fn list_ops_runs(
    db: impl SqliteExecutor<'_>,
    filter: &OpsRunFilter<'_>,
) -> Result<Vec<OpsRun>, OpsRunError> {
    let job_name = present(filter.job_name);
    let job_type = present(filter.job_type);
    let status = present(filter.status);
    let since = filter.since.map(stamp::rfc3339);
    let found = sqlx::query_as!(
        Row,
        r#"SELECT id AS "id!", run_id, job_name, job_type, trigger, actor, status, dry_run,
                  started_at, ended_at, summary_json, detail_json, resumed_from
           FROM ops_history
           WHERE (?1 IS NULL OR job_name = ?1)
             AND (?2 IS NULL OR job_type = ?2)
             AND (?3 IS NULL OR status = ?3)
             AND (?4 IS NULL OR started_at >= ?4)
           ORDER BY started_at DESC
           LIMIT ?5 OFFSET ?6"#,
        job_name,
        job_type,
        status,
        since,
        filter.limit,
        filter.offset,
    )
    .fetch_all(db)
    .await?;
    rows(found)
}

/// How many runs `filter` admits, its page ignored (`CountOpsRuns`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn count_ops_runs(
    db: impl SqliteExecutor<'_>,
    filter: &OpsRunFilter<'_>,
) -> Result<i64, sqlx::Error> {
    let job_name = present(filter.job_name);
    let job_type = present(filter.job_type);
    let status = present(filter.status);
    let since = filter.since.map(stamp::rfc3339);
    sqlx::query_scalar!(
        r#"SELECT COUNT(*) AS "count!: i64" FROM ops_history
           WHERE (?1 IS NULL OR job_name = ?1)
             AND (?2 IS NULL OR job_type = ?2)
             AND (?3 IS NULL OR status = ?3)
             AND (?4 IS NULL OR started_at >= ?4)"#,
        job_name,
        job_type,
        status,
        since,
    )
    .fetch_one(db)
    .await
}

/// The latest run of every job that has run (`LatestOpsRunPerJob`).
///
/// # Errors
///
/// [`OpsRunError`].
pub async fn latest_ops_run_per_job(
    db: impl SqliteExecutor<'_>,
) -> Result<Vec<OpsRun>, OpsRunError> {
    let found = sqlx::query_as!(
        Row,
        r#"SELECT id AS "id!", run_id, job_name, job_type, trigger, actor, status, dry_run,
                  started_at, ended_at, summary_json, detail_json, resumed_from
           FROM ops_history o
           WHERE o.id = (SELECT MAX(id) FROM ops_history WHERE job_name = o.job_name)"#,
    )
    .fetch_all(db)
    .await?;
    rows(found)
}

/// The most recent run of `job_type`, whatever its outcome (`LatestOpsRunByJobType`); `None`
/// when none has run.
///
/// # Errors
///
/// [`OpsRunError`].
pub async fn latest_ops_run_by_job_type(
    db: impl SqliteExecutor<'_>,
    job_type: &str,
) -> Result<Option<OpsRun>, OpsRunError> {
    let row = sqlx::query_as!(
        Row,
        r#"SELECT id AS "id!", run_id, job_name, job_type, trigger, actor, status, dry_run,
                  started_at, ended_at, summary_json, detail_json, resumed_from
           FROM ops_history
           WHERE job_type = ?
           ORDER BY id DESC
           LIMIT 1"#,
        job_type,
    )
    .fetch_optional(db)
    .await?;
    row.map(OpsRun::try_from).transpose()
}

/// Fails every run a previous process left `running` (`MarkOrphanedOpsRuns`), except a
/// resumed run, which reads `interrupted` so the next start reopens it (maintenance.md §10.14).
///
/// # Errors
///
/// What SQLite answers.
pub async fn mark_orphaned_ops_runs(
    db: impl SqliteExecutor<'_>,
    ended_at: Timestamp,
) -> Result<(), sqlx::Error> {
    let ended_at = stamp::rfc3339(ended_at);
    sqlx::query!(
        "UPDATE ops_history
         SET status = CASE WHEN resumed_from IS NULL THEN 'failed' ELSE 'interrupted' END,
             ended_at = ?
         WHERE status = 'running'",
        ended_at,
    )
    .execute(db)
    .await?;
    Ok(())
}
