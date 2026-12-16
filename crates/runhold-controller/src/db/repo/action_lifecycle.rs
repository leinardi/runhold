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

//! The action lifecycle (`internal/db/queries/action_lifecycle.sql`,
//! `internal/db/queries_action_lifecycle.go`): the intent that leases a target before an action
//! is dispatched, the quarantine an unresolved outcome leaves, and the claim-append-delete
//! transaction that settles both, and the quarantine list and the acknowledgement's delete.

use jiff::Timestamp;
use serde::{Deserialize, Serialize};
use sqlx::{SqliteExecutor, SqlitePool};

use super::audit_events::{self, NewAuditEvent};
use super::ops_workset;
use crate::db::stamp::{self, StampError};

#[cfg(test)]
mod tests;

/// An action about to be dispatched (`db.ActionIntent`): its row is the target's dispatch lease.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ActionIntent {
    /// The operation's UUID, which its audit row will carry.
    pub operation_id: String,
    /// `manual`, `schedule` or `api_token`.
    pub trigger: String,
    /// Who asked.
    pub actor: String,
    /// What kind of object.
    pub target_type: String,
    /// Which one.
    pub target_id: String,
    /// Its name.
    pub target_name: Option<String>,
    /// Its node.
    pub node_id: Option<String>,
    /// The action.
    pub action: String,
    /// The before-state.
    pub prev_state: Option<String>,
    /// The maintenance run.
    pub run_id: Option<String>,
    /// When it started; stored to the second.
    pub started_at: Timestamp,
    /// What a Swarm digest refresh asked for; `None` for every other action and for an intent
    /// written before the column.
    pub params: Option<IntentParams>,
}

/// What a Swarm digest refresh asked for, kept with its lease (migration 0005), so a restart
/// that loses the agent's answer can confirm the refresh from the service's observed spec. An
/// allowlist: a digest and a reference, never a secret.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct IntentParams {
    /// The digest the refresh re-pins.
    pub digest: String,
    /// The service's spec reference at dispatch, normalized without its digest
    /// ([`runhold_protocol::image::base_ref_of`]).
    pub expected_ref: String,
}

impl IntentParams {
    /// The stored column.
    #[must_use]
    pub fn to_column(&self) -> String {
        serde_json::json!({
            "digest": self.digest,
            "expected_ref": self.expected_ref,
        })
        .to_string()
    }

    /// A stored column read back. One that does not parse reads as absent, which settles the
    /// intent as an intent without parameters would be: quarantined, the safe side.
    #[must_use]
    pub fn from_column(column: Option<&str>) -> Option<Self> {
        let text = column?;
        match serde_json::from_str::<Self>(text) {
            Ok(params) if !params.digest.is_empty() && !params.expected_ref.is_empty() => {
                Some(params)
            }
            Ok(_) => None,
            Err(error) => {
                tracing::warn!(err = %error, "action intent params do not parse; read as absent");
                None
            }
        }
    }
}

/// A target blocked from dispatch until an operator acknowledges it (`db.ActionQuarantine`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ActionQuarantine {
    /// What kind of object.
    pub target_type: String,
    /// Which one.
    pub target_id: String,
    /// The operation whose outcome was never resolved.
    pub operation_id: String,
    /// `indeterminate_outcome` or `orphaned_intent`.
    pub reason: String,
    /// When the block was recorded.
    pub created_at: Timestamp,
}

/// Why [`acquire_action_intent`] took no lease.
#[derive(Debug, thiserror::Error)]
pub enum AcquireError {
    /// Another operation already holds the target's lease (`ErrTargetBusy`).
    #[error("target already has an action in flight")]
    Busy,
    /// The target is quarantined (`ErrTargetQuarantined`).
    #[error("target is quarantined pending acknowledgement")]
    Quarantined,
    /// The insert failed otherwise.
    #[error("acquire action intent for {target_type}/{target_id}: {source}")]
    Query {
        /// The target's kind.
        target_type: String,
        /// The target.
        target_id: String,
        /// The failure.
        #[source]
        source: sqlx::Error,
    },
}

