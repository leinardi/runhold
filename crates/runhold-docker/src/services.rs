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

//! Swarm services (`internal/dockerclient/services.go` and `servicelist.go`).
//!
//! The list is one `GET /services?status=true`, decoded into this module's own types. Go needed a
//! raw request and a second decode for the deprecated top-level `Spec.Networks`, which its SDK's
//! types no longer carry; these types carry it, so one decode reads both.

use std::collections::{BTreeMap, BTreeSet};

use runhold_protocol::go_json::GoTime;
use runhold_protocol::labels::stack;
use serde::Deserialize;
use serde_json::Value;

use crate::client::{Client, ObjectVersion, rfc3339, swarm_time};
use crate::context::CallContext;
use crate::error::Error;
use crate::refs::ObjectRef;

/// One Swarm service's facts (`ServiceInfo`). Manager-only.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct ServiceInfo {
    /// The service's ID.
    pub service_id: String,
    /// Its name.
    pub name: String,
    /// `replicated`, `global`, `replicated-job`, `global-job`, or `unknown`.
    pub mode: String,
    /// The tasks it should run: the spec's count, or the daemon's for a global service.
    pub replicas_desired: i64,
    /// The tasks it runs.
    pub replicas_running: i64,
    /// The tasks of a job's current run that completed, the daemon's count: unlike the stored
    /// tasks, it leaves out an earlier run's. 0 for a service that is not a job.
    pub completed_tasks: i64,
    /// The image reference without its digest.
    pub image_ref: String,
    /// The digest the reference is pinned to, empty for none.
    pub image_digest: String,
    /// The image as declared, digest included.
    pub declared_image_ref: String,
    /// The stack namespace label.
    pub stack: String,
    /// `published:target/protocol` per port; `None` for none.
    pub ports: Option<Vec<String>>,
    /// The service labels; `None` when the engine sent none.
    pub labels: Option<BTreeMap<String, String>>,
    /// When this was read, RFC 3339 UTC.
    pub collected_at: String,
    /// Swarm's creation time, RFC 3339 UTC; empty for unknown.
    pub created_at: String,
    /// Swarm's raft object version, which orders writes across managers.
    pub version: i64,
    /// Docker's update state, empty when no update ever ran.
    pub update_state: String,
    /// Docker's update message.
    pub update_message: String,
    /// When the update started, RFC 3339 UTC; empty for unknown.
    pub update_started_at: String,
    /// When the update completed, RFC 3339 UTC; empty for unknown.
    pub update_completed_at: String,
    /// The previous spec's declared image, empty without one.
    pub previous_image_ref: String,
    /// The networks it is attached to; never `None`.
    pub network_refs: Vec<ObjectRef>,
    /// The configs it mounts; never `None`.
    pub config_refs: Vec<ObjectRef>,
    /// The secrets it mounts; never `None`.
    pub secret_refs: Vec<ObjectRef>,
}

