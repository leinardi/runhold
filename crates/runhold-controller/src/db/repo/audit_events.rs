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

//! The `audit_events` table (`internal/db/queries/audit_events.sql`, `internal/db/queries.go`):
//! the append-only audit log, and its filtered reads: the list, its total and the facet counts.

use jiff::Timestamp;
use runhold_protocol::redact;
use sqlx::SqliteExecutor;

use crate::db::stamp::{self, StampError};

mod filter;

#[cfg(test)]
mod tests;

pub use filter::{
    AuditFilter, Facet, FacetCount, Order, Page, count_audit_event_facets,
    count_audit_events_filtered, list_audit_events_filtered,
};

/// One audit row to append (`InsertAuditEventParams`).
#[derive(Debug, Clone, Copy)]
pub struct NewAuditEvent<'a> {
    /// The operation's UUID; unique in the log.
    pub operation_id: &'a str,
    /// The maintenance run the operation belongs to.
    pub run_id: Option<&'a str>,
    /// `manual`, `schedule` or `api_token`.
    pub trigger: &'a str,
    /// Who acted.
    pub actor: &'a str,
    /// What kind of object was acted on.
    pub target_type: &'a str,
    /// Which one.
    pub target_id: &'a str,
    /// Its name, when known.
    pub target_name: Option<&'a str>,
    /// The node it lives on, when known.
    pub node_id: Option<&'a str>,
    /// The audited action.
    pub action: &'a str,
    /// A snapshot of the before-state.
    pub prev_state: Option<&'a str>,
    /// `success`, `failure`, `partial` or `indeterminate`.
    pub result: &'a str,
    /// The failure's text; redacted before it is stored.
    pub error_details: Option<&'a str>,
    /// When the operation started.
    pub started_at: Timestamp,
    /// When it ended.
    pub ended_at: Option<Timestamp>,
    /// The validated outcome JSON.
    pub outcome: Option<&'a str>,
}

/// One stored audit row (`db.AuditEvent`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AuditEvent {
    /// The row ID.
    pub id: i64,
    /// The operation's UUID.
    pub operation_id: String,
    /// `manual`, `schedule` or `api_token`.
    pub trigger: String,
    /// Who acted.
    pub actor: String,
    /// What kind of object was acted on.
    pub target_type: String,
    /// Which one.
    pub target_id: String,
    /// Its name.
    pub target_name: Option<String>,
    /// Its node.
    pub node_id: Option<String>,
    /// The audited action.
    pub action: String,
    /// The before-state.
    pub prev_state: Option<String>,
    /// The result.
    pub result: String,
    /// The failure's redacted text.
    pub error_details: Option<String>,
    /// When the operation started.
    pub started_at: Timestamp,
    /// When it ended.
    pub ended_at: Option<Timestamp>,
    /// The maintenance run.
    pub run_id: Option<String>,
    /// The stored outcome JSON, unvalidated: a reader parses it with `audit::parse_outcome`.
    pub outcome: Option<String>,
}

