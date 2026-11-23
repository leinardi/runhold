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

//! What each job would act on right now (`targets.go`), and the selectors a run's discovery
//! applies (`discovery.go`'s filters).

#[cfg(test)]
mod tests;

use std::collections::{BTreeMap, HashMap, HashSet};

use runhold_protocol::labels::{decode_json, decode_null_json};

use super::jobs::{JobDefinition, matches_labels};
use super::model::JobType;
use super::runner::Runner;
use super::scan::{compose_targets, scan_workloads};
use crate::db::repo::agents::{Agent, AgentError, list_agents};
use crate::db::repo::containers::{Container, ListFilter, list_containers};
use crate::db::repo::nodes::{Node, list_nodes};
use crate::db::repo::services::{Service, list_services};
use crate::db::repo::tasks::list_service_task_node_ids;

/// A node with no agent enrolled at all, apart from one whose agent is offline (`AgentStateNone`).
pub const AGENT_STATE_NONE: &str = "none";

/// One node a job would target, with its agent's reachability (`JobTargetNode`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct JobTargetNode {
    /// The Swarm node, empty for a host that is none.
    pub node_id: String,
    /// The agent that stands for the host when `node_id` is empty.
    pub agent_id: String,
    /// Its hostname.
    pub hostname: String,
    /// `agents.status`, or [`AGENT_STATE_NONE`].
    pub agent_state: String,
}

/// What a job would act on (`JobTargets`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct JobTargets {
    /// The nodes it reaches.
    pub nodes: Vec<JobTargetNode>,
    /// The workloads a digest refresh or a scan would evaluate; `None` for a prune.
    pub workload_count: Option<usize>,
}

/// Why the targets could not be resolved.
#[derive(Debug, thiserror::Error)]
pub enum TargetsError {
    /// A table could not be read (`list nodes: %w` and the like).
    #[error("list {table}: {source}")]
    List {
        /// What was listed.
        table: &'static str,
        /// Why.
        source: sqlx::Error,
    },
    /// The agents could not be read.
    #[error("list agents: {0}")]
    Agents(#[source] AgentError),
}

fn listing(table: &'static str) -> impl FnOnce(sqlx::Error) -> TargetsError {
    move |source| TargetsError::List { table, source }
}

impl Runner {
    /// Every configured job's current targets, by name (`ResolveJobTargets`), from one read of
    /// each table whatever the number of jobs. A failed read fails the call: answering with no
    /// agents would report the whole fleet unreachable.
    ///
    /// # Errors
    ///
    /// [`TargetsError`] for the first read that failed.
    pub async fn resolve_job_targets(&self) -> Result<HashMap<String, JobTargets>, TargetsError> {
        let db = self.db();
        let nodes = list_nodes(db).await.map_err(listing("nodes"))?;
        let services = list_services(db).await.map_err(listing("services"))?;
        // Only when some job acts on containers: a deployment with none should not pay for a
        // container-table scan to be told so.
        let containers = if self.jobs().any(acts_on_containers) {
            list_containers(db, ListFilter::All)
                .await
                .map_err(listing("containers"))?
        } else {
            Vec::new()
        };
        // Where Swarm runs a scan's services, which a service row does not say.
        let task_nodes = if self.jobs().any(|job| job.job_type == JobType::Scan) {
            list_service_task_node_ids(db)
                .await
                .map_err(listing("service task nodes"))?
        } else {
            Vec::new()
        };
        let agents = list_agents(db).await.map_err(TargetsError::Agents)?;
        let fleet = Fleet::new(&nodes, &agents);
        Ok(self
            .jobs()
            .map(|job| {
                let targets = match job.job_type {
                    JobType::Scan => fleet.scan_targets(services.len(), &task_nodes, &containers),
                    JobType::Prune => JobTargets {
                        nodes: fleet.node_targets(filter_prune_targets(nodes.clone(), job).iter()),
                        workload_count: None,
                    },
                    JobType::DigestRefresh => {
                        fleet.digest_refresh_targets(job, &services, &containers)
                    }
                };
                (job.name.to_owned(), targets)
            })
            .collect())
    }
}

/// Whether a job acts on workloads that are no Swarm services: a scan, or a digest refresh with
/// Compose enabled.
fn acts_on_containers(job: &JobDefinition) -> bool {
    job.job_type == JobType::Scan
        || job.job_type == JobType::DigestRefresh && job.targets.compose_containers.enabled
}

/// The fleet's nodes and agents, indexed once.
struct Fleet<'rows> {
    nodes: &'rows [Node],
    agents: HashMap<&'rows str, &'rows Agent>,
    node_by_agent: HashMap<&'rows str, &'rows Node>,
}

