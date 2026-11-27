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
//! The consumer projection's tests (`internal/consumers/*_test.go`), over one fixture: a small
//! deployment a test builds and varies (`world_test.go`).

mod authority;
mod compose;
mod coverage;
mod volumes;

use std::collections::BTreeMap;
use std::sync::Arc;
use std::time::Duration;

use clock::FakeClock;
use jiff::{SignedDuration, Timestamp};
use runhold_protocol::wire::{InventoryKind, MountRef, ObjectRef};
use serde::Serialize;
use sqlx::SqlitePool;

use super::testing::FakeSessions;
use super::{Projection, Projector, SessionSource, Verdict, VolumeKey, VolumeVerdict};
use crate::db::repo::agent_node_bindings::{self, ApplyBinding, STATE_NON_SWARM, STATE_SWARM_NODE};
use crate::db::repo::agents::{self, InsertAgent};
use crate::db::repo::compose_declarations::{self, ProjectDeclaration, Snapshot};
use crate::db::repo::configs::{self, UpsertSwarmObject};
use crate::db::repo::containers::{self, UpsertContainer};
use crate::db::repo::inventory_coverage::{self, InventoryCoverage};
use crate::db::repo::networks::{self, UpsertNetwork};
use crate::db::repo::nodes::{self, UpsertNode};
use crate::db::repo::resource_tombstones::{self, ResourceTombstone};
use crate::db::repo::secrets;
use crate::db::repo::services::{self, UpsertService};
use crate::db::repo::volumes::{self as volume_rows, UpsertVolume};
use crate::db::stamp;
use crate::db::testing::memory;

/// `testStaleAfter`.
const STALE_AFTER: Duration = Duration::from_mins(15);
/// `testReclaimAfter`: 30 days.
const RECLAIM_AFTER: Duration = Duration::from_hours(720);

const AGENT_A: &str = "agent-a";
const AGENT_B: &str = "agent-b";
const SESS_A: &str = "sess-a";
const SESS_B: &str = "sess-b";

/// Every kind a single Swarm-less host reports in full (`fullyCoveredSingleHost`).
const ALL_REPORTED: &[InventoryKind] = &[
    InventoryKind::Container,
    InventoryKind::Network,
    InventoryKind::Volume,
    InventoryKind::Service,
    InventoryKind::Config,
    InventoryKind::Secret,
];

/// The kinds of a node reporting only its own engine.
const ENGINE_KINDS: &[InventoryKind] = &[
    InventoryKind::Network,
    InventoryKind::Container,
    InventoryKind::Volume,
];

/// The kinds of a manager reporting the whole Swarm.
const MANAGER_KINDS: &[InventoryKind] = &[
    InventoryKind::Network,
    InventoryKind::Container,
    InventoryKind::Volume,
    InventoryKind::Service,
    InventoryKind::Config,
    InventoryKind::Secret,
    InventoryKind::Node,
    InventoryKind::Task,
];

/// `testStaleAfter` as a signed span.
fn stale_after() -> SignedDuration {
    SignedDuration::try_from(STALE_AFTER).expect("a span")
}

/// `testReclaimAfter` as a signed span.
fn reclaim_after() -> SignedDuration {
    SignedDuration::try_from(RECLAIM_AFTER).expect("a span")
}

/// Go's `json.Marshal` of a fixture value: a `None` is Go's nil slice, `null`.
fn json_of<T: Serialize + ?Sized>(value: Option<&T>) -> String {
    serde_json::to_string(&value).expect("a fixture encodes")
}

/// Go's `json.Marshal` of a label map, keys sorted; `None` is no labels at all.
fn labels_json(labels: Option<&[(&str, &str)]>) -> Option<String> {
    labels.map(|pairs| {
        let map: BTreeMap<&str, &str> = pairs.iter().copied().collect();
        serde_json::to_string(&map).expect("labels encode")
    })
}

/// A container reference by ID only.
fn by_id(id: &str) -> ObjectRef {
    ObjectRef {
        id: id.to_owned(),
        ..ObjectRef::default()
    }
}

/// A named volume mount.
fn volume_mount(name: &str) -> MountRef {
    MountRef {
        mount_type: "volume".to_owned(),
        name: name.to_owned(),
        ..MountRef::default()
    }
}

