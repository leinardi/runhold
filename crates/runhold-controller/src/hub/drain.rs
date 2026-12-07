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

//! Closing every agent session at shutdown (`session.go`'s `DrainSessions`).

use std::sync::Arc;

use std::time::Duration;

use tokio::time::{Instant, timeout_at};

use super::{Hub, lock};

#[cfg(test)]
mod tests;

/// The time the drain needs left before its deadline to send the going-away frame: the frame's
/// 1 s write budget, plus the teardown after it (the offline write, the pending actions settled
/// as disconnected).
const COURTESY_MIN_LEFT: Duration = Duration::from_secs(3);

/// The connections were still tearing down at the deadline.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("wait for agent sessions to drain: context deadline exceeded")]
pub struct DrainError;

impl Hub {
    /// Closes every accepted connection and waits until each one's teardown has finished (the
    /// offline write, the capability clear, the stream and terminal cleanup, the pending entries
    /// finished as disconnected), or `deadline` (`DrainSessions`). The hub stays draining: a
    /// connection accepted afterwards is refused.
    ///
    /// # Errors
    ///
    /// `DrainError` when connections remain at `deadline`; each is logged with its agent.
    pub async fn drain_sessions(&self, deadline: Instant) -> Result<(), DrainError> {
        let snapshot = {
            let mut registry = lock(&self.inner.registry);
            registry.draining = true;
            registry.conns.clone()
        };
        // Each session sends a going-away frame, so its agent reads an orderly restart rather than
        // a broken link. The send has a short budget of its own and none waits for its agent's
        // answer: the handshake would hold the shutdown on the slowest peer. Too close to the
        // deadline the sockets are dropped without it, so the courtesy never costs the teardown.
        let courteous = deadline.saturating_duration_since(Instant::now()) >= COURTESY_MIN_LEFT;
        for session in &snapshot {
            if courteous {
                session.close_for_shutdown();
            } else {
                session.close_now();
            }
        }
        let drained = timeout_at(deadline, async {
            loop {
                let left = self.inner.conn_left.notified();
                if lock(&self.inner.registry).conns.is_empty() {
                    return;
                }
                left.await;
            }
        })
        .await;
        if drained.is_ok() {
            return Ok(());
        }
        let remaining: Vec<Arc<_>> = lock(&self.inner.registry).conns.clone();
        for session in remaining {
            tracing::error!(
                agent_id = session.agent_id(),
                session_id = session.session_id(),
                "agent session still tearing down at the shutdown deadline"
            );
        }
        Err(DrainError)
    }

    /// How many connections the hub has accepted and not yet torn down.
    #[cfg(test)]
    pub(crate) fn connection_count(&self) -> usize {
        lock(&self.inner.registry).conns.len()
    }
}
