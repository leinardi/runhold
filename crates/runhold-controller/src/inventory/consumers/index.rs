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

//! Each resource and everything observed using it (`index.go`). Containers supply observed use
//! (attached right now), Swarm services and configured Compose projects declared use (held
//! whether or not anything runs).

use std::collections::{HashMap, HashSet};

use runhold_protocol::labels::{self, compose as compose_labels};
use runhold_protocol::wire::{MountRef, ObjectRef};

use super::snapshot::{AgentName, Snapshot};
use super::{Consumer, ConsumerType, DOCKER_LOCAL_SCOPE, VolumeKey, quote};
use crate::db::repo::compose_declarations::ProjectDeclaration;
use crate::db::repo::containers::Container;
use crate::db::repo::services::Service;

/// The two kinds a Compose project declares (`resourceKind`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub(super) enum ResourceKind {
    /// A network.
    Network,
    /// A volume.
    Volume,
}

impl ResourceKind {
    const fn as_str(self) -> &'static str {
        match self {
            Self::Network => "network",
            Self::Volume => "volume",
        }
    }
}

/// One declared model key within one project, on one agent or cluster-wide (`composeKey`).
/// `cluster` is its own field: a local network whose owner was removed has no agent either, and
/// folding it into the cluster bucket would let any node's project of that name claim it.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
struct ComposeKey {
    agent_id: String,
    cluster: bool,
    project: String,
    name: String,
}

/// The consumers by resource (`consumerIndex`).
#[derive(Debug, Default)]
pub(super) struct ConsumerIndex {
    pub(super) networks: HashMap<String, Vec<Consumer>>,
    pub(super) volumes: HashMap<VolumeKey, Vec<Consumer>>,
    pub(super) configs: HashMap<String, Vec<Consumer>>,
    pub(super) secrets: HashMap<String, Vec<Consumer>>,
    /// Per agent and kind, why a declared key resolved to no real object: an `external:` resource
    /// is declared by the project and created by someone else, so Compose never labels it. Per
    /// kind, so an unresolved volume key says nothing about a network.
    compose_unmatched: HashMap<(String, ResourceKind), String>,
    /// The same consumer reaching one resource by two routes counts once.
    seen: HashSet<(String, String)>,
    /// Each Compose project's containers, so a project whose containers already list a resource
    /// is not listed again beside them.
    project_containers: HashMap<String, HashSet<String>>,
}

impl ConsumerIndex {
    /// Walks the containers, the services and the declarations once each (`buildConsumerIndex`).
    pub(super) fn build(snapshot: &Snapshot) -> Self {
        let mut index = Self::default();
        index.add_container_consumers(snapshot);
        index.add_service_consumers(snapshot);
        index.add_compose_consumers(snapshot);
        index
    }

    /// Why one agent's declarations of `kind` are unresolved, `None` when they all resolved
    /// (`unmatchedFor`).
    pub(super) fn unmatched_for(&self, agent_id: &str, kind: ResourceKind) -> Option<&str> {
        self.compose_unmatched
            .get(&(agent_id.to_owned(), kind))
            .map(String::as_str)
    }

    /// The same for the cluster-wide answers no agent owns (`unmatchedAnywhere`): the first agent
    /// in order, so two identical projections give the same reason.
    pub(super) fn unmatched_anywhere(&self, kind: ResourceKind) -> Option<&str> {
        self.compose_unmatched
            .iter()
            .filter(|((_, unmatched_kind), _)| *unmatched_kind == kind)
            .min_by(|((left, _), _), ((right, _), _)| left.cmp(right))
            .map(|(_, reason)| reason.as_str())
    }

    /// Live container attachments and mounts (`addContainerConsumers`). A container's existence
    /// is the evidence, not its status: a stopped container still holds its attachment and would
    /// break the moment it started again.
    fn add_container_consumers(&mut self, snapshot: &Snapshot) {
        let services = live_services_by_id(snapshot);
        for container in &snapshot.containers {
            let consumer = container_consumer(container, &services);
            let agent_id = container.agent_id.as_deref().unwrap_or_default();
            if consumer.consumer_type == ConsumerType::Container
                && let Some(project) = container
                    .compose_project
                    .as_deref()
                    .filter(|name| !name.is_empty())
            {
                self.project_containers
                    .entry(project_consumer_id(agent_id, project))
                    .or_default()
                    .insert(consumer.id.clone());
            }
            for reference in decode_object_refs(container.networks_json.as_deref()) {
                for network_id in snapshot.resolve_network_ref(&reference, agent_id) {
                    self.add_network(&network_id, &consumer);
                }
            }
            for mount in decode_mount_refs(container.mounts_json.as_deref()) {
                // Only a `volume` mount names a volume; bind and tmpfs mounts have none.
                if mount.name.is_empty() {
                    continue;
                }
                let key = VolumeKey {
                    volume_name: mount.name,
                    agent_id: agent_id.to_owned(),
                };
                self.add_volume(key, &consumer);
            }
        }
    }

