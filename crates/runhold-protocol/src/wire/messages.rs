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

//! The session messages of `internal/transport/wire/wire.go`: hello, heartbeat and its report,
//! the Compose snapshot, the node record, ping and error.

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};

use super::ErrorCode;
use crate::go_json::{GoTime, is_zero};
use crate::selfid::SelfIdentity;

/// The [`AgentReport`] schema version this build's agent populates. Reset to 1 with the protocol
/// (difference 9): every agent the controller accepts populates every field, so nothing reads it.
pub const AGENT_REPORT_VERSION: i64 = 1;
/// The [`ComposeCapability`] schema version this build populates.
pub const COMPOSE_CAPABILITY_VERSION: i64 = 1;
/// The [`ComposeProjectsSnapshot`] schema version this build populates.
pub const COMPOSE_PROJECTS_SNAPSHOT_VERSION: i64 = 1;

/// The agent's identity at connect time (`wire.HelloPayload`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct HelloPayload {
    /// The host name.
    pub hostname: String,
    /// The operating system.
    pub os: String,
    /// The architecture.
    pub arch: String,
    /// The Docker engine version.
    pub engine_version: String,
    /// The node's Swarm role.
    pub swarm_role: String,
    /// Whether the engine answered.
    pub docker_available: bool,
    /// Why it did not.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub docker_error: String,
    /// This agent's own Swarm node ID; empty on a host outside a Swarm.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub self_node_id: String,
    /// The protocol version this agent speaks; the controller accepts only [`super::PROTOCOL_VERSION`].
    #[serde(skip_serializing_if = "is_zero")]
    pub protocol_version: i64,
    /// The Runhold build of this agent binary.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub version: String,
    /// What this agent runs as; absent from an agent that predates the field, which the
    /// controller reads as unknown.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub self_identity: Option<SelfIdentity>,
    /// The optional actions this agent understands, so the controller never sends one to an agent
    /// that would drop it; absent reads as none.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub capabilities: Vec<String>,
}

/// The agent's engine health and its report, sent periodically (`wire.HeartbeatPayload`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct HeartbeatPayload {
    /// Whether the engine answered.
    pub docker_available: bool,
    /// Why it did not.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub docker_error: String,
    /// The versioned agent facts.
    pub report: AgentReport,
}

/// Agent facts refreshed on every heartbeat (`wire.AgentReport`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct AgentReport {
    /// The schema version, [`AGENT_REPORT_VERSION`].
    pub version: i64,
    /// This agent's own Swarm node ID.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub self_node_id: String,
    /// What this agent runs as, as its hello said.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub self_identity: Option<SelfIdentity>,
    /// The Compose refresh capability, absent until reported.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub compose: Option<ComposeCapability>,
    /// The most recent disk reading, absent until sampled.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub disk: Option<DiskTelemetry>,
}

/// One reading of the host's disk (`wire.DiskTelemetry`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct DiskTelemetry {
    /// Whether a reading could be taken; every byte field is meaningless when not.
    pub available: bool,
    /// The path the reading was taken at.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub docker_root_dir: String,
    /// The size of the filesystem holding it.
    #[serde(skip_serializing_if = "is_zero")]
    pub total_bytes: i64,
    /// What is used on it.
    #[serde(skip_serializing_if = "is_zero")]
    pub used_bytes: i64,
    /// What each prune would free, absent when the engine did not answer.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub reclaimable: Option<ReclaimableBytes>,
    /// When the sample was taken.
    pub collected_at: GoTime,
}

/// What each prune category would free (`wire.ReclaimableBytes`).
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct ReclaimableBytes {
    /// Unused images.
    pub images: i64,
    /// Stopped containers.
    pub containers: i64,
    /// Unused volumes the engine could size.
    pub volumes: i64,
    /// The build cache.
    pub build_cache: i64,
}