/// `GET /services` items, the fields read, as moby's `swarm.Service` plus the deprecated
/// `Spec.Networks`.
#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
pub(crate) struct Service {
    #[serde(rename = "ID")]
    pub(crate) id: String,
    version: ObjectVersion,
    created_at: GoTime,
    pub(crate) spec: ServiceSpec,
    previous_spec: Option<ServiceSpec>,
    endpoint: Endpoint,
    update_status: Option<UpdateStatus>,
    #[serde(rename = "ServiceStatus")]
    status: Option<ServiceStatus>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
pub(crate) struct ServiceSpec {
    name: String,
    labels: Option<BTreeMap<String, String>>,
    pub(crate) task_template: TaskSpec,
    mode: Mode,
    /// The deprecated top-level networks, still on services created by clients older than API
    /// 1.44 and reported so by daemons older than Docker 29.
    networks: Option<Vec<NetworkAttachment>>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
pub(crate) struct TaskSpec {
    pub(crate) container_spec: Option<ContainerSpec>,
    networks: Option<Vec<NetworkAttachment>>,
    pub(crate) log_driver: Option<LogDriver>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
pub(crate) struct ContainerSpec {
    pub(crate) image: String,
    #[serde(rename = "TTY")]
    pub(crate) tty: bool,
    configs: Option<Vec<Option<ConfigReference>>>,
    secrets: Option<Vec<Option<SecretReference>>>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
pub(crate) struct LogDriver {
    pub(crate) name: String,
    pub(crate) options: Option<std::collections::HashMap<String, String>>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct ConfigReference {
    #[serde(rename = "ConfigID")]
    config_id: String,
    config_name: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct SecretReference {
    #[serde(rename = "SecretID")]
    secret_id: String,
    secret_name: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct NetworkAttachment {
    target: String,
}

/// The mode; Go tells the four apart by which pointer is set.
#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Mode {
    replicated: Option<Replicated>,
    global: Option<Value>,
    replicated_job: Option<ReplicatedJob>,
    global_job: Option<Value>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Replicated {
    replicas: Option<u64>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct ReplicatedJob {
    total_completions: Option<u64>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Endpoint {
    ports: Option<Vec<PortConfig>>,
    #[serde(rename = "VirtualIPs")]
    virtual_ips: Option<Vec<VirtualIp>>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct PortConfig {
    protocol: String,
    target_port: u32,
    published_port: u32,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct VirtualIp {
    #[serde(rename = "NetworkID")]
    network_id: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct UpdateStatus {
    state: String,
    started_at: Option<GoTime>,
    completed_at: Option<GoTime>,
    message: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
#[expect(
    clippy::struct_field_names,
    reason = "the fields are Docker's ServiceStatus keys as PascalCase spells them; dropping the \
              shared suffix would take a serde rename per field to restore the API's own names"
)]
struct ServiceStatus {
    running_tasks: u64,
    desired_tasks: u64,
    completed_tasks: u64,
}

impl Client {
    /// Every Swarm service with its task counts (`ListServices`). Manager-only.
    ///
    /// # Errors
    ///
    /// When the list fails (`service list: …`).
    pub async fn list_services(&self, cx: &CallContext) -> Result<Vec<ServiceInfo>, Error> {
        // Go's raw list never lists at a version nobody agreed on.
        let settled = self.settled(cx, crate::client::Negotiation::Strict).await?;
        let body = self
            .send(cx, "service list", &settled, "/services", "status=true")
            .await?;
        let services: Vec<Service> = crate::client::first_value::<Option<Vec<Service>>>(&body)
            .map_err(|error| Error::decode("service list", &error))?
            .unwrap_or_default();
        let now = rfc3339(self.now());
        Ok(services
            .iter()
            .map(|service| service_info_from_swarm(service, &now))
            .collect())
    }
}

fn service_info_from_swarm(service: &Service, collected_at: &str) -> ServiceInfo {
    let (mode, mut desired) = resolve_service_mode(service);
    let (mut running, mut completed) = (0, 0);
    if let Some(status) = &service.status {
        running = status.running_tasks.cast_signed();
        completed = status.completed_tasks.cast_signed();
        // A global service declares no count, so the daemon's desired count is the only answer.
        if service.spec.mode.global.is_some() || service.spec.mode.global_job.is_some() {
            desired = status.desired_tasks.cast_signed();
        }
    }
    let declared = service
        .spec
        .task_template
        .container_spec
        .as_ref()
        .map(|spec| spec.image.clone())
        .unwrap_or_default();
    let (image_ref, image_digest) = split_image(&declared);
    let update = service.update_status.as_ref();
    ServiceInfo {
        service_id: service.id.clone(),
        name: service.spec.name.clone(),
        mode: mode.to_owned(),
        replicas_desired: desired,
        replicas_running: running,
        completed_tasks: completed,
        image_ref,
        image_digest,
        declared_image_ref: declared,
        stack: service
            .spec
            .labels
            .as_ref()
            .and_then(|labels| labels.get(stack::NAMESPACE))
            .cloned()
            .unwrap_or_default(),
        ports: format_service_ports(service.endpoint.ports.as_deref().unwrap_or_default()),
        labels: service.spec.labels.clone(),
        collected_at: collected_at.to_owned(),
        created_at: format_swarm_time(Some(&service.created_at)),
        version: service.version.as_i64(),
        update_state: update
            .map(|status| status.state.clone())
            .unwrap_or_default(),
        update_message: update
            .map(|status| status.message.clone())
            .unwrap_or_default(),
        update_started_at: update
            .map(|status| format_swarm_time(status.started_at.as_ref()))
            .unwrap_or_default(),
        update_completed_at: update
            .map(|status| format_swarm_time(status.completed_at.as_ref()))
            .unwrap_or_default(),
        previous_image_ref: service
            .previous_spec
            .as_ref()
            .and_then(|spec| spec.task_template.container_spec.as_ref())
            .map(|spec| spec.image.clone())
            .unwrap_or_default(),
        network_refs: resolve_service_network_refs(service),
        config_refs: resolve_mounted_refs(service, config_refs),
        secret_refs: resolve_mounted_refs(service, secret_refs),
    }
}

fn config_refs(spec: &ContainerSpec) -> Vec<ObjectRef> {
    spec.configs
        .iter()
        .flatten()
        .flatten()
        .map(|reference| ObjectRef {
            id: reference.config_id.clone(),
            name: reference.config_name.clone(),
            target: String::new(),
        })
        .collect()
}

fn secret_refs(spec: &ContainerSpec) -> Vec<ObjectRef> {
    spec.secrets
        .iter()
        .flatten()
        .flatten()
        .map(|reference| ObjectRef {
            id: reference.secret_id.clone(),
            name: reference.secret_name.clone(),
            target: String::new(),
        })
        .collect()
}

/// Every network the service is attached to, from the three places Docker reports them, without
/// guessing what an ambiguous target means (`resolveServiceNetworkRefs`): a declared target that
/// is a known virtual IP's network ID is an ID, any other declared target stays a `target` for the
/// controller to resolve (a `dnsrr` service has no virtual IPs, so absence proves nothing), and a
/// virtual IP no declaration named comes last, as an ID. Never `None`.
fn resolve_service_network_refs(service: &Service) -> Vec<ObjectRef> {
    let virtual_ips = service.endpoint.virtual_ips.as_deref().unwrap_or_default();
    let known_ids: BTreeSet<&str> = virtual_ips
        .iter()
        .map(|vip| vip.network_id.as_str())
        .filter(|id| !id.is_empty())
        .collect();
    let specs = specs_in_use(service);
    // The current location in each spec in use, then the deprecated top-level one, which services
    // created by older clients still populate instead.
    let declared = specs
        .iter()
        .flat_map(|spec| spec.task_template.networks.iter().flatten())
        .chain(specs.iter().flat_map(|spec| spec.networks.iter().flatten()))
        .map(|attachment| attachment.target.as_str());
    let mut refs = Vec::new();
    let mut seen_ids = BTreeSet::new();
    let mut seen_targets = BTreeSet::new();
    for target in declared {
        if target.is_empty() {
            continue;
        }
        if known_ids.contains(target) {
            if seen_ids.insert(target) {
                refs.push(ObjectRef {
                    id: target.to_owned(),
                    ..ObjectRef::default()
                });
            }
        } else if seen_targets.insert(target) {
            refs.push(ObjectRef {
                target: target.to_owned(),
                ..ObjectRef::default()
            });
        }
    }
    for vip in virtual_ips {
        let id = vip.network_id.as_str();
        if !id.is_empty() && seen_ids.insert(id) {
            refs.push(ObjectRef {
                id: id.to_owned(),
                ..ObjectRef::default()
            });
        }
    }
    refs
}

/// The configs or secrets the specs in use mount, identity only, first sighting kept
/// (`resolveServiceConfigRefs`, `resolveServiceSecretRefs`). Never `None`.
fn resolve_mounted_refs(
    service: &Service,
    mounted: fn(&ContainerSpec) -> Vec<ObjectRef>,
) -> Vec<ObjectRef> {
    let mut refs = Vec::new();
    for spec in specs_in_use(service) {
        let Some(container) = &spec.task_template.container_spec else {
            continue;
        };
        for reference in mounted(container) {
            if !refs.contains(&reference) {
                refs.push(reference);
            }
        }
    }
    refs
}

/// The specs whose references running tasks may back (`specsInUse`): the current one, and the
/// previous one while a rollout is in flight, when old and new tasks run side by side.
fn specs_in_use(service: &Service) -> Vec<&ServiceSpec> {
    let mut specs = vec![&service.spec];
    if let Some(previous) = &service.previous_spec
        && rollout_in_flight(service)
    {
        specs.push(previous);
    }
    specs
}

/// Whether Docker's update status says the service has not converged on one spec
/// (`rolloutInFlight`). A state this build does not know counts as in flight: assuming
/// convergence would retire references tasks may still use.
fn rollout_in_flight(service: &Service) -> bool {
    service
        .update_status
        .as_ref()
        .is_some_and(|status| !matches!(status.state.as_str(), "completed" | "rollback_completed"))
}

/// `UTC().Format(time.RFC3339)`, empty for an absent or zero time (`formatSwarmTime`).
fn format_swarm_time(time: Option<&GoTime>) -> String {
    time.filter(|time| !time.is_zero())
        .map(swarm_time)
        .unwrap_or_default()
}

fn resolve_service_mode(service: &Service) -> (&'static str, i64) {
    let mode = &service.spec.mode;
    if let Some(replicated) = &mode.replicated {
        ("replicated", replicated.replicas.unwrap_or(0).cast_signed())
    } else if mode.global.is_some() {
        ("global", 0)
    } else if let Some(job) = &mode.replicated_job {
        (
            "replicated-job",
            job.total_completions.unwrap_or(0).cast_signed(),
        )
    } else if mode.global_job.is_some() {
        ("global-job", 0)
    } else {
        ("unknown", 0)
    }
}

/// The image split at its first `@` into the reference and the digest.
fn split_image(image: &str) -> (String, String) {
    image.split_once('@').map_or_else(
        || (image.to_owned(), String::new()),
        |(reference, digest)| (reference.to_owned(), digest.to_owned()),
    )
}

fn format_service_ports(ports: &[PortConfig]) -> Option<Vec<String>> {
    if ports.is_empty() {
        return None;
    }
    Some(
        ports
            .iter()
            .map(|port| {
                format!(
                    "{}:{}/{}",
                    port.published_port, port.target_port, port.protocol
                )
            })
            .collect(),
    )
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    pub(super) fn service(value: &Value) -> Service {
        crate::client::first_value(value.to_string().as_bytes()).unwrap()
    }

    /// Go: `TestServiceInfoFromSwarm_NoUpdateInProgress`
    #[test]
    fn service_info_from_swarm_no_update_in_progress() {
        let info = service_info_from_swarm(
            &service(&json!({"ID": "svc1", "Spec": {"Name": "web"}})),
            "2026-01-02T15:04:05Z",
        );
        assert_eq!(info.update_state, "");
        assert_eq!(info.update_message, "");
        assert_eq!(info.update_started_at, "");
        assert_eq!(info.update_completed_at, "");
        assert_eq!(info.previous_image_ref, "");
    }

    /// Go: `TestServiceInfoFromSwarm_CreatedAt`
    #[test]
    fn service_info_from_swarm_created_at() {
        let info = service_info_from_swarm(
            &service(&json!({
                "ID": "svc1",
                "CreatedAt": "2026-04-02T11:30:00+02:00",
                "Spec": {"Name": "web"},
            })),
            "2026-05-01T00:00:00Z",
        );
        assert_eq!(info.created_at, "2026-04-02T09:30:00Z");
    }

    /// Go: `TestServiceInfoFromSwarm_ZeroCreatedAtIsUnknown`
    #[test]
    fn service_info_from_swarm_zero_created_at_is_unknown() {
        for created in [json!(null), json!("0001-01-01T00:00:00Z")] {
            let info = service_info_from_swarm(
                &service(&json!({"ID": "svc1", "CreatedAt": created, "Spec": {"Name": "web"}})),
                "2026-05-01T00:00:00Z",
            );
            assert_eq!(info.created_at, "", "{created}");
        }
    }

    /// Go: `TestServiceInfoFromSwarm_RollbackInProgress`
    #[test]
    fn service_info_from_swarm_rollback_in_progress() {
        let info = service_info_from_swarm(
            &service(&json!({
                "ID": "svc1",
                "Spec": {"Name": "web"},
                "PreviousSpec": {"TaskTemplate": {"ContainerSpec": {"Image": "nginx:1.26"}}},
                "UpdateStatus": {
                    "State": "rollback_started",
                    "Message": "update failed: task rejected",
                    "StartedAt": "2026-01-02T15:04:05Z",
                },
            })),
            "2026-01-02T15:05:00Z",
        );
        assert_eq!(info.update_state, "rollback_started");
        assert_eq!(info.update_message, "update failed: task rejected");
        assert_eq!(info.update_started_at, "2026-01-02T15:04:05Z");
        assert_eq!(info.update_completed_at, "", "rollback still in progress");
        assert_eq!(info.previous_image_ref, "nginx:1.26");
    }

    /// Go: `TestServiceInfoFromSwarm_DesiredCount`
    #[test]
    fn service_info_from_swarm_desired_count() {
        let cases = [
            (
                "replicated reads its spec",
                json!({"Replicated": {"Replicas": 2}}),
                json!({"RunningTasks": 2, "DesiredTasks": 2}),
                2,
            ),
            (
                "global reads the daemon",
                json!({"Global": {}}),
                json!({"RunningTasks": 1, "DesiredTasks": 3}),
                3,
            ),
            (
                "global job reads the daemon",
                json!({"GlobalJob": {}}),
                json!({"DesiredTasks": 0, "CompletedTasks": 3}),
                0,
            ),
            (
                "global without a status",
                json!({"Global": {}}),
                json!(null),
                0,
            ),
        ];
        for (name, mode, status, want) in cases {
            let info = service_info_from_swarm(
                &service(&json!({"Spec": {"Mode": mode}, "ServiceStatus": status})),
                "",
            );
            assert_eq!(info.replicas_desired, want, "{name}");
        }
    }

    /// A job's completions are the daemon's count for its current run: the stored tasks also keep
    /// an earlier run's (QA-160). A service the daemon sent no status for has none.
    #[test]
    fn a_job_reads_the_daemons_completed_count() {
        let cases = [
            (
                json!({"ReplicatedJob": {"TotalCompletions": 3}}),
                json!({"RunningTasks": 1, "DesiredTasks": 1, "CompletedTasks": 2}),
                2,
            ),
            (
                json!({"GlobalJob": {}}),
                json!({"DesiredTasks": 0, "CompletedTasks": 3}),
                3,
            ),
            (json!({"GlobalJob": {}}), json!(null), 0),
        ];
        for (mode, status, want) in cases {
            let info = service_info_from_swarm(
                &service(&json!({"Spec": {"Mode": mode}, "ServiceStatus": status})),
                "",
            );
            assert_eq!(info.completed_tasks, want, "{mode} {status}");
        }
    }

    /// Go: `TestResolveServiceMode_JobModesUseTheAPISpelling`
    #[test]
    fn resolve_service_mode_job_modes_use_the_api_spelling() {
        let cases = [
            (
                "replicated job",
                json!({"ReplicatedJob": {"TotalCompletions": 3}}),
                ("replicated-job", 3),
            ),
            ("global job", json!({"GlobalJob": {}}), ("global-job", 0)),
        ];
        for (name, mode, want) in cases {
            let got = resolve_service_mode(&service(&json!({"Spec": {"Mode": mode}})));
            assert_eq!(got, want, "{name}");
        }
    }

    fn refs_of(value: &Value) -> Vec<ObjectRef> {
        resolve_service_network_refs(&service(value))
    }

    fn id(id: &str) -> ObjectRef {
        ObjectRef {
            id: id.to_owned(),
            ..ObjectRef::default()
        }
    }

    fn target(target: &str) -> ObjectRef {
        ObjectRef {
            target: target.to_owned(),
            ..ObjectRef::default()
        }
    }

    fn joined(refs: &[ObjectRef]) -> Vec<String> {
        refs.iter()
            .map(|reference| format!("{}|{}|{}", reference.id, reference.name, reference.target))
            .collect()
    }

    /// Go: `TestResolveServiceNetworkRefs_IDsAndNamesNotGuessed`
    #[test]
    fn resolve_service_network_refs_ids_and_names_not_guessed() {
        let got = refs_of(&json!({
            "Spec": {"TaskTemplate": {"Networks": [
                {"Target": "net-resolved-id"}, {"Target": "frontend"}, {"Target": ""},
            ]}},
            "Endpoint": {"VirtualIPs": [{"NetworkID": "net-resolved-id"}, {"NetworkID": "net-ingress"}]},
        }));
        assert_eq!(
            got,
            [id("net-resolved-id"), target("frontend"), id("net-ingress")]
        );
    }

    /// Go: `TestRealExtractionPathsNeverReturnNilForEmpty` (the service half)
    #[test]
    fn real_extraction_paths_never_return_nil_for_empty() {
        let info = service_info_from_swarm(&service(&json!({"ID": "bare"})), "");
        assert!(info.network_refs.is_empty());
        assert!(info.config_refs.is_empty());
        assert!(info.secret_refs.is_empty());
    }

    /// Go: `TestResolveServiceNetworkRefs_DNSRRServiceHasNoVirtualIPs`
    #[test]
    fn resolve_service_network_refs_dnsrr_service_has_no_virtual_ips() {
        let got = refs_of(&json!({"Spec": {
            "TaskTemplate": {"Networks": [{"Target": "o8dm4dnnhzu9x1n1nqk3xhpzy"}, {"Target": "frontend"}]},
            "EndpointSpec": {"Mode": "dnsrr"},
        }}));
        assert_eq!(
            got,
            [target("o8dm4dnnhzu9x1n1nqk3xhpzy"), target("frontend")]
        );
        assert!(got.iter().all(|reference| reference.name.is_empty()));
    }

    /// Go: `TestResolveServiceNetworkRefs_DeprecatedTopLevelSpec`
    #[test]
    fn resolve_service_network_refs_deprecated_top_level_spec() {
        let got = refs_of(&json!({
            "ID": "legacy",
            "Spec": {"Name": "legacy", "Networks": [{"Target": "legacy-net"}]},
        }));
        assert_eq!(got, [target("legacy-net")]);
    }

    /// Go: `TestResolveServiceNetworkRefs_DeduplicatesAcrossSources`
    #[test]
    fn resolve_service_network_refs_deduplicates_across_sources() {
        let got = refs_of(&json!({
            "ID": "both",
            "Spec": {
                "Name": "both",
                "TaskTemplate": {"Networks": [{"Target": "shared"}, {"Target": "shared"}]},
                "Networks": [{"Target": "shared"}],
            },
            "Endpoint": {"VirtualIPs": [{"NetworkID": "vip"}, {"NetworkID": "vip"}]},
        }));
        assert_eq!(got, [target("shared"), id("vip")]);
    }

    /// Go: `TestResolveServiceNetworkRefs_None`
    #[test]
    fn resolve_service_network_refs_none() {
        assert!(refs_of(&json!({})).is_empty());
    }

    /// Go: `TestResolveServiceConfigAndSecretRefs_IdentityOnly`
    #[test]
    fn resolve_service_config_and_secret_refs_identity_only() {
        let svc = service(&json!({"Spec": {"TaskTemplate": {"ContainerSpec": {
            "Configs": [
                {"ConfigID": "cfg-1", "ConfigName": "nginx-conf", "File": {"Name": "/etc/nginx.conf"}},
                null,
            ],
            "Secrets": [
                {"SecretID": "sec-1", "SecretName": "db-password", "File": {"Name": "/run/secrets/db"}},
                null,
            ],
        }}}}));
        assert_eq!(
            joined(&resolve_mounted_refs(&svc, config_refs)),
            ["cfg-1|nginx-conf|"]
        );
        assert_eq!(
            joined(&resolve_mounted_refs(&svc, secret_refs)),
            ["sec-1|db-password|"]
        );
    }

    /// A service mid-rollout whose previous spec references objects the current one no longer
    /// does (Go's `updatingService`).
    fn updating_service(state: &Value) -> Value {
        let spec = |net: &str, cfg: &str, sec: &str| {
            json!({"TaskTemplate": {
                "Networks": [{"Target": format!("{net}-net")}],
                "ContainerSpec": {
                    "Configs": [{"ConfigID": format!("cfg-{cfg}"), "ConfigName": format!("{cfg}-conf")}],
                    "Secrets": [{"SecretID": format!("sec-{sec}"), "SecretName": format!("{sec}-secret")}],
                },
            }})
        };
        json!({
            "Spec": spec("new", "new", "new"),
            "PreviousSpec": spec("old", "old", "old"),
            "UpdateStatus": {"State": state},
        })
    }

    /// Go: `TestResolveServiceRefs_InFlightRolloutIncludesPreviousSpec`
    #[test]
    fn resolve_service_refs_in_flight_rollout_includes_previous_spec() {
        for state in ["updating", "paused", "rollback_started", "rollback_paused"] {
            let svc = service(&updating_service(&json!(state)));
            assert_eq!(
                joined(&resolve_mounted_refs(&svc, config_refs)),
                ["cfg-new|new-conf|", "cfg-old|old-conf|"],
                "{state}"
            );
            assert_eq!(
                joined(&resolve_mounted_refs(&svc, secret_refs)),
                ["sec-new|new-secret|", "sec-old|old-secret|"],
                "{state}"
            );
            assert_eq!(
                joined(&resolve_service_network_refs(&svc)),
                ["||new-net", "||old-net"],
                "{state}"
            );
        }
    }

    /// Go: `TestResolveServiceRefs_ConvergedRolloutRetiresPreviousSpec`
    #[test]
    fn resolve_service_refs_converged_rollout_retires_previous_spec() {
        for state in ["completed", "rollback_completed"] {
            let svc = service(&updating_service(&json!(state)));
            assert_eq!(
                joined(&resolve_mounted_refs(&svc, config_refs)),
                ["cfg-new|new-conf|"]
            );
            assert_eq!(
                joined(&resolve_mounted_refs(&svc, secret_refs)),
                ["sec-new|new-secret|"]
            );
            assert_eq!(joined(&resolve_service_network_refs(&svc)), ["||new-net"]);
        }
    }

    /// Go: `TestResolveServiceRefs_UnknownUpdateStateKeepsPreviousSpec`
    #[test]
    fn resolve_service_refs_unknown_update_state_keeps_previous_spec() {
        let svc = service(&updating_service(&json!("some_future_state")));
        assert_eq!(
            joined(&resolve_mounted_refs(&svc, config_refs)),
            ["cfg-new|new-conf|", "cfg-old|old-conf|"]
        );
    }

    /// Go: `TestResolveServiceRefs_NeverUpdatedIgnoresPreviousSpec`
    #[test]
    fn resolve_service_refs_never_updated_ignores_previous_spec() {
        let mut value = updating_service(&json!("completed"));
        value["UpdateStatus"] = Value::Null;
        let svc = service(&value);
        assert_eq!(
            joined(&resolve_mounted_refs(&svc, config_refs)),
            ["cfg-new|new-conf|"]
        );
    }

    /// Go: `TestResolveServiceRefs_DeduplicatesAcrossSpecs`
    #[test]
    fn resolve_service_refs_deduplicates_across_specs() {
        let mut value = updating_service(&json!("updating"));
        value["PreviousSpec"]["TaskTemplate"]["ContainerSpec"]["Configs"] =
            json!([{"ConfigID": "cfg-new", "ConfigName": "new-conf"}]);
        let svc = service(&value);
        assert_eq!(
            joined(&resolve_mounted_refs(&svc, config_refs)),
            ["cfg-new|new-conf|"]
        );
    }

    /// Go: `TestResolveServiceConfigAndSecretRefs_NilContainerSpec`
    #[test]
    fn resolve_service_config_and_secret_refs_nil_container_spec() {
        let svc = service(&json!({}));
        assert!(resolve_mounted_refs(&svc, config_refs).is_empty());
        assert!(resolve_mounted_refs(&svc, secret_refs).is_empty());
    }
}

#[cfg(test)]
#[path = "services_list_tests.rs"]
mod list_tests;
