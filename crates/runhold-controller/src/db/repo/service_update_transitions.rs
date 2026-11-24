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

//! `service_update_transitions` (`queries_service_update_transitions.go`): every update state a
//! service passed through, since `services` holds only the current one. The stamp is
//! [`stamp::rfc3339_fixed_nanos`], `docker_events.occurred_at`'s layout, so the two sort together.

use jiff::Timestamp;
use sqlx::SqliteExecutor;

use crate::db::stamp;

/// What [`insert_service_update_transition`] writes (`InsertServiceUpdateTransitionParams`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct InsertServiceUpdateTransition {
    /// The service.
    pub service_id: String,
    /// The state it entered.
    pub state: String,
    /// The state it left; empty for a service first seen in a notable state.
    pub previous_state: String,
    /// Swarm's update message.
    pub message: String,
    /// When the controller recorded it.
    pub occurred_at: Timestamp,
}

/// Records one transition (`InsertServiceUpdateTransition`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn insert_service_update_transition(
    db: impl SqliteExecutor<'_>,
    transition: &InsertServiceUpdateTransition,
) -> Result<(), sqlx::Error> {
    let occurred_at = stamp::rfc3339_fixed_nanos(transition.occurred_at);
    sqlx::query!(
        "INSERT INTO service_update_transitions (
             service_id, state, previous_state, message, occurred_at
         ) VALUES (?, ?, ?, ?, ?)",
        transition.service_id,
        transition.state,
        transition.previous_state,
        transition.message,
        occurred_at,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// One recorded transition (`db.ServiceUpdateTransition`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ServiceUpdateTransition {
    /// The row ID.
    pub id: i64,
    /// The service.
    pub service_id: String,
    /// The state it entered; empty when Docker reported none.
    pub state: String,
    /// The state it left; empty for the first one observed.
    pub previous_state: String,
    /// Swarm's update message.
    pub message: String,
    /// When the controller recorded it.
    pub occurred_at: Timestamp,
}

/// Why the transitions could not be read.
#[derive(Debug, thiserror::Error)]
pub enum TransitionError {
    /// The query failed.
    #[error(transparent)]
    Query(#[from] sqlx::Error),
    /// A stored stamp did not parse.
    #[error(transparent)]
    Stamp(#[from] stamp::StampError),
}

/// A service's most recent transitions, newest first, at most `limit`
/// (`ListServiceUpdateTransitionsByService`).
///
/// # Errors
///
/// [`TransitionError`] when the query fails or a stored stamp does not parse.
pub async fn list_service_update_transitions_by_service(
    db: impl SqliteExecutor<'_>,
    service_id: &str,
    limit: i64,
) -> Result<Vec<ServiceUpdateTransition>, TransitionError> {
    let rows = sqlx::query!(
        r#"SELECT id AS "id!", service_id, state, previous_state, message, occurred_at
           FROM service_update_transitions
           WHERE service_id = ?
           ORDER BY occurred_at DESC, id DESC
           LIMIT ?"#,
        service_id,
        limit,
    )
    .fetch_all(db)
    .await?;
    rows.into_iter()
        .map(|row| {
            Ok(ServiceUpdateTransition {
                id: row.id,
                service_id: row.service_id,
                state: row.state,
                previous_state: row.previous_state,
                message: row.message,
                occurred_at: stamp::parse(&row.occurred_at)?,
            })
        })
        .collect()
}

/// Removes the transitions recorded before `cutoff` (`DeleteStaleServiceUpdateTransitions`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn delete_stale_service_update_transitions(
    db: impl SqliteExecutor<'_>,
    cutoff: Timestamp,
) -> Result<(), sqlx::Error> {
    let cutoff = stamp::rfc3339_fixed_nanos(cutoff);
    sqlx::query!(
        "DELETE FROM service_update_transitions WHERE occurred_at < ?",
        cutoff
    )
    .execute(db)
    .await?;
    Ok(())
}
