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

//! A digest refresh's recovery (migration 0007, maintenance.md §10.14): which runs may still be
//! resumed, the claim that starts a resumed run, the reopening of one a restart cut short, and how
//! the recovery ended. Each step is one statement or one transaction, so two contenders can never
//! both resume a run.

use jiff::Timestamp;
use sqlx::{SqliteExecutor, SqlitePool};

use crate::db::stamp::{self, StampError};

#[cfg(test)]
mod tests;

/// Never eligible, or not yet.
pub const RECOVERY_NONE: &str = "none";
/// May be resumed at the next start.
pub const RECOVERY_ELIGIBLE: &str = "eligible";
/// A resumed run was started from it.
pub const RECOVERY_CLAIMED: &str = "claimed";
/// Its resumed run finished.
pub const RECOVERY_DONE: &str = "done";
/// Its window ended before it could be resumed.
pub const RECOVERY_EXPIRED: &str = "expired";
/// Its resumed run was reopened as often as it may be.
pub const RECOVERY_EXHAUSTED: &str = "exhausted";

/// A run that may still be resumed, or whose resumed run a restart cut short.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Recoverable {
    /// The run's UUID.
    pub run_id: String,
    /// The job's name.
    pub job_name: String,
    /// What started it.
    pub trigger: String,
    /// Who started it.
    pub actor: String,
    /// When it started: its window counts from here.
    pub started_at: Timestamp,
    /// `eligible` or `claimed`.
    pub recovery: String,
    /// How many resumed runs were started or reopened from it.
    pub attempts: i64,
}