impl ReclaimableBytes {
    /// What a full prune would free; wraps as Go's `int64` sum does.
    #[must_use]
    pub const fn total(&self) -> i64 {
        self.images
            .wrapping_add(self.containers)
            .wrapping_add(self.volumes)
            .wrapping_add(self.build_cache)
    }
}

/// What the agent can currently do about Compose refresh (`wire.ComposeCapability`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct ComposeCapability {
    /// The schema version.
    pub version: i64,
    /// The Compose plugin version the agent can invoke.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub cli_version: String,
    /// Why no CLI version could be obtained.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub cli_reason: String,
    /// One entry per configured project.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub projects: Vec<ComposeProjectCapability>,
    /// Whether `projects` is the whole set.
    pub capability_complete: bool,
    /// Why it is not.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub capability_incomplete_reason: String,
    /// The normalized registry hosts the agent holds credentials for.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub credential_hosts: Vec<String>,
    /// Whether `credential_hosts` is the whole set.
    pub credentials_complete: bool,
    /// Why it is not.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub credentials_incomplete_reason: String,
}

/// One project's Compose capability (`wire.ComposeProjectCapability`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct ComposeProjectCapability {
    /// The project name.
    pub project_name: String,
    /// Whether the agent can refresh it.
    pub refresh_eligible: bool,
    /// Why not, for a project-scoped cause.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub reason: String,
    /// What the agent would run the project with.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub invocation: Option<ComposeProjectInvocation>,
}

/// The project half of a refresh command (`wire.ComposeProjectInvocation`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct ComposeProjectInvocation {
    /// The pinned Compose plugin's absolute path.
    pub plugin: String,
    /// The project directory.
    pub working_dir: String,
    /// The config files, relative to it.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub config_files: Vec<String>,
    /// The env files, relative to it.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub env_files: Vec<String>,
    /// The profiles.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub profiles: Vec<String>,
}

/// Everything the agent's configured Compose projects declare (`wire.ComposeProjectsSnapshot`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct ComposeProjectsSnapshot {
    /// The schema version.
    pub version: i64,
    /// Monotonic within one connection.
    pub generation: i64,
    /// When the set was gathered.
    pub collected_at: GoTime,
    /// Whether `projects` is the whole set.
    pub complete: bool,
    /// Why it is not.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub incomplete_reason: String,
    /// One entry per project the agent could enumerate.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub projects: Vec<ComposeProjectDeclarations>,
}

/// What one Compose project declares (`wire.ComposeProjectDeclarations`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct ComposeProjectDeclarations {
    /// The project name.
    pub project: String,
    /// Its services.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub services: Vec<String>,
    /// Its network keys (Compose's logical model keys, not resource names).
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub network_keys: Vec<String>,
    /// Its volume keys.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub volume_keys: Vec<String>,
}

/// One Swarm node in an inventory snapshot (`wire.NodeRecord`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct NodeRecord {
    /// The node ID.
    pub node_id: String,
    /// The host name.
    pub hostname: String,
    /// The Swarm role.
    pub role: String,
    /// The availability.
    pub availability: String,
    /// The status.
    pub status: String,
    /// The manager status.
    pub manager_status: String,
    /// The engine version.
    pub engine_version: String,
    /// The operating system.
    pub os: String,
    /// The architecture.
    pub arch: String,
    /// The address.
    pub addr: String,
    /// The node labels; `None` is Go's nil map.
    pub labels: Option<BTreeMap<String, String>>,
    /// The CPUs.
    pub cpu_count: i64,
    /// The memory.
    pub mem_bytes: i64,
    /// RFC 3339 UTC.
    pub collected_at: String,
    /// The Swarm raft object version.
    pub version: i64,
}

/// The controller's send time on a ping, echoed in the pong (`wire.PingPayload`).
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct PingPayload {
    /// When the ping was sent.
    pub sent_at: GoTime,
}

/// A structured error (`wire.ErrorPayload`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct ErrorPayload {
    /// The classification.
    pub code: ErrorCode,
    /// The detail.
    pub message: String,
}
