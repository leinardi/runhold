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

//! `ops_run_targets` (migration 0007): a digest refresh's workset, the Swarm services it
//! resolved, in the order it refreshes them, with what it planned for each and how far it got
//! (maintenance.md §10.14). Rows are keyed by the root run, so a resumed run's progress lands on
//! the rows of the run it continues. Progress moves with the action's lease, release and
//! settlement, in their own transactions, so it never disagrees with the intent.

use sqlx::SqliteExecutor;

#[cfg(test)]
mod tests;

/// Not yet dispatched: resumable.
pub const STATE_PENDING: &str = "pending";
/// Leased and sent, or about to be: its intent decides it.
pub const STATE_DISPATCHED: &str = "dispatched";
/// Its action settled; `result` holds the audit result.
pub const STATE_DONE: &str = "done";
/// Decided without a dispatch (up to date, refused by policy, blocked); `result` holds its line.
pub const STATE_SKIPPED: &str = "skipped";

/// No gate: not an agent service, or its baseline was never recorded.
pub const GATE_NONE: &str = "none";
/// The agent service's refresh was leased; its gate has not been judged.
pub const GATE_WAITING: &str = "waiting";
/// The gate passed: the controller's refresh may follow.
pub const GATE_PASSED: &str = "passed";
/// The gate failed: the controller's refresh is blocked.
pub const GATE_FAILED: &str = "failed";

/// No rollout tracked: not a tracked target, or its dispatch landed nothing to wait for.
pub const ROLLOUT_NONE: &str = "none";
/// Leased for a tracked refresh; its settlement has not run.
pub const ROLLOUT_ARMED: &str = "armed";
/// The refresh may have landed: its rollout is waited on.
pub const ROLLOUT_WAITING: &str = "waiting";
/// The rollout's verdict is recorded; it is never waited on again.
pub const ROLLOUT_DONE: &str = "done";

/// What a tracked refresh is armed with at its lease: the image the spec declared and the one the
/// refresh asks for, so a rollout can be attributed even when the agent's answer is lost.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RolloutArm {
    /// The spec's image when the refresh was leased.
    pub old_image: String,
    /// The image the refresh writes.
    pub new_image: String,
}

/// How a settlement moves an armed target's rollout. Only an armed row moves: a verdict the
/// runner already recorded is never reopened.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum RolloutSettled {
    /// Nothing to wait for: the refresh landed nothing, or its spec rolls nothing out.
    None,
    /// The refresh may have landed: its rollout is waited on.
    Waiting {
        /// The version the agent wrote at, when it said.
        floor: Option<i64>,
        /// The image the agent replaced, when it said; else the armed one stands.
        old_image: Option<String>,
        /// The image the agent wrote, when it said; else the armed one stands.
        new_image: Option<String>,
        /// The dispatch's own result and detail when its answer was ambiguous; `None` when the
        /// refresh applied.
        ambiguous: Option<(String, String)>,
    },
}

/// One target as the run resolved it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct NewTarget<'a> {
    /// Its place in the run's order.
    pub ordinal: i64,
    /// What kind of object, as its intent names it.
    pub target_type: &'a str,
    /// Which one.
    pub target_id: &'a str,
    /// Its name.
    pub target_name: &'a str,
    /// Its spec reference, normalized without a digest.
    pub planned_ref: &'a str,
    /// The digest its spec pinned when the run resolved it; empty when none.
    pub planned_old_digest: &'a str,
}

/// One stored target.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Target {
    /// Its place in the run's order.
    pub ordinal: i64,
    /// What kind of object.
    pub target_type: String,
    /// Which one.
    pub target_id: String,
    /// Its name.
    pub target_name: String,
    /// Its spec reference, normalized without a digest.
    pub planned_ref: String,
    /// The digest its spec pinned when the run resolved it.
    pub planned_old_digest: String,
    /// The digest its dispatch asked for, once it was leased.
    pub planned_new_digest: Option<String>,
    /// `pending`, `dispatched`, `done` or `skipped`.
    pub state: String,
    /// The audit result of a settled action, or the line of a skip.
    pub result: Option<String>,
    /// The operation that holds or held its lease.
    pub operation_id: Option<String>,
    /// An agent service's gate baseline, JSON.
    pub gate_baseline: Option<String>,
    /// `none`, `waiting`, `passed` or `failed`.
    pub gate_state: String,
    /// `none`, `armed`, `waiting` or `done`.
    pub rollout_state: String,
    /// The version the agent wrote at.
    pub rollout_floor: Option<i64>,
    /// The image the refresh replaced.
    pub rollout_old_image: Option<String>,
    /// The image the refresh wrote.
    pub rollout_new_image: Option<String>,
    /// Another update was seen during the rollout.
    pub rollout_foreign: bool,
    /// The dispatch's own result when its answer was ambiguous.
    pub rollout_dispatch_result: Option<String>,
    /// The dispatch's own detail when its answer was ambiguous.
    pub rollout_dispatch_detail: Option<String>,
    /// The line the rollout's verdict gave.
    pub rollout_result: Option<String>,
    /// Its detail.
    pub rollout_detail: Option<String>,
    /// The run that recorded the verdict.
    pub rollout_run_id: Option<String>,
}

