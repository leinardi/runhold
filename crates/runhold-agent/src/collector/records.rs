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

//! What the engine reported, as the wire carries it (`collector.go`'s `*InfoToRecord`).
//!
//! A reference list the engine read is always `Some` here: Go's `objectRefsToWire` keeps nil as
//! nil so that an agent that does not report a list differs from one that reports it empty, and
//! the Rust readers always report it.

use runhold_docker::{
    ConfigInfo, ContainerInfo, MountRef, NetworkInfo, NodeInfo, ObjectRef, SecretInfo, ServiceInfo,
    TaskInfo, VolumeInfo,
};
use runhold_protocol::wire::{
    ConfigRecord, ContainerRecord, MountRef as WireMountRef, NetworkRecord, NodeRecord,
    ObjectRef as WireObjectRef, SecretRecord, ServiceRecord, TaskRecord, VolumeRecord,
};

/// A container, stamped with this agent's node when the engine did not name one.
pub(super) fn container(info: ContainerInfo, self_node_id: &str) -> ContainerRecord {
    let node_id = if info.node_id.is_empty() {
        self_node_id.to_owned()
    } else {
        info.node_id
    };
    ContainerRecord {
        container_id: info.container_id,
        name: info.name,
        image_ref: info.image_ref,
        image_id: info.image_id,
        image_digest: info.image_digest,
        repo_digests: info.repo_digests,
        status: info.status,
        health_status: info.health_status,
        restart_count: info.restart_count,
        state_known: info.state_known,
        ports: info.ports,
        labels: info.labels,
        node_id,
        compose_project: info.compose_project,
        compose_service: info.compose_service,
        swarm_task_id: info.swarm_task_id,
        swarm_service_id: info.swarm_service_id,
        created_at: info.created_at,
        started_at: info.started_at,
        finished_at: info.finished_at,
        collected_at: info.collected_at,
        networks: Some(object_refs(info.networks)),
        mounts: Some(info.mounts.into_iter().map(mount_ref).collect()),
        platform_os: info.platform_os,
        platform_arch: info.platform_arch,
        exit_code: info.exit_code,
        oom_killed: info.oom_killed,
        error: info.error,
    }
}

fn object_refs(refs: Vec<ObjectRef>) -> Vec<WireObjectRef> {
    refs.into_iter()
        .map(|reference| WireObjectRef {
            id: reference.id,
            name: reference.name,
            target: reference.target,
        })
        .collect()
}

fn mount_ref(reference: MountRef) -> WireMountRef {
    WireMountRef {
        mount_type: reference.mount_type,
        name: reference.name,
        destination: reference.destination,
        driver: reference.driver,
    }
}

pub(super) fn service(info: ServiceInfo) -> ServiceRecord {
    ServiceRecord {
        service_id: info.service_id,
        name: info.name,
        mode: info.mode,
        replicas_desired: info.replicas_desired,
        replicas_running: info.replicas_running,
        completed_tasks: info.completed_tasks,
        image_ref: info.image_ref,
        image_digest: info.image_digest,
        declared_image_ref: info.declared_image_ref,
        stack: info.stack,
        ports: info.ports,
        labels: info.labels,
        collected_at: info.collected_at,
        created_at: info.created_at,
        version: info.version,
        update_state: info.update_state,
        update_message: info.update_message,
        update_started_at: info.update_started_at,
        update_completed_at: info.update_completed_at,
        previous_image_ref: info.previous_image_ref,
        network_refs: Some(object_refs(info.network_refs)),
        config_refs: Some(object_refs(info.config_refs)),
        secret_refs: Some(object_refs(info.secret_refs)),
    }
}

pub(super) fn task(info: TaskInfo) -> TaskRecord {
    TaskRecord {
        task_id: info.task_id,
        service_id: info.service_id,
        node_id: info.node_id,
        slot: info.slot,
        image_ref: info.image_ref,
        image_digest: info.image_digest,
        current_state: info.current_state,
        desired_state: info.desired_state,
        error: info.error,
        exit_code: info.exit_code,
        container_id: info.container_id,
        collected_at: info.collected_at,
        created_at: info.created_at,
        started_at: info.started_at,
        finished_at: info.finished_at,
        version: info.version,
    }
}

pub(super) fn network(info: NetworkInfo) -> NetworkRecord {
    NetworkRecord {
        network_id: info.network_id,
        name: info.name,
        driver: info.driver,
        scope: info.scope,
        ipam: Some(info.ipam),
        labels: info.labels,
        internal: info.internal,
        attachable: info.attachable,
        ingress: info.ingress,
        collected_at: info.collected_at,
    }
}

pub(super) fn volume(info: VolumeInfo) -> VolumeRecord {
    VolumeRecord {
        volume_name: info.volume_name,
        driver: info.driver,
        scope: info.scope,
        mountpoint: info.mountpoint,
        labels: info.labels,
        options: info.options,
        collected_at: info.collected_at,
    }
}

pub(super) fn config(info: ConfigInfo) -> ConfigRecord {
    ConfigRecord {
        config_id: info.config_id,
        name: info.name,
        labels: info.labels,
        created_at: info.created_at,
        updated_at: info.updated_at,
        collected_at: info.collected_at,
        version: info.version,
    }
}

pub(super) fn secret(info: SecretInfo) -> SecretRecord {
    SecretRecord {
        secret_id: info.secret_id,
        name: info.name,
        labels: info.labels,
        created_at: info.created_at,
        updated_at: info.updated_at,
        collected_at: info.collected_at,
        version: info.version,
    }
}

/// A node, stamped with the collection's time.
pub(super) fn node(info: NodeInfo, collected_at: &str) -> NodeRecord {
    NodeRecord {
        node_id: info.node_id,
        hostname: info.hostname,
        role: info.role,
        availability: info.availability,
        status: info.status,
        manager_status: info.manager_status,
        engine_version: info.engine_version,
        os: info.os,
        arch: info.arch,
        addr: info.addr,
        labels: info.labels,
        cpu_count: info.cpu_count,
        mem_bytes: info.mem_bytes,
        collected_at: collected_at.to_owned(),
        version: info.version,
    }
}
