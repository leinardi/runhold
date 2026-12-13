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

//! Runhold's own services among a digest refresh's targets (maintenance.md §10.14): which Swarm
//! service runs the controller, which run agents and which agents they run, and which containers
//! outside Swarm hold a Runhold process. Resolved at the start of each run from what each process
//! says it runs as and the inventory's container rows.

use std::collections::{BTreeMap, BTreeSet};

use runhold_protocol::selfid::SelfIdentity;
use sqlx::SqlitePool;

use crate::db::repo::agents::{AgentSelfIdentity, list_agent_self_identities};
use crate::db::repo::containers::{Container, get_container_by_id};
use crate::inventory::consumers::SessionSource;

/// Where the controller runs, among the targets.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum ControllerTarget {
    /// A Swarm service, by ID.
    Service(String),
    /// A container outside Swarm, by container ID.
    Container(String),
}

/// One agent a service runs, as it was when the run resolved it.
#[derive(Debug, Clone, PartialEq, Eq, serde::Serialize, serde::Deserialize)]
pub struct SelfAgent {
    /// The agent.
    pub agent_id: String,
    /// The container it runs in.
    pub container_id: String,
}

/// A Swarm service that runs agents.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AgentService {
    /// The service.
    pub service_id: String,
    /// The connected agents it runs, by agent ID.
    pub agents: Vec<SelfAgent>,
}

/// Runhold's own services, as one run resolved them.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct SelfTargets {
    /// Where the controller runs, when it runs in a container the inventory knows.
    pub controller: Option<ControllerTarget>,
    /// The Swarm services that run agents, by service ID.
    pub agent_services: Vec<AgentService>,
    /// The containers outside Swarm that hold a Runhold process, the controller's included: no
    /// Compose refresh may replace one.
    pub compose_self: BTreeSet<String>,
    /// Connected agents that did not say what they run as: they predate the field, so they
    /// predate the agent's own refusal to replace itself.
    pub unknown_agents: BTreeSet<String>,
    /// Connected agents that said what they run as: the only ones a Compose refresh may go to,
    /// since an agent that connected after the resolution was never judged.
    pub known_agents: BTreeSet<String>,
    /// Whether the controller runs in a container it could not name. It may then be a Compose
    /// container on any node, so no Compose refresh can be proven not to replace it.
    pub controller_unidentified: bool,
    /// Whether every connected agent and the controller were resolved. When not, the ordering
    /// covers only what was, and [`Self::notes`] say why.
    pub complete: bool,
    /// Why the resolution is incomplete, one sentence per process.
    pub notes: Vec<String>,
}

/// Why a Compose refresh is refused while [`SelfTargets::controller_unidentified`].
pub const CONTROLLER_UNIDENTIFIED: &str = "the controller could not identify the container it \
     runs in, so nothing proves this refresh would not replace it";

impl SelfTargets {
    /// Whether `service_id` runs the controller or an agent.
    #[must_use]
    pub fn is_swarm_self(&self, service_id: &str) -> bool {
        self.controller == Some(ControllerTarget::Service(service_id.to_owned()))
            || self
                .agent_services
                .iter()
                .any(|service| service.service_id == service_id)
    }

    /// Whether one of `container_ids` holds a Runhold process outside Swarm.
    #[must_use]
    pub fn holds_compose_self<'id>(
        &self,
        mut container_ids: impl Iterator<Item = &'id str>,
    ) -> bool {
        container_ids.any(|id| self.compose_self.contains(id))
    }
}

/// Resolves the run's own targets. An agent counts when it has a live session; with no session
/// source, when it is not offline.
///
/// # Errors
///
/// A failed query: the caller fails the run rather than refresh Runhold in an unknown order.
pub async fn resolve(
    db: &SqlitePool,
    sessions: Option<&dyn SessionSource>,
    controller: &SelfIdentity,
) -> Result<SelfTargets, sqlx::Error> {
    let agents: Vec<AgentSelfIdentity> = list_agent_self_identities(db)
        .await?
        .into_iter()
        .filter(|agent| match sessions {
            Some(sessions) => sessions.current_session_id(&agent.agent_id).is_some(),
            None => agent.status != "offline",
        })
        .collect();
    let mut rows = BTreeMap::new();
    let identities = agents
        .iter()
        .filter_map(|agent| SelfIdentity::from_column(agent.self_identity.as_deref()))
        .chain(std::iter::once(controller.clone()));
    for identity in identities {
        if let Some(id) = identity.container_id()
            && let Some(row) = get_container_by_id(db, id).await?
        {
            rows.insert(id.to_owned(), row);
        }
    }
    Ok(assemble(&agents, controller, &rows))
}

