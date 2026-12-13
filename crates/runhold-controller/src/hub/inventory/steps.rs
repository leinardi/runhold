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

//! A snapshot's steps (`snapshotSteps`), in foreign-key order: a task's service and node rows
//! must exist before the task does. Go's `UpsertAndPrune` step is a loop here: upsert every
//! record, then prune the agent's rows the list omits when the list may prune.

use std::collections::{BTreeMap, HashSet};
use std::sync::Arc;

use runhold_protocol::wire::{
    ContainerRecord, InventoryKind, InventorySnapshotPayload, NodeRecord, ServiceRecord,
};

use super::{InventoryError, Snapshot};
use crate::db::repo::services::{self, Service};
use crate::db::repo::{containers, networks, nodes, volumes};
use crate::db::stamp;
use crate::hub::Hub;
use crate::hub::authority::ListedService;
use crate::hub::session::Session;

impl Hub {
    /// Runs the snapshot's steps in order, stopping at the first that fails.
    pub(super) async fn apply_snapshot_steps(
        &self,
        session: &Arc<Session>,
        snapshot: &Snapshot,
    ) -> Result<(), InventoryError> {
        let payload = &snapshot.payload;
        let agent_id = session.agent_id();
        // Every row below is stored on its own: a reader that must not mix two inventories checks
        // that no write overlapped its look.
        let writing = self.begin_inventory_write();
        // Decided before any step runs, as Go's step builder did.
        let authority = Self::cluster_wide_authority_scope(snapshot);

        // Cleared before the first row: a write that fails partway, complete or not, must not
        // leave the session's old mark standing over the newer rows it stored. A complete
        // inventory publishes a new mark once its services and tasks are stored.
        if payload.services.iter().flatten().next().is_some()
            || payload.tasks.iter().flatten().next().is_some()
            || snapshot.kinds.contains(&InventoryKind::Service)
            || snapshot.kinds.contains(&InventoryKind::Task)
        {
            self.invalidate_inventory_mark_from(session);
        }

        let replicas_before = self.capture_service_replica_snapshot(snapshot).await?;

        for record in payload.nodes.iter().flatten() {
            self.upsert_node(record).await?;
        }

        let cluster_wide = self
            .apply_cluster_wide_kinds(session, snapshot, authority)
            .await?;

        self.upsert_tasks(agent_id, payload, &cluster_wide.known_service_ids)
            .await?;
        // Services, the task prune and the task upserts are all stored: what a waiter reads after
        // this mark is the leader's complete picture. Published once the write has ended, below,
        // so a reader woken by it finds no write under way.
        let mark = cluster_wide.complete.then(|| {
            let tasks = payload
                .tasks
                .iter()
                .flatten()
                .map(|task| (task.task_id.clone(), task.node_id.clone()))
                .collect();
            let services = payload
                .services
                .iter()
                .flatten()
                .map(|service| {
                    let spec_ref = if service.declared_image_ref.is_empty() {
                        service.image_ref.clone()
                    } else {
                        service.declared_image_ref.clone()
                    };
                    (
                        service.service_id.clone(),
                        ListedService {
                            spec_ref,
                            digest: service.image_digest.clone(),
                        },
                    )
                })
                .collect();
            (tasks, services)
        });
        // The steps after the services and tasks are kept apart: one that fails still ends the
        // write and publishes the mark, since the mark vouches for the services and tasks alone,
        // and a container, network or volume row that could not be stored says nothing about them.
        let rest = self
            .apply_local_kinds(session, snapshot, &replicas_before)
            .await;
        drop(writing);
        if let Some((tasks, services)) = mark {
            self.publish_inventory_mark(session, tasks, services);
        }
        rest
    }