/// A project's declaration of its network and volume keys.
fn project(name: &str, network_keys: &[&str], volume_keys: &[&str]) -> ProjectDeclaration {
    ProjectDeclaration {
        agent_id: AGENT_A.to_owned(),
        project: name.to_owned(),
        network_keys: network_keys.iter().map(|key| (*key).to_owned()).collect(),
        volume_keys: volume_keys.iter().map(|key| (*key).to_owned()).collect(),
        ..ProjectDeclaration::default()
    }
}

/// A small deployment and the pieces a test varies (`world`).
struct World {
    db: SqlitePool,
    sessions: Arc<FakeSessions>,
    now: Timestamp,
}

impl World {
    async fn new() -> Self {
        Self {
            db: memory().await,
            sessions: Arc::default(),
            now: "2026-06-01T12:00:00Z".parse().expect("a timestamp"),
        }
    }

    /// `now` as the stored text.
    fn stamp(&self) -> String {
        stamp::rfc3339(self.now)
    }

    /// `span` before now.
    fn ago(&self, span: SignedDuration) -> Timestamp {
        self.now.checked_sub(span).expect("a timestamp")
    }

    async fn project(&self) -> Projection {
        Projector::new(
            self.db.clone(),
            Arc::clone(&self.sessions) as Arc<dyn SessionSource>,
            STALE_AFTER,
            RECLAIM_AFTER,
            Arc::new(FakeClock::new(self.now)),
        )
        .project()
        .await
        .expect("project")
    }

    /// Enrolls an agent, sets its status and, unless `session_id` is empty, gives it a live
    /// session (`addAgent`).
    async fn add_agent(&self, agent_id: &str, status: &str, session_id: &str) {
        let hostname = format!("{agent_id}-host");
        agents::insert_agent(
            &self.db,
            &InsertAgent {
                agent_id,
                // A bcrypt digest at MinCost, as Go's fixture stores; not a real credential.
                token_hash: "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM.",
                hostname: &hostname,
                display_name: &hostname,
                os: "linux",
                arch: "amd64",
                engine_version: "27.0.0",
                swarm_role: "manager",
                enrolled_at: self.now,
            },
        )
        .await
        .expect("insert agent");
        self.set_status(agent_id, status).await;
        if !session_id.is_empty() {
            self.sessions.set(agent_id, session_id);
            self.declare_nothing(agent_id, session_id).await;
        }
    }

    /// The empty, complete declarations every agent publishes once connected, at generation 0
    /// so a case's own [`Self::declare_compose`] supersedes them.
    async fn declare_nothing(&self, agent_id: &str, session_id: &str) {
        let applied = compose_declarations::apply_compose_declarations(
            &self.db,
            &Snapshot {
                agent_id: agent_id.to_owned(),
                session_id: session_id.to_owned(),
                generation: 0,
                complete: true,
                incomplete_reason: String::new(),
                collected_at: stamp::rfc3339(self.now),
                projects: Vec::new(),
            },
            &self.stamp(),
        )
        .await
        .expect("apply declarations");
        assert!(applied, "declarations for {agent_id:?} were not applied");
    }

    async fn set_status(&self, agent_id: &str, status: &str) {
        agents::update_agent_status(&self.db, agent_id, status, "", self.now)
            .await
            .expect("set agent status");
    }

    /// One coverage row.
    async fn cover_row(
        &self,
        agent_id: &str,
        session_id: &str,
        kind: &InventoryKind,
        complete: bool,
        generation: i64,
        collected_at: Timestamp,
    ) {
        inventory_coverage::upsert_inventory_coverage(
            &self.db,
            &InventoryCoverage {
                agent_id: agent_id.to_owned(),
                kind: kind.as_str().to_owned(),
                session_id: session_id.to_owned(),
                generation,
                complete,
                collected_at: stamp::rfc3339(collected_at),
            },
        )
        .await
        .expect("cover");
    }

    /// A fresh, complete coverage row for every kind (`cover`).
    async fn cover(&self, agent_id: &str, session_id: &str, kinds: &[InventoryKind]) {
        for kind in kinds {
            self.cover_row(agent_id, session_id, kind, true, 1, self.now)
                .await;
        }
    }

    /// A row older than the freshness window (`coverStale`).
    async fn cover_stale(&self, agent_id: &str, session_id: &str, kind: &InventoryKind) {
        let collected_at = self.ago(stale_after() * 2);
        self.cover_row(agent_id, session_id, kind, true, 1, collected_at)
            .await;
    }

