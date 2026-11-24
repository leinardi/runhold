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

//! The toast-publishing budget (`uiPublishBudget`).
//!
//! A budget, not a deadline: external channels are sent to in the same sequential loop, so a
//! wall-clock deadline would run out on their time, every later release of the batch would read
//! as a failed toast, its watermark would never move, and each scan would re-deliver it to the
//! external channel for ever. Charging only measured publish time keeps a wedged subscriber's cost
//! to the batch at [`BATCH_DEADLINE`] without that coupling.

use std::time::Duration;

/// One subscriber's budget for one toast (`uiPublishTimeout`), so a slow browser cannot hold the
/// notifier or the scan behind it.
pub(super) const PUBLISH_TIMEOUT: Duration = Duration::from_secs(2);

/// The whole batch's ceiling for one `release.detected` payload (`uiPublishBatchDeadline`), the
/// emitter's own deadline for publishing it: a payload carries up to 100 releases.
pub(super) const BATCH_DEADLINE: Duration = Duration::from_secs(10);

/// The toast-publishing time left (`uiPublishBudget`).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) struct UiPublishBudget {
    remaining: Duration,
}

impl UiPublishBudget {
    /// One `release.detected` payload's budget (`newBatchUIPublishBudget`).
    pub(super) const fn batch() -> Self {
        Self {
            remaining: BATCH_DEADLINE,
        }
    }

    /// A notification outside a batch: one publish, the full per-subscriber timeout
    /// (`newSingleUIPublishBudget`).
    pub(super) const fn single() -> Self {
        Self {
            remaining: PUBLISH_TIMEOUT,
        }
    }

    /// The next publish's per-subscriber timeout (`next`): never more than [`PUBLISH_TIMEOUT`] or
    /// what is left; zero once spent, which fails the publish rather than extending the stall.
    pub(super) fn next(self) -> Duration {
        self.remaining.min(PUBLISH_TIMEOUT)
    }

    /// Charges a publish's measured time (`spend`).
    pub(super) fn spend(&mut self, elapsed: Duration) {
        self.remaining = self.remaining.saturating_sub(elapsed);
    }

    /// What is left.
    #[cfg(test)]
    pub(super) const fn remaining(self) -> Duration {
        self.remaining
    }
}

#[cfg(test)]
mod tests;
