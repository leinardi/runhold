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

//! The hub's part of an agent's revocation (`revoke.go`): the caller's commit runs behind the
//! agent's write lock, then the live session is fenced and closed.

use std::future::Future;

use super::Hub;
use crate::db::repo::agents;

#[cfg(test)]
mod tests;

impl Hub {
    /// Withdraws the agent's credential behind its write lock, running `commit` (the caller's
    /// transaction: the revocation and its audit row) inside the fence (`RevokeAgent`). A
    /// message being handled finishes first; one waiting on the lock sees the revocation and is
    /// dropped; a connection that authenticated moments ago cannot register in between.
    ///
    /// `commit` runs first and its error is returned untouched: a failed commit leaves the token,
    /// the session and everything else as they were.
    ///
    /// # Errors
    ///
    /// Whatever `commit` returned.
    pub async fn revoke_agent<E, F>(&self, agent_id: &str, commit: F) -> Result<(), E>
    where
        F: Future<Output = Result<(), E>>,
    {
        let write_lock = self.write_lock(agent_id);
        let _held = write_lock.lock().await;
        commit.await?;
        self.tear_down_revoked_session(agent_id).await;
        Ok(())
    }

    /// Ends the agent's live session as part of a revocation (`tearDownRevokedSession`): the
    /// bookkeeping of a disconnect, but announced as `agent.revoked`, never as an outage. Called
    /// with the agent's write lock held.
    async fn tear_down_revoked_session(&self, agent_id: &str) {
        let Some(session) = self.current_session(agent_id) else {
            self.publish_agent_revoked(agent_id);
            return;
        };
        // The flag first, so it can never be missed; the eviction is what fires in practice.
        session.mark_revoked();
        self.revoke_cluster_wide_authority_if_held_by(&session);
        self.unregister_if_current(&session);
        let now = self.clock().now();
        if let Err(error) =
            agents::update_agent_status(self.db(), agent_id, "offline", "", now).await
        {
            tracing::warn!(agent_id, err = %error, "set revoked agent offline");
        }
        if let Err(error) = agents::clear_agent_compose_capability(self.db(), agent_id).await {
            tracing::warn!(agent_id, err = %error, "clear compose capability");
        }
        self.metrics().set_agent_connected(agent_id, false);
        self.publish_agent_revoked(agent_id);
        // Forced closed: the close handshake would wait on a peer no longer trusted.
        session.close_now();
        tracing::info!(agent_id, "agent session closed by revocation");
    }
}