    /// A row the agent marked incomplete (`coverIncomplete`).
    async fn cover_incomplete(&self, agent_id: &str, session_id: &str, kind: &InventoryKind) {
        self.cover_row(agent_id, session_id, kind, false, 1, self.now)
            .await;
    }

    /// A swarm-scoped network (`addNetwork`).
    async fn add_network(&self, network_id: &str, name: &str, agent_id: &str) {
        self.add_scoped_network(network_id, name, agent_id, "swarm")
            .await;
    }

    /// `addScopedNetwork`: a local network is a bridge, any other an overlay.
    async fn add_scoped_network(&self, network_id: &str, name: &str, agent_id: &str, scope: &str) {
        let driver = if scope == "local" {
            "bridge"
        } else {
            "overlay"
        };
        self.upsert_network(network_id, name, agent_id, scope, driver, None)
            .await;
    }

    /// `addLabeledNetwork`.
    async fn add_labeled_network(
        &self,
        network_id: &str,
        name: &str,
        agent_id: &str,
        scope: &str,
        labels: Option<&[(&str, &str)]>,
    ) {
        self.upsert_network(network_id, name, agent_id, scope, "bridge", labels)
            .await;
    }

    async fn upsert_network(
        &self,
        network_id: &str,
        name: &str,
        agent_id: &str,
        scope: &str,
        driver: &str,
        labels: Option<&[(&str, &str)]>,
    ) {
        networks::upsert_network(
            &self.db,
            &UpsertNetwork {
                network_id: network_id.to_owned(),
                agent_id: (!agent_id.is_empty()).then(|| agent_id.to_owned()),
                name: name.to_owned(),
                driver: driver.to_owned(),
                scope: scope.to_owned(),
                labels: labels_json(labels),
                collected_at: self.stamp(),
                ..UpsertNetwork::default()
            },
        )
        .await
        .expect("upsert network");
    }

    /// `addVolume`: `None` stamps are Go's zero times, never observed.
    async fn add_volume(
        &self,
        name: &str,
        agent_id: &str,
        first_seen: Option<Timestamp>,
        last_used: Option<Timestamp>,
        labels: Option<&[(&str, &str)]>,
    ) {
        volume_rows::upsert_volume(
            &self.db,
            &UpsertVolume {
                volume_name: name.to_owned(),
                agent_id: Some(agent_id.to_owned()),
                driver: "local".to_owned(),
                scope: "local".to_owned(),
                labels: labels_json(labels),
                collected_at: self.stamp(),
                first_seen_at: first_seen.map(stamp::rfc3339),
                ..UpsertVolume::default()
            },
        )
        .await
        .expect("upsert volume");
        if let Some(last_used) = last_used {
            volume_rows::mark_volume_used(&self.db, name, agent_id, &stamp::rfc3339(last_used))
                .await
                .expect("mark volume used");
        }
    }

    /// A volume observed for twice the reclaim window, never used (`addLabeledVolume`).
    async fn add_labeled_volume(
        &self,
        name: &str,
        agent_id: &str,
        labels: Option<&[(&str, &str)]>,
    ) {
        let first_seen = self.ago(reclaim_after() * 2);
        self.add_volume(name, agent_id, Some(first_seen), None, labels)
            .await;
    }

    /// Drives the service's replicas to zero: no task runs, and it still owns what it declares
    /// (`scaleToZero`).
    async fn scale_to_zero(&self, service_id: &str) {
        let service = services::get_service_by_id(&self.db, service_id)
            .await
            .expect("get service")
            .expect("the service exists");
        services::upsert_service_rows(
            &self.db,
            &UpsertService {
                service_id: service.service_id,
                name: service.name,
                mode: service.mode,
                image_ref: service.image_ref,
                replicas_desired: Some(0),
                replicas_running: Some(0),
                collected_at: service.collected_at,
                network_refs_json: service.network_refs_json,
                config_refs_json: service.config_refs_json,
                secret_refs_json: service.secret_refs_json,
                ..UpsertService::default()
            },
        )
        .await
        .expect("scale to zero");
    }

