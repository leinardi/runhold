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

//! Containers as the inventory reads them (`internal/dockerclient/containers.go`): the list, with
//! each container's state from its inspect and each image's digests and platform from one inspect
//! per image, and one container's mounts with their host sources.

use std::collections::{BTreeMap, BTreeSet};

use runhold_protocol::go_json::GoTime;
use runhold_protocol::labels::compose;
use serde::Deserialize;
use tracing::warn;

use crate::client::{Client, path_id, rfc3339};
use crate::context::CallContext;
use crate::error::{Error, ErrorKind};
use crate::netip;
use crate::refs::{MountRef, ObjectRef};

const LABEL_SWARM_TASK_ID: &str = "com.docker.swarm.task.id";
const LABEL_SWARM_SERVICE_ID: &str = "com.docker.swarm.service.id";

/// One container's facts (`ContainerInfo`).
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct ContainerInfo {
    /// The container's ID.
    pub container_id: String,
    /// Its first name, without the leading `/`.
    pub name: String,
    /// The image reference it was declared with (the config's when the list reports an image ID).
    pub image_ref: String,
    /// The image's ID.
    pub image_id: String,
    /// The first repo digest matching the reference, `nginx@sha256:…`.
    pub image_digest: String,
    /// Every repo digest of the image, from its inspect.
    pub repo_digests: Option<Vec<String>>,
    /// The run state (`running`, `exited`, …).
    pub status: String,
    /// Docker's healthcheck verdict, empty without a healthcheck; from the inspect.
    pub health_status: String,
    /// The daemon's restart counter; from the inspect.
    pub restart_count: i64,
    /// Whether the inspect answered, so the zero values above are readings.
    pub state_known: bool,
    /// `ip:public->private/type` or `private/type` per port; `None` for none.
    pub ports: Option<Vec<String>>,
    /// The labels; `None` when the engine sent none.
    pub labels: Option<BTreeMap<String, String>>,
    /// The Swarm node ID, filled by the collector.
    pub node_id: String,
    /// The Compose project label.
    pub compose_project: String,
    /// The Compose service label.
    pub compose_service: String,
    /// The Swarm task ID label.
    pub swarm_task_id: String,
    /// The Swarm service ID label.
    pub swarm_service_id: String,
    /// When it was created, RFC 3339 UTC.
    pub created_at: String,
    /// When it last started, RFC 3339 UTC, empty for never; from the inspect.
    pub started_at: String,
    /// When it last stopped, RFC 3339 UTC, empty for never; from the inspect.
    pub finished_at: String,
    /// When this was read, RFC 3339 UTC.
    pub collected_at: String,
    /// The last exit code; `None` when the inspect did not answer.
    pub exit_code: Option<i64>,
    /// Whether it was killed for memory; `None` when the inspect did not answer.
    pub oom_killed: Option<bool>,
    /// Why it could not start; `None` when the inspect did not answer.
    pub error: Option<String>,
    /// The networks it is attached to, sorted by name; never `None`.
    pub networks: Vec<ObjectRef>,
    /// Its mounts, in Docker's order; never `None`.
    pub mounts: Vec<MountRef>,
    /// The container's own platform's OS, empty for unknown.
    pub platform_os: String,
    /// The container's own platform's architecture, empty for unknown.
    pub platform_arch: String,
}

/// One container mount with its host source (`BindMount`), read for the agent's own container.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct BindMount {
    /// The mount type.
    pub mount_type: String,
    /// The host path.
    pub source: String,
    /// The path inside the container.
    pub destination: String,
}

