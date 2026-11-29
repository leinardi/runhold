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

//! Inventory snapshots, deltas and records (`internal/transport/wire/wire_inventory.go`).
//!
//! A Go slice or map without `omitempty` is an `Option` here: `None` is Go's nil, written as
//! `null`, and `Some` of an empty one is `[]` or `{}`. The receiver tells the two apart (an
//! unreported list keeps the stored value, an empty one clears it), so the distinction is kept on
//! both sides.

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};

use super::NodeRecord;
use crate::go_enum::go_string_enum;
use crate::go_json::{is_false, is_zero, sorted_map_opt, sorted_values_opt};

go_string_enum! {
    /// A resource kind in an inventory message (`wire.InventoryKind`).
    InventoryKind {
        /// A Swarm node.
        Node => "node",
        /// A Swarm service.
        Service => "service",
        /// A Swarm task.
        Task => "task",
        /// A container.
        Container => "container",
        /// A network.
        Network => "network",
        /// A volume.
        Volume => "volume",
        /// A Swarm config.
        Config => "config",
        /// A Swarm secret.
        Secret => "secret",
    }
}

impl InventoryKind {
    /// Whether this is one of the kinds a real agent can declare (`InventoryKind.Valid`). A
    /// receiver persisting per-kind state refuses any other, so an agent cannot grow it without
    /// bound.
    #[must_use]
    pub const fn valid(&self) -> bool {
        !matches!(self, Self::Unknown(_))
    }
}

/// An inventory snapshot (`wire.InventorySnapshotPayload`). `kinds` lists what it is
/// authoritative for; `completeness` says which of those were collected in full.
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct InventorySnapshotPayload {
    /// The collection cycle's stamp, RFC 3339 UTC.
    pub collected_at: String,
    /// Whether this manager observes itself as the raft leader.
    pub is_leader: bool,
    /// The connection's per-session snapshot counter.
    pub generation: i64,
    /// Per included kind, whether its collection completed this cycle.
    #[serde(skip_serializing_if = "BTreeMap::is_empty")]
    pub completeness: BTreeMap<InventoryKind, bool>,
    /// The kinds this snapshot is authoritative for.
    pub kinds: Option<Vec<InventoryKind>>,
    /// The nodes.
    pub nodes: Option<Vec<NodeRecord>>,
    /// The containers.
    pub containers: Option<Vec<ContainerRecord>>,
    /// The networks.
    pub networks: Option<Vec<NetworkRecord>>,
    /// The volumes.
    pub volumes: Option<Vec<VolumeRecord>>,
    /// The services (manager only).
    pub services: Option<Vec<ServiceRecord>>,
    /// The tasks (manager only).
    pub tasks: Option<Vec<TaskRecord>>,
    /// The configs (manager only).
    pub configs: Option<Vec<ConfigRecord>>,
    /// The secrets (manager only).
    pub secrets: Option<Vec<SecretRecord>>,
}

/// One removed record in a delta (`wire.DeltaItem`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct DeltaItem {
    /// The kind.
    pub kind: InventoryKind,
    /// The ID.
    pub id: String,
}

/// Incremental inventory changes (`wire.InventoryDeltaPayload`).
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct InventoryDeltaPayload {
    /// New or updated records, untyped (`[]any`); the Go agent sends none.
    #[serde(serialize_with = "sorted_values_opt")]
    pub upsert: Option<Vec<Value>>,
    /// The records to evict.
    pub remove: Option<Vec<DeltaItem>>,
}

/// A sanitized reference to another Docker object: identity only (`wire.ObjectRef`).
///
/// An ID (with or without a name), a name alone, or a `target` that is an ID or a name,
/// undecidable where it was collected.
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct ObjectRef {
    /// The referent's ID.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub id: String,
    /// Its name.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub name: String,
    /// An ID or a name, undecided.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub target: String,
}