    fn swarm_object(&self, id: &str, name: &str) -> UpsertSwarmObject {
        UpsertSwarmObject {
            id: id.to_owned(),
            name: name.to_owned(),
            collected_at: self.stamp(),
            ..UpsertSwarmObject::default()
        }
    }

    async fn add_config(&self, config_id: &str, name: &str) {
        configs::upsert_config(&self.db, &self.swarm_object(config_id, name))
            .await
            .expect("upsert config");
    }

    async fn add_secret(&self, secret_id: &str, name: &str) {
        secrets::upsert_secret(&self.db, &self.swarm_object(secret_id, name))
            .await
            .expect("upsert secret");
    }

    async fn upsert_container(&self, container: UpsertContainer) {
        containers::upsert_container(
            &self.db,
            &UpsertContainer {
                image_ref: "nginx:1.27".to_owned(),
                collected_at: self.stamp(),
                ..container
            },
        )
        .await
        .expect("upsert container");
    }

    /// `addContainer`: a running container.
    async fn add_container(
        &self,
        container_id: &str,
        name: &str,
        agent_id: &str,
        networks: Option<&[ObjectRef]>,
        mounts: Option<&[MountRef]>,
    ) {
        self.upsert_container(UpsertContainer {
            container_id: container_id.to_owned(),
            agent_id: Some(agent_id.to_owned()),
            name: name.to_owned(),
            status: "running".to_owned(),
            networks_json: Some(json_of(networks)),
            mounts_json: Some(json_of(mounts)),
            ..UpsertContainer::default()
        })
        .await;
    }

    /// A running container of a Compose project's `web` service on agent A
    /// (`addComposeContainer`).
    async fn add_compose_container(
        &self,
        container_id: &str,
        project: &str,
        networks: Option<&[ObjectRef]>,
        mounts: Option<&[MountRef]>,
    ) {
        self.upsert_container(UpsertContainer {
            container_id: container_id.to_owned(),
            agent_id: Some(AGENT_A.to_owned()),
            name: container_id.to_owned(),
            status: "running".to_owned(),
            networks_json: Some(json_of(networks)),
            mounts_json: Some(json_of(mounts)),
            compose_project: Some(project.to_owned()),
            compose_service: Some("web".to_owned()),
            ..UpsertContainer::default()
        })
        .await;
    }

    /// A Swarm task's container, carrying its service's ID (`addTaskContainer`).
    async fn add_task_container(
        &self,
        container_id: &str,
        service_id: &str,
        networks: &[ObjectRef],
    ) {
        self.upsert_container(UpsertContainer {
            container_id: container_id.to_owned(),
            agent_id: Some(AGENT_A.to_owned()),
            name: container_id.to_owned(),
            status: "running".to_owned(),
            networks_json: Some(json_of(Some(networks))),
            mounts_json: Some(json_of(Some(&[] as &[MountRef]))),
            swarm_service_id: Some(service_id.to_owned()),
            ..UpsertContainer::default()
        })
        .await;
    }

    async fn tombstone_service(&self, service_id: &str) {
        resource_tombstones::upsert_resource_tombstone(
            &self.db,
            &ResourceTombstone {
                kind: "service".to_owned(),
                resource_id: service_id.to_owned(),
                version: 1,
                collected_at: self.stamp(),
            },
        )
        .await
        .expect("tombstone service");
    }

    /// `addService`.
    async fn add_service(
        &self,
        service_id: &str,
        name: &str,
        networks: Option<&[ObjectRef]>,
        configs: Option<&[ObjectRef]>,
        secrets: Option<&[ObjectRef]>,
    ) {
        services::upsert_service_rows(
            &self.db,
            &UpsertService {
                service_id: service_id.to_owned(),
                name: name.to_owned(),
                mode: "replicated".to_owned(),
                image_ref: "nginx:1.27".to_owned(),
                collected_at: self.stamp(),
                network_refs_json: Some(json_of(networks)),
                config_refs_json: Some(json_of(configs)),
                secret_refs_json: Some(json_of(secrets)),
                ..UpsertService::default()
            },
        )
        .await
        .expect("upsert service");
    }

