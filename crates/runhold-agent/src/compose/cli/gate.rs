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

//! The node-local guard against a second refresh of a target that already has one in flight
//! (Go's `Gate`).

use std::collections::HashSet;
use std::sync::{Arc, Mutex, PoisonError};

use super::preflight::Target;
use super::refusal::{Reason, Refusal, quoted, refuse};

/// Rejects a second Compose refresh for a target that already has one in flight (`Gate`).
///
/// The executor serializes actions, so a duplicate would not be refused there: it would wait and
/// then start at the worst possible instant, right after the first was force-killed with the
/// daemon possibly still finishing it. This is defense in depth behind the controller's dispatch
/// lease, and node-local, so it also covers a second controller that does not know about the
/// first. Clones share the claims.
#[derive(Clone, Debug, Default)]
pub struct Gate {
    in_flight: Arc<Mutex<HashSet<Target>>>,
}

impl Gate {
    /// An empty gate.
    #[must_use]
    pub fn new() -> Self {
        Self::default()
    }

    /// Claims `target`, or refuses at once if it is already claimed (`Acquire`).
    ///
    /// The claim is released when the returned [`Claim`] is dropped, including after a forced
    /// kill: a claim that outlived the operation would refuse every later refresh of that service
    /// until the agent restarted.
    ///
    /// # Errors
    ///
    /// A [`Reason::RefreshInFlight`] refusal.
    pub fn acquire(&self, target: &Target) -> Result<Claim, Refusal> {
        let mut in_flight = self.lock();
        if !in_flight.insert(target.clone()) {
            return Err(refuse(
                Reason::RefreshInFlight,
                format!(
                    "a refresh of {}/{} is already running on this node",
                    quoted(&target.project),
                    quoted(&target.service)
                ),
            ));
        }
        Ok(Claim {
            gate: self.clone(),
            target: target.clone(),
        })
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, HashSet<Target>> {
        // The set holds no invariant a panicking holder could break halfway.
        self.in_flight
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
    }
}

/// One target's claim on a [`Gate`], released when dropped.
#[derive(Debug)]
#[must_use = "the claim is released when dropped"]
pub struct Claim {
    gate: Gate,
    target: Target,
}

impl Drop for Claim {
    fn drop(&mut self) {
        self.gate.lock().remove(&self.target);
    }
}
