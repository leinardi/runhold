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

//! Everything one projection reads, loaded once inside one read transaction (`snapshot.go`):
//! sequential reads are not snapshot-consistent, and an inventory landing between two of them
//! could count a container against a network the same pass calls unused.

use std::collections::{HashMap, HashSet};

use sqlx::SqlitePool;

use crate::db::repo::agent_node_bindings::{self, AgentNodeBinding, STATE_SWARM_NODE};
use crate::db::repo::agents::{self, Agent, AgentError};
use crate::db::repo::compose_declarations::{
    self, Coverage as DeclarationCoverage, DeclarationError, ProjectDeclaration,
};
use crate::db::repo::containers::{self, Container, ListFilter};
use crate::db::repo::inventory_coverage::{self, InventoryCoverage};
use crate::db::repo::networks::{self, Network};
use crate::db::repo::nodes::{self, Node};
use crate::db::repo::services::{self, Service};
use crate::db::repo::volumes::{self, Volume};
use crate::db::repo::{configs, resource_tombstones, secrets};

/// The `resource_tombstones` kind of a service, the only consumer that can be tombstoned
/// (`tombstoneKindService`): containers are pruned outright.
const TOMBSTONE_KIND_SERVICE: &str = "service";

/// Why the rows could not be read; the texts are Go's wrappings.
#[derive(Debug, thiserror::Error)]
pub enum LoadError {
    /// The read transaction could not be opened or closed.
    #[error("{0} consumer projection transaction: {1}")]
    Transaction(&'static str, #[source] sqlx::Error),
    /// The declarations could not be read.
    #[error("list compose declarations: {0}")]
    Declarations(#[source] DeclarationError),
    /// The agents could not be read.
    #[error("list agents: {0}")]
    Agents(#[source] AgentError),
    /// Any other table could not be read: `list nodes`, `list bindings`, and the rest.
    #[error("{0}: {1}")]
    Query(&'static str, #[source] sqlx::Error),
}

/// A name lookup that only means something within one agent: a network name is unique per engine,
/// not across a fleet (`agentName`).
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub(super) struct AgentName {
    pub(super) agent_id: String,
    pub(super) name: String,
}

/// The rows, and the lookups derived from them (`snapshot`).
#[derive(Debug, Default)]
pub(super) struct Snapshot {
    pub(super) agents: Vec<Agent>,
    pub(super) nodes: Vec<Node>,
    pub(super) bindings: Vec<AgentNodeBinding>,
    pub(super) coverage_rows: Vec<InventoryCoverage>,
    /// What each agent's configured Compose projects declare, and whether that statement was
    /// whole, read in the same transaction as the resources they are matched against.
    pub(super) compose_declarations: Vec<ProjectDeclaration>,
    pub(super) compose_coverage: Vec<DeclarationCoverage>,
    pub(super) containers: Vec<Container>,
    pub(super) services: Vec<Service>,
    pub(super) volumes: Vec<Volume>,
    pub(super) networks: Vec<Network>,
    /// The config and secret IDs in their listing order, so a projection's output is
    /// deterministic.
    pub(super) config_ids: Vec<String>,
    pub(super) secret_ids: Vec<String>,
    /// The three ways a declared reference names a network: by ID, by name, by name on one agent.
    pub(super) network_by_id: HashSet<String>,
    pub(super) network_ids_by_name: HashMap<String, Vec<String>>,
    pub(super) network_ids_by_agent_name: HashMap<AgentName, Vec<String>>,
    /// A config or secret reference that arrived carrying only a name.
    pub(super) config_id_by_name: HashMap<String, String>,
    pub(super) secret_id_by_name: HashMap<String, String>,
    /// The `swarm_node` bindings in both directions, for the coverage requirement set.
    pub(super) agent_for_node: HashMap<String, String>,
    pub(super) node_for_agent: HashMap<String, String>,
    /// Whether a node a confirmed leader still vouches for exists: retained rows of departed
    /// nodes prove nothing about the present.
    pub(super) member_node_present: bool,
    /// The services the controller has concluded no longer exist; their declarations sustain
    /// nothing.
    pub(super) tombstoned_services: HashSet<String>,
}

/// Whether a confirmed leader's latest list still names the node (`Node.IsCurrentMember`).
pub(super) const fn is_current_member(node: &Node) -> bool {
    node.membership_confirmed_at.is_some() && node.removed_at.is_none()
}

impl Snapshot {
    /// Reads every table the projection needs inside one read transaction (`loadSnapshot`).
    pub(super) async fn load(db: &SqlitePool) -> Result<Self, LoadError> {
        let mut read = db
            .begin()
            .await
            .map_err(|error| LoadError::Transaction("begin", error))?;
        let query = |what| move |error| LoadError::Query(what, error);
        let compose_declarations = compose_declarations::list_project_declarations(&mut *read)
            .await
            .map_err(LoadError::Declarations)?;
        let compose_coverage = compose_declarations::list_coverage(&mut *read)
            .await
            .map_err(query("list compose declaration coverage"))?;
        let agents = agents::list_agents(&mut *read)
            .await
            .map_err(LoadError::Agents)?;
        let nodes = nodes::list_nodes(&mut *read)
            .await
            .map_err(query("list nodes"))?;
        let bindings = agent_node_bindings::list_agent_node_bindings(&mut *read)
            .await
            .map_err(query("list bindings"))?;
        let coverage_rows = inventory_coverage::list_inventory_coverage(&mut *read)
            .await
            .map_err(query("list inventory coverage"))?;
        let containers = containers::list_containers(&mut *read, ListFilter::All)
            .await
            .map_err(query("list containers"))?;
        let services = services::list_services(&mut *read)
            .await
            .map_err(query("list services"))?;
        let volumes = volumes::list_volumes(&mut *read)
            .await
            .map_err(query("list volumes"))?;
        let networks = networks::list_networks(&mut *read)
            .await
            .map_err(query("list networks"))?;
        let configs = configs::list_configs(&mut *read)
            .await
            .map_err(query("list configs"))?;
        let secrets = secrets::list_secrets(&mut *read)
            .await
            .map_err(query("list secrets"))?;
        let tombstoned_services = resource_tombstones::list_resource_tombstones_by_kind(
            &mut *read,
            TOMBSTONE_KIND_SERVICE,
        )
        .await
        .map_err(query("list service tombstones"))?;
        read.rollback()
            .await
            .map_err(|error| LoadError::Transaction("close", error))?;
        let mut snapshot = Self {
            agents,
            nodes,
            bindings,
            coverage_rows,
            compose_declarations,
            compose_coverage,
            containers,
            services,
            volumes,
            networks,
            config_ids: configs.iter().map(|row| row.config_id.clone()).collect(),
            secret_ids: secrets.iter().map(|row| row.secret_id.clone()).collect(),
            config_id_by_name: configs
                .into_iter()
                .map(|row| (row.name, row.config_id))
                .collect(),
            secret_id_by_name: secrets
                .into_iter()
                .map(|row| (row.name, row.secret_id))
                .collect(),
            tombstoned_services,
            ..Self::default()
        };
        snapshot.index();
        Ok(snapshot)
    }

    /// Derives the lookups the projection walks (`index`).
    fn index(&mut self) {
        for network in &self.networks {
            self.network_by_id.insert(network.network_id.clone());
            self.network_ids_by_name
                .entry(network.name.clone())
                .or_default()
                .push(network.network_id.clone());
            let key = AgentName {
                agent_id: network.agent_id.clone().unwrap_or_default(),
                name: network.name.clone(),
            };
            self.network_ids_by_agent_name
                .entry(key)
                .or_default()
                .push(network.network_id.clone());
        }
        for binding in &self.bindings {
            let Some(node_id) = &binding.node_id else {
                continue;
            };
            if binding.state != STATE_SWARM_NODE {
                continue;
            }
            self.agent_for_node
                .insert(node_id.clone(), binding.agent_id.clone());
            self.node_for_agent
                .insert(binding.agent_id.clone(), node_id.clone());
        }
        self.member_node_present = self.nodes.iter().any(is_current_member);
    }

    /// Every binding by agent, of any state, for the Swarm presence determination, which has to
    /// tell an absent binding from a definitive `non_swarm` one (`bindingByAgent`).
    pub(super) fn binding_of(&self, agent_id: &str) -> Option<&AgentNodeBinding> {
        self.bindings
            .iter()
            .rev()
            .find(|binding| binding.agent_id == agent_id)
    }
}