    /// The snapshot's steps after its services and tasks: the replica changes they made, then
    /// the node's containers, networks and volumes.
    async fn apply_local_kinds(
        &self,
        session: &Arc<Session>,
        snapshot: &Snapshot,
        replicas_before: &BTreeMap<String, Service>,
    ) -> Result<(), InventoryError> {
        let payload = &snapshot.payload;
        let agent_id = session.agent_id();
        self.publish_task_driven_service_replica_changes(replicas_before)
            .await?;

        let store = self.store();
        let mut ids = Vec::new();
        for record in payload.containers.iter().flatten() {
            self.upsert_container(agent_id, record).await?;
            ids.push(record.container_id.clone());
        }
        if snapshot.prunes(&InventoryKind::Container) {
            containers::prune_containers_not_in(self.db(), agent_id, &ids)
                .await
                .map_err(InventoryError::db("prune containers"))?;
        }

        let mut ids = Vec::new();
        for record in payload.networks.iter().flatten() {
            store.upsert_network(agent_id, record).await?;
            ids.push(record.network_id.clone());
        }
        // Local networks only: swarm-scoped rows are pruned under the authority decision, since
        // no one node's list is a complete list of them.
        if snapshot.prunes(&InventoryKind::Network) {
            networks::prune_local_networks_not_in(self.db(), agent_id, &ids)
                .await
                .map_err(InventoryError::db("prune networks"))?;
        }

        let mut ids = Vec::new();
        for record in payload.volumes.iter().flatten() {
            store.upsert_volume(agent_id, record).await?;
            ids.push(record.volume_name.clone());
        }
        if snapshot.prunes(&InventoryKind::Volume) {
            volumes::prune_volumes_not_in(self.db(), agent_id, &ids)
                .await
                .map_err(InventoryError::db("prune volumes"))?;
        }

        self.mark_mounted_volumes_used(agent_id, payload).await;
        Ok(())
    }

    /// Upserts the snapshot's tasks, a reference to a service or node with no row scrubbed to
    /// none: Swarm keeps a removed service's tasks for a while, and the lists are not taken
    /// atomically, so an orphan task is recorded without its parent rather than aborting the rest
    /// of the snapshot on the foreign key. Nodes are checked against every stored row, a departed
    /// one included, since the key needs the row to exist, not to be a current member; services
    /// against what the cluster-wide step left stored, never the payload's own list.
    async fn upsert_tasks(
        &self,
        agent_id: &str,
        payload: &InventorySnapshotPayload,
        known_service_ids: &HashSet<String>,
    ) -> Result<(), InventoryError> {
        let known_node_ids: HashSet<String> = nodes::list_nodes(self.db())
            .await
            .map_err(InventoryError::db("list nodes for task FK scrub"))?
            .into_iter()
            .map(|node| node.node_id)
            .collect();
        let store = self.store();
        for record in payload.tasks.iter().flatten() {
            let mut task = record.clone();
            if !task.service_id.is_empty() && !known_service_ids.contains(&task.service_id) {
                task.service_id.clear();
            }
            if !task.node_id.is_empty() && !known_node_ids.contains(&task.node_id) {
                task.node_id.clear();
            }
            store.upsert_task(agent_id, &task).await?;
        }
        Ok(())
    }

    /// Stamps, for every named volume the snapshot's containers mount, when it was last seen
    /// mounted (`markMountedVolumesUsed`): the evidence half of reclaim candidacy. Last on
    /// purpose, so a volume first reported in this snapshot already has its row. The time is the
    /// controller's, never the agent's `collectedAt`, so a skewed agent cannot backdate a volume
    /// past the idle threshold. A failed stamp is logged and the rest go on.
    async fn mark_mounted_volumes_used(&self, agent_id: &str, payload: &InventorySnapshotPayload) {
        let used_at = stamp::rfc3339(self.clock().now());
        let mut seen = HashSet::new();
        let mounts = payload
            .containers
            .iter()
            .flatten()
            .flat_map(|container| container.mounts.iter().flatten());
        for mount in mounts {
            // Only a volume mount names a volume; a stopped container's mount still counts.
            if mount.name.is_empty() || !seen.insert(mount.name.as_str()) {
                continue;
            }
            if let Err(error) =
                volumes::mark_volume_used(self.db(), &mount.name, agent_id, &used_at).await
            {
                tracing::warn!(
                    agent_id,
                    volume = mount.name.as_str(),
                    err = %error,
                    "mark volume used failed"
                );
            }
        }
    }