/// [`resolve`] over what it read: the connected agents, the controller's identity and the
/// container rows of every named container, by container ID.
fn assemble(
    agents: &[AgentSelfIdentity],
    controller: &SelfIdentity,
    rows: &BTreeMap<String, Container>,
) -> SelfTargets {
    let mut targets = SelfTargets {
        complete: true,
        ..SelfTargets::default()
    };
    let mut services: BTreeMap<String, Vec<SelfAgent>> = BTreeMap::new();
    for agent in agents {
        let who = format!("agent {}", agent.agent_id);
        if agent.self_identity.is_some() {
            targets.known_agents.insert(agent.agent_id.clone());
        }
        match SelfIdentity::from_column(agent.self_identity.as_deref()) {
            None => {
                targets.unknown_agents.insert(agent.agent_id.clone());
                targets.incomplete(format!("{who} did not say what it runs as"));
            }
            Some(SelfIdentity::Native) => {}
            Some(SelfIdentity::Undetermined) => {
                targets.incomplete(format!("{who} runs in a container it could not identify"));
            }
            Some(SelfIdentity::Unrecognized) => {
                targets.incomplete(format!(
                    "{who} runs as something this controller cannot read"
                ));
            }
            Some(SelfIdentity::Container { id }) => match place(rows, &id, Some(&agent.agent_id)) {
                Placement::Service(service_id) => {
                    services.entry(service_id).or_default().push(SelfAgent {
                        agent_id: agent.agent_id.clone(),
                        container_id: id,
                    });
                }
                Placement::Outside => {
                    targets.compose_self.insert(id);
                }
                Placement::Unknown => {
                    // Still refused by the agent itself; the controller just cannot name it.
                    targets.compose_self.insert(id);
                    targets.incomplete(format!(
                        "{who} runs in a container its own inventory does not list yet"
                    ));
                }
            },
        }
    }
    targets.agent_services = services
        .into_iter()
        .map(|(service_id, agents)| AgentService { service_id, agents })
        .collect();
    match controller {
        SelfIdentity::Native => {}
        SelfIdentity::Undetermined | SelfIdentity::Unrecognized => {
            targets.controller_unidentified = true;
            targets
                .incomplete("the controller runs in a container it could not identify".to_owned());
        }
        SelfIdentity::Container { id } => match place(rows, id, None) {
            Placement::Service(service_id) => {
                targets.controller = Some(ControllerTarget::Service(service_id));
            }
            Placement::Outside => {
                targets.compose_self.insert(id.clone());
                targets.controller = Some(ControllerTarget::Container(id.clone()));
            }
            Placement::Unknown => {
                targets.compose_self.insert(id.clone());
                targets.incomplete(
                    "the controller runs in a container not in inventory yet".to_owned(),
                );
            }
        },
    }
    targets
}

/// Where a named container is, by its inventory row.
enum Placement {
    /// A task of this Swarm service.
    Service(String),
    /// Outside Swarm: a Compose project's, or a plain container.
    Outside,
    /// Not in inventory.
    Unknown,
}

/// Where `container_id` is. An agent's claim counts only for a container that agent itself
/// reported: an agent runs on its own node, so a row from another agent means the claim names a
/// container it is not in, and believing it would let one agent make any service, the
/// controller's included, wait on a gate it can never pass.
fn place(
    rows: &BTreeMap<String, Container>,
    container_id: &str,
    claimant: Option<&str>,
) -> Placement {
    match rows.get(container_id) {
        None => Placement::Unknown,
        Some(row) if claimant.is_some_and(|agent| row.agent_id.as_deref() != Some(agent)) => {
            Placement::Unknown
        }
        Some(row) => match row.swarm_service_id.as_deref().filter(|id| !id.is_empty()) {
            Some(service_id) => Placement::Service(service_id.to_owned()),
            None => Placement::Outside,
        },
    }
}

impl SelfTargets {
    fn incomplete(&mut self, note: String) {
        self.complete = false;
        self.notes.push(note);
    }
}

#[cfg(test)]
mod tests;