/// Why a lifecycle row could not be read.
#[derive(Debug, thiserror::Error)]
pub enum LifecycleError {
    /// The query failed.
    #[error(transparent)]
    Query(#[from] sqlx::Error),
    /// A stored stamp did not parse.
    #[error(transparent)]
    Stamp(#[from] StampError),
}

/// Why [`settle_action`] recorded nothing.
#[derive(Debug, thiserror::Error)]
pub enum SettleError {
    /// The transaction could not start.
    #[error("begin settle transaction: {0}")]
    Begin(#[source] sqlx::Error),
    /// The intent could not be claimed.
    #[error("claim action intent {operation_id:?}: {source}")]
    Claim {
        /// The operation.
        operation_id: String,
        /// The failure.
        #[source]
        source: sqlx::Error,
    },
    /// The audit row could not be appended.
    #[error("append audit event {operation_id:?}: insert audit event: {source}")]
    Append {
        /// The operation.
        operation_id: String,
        /// The failure.
        #[source]
        source: sqlx::Error,
    },
    /// The quarantine could not be recorded.
    #[error("record quarantine for {target_type}/{target_id}: {source}")]
    Quarantine {
        /// The target's kind.
        target_type: String,
        /// The target.
        target_id: String,
        /// The failure.
        #[source]
        source: sqlx::Error,
    },
    /// The history row could not be recorded.
    #[error("record refresh history for {target_id}: {source}")]
    History {
        /// The target.
        target_id: String,
        /// The failure.
        #[source]
        source: sqlx::Error,
    },
    /// The target's workset progress could not be moved.
    #[error("record run progress for {operation_id:?}: {source}")]
    Progress {
        /// The operation.
        operation_id: String,
        /// The failure.
        #[source]
        source: sqlx::Error,
    },
    /// The transaction could not commit.
    #[error("commit settle transaction: {0}")]
    Commit(#[source] sqlx::Error),
}

/// Records `intent` and, by doing so, takes the target's dispatch lease (`AcquireActionIntent`):
/// the unique index on the target makes the insert the acquisition. Its `params` are not
/// written here: [`record_intent_sent`] keeps them once the request has left.
///
/// # Errors
///
/// [`AcquireError::Busy`] when another operation holds the lease; any other failure means the
/// caller must not dispatch either, since an unrecordable mutation must not happen.
pub async fn acquire_action_intent(
    db: impl SqliteExecutor<'_>,
    intent: &ActionIntent,
) -> Result<(), AcquireError> {
    let started_at = stamp::rfc3339(intent.started_at);
    // The quarantine is checked by the insert itself: a quarantine committed between a caller's
    // earlier read and this lease (the startup recovery settling an older intent, say) still
    // refuses it.
    let inserted = sqlx::query!(
        "INSERT INTO action_intents (
             operation_id, trigger, actor, target_type, target_id, target_name, node_id,
             action, prev_state, run_id, started_at
         ) SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
         WHERE NOT EXISTS (
             SELECT 1 FROM action_quarantines WHERE target_type = ? AND target_id = ?
         )",
        intent.operation_id,
        intent.trigger,
        intent.actor,
        intent.target_type,
        intent.target_id,
        intent.target_name,
        intent.node_id,
        intent.action,
        intent.prev_state,
        intent.run_id,
        started_at,
        intent.target_type,
        intent.target_id,
    )
    .execute(db)
    .await;
    match inserted {
        Ok(done) if done.rows_affected() == 0 => Err(AcquireError::Quarantined),
        Ok(_) => Ok(()),
        Err(sqlx::Error::Database(database)) if database.is_unique_violation() => {
            Err(AcquireError::Busy)
        }
        Err(source) => Err(AcquireError::Query {
            target_type: intent.target_type.clone(),
            target_id: intent.target_id.clone(),
            source,
        }),
    }
}

/// [`acquire_action_intent`], and the target's workset row in the intent's run marked dispatched
/// under the operation, in one transaction: a lease never exists without its progress, nor the
/// progress without its lease. `planned_digest` is the digest a refresh asks for; `rollout` arms a
/// tracked refresh's rollout.
///
/// # Errors
///
/// As [`acquire_action_intent`]; a failed progress update is a [`AcquireError::Query`], and
/// nothing is kept.
pub async fn lease_action_intent(
    db: &SqlitePool,
    intent: &ActionIntent,
    planned_digest: Option<&str>,
    rollout: Option<&ops_workset::RolloutArm>,
) -> Result<(), AcquireError> {
    let failed = |source| AcquireError::Query {
        target_type: intent.target_type.clone(),
        target_id: intent.target_id.clone(),
        source,
    };
    let mut transaction = db.begin().await.map_err(failed)?;
    acquire_action_intent(&mut *transaction, intent).await?;
    if let Some(run_id) = &intent.run_id {
        ops_workset::mark_dispatched(
            &mut *transaction,
            run_id,
            &intent.target_type,
            &intent.target_id,
            &intent.operation_id,
            planned_digest,
            rollout,
        )
        .await
        .map_err(failed)?;
    }
    transaction.commit().await.map_err(failed)
}

/// The intent holding a target's lease (`GetActionIntentByTarget`); `None` when it is free.
///
/// # Errors
///
/// [`LifecycleError`] when the query fails or the stored stamp does not parse.
pub async fn get_action_intent_by_target(
    db: impl SqliteExecutor<'_>,
    target_type: &str,
    target_id: &str,
) -> Result<Option<ActionIntent>, LifecycleError> {
    let row = sqlx::query!(
        r#"SELECT operation_id AS "operation_id!", trigger, actor, target_type, target_id,
                  target_name, node_id, action, prev_state, run_id, started_at, params
           FROM action_intents
           WHERE target_type = ? AND target_id = ?"#,
        target_type,
        target_id,
    )
    .fetch_optional(db)
    .await?;
    let Some(row) = row else {
        return Ok(None);
    };
    Ok(Some(ActionIntent {
        operation_id: row.operation_id,
        trigger: row.trigger,
        actor: row.actor,
        target_type: row.target_type,
        target_id: row.target_id,
        target_name: row.target_name,
        node_id: row.node_id,
        action: row.action,
        prev_state: row.prev_state,
        run_id: row.run_id,
        started_at: stamp::parse(&row.started_at)?,
        params: IntentParams::from_column(row.params.as_deref()),
    }))
}

/// Every intent, oldest first: the startup sweep's input. Before the listener opens, every intent
/// belongs to the previous process, whatever its stamp says: one started in the same second, or
/// before a backward clock step, is still the previous process's.
///
/// # Errors
///
/// [`LifecycleError`] when the query fails or a stored stamp does not parse.
pub async fn list_action_intents(
    db: impl SqliteExecutor<'_>,
) -> Result<Vec<ActionIntent>, LifecycleError> {
    let rows = sqlx::query!(
        r#"SELECT operation_id AS "operation_id!", trigger, actor, target_type, target_id,
                  target_name, node_id, action, prev_state, run_id, started_at, params
           FROM action_intents
           ORDER BY started_at ASC"#,
    )
    .fetch_all(db)
    .await?;
    rows.into_iter()
        .map(|row| {
            Ok(ActionIntent {
                operation_id: row.operation_id,
                trigger: row.trigger,
                actor: row.actor,
                target_type: row.target_type,
                target_id: row.target_id,
                target_name: row.target_name,
                node_id: row.node_id,
                action: row.action,
                prev_state: row.prev_state,
                run_id: row.run_id,
                started_at: stamp::parse(&row.started_at)?,
                params: IntentParams::from_column(row.params.as_deref()),
            })
        })
        .collect()
}

/// The intents started before `before`, oldest first: the sweep's input
/// (`ListExpiredActionIntents`).
///
/// # Errors
///
/// [`LifecycleError`] when the query fails or a stored stamp does not parse.
pub async fn list_expired_action_intents(
    db: impl SqliteExecutor<'_>,
    before: Timestamp,
) -> Result<Vec<ActionIntent>, LifecycleError> {
    let before = stamp::rfc3339(before);
    let rows = sqlx::query!(
        r#"SELECT operation_id AS "operation_id!", trigger, actor, target_type, target_id,
                  target_name, node_id, action, prev_state, run_id, started_at, params
           FROM action_intents
           WHERE started_at < ?
           ORDER BY started_at ASC"#,
        before,
    )
    .fetch_all(db)
    .await?;
    rows.into_iter()
        .map(|row| {
            Ok(ActionIntent {
                operation_id: row.operation_id,
                trigger: row.trigger,
                actor: row.actor,
                target_type: row.target_type,
                target_id: row.target_id,
                target_name: row.target_name,
                node_id: row.node_id,
                action: row.action,
                prev_state: row.prev_state,
                run_id: row.run_id,
                started_at: stamp::parse(&row.started_at)?,
                params: IntentParams::from_column(row.params.as_deref()),
            })
        })
        .collect()
}

/// A target's quarantine (`GetActionQuarantine`); `None` when it is not blocked.
///
/// # Errors
///
/// [`LifecycleError`] when the query fails or the stored stamp does not parse.
pub async fn get_action_quarantine(
    db: impl SqliteExecutor<'_>,
    target_type: &str,
    target_id: &str,
) -> Result<Option<ActionQuarantine>, LifecycleError> {
    let row = sqlx::query!(
        r#"SELECT target_type AS "target_type!", target_id AS "target_id!", operation_id,
                  reason, created_at
           FROM action_quarantines
           WHERE target_type = ? AND target_id = ?"#,
        target_type,
        target_id,
    )
    .fetch_optional(db)
    .await?;
    let Some(row) = row else {
        return Ok(None);
    };
    Ok(Some(ActionQuarantine {
        target_type: row.target_type,
        target_id: row.target_id,
        operation_id: row.operation_id,
        reason: row.reason,
        created_at: stamp::parse(&row.created_at)?,
    }))
}

/// The claim-append-delete primitive, the only way an in-flight action's outcome is recorded
/// (`SettleAction`): in one transaction, the intent is claimed (deleted, guarded on it still
/// existing), exactly one audit row is appended and, when the outcome demands one, the target is
/// quarantined. `false` means another settler claimed the intent first: nothing was written.
///
/// The live operation and the sweep both run this same transaction, so a completing action
/// racing the sweep can never append twice for one operation.
///
/// # Errors
///
/// [`SettleError`] naming the step that failed; the transaction is rolled back.
pub async fn settle_action(
    db: &SqlitePool,
    event: &NewAuditEvent<'_>,
    quarantine: Option<&ActionQuarantine>,
    rollout: ops_workset::RolloutSettled,
) -> Result<bool, SettleError> {
    settle_action_with(db, event, quarantine, None, rollout).await
}

/// [`settle_action`] that also records `history` in the same transaction: a refresh confirmed
/// after a restart keeps its history row exactly when its settlement commits, and a failed history
/// insert leaves the intent for a retry.
///
/// # Errors
///
/// [`SettleError`] naming the step that failed; the transaction is rolled back.
pub async fn settle_action_with(
    db: &SqlitePool,
    event: &NewAuditEvent<'_>,
    quarantine: Option<&ActionQuarantine>,
    history: Option<&super::image_update_history::ImageUpdateHistory>,
    rollout: ops_workset::RolloutSettled,
) -> Result<bool, SettleError> {
    settle_action_as(db, event, quarantine, history, Progress::Settled(rollout)).await
}

/// How a settlement moves its target's workset progress.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Progress {
    /// The action ran or may have: its target is done, with the row's result, and an armed
    /// rollout moves as the settlement read the answer. No default: every settler decides.
    Settled(ops_workset::RolloutSettled),
    /// The action was never sent: its target is pending again, so a resume can still send it.
    Released,
}

/// [`settle_action_with`], moving the target's workset progress as `progress` says, in the
/// same transaction: a crash can never keep the settlement and lose the progress, or the reverse.
///
/// # Errors
///
/// As [`settle_action_with`].
pub async fn settle_action_as(
    db: &SqlitePool,
    event: &NewAuditEvent<'_>,
    quarantine: Option<&ActionQuarantine>,
    history: Option<&super::image_update_history::ImageUpdateHistory>,
    progress: Progress,
) -> Result<bool, SettleError> {
    let mut transaction = db.begin().await.map_err(SettleError::Begin)?;
    let claimed = sqlx::query!(
        "DELETE FROM action_intents WHERE operation_id = ?",
        event.operation_id,
    )
    .execute(&mut *transaction)
    .await
    .map_err(|source| SettleError::Claim {
        operation_id: event.operation_id.to_owned(),
        source,
    })?
    .rows_affected();
    if claimed == 0 {
        // Settled already by whoever won: the empty transaction ends, and nothing is appended.
        transaction.commit().await.map_err(SettleError::Commit)?;
        return Ok(false);
    }
    audit_events::insert_audit_event(&mut *transaction, event)
        .await
        .map_err(|source| SettleError::Append {
            operation_id: event.operation_id.to_owned(),
            source,
        })?;
    if let Some(quarantine) = quarantine {
        upsert_action_quarantine(&mut *transaction, quarantine)
            .await
            .map_err(|source| SettleError::Quarantine {
                target_type: quarantine.target_type.clone(),
                target_id: quarantine.target_id.clone(),
                source,
            })?;
    }
    if let Some(history) = history {
        super::image_update_history::insert_image_update_run(&mut *transaction, history)
            .await
            .map_err(|source| SettleError::History {
                target_id: history.target_id.clone(),
                source,
            })?;
    }
    let progressed = match progress {
        Progress::Settled(rollout) => {
            ops_workset::mark_settled(
                &mut *transaction,
                event.operation_id,
                event.result,
                &rollout,
            )
            .await
        }
        Progress::Released => {
            ops_workset::mark_released(&mut *transaction, event.operation_id).await
        }
    };
    progressed.map_err(|source| SettleError::Progress {
        operation_id: event.operation_id.to_owned(),
        source,
    })?;
    transaction.commit().await.map_err(SettleError::Commit)?;
    Ok(true)
}

/// Every blocked target, oldest block first (`ListActionQuarantines`).
///
/// # Errors
///
/// [`LifecycleError`] when the query fails or a stored stamp does not parse.
pub async fn list_action_quarantines(
    db: impl SqliteExecutor<'_>,
) -> Result<Vec<ActionQuarantine>, LifecycleError> {
    let rows = sqlx::query!(
        r#"SELECT target_type AS "target_type!", target_id AS "target_id!", operation_id,
                  reason, created_at
           FROM action_quarantines
           ORDER BY created_at ASC"#,
    )
    .fetch_all(db)
    .await?;
    rows.into_iter()
        .map(|row| {
            Ok(ActionQuarantine {
                target_type: row.target_type,
                target_id: row.target_id,
                operation_id: row.operation_id,
                reason: row.reason,
                created_at: stamp::parse(&row.created_at)?,
            })
        })
        .collect()
}

/// Keeps what a Swarm digest refresh asked for on its intent, once its request has left: only an
/// intent that carries it is confirmed from the service's spec after a restart, so a lease whose
/// request may never have been sent is settled as orphaned instead, as before. Reports whether
/// the intent was still there: an answer may have settled it first.
///
/// # Errors
///
/// The update's failure.
pub async fn record_intent_sent(
    db: impl SqliteExecutor<'_>,
    operation_id: &str,
    params: &IntentParams,
) -> Result<bool, sqlx::Error> {
    let params = params.to_column();
    let done = sqlx::query!(
        "UPDATE action_intents SET params = ? WHERE operation_id = ?",
        params,
        operation_id,
    )
    .execute(db)
    .await?;
    Ok(done.rows_affected() > 0)
}

/// Clears a target's block (`DeleteActionQuarantine`), reporting whether one existed. Only an
/// audited acknowledgement calls it, and its caller records that acknowledgement.
///
/// # Errors
///
/// The delete's failure.
pub async fn delete_action_quarantine(
    db: impl SqliteExecutor<'_>,
    target_type: &str,
    target_id: &str,
) -> Result<bool, sqlx::Error> {
    let done = sqlx::query!(
        "DELETE FROM action_quarantines WHERE target_type = ? AND target_id = ?",
        target_type,
        target_id,
    )
    .execute(db)
    .await?;
    Ok(done.rows_affected() > 0)
}

/// Blocks the target (`UpsertActionQuarantine`). An existing block stands: the earliest
/// unresolved operation is the one an operator needs to investigate.
async fn upsert_action_quarantine(
    db: impl SqliteExecutor<'_>,
    quarantine: &ActionQuarantine,
) -> Result<(), sqlx::Error> {
    let created_at = stamp::rfc3339(quarantine.created_at);
    sqlx::query!(
        "INSERT INTO action_quarantines (target_type, target_id, operation_id, reason, created_at)
         VALUES (?, ?, ?, ?, ?)
         ON CONFLICT(target_type, target_id) DO NOTHING",
        quarantine.target_type,
        quarantine.target_id,
        quarantine.operation_id,
        quarantine.reason,
        created_at,
    )
    .execute(db)
    .await?;
    Ok(())
}