    /// Swarm service declarations (`addServiceConsumers`); a tombstoned service is gone and holds
    /// nothing.
    fn add_service_consumers(&mut self, snapshot: &Snapshot) {
        for service in &snapshot.services {
            if snapshot.tombstoned_services.contains(&service.service_id) {
                continue;
            }
            let consumer = Consumer {
                consumer_type: ConsumerType::Service,
                id: service.service_id.clone(),
                name: service.name.clone(),
            };
            for reference in decode_object_refs(service.network_refs_json.as_deref()) {
                // A service reference is cluster-wide, so it resolves against every network.
                for network_id in snapshot.resolve_network_ref(&reference, "") {
                    self.add_network(&network_id, &consumer);
                }
            }
            for reference in decode_object_refs(service.config_refs_json.as_deref()) {
                if let Some(id) = resolve_object_ref(&reference, &snapshot.config_id_by_name) {
                    add(&mut self.configs, &mut self.seen, &id, &consumer);
                }
            }
            for reference in decode_object_refs(service.secret_refs_json.as_deref()) {
                if let Some(id) = resolve_object_ref(&reference, &snapshot.secret_id_by_name) {
                    add(&mut self.secrets, &mut self.seen, &id, &consumer);
                }
            }
        }
    }

    /// What each agent's configured Compose projects declare (`addComposeConsumers`).
    ///
    /// Project-level: per-service edges would need the fully rendered config, which resolves
    /// values Runhold has no business reading. Matching goes through Compose's own labels, never
    /// by name: a `name:` or `external:` resource does not get the `<project>_<key>` name, and
    /// guessing would mark an unrelated look-alike in use.
    fn add_compose_consumers(&mut self, snapshot: &Snapshot) {
        let (networks, volumes) = compose_label_index(snapshot);
        for declared in &snapshot.compose_declarations {
            let consumer = Consumer {
                consumer_type: ConsumerType::ComposeProject,
                id: project_consumer_id(&declared.agent_id, &declared.project),
                name: declared.project.clone(),
            };
            for network_key in &declared.network_keys {
                if !self.match_networks(&networks, declared, network_key, &consumer) {
                    self.unmatched(declared, ResourceKind::Network, network_key);
                }
            }
            for volume_key in &declared.volume_keys {
                // A volume is node-scoped: only the declaring agent's own can be the one meant.
                let key = ComposeKey {
                    agent_id: declared.agent_id.clone(),
                    cluster: false,
                    project: declared.project.clone(),
                    name: volume_key.clone(),
                };
                let names = volumes.get(&key).map_or(&[][..], Vec::as_slice);
                if names.is_empty() {
                    self.unmatched(declared, ResourceKind::Volume, volume_key);
                    continue;
                }
                for volume_name in names {
                    let volume = VolumeKey {
                        volume_name: volume_name.clone(),
                        agent_id: declared.agent_id.clone(),
                    };
                    if self.lists_project_container(self.volumes.get(&volume), &consumer.id) {
                        continue;
                    }
                    self.add_volume(volume, &consumer);
                }
            }
        }
    }

    /// Attributes one declared network key, reporting whether anything matched
    /// (`matchNetworks`): on the declaring agent, and cluster-wide, since a swarm-scoped network's
    /// agent column names only its last reporter.
    fn match_networks(
        &mut self,
        networks: &HashMap<ComposeKey, Vec<String>>,
        declared: &ProjectDeclaration,
        network_key: &str,
        consumer: &Consumer,
    ) -> bool {
        let lookups = [
            ComposeKey {
                agent_id: declared.agent_id.clone(),
                cluster: false,
                project: declared.project.clone(),
                name: network_key.to_owned(),
            },
            ComposeKey {
                agent_id: String::new(),
                cluster: true,
                project: declared.project.clone(),
                name: network_key.to_owned(),
            },
        ];
        let mut matched = false;
        for key in &lookups {
            for network_id in networks.get(key).map_or(&[][..], Vec::as_slice) {
                matched = true;
                if self.lists_project_container(self.networks.get(network_id), &consumer.id) {
                    continue;
                }
                self.add_network(network_id, consumer);
            }
        }
        matched
    }