    /// A node row (`UpsertNode` in the Go tests).
    async fn add_node(&self, node_id: &str, role: &str, status: &str) {
        nodes::upsert_node_rows(
            &self.db,
            &UpsertNode {
                node_id: node_id.to_owned(),
                hostname: format!("{node_id}.local"),
                role: role.to_owned(),
                availability: "active".to_owned(),
                status: status.to_owned(),
                engine_version: "27.0.0".to_owned(),
                os: "linux".to_owned(),
                arch: "amd64".to_owned(),
                collected_at: self.stamp(),
                ..UpsertNode::default()
            },
        )
        .await
        .expect("upsert node");
    }

    /// The leader's authoritative member list.
    async fn apply_membership(&self, present: &[&str]) {
        let present: Vec<String> = present.iter().map(|id| (*id).to_owned()).collect();
        nodes::apply_node_membership(&self.db, &present, self.now)
            .await
            .expect("apply membership");
    }

    /// Binds the agent to a Swarm node on its current session (`bind`).
    async fn bind(&self, agent_id: &str, node_id: &str) {
        let session = self
            .sessions
            .current_session_id(agent_id)
            .unwrap_or_default();
        self.apply_binding(agent_id, STATE_SWARM_NODE, node_id, &session)
            .await;
    }

    /// The definitive "not in a Swarm" report, the only thing that establishes Swarm absence
    /// (`bindNonSwarm`).
    async fn bind_non_swarm(&self, agent_id: &str) {
        let session = self
            .sessions
            .current_session_id(agent_id)
            .unwrap_or_default();
        self.apply_binding(agent_id, STATE_NON_SWARM, "", &session)
            .await;
    }

    async fn apply_binding(&self, agent_id: &str, state: &str, node_id: &str, session_id: &str) {
        agent_node_bindings::apply_agent_node_binding(
            &self.db,
            &ApplyBinding {
                agent_id,
                state,
                node_id,
                session_id,
                observed_at: &self.stamp(),
                offline_handoff_cutoff: None,
            },
        )
        .await
        .expect("bind");
    }

    /// `declareCompose`.
    async fn declare_compose(
        &self,
        agent_id: &str,
        session_id: &str,
        complete: bool,
        projects: Vec<ProjectDeclaration>,
    ) {
        self.declare_compose_at(agent_id, session_id, complete, self.now, projects)
            .await;
    }

    /// `declareComposeAt`, generation 1.
    async fn declare_compose_at(
        &self,
        agent_id: &str,
        session_id: &str,
        complete: bool,
        collected_at: Timestamp,
        projects: Vec<ProjectDeclaration>,
    ) {
        let incomplete_reason = if complete {
            String::new()
        } else {
            "one project could not be enumerated".to_owned()
        };
        let applied = compose_declarations::apply_compose_declarations(
            &self.db,
            &Snapshot {
                agent_id: agent_id.to_owned(),
                session_id: session_id.to_owned(),
                generation: 1,
                complete,
                incomplete_reason,
                collected_at: stamp::rfc3339(collected_at),
                projects,
            },
            &self.stamp(),
        )
        .await
        .expect("apply declarations");
        assert!(applied, "declarations for {agent_id:?} were not applied");
    }

    async fn network(&self, network_id: &str) -> Verdict {
        self.project()
            .await
            .networks
            .remove(network_id)
            .unwrap_or_else(|| panic!("no verdict for network {network_id}"))
    }
}

/// The common baseline: one online Swarm-less agent with fresh, complete coverage of every kind it
/// reports, and the definitive non-Swarm report without which Swarm absence is never established
/// (`fullyCoveredSingleHost`).
async fn fully_covered_single_host() -> World {
    let world = World::new().await;
    world.add_agent(AGENT_A, "online", SESS_A).await;
    world.cover(AGENT_A, SESS_A, ALL_REPORTED).await;
    world.bind_non_swarm(AGENT_A).await;
    world
}

/// A projection's network verdict, which must exist.
fn network<'p>(projection: &'p Projection, network_id: &str) -> &'p Verdict {
    projection
        .networks
        .get(network_id)
        .unwrap_or_else(|| panic!("no verdict for network {network_id}"))
}

/// A projection's verdict for `name` on agent A, which must exist.
fn volume<'p>(projection: &'p Projection, name: &str, agent_id: &str) -> &'p VolumeVerdict {
    projection
        .volumes
        .get(&VolumeKey {
            volume_name: name.to_owned(),
            agent_id: agent_id.to_owned(),
        })
        .unwrap_or_else(|| panic!("no verdict for volume {name}"))
}
