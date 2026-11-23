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
//! Which agent an action on a resource goes to (`route.go`), decided from live session state,
//! never from the inventory row's `agent_id`, which names whoever reported the object last. A
//! removal goes to the confirmed manager; a read to the leader claimant.

use std::sync::Arc;

use crate::hub::Hub;

#[cfg(test)]
mod tests;

/// A resource scope: `local` (one node's), `swarm` (the cluster's).
pub const SCOPE_LOCAL: &str = "local";
/// The cluster's scope.
pub const SCOPE_SWARM: &str = "swarm";

/// The session state routing reads (`dispatcher.Presence`), which the hub implements.
pub trait Presence: Send + Sync + std::fmt::Debug {
    /// The agent's live session, when it has one.
    fn current_session_id(&self, agent_id: &str) -> Option<String>;
    /// The agent confirmed as the cluster-wide authority.
    fn cluster_authority_agent_id(&self) -> Option<String>;
    /// The agent claiming the Swarm leader.
    fn cluster_leader_claim_agent_id(&self) -> Option<String>;
}

impl Presence for Hub {
    fn current_session_id(&self, agent_id: &str) -> Option<String> {
        Self::current_session_id(self, agent_id)
    }

    fn cluster_authority_agent_id(&self) -> Option<String> {
        Self::cluster_authority_agent_id(self)
    }

    fn cluster_leader_claim_agent_id(&self) -> Option<String> {
        Self::cluster_leader_claim_agent_id(self)
    }
}

impl<P: Presence + ?Sized> Presence for Arc<P> {
    fn current_session_id(&self, agent_id: &str) -> Option<String> {
        (**self).current_session_id(agent_id)
    }

    fn cluster_authority_agent_id(&self) -> Option<String> {
        (**self).cluster_authority_agent_id()
    }

    fn cluster_leader_claim_agent_id(&self) -> Option<String> {
        (**self).cluster_leader_claim_agent_id()
    }
}

/// The router the handlers share (`*dispatcher.Router`): the hub in the controller, a fixed view
/// in a handler test.
pub type SharedRouter = Router<Arc<dyn Presence>>;

/// Why no agent can take the action. Each `Display` is Go's text.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum RouteError {
    /// The resource names no owner (`ErrOwnerUnknown`).
    #[error("no agent owns this resource")]
    OwnerUnknown,
    /// Its owner has no session (`ErrOwnerOffline`).
    #[error("the agent that owns this resource is not connected: agent {0}")]
    OwnerOffline(String),
    /// No confirmed manager is connected (`ErrNoConfirmedManager`).
    #[error("no confirmed Swarm manager is connected")]
    NoConfirmedManager,
    /// No manager is connected (`ErrNoManager`).
    #[error("no Swarm manager is connected")]
    NoManager,
    /// The scope is neither local nor swarm (`ErrUnroutableScope`).
    #[error("resource scope is not routable: network scope {}", runhold_protocol::go_text::quote(.0))]
    UnroutableScope(String),
}

/// The router (`dispatcher.Router`).
#[derive(Debug, Clone)]
pub struct Router<P> {
    presence: P,
}

impl<P: Presence> Router<P> {
    /// A router reading `presence` (`NewRouter`).
    pub const fn new(presence: P) -> Self {
        Self { presence }
    }

    /// Where a network removal goes (`Network`): a local network to its owner, a swarm one to the
    /// confirmed manager.
    ///
    /// # Errors
    ///
    /// [`RouteError`] when no agent can take it.
    pub fn network(&self, scope: &str, owner_agent_id: &str) -> Result<String, RouteError> {
        match scope {
            SCOPE_LOCAL => self.owner(owner_agent_id),
            SCOPE_SWARM => self.manager(),
            other => Err(RouteError::UnroutableScope(other.to_owned())),
        }
    }

    /// Where a volume removal goes (`Volume`): always its owning agent.
    ///
    /// # Errors
    ///
    /// [`RouteError`] when the owner is unknown or not connected.
    pub fn volume(&self, owner_agent_id: &str) -> Result<String, RouteError> {
        self.owner(owner_agent_id)
    }

    /// Where a Swarm object's removal goes (`SwarmObject`): the confirmed manager.
    ///
    /// # Errors
    ///
    /// [`RouteError::NoConfirmedManager`].
    pub fn swarm_object(&self) -> Result<String, RouteError> {
        self.manager()
    }

    /// Where a network read goes (`NetworkReader`): a local network to its owner, a swarm one to
    /// the leader claimant.
    ///
    /// # Errors
    ///
    /// [`RouteError`] when no agent can answer.
    pub fn network_reader(&self, scope: &str, owner_agent_id: &str) -> Result<String, RouteError> {
        match scope {
            SCOPE_LOCAL => self.owner(owner_agent_id),
            SCOPE_SWARM => self.swarm_reader(),
            other => Err(RouteError::UnroutableScope(other.to_owned())),
        }
    }

    /// Where a read only a manager can answer goes (`SwarmReader`): the connected leader
    /// claimant, confirmed or not.
    ///
    /// # Errors
    ///
    /// [`RouteError::NoManager`].
    pub fn swarm_reader(&self) -> Result<String, RouteError> {
        let agent_id = self
            .presence
            .cluster_leader_claim_agent_id()
            .ok_or(RouteError::NoManager)?;
        if self.presence.current_session_id(&agent_id).is_none() {
            return Err(RouteError::NoManager);
        }
        Ok(agent_id)
    }

    fn owner(&self, owner_agent_id: &str) -> Result<String, RouteError> {
        if owner_agent_id.is_empty() {
            return Err(RouteError::OwnerUnknown);
        }
        if self.presence.current_session_id(owner_agent_id).is_none() {
            return Err(RouteError::OwnerOffline(owner_agent_id.to_owned()));
        }
        Ok(owner_agent_id.to_owned())
    }

    fn manager(&self) -> Result<String, RouteError> {
        let agent_id = self
            .presence
            .cluster_authority_agent_id()
            .ok_or(RouteError::NoConfirmedManager)?;
        if self.presence.current_session_id(&agent_id).is_none() {
            return Err(RouteError::NoConfirmedManager);
        }
        Ok(agent_id)
    }
}