    /// Whether a resource's consumers already include one of the project's own containers
    /// (`listsProjectContainer`): the declaration is then the same use, and a second row would
    /// count one workload twice.
    fn lists_project_container(&self, consumers: Option<&Vec<Consumer>>, project_id: &str) -> bool {
        let Some(members) = self.project_containers.get(project_id) else {
            return false;
        };
        consumers.is_some_and(|consumers| {
            consumers.iter().any(|consumer| {
                consumer.consumer_type == ConsumerType::Container && members.contains(&consumer.id)
            })
        })
    }

    /// Records that a declared key names an object nothing here can identify (`unmatched`); the
    /// first reason per agent and kind stands.
    fn unmatched(&mut self, declared: &ProjectDeclaration, kind: ResourceKind, name: &str) {
        self.compose_unmatched
            .entry((declared.agent_id.clone(), kind))
            .or_insert_with(|| {
                format!(
                    "the Compose project {} declares a {kind} ({}) that no Compose-labeled \
                     resource matches, so an unlabeled {kind} here may be the one it uses",
                    quote(&declared.project),
                    quote(name),
                    kind = kind.as_str(),
                )
            });
    }

    fn add_network(&mut self, network_id: &str, consumer: &Consumer) {
        add(&mut self.networks, &mut self.seen, network_id, consumer);
    }

    fn add_volume(&mut self, key: VolumeKey, consumer: &Consumer) {
        let dedup = (
            format!("volume\0{}\0{}", key.agent_id, key.volume_name),
            consumer_key(consumer),
        );
        if !self.seen.insert(dedup) {
            return;
        }
        self.volumes.entry(key).or_default().push(consumer.clone());
    }
}

/// Adds `consumer` to `resource_id`'s list once (`add`).
fn add(
    into: &mut HashMap<String, Vec<Consumer>>,
    seen: &mut HashSet<(String, String)>,
    resource_id: &str,
    consumer: &Consumer,
) {
    if !seen.insert((resource_id.to_owned(), consumer_key(consumer))) {
        return;
    }
    into.entry(resource_id.to_owned())
        .or_default()
        .push(consumer.clone());
}

fn consumer_key(consumer: &Consumer) -> String {
    format!("{}\0{}", consumer.consumer_type.as_str(), consumer.id)
}

/// A Compose project's consumer identity, scoped by agent (`projectConsumerID`).
fn project_consumer_id(agent_id: &str, project: &str) -> String {
    format!("{agent_id}/{project}")
}

/// Compose's model keys mapped to the real objects carrying its labels (`composeLabelIndex`),
/// scoped by the reporting agent: a project belongs to one engine. A swarm-scoped network is
/// matched by project and key alone.
fn compose_label_index(
    snapshot: &Snapshot,
) -> (
    HashMap<ComposeKey, Vec<String>>,
    HashMap<ComposeKey, Vec<String>>,
) {
    let mut networks: HashMap<ComposeKey, Vec<String>> = HashMap::new();
    for network in &snapshot.networks {
        let Some((project, name)) =
            compose_identity(network.labels.as_deref(), compose_labels::NETWORK)
        else {
            continue;
        };
        let cluster = network.scope != DOCKER_LOCAL_SCOPE;
        let key = ComposeKey {
            agent_id: if cluster {
                String::new()
            } else {
                network.agent_id.clone().unwrap_or_default()
            },
            cluster,
            project,
            name,
        };
        networks
            .entry(key)
            .or_default()
            .push(network.network_id.clone());
    }
    let mut volumes: HashMap<ComposeKey, Vec<String>> = HashMap::new();
    for volume in &snapshot.volumes {
        let Some((project, name)) =
            compose_identity(volume.labels.as_deref(), compose_labels::VOLUME)
        else {
            continue;
        };
        let key = ComposeKey {
            agent_id: volume.agent_id.clone().unwrap_or_default(),
            cluster: false,
            project,
            name,
        };
        volumes
            .entry(key)
            .or_default()
            .push(volume.volume_name.clone());
    }
    (networks, volumes)
}