/// Why a recovery query failed.
#[derive(Debug, thiserror::Error)]
pub enum RecoveryError {
    /// The query failed.
    #[error(transparent)]
    Query(#[from] sqlx::Error),
    /// A stored stamp did not parse.
    #[error(transparent)]
    Stamp(#[from] StampError),
}

/// Every digest refresh that may still be resumed, or whose resumed run was cut short, oldest
/// first.
///
/// # Errors
///
/// [`RecoveryError`].
pub async fn list_recoverable(
    db: impl SqliteExecutor<'_>,
) -> Result<Vec<Recoverable>, RecoveryError> {
    let rows = sqlx::query!(
        r#"SELECT run_id AS "run_id!", job_name, trigger, actor, started_at, recovery,
                  attempts AS "attempts!: i64"
           FROM ops_history
           WHERE recovery IN ('eligible', 'claimed') AND resumed_from IS NULL
           ORDER BY started_at, id"#,
    )
    .fetch_all(db)
    .await?;
    rows.into_iter()
        .map(|row| {
            Ok(Recoverable {
                run_id: row.run_id,
                job_name: row.job_name,
                trigger: row.trigger,
                actor: row.actor,
                started_at: stamp::parse(&row.started_at)?,
                recovery: row.recovery,
                attempts: row.attempts,
            })
        })
        .collect()
}

/// Makes `run_id` eligible to resume, when it is a run of its own (no resumed run) that changed
/// things and left work: a target not yet decided, a gate not yet judged, or a rollout not yet
/// ended, which still holds a slot. Reports whether it became eligible.
///
/// # Errors
///
/// The update's failure.
pub async fn mark_eligible(db: impl SqliteExecutor<'_>, run_id: &str) -> Result<bool, sqlx::Error> {
    let done = sqlx::query!(
        "UPDATE ops_history SET recovery = 'eligible'
         WHERE run_id = ? AND recovery = 'none' AND resumed_from IS NULL
           AND job_type = 'digest_refresh' AND dry_run = 0
           AND EXISTS (
               SELECT 1 FROM ops_run_targets
               WHERE ops_run_targets.run_id = ops_history.run_id
                 AND (state IN ('pending', 'dispatched') OR gate_state = 'waiting'
                      OR rollout_state IN ('armed', 'waiting'))
           )",
        run_id,
    )
    .execute(db)
    .await?;
    Ok(done.rows_affected() > 0)
}

/// The runs a stopped controller left `running`.
///
/// # Errors
///
/// The query's failure.
pub async fn list_running(db: impl SqliteExecutor<'_>) -> Result<Vec<String>, sqlx::Error> {
    sqlx::query_scalar!(r#"SELECT run_id AS "run_id!" FROM ops_history WHERE status = 'running'"#)
        .fetch_all(db)
        .await
}

/// A resumed run about to start.
#[derive(Debug, Clone, Copy)]
pub struct NewResumedRun<'a> {
    /// The resumed run's UUID.
    pub run_id: &'a str,
    /// The run it continues.
    pub root: &'a str,
    /// When it starts.
    pub started_at: Timestamp,
}

/// Claims `new.root` and records its resumed run, `running`, in one transaction: only the
/// contender whose update found the root still eligible inserts a run. Reports whether this one
/// won.
///
/// # Errors
///
/// The transaction's failure; nothing is kept.
pub async fn claim(db: &SqlitePool, new: NewResumedRun<'_>) -> Result<bool, sqlx::Error> {
    let mut transaction = db.begin().await?;
    let claimed = sqlx::query!(
        "UPDATE ops_history SET recovery = 'claimed', attempts = attempts + 1
         WHERE run_id = ? AND recovery = 'eligible'",
        new.root,
    )
    .execute(&mut *transaction)
    .await?
    .rows_affected();
    if claimed == 0 {
        return Ok(false);
    }
    let started_at = stamp::rfc3339(new.started_at);
    sqlx::query!(
        "INSERT INTO ops_history (
             run_id, job_name, job_type, trigger, actor, status, dry_run, started_at, resumed_from
         )
         SELECT ?, job_name, job_type, trigger, actor, 'running', 0, ?, run_id
         FROM ops_history WHERE run_id = ?",
        new.run_id,
        started_at,
        new.root,
    )
    .execute(&mut *transaction)
    .await?;
    transaction.commit().await?;
    Ok(true)
}

/// Reopens the resumed run of the claimed `root` that a restart cut short, `running` again,
/// and counts the attempt, in one transaction. Returns its ID; `None` when it has none left to
/// reopen.
///
/// # Errors
///
/// The transaction's failure; nothing is kept.
pub async fn reopen(db: &SqlitePool, root: &str) -> Result<Option<String>, sqlx::Error> {
    let mut transaction = db.begin().await?;
    let child = sqlx::query_scalar!(
        r#"SELECT run_id AS "run_id!" FROM ops_history
           WHERE resumed_from = ? AND status IN ('interrupted', 'running')
           ORDER BY id DESC LIMIT 1"#,
        root,
    )
    .fetch_optional(&mut *transaction)
    .await?;
    let Some(child) = child else {
        return Ok(None);
    };
    let counted = sqlx::query!(
        "UPDATE ops_history SET attempts = attempts + 1
         WHERE run_id = ? AND recovery = 'claimed'",
        root,
    )
    .execute(&mut *transaction)
    .await?
    .rows_affected();
    if counted == 0 {
        return Ok(None);
    }
    sqlx::query!(
        "UPDATE ops_history SET status = 'running', ended_at = NULL WHERE run_id = ?",
        child,
    )
    .execute(&mut *transaction)
    .await?;
    transaction.commit().await?;
    Ok(Some(child))
}

/// The resumed run of `root` a restart cut short, if any.
///
/// # Errors
///
/// The query's failure.
pub async fn open_child(
    db: impl SqliteExecutor<'_>,
    root: &str,
) -> Result<Option<String>, sqlx::Error> {
    sqlx::query_scalar!(
        r#"SELECT run_id AS "run_id!" FROM ops_history
           WHERE resumed_from = ? AND status IN ('interrupted', 'running')
           ORDER BY id DESC LIMIT 1"#,
        root,
    )
    .fetch_optional(db)
    .await
}

/// Records how `root`'s recovery ended: `done`, `expired` or `exhausted`.
///
/// # Errors
///
/// The update's failure.
pub async fn finish(
    db: impl SqliteExecutor<'_>,
    root: &str,
    recovery: &str,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "UPDATE ops_history SET recovery = ? WHERE run_id = ? AND recovery IN ('eligible', 'claimed')",
        recovery,
        root,
    )
    .execute(db)
    .await?;
    Ok(())
}