/// One container mount, without its host-side source (`wire.MountRef`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct MountRef {
    /// The mount type.
    #[serde(rename = "type", skip_serializing_if = "String::is_empty")]
    pub mount_type: String,
    /// The volume name.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub name: String,
    /// The path inside the container.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub destination: String,
    /// The volume driver.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub driver: String,
}

/// A Swarm service (`wire.ServiceRecord`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct ServiceRecord {
    /// The service ID.
    pub service_id: String,
    /// The name.
    pub name: String,
    /// `replicated` or `global`.
    pub mode: String,
    /// The desired replicas.
    pub replicas_desired: i64,
    /// The running replicas.
    pub replicas_running: i64,
    /// A job's current-run completed tasks, the daemon's count; absent for anything else.
    #[serde(skip_serializing_if = "is_zero")]
    pub completed_tasks: i64,
    /// The image reference.
    pub image_ref: String,
    /// The image digest.
    pub image_digest: String,
    /// The stack.
    pub stack: String,
    /// The published ports.
    pub ports: Option<Vec<String>>,
    /// The labels.
    pub labels: Option<BTreeMap<String, String>>,
    /// RFC 3339 UTC.
    pub collected_at: String,
    /// RFC 3339 UTC; empty is unknown.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub created_at: String,
    /// The Swarm raft object version.
    pub version: i64,
    /// The raw spec image.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub declared_image_ref: String,
    /// Docker's update state, empty when no update is in progress.
    pub update_state: String,
    /// Docker's update-status message.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub update_message: String,
    /// RFC 3339 UTC.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub update_started_at: String,
    /// RFC 3339 UTC.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub update_completed_at: String,
    /// The declared image of the previous spec.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub previous_image_ref: String,
    /// The networks the service consumes; `None` from an agent that does not report them.
    pub network_refs: Option<Vec<ObjectRef>>,
    /// The configs it consumes.
    pub config_refs: Option<Vec<ObjectRef>>,
    /// The secrets it consumes.
    pub secret_refs: Option<Vec<ObjectRef>>,
}

/// A Swarm task (`wire.TaskRecord`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct TaskRecord {
    /// The task ID.
    pub task_id: String,
    /// Its service.
    pub service_id: String,
    /// Its node.
    pub node_id: String,
    /// Its slot.
    pub slot: i64,
    /// The image reference.
    pub image_ref: String,
    /// The image digest.
    pub image_digest: String,
    /// The current state.
    pub current_state: String,
    /// The desired state.
    pub desired_state: String,
    /// The task error.
    pub error: String,
    /// The exit code; `None` is written as `null`.
    pub exit_code: Option<i64>,
    /// Its container.
    pub container_id: String,
    /// RFC 3339 UTC.
    pub collected_at: String,
    /// RFC 3339 UTC; empty is unknown.
    pub created_at: String,
    /// RFC 3339 UTC; empty is unknown.
    pub started_at: String,
    /// RFC 3339 UTC; empty is unknown.
    pub finished_at: String,
    /// The Swarm raft object version.
    pub version: i64,
}

