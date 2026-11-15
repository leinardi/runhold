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

//! What `docker info` says about the engine (`internal/dockerclient/client.go` `Info`,
//! `engine_inspect.go` and `stats.go`'s `CgroupAccounting`).

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};
use serde_json::Value;

use crate::client::Client;
use crate::context::CallContext;
use crate::error::{Error, ErrorKind};
use crate::netip;

/// The engine's identity and role (`dockerclient.EngineInfo`).
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct EngineInfo {
    /// The daemon's own identity (`docker info`'s `ID`), which survives a daemon restart and
    /// changes with another engine.
    pub engine_id: String,
    /// The engine's host name.
    pub hostname: String,
    /// The operating system, as the engine describes it.
    pub os: String,
    /// The architecture as image indexes spell it (`amd64`, `arm/v7`).
    pub arch: String,
    /// The engine's version.
    pub engine_version: String,
    /// `manager`, `worker` or `none`.
    pub swarm_role: String,
    /// The engine's own Swarm node ID; empty outside a Swarm.
    pub swarm_node_id: String,
    /// The daemon's data root, a path on the host.
    pub docker_root_dir: String,
}

/// `GET /info`, the fields Runhold reads, as moby's `system.Info` decodes them.
#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
pub(crate) struct Info {
    #[serde(rename = "ID")]
    id: String,
    name: String,
    server_version: String,
    #[serde(rename = "OSType")]
    os_type: String,
    operating_system: String,
    kernel_version: String,
    architecture: String,
    #[serde(rename = "NCPU")]
    ncpu: i64,
    mem_total: i64,
    driver: String,
    driver_status: Option<Vec<[String; 2]>>,
    docker_root_dir: String,
    containers: i64,
    containers_running: i64,
    containers_paused: i64,
    containers_stopped: i64,
    images: i64,
    logging_driver: String,
    pub(crate) cgroup_driver: String,
    cgroup_version: String,
    default_runtime: String,
    runtimes: Option<BTreeMap<String, Value>>,
    plugins: Plugins,
    labels: Option<Vec<String>>,
    warnings: Option<Vec<String>>,
    swarm: Swarm,
    registry_config: Option<RegistryConfig>,
}

#[derive(Debug, Default, Deserialize, Serialize)]
#[serde(default, rename_all = "PascalCase")]
struct Plugins {
    volume: Option<Vec<String>>,
    network: Option<Vec<String>>,
    authorization: Option<Vec<String>>,
    log: Option<Vec<String>>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Swarm {
    #[serde(rename = "NodeID")]
    node_id: String,
    node_addr: String,
    local_node_state: String,
    control_available: bool,
    managers: i64,
    nodes: i64,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct RegistryConfig {
    index_configs: Option<BTreeMap<String, Value>>,
    mirrors: Option<Vec<String>>,
    #[serde(rename = "InsecureRegistryCIDRs")]
    insecure_registry_cidrs: Option<Vec<Option<String>>>,
}

impl Client {
    /// `GET /info`, decoded.
    pub(crate) async fn engine_info(&self, cx: &CallContext) -> Result<Info, Error> {
        self.get(cx, "docker info", "/info", "").await
    }

    /// The engine's identity and Swarm role (`Info`).
    ///
    /// # Errors
    ///
    /// When `docker info` fails (`docker info: …`).
    pub async fn info(&self, cx: &CallContext) -> Result<EngineInfo, Error> {
        let info = self.engine_info(cx).await?;
        Ok(EngineInfo {
            swarm_role: resolve_swarm_role(
                &info.swarm.local_node_state,
                info.swarm.control_available,
            )
            .to_owned(),
            arch: runhold_protocol::platform::arch(&info.os_type, &info.architecture),
            engine_id: info.id,
            hostname: info.name,
            os: info.operating_system,
            engine_version: info.server_version,
            swarm_node_id: info.swarm.node_id,
            docker_root_dir: info.docker_root_dir,
        })
    }

    /// The allow-listed, scrubbed projection of `docker info` served as the node's inspect
    /// document (`EngineInspect`): node inspect is a manager-only call, while every agent can
    /// describe its own engine.
    ///
    /// # Errors
    ///
    /// When `docker info` fails, or its answer holds a registry CIDR Go would refuse.
    pub async fn engine_inspect(&self, cx: &CallContext) -> Result<Vec<u8>, Error> {
        sanitize_engine_info(self.engine_info(cx).await?)
    }

    /// Whether the engine's cgroup driver gives each container its own cgroup, read now
    /// (`cgroupAccounting`): [`ACCOUNTING_ENGINE_INFO_FAILED`] when `docker info` fails.
    pub async fn cgroup_accounting(&self, cx: &CallContext) -> &'static str {
        match self.engine_info(cx).await {
            Ok(info) => cgroup_accounting(&info.cgroup_driver),
            Err(_) => ACCOUNTING_ENGINE_INFO_FAILED,
        }
    }
}

/// `docker info` answered with a driver that gives each container a cgroup.
pub const ACCOUNTING_CONFIRMED: &str = "confirmed";
/// The `none` driver: the stats API then reports the whole engine for every container.
pub const ACCOUNTING_CGROUP_DRIVER_NONE: &str = "cgroup_driver_none";
/// Any other driver, empty included.
pub const ACCOUNTING_CGROUP_DRIVER_UNKNOWN: &str = "cgroup_driver_unknown";
/// `docker info` did not answer, so nothing could be confirmed.
pub const ACCOUNTING_ENGINE_INFO_FAILED: &str = "engine_info_failed";

/// The accounting a cgroup driver gives (`CgroupAccounting`): an allow-list, so only the drivers
/// known to give each container its own cgroup confirm anything.
#[must_use]
pub fn cgroup_accounting(cgroup_driver: &str) -> &'static str {
    match cgroup_driver {
        "cgroupfs" | "systemd" => ACCOUNTING_CONFIRMED,
        "none" => ACCOUNTING_CGROUP_DRIVER_NONE,
        _ => ACCOUNTING_CGROUP_DRIVER_UNKNOWN,
    }
}

