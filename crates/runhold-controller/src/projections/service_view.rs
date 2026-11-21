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

//! A Swarm service's condition badges (Go's `api/serviceview`), decided once for every surface
//! that shows them; each gathers the facts from its own lookups.

use runhold_protocol::labels::{self, Defaults};

use crate::image::checkmodel::STATE_UPDATE_AVAILABLE;

#[cfg(test)]
mod tests;

/// The per-service facts the badges are derived from (`serviceview.Conditions`).
#[derive(Debug, Clone, Copy, Default)]
pub struct Conditions<'facts> {
    /// The image-policy update state; update-available is image-digest drift.
    pub update_state: &'facts str,
    /// Docker's own rollout state is rolling an update back.
    pub rollback: bool,
    /// The stored label blob; a service not opted in is an unmanaged resource.
    pub labels: Option<&'facts str>,
    /// An agent running one of the service's tasks is offline.
    pub agent_offline: bool,
}

/// A Swarm service's condition badges, in the fixed vocabulary's order, appended to `base`
/// without repeating one it carries (`serviceview.Flags`). orphaned-compose-container never
/// applies: a Swarm service carries no Compose project labels.
#[must_use]
pub fn flags(base: Vec<&'static str>, conditions: &Conditions<'_>) -> Vec<&'static str> {
    let mut flags = base;
    let mut add = |flag: &'static str| {
        if !flags.contains(&flag) {
            flags.push(flag);
        }
    };
    if conditions.update_state == STATE_UPDATE_AVAILABLE {
        add("image-digest-drift");
    }
    if conditions.rollback {
        add("rollback-detected");
    }
    let stored = labels::decode_null_json(conditions.labels).unwrap_or_default();
    if !labels::read(&stored, &Defaults::default()).managed {
        add("unmanaged-resource");
    }
    if conditions.agent_offline {
        add("agent-offline");
    }
    flags
}