/// `GET /containers/json` items, as moby's `container.Summary` decodes them.
#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Summary {
    id: String,
    names: Option<Vec<String>>,
    image: String,
    #[serde(rename = "ImageID")]
    image_id: String,
    image_manifest_descriptor: Option<Descriptor>,
    created: i64,
    ports: Option<Vec<Port>>,
    labels: Option<BTreeMap<String, String>>,
    state: String,
    network_settings: Option<NetworkSettings>,
    mounts: Option<Vec<SummaryMount>>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Descriptor {
    platform: Option<Platform>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Platform {
    architecture: String,
    os: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Port {
    #[serde(rename = "IP")]
    ip: String,
    #[serde(rename = "PrivatePort")]
    private: u16,
    #[serde(rename = "PublicPort")]
    public: u16,
    #[serde(rename = "Type")]
    protocol: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct NetworkSettings {
    networks: Option<BTreeMap<String, Option<Endpoint>>>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Endpoint {
    #[serde(rename = "NetworkID")]
    network_id: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct SummaryMount {
    #[serde(rename = "Type")]
    mount_type: String,
    name: String,
    source: String,
    destination: String,
    driver: String,
}

/// `GET /containers/{id}/json`, the fields read, as moby's `container.InspectResponse`.
#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Inspect {
    config: Option<InspectConfig>,
    state: Option<State>,
    restart_count: i64,
    mounts: Option<Vec<SummaryMount>>,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct InspectConfig {
    image: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct State {
    health: Option<Health>,
    started_at: String,
    finished_at: String,
    exit_code: i64,
    #[serde(rename = "OOMKilled")]
    oom_killed: bool,
    error: String,
}

#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct Health {
    status: String,
}

/// `GET /images/{id}/json`, the fields read.
#[derive(Debug, Default, Deserialize)]
#[serde(default, rename_all = "PascalCase")]
struct ImageInspect {
    repo_digests: Option<Vec<String>>,
    os: String,
    architecture: String,
}

/// What one image inspect tells about the image a container runs.
#[derive(Debug, Default)]
struct ImageFacts {
    repo_digests: Option<Vec<String>>,
    os: String,
    arch: String,
}

impl Client {
    /// Every container, running and stopped (`ListContainers`): the list, then one inspect per
    /// container for its state and one per image for its digests and platform. A failed inspect
    /// leaves those fields unset and the container still reported.
    ///
    /// # Errors
    ///
    /// When the list fails (`container list: …`), or with the failed inspect's error once `cx`
    /// has ended: every inspect after it would fail the same way, one warning each, for a list
    /// nobody is waiting for.
    pub async fn list_containers(&self, cx: &CallContext) -> Result<Vec<ContainerInfo>, Error> {
        let containers: Vec<Summary> = self
            .get::<Option<Vec<Summary>>>(cx, "container list", "/containers/json", "all=1")
            .await?
            .unwrap_or_default();
        let image_ids: BTreeSet<&str> = containers
            .iter()
            .map(|summary| summary.image_id.as_str())
            .filter(|id| !id.is_empty())
            .collect();
        let mut facts_for: BTreeMap<String, ImageFacts> = BTreeMap::new();
        for image_id in image_ids {
            match self.inspect_image(cx, image_id).await {
                Ok(inspected) => {
                    facts_for.insert(
                        image_id.to_owned(),
                        ImageFacts {
                            // An answered inspect knows the list, so an image with none (built or
                            // loaded locally) reports an empty one; a failed inspect reports none.
                            repo_digests: Some(inspected.repo_digests.unwrap_or_default()),
                            os: inspected.os,
                            arch: inspected.architecture,
                        },
                    );
                }
                Err(error) if cx.err().is_some() => return Err(error),
                Err(error) => warn!(
                    imageID = image_id,
                    err = %error,
                    "image inspect failed; digest and platform fields will be empty"
                ),
            }
        }
        let now = rfc3339(self.now());
        let mut result = Vec::with_capacity(containers.len());
        for summary in &containers {
            let mut info = container_info_from_summary(summary, &now)?;
            self.apply_container_state(cx, &mut info).await?;
            let no_facts = ImageFacts::default();
            apply_image_facts(
                &mut info,
                facts_for.get(&summary.image_id).unwrap_or(&no_facts),
            );
            result.push(info);
        }
        Ok(result)
    }

    async fn inspect_image(&self, cx: &CallContext, image_id: &str) -> Result<ImageInspect, Error> {
        if image_id.is_empty() {
            return Err(Error::new(
                ErrorKind::NotFound,
                format!("Error: No such image: {image_id}"),
            ));
        }
        let path = format!(
            "/images/{}/json",
            docker_client::raw_get::escape_id(image_id)
        );
        self.get(cx, "image inspect", &path, "").await
    }

    async fn inspect_container(&self, cx: &CallContext, id: &str) -> Result<Inspect, Error> {
        let path = format!(
            "/containers/{}/json",
            path_id("container inspect", "container", id)?
        );
        self.get(cx, "container inspect", &path, "").await
    }

    /// Fills what the list does not carry from the container's inspect: health, restarts, the run
    /// times, the exit and the start error (`applyContainerState`). A failed inspect leaves them
    /// unknown, unless `cx` has ended: that error is the list's.
    async fn apply_container_state(
        &self,
        cx: &CallContext,
        info: &mut ContainerInfo,
    ) -> Result<(), Error> {
        let inspected = match self.inspect_container(cx, &info.container_id).await {
            Ok(inspected) => inspected,
            Err(error) if cx.err().is_some() => return Err(error),
            Err(error) => {
                warn!(
                    containerID = info.container_id,
                    err = %error,
                    "container inspect failed; its health, restarts and run state stay unknown"
                );
                return Ok(());
            }
        };
        // The list reports the image ID in place of the reference once the tag moved; the
        // container's config still holds the reference it was declared with.
        if let Some(config) = &inspected.config
            && !config.image.is_empty()
            && ref_is_image_id(&info.image_ref, &info.image_id)
        {
            info.image_ref.clone_from(&config.image);
        }
        let Some(state) = inspected.state else {
            return Ok(());
        };
        info.state_known = true;
        info.restart_count = inspected.restart_count;
        if let Some(health) = state.health {
            info.health_status = health.status;
        }
        info.started_at = inspect_time(&state.started_at);
        info.finished_at = inspect_time(&state.finished_at);
        info.exit_code = Some(state.exit_code);
        info.oom_killed = Some(state.oom_killed);
        info.error = Some(state.error);
        Ok(())
    }

    /// One container's mounts with their host sources (`ContainerMounts`).
    ///
    /// # Errors
    ///
    /// When the inspect fails (`inspect container "<id>": …`).
    pub async fn container_mounts(
        &self,
        cx: &CallContext,
        container_id: &str,
    ) -> Result<Vec<BindMount>, Error> {
        let context = format!(
            "inspect container {}",
            runhold_protocol::go_text::quote(container_id)
        );
        let path = format!(
            "/containers/{}/json",
            path_id(&context, "container", container_id)?
        );
        let inspected: Inspect = self.get(cx, &context, &path, "").await?;
        Ok(inspected
            .mounts
            .unwrap_or_default()
            .into_iter()
            .map(|mount| BindMount {
                mount_type: mount.mount_type,
                source: mount.source,
                destination: mount.destination,
            })
            .collect())
    }
}

/// Whether the list's image reference is the image's ID rather than a name (`refIsImageID`).
fn ref_is_image_id(reference: &str, image_id: &str) -> bool {
    (!image_id.is_empty() && reference == image_id)
        || runhold_protocol::image::is_image_id(reference)
}

/// One of the inspect's state times as RFC 3339 UTC, or empty for none (`inspectTime`): the daemon
/// writes a time that never happened as the zero time, and an unparsable one is no reading either.
fn inspect_time(raw: &str) -> String {
    GoTime::parse_rfc3339(raw)
        .ok()
        .filter(|time| !time.is_zero())
        .and_then(|time| time.timestamp())
        .map(rfc3339)
        .unwrap_or_default()
}

/// Folds the image inspect's answer into the container's record (`applyImageFacts`): the
/// digests, and the platform as a fallback for the list's descriptor, discarded whole when half
/// answered. An empty digest list is kept as one: it says the image never came from a registry,
/// which no list at all (no inspect) does not.
fn apply_image_facts(info: &mut ContainerInfo, facts: &ImageFacts) {
    if let Some(digests) = &facts.repo_digests {
        info.repo_digests = Some(digests.clone());
        if !digests.is_empty() {
            info.image_digest = pick_matching_digest(&info.image_ref, digests);
        }
    }
    if !info.platform_os.is_empty() && !info.platform_arch.is_empty() {
        return;
    }
    if facts.os.is_empty() || facts.arch.is_empty() {
        info.platform_os.clear();
        info.platform_arch.clear();
        return;
    }
    info.platform_os.clone_from(&facts.os);
    info.platform_arch.clone_from(&facts.arch);
}

/// The first repo digest of the reference's registry and repository, else the first one
/// (`pickMatchingDigest`).
fn pick_matching_digest(image_ref: &str, repo_digests: &[String]) -> String {
    let Some(first) = repo_digests.first() else {
        return String::new();
    };
    let Ok(reference) = runhold_protocol::image::parse(image_ref) else {
        return first.clone();
    };
    let prefix = format!("{}/{}@", reference.registry, reference.repository);
    repo_digests
        .iter()
        .find(|digest| digest.starts_with(&prefix))
        .unwrap_or(first)
        .clone()
}

fn container_info_from_summary(
    summary: &Summary,
    collected_at: &str,
) -> Result<ContainerInfo, Error> {
    let label = |key: &str| {
        summary
            .labels
            .as_ref()
            .and_then(|labels| labels.get(key))
            .cloned()
            .unwrap_or_default()
    };
    let (platform_os, platform_arch) = summary
        .image_manifest_descriptor
        .as_ref()
        .and_then(|descriptor| descriptor.platform.as_ref())
        .map(|platform| (platform.os.clone(), platform.architecture.clone()))
        .unwrap_or_default();
    Ok(ContainerInfo {
        container_id: summary.id.clone(),
        name: summary
            .names
            .as_ref()
            .and_then(|names| names.first())
            .map(|name| name.strip_prefix('/').unwrap_or(name).to_owned())
            .unwrap_or_default(),
        image_ref: summary.image.clone(),
        image_id: summary.image_id.clone(),
        status: summary.state.clone(),
        ports: format_container_ports(summary.ports.as_deref().unwrap_or_default())?,
        labels: summary.labels.clone(),
        compose_project: label(compose::PROJECT),
        compose_service: label(compose::SERVICE),
        swarm_task_id: label(LABEL_SWARM_TASK_ID),
        swarm_service_id: label(LABEL_SWARM_SERVICE_ID),
        created_at: unix_rfc3339(summary.created),
        collected_at: collected_at.to_owned(),
        networks: container_network_refs(summary.network_settings.as_ref()),
        mounts: container_mount_refs(summary.mounts.as_deref().unwrap_or_default()),
        platform_os,
        platform_arch,
        ..ContainerInfo::default()
    })
}

/// `time.Unix(seconds, 0).UTC().Format(time.RFC3339)`; empty for a time outside jiff's range,
/// which no engine reports.
fn unix_rfc3339(seconds: i64) -> String {
    jiff::Timestamp::from_second(seconds)
        .map(rfc3339)
        .unwrap_or_default()
}

/// The networks as identity-only refs, sorted by name, never `None` (`containerNetworkRefs`): the
/// map key is the name and the endpoint carries the ID.
fn container_network_refs(settings: Option<&NetworkSettings>) -> Vec<ObjectRef> {
    let Some(networks) = settings.and_then(|settings| settings.networks.as_ref()) else {
        return Vec::new();
    };
    networks
        .iter()
        .map(|(name, endpoint)| ObjectRef {
            id: endpoint
                .as_ref()
                .map(|endpoint| endpoint.network_id.clone())
                .unwrap_or_default(),
            name: name.clone(),
            target: String::new(),
        })
        .collect()
}

/// The mounts as identity-only refs, the host source dropped (`containerMountRefs`).
fn container_mount_refs(mounts: &[SummaryMount]) -> Vec<MountRef> {
    mounts
        .iter()
        .map(|mount| MountRef {
            mount_type: mount.mount_type.clone(),
            name: mount.name.clone(),
            destination: mount.destination.clone(),
            driver: mount.driver.clone(),
        })
        .collect()
}

/// Each port as `ip:public->private/type`, or `private/type` when unpublished
/// (`formatContainerPorts`); `None` for none.
fn format_container_ports(ports: &[Port]) -> Result<Option<Vec<String>>, Error> {
    if ports.is_empty() {
        return Ok(None);
    }
    let mut result = Vec::with_capacity(ports.len());
    for port in ports {
        let ip = netip::addr(&port.ip).map_err(|message| {
            Error::new(ErrorKind::Other, format!("container list: {message}"))
        })?;
        result.push(match ip {
            Some(ip) if port.public != 0 => {
                format!("{ip}:{}->{}/{}", port.public, port.private, port.protocol)
            }
            _ => format!("{}/{}", port.private, port.protocol),
        });
    }
    Ok(Some(result))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn summary(value: &serde_json::Value) -> Summary {
        crate::client::first_value(value.to_string().as_bytes()).unwrap()
    }

    fn named(id: &str, name: &str) -> ObjectRef {
        ObjectRef {
            id: id.to_owned(),
            name: name.to_owned(),
            target: String::new(),
        }
    }

    /// Go: `TestContainerInfo_LabelExtraction`
    #[test]
    fn container_info_label_extraction() {
        let summary: Summary = crate::client::first_value(
            serde_json::json!({"Id": "c1", "Names": ["/c1"], "Labels": {
                "com.docker.compose.project": "myproject",
                "com.docker.compose.service": "web",
                "com.docker.swarm.task.id": "task-abc",
                "com.docker.swarm.service.id": "svc-xyz",
            }})
            .to_string()
            .as_bytes(),
        )
        .unwrap();
        let info = container_info_from_summary(&summary, "2026-01-01T00:00:00Z").unwrap();
        assert_eq!(
            [
                info.compose_project.as_str(),
                info.compose_service.as_str(),
                info.swarm_task_id.as_str(),
                info.swarm_service_id.as_str(),
            ],
            ["myproject", "web", "task-abc", "svc-xyz"]
        );
    }

    /// Go: `TestContainerNetworkRefs_SortedAndIdentityOnly`
    #[test]
    fn container_network_refs_sorted_and_identity_only() {
        let endpoint = |id: &str| {
            Some(Endpoint {
                network_id: id.to_owned(),
            })
        };
        let settings = NetworkSettings {
            networks: Some(BTreeMap::from([
                ("zeta".to_owned(), endpoint("net-z")),
                ("alpha".to_owned(), endpoint("net-a")),
                ("orphan".to_owned(), None),
            ])),
        };
        assert_eq!(
            container_network_refs(Some(&settings)),
            [
                named("net-a", "alpha"),
                named("", "orphan"),
                named("net-z", "zeta")
            ]
        );
    }

    /// Go: `TestContainerNetworkRefs_StableAcrossCalls`
    #[test]
    fn container_network_refs_stable_across_calls() {
        let settings = summary(&serde_json::json!({"NetworkSettings": {"Networks": {
            "n1": {"NetworkID": "id1"}, "n2": {"NetworkID": "id2"}, "n3": {"NetworkID": "id3"},
            "n4": {"NetworkID": "id4"}, "n5": {"NetworkID": "id5"},
        }}}));
        let first = container_network_refs(settings.network_settings.as_ref());
        for _ in 0..20 {
            assert_eq!(
                container_network_refs(settings.network_settings.as_ref()),
                first
            );
        }
    }

    /// Go: `TestContainerNetworkRefs_Empty`
    #[test]
    fn container_network_refs_empty() {
        assert!(container_network_refs(None).is_empty());
        assert!(container_network_refs(Some(&NetworkSettings::default())).is_empty());
    }

    /// Go: `TestContainerMountRefs_DropsHostSource`
    #[test]
    fn container_mount_refs_drops_host_source() {
        let listed = summary(&serde_json::json!({"Mounts": [
            {"Type": "volume", "Name": "pgdata", "Source": "/var/lib/docker/volumes/pgdata/_data",
             "Destination": "/var/lib/postgresql/data", "Driver": "local"},
            {"Type": "bind", "Source": "/home/operator/secrets", "Destination": "/run/secrets"},
        ]}));
        assert_eq!(
            container_mount_refs(listed.mounts.as_deref().unwrap()),
            [
                MountRef {
                    mount_type: "volume".to_owned(),
                    name: "pgdata".to_owned(),
                    destination: "/var/lib/postgresql/data".to_owned(),
                    driver: "local".to_owned(),
                },
                MountRef {
                    mount_type: "bind".to_owned(),
                    destination: "/run/secrets".to_owned(),
                    ..MountRef::default()
                },
            ]
        );
        assert!(container_mount_refs(&[]).is_empty());
    }

    /// Go: `TestContainerPlatform`
    #[test]
    fn container_platform() {
        let platform = |value: serde_json::Value| {
            let info = container_info_from_summary(&summary(&value), "").unwrap();
            (info.platform_os, info.platform_arch)
        };
        assert_eq!(
            platform(serde_json::json!({"ImageManifestDescriptor": {
                "platform": {"os": "linux", "architecture": "arm64"},
            }})),
            ("linux".to_owned(), "arm64".to_owned())
        );
        assert_eq!(
            platform(serde_json::json!({})),
            (String::new(), String::new())
        );
        assert_eq!(
            platform(serde_json::json!({"ImageManifestDescriptor": {}})),
            (String::new(), String::new())
        );
    }

    /// Go: `TestRefIsImageID`
    #[test]
    fn ref_is_image_id_cases() {
        let full = format!("sha256:{}", "3".repeat(64));
        let cases = [
            ("full_id", full.clone(), full.as_str(), true),
            ("full_id_without_image_id", full.clone(), "", true),
            ("short_id", "333333333333".to_owned(), full.as_str(), true),
            ("bare_hex", "3".repeat(64), full.as_str(), true),
            (
                "equals_an_unusual_image_id",
                "img-1".to_owned(),
                "img-1",
                true,
            ),
            (
                "tag",
                "registry.example/shop/web:1.2".to_owned(),
                full.as_str(),
                false,
            ),
            ("library_name", "nginx".to_owned(), full.as_str(), false),
            (
                "digest_pinned",
                format!("nginx@{full}"),
                full.as_str(),
                false,
            ),
            ("empty_ref_and_id", String::new(), "", false),
        ];
        for (name, reference, image_id, want) in cases {
            assert_eq!(ref_is_image_id(&reference, image_id), want, "{name}");
        }
    }

    /// Go: `TestApplyImageFacts`
    #[test]
    fn apply_image_facts_cases() {
        let facts = |os: &str, arch: &str| ImageFacts {
            repo_digests: None,
            os: os.to_owned(),
            arch: arch.to_owned(),
        };
        let platform =
            |info: &ContainerInfo| (info.platform_os.clone(), info.platform_arch.clone());
        let mut info = ContainerInfo {
            platform_os: "linux".to_owned(),
            platform_arch: "arm64".to_owned(),
            ..ContainerInfo::default()
        };
        apply_image_facts(&mut info, &facts("linux", "amd64"));
        assert_eq!(
            platform(&info),
            ("linux".to_owned(), "arm64".to_owned()),
            "descriptor kept"
        );
        let mut info = ContainerInfo::default();
        apply_image_facts(&mut info, &facts("linux", "amd64"));
        assert_eq!(
            platform(&info),
            ("linux".to_owned(), "amd64".to_owned()),
            "fallback"
        );
        let mut info = ContainerInfo::default();
        apply_image_facts(&mut info, &ImageFacts::default());
        assert_eq!(platform(&info), (String::new(), String::new()), "no source");
        let mut info = ContainerInfo {
            platform_os: "linux".to_owned(),
            ..ContainerInfo::default()
        };
        apply_image_facts(&mut info, &facts("", "amd64"));
        assert_eq!(
            platform(&info),
            (String::new(), String::new()),
            "half answer"
        );
        let mut info = ContainerInfo {
            image_ref: "registry.example/app:1".to_owned(),
            ..ContainerInfo::default()
        };
        apply_image_facts(
            &mut info,
            &ImageFacts {
                repo_digests: Some(vec!["registry.example/app@sha256:abc".to_owned()]),
                ..facts("linux", "amd64")
            },
        );
        assert_eq!(info.image_digest, "registry.example/app@sha256:abc");
        // An inspect that answered with no digests is a local image, kept apart from no inspect.
        let mut info = ContainerInfo::default();
        apply_image_facts(
            &mut info,
            &ImageFacts {
                repo_digests: Some(Vec::new()),
                ..facts("linux", "amd64")
            },
        );
        assert_eq!(info.repo_digests, Some(Vec::new()), "local image");
        assert_eq!(info.image_digest, "", "local image has no digest");
        let mut info = ContainerInfo::default();
        apply_image_facts(&mut info, &ImageFacts::default());
        assert_eq!(info.repo_digests, None, "no inspect");
    }

    /// Go: `TestRealExtractionPathsNeverReturnNilForEmpty` (the container half)
    #[test]
    fn real_extraction_paths_never_return_nil_for_empty() {
        let info =
            container_info_from_summary(&summary(&serde_json::json!({"Id": "bare"})), "").unwrap();
        assert!(info.networks.is_empty() && info.mounts.is_empty());
    }

    /// Go: `TestZeroAddresses_StayEmpty_Ports`
    #[test]
    fn zero_addresses_stay_empty_ports() {
        let listed = summary(&serde_json::json!({"Ports": [
            {"PrivatePort": 80, "PublicPort": 8080, "Type": "tcp"},
            {"PrivatePort": 443, "Type": "tcp"},
            {"IP": "0.0.0.0", "PrivatePort": 80, "PublicPort": 8080, "Type": "tcp"},
            {"IP": "::", "PrivatePort": 80, "PublicPort": 8080, "Type": "tcp"},
        ]}));
        assert_eq!(
            format_container_ports(listed.ports.as_deref().unwrap()).unwrap(),
            Some(vec![
                "80/tcp".to_owned(),
                "443/tcp".to_owned(),
                "0.0.0.0:8080->80/tcp".to_owned(),
                ":::8080->80/tcp".to_owned(),
            ])
        );
    }
}

#[cfg(test)]
#[path = "containers_pin_tests.rs"]
mod pin_tests;