/// `manager`, `worker` or `none` from the Swarm state `docker info` reports.
fn resolve_swarm_role(local_node_state: &str, control_available: bool) -> &'static str {
    if local_node_state != "active" {
        "none"
    } else if control_available {
        "manager"
    } else {
        "worker"
    }
}

/// The allow-listed projection of `docker info` (`engineInspect`), in the Engine API's own field
/// names. Proxy URLs, the Swarm-standalone `SystemStatus` and the raw security options are left
/// out, since any could carry a secret.
#[derive(Serialize)]
#[serde(rename_all = "PascalCase")]
struct EngineInspect {
    #[serde(rename = "ID")]
    id: String,
    name: String,
    server_version: String,
    #[serde(rename = "OSType")]
    os_type: String,
    operating_system: String,
    kernel_version: String,
    architecture: String,
    #[serde(rename = "NCPU")]
    ncpu: i64,
    mem_total: i64,
    driver: String,
    driver_status: Vec<[String; 2]>,
    docker_root_dir: String,
    containers: i64,
    containers_running: i64,
    containers_paused: i64,
    containers_stopped: i64,
    images: i64,
    logging_driver: String,
    cgroup_driver: String,
    cgroup_version: String,
    default_runtime: String,
    runtimes: Vec<String>,
    plugins: InspectPlugins,
    labels: Vec<String>,
    swarm: InspectSwarm,
    warnings: Vec<String>,
    registry_config: InspectRegistry,
}

#[derive(Serialize)]
#[serde(rename_all = "PascalCase")]
struct InspectPlugins {
    volume: Vec<String>,
    network: Vec<String>,
    authorization: Vec<String>,
    log: Vec<String>,
}

#[derive(Serialize)]
#[serde(rename_all = "PascalCase")]
struct InspectSwarm {
    local_node_state: String,
    control_available: bool,
    #[serde(rename = "NodeID")]
    node_id: String,
    node_addr: String,
    managers: i64,
    nodes: i64,
}

/// The registry names and mirrors, not how each index is configured.
#[derive(Serialize)]
#[serde(rename_all = "PascalCase")]
struct InspectRegistry {
    index_configs: Vec<String>,
    mirrors: Vec<String>,
    #[serde(rename = "InsecureRegistryCIDRs")]
    insecure_registry_cidrs: Vec<String>,
}

/// `info` projected onto the allow-list, every string scrubbed of credentials, written with Go's
/// encoding of the generic tree (keys sorted) (`sanitizeEngineInfo`).
fn sanitize_engine_info(info: Info) -> Result<Vec<u8>, Error> {
    let projected = project_engine_info(info)?;
    let mut tree = serde_json::to_value(&projected)
        .map_err(|error| Error::decode("encode engine inspect", &error))?;
    redact_strings(&mut tree);
    runhold_protocol::go_json::to_vec(&runhold_protocol::go_json::Sorted(&tree))
        .map_err(|error| Error::decode("encode redacted engine inspect", &error))
}