/// Records a run's workset, all of it or none, before anything is dispatched.
///
/// # Errors
///
/// The insert's failure; nothing is kept.
pub async fn insert_workset(
    db: &sqlx::SqlitePool,
    run_id: &str,
    targets: &[NewTarget<'_>],
) -> Result<(), sqlx::Error> {
    let mut transaction = db.begin().await?;
    for target in targets {
        sqlx::query!(
            "INSERT INTO ops_run_targets (
                 run_id, ordinal, target_type, target_id, target_name, planned_ref,
                 planned_old_digest
             ) VALUES (?, ?, ?, ?, ?, ?, ?)",
            run_id,
            target.ordinal,
            target.target_type,
            target.target_id,
            target.target_name,
            target.planned_ref,
            target.planned_old_digest,
        )
        .execute(&mut *transaction)
        .await?;
    }
    transaction.commit().await
}

/// A run's workset, in its order.
///
/// # Errors
///
/// The query's failure.
pub async fn list_workset(
    db: impl SqliteExecutor<'_>,
    run_id: &str,
) -> Result<Vec<Target>, sqlx::Error> {
    sqlx::query_as!(
        Target,
        r#"SELECT ordinal AS "ordinal!", target_type AS "target_type!",
                  target_id AS "target_id!", target_name AS "target_name!",
                  planned_ref AS "planned_ref!", planned_old_digest AS "planned_old_digest!",
                  planned_new_digest, state AS "state!", result, operation_id, gate_baseline,
                  gate_state AS "gate_state!", rollout_state AS "rollout_state!",
                  rollout_floor, rollout_old_image, rollout_new_image,
                  rollout_foreign AS "rollout_foreign!: bool", rollout_dispatch_result,
                  rollout_dispatch_detail, rollout_result, rollout_detail, rollout_run_id
           FROM ops_run_targets
           WHERE run_id = ?
           ORDER BY ordinal"#,
        run_id,
    )
    .fetch_all(db)
    .await
}

/// The workset row of `run_id`'s target, by the run's root as [`set_rollout_done`] keys it, so a
/// resumed run reads what its root's settlement stored since the run began.
///
/// # Errors
///
/// The query's failure.
pub async fn get_target(
    db: impl SqliteExecutor<'_>,
    run_id: &str,
    target_type: &str,
    target_id: &str,
) -> Result<Option<Target>, sqlx::Error> {
    sqlx::query_as!(
        Target,
        r#"SELECT ordinal AS "ordinal!", target_type AS "target_type!",
                  target_id AS "target_id!", target_name AS "target_name!",
                  planned_ref AS "planned_ref!", planned_old_digest AS "planned_old_digest!",
                  planned_new_digest, state AS "state!", result, operation_id, gate_baseline,
                  gate_state AS "gate_state!", rollout_state AS "rollout_state!",
                  rollout_floor, rollout_old_image, rollout_new_image,
                  rollout_foreign AS "rollout_foreign!: bool", rollout_dispatch_result,
                  rollout_dispatch_detail, rollout_result, rollout_detail, rollout_run_id
           FROM ops_run_targets
           WHERE run_id = (SELECT COALESCE(resumed_from, run_id) FROM ops_history WHERE run_id = ?)
             AND target_type = ? AND target_id = ?"#,
        run_id,
        target_type,
        target_id,
    )
    .fetch_optional(db)
    .await
}

