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

//! Ported from `internal/transport/hub/consumer_evidence_test.go`: the consumer evidence an
//! agent reports, from the wire record to the stored column.

use std::collections::BTreeMap;
use std::time::Duration;

use jiff::Timestamp;
use runhold_protocol::wire::{
    ContainerRecord, InventoryKind, MountRef, ObjectRef, ServiceRecord, VolumeRecord,
};
use sqlx::SqlitePool;
use tokio::time::Instant;

use crate::db::repo::containers::{self, Container};
use crate::hub::inventory::test_support::{snapshot, wait_for_service, write_snapshot};
use crate::hub::testing::{Client, Options, setup};

/// How long the evidence polls wait (`waitForContainer`'s 3s).
const EVIDENCE_WAIT: Duration = Duration::from_secs(3);

/// A container-only snapshot, complete (`sendContainerEvidenceSnapshot`).
async fn send_container_evidence_snapshot(
    client: &mut Client,
    collected_at: &str,
    record: ContainerRecord,
) {
    let mut payload = snapshot(&[InventoryKind::Container], collected_at, false);
    payload.completeness = BTreeMap::from([(InventoryKind::Container, true)]);
    payload.containers = Some(vec![record]);
    write_snapshot(client, &payload, &format!("ctr-evidence-{collected_at}")).await;
}

/// A leader-claiming service-only snapshot, complete (`sendServiceRefsSnapshot`).
async fn send_service_refs_snapshot(
    client: &mut Client,
    collected_at: &str,
    record: ServiceRecord,
) {
    let mut payload = snapshot(&[InventoryKind::Service], collected_at, true);
    payload.completeness = BTreeMap::from([(InventoryKind::Service, true)]);
    payload.services = Some(vec![record]);
    write_snapshot(client, &payload, &format!("svc-refs-{collected_at}")).await;
}

/// A one-volume snapshot, complete (`sendVolumeSnapshot`).
async fn send_volume_snapshot(client: &mut Client, collected_at: &str, volume_name: &str) {
    let mut payload = snapshot(&[InventoryKind::Volume], collected_at, false);
    payload.completeness = BTreeMap::from([(InventoryKind::Volume, true)]);
    payload.volumes = Some(vec![VolumeRecord {
        volume_name: volume_name.to_owned(),
        driver: "local".to_owned(),
        scope: "local".to_owned(),
        collected_at: collected_at.to_owned(),
        ..VolumeRecord::default()
    }]);
    write_snapshot(client, &payload, &format!("vol-{collected_at}")).await;
}

/// Polls the container until `ready` (`waitForContainer`).
async fn wait_for_container(
    db: &SqlitePool,
    container_id: &str,
    what: &str,
    ready: impl Fn(&Container) -> bool,
) -> Container {
    let deadline = Instant::now() + EVIDENCE_WAIT;
    loop {
        if let Some(container) = containers::get_container_by_id(db, container_id)
            .await
            .unwrap()
            && ready(&container)
        {
            return container;
        }
        assert!(Instant::now() < deadline, "timed out waiting for {what}");
        tokio::time::sleep(Duration::from_millis(20)).await;
    }
}

/// A volume's stamps (`GetVolumeByNameAndAgent`, read only by M5 handlers).
#[derive(Debug, sqlx::FromRow)]
#[expect(
    clippy::struct_field_names,
    reason = "named after the volume's columns"
)]
struct VolumeStamps {
    first_seen_at: Option<String>,
    collected_at: String,
    last_seen_used_at: Option<String>,
}

/// Polls the volume until `ready` (`waitForVolume`).
async fn wait_for_volume(
    db: &SqlitePool,
    volume_name: &str,
    agent_id: &str,
    what: &str,
    ready: impl Fn(&VolumeStamps) -> bool,
) -> VolumeStamps {
    let deadline = Instant::now() + EVIDENCE_WAIT;
    loop {
        let volume: Option<VolumeStamps> = sqlx::query_as(
            "SELECT first_seen_at, collected_at, last_seen_used_at FROM volumes
             WHERE volume_name = ? AND agent_id = ? LIMIT 1",
        )
        .bind(volume_name)
        .bind(agent_id)
        .fetch_optional(db)
        .await
        .unwrap();
        if let Some(volume) = volume
            && ready(&volume)
        {
            return volume;
        }
        assert!(Instant::now() < deadline, "timed out waiting for {what}");
        tokio::time::sleep(Duration::from_millis(20)).await;
    }
}

fn container(id: &str, name: &str, collected_at: &str) -> ContainerRecord {
    ContainerRecord {
        container_id: id.to_owned(),
        name: name.to_owned(),
        image_ref: "nginx:1.27".to_owned(),
        status: "running".to_owned(),
        collected_at: collected_at.to_owned(),
        ..ContainerRecord::default()
    }
}

fn object_ref(id: &str, name: &str) -> ObjectRef {
    ObjectRef {
        id: id.to_owned(),
        name: name.to_owned(),
        ..ObjectRef::default()
    }
}