fn project_engine_info(info: Info) -> Result<EngineInspect, Error> {
    let registry = info.registry_config.map_or_else(
        || {
            Ok(InspectRegistry {
                index_configs: Vec::new(),
                mirrors: Vec::new(),
                insecure_registry_cidrs: Vec::new(),
            })
        },
        |config| {
            let mut cidrs = Vec::new();
            for cidr in config.insecure_registry_cidrs.unwrap_or_default() {
                // A zero prefix (null or empty) is not a CIDR anyone configured.
                if let Some(cidr) =
                    netip::prefix(cidr.as_deref().unwrap_or("")).map_err(|message| {
                        Error::new(ErrorKind::Other, format!("docker info: {message}"))
                    })?
                {
                    cidrs.push(cidr);
                }
            }
            Ok(InspectRegistry {
                index_configs: keys(config.index_configs),
                mirrors: config.mirrors.unwrap_or_default(),
                insecure_registry_cidrs: cidrs,
            })
        },
    )?;
    Ok(EngineInspect {
        id: info.id,
        name: info.name,
        server_version: info.server_version,
        os_type: info.os_type,
        operating_system: info.operating_system,
        kernel_version: info.kernel_version,
        architecture: info.architecture,
        ncpu: info.ncpu,
        mem_total: info.mem_total,
        driver: info.driver,
        driver_status: info.driver_status.unwrap_or_default(),
        docker_root_dir: info.docker_root_dir,
        containers: info.containers,
        containers_running: info.containers_running,
        containers_paused: info.containers_paused,
        containers_stopped: info.containers_stopped,
        images: info.images,
        logging_driver: info.logging_driver,
        cgroup_driver: info.cgroup_driver,
        cgroup_version: info.cgroup_version,
        default_runtime: info.default_runtime,
        runtimes: keys(info.runtimes),
        plugins: InspectPlugins {
            volume: info.plugins.volume.unwrap_or_default(),
            network: info.plugins.network.unwrap_or_default(),
            authorization: info.plugins.authorization.unwrap_or_default(),
            log: info.plugins.log.unwrap_or_default(),
        },
        labels: info.labels.unwrap_or_default(),
        swarm: InspectSwarm {
            local_node_state: info.swarm.local_node_state,
            control_available: info.swarm.control_available,
            node_id: info.swarm.node_id,
            node_addr: info.swarm.node_addr,
            managers: info.swarm.managers,
            nodes: info.swarm.nodes,
        },
        warnings: info.warnings.unwrap_or_default(),
        registry_config: registry,
    })
}

/// A map's keys, sorted; none for an absent map.
fn keys(map: Option<BTreeMap<String, Value>>) -> Vec<String> {
    map.map(|map| map.into_keys().collect()).unwrap_or_default()
}

/// Every string of the tree scrubbed of credentials (`redactStrings`), so a string field added to
/// the allow-list later is covered too.
fn redact_strings(node: &mut Value) {
    match node {
        Value::String(text) => *text = runhold_protocol::redact::credentials(text),
        Value::Array(items) => items.iter_mut().for_each(redact_strings),
        Value::Object(map) => map.values_mut().for_each(redact_strings),
        Value::Null | Value::Bool(_) | Value::Number(_) => {}
    }
}

#[cfg(test)]
mod tests {
    use docker_client::test_util::Reply;
    use serde_json::json;

    use super::*;
    use crate::test_support::Engine;

    const LEAKED_SECRET: &str = "p4ssw0rd";

