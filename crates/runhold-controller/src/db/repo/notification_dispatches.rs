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

//! `notification_dispatches` (`queries_notification_dispatches.go`): one row per external
//! delivery attempt, the service timeline's notify lane. The writer arrives with the notifier
//! ([`insert_notification_dispatch`]); its stamps are [`stamp::rfc3339_fixed_nanos`], so the column sorts as text.

use jiff::Timestamp;
use sqlx::SqliteExecutor;

use crate::db::stamp;

/// One delivery attempt (`db.NotificationDispatch`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct NotificationDispatch {
    /// The row ID.
    pub id: i64,
    /// The canonical event name, `service.rolled_back`.
    pub event: String,
    /// `info`, `warning` or `critical`.
    pub severity: String,
    /// The target's kind, which scopes `target_id`.
    pub target_type: String,
    /// The target, for correlation only.
    pub target_id: String,
    /// The channel it went to.
    pub channel: String,
    /// `success` or `failure`.
    pub outcome: String,
    /// The bounded failure class; empty on success.
    pub error_class: String,
    /// The sanitized summary.
    pub summary: String,
    /// When it was sent.
    pub dispatched_at: Timestamp,
}

/// Why the dispatches could not be read.
#[derive(Debug, thiserror::Error)]
pub enum DispatchError {
    /// The query failed.
    #[error(transparent)]
    Query(#[from] sqlx::Error),
    /// A stored stamp did not parse.
    #[error(transparent)]
    Stamp(#[from] stamp::StampError),
}

/// One target's most recent dispatches, newest first, at most `limit`
/// (`ListNotificationDispatchesByTarget`). The type scopes the ID: IDs of different kinds are
/// not disjoint.
///
/// # Errors
///
/// [`DispatchError`] when the query fails or a stored stamp does not parse.
pub async fn list_notification_dispatches_by_target(
    db: impl SqliteExecutor<'_>,
    target_type: &str,
    target_id: &str,
    limit: i64,
) -> Result<Vec<NotificationDispatch>, DispatchError> {
    let rows = sqlx::query!(
        r#"SELECT id AS "id!", event, severity, target_type, target_id, channel, outcome,
                  error_class, summary, dispatched_at
           FROM notification_dispatches
           WHERE target_type = ? AND target_id = ?
           ORDER BY dispatched_at DESC, id DESC
           LIMIT ?"#,
        target_type,
        target_id,
        limit,
    )
    .fetch_all(db)
    .await?;
    rows.into_iter()
        .map(|row| {
            Ok(NotificationDispatch {
                id: row.id,
                event: row.event,
                severity: row.severity,
                target_type: row.target_type,
                target_id: row.target_id,
                channel: row.channel,
                outcome: row.outcome,
                error_class: row.error_class,
                summary: row.summary,
                dispatched_at: stamp::parse(&row.dispatched_at)?,
            })
        })
        .collect()
}

/// What [`insert_notification_dispatch`] writes (`InsertNotificationDispatchParams`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct InsertNotificationDispatch<'a> {
    /// The canonical event name.
    pub event: &'a str,
    /// `info`, `warning` or `critical`.
    pub severity: &'a str,
    /// The target's kind.
    pub target_type: &'a str,
    /// The target.
    pub target_id: &'a str,
    /// The channel.
    pub channel: &'a str,
    /// `success` or `failure`.
    pub outcome: &'a str,
    /// The bounded failure class; empty on success.
    pub error_class: &'a str,
    /// The sanitized summary.
    pub summary: &'a str,
    /// When it was sent.
    pub dispatched_at: Timestamp,
}

/// Records one delivery attempt (`InsertNotificationDispatch`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn insert_notification_dispatch(
    db: impl SqliteExecutor<'_>,
    dispatch: &InsertNotificationDispatch<'_>,
) -> Result<(), sqlx::Error> {
    let dispatched_at = stamp::rfc3339_fixed_nanos(dispatch.dispatched_at);
    sqlx::query!(
        "INSERT INTO notification_dispatches (
             event, severity, target_type, target_id, channel, outcome, error_class, summary,
             dispatched_at
         ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
        dispatch.event,
        dispatch.severity,
        dispatch.target_type,
        dispatch.target_id,
        dispatch.channel,
        dispatch.outcome,
        dispatch.error_class,
        dispatch.summary,
        dispatched_at,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Removes the attempts dispatched before `cutoff` (`DeleteStaleNotificationDispatches`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn delete_stale_notification_dispatches(
    db: impl SqliteExecutor<'_>,
    cutoff: Timestamp,
) -> Result<(), sqlx::Error> {
    let cutoff = stamp::rfc3339_fixed_nanos(cutoff);
    sqlx::query!(
        "DELETE FROM notification_dispatches WHERE dispatched_at < ?",
        cutoff
    )
    .execute(db)
    .await?;
    Ok(())
}
