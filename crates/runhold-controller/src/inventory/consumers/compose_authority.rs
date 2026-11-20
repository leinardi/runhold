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

//! The declared Compose project model (`composeauthority.go`): what each node's configured
//! projects declare, kept only for the agents whose statement may be relied on now.
//!
//! A project an agent has not configured is absent, and absence is deliberately not an answer:
//! `compose_projects` is the authoritative gate (docs/features/environments.md §3.2), so an
//! unconfigured project is one Runhold was never told about rather than one that is gone.

use std::collections::{HashMap, HashSet};

use super::{Projector, ReportedSet};
use crate::db::repo::agents::{self, Agent, AgentError};
use crate::db::repo::compose_declarations::{self, Coverage, DeclarationError, ProjectDeclaration};

#[cfg(test)]
mod tests;

/// One configured Compose project (`ComposeProjectRef`). The agent is part of the identity: two
/// nodes each running a project called `media` run two unrelated projects.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub struct ProjectRef {
    /// The declaring agent.
    pub agent_id: String,
    /// The project.
    pub project: String,
}

/// What the fleet's configured Compose projects declare, restricted to the agents whose latest
/// declaration envelope is complete, current-session and fresh (`ComposeAuthority`): anything
/// less cannot tell "this project no longer declares that service" from "we could not ask".
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ComposeAuthority {
    declared_services: HashMap<ProjectRef, HashSet<String>>,
}

/// The three row sets the authority is built from (`ComposeAuthorityRows`).
#[derive(Debug, Clone, Default)]
pub struct Rows {
    /// Every agent, for its status.
    pub agents: Vec<Agent>,
    /// Every configured project's declaration.
    pub declarations: Vec<ProjectDeclaration>,
    /// Each agent's last declaration envelope.
    pub coverage: Vec<Coverage>,
}

/// Why the rows could not be read; the texts are Go's wrappings.
#[derive(Debug, thiserror::Error)]
pub enum LoadError {
    /// The read transaction could not be opened or closed.
    #[error("{0} compose authority transaction: {1}")]
    Transaction(&'static str, #[source] sqlx::Error),
    /// The declarations could not be read.
    #[error("list compose declarations: {0}")]
    Declarations(#[source] DeclarationError),
    /// The coverage could not be read.
    #[error("list compose declaration coverage: {0}")]
    Coverage(#[source] sqlx::Error),
    /// The agents could not be read.
    #[error("list agents: {0}")]
    Agents(#[source] AgentError),
}

impl ComposeAuthority {
    /// Whether a Compose container is provably a leftover (`OrphanedComposeContainer`): its
    /// project is configured on the node it runs on, that node's declarations are current, and the
    /// project does not declare its service.
    ///
    /// Everything else answers false, because everything else is a guess: an unconfigured
    /// project, an unusable envelope, and a project declaring no services at all (a Compose file
    /// with none is not valid, so an empty set means the acquisition produced something
    /// unexpected). A missing badge understates what Runhold knows; a wrong one tells an operator
    /// to delete containers a deployment still owns. Both Compose labels are required: the
    /// project label alone can be set by anything.
    #[must_use]
    pub fn orphaned_compose_container(&self, agent_id: &str, project: &str, service: &str) -> bool {
        if agent_id.is_empty() || project.is_empty() || service.is_empty() {
            return false;
        }
        let key = ProjectRef {
            agent_id: agent_id.to_owned(),
            project: project.to_owned(),
        };
        match self.declared_services.get(&key) {
            Some(declared) if !declared.is_empty() => !declared.contains(service),
            Some(_) | None => false,
        }
    }
}

impl Projector {
    /// Reads the declared project model and decides, per agent, whether it may be relied on
    /// (`ComposeAuthority`).
    ///
    /// # Errors
    ///
    /// [`LoadError`] when the rows cannot be read.
    pub async fn compose_authority(&self) -> Result<ComposeAuthority, LoadError> {
        let rows = self.load_compose_authority_rows().await?;
        Ok(self.build_compose_authority(&rows))
    }

    /// Decides the same from rows the caller already has (`BuildComposeAuthority`); the
    /// freshness clauses stay the projector's.
    #[must_use]
    pub fn build_compose_authority(&self, rows: &Rows) -> ComposeAuthority {
        let now = self.clock.now();
        let status_by_agent: HashMap<&str, &str> = rows
            .agents
            .iter()
            .map(|agent| (agent.agent_id.as_str(), agent.status.as_str()))
            .collect();
        let usable: HashMap<&str, bool> = rows
            .coverage
            .iter()
            .map(|row| {
                let report = ReportedSet {
                    agent_id: &row.agent_id,
                    session_id: &row.session_id,
                    complete: row.complete,
                    collected_at: &row.collected_at,
                };
                let status = status_by_agent
                    .get(row.agent_id.as_str())
                    .copied()
                    .unwrap_or_default();
                (
                    row.agent_id.as_str(),
                    self.report_usable(&report, status, now),
                )
            })
            .collect();
        let declared_services = rows
            .declarations
            .iter()
            .filter(|declaration| {
                usable
                    .get(declaration.agent_id.as_str())
                    .copied()
                    .unwrap_or(false)
            })
            .map(|declaration| {
                let key = ProjectRef {
                    agent_id: declaration.agent_id.clone(),
                    project: declaration.project.clone(),
                };
                (key, declaration.services.iter().cloned().collect())
            })
            .collect();
        ComposeAuthority { declared_services }
    }

    /// The three sets, read inside one read transaction (`loadComposeAuthorityRows`): a
    /// declaration set and the coverage row that says whether it is whole must come from one
    /// state of the world.
    async fn load_compose_authority_rows(&self) -> Result<Rows, LoadError> {
        let mut read = self
            .db
            .begin()
            .await
            .map_err(|error| LoadError::Transaction("begin", error))?;
        let declarations = compose_declarations::list_project_declarations(&mut *read)
            .await
            .map_err(LoadError::Declarations)?;
        let coverage = compose_declarations::list_coverage(&mut *read)
            .await
            .map_err(LoadError::Coverage)?;
        let agents = agents::list_agents(&mut *read)
            .await
            .map_err(LoadError::Agents)?;
        read.rollback()
            .await
            .map_err(|error| LoadError::Transaction("close", error))?;
        Ok(Rows {
            agents,
            declarations,
            coverage,
        })
    }
}