    /// Go's `engineInfoFixture`, as the daemon would write it.
    fn engine_info_fixture() -> Value {
        json!({
            "ID": "ENGINE-ID", "Name": "castor", "ServerVersion": "28.5.2", "OSType": "linux",
            "OperatingSystem": "Debian GNU/Linux 12", "KernelVersion": "6.1.0",
            "Architecture": "x86_64", "NCPU": 8, "MemTotal": 34_359_738_368_i64,
            "Driver": "overlay2",
            "DriverStatus": [
                ["Backing Filesystem", "extfs"],
                ["Remote", format!("tcp://u:{LEAKED_SECRET}@store:9000")],
            ],
            "SystemStatus": [["Role", "primary"]],
            "DockerRootDir": "/var/lib/docker", "Containers": 12, "Images": 30,
            "HttpProxy": format!("http://proxyuser:{LEAKED_SECRET}@proxy:3128"),
            "HttpsProxy": format!("http://proxyuser:{LEAKED_SECRET}@proxy:3128"),
            "NoProxy": "localhost",
            "SecurityOptions": ["name=seccomp,profile=builtin"],
            "Labels": ["env=prod", format!("remote=tcp://u:{LEAKED_SECRET}@host:2376")],
            "Warnings": [format!("WARNING: API is accessible on tcp://u:{LEAKED_SECRET}@0.0.0.0:2375")],
            "Runtimes": {"runc": {}, "io.containerd.runc.v2": {}},
            "DefaultRuntime": "runc",
            "Swarm": {
                "LocalNodeState": "active", "ControlAvailable": true, "NodeID": "node-1",
                "NodeAddr": "10.0.0.2", "Managers": 1, "Nodes": 3,
            },
            "RegistryConfig": {
                "IndexConfigs": {"docker.io": {"Name": "docker.io"}},
                "Mirrors": [format!("https://mirroruser:{LEAKED_SECRET}@mirror.example")],
                // The zero prefix, which Go writes as an empty text.
                "InsecureRegistryCIDRs": ["10.0.0.0/8", ""],
            },
        })
    }

    fn sanitize(value: &Value) -> Vec<u8> {
        let info: Info = crate::client::first_value(value.to_string().as_bytes()).unwrap();
        sanitize_engine_info(info).unwrap()
    }

    /// Go: `TestSanitizeEngineInfo_NeverCarriesCredentials`
    #[test]
    fn sanitize_engine_info_never_carries_credentials() {
        let raw = sanitize(&engine_info_fixture());
        let text = String::from_utf8(raw).unwrap();
        assert!(!text.contains(LEAKED_SECRET), "{text}");
        let doc: Value = serde_json::from_str(&text).unwrap();
        assert!(
            doc["Labels"]
                .as_array()
                .unwrap()
                .contains(&json!("remote=tcp://***@host:2376"))
        );
        assert!(
            doc["RegistryConfig"]["Mirrors"]
                .as_array()
                .unwrap()
                .contains(&json!("https://***@mirror.example"))
        );
        assert!(
            doc["Warnings"][0]
                .as_str()
                .unwrap()
                .contains("tcp://***@0.0.0.0:2375")
        );
        assert_eq!(doc["DriverStatus"][1][1], "tcp://***@store:9000");
    }

    /// Go: `TestSanitizeEngineInfo_KeepsOnlyTheAllowList`
    ///
    /// Go: `TestZeroAddresses_StayEmpty_InsecureRegistryCIDRs`
    #[test]
    fn sanitize_engine_info_keeps_only_the_allow_list() {
        let doc: Value = serde_json::from_slice(&sanitize(&engine_info_fixture())).unwrap();
        for excluded in [
            "HttpProxy",
            "HttpsProxy",
            "NoProxy",
            "SystemStatus",
            "SecurityOptions",
        ] {
            assert!(doc.get(excluded).is_none(), "{excluded} must not be served");
        }
        for kept in [
            "ID",
            "Name",
            "ServerVersion",
            "NCPU",
            "MemTotal",
            "Swarm",
            "RegistryConfig",
            "Runtimes",
        ] {
            assert!(doc.get(kept).is_some(), "{kept} missing");
        }
        assert_eq!(doc["Runtimes"], json!(["io.containerd.runc.v2", "runc"]));
        assert_eq!(doc["RegistryConfig"]["IndexConfigs"], json!(["docker.io"]));
        assert_eq!(
            doc["RegistryConfig"]["InsecureRegistryCIDRs"],
            json!(["10.0.0.0/8"])
        );
        assert_eq!(doc["Swarm"]["LocalNodeState"], "active");
        assert_eq!(doc["Swarm"]["Nodes"], 3);
    }

    /// Go: `TestSanitizeEngineInfo_EmptyListsAreNotNull`
    #[test]
    fn sanitize_engine_info_empty_lists_are_not_null() {
        let text = String::from_utf8(sanitize(&json!({}))).unwrap();
        assert!(!text.contains("null"), "{text}");
    }

    /// Go's `pinInfo`: `GET /info` at API 1.47, trimmed to what that daemon sends for the fields
    /// read, plus a few the projection must drop.
    pub(crate) const PIN_INFO: &str = include_str!("../testdata/pin-info.json");