/// The project and the model key a resource's Compose labels name, when both are set.
fn compose_identity(raw: Option<&str>, key_label: &str) -> Option<(String, String)> {
    let labels = labels::decode_null_json_strict(raw)?;
    let project = labels
        .get(compose_labels::PROJECT)
        .filter(|value| !value.is_empty())?;
    let name = labels.get(key_label).filter(|value| !value.is_empty())?;
    Some((project.clone(), name.clone()))
}

/// Who a container's observed use is attributed to (`containerConsumer`): a Swarm task's
/// container is its live service's, so one workload is not listed twice; a task container whose
/// service is unknown or tombstoned stays a container, since nothing else would report its use.
fn container_consumer(container: &Container, services: &HashMap<&str, &Service>) -> Consumer {
    if let Some(service) = container
        .swarm_service_id
        .as_deref()
        .and_then(|service_id| services.get(service_id))
    {
        return Consumer {
            consumer_type: ConsumerType::Service,
            id: service.service_id.clone(),
            name: service.name.clone(),
        };
    }
    Consumer {
        consumer_type: ConsumerType::Container,
        id: container.container_id.clone(),
        name: container.name.clone(),
    }
}

/// The services the controller has not tombstoned (`liveServicesByID`).
fn live_services_by_id(snapshot: &Snapshot) -> HashMap<&str, &Service> {
    snapshot
        .services
        .iter()
        .filter(|service| !snapshot.tombstoned_services.contains(&service.service_id))
        .map(|service| (service.service_id.as_str(), service))
        .collect()
}

impl Snapshot {
    /// The network IDs one reference refers to, by the three shapes `wire.ObjectRef` defines
    /// (`resolveNetworkRef`): an ID resolves to itself when known; a name to every network of
    /// that name, the reporting agent's first; an undecided target as an ID, then as a name. A
    /// reference matching nothing yields nothing, and coverage decides what that absence means.
    pub(super) fn resolve_network_ref(&self, reference: &ObjectRef, agent_id: &str) -> Vec<String> {
        if !reference.id.is_empty() && self.network_by_id.contains(&reference.id) {
            return vec![reference.id.clone()];
        }
        if !reference.name.is_empty() {
            let ids = self.networks_named(&reference.name, agent_id);
            if !ids.is_empty() {
                return ids;
            }
        }
        if !reference.target.is_empty() {
            if self.network_by_id.contains(&reference.target) {
                return vec![reference.target.clone()];
            }
            return self.networks_named(&reference.target, agent_id);
        }
        Vec::new()
    }

    /// A network name resolved, the reporting agent's own networks first (`networksNamed`); the
    /// fleet-wide fallback over-attributes, the safe direction.
    fn networks_named(&self, name: &str, agent_id: &str) -> Vec<String> {
        if !agent_id.is_empty() {
            let key = AgentName {
                agent_id: agent_id.to_owned(),
                name: name.to_owned(),
            };
            if let Some(ids) = self
                .network_ids_by_agent_name
                .get(&key)
                .filter(|ids| !ids.is_empty())
            {
                return ids.clone();
            }
        }
        self.network_ids_by_name
            .get(name)
            .cloned()
            .unwrap_or_default()
    }
}

/// A config or secret reference resolved to its ID (`resolveObjectRef`): Docker gives both
/// halves, so the ID is used directly, the name only as a fallback.
fn resolve_object_ref(
    reference: &ObjectRef,
    ids_by_name: &HashMap<String, String>,
) -> Option<String> {
    if !reference.id.is_empty() {
        return Some(reference.id.clone());
    }
    if !reference.name.is_empty() {
        return ids_by_name.get(&reference.name).cloned();
    }
    None
}

/// A stored reference list (`decodeObjectRefs`): `NULL` is an agent that predates the field, and
/// malformed content reads the same way, as no evidence, which coverage turns into unknown.
fn decode_object_refs(raw: Option<&str>) -> Vec<ObjectRef> {
    decode_list(raw)
}

/// A stored mount list, read as [`decode_object_refs`] reads references (`decodeMountRefs`).
fn decode_mount_refs(raw: Option<&str>) -> Vec<MountRef> {
    decode_list(raw)
}

fn decode_list<T: serde::de::DeserializeOwned>(raw: Option<&str>) -> Vec<T> {
    raw.filter(|raw| !raw.is_empty())
        .and_then(|raw| serde_json::from_str::<Option<Vec<T>>>(raw).ok())
        .flatten()
        .unwrap_or_default()
}