/// Go: `TestConsumerEvidence_ContainerAttachmentsPersisted`
#[tokio::test]
async fn consumer_evidence_container_attachments_persisted() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let mut record = container("ctr-evidence", "evidence", "2026-03-03T00:00:00Z");
    record.networks = Some(vec![
        object_ref("net-a", "frontend"),
        object_ref("net-b", "backend"),
    ]);
    record.mounts = Some(vec![
        MountRef {
            mount_type: "volume".to_owned(),
            name: "pgdata".to_owned(),
            destination: "/data".to_owned(),
            driver: "local".to_owned(),
        },
        MountRef {
            mount_type: "bind".to_owned(),
            destination: "/etc/localtime".to_owned(),
            ..MountRef::default()
        },
    ]);
    record.platform_os = "linux".to_owned();
    record.platform_arch = "arm64".to_owned();
    send_container_evidence_snapshot(&mut client, "2026-03-03T00:00:00Z", record).await;

    let stored = wait_for_container(
        &fixture.db,
        "ctr-evidence",
        "container evidence",
        |stored| stored.networks_json.is_some(),
    )
    .await;
    let networks: Vec<ObjectRef> =
        serde_json::from_str(stored.networks_json.as_deref().unwrap()).unwrap();
    assert_eq!(networks.len(), 2, "{networks:?}");
    assert_eq!(networks[0].id, "net-a");
    assert_eq!(networks[1].name, "backend");
    let mounts: Vec<MountRef> =
        serde_json::from_str(stored.mounts_json.as_deref().unwrap()).unwrap();
    assert_eq!(mounts.len(), 2, "{mounts:?}");
    assert_eq!(mounts[0].name, "pgdata");
    assert_eq!(mounts[1].mount_type, "bind");
    assert_eq!(stored.platform_os.as_deref(), Some("linux"));
    assert_eq!(stored.platform_arch.as_deref(), Some("arm64"));

    // An agent that reports the fields and now attaches to nothing sends empty arrays.
    let mut detached = container("ctr-evidence", "evidence", "2026-03-03T00:00:01Z");
    detached.networks = Some(Vec::new());
    detached.mounts = Some(Vec::new());
    detached.platform_os = "linux".to_owned();
    detached.platform_arch = "arm64".to_owned();
    send_container_evidence_snapshot(&mut client, "2026-03-03T00:00:01Z", detached).await;
    let stored = wait_for_container(&fixture.db, "ctr-evidence", "detached evidence", |stored| {
        stored.networks_json.as_deref() == Some("[]")
    })
    .await;
    assert_eq!(stored.mounts_json.as_deref(), Some("[]"));
}

/// Go: `TestConsumerEvidence_PreV061AgentDoesNotEraseAttachments`
#[tokio::test]
async fn consumer_evidence_pre_v061_agent_does_not_erase_attachments() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let mut record = container("ctr-upgrade", "upgrade", "2026-03-04T00:00:00Z");
    record.networks = Some(vec![object_ref("net-keep", "keepme")]);
    record.mounts = Some(vec![MountRef {
        mount_type: "volume".to_owned(),
        name: "keepvol".to_owned(),
        ..MountRef::default()
    }]);
    record.platform_os = "linux".to_owned();
    record.platform_arch = "amd64".to_owned();
    send_container_evidence_snapshot(&mut client, "2026-03-04T00:00:00Z", record).await;
    wait_for_container(&fixture.db, "ctr-upgrade", "2.1 agent evidence", |stored| {
        stored.networks_json.is_some()
    })
    .await;

    // The same container from an agent that does not know these fields.
    let older = container("ctr-upgrade", "upgrade-renamed", "2026-03-04T00:00:01Z");
    send_container_evidence_snapshot(&mut client, "2026-03-04T00:00:01Z", older).await;
    let stored = wait_for_container(&fixture.db, "ctr-upgrade", "pre-2.1 snapshot", |stored| {
        stored.name == "upgrade-renamed"
    })
    .await;
    assert!(
        stored
            .networks_json
            .as_deref()
            .is_some_and(|json| json != "[]"),
        "networks_json must survive a pre-2.1 snapshot, got {:?}",
        stored.networks_json
    );
    assert!(
        stored
            .mounts_json
            .as_deref()
            .is_some_and(|json| json != "[]"),
        "mounts_json must survive a pre-2.1 snapshot, got {:?}",
        stored.mounts_json
    );
    assert_eq!(stored.platform_os.as_deref(), Some("linux"));
    assert_eq!(stored.platform_arch.as_deref(), Some("amd64"));
}