impl<'rows> Fleet<'rows> {
    fn new(nodes: &'rows [Node], agents: &'rows [Agent]) -> Self {
        Self {
            nodes,
            agents: agents
                .iter()
                .map(|agent| (agent.agent_id.as_str(), agent))
                .collect(),
            node_by_agent: nodes
                .iter()
                .filter_map(|node| node.agent_id.as_deref().map(|agent| (agent, node)))
                .collect(),
        }
    }

    fn agent_status(&self, agent_id: &str) -> Option<&str> {
        self.agents.get(agent_id).map(|agent| agent.status.as_str())
    }

    /// A node's agent state (`resolveAgentState`).
    fn agent_state(&self, node: &Node) -> String {
        node.agent_id
            .as_deref()
            .and_then(|agent| self.agent_status(agent))
            .unwrap_or(AGENT_STATE_NONE)
            .to_owned()
    }

    fn node_target(&self, node: &Node) -> JobTargetNode {
        JobTargetNode {
            node_id: node.node_id.clone(),
            agent_id: String::new(),
            hostname: node.hostname.clone(),
            agent_state: self.agent_state(node),
        }
    }

    /// `pruneTargetNodes`.
    fn node_targets<'node>(&self, nodes: impl Iterator<Item = &'node Node>) -> Vec<JobTargetNode> {
        nodes.map(|node| self.node_target(node)).collect()
    }

    /// What a scan would check (`scanTargets`): every service and every other workload, on the
    /// nodes holding a service task, then on the hosts of the other workloads.
    fn scan_targets(
        &self,
        service_count: usize,
        task_nodes: &[String],
        containers: &[Container],
    ) -> JobTargets {
        let workloads = scan_workloads(containers);
        let holding: HashSet<&str> = task_nodes.iter().map(String::as_str).collect();
        let mut targets = Targets::default();
        targets.extend(
            self.node_targets(
                self.nodes
                    .iter()
                    .filter(|node| holding.contains(node.node_id.as_str())),
            ),
        );
        targets.extend(
            self.agent_targets(workloads.iter().map(|workload| workload.agent_id.as_str())),
        );
        JobTargets {
            nodes: targets.nodes,
            workload_count: Some(service_count + workloads.len()),
        }
    }

    /// What a digest refresh would act on, from the kinds it enables (`digestRefreshTargets`).
    fn digest_refresh_targets(
        &self,
        job: &JobDefinition,
        services: &[Service],
        containers: &[Container],
    ) -> JobTargets {
        let mut targets = Targets::default();
        let mut workloads = 0;
        if job.targets.swarm_services.enabled {
            let in_scope = filter_digest_refresh_targets(services.to_vec(), job);
            workloads += in_scope.len();
            targets.extend(self.service_targets(&in_scope));
        }
        if job.targets.compose_containers.enabled {
            let selector = &job.targets.compose_containers;
            let in_scope: Vec<String> = compose_targets(containers)
                .into_iter()
                .filter(|target| {
                    matches_labels(
                        &decode_json(&target.labels).unwrap_or_default(),
                        &selector.include_labels,
                        &selector.exclude_labels,
                    )
                })
                .map(|target| target.agent_id)
                .collect();
            workloads += in_scope.len();
            targets.extend(self.agent_targets(in_scope.iter().map(String::as_str)));
        }
        JobTargets {
            nodes: targets.nodes,
            workload_count: Some(workloads),
        }
    }

    /// The nodes the given agents' workloads run on, one per workload (`agentTargetNodes`); an
    /// agent with no node row (a standalone Docker host) stands for its host.
    fn agent_targets<'agent>(
        &self,
        agent_ids: impl Iterator<Item = &'agent str>,
    ) -> Vec<JobTargetNode> {
        agent_ids
            .filter_map(|agent_id| {
                if let Some(node) = self.node_by_agent.get(agent_id) {
                    return Some(self.node_target(node));
                }
                let agent = self.agents.get(agent_id)?;
                Some(JobTargetNode {
                    node_id: String::new(),
                    agent_id: agent.agent_id.clone(),
                    hostname: agent.hostname.clone(),
                    agent_state: agent.status.clone(),
                })
            })
            .collect()
    }

    /// The node of each service's agent, once each (`digestRefreshTargetNodes`).
    fn service_targets(&self, services: &[Service]) -> Vec<JobTargetNode> {
        let mut seen = HashSet::new();
        services
            .iter()
            .filter_map(|service| self.node_by_agent.get(service.agent_id.as_deref()?))
            .filter(|node| seen.insert(node.node_id.as_str()))
            .map(|node| self.node_target(node))
            .collect()
    }
}

