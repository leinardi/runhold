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

//! Tasks, networks, volumes, configs and secrets (`resource.go`). The cluster-wide kinds and the
//! networks check their tombstone in the transaction of the write it gates.

use runhold_protocol::go_json::Sorted;
use runhold_protocol::wire::{ConfigRecord, NetworkRecord, SecretRecord, TaskRecord, VolumeRecord};

use super::{Store, StoreError, labels, marshal, text};
use crate::db::repo::configs::{self, UpsertSwarmObject};
use crate::db::repo::networks::{self, UpsertNetwork};
use crate::db::repo::resource_tombstones;
use crate::db::repo::secrets;
use crate::db::repo::tasks::{self, UpsertTask};
use crate::db::repo::volumes::{self, UpsertVolume};

/// The two cluster-wide kinds a tombstone guards alike.
#[derive(Debug, Clone, Copy)]
enum SwarmObject {
    Config,
    Secret,
}

impl SwarmObject {
    const fn kind(self) -> &'static str {
        match self {
            Self::Config => "config",
            Self::Secret => "secret",
        }
    }
}

impl Store {
    /// Writes a Swarm task record reported by `agent_id` (`UpsertTask`), unless it is tombstoned:
    /// the confirmed leader's list said Swarm no longer has it, and a follower's list taken before
    /// that must not insert it back. The check and the write share one transaction.
    ///
    /// # Errors
    ///
    /// [`StoreError`] when the write fails.
    pub async fn upsert_task(&self, agent_id: &str, record: &TaskRecord) -> Result<(), StoreError> {
        let row = UpsertTask {
            task_id: record.task_id.clone(),
            service_id: text(&record.service_id),
            node_id: text(&record.node_id),
            agent_id: Some(agent_id.to_owned()),
            slot: (record.slot > 0).then_some(record.slot),
            image_ref: record.image_ref.clone(),
            image_digest: text(&record.image_digest),
            current_state: record.current_state.clone(),
            desired_state: record.desired_state.clone(),
            error: text(&record.error),
            exit_code: record.exit_code,
            container_id: text(&record.container_id),
            collected_at: self.collected_at(&record.collected_at),
            version: record.version,
            created_at: text(&record.created_at),
            started_at: text(&record.started_at),
            finished_at: text(&record.finished_at),
        };
        let id = record.task_id.as_str();
        let mut tx = self
            .pool
            .begin()
            .await
            .map_err(StoreError::db("begin task upsert transaction", id))?;
        let blocked = resource_tombstones::resource_tombstone_blocks(&mut *tx, "task", id)
            .await
            .map_err(StoreError::db("check task tombstone", id))?;
        if !blocked {
            tasks::upsert_task_rows(&mut *tx, &row)
                .await
                .map_err(StoreError::db("upsert task", id))?;
        }
        tx.commit()
            .await
            .map_err(StoreError::db("commit task upsert", id))
    }

    /// Writes a network record reported by `agent_id`, unless it is tombstoned (`UpsertNetwork`):
    /// a swarm-scope network is reported by every node, so a snapshot collected before its removal
    /// could otherwise insert it back.
    ///
    /// # Errors
    ///
    /// [`StoreError`] when a field cannot be encoded or a statement fails.
    pub async fn upsert_network(
        &self,
        agent_id: &str,
        record: &NetworkRecord,
    ) -> Result<(), StoreError> {
        let labels = labels(record.labels.as_ref(), "network")?;
        let ipam_json = match &record.ipam {
            Some(ipam) if !ipam.is_empty() => {
                let ipam = serde_json::Value::Object(ipam.clone());
                Some(marshal(&Sorted(&ipam), "network ipam")?)
            }
            Some(_) | None => None,
        };
        let id = record.network_id.as_str();
        let row = UpsertNetwork {
            network_id: record.network_id.clone(),
            agent_id: Some(agent_id.to_owned()),
            name: record.name.clone(),
            driver: record.driver.clone(),
            scope: record.scope.clone(),
            ipam_json,
            labels,
            internal: record.internal,
            attachable: record.attachable,
            ingress: record.ingress,
            collected_at: self.collected_at(&record.collected_at),
        };
        let mut tx = self
            .pool
            .begin()
            .await
            .map_err(StoreError::db("begin network upsert transaction", id))?;
        let blocked = resource_tombstones::resource_tombstone_blocks(&mut *tx, "network", id)
            .await
            .map_err(StoreError::db("check network tombstone", id))?;
        if !blocked {
            networks::upsert_network(&mut *tx, &row)
                .await
                .map_err(StoreError::db("upsert network", id))?;
        }
        tx.commit()
            .await
            .map_err(StoreError::db("commit network upsert", id))
    }

