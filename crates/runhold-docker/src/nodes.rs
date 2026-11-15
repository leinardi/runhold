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

//! Swarm nodes (`internal/dockerclient/nodes.go`).

use std::collections::BTreeMap;

use serde::Deserialize;

use crate::client::{Client, ObjectVersion};
use crate::context::CallContext;
use crate::error::Error;

const NANO_CPUS_PER_CPU: i64 = 1_000_000_000;

/// One Swarm node's facts (`NodeInfo`).
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct NodeInfo {
    /// The node's ID.
    pub node_id: String,
    /// Its host name.
    pub hostname: String,
    /// `manager` or `worker`.
    pub role: String,
    /// `active`, `pause` or `drain`.
    pub availability: String,
    /// `ready`, `down`, …
    pub status: String,
    /// `leader`, `reachable` or `unavailable` for a manager, empty for a worker.
    pub manager_status: String,
    /// The engine's version.
    pub engine_version: String,
    /// The operating system.
    pub os: String,
    /// The architecture as image indexes spell it.
    pub arch: String,
    /// The node's address.
    pub addr: String,
    /// The node labels; `None` when the engine sent none.
    pub labels: Option<BTreeMap<String, String>>,
    /// Whole CPUs.
    pub cpu_count: i64,
    /// Memory in bytes.
    pub mem_bytes: i64,
    /// Swarm's raft object version.
    pub version: i64,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Node {
    #[serde(rename = "ID")]
    id: String,
    version: ObjectVersion,
    spec: Spec,
    description: Description,
    status: Status,
    manager_status: Option<ManagerStatus>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Spec {
    labels: Option<BTreeMap<String, String>>,
    role: String,
    availability: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Description {
    hostname: String,
    platform: Platform,
    resources: Resources,
    engine: Engine,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Platform {
    #[serde(rename = "Architecture")]
    architecture: String,
    #[serde(rename = "OS")]
    os: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Resources {
    #[serde(rename = "NanoCPUs")]
    nano_cpus: i64,
    memory_bytes: i64,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Engine {
    engine_version: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Status {
    state: String,
    addr: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct ManagerStatus {
    leader: bool,
    reachability: String,
}

impl Client {
    /// Every Swarm node a manager sees (`NodeList`); a worker or a non-Swarm engine is refused.
    ///
    /// # Errors
    ///
    /// When the list fails (`node list: …`).
    pub async fn node_list(&self, cx: &CallContext) -> Result<Vec<NodeInfo>, Error> {
        let nodes = self
            .get::<Option<Vec<Node>>>(cx, "node list", "/nodes", "")
            .await?
            .unwrap_or_default();
        Ok(nodes
            .into_iter()
            .map(|node| NodeInfo {
                manager_status: resolve_manager_status(node.manager_status.as_ref()).to_owned(),
                arch: runhold_protocol::platform::arch(
                    &node.description.platform.os,
                    &node.description.platform.architecture,
                ),
                os: node.description.platform.os,
                node_id: node.id,
                hostname: node.description.hostname,
                role: node.spec.role,
                availability: node.spec.availability,
                status: node.status.state,
                engine_version: node.description.engine.engine_version,
                addr: node.status.addr,
                labels: node.spec.labels,
                cpu_count: node.description.resources.nano_cpus / NANO_CPUS_PER_CPU,
                mem_bytes: node.description.resources.memory_bytes,
                version: node.version.as_i64(),
            })
            .collect())
    }
}

fn resolve_manager_status(status: Option<&ManagerStatus>) -> &'static str {
    match status {
        None => "",
        Some(status) if status.leader => "leader",
        Some(status) if status.reachability == "reachable" => "reachable",
        Some(_) => "unavailable",
    }
}
