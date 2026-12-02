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

//! The condition flags of a container (`containerFlags`) and the lookups they read
//! (`containerLookups`): the badges of `docs/features/ui/visual/badges.md` that apply to
//! a container record. Image drift and rollback belong to the owning Swarm service.

use std::collections::HashMap;

use super::Handler;
use crate::db::repo::agents::{self, AgentError};
use crate::db::repo::containers::Container;
use crate::db::repo::tasks::{self, TaskState};
use crate::inventory::consumers::compose_authority::{ComposeAuthority, LoadError};

/// The status of an agent whose containers carry the `agent-offline` flag.
const AGENT_OFFLINE: &str = "offline";

/// The cross-container state the flags read (`containerLookups`).
#[derive(Debug, Default)]
pub(super) struct Lookups {
    /// Each agent's status.
    agent_status_by_id: HashMap<String, String>,
    /// What each node's configured Compose projects declare; `None` without a declaration
    /// authority, which suppresses the orphan flag rather than falling back to a guess.
    compose_authority: Option<ComposeAuthority>,
    /// Each Swarm task's states.
    pub(super) task_states: HashMap<String, TaskState>,
}

/// Why the lookups could not be read; the texts are Go's wrappings.
#[derive(Debug, thiserror::Error)]
pub(super) enum LookupError {
    /// The agents could not be read.
    #[error("list agents: {0}")]
    Agents(#[source] AgentError),
    /// The task states could not be read.
    #[error("list task states: {0}")]
    TaskStates(#[source] sqlx::Error),
    /// The declared Compose project model could not be read.
    #[error("load compose project authority: {0}")]
    ComposeAuthority(#[source] LoadError),
}

impl Handler {
    /// Builds the lookups the flags read (`loadContainerLookups`).
    pub(super) async fn lookups(&self) -> Result<Lookups, LookupError> {
        let agent_status_by_id = agents::list_agents(&self.db)
            .await
            .map_err(LookupError::Agents)?
            .into_iter()
            .map(|agent| (agent.agent_id, agent.status))
            .collect();
        let task_states = tasks::task_states_by_id(&self.db)
            .await
            .map_err(LookupError::TaskStates)?;
        let compose_authority = match &self.projector {
            Some(projector) => Some(
                projector
                    .compose_authority()
                    .await
                    .map_err(LookupError::ComposeAuthority)?,
            ),
            None => None,
        };
        Ok(Lookups {
            agent_status_by_id,
            compose_authority,
            task_states,
        })
    }
}

/// Whether a container is a leftover of a Compose project (`isOrphanedComposeContainer`): the
/// declared project model decides, never the container's own state, which a deliberately stopped
/// project would otherwise turn into a whole project of orphans.
fn is_orphaned_compose_container(row: &Container, lookups: &Lookups) -> bool {
    lookups.compose_authority.as_ref().is_some_and(|authority| {
        authority.orphaned_compose_container(
            row.agent_id.as_deref().unwrap_or_default(),
            row.compose_project.as_deref().unwrap_or_default(),
            row.compose_service.as_deref().unwrap_or_default(),
        )
    })
}

/// The container's condition badges, in Go's order (`containerFlags`).
pub(super) fn container_flags(row: &Container, lookups: &Lookups) -> Vec<&'static str> {
    let mut flags = Vec::new();
    if is_orphaned_compose_container(row, lookups) {
        flags.push("orphaned-compose-container");
    }
    let offline = row.agent_id.as_ref().is_some_and(|agent_id| {
        lookups.agent_status_by_id.get(agent_id).map(String::as_str) == Some(AGENT_OFFLINE)
    });
    if offline {
        flags.push("agent-offline");
    }
    flags
}