    /// Go: `TestComputedPin_EngineInspect`
    #[tokio::test]
    async fn computed_pin_engine_inspect() {
        let engine = Engine::start(&[("/info", Reply::ok(PIN_INFO))]);
        let raw = engine.client().engine_inspect(&engine.cx()).await.unwrap();
        let got: Value = serde_json::from_slice(&raw).unwrap();
        assert_eq!(
            got,
            json!({
                "ID": "ENGINE-1", "Name": "node-1", "ServerVersion": "27.5.1", "OSType": "linux",
                "OperatingSystem": "Debian GNU/Linux 12 (bookworm)", "KernelVersion": "6.1.0",
                "Architecture": "x86_64", "NCPU": 4, "MemTotal": 8_589_934_592_i64,
                "Driver": "overlay2", "DriverStatus": [["Backing Filesystem", "extfs"]],
                "DockerRootDir": "/var/lib/docker", "Containers": 3, "ContainersRunning": 1,
                "ContainersPaused": 0, "ContainersStopped": 2, "Images": 5,
                "LoggingDriver": "json-file", "CgroupDriver": "systemd", "CgroupVersion": "2",
                "DefaultRuntime": "runc", "Runtimes": ["io.containerd.runc.v2", "runc"],
                "Plugins": {"Volume": ["local"], "Network": ["bridge", "host", "overlay"],
                    "Authorization": [], "Log": ["json-file", "local"]},
                "Labels": [], "Warnings": [],
                "Swarm": {"LocalNodeState": "active", "ControlAvailable": true,
                    "NodeID": "node1id", "NodeAddr": "10.0.0.2", "Managers": 1, "Nodes": 2},
                "RegistryConfig": {"IndexConfigs": ["docker.io", "registry.example"],
                    "Mirrors": [], "InsecureRegistryCIDRs": ["127.0.0.0/8", "::1/128", "10.20.0.0/16"]},
            })
        );
        assert_eq!(engine.sent(), ["GET /v1.47/info"]);
    }

    /// Go: `TestComputedPin_ArchIsNormalisedAtTheBoundary`
    #[tokio::test]
    async fn computed_pin_arch_is_normalised_at_the_boundary() {
        let node = |id: &str, arch: &str| {
            json!({"ID": id, "Version": {"Index": 5},
                "Spec": {"Role": "worker", "Availability": "active"},
                "Description": {"Hostname": id, "Platform": {"Architecture": arch, "OS": "linux"},
                    "Engine": {"EngineVersion": "27.5.1"}, "Resources": {}},
                "Status": {"State": "ready", "Addr": "10.0.0.1"}})
        };
        let nodes = json!([
            node("n-x86", "x86_64"),
            node("n-arm64", "aarch64"),
            node("n-armv7", "armv7l"),
            node("n-oci", "amd64"),
        ])
        .to_string();
        let engine = Engine::start(&[
            ("/info", Reply::ok(PIN_INFO)),
            ("/nodes", Reply::ok(&nodes)),
        ]);
        let info = engine.client().info(&engine.cx()).await.unwrap();
        assert_eq!(info.arch, "amd64");
        let got: BTreeMap<String, String> = engine
            .client()
            .node_list(&engine.cx())
            .await
            .unwrap()
            .into_iter()
            .map(|node| (node.node_id, node.arch))
            .collect();
        assert_eq!(
            got,
            BTreeMap::from(
                [
                    ("n-x86", "amd64"),
                    ("n-arm64", "arm64"),
                    ("n-armv7", "arm/v7"),
                    ("n-oci", "amd64")
                ]
                .map(|(id, arch)| (id.to_owned(), arch.to_owned()))
            )
        );
    }

    /// Go: `TestCgroupAccounting`
    #[test]
    fn cgroup_accounting_cases() {
        for (driver, want) in [
            ("cgroupfs", ACCOUNTING_CONFIRMED),
            ("systemd", ACCOUNTING_CONFIRMED),
            ("none", ACCOUNTING_CGROUP_DRIVER_NONE),
            ("", ACCOUNTING_CGROUP_DRIVER_UNKNOWN),
            ("Systemd", ACCOUNTING_CGROUP_DRIVER_UNKNOWN),
            ("other", ACCOUNTING_CGROUP_DRIVER_UNKNOWN),
        ] {
            assert_eq!(cgroup_accounting(driver), want, "{driver:?}");
        }
    }
}
