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