/// Marks the pending target an intent of `run_id` leases as dispatched, under its operation and
/// the digest it asks for, with an agent service's recorded gate now waiting and a tracked
/// refresh's rollout armed. Runs in the lease's transaction. Matches nothing for an intent outside
/// a run with a workset.
///
/// # Errors
///
/// The update's failure.
pub async fn mark_dispatched(
    db: impl SqliteExecutor<'_>,
    run_id: &str,
    target_type: &str,
    target_id: &str,
    operation_id: &str,
    planned_new_digest: Option<&str>,
    rollout: Option<&RolloutArm>,
) -> Result<u64, sqlx::Error> {
    let armed = rollout.map(|_| ROLLOUT_ARMED);
    let old_image = rollout.map(|arm| arm.old_image.as_str());
    let new_image = rollout.map(|arm| arm.new_image.as_str());
    let done = sqlx::query!(
        "UPDATE ops_run_targets
         SET state = 'dispatched', operation_id = ?,
             planned_new_digest = COALESCE(?, planned_new_digest),
             gate_state = CASE WHEN gate_baseline IS NULL THEN gate_state ELSE 'waiting' END,
             rollout_state = COALESCE(?, rollout_state),
             rollout_old_image = COALESCE(?, rollout_old_image),
             rollout_new_image = COALESCE(?, rollout_new_image)
         WHERE run_id = (SELECT COALESCE(resumed_from, run_id) FROM ops_history WHERE run_id = ?)
           AND target_type = ? AND target_id = ? AND state = 'pending'",
        operation_id,
        planned_new_digest,
        armed,
        old_image,
        new_image,
        run_id,
        target_type,
        target_id,
    )
    .execute(db)
    .await?;
    Ok(done.rows_affected())
}

/// Marks the target `operation_id` dispatched as done with its audit result, and moves an armed
/// rollout as `rollout` says. Runs in the settlement's transaction.
///
/// # Errors
///
/// The update's failure.
pub async fn mark_settled(
    db: impl SqliteExecutor<'_>,
    operation_id: &str,
    result: &str,
    rollout: &RolloutSettled,
) -> Result<u64, sqlx::Error> {
    let (state, floor, old_image, new_image, ambiguous) = match rollout {
        RolloutSettled::None => (ROLLOUT_NONE, None, None, None, None),
        RolloutSettled::Waiting {
            floor,
            old_image,
            new_image,
            ambiguous,
        } => (
            ROLLOUT_WAITING,
            *floor,
            old_image.as_deref(),
            new_image.as_deref(),
            ambiguous.as_ref(),
        ),
    };
    let dispatch_result = ambiguous.map(|(result, _)| result.as_str());
    let dispatch_detail = ambiguous.map(|(_, detail)| detail.as_str());
    let done = sqlx::query!(
        "UPDATE ops_run_targets
         SET state = 'done', result = ?,
             rollout_floor = CASE WHEN rollout_state = 'armed' THEN ? ELSE rollout_floor END,
             rollout_old_image = CASE WHEN rollout_state = 'armed'
                 THEN COALESCE(?, rollout_old_image) ELSE rollout_old_image END,
             rollout_new_image = CASE WHEN rollout_state = 'armed'
                 THEN COALESCE(?, rollout_new_image) ELSE rollout_new_image END,
             rollout_dispatch_result = CASE WHEN rollout_state = 'armed'
                 THEN ? ELSE rollout_dispatch_result END,
             rollout_dispatch_detail = CASE WHEN rollout_state = 'armed'
                 THEN ? ELSE rollout_dispatch_detail END,
             rollout_state = CASE WHEN rollout_state = 'armed' THEN ? ELSE rollout_state END
         WHERE operation_id = ? AND state = 'dispatched'",
        result,
        floor,
        old_image,
        new_image,
        dispatch_result,
        dispatch_detail,
        state,
        operation_id,
    )
    .execute(db)
    .await?;
    Ok(done.rows_affected())
}

/// Returns the target `operation_id` leased but never sent to pending, its gate unrecorded
/// again and its rollout tracking cleared: a lease never sent leaves no wait behind. Runs in the
/// release's transaction.
///
/// # Errors
///
/// The update's failure.
pub async fn mark_released(
    db: impl SqliteExecutor<'_>,
    operation_id: &str,
) -> Result<u64, sqlx::Error> {
    let done = sqlx::query!(
        "UPDATE ops_run_targets
         SET state = 'pending', operation_id = NULL, planned_new_digest = NULL,
             gate_state = CASE WHEN gate_state = 'waiting' THEN 'none' ELSE gate_state END,
             rollout_state = 'none', rollout_floor = NULL, rollout_old_image = NULL,
             rollout_new_image = NULL, rollout_foreign = 0, rollout_dispatch_result = NULL,
             rollout_dispatch_detail = NULL
         WHERE operation_id = ? AND state = 'dispatched'",
        operation_id,
    )
    .execute(db)
    .await?;
    Ok(done.rows_affected())
}

