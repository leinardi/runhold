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

//! Docker's own Swarm rollout state read off a service row (`internal/rollout`): a different
//! signal from image freshness, since a service can be mid-rollback with a current image. The
//! services endpoint and the workloads projection ask the same question here, so there is one
//! definition of "rolling back".

use crate::db::repo::services::Service;

/// Marks the update states that describe a rollback (`rollback_started`, `rollback_paused`,
/// `rollback_completed`).
const STATE_PREFIX: &str = "rollback_";

/// The rollback phase Docker last recorded for `service` (`Phase`): the state without its
/// prefix (`started`, `paused`, `completed`), `None` when it is not rolling back.
#[must_use]
pub fn phase(service: &Service) -> Option<&str> {
    service.update_state.as_deref()?.strip_prefix(STATE_PREFIX)
}

/// Whether an update state describes a rollback still in progress (`IsActive`).
/// `rollback_completed` is history: reading it as ongoing would keep a recovered service in the
/// needs-attention list forever, and the console draws the same line.
#[must_use]
pub fn is_active(state: &str) -> bool {
    matches!(state.strip_prefix(STATE_PREFIX), Some("started" | "paused"))
}

/// Whether Docker last recorded a rollback for `service` (`IsRollback`).
#[must_use]
pub fn is_rollback(service: &Service) -> bool {
    phase(service).is_some()
}
