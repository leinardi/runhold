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

//! The full snapshot and the single-kind refreshes an event triggers.
//!
//! Each stamps its `collectedAt` before its first list, not after: the stamp is the start of the
//! observation window, so a change landing during a slow list shows up with a strictly later
//! stamp, and a stale list never claims a too-recent epoch that would out-prune a fresher write.
//!
//! Every payload claims completeness for each kind it lists: it is built only once that cycle's
//! lists all succeeded, a failure returning before anything is sent.

use std::collections::BTreeMap;

use runhold_docker::CallContext;
use runhold_protocol::wire::{InventoryKind, InventorySnapshotPayload, Message, NodeRecord};

use super::{CollectError, Collector, Identity, records};
use crate::outbound::Outbound;

/// Every kind in `kinds`, marked complete.
fn completeness(kinds: &[InventoryKind]) -> BTreeMap<InventoryKind, bool> {
    kinds.iter().map(|kind| (kind.clone(), true)).collect()
}

/// A payload authoritative for `kinds`, every list unset.
fn payload(
    collected_at: String,
    generation: i64,
    kinds: &[InventoryKind],
) -> InventorySnapshotPayload {
    InventorySnapshotPayload {
        collected_at,
        generation,
        completeness: completeness(kinds),
        kinds: Some(kinds.to_vec()),
        ..InventorySnapshotPayload::default()
    }
}

/// Go's `errors.Join`: the messages one per line.
fn joined(errors: &[String]) -> String {
    errors.join("\n")
}

impl Collector {
    /// Whether this manager observes itself as the raft leader, the authority the controller
    /// trusts for pruning cluster-wide kinds. Any failure, not finding its own ID included, is
    /// `false`: an agent that cannot prove its leadership never claims it.
    ///
    /// A caller collecting after this asks again once its lists are done and claims leadership
    /// only when both answers agree: leadership can change while the lists run, and a claim
    /// sampled only at the start would vouch for an absence this manager no longer has the
    /// standing to report. That narrows the race without closing it, which is why the hub does
    /// not take one claim as final either.
    async fn is_swarm_leader(&self, cx: &CallContext, node_id: &str) -> bool {
        match self.shared.docker.node_list(cx).await {
            Ok(nodes) => nodes
                .iter()
                .find(|node| node.node_id == node_id)
                .is_some_and(|node| node.manager_status == "leader"),
            Err(error) => {
                tracing::warn!(err = error, "swarm leader check failed");
                false
            }
        }
    }

    pub(super) async fn send_container_update(
        &self,
        cx: &CallContext,
        outbound: &Outbound,
    ) -> Result<(), CollectError> {
        let collected_at = self.snapshot_now();
        let Identity { node_id, .. } = self.identity().ok_or(CollectError::Unavailable)?;
        let containers = self
            .shared
            .docker
            .list_containers(cx)
            .await
            .map_err(|error| CollectError::List(format!("list containers: {error}")))?;
        let mut snapshot = payload(
            collected_at,
            self.next_generation(),
            &[InventoryKind::Container],
        );
        snapshot.containers = Some(
            containers
                .into_iter()
                .map(|info| records::container(info, &node_id))
                .collect(),
        );
        Ok(outbound.send(Message::InventorySnapshot(snapshot)).await?)
    }

    pub(super) async fn send_service_update(
        &self,
        cx: &CallContext,
        outbound: &Outbound,
    ) -> Result<(), CollectError> {
        let identity = self.identity().ok_or(CollectError::Unavailable)?;
        if !identity.manager {
            return Ok(());
        }
        let collected_at = self.snapshot_now();
        let leader_before = self.is_swarm_leader(cx, &identity.node_id).await;
        let services = self
            .shared
            .docker
            .list_services(cx)
            .await
            .map_err(|error| CollectError::List(format!("list services: {error}")))?;
        let is_leader = leader_before && self.is_swarm_leader(cx, &identity.node_id).await;
        let mut snapshot = payload(
            collected_at,
            self.next_generation(),
            &[InventoryKind::Service],
        );
        snapshot.is_leader = is_leader;
        snapshot.services = Some(services.into_iter().map(records::service).collect());
        Ok(outbound.send(Message::InventorySnapshot(snapshot)).await?)
    }