/// A job's nodes, each once (`appendTargetNodes`), keyed apart by kind: an agent ID and a node ID
/// are different names, and a collision between them would drop a real target.
#[derive(Default)]
struct Targets {
    nodes: Vec<JobTargetNode>,
    seen: HashSet<String>,
}

impl Targets {
    fn extend(&mut self, more: Vec<JobTargetNode>) {
        for node in more {
            let key = if node.node_id.is_empty() {
                format!("agent:{}", node.agent_id)
            } else {
                format!("node:{}", node.node_id)
            };
            if self.seen.insert(key) {
                self.nodes.push(node);
            }
        }
    }
}

/// The services a digest-refresh job selects (`filterDigestRefreshTargets`); a scan takes every
/// one, and so does a refresh with no label filter: scheduled refresh is opt-out.
#[must_use]
pub fn filter_digest_refresh_targets(services: Vec<Service>, job: &JobDefinition) -> Vec<Service> {
    let selector = &job.targets.swarm_services;
    if job.job_type != JobType::DigestRefresh
        || selector.include_labels.is_empty() && selector.exclude_labels.is_empty()
    {
        return services;
    }
    services
        .into_iter()
        .filter(|service| {
            selected(
                service.labels.as_deref(),
                &selector.include_labels,
                &selector.exclude_labels,
            )
        })
        .collect()
}

/// The nodes a prune job selects (`filterPruneTargets`): its node list unless it is "all", then
/// its node-label filters.
#[must_use]
pub fn filter_prune_targets(nodes: Vec<Node>, job: &JobDefinition) -> Vec<Node> {
    let targets = &job.prune_targets;
    let by_id: Vec<Node> = if targets.is_all() {
        nodes
    } else {
        let wanted: HashSet<&str> = targets.nodes.iter().map(String::as_str).collect();
        nodes
            .into_iter()
            .filter(|node| wanted.contains(node.node_id.as_str()))
            .collect()
    };
    if targets.include_labels.is_empty() && targets.exclude_labels.is_empty() {
        return by_id;
    }
    by_id
        .into_iter()
        .filter(|node| {
            selected(
                node.labels.as_deref(),
                &targets.include_labels,
                &targets.exclude_labels,
            )
        })
        .collect()
}

fn selected(
    labels: Option<&str>,
    include: &BTreeMap<String, String>,
    exclude: &BTreeMap<String, String>,
) -> bool {
    matches_labels(
        &decode_null_json(labels).unwrap_or_default(),
        include,
        exclude,
    )
}