    /// Writes a volume record reported by `agent_id` (`UpsertVolume`). Its first-seen stamp is the
    /// controller's receipt time, never the agent's clock, which could backdate a volume past the
    /// reclaim threshold.
    ///
    /// # Errors
    ///
    /// [`StoreError`] when a field cannot be encoded or the write fails.
    pub async fn upsert_volume(
        &self,
        agent_id: &str,
        record: &VolumeRecord,
    ) -> Result<(), StoreError> {
        let labels = labels(record.labels.as_ref(), "volume")?;
        let options = match &record.options {
            Some(options) if !options.is_empty() => Some(marshal(options, "volume options")?),
            Some(_) | None => None,
        };
        let row = UpsertVolume {
            volume_name: record.volume_name.clone(),
            agent_id: Some(agent_id.to_owned()),
            driver: record.driver.clone(),
            scope: record.scope.clone(),
            mountpoint: text(&record.mountpoint),
            labels,
            options,
            collected_at: self.collected_at(&record.collected_at),
            first_seen_at: Some(self.now()),
        };
        volumes::upsert_volume(&self.pool, &row)
            .await
            .map_err(StoreError::db("upsert volume", &record.volume_name))
    }

    /// Writes a cluster-wide config record reported by `agent_id`, unless it is tombstoned
    /// (`UpsertConfig`).
    ///
    /// # Errors
    ///
    /// [`StoreError`] when a field cannot be encoded or a statement fails.
    pub async fn upsert_config(
        &self,
        agent_id: &str,
        record: &ConfigRecord,
    ) -> Result<(), StoreError> {
        let row = UpsertSwarmObject {
            id: record.config_id.clone(),
            agent_id: Some(agent_id.to_owned()),
            name: record.name.clone(),
            labels: labels(record.labels.as_ref(), "config")?,
            created_at: text(&record.created_at),
            updated_at: text(&record.updated_at),
            collected_at: self.collected_at(&record.collected_at),
            version: record.version,
        };
        self.upsert_swarm_object(SwarmObject::Config, &row).await
    }

    /// Writes a cluster-wide secret record reported by `agent_id`, unless it is tombstoned
    /// (`UpsertSecret`).
    ///
    /// # Errors
    ///
    /// [`StoreError`] when a field cannot be encoded or a statement fails.
    pub async fn upsert_secret(
        &self,
        agent_id: &str,
        record: &SecretRecord,
    ) -> Result<(), StoreError> {
        let row = UpsertSwarmObject {
            id: record.secret_id.clone(),
            agent_id: Some(agent_id.to_owned()),
            name: record.name.clone(),
            labels: labels(record.labels.as_ref(), "secret")?,
            created_at: text(&record.created_at),
            updated_at: text(&record.updated_at),
            collected_at: self.collected_at(&record.collected_at),
            version: record.version,
        };
        self.upsert_swarm_object(SwarmObject::Secret, &row).await
    }

    /// The tombstone check and the upsert of a config or a secret, in one transaction.
    async fn upsert_swarm_object(
        &self,
        object: SwarmObject,
        row: &UpsertSwarmObject,
    ) -> Result<(), StoreError> {
        let kind = object.kind();
        let id = row.id.as_str();
        let mut tx = self.pool.begin().await.map_err(StoreError::db(
            &format!("begin {kind} upsert transaction"),
            id,
        ))?;
        let blocked = resource_tombstones::resource_tombstone_blocks(&mut *tx, kind, id)
            .await
            .map_err(StoreError::db(&format!("check {kind} tombstone"), id))?;
        if !blocked {
            let written = match object {
                SwarmObject::Config => configs::upsert_config(&mut *tx, row).await,
                SwarmObject::Secret => secrets::upsert_secret(&mut *tx, row).await,
            };
            written.map_err(StoreError::db(&format!("upsert {kind}"), id))?;
        }
        tx.commit()
            .await
            .map_err(StoreError::db(&format!("commit {kind} upsert"), id))
    }
}