/// Why an audit row could not be read.
#[derive(Debug, thiserror::Error)]
pub enum AuditEventError {
    /// The query failed.
    #[error(transparent)]
    Query(#[from] sqlx::Error),
    /// A stored stamp did not parse.
    #[error(transparent)]
    Stamp(#[from] StampError),
}

/// Appends one audit row (`InsertAuditEvent`). The error text is redacted here rather than at
/// each caller: this is the one insert site, and a Docker error embeds `DOCKER_HOST` verbatim,
/// which can carry credentials (security.md §5.7).
///
/// # Errors
///
/// The insert's failure, a duplicate operation ID among them.
pub async fn insert_audit_event(
    db: impl SqliteExecutor<'_>,
    event: &NewAuditEvent<'_>,
) -> Result<(), sqlx::Error> {
    let error_details = event.error_details.map(redact::credentials);
    let started_at = stamp::rfc3339(event.started_at);
    let ended_at = event.ended_at.map(stamp::rfc3339);
    sqlx::query!(
        "INSERT INTO audit_events (
             operation_id, run_id, trigger, actor, target_type, target_id, target_name,
             node_id, action, prev_state, result, error_details, started_at, ended_at, outcome
         ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
        event.operation_id,
        event.run_id,
        event.trigger,
        event.actor,
        event.target_type,
        event.target_id,
        event.target_name,
        event.node_id,
        event.action,
        event.prev_state,
        event.result,
        error_details,
        started_at,
        ended_at,
        event.outcome,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// The newest `limit` rows after `offset`, by start time (`ListAuditEvents`).
///
/// # Errors
///
/// [`AuditEventError`] when the query fails or a stored stamp does not parse.
pub async fn list_audit_events(
    db: impl SqliteExecutor<'_>,
    limit: i64,
    offset: i64,
) -> Result<Vec<AuditEvent>, AuditEventError> {
    let rows = sqlx::query!(
        r#"SELECT id AS "id!", operation_id, trigger, actor, target_type, target_id,
                  target_name, node_id, action, prev_state, result, error_details, started_at,
                  ended_at, run_id, outcome
           FROM audit_events
           ORDER BY started_at DESC
           LIMIT ? OFFSET ?"#,
        limit,
        offset,
    )
    .fetch_all(db)
    .await?;
    rows.into_iter()
        .map(|row| {
            Ok(AuditEvent {
                id: row.id,
                operation_id: row.operation_id,
                trigger: row.trigger,
                actor: row.actor,
                target_type: row.target_type,
                target_id: row.target_id,
                target_name: row.target_name,
                node_id: row.node_id,
                action: row.action,
                prev_state: row.prev_state,
                result: row.result,
                error_details: row.error_details,
                started_at: stamp::parse(&row.started_at)?,
                ended_at: row.ended_at.as_deref().map(stamp::parse).transpose()?,
                run_id: row.run_id,
                outcome: row.outcome,
            })
        })
        .collect()
}

/// The row of one operation (`GetAuditEventByOperationID`); `None` when there is none.
///
/// # Errors
///
/// [`AuditEventError`] when the query fails or a stored stamp does not parse.
pub async fn get_audit_event_by_operation_id(
    db: impl SqliteExecutor<'_>,
    operation_id: &str,
) -> Result<Option<AuditEvent>, AuditEventError> {
    let row = sqlx::query!(
        r#"SELECT id AS "id!", operation_id, trigger, actor, target_type, target_id,
                  target_name, node_id, action, prev_state, result, error_details, started_at,
                  ended_at, run_id, outcome
           FROM audit_events
           WHERE operation_id = ?"#,
        operation_id,
    )
    .fetch_optional(db)
    .await?;
    let Some(row) = row else {
        return Ok(None);
    };
    Ok(Some(AuditEvent {
        id: row.id,
        operation_id: row.operation_id,
        trigger: row.trigger,
        actor: row.actor,
        target_type: row.target_type,
        target_id: row.target_id,
        target_name: row.target_name,
        node_id: row.node_id,
        action: row.action,
        prev_state: row.prev_state,
        result: row.result,
        error_details: row.error_details,
        started_at: stamp::parse(&row.started_at)?,
        ended_at: row.ended_at.as_deref().map(stamp::parse).transpose()?,
        run_id: row.run_id,
        outcome: row.outcome,
    }))
}

/// The newest audit event about one target, its action and stored outcome
/// (`GetLastAuditEventForTarget`): whether the record already tells the same story about it, which
/// keeps a condition that persists across scan ticks from writing one row per tick. Ordered by
/// `id` as well as by time, since `started_at` has one-second resolution. `None` when nothing
/// was recorded about it.
///
/// # Errors
///
/// What SQLite answers.
pub async fn get_last_audit_event_for_target(
    db: impl SqliteExecutor<'_>,
    target_type: &str,
    target_id: &str,
) -> Result<Option<(String, Option<String>)>, sqlx::Error> {
    let row = sqlx::query!(
        r#"SELECT action AS "action!", outcome FROM audit_events
           WHERE target_type = ? AND target_id = ?
           ORDER BY started_at DESC, id DESC
           LIMIT 1"#,
        target_type,
        target_id,
    )
    .fetch_optional(db)
    .await?;
    Ok(row.map(|row| (row.action, row.outcome)))
}

/// The newest audit event of one workload-relevant target (`db.AuditLastAction`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AuditLastAction {
    /// `service`, `container` or `compose_service`.
    pub target_type: String,
    /// The target.
    pub target_id: String,
    /// Its newest `started_at`, as stored (RFC 3339 UTC text, so the text maximum is the newest).
    pub last_action_at: String,
}

/// The newest audit event per service, container and Compose service target
/// (`ListAuditLastActionByTarget`), for the workloads' Last action sort.
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_audit_last_action_by_target(
    db: impl SqliteExecutor<'_>,
) -> Result<Vec<AuditLastAction>, sqlx::Error> {
    sqlx::query_as!(
        AuditLastAction,
        r#"SELECT target_type AS "target_type!", target_id AS "target_id!",
                  CAST(MAX(started_at) AS TEXT) AS "last_action_at!: String"
           FROM audit_events
           WHERE target_type IN ('service', 'container', 'compose_service')
           GROUP BY target_type, target_id"#,
    )
    .fetch_all(db)
    .await
}