/// Records the line of a target the run of `run_id` decided without dispatching it. A target
/// already dispatched keeps the progress its action gives it.
///
/// # Errors
///
/// The update's failure.
pub async fn mark_skipped(
    db: impl SqliteExecutor<'_>,
    run_id: &str,
    target_type: &str,
    target_id: &str,
    result: &str,
) -> Result<u64, sqlx::Error> {
    let done = sqlx::query!(
        "UPDATE ops_run_targets SET state = 'skipped', result = ?
         WHERE run_id = (SELECT COALESCE(resumed_from, run_id) FROM ops_history WHERE run_id = ?)
           AND target_type = ? AND target_id = ? AND state = 'pending'",
        result,
        run_id,
        target_type,
        target_id,
    )
    .execute(db)
    .await?;
    Ok(done.rows_affected())
}

/// Records an agent service's gate baseline, just before its refresh is leased.
///
/// # Errors
///
/// The update's failure.
pub async fn set_gate_baseline(
    db: impl SqliteExecutor<'_>,
    run_id: &str,
    target_id: &str,
    baseline: &str,
) -> Result<u64, sqlx::Error> {
    let done = sqlx::query!(
        "UPDATE ops_run_targets SET gate_baseline = ?
         WHERE run_id = (SELECT COALESCE(resumed_from, run_id) FROM ops_history WHERE run_id = ?)
           AND target_type = 'service' AND target_id = ?",
        baseline,
        run_id,
        target_id,
    )
    .execute(db)
    .await?;
    Ok(done.rows_affected())
}

/// Records how an agent service's gate was judged.
///
/// # Errors
///
/// The update's failure.
pub async fn set_gate_state(
    db: impl SqliteExecutor<'_>,
    run_id: &str,
    target_id: &str,
    state: &str,
) -> Result<u64, sqlx::Error> {
    let done = sqlx::query!(
        "UPDATE ops_run_targets SET gate_state = ?
         WHERE run_id = (SELECT COALESCE(resumed_from, run_id) FROM ops_history WHERE run_id = ?)
           AND target_type = 'service' AND target_id = ?",
        state,
        run_id,
        target_id,
    )
    .execute(db)
    .await?;
    Ok(done.rows_affected())
}

/// Records that another update was seen during a tracked rollout, so its terminal state is not
/// attributed to the refresh. Keyed like the gate, by the run's root and the target, so the runner
/// needs no operation ID; only a rollout still armed or waiting moves.
///
/// # Errors
///
/// The update's failure.
pub async fn set_rollout_foreign(
    db: impl SqliteExecutor<'_>,
    run_id: &str,
    target_type: &str,
    target_id: &str,
) -> Result<u64, sqlx::Error> {
    let done = sqlx::query!(
        "UPDATE ops_run_targets SET rollout_foreign = 1
         WHERE run_id = (SELECT COALESCE(resumed_from, run_id) FROM ops_history WHERE run_id = ?)
           AND target_type = ? AND target_id = ?
           AND rollout_state IN ('armed', 'waiting')",
        run_id,
        target_type,
        target_id,
    )
    .execute(db)
    .await?;
    Ok(done.rows_affected())
}

/// Records a tracked rollout's verdict as the line `run_id` gave it, in one update, so it is never
/// waited on again. Keyed and guarded as [`set_rollout_foreign`]: a verdict recorded before the
/// dispatcher's settlement still counts, since the settlement only moves an armed row. With
/// `expect`, only a row still in that state moves: a line composed from the row as it was read is
/// not stored over a settlement that moved it since.
///
/// # Errors
///
/// The update's failure.
pub async fn set_rollout_done(
    db: impl SqliteExecutor<'_>,
    run_id: &str,
    target_type: &str,
    target_id: &str,
    expect: Option<&str>,
    result: &str,
    detail: &str,
) -> Result<u64, sqlx::Error> {
    let done = sqlx::query!(
        "UPDATE ops_run_targets
         SET rollout_state = 'done', rollout_result = ?, rollout_detail = ?, rollout_run_id = ?
         WHERE run_id = (SELECT COALESCE(resumed_from, run_id) FROM ops_history WHERE run_id = ?)
           AND target_type = ? AND target_id = ?
           AND rollout_state IN ('armed', 'waiting')
           AND (? IS NULL OR rollout_state = ?)",
        result,
        detail,
        run_id,
        run_id,
        target_type,
        target_id,
        expect,
        expect,
    )
    .execute(db)
    .await?;
    Ok(done.rows_affected())
}