/// A container (`wire.ContainerRecord`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct ContainerRecord {
    /// The container ID.
    pub container_id: String,
    /// The name.
    pub name: String,
    /// The image reference.
    pub image_ref: String,
    /// The image ID.
    pub image_id: String,
    /// The repo digest; empty if unknown.
    pub image_digest: String,
    /// Every repo digest of the image.
    pub repo_digests: Option<Vec<String>>,
    /// The status.
    pub status: String,
    /// The health status.
    pub health_status: String,
    /// The restart count.
    pub restart_count: i64,
    /// The published ports.
    pub ports: Option<Vec<String>>,
    /// The labels.
    pub labels: Option<BTreeMap<String, String>>,
    /// The Swarm node; empty outside a Swarm.
    pub node_id: String,
    /// The Compose project.
    pub compose_project: String,
    /// The Compose service.
    pub compose_service: String,
    /// The Swarm task.
    pub swarm_task_id: String,
    /// The Swarm service.
    pub swarm_service_id: String,
    /// RFC 3339 UTC.
    pub created_at: String,
    /// RFC 3339 UTC.
    pub started_at: String,
    /// RFC 3339 UTC.
    pub finished_at: String,
    /// RFC 3339 UTC.
    pub collected_at: String,
    /// The attached networks; `None` from an agent that does not report them.
    pub networks: Option<Vec<ObjectRef>>,
    /// The mounts; `None` from an agent that does not report them.
    pub mounts: Option<Vec<MountRef>>,
    /// The container's own platform's operating system; empty is unknown.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub platform_os: String,
    /// Its architecture.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub platform_arch: String,
    /// Whether the health status and restart count were read this cycle.
    #[serde(skip_serializing_if = "is_false")]
    pub state_known: bool,
    /// The exit code, from the same inspect.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub exit_code: Option<i64>,
    /// Whether it was OOM-killed.
    #[serde(rename = "oomKilled", skip_serializing_if = "Option::is_none")]
    pub oom_killed: Option<bool>,
    /// The start error.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub error: Option<String>,
}

impl ContainerRecord {
    /// Whether the record comes from an agent that reports the consumer evidence block: such an
    /// agent always sends both lists, empty rather than omitted (`ReportsConsumerEvidence`).
    #[must_use]
    pub const fn reports_consumer_evidence(&self) -> bool {
        self.networks.is_some() && self.mounts.is_some()
    }
}

/// A network (`wire.NetworkRecord`).
#[derive(Clone, Debug, Default, PartialEq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct NetworkRecord {
    /// The network ID.
    pub network_id: String,
    /// The name.
    pub name: String,
    /// The driver.
    pub driver: String,
    /// The scope.
    pub scope: String,
    /// The IPAM block, untyped (`map[string]any`).
    #[serde(serialize_with = "sorted_map_opt")]
    pub ipam: Option<Map<String, Value>>,
    /// The labels.
    pub labels: Option<BTreeMap<String, String>>,
    /// Whether it is internal.
    pub internal: bool,
    /// Whether it is attachable.
    pub attachable: bool,
    /// Whether it is the ingress network.
    pub ingress: bool,
    /// RFC 3339 UTC.
    pub collected_at: String,
}

/// A volume (`wire.VolumeRecord`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct VolumeRecord {
    /// The volume name.
    pub volume_name: String,
    /// The driver.
    pub driver: String,
    /// The scope.
    pub scope: String,
    /// The mount point.
    pub mountpoint: String,
    /// The labels.
    pub labels: Option<BTreeMap<String, String>>,
    /// The driver options.
    pub options: Option<BTreeMap<String, String>>,
    /// RFC 3339 UTC.
    pub collected_at: String,
}

/// A Swarm config's metadata, never its value (`wire.ConfigRecord`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct ConfigRecord {
    /// The config ID.
    pub config_id: String,
    /// The name.
    pub name: String,
    /// The labels.
    pub labels: Option<BTreeMap<String, String>>,
    /// RFC 3339 UTC.
    pub created_at: String,
    /// RFC 3339 UTC.
    pub updated_at: String,
    /// RFC 3339 UTC.
    pub collected_at: String,
    /// The Swarm raft object version.
    pub version: i64,
}

/// A Swarm secret's metadata, never its value (`wire.SecretRecord`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct SecretRecord {
    /// The secret ID.
    pub secret_id: String,
    /// The name.
    pub name: String,
    /// The labels.
    pub labels: Option<BTreeMap<String, String>>,
    /// RFC 3339 UTC.
    pub created_at: String,
    /// RFC 3339 UTC.
    pub updated_at: String,
    /// RFC 3339 UTC.
    pub collected_at: String,
    /// The Swarm raft object version.
    pub version: i64,
}