    /// Rides along an unrelated event's handling, so a failure is logged rather than returned.
    pub(super) async fn send_task_update_best_effort(&self, cx: &CallContext, outbound: &Outbound) {
        if let Err(error) = self.send_task_update(cx, outbound).await {
            tracing::warn!(err = %error, "task update failed");
        }
    }

    /// Tasks with the full service and node lists: the hub scrubs a task's service and node
    /// references against the same payload's lists, and tasks alone would look dangling.
    pub(super) async fn send_task_update(
        &self,
        cx: &CallContext,
        outbound: &Outbound,
    ) -> Result<(), CollectError> {
        let identity = self.identity().ok_or(CollectError::Unavailable)?;
        if !identity.manager {
            return Ok(());
        }
        // One stamp for all three lists, taken before any of them.
        let collected_at = self.snapshot_now();
        let leader_before = self.is_swarm_leader(cx, &identity.node_id).await;
        let docker = &self.shared.docker;
        let tasks = docker
            .list_tasks(cx)
            .await
            .map_err(|error| CollectError::List(format!("list tasks: {error}")))?;
        let services = docker
            .list_services(cx)
            .await
            .map_err(|error| CollectError::List(format!("list services: {error}")))?;
        let nodes = self
            .collect_nodes_at(cx, &collected_at, identity.manager)
            .await
            .map_err(|error| CollectError::List(format!("nodes: {error}")))?;
        let is_leader = leader_before && self.is_swarm_leader(cx, &identity.node_id).await;
        let mut snapshot = payload(
            collected_at,
            self.next_generation(),
            &[
                InventoryKind::Task,
                InventoryKind::Service,
                InventoryKind::Node,
            ],
        );
        snapshot.is_leader = is_leader;
        snapshot.tasks = Some(tasks.into_iter().map(records::task).collect());
        snapshot.services = Some(services.into_iter().map(records::service).collect());
        snapshot.nodes = nodes;
        Ok(outbound.send(Message::InventorySnapshot(snapshot)).await?)
    }

    /// This node's networks. A manager lists every swarm-scoped network in the cluster, so the
    /// confirmed leader's list is the one the controller prunes them by, and the leadership it
    /// reports must hold across the whole list; a worker never claims it, and does not ask.
    pub(super) async fn send_network_update(
        &self,
        cx: &CallContext,
        outbound: &Outbound,
    ) -> Result<(), CollectError> {
        let identity = self.identity().ok_or(CollectError::Unavailable)?;
        let collected_at = self.snapshot_now();
        let leader_before = identity.manager && self.is_swarm_leader(cx, &identity.node_id).await;
        let networks = self
            .shared
            .docker
            .list_networks(cx)
            .await
            .map_err(|error| CollectError::List(format!("list networks: {error}")))?;
        let is_leader = leader_before && self.is_swarm_leader(cx, &identity.node_id).await;
        let mut snapshot = payload(
            collected_at,
            self.next_generation(),
            &[InventoryKind::Network],
        );
        snapshot.is_leader = is_leader;
        snapshot.networks = Some(networks.into_iter().map(records::network).collect());
        Ok(outbound.send(Message::InventorySnapshot(snapshot)).await?)
    }

    pub(super) async fn send_volume_update(
        &self,
        cx: &CallContext,
        outbound: &Outbound,
    ) -> Result<(), CollectError> {
        let collected_at = self.snapshot_now();
        let volumes = self
            .shared
            .docker
            .list_volumes(cx)
            .await
            .map_err(|error| CollectError::List(format!("list volumes: {error}")))?;
        let mut snapshot = payload(
            collected_at,
            self.next_generation(),
            &[InventoryKind::Volume],
        );
        snapshot.volumes = Some(volumes.into_iter().map(records::volume).collect());
        Ok(outbound.send(Message::InventorySnapshot(snapshot)).await?)
    }