/// Go: `TestConsumerEvidence_ReportedUnknownPlatformClearsStaleValue`
#[tokio::test]
async fn consumer_evidence_reported_unknown_platform_clears_stale_value() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let mut record = container("ctr-platform", "platform", "2026-03-07T00:00:00Z");
    record.networks = Some(Vec::new());
    record.mounts = Some(Vec::new());
    record.platform_os = "linux".to_owned();
    record.platform_arch = "arm64".to_owned();
    send_container_evidence_snapshot(&mut client, "2026-03-07T00:00:00Z", record).await;
    wait_for_container(&fixture.db, "ctr-platform", "platform", |stored| {
        stored.platform_arch.as_deref() == Some("arm64")
    })
    .await;

    // The same evidence block, but no platform.
    let mut recreated = container("ctr-platform", "platform-recreated", "2026-03-07T00:00:01Z");
    recreated.networks = Some(Vec::new());
    recreated.mounts = Some(Vec::new());
    send_container_evidence_snapshot(&mut client, "2026-03-07T00:00:01Z", recreated).await;
    let stored = wait_for_container(
        &fixture.db,
        "ctr-platform",
        "reported-unknown platform",
        |stored| stored.name == "platform-recreated",
    )
    .await;
    assert_eq!(stored.platform_os.as_deref().unwrap_or(""), "");
    assert_eq!(stored.platform_arch.as_deref().unwrap_or(""), "");
}

/// Go: `TestConsumerEvidence_ServiceRefsPersisted`
#[tokio::test]
async fn consumer_evidence_service_refs_persisted() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let record = ServiceRecord {
        service_id: "svc-refs".to_owned(),
        name: "refs".to_owned(),
        mode: "replicated".to_owned(),
        image_ref: "nginx:1.27".to_owned(),
        collected_at: "2026-03-05T00:00:00Z".to_owned(),
        network_refs: Some(vec![
            object_ref("net-1", ""),
            ObjectRef {
                target: "undecidable-target".to_owned(),
                ..ObjectRef::default()
            },
        ]),
        config_refs: Some(vec![object_ref("cfg-1", "nginx-conf")]),
        secret_refs: Some(vec![object_ref("sec-1", "db-password")]),
        ..ServiceRecord::default()
    };
    send_service_refs_snapshot(&mut client, "2026-03-05T00:00:00Z", record).await;
    let stored = wait_for_service(&fixture.db, "svc-refs", "service refs", |svc| {
        svc.config_refs_json.is_some()
    })
    .await;

    let networks: Vec<ObjectRef> =
        serde_json::from_str(stored.network_refs_json.as_deref().unwrap()).unwrap();
    assert_eq!(networks.len(), 2, "{networks:?}");
    assert_eq!(networks[0].id, "net-1");
    assert_eq!(networks[1].target, "undecidable-target");
    assert_eq!(networks[1].name, "");
    let configs: Vec<ObjectRef> =
        serde_json::from_str(stored.config_refs_json.as_deref().unwrap()).unwrap();
    assert_eq!(configs.len(), 1);
    assert_eq!(configs[0].name, "nginx-conf");
    let secrets: Vec<ObjectRef> =
        serde_json::from_str(stored.secret_refs_json.as_deref().unwrap()).unwrap();
    assert_eq!(secrets.len(), 1);
    assert_eq!(secrets[0].id, "sec-1");
    assert_eq!(secrets[0].name, "db-password");
    // Identity only: nothing along this path reads a secret's value.
    assert_eq!(
        stored.secret_refs_json.as_deref(),
        Some(r#"[{"id":"sec-1","name":"db-password"}]"#)
    );
    assert_eq!(stored.spec_json, None, "spec_json must stay unpopulated");
}

/// A `first_seen_at` no upsert could write.
const PINNED: &str = "2000-01-01T00:00:00Z";

/// Go: `TestConsumerEvidence_VolumeFirstSeenAtStampedOnce`
#[tokio::test]
async fn consumer_evidence_volume_first_seen_at_stamped_once() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let before = fixture.hub.clock().now() - jiff::SignedDuration::from_secs(1);

    // Both snapshots are stamped by the agent in the past: the backdating this guards against.
    send_volume_snapshot(&mut client, "2026-03-06T00:00:00Z", "vol-first-seen").await;
    let first = wait_for_volume(
        &fixture.db,
        "vol-first-seen",
        fixture.agent_id,
        "first_seen_at to be stamped",
        |volume| volume.first_seen_at.is_some(),
    )
    .await;
    let first_seen = first.first_seen_at.clone().unwrap();
    let parsed: Timestamp = first_seen.parse().unwrap();
    assert!(
        parsed >= before,
        "first_seen_at must be controller observation time, got {first_seen}"
    );
    assert_ne!(
        first_seen, first.collected_at,
        "first_seen_at must not be taken from the agent's collected_at"
    );

    // Pinned to a sentinel no upsert could write.
    sqlx::query("UPDATE volumes SET first_seen_at = ? WHERE volume_name = ? AND agent_id = ?")
        .bind(PINNED)
        .bind("vol-first-seen")
        .bind(fixture.agent_id)
        .execute(&fixture.db)
        .await
        .unwrap();

    send_volume_snapshot(&mut client, "2026-03-06T01:00:00Z", "vol-first-seen").await;
    let second = wait_for_volume(
        &fixture.db,
        "vol-first-seen",
        fixture.agent_id,
        "the second volume snapshot",
        |volume| volume.collected_at == "2026-03-06T01:00:00Z",
    )
    .await;
    assert_eq!(
        second.first_seen_at.as_deref(),
        Some(PINNED),
        "first_seen_at must not move on a later report"
    );
    assert_eq!(
        second.last_seen_used_at, None,
        "last_seen_used_at is not written by ingest"
    );
}