    /// Writes a service record, then publishes the update-state transition it recorded
    /// (`upsertService`).
    pub(crate) async fn upsert_service(
        &self,
        agent_id: &str,
        record: &ServiceRecord,
    ) -> Result<(), InventoryError> {
        let result = self.store().upsert_service(agent_id, record).await?;
        if result.transitioned {
            self.publish_service_update_status(record, &result.previous_update_state);
        }
        Ok(())
    }

    /// Writes a container record, then publishes its status change, if it had one
    /// (`upsertContainer`).
    async fn upsert_container(
        &self,
        agent_id: &str,
        record: &ContainerRecord,
    ) -> Result<(), InventoryError> {
        let result = self.store().upsert_container(agent_id, record).await?;
        if !result.previous_status.is_empty() && result.previous_status != record.status {
            self.publish_container_status_changed(
                &record.container_id,
                &record.status,
                &result.previous_status,
            );
        }
        Ok(())
    }

    /// Writes a node record, then publishes its Swarm status change, if it had one
    /// (`upsertNode`); a write skipped as stale publishes nothing.
    async fn upsert_node(&self, record: &NodeRecord) -> Result<(), InventoryError> {
        let result = self.store().upsert_node(record).await?;
        if result.written
            && !result.previous_status.is_empty()
            && result.previous_status != record.status
        {
            self.publish_node_status(&record.node_id, &result.previous_status, &record.status);
        }
        Ok(())
    }

    /// Each listed service's stored row before this snapshot's tasks are written
    /// (`captureServiceReplicaSnapshot`), for [`Self::publish_task_driven_service_replica_changes`].
    /// Every stored service when the task list may prune: the prune can take the last running task
    /// of a service the payload does not list, and an empty list can take a service's last one.
    /// Otherwise nothing when the snapshot carries no tasks, since then no count can change.
    async fn capture_service_replica_snapshot(
        &self,
        snapshot: &Snapshot,
    ) -> Result<BTreeMap<String, Service>, InventoryError> {
        let payload = &snapshot.payload;
        let mut before = BTreeMap::new();
        if snapshot.prunes(&InventoryKind::Task) {
            let stored = services::list_services(self.db())
                .await
                .map_err(InventoryError::db("list services for replica snapshot"))?;
            for service in stored {
                before.insert(service.service_id.clone(), service);
            }
            return Ok(before);
        }
        if payload.tasks.as_ref().is_none_or(Vec::is_empty) {
            return Ok(before);
        }
        for record in payload.services.iter().flatten() {
            let service_id = &record.service_id;
            let service = services::get_service_by_id(self.db(), service_id)
                .await
                .map_err(InventoryError::db(format!(
                    "get service {} for replica snapshot",
                    runhold_protocol::go_text::quote(service_id)
                )))?;
            if let Some(service) = service {
                before.insert(service_id.clone(), service);
            }
        }
        Ok(before)
    }

    /// Publishes `service.status_changed` for each service whose task-derived running count
    /// moved across this snapshot (`publishTaskDrivenServiceReplicaChanges`). Only here, after the
    /// tasks step, is a task that changed state in the same snapshot as its service reflected in
    /// the count; the service record's own count can be stale.
    async fn publish_task_driven_service_replica_changes(
        &self,
        before: &BTreeMap<String, Service>,
    ) -> Result<(), InventoryError> {
        for (service_id, previous) in before {
            let after = services::get_service_by_id(self.db(), service_id)
                .await
                .map_err(InventoryError::db(format!(
                    "get service {} for replica comparison",
                    runhold_protocol::go_text::quote(service_id)
                )))?;
            // Pruned within this same snapshot: nothing to publish.
            let Some(after) = after else {
                continue;
            };
            let running_before = previous.replicas_running.unwrap_or(0);
            let running_after = after.replicas_running.unwrap_or(0);
            if running_before == running_after {
                continue;
            }
            self.publish_service_status_changed(
                service_id,
                &after.name,
                &format!("{running_after}/{}", after.replicas_desired.unwrap_or(0)),
                &format!(
                    "{running_before}/{}",
                    previous.replicas_desired.unwrap_or(0)
                ),
            );
        }
        Ok(())
    }
}