    /// Every kind this node can vouch for, or why not: never an empty snapshot while the daemon
    /// is unreachable, which would prune every row on the controller. The one identity read is
    /// what every kind claimed, node listed and container stamped follows from.
    pub(super) async fn build_full_snapshot(
        &self,
        cx: &CallContext,
    ) -> Result<InventorySnapshotPayload, CollectError> {
        let identity = self.identity().ok_or(CollectError::Unavailable)?;
        let (collected_at, generation) = (self.snapshot_now(), self.next_generation());
        let mut kinds = vec![
            InventoryKind::Container,
            InventoryKind::Network,
            InventoryKind::Volume,
        ];
        let mut leader_before = false;
        if identity.manager {
            leader_before = self.is_swarm_leader(cx, &identity.node_id).await;
            // Node is a manager kind, not a base one: a worker has no node list, and claiming
            // the kind would make its empty list read as "no nodes".
            kinds.extend([
                InventoryKind::Node,
                InventoryKind::Service,
                InventoryKind::Task,
                InventoryKind::Config,
                InventoryKind::Secret,
            ]);
        }
        let mut snapshot = payload(collected_at, generation, &kinds);
        let mut errors = Vec::new();
        let docker = &self.shared.docker;
        match self
            .collect_nodes_at(cx, &snapshot.collected_at, identity.manager)
            .await
        {
            Ok(nodes) => snapshot.nodes = nodes,
            Err(error) => errors.push(format!("nodes: {error}")),
        }
        match docker.list_containers(cx).await {
            Ok(containers) => {
                snapshot.containers = Some(
                    containers
                        .into_iter()
                        .map(|info| records::container(info, &identity.node_id))
                        .collect(),
                );
            }
            Err(error) => errors.push(format!("containers: {error}")),
        }
        match docker.list_networks(cx).await {
            Ok(networks) => {
                snapshot.networks = Some(networks.into_iter().map(records::network).collect());
            }
            Err(error) => errors.push(format!("networks: {error}")),
        }
        match docker.list_volumes(cx).await {
            Ok(volumes) => {
                snapshot.volumes = Some(volumes.into_iter().map(records::volume).collect());
            }
            Err(error) => errors.push(format!("volumes: {error}")),
        }
        if identity.manager {
            self.collect_manager_resources(cx, &mut snapshot, &mut errors)
                .await;
            snapshot.is_leader = leader_before && self.is_swarm_leader(cx, &identity.node_id).await;
        }
        if errors.is_empty() {
            Ok(snapshot)
        } else {
            Err(CollectError::Build(joined(&errors)))
        }
    }

    /// The nodes, for a manager; `None` for a worker, which cannot list them.
    async fn collect_nodes_at(
        &self,
        cx: &CallContext,
        collected_at: &str,
        manager: bool,
    ) -> Result<Option<Vec<NodeRecord>>, String> {
        if !manager {
            return Ok(None);
        }
        let nodes = self
            .shared
            .docker
            .node_list(cx)
            .await
            .map_err(|error| format!("node list: {error}"))?;
        Ok(Some(
            nodes
                .into_iter()
                .map(|info| records::node(info, collected_at))
                .collect(),
        ))
    }

    async fn collect_manager_resources(
        &self,
        cx: &CallContext,
        snapshot: &mut InventorySnapshotPayload,
        errors: &mut Vec<String>,
    ) {
        let docker = &self.shared.docker;
        match docker.list_services(cx).await {
            Ok(services) => {
                snapshot.services = Some(services.into_iter().map(records::service).collect());
            }
            Err(error) => errors.push(format!("services: {error}")),
        }
        match docker.list_tasks(cx).await {
            Ok(tasks) => snapshot.tasks = Some(tasks.into_iter().map(records::task).collect()),
            Err(error) => errors.push(format!("tasks: {error}")),
        }
        match docker.list_configs(cx).await {
            Ok(configs) => {
                snapshot.configs = Some(configs.into_iter().map(records::config).collect());
            }
            Err(error) => errors.push(format!("configs: {error}")),
        }
        match docker.list_secrets(cx).await {
            Ok(secrets) => {
                snapshot.secrets = Some(secrets.into_iter().map(records::secret).collect());
            }
            Err(error) => errors.push(format!("secrets: {error}")),
        }
    }
}
