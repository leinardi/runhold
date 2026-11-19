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

//! Ported from `internal/transport/hub/inventory_test.go`; the completeness, Swarm network and
//! consumer evidence tests are in the sibling modules.

use std::collections::BTreeMap;
use std::time::Duration;

use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::{
    ContainerRecord, DeltaItem, Envelope, InventoryDeltaPayload, InventoryKind, MessageType,
    TaskRecord,
};

use super::test_support::{
    AGENT_B, dial_second_agent, drain_events, eventually, get_service, next_event, node,
    row_exists, send_node_snapshot, send_service_snapshot_at, service, snapshot, task_refs,
    transition_states, wait_for_service, write_snapshot,
};
use crate::db::repo::containers;
use crate::db::stamp;
use crate::eventbus::EventType;
use crate::hub::testing::{
    Fixture, Options, envelope, read, setup, sync_session, wait_session_gone, write,
};

mod completeness;
mod consumer_evidence;
mod events;
mod swarm_networks;

/// Now on the fixture's clock, as an agent stamps `collectedAt`.
fn now(fixture: &Fixture) -> String {
    stamp::rfc3339(fixture.hub.clock().now())
}

/// Go: `TestConnect_AcceptsLargeInventorySnapshot`
#[tokio::test]
async fn connect_accepts_large_inventory_snapshot() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let large_label = "x".repeat(400);
    let mut payload = snapshot(&[InventoryKind::Node], "", false);
    payload.nodes = Some(
        (0..100)
            .map(|idx| {
                let mut record = node(
                    &format!("node-large-{idx}"),
                    &format!("large-node-{idx}"),
                    "ready",
                    "",
                );
                record.addr = "10.0.0.1".to_owned();
                record.labels = Some(BTreeMap::from([("large".to_owned(), large_label.clone())]));
                record
            })
            .collect(),
    );
    let raw = runhold_protocol::go_json::to_string(&payload).unwrap();
    assert!(
        raw.len() > 32768,
        "test snapshot size = {}, want larger than websocket default limit",
        raw.len()
    );
    write_snapshot(&mut client, &payload, "large-snapshot-001").await;
    // An ordering barrier: what is under test is that the hub read a frame above the library's
    // default limit at all, which the database cannot show for this one frame.
    tokio::time::sleep(Duration::from_millis(50)).await;
    fixture
        .hub
        .send(
            fixture.agent_id,
            Envelope {
                message_type: MessageType::Ping,
                id: "post-large-snapshot".to_owned(),
                ts: GoTime::default(),
                payload: None,
            },
        )
        .expect("send after large snapshot");
    let received = read(&mut client, Duration::from_secs(10)).await;
    assert_eq!(received.id, "post-large-snapshot");
}

/// Go: `TestUpsertNode_PublishesNodeStatusChangedOnTransition`
#[tokio::test]
async fn upsert_node_publishes_node_status_changed_on_transition() {
    let fixture = setup(Options {
        with_bus: true,
        ..Options::default()
    })
    .await;
    let mut subscription = fixture.bus.as_ref().unwrap().subscribe();
    let mut client = fixture.dial(fixture.agent_id).await;
    // The online agent.status_changed event is published as the session registers.
    drain_events(&mut subscription).await;

    send_node_snapshot(&fixture, &mut client, "node-status-1", "ready").await;
    let first = next_event(
        &mut subscription,
        EventType::NodeStatusChanged,
        Duration::from_millis(200),
    )
    .await;
    assert!(
        first.is_none(),
        "expected no node.status_changed on first snapshot, got {first:?}"
    );

    send_node_snapshot(&fixture, &mut client, "node-status-1", "down").await;
    let transition = next_event(
        &mut subscription,
        EventType::NodeStatusChanged,
        Duration::from_secs(2),
    )
    .await
    .expect("a node.status_changed event on ready->down transition");
    assert_eq!(transition["status"], "down");
    assert_eq!(transition["previousStatus"], "ready");
    assert_eq!(transition["nodeId"], "node-status-1");

    send_node_snapshot(&fixture, &mut client, "node-status-1", "down").await;
    let repeat = next_event(
        &mut subscription,
        EventType::NodeStatusChanged,
        Duration::from_millis(200),
    )
    .await;
    assert!(
        repeat.is_none(),
        "expected no node.status_changed when status repeats, got {repeat:?}"
    );
}

/// Go: `TestUpsertService_PublishesUpdateStatusChangedOnTransition`
#[tokio::test]
async fn upsert_service_publishes_update_status_changed_on_transition() {
    let fixture = setup(Options {
        with_bus: true,
        ..Options::default()
    })
    .await;
    let mut subscription = fixture.bus.as_ref().unwrap().subscribe();
    let mut client = fixture.dial(fixture.agent_id).await;
    drain_events(&mut subscription).await;

    // "updating" is a notable first-seen state, so a service first seen mid-rollout publishes.
    send_service_snapshot_at(&mut client, "svc-status-1", "updating", &now(&fixture)).await;
    let first = next_event(
        &mut subscription,
        EventType::ServiceUpdateStatusChanged,
        Duration::from_secs(2),
    )
    .await
    .expect("a service.update_status_changed event on first-seen updating");
    assert_eq!(first["state"], "updating");
    assert_eq!(first["previousState"], "");
    assert_eq!(first["serviceId"], "svc-status-1");

    send_service_snapshot_at(&mut client, "svc-status-1", "paused", &now(&fixture)).await;
    let transition = next_event(
        &mut subscription,
        EventType::ServiceUpdateStatusChanged,
        Duration::from_secs(2),
    )
    .await
    .expect("a service.update_status_changed event on updating->paused transition");
    assert_eq!(transition["state"], "paused");
    assert_eq!(transition["previousState"], "updating");
    assert_eq!(transition["serviceId"], "svc-status-1");

    send_service_snapshot_at(&mut client, "svc-status-1", "paused", &now(&fixture)).await;
    let repeat = next_event(
        &mut subscription,
        EventType::ServiceUpdateStatusChanged,
        Duration::from_millis(200),
    )
    .await;
    assert!(
        repeat.is_none(),
        "expected no service.update_status_changed when state repeats, got {repeat:?}"
    );
}

/// Go: `TestUpsertService_PersistsUpdateTransitionHistory`
#[tokio::test]
async fn upsert_service_persists_update_transition_history() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    for state in [
        "updating",
        "paused",
        "rollback_started",
        "rollback_completed",
    ] {
        send_service_snapshot_at(&mut client, "svc-history-1", state, &now(&fixture)).await;
        tokio::time::sleep(Duration::from_millis(50)).await;
    }
    sync_session(&fixture.hub, &mut client).await;
    let got = transition_states(&fixture.db, "svc-history-1").await;
    // The first "updating" of a new service is a notable first-seen state, so it has its row.
    assert_eq!(
        got,
        [
            "rollback_completed",
            "rollback_started",
            "paused",
            "updating"
        ]
    );
}

/// Go: `TestUpsertService_StaleSnapshotDoesNotReverseNewerState`
#[tokio::test]
async fn upsert_service_stale_snapshot_does_not_reverse_newer_state() {
    const SERVICE_ID: &str = "svc-stale-1";
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    // The fresher write arrives first; the delayed one, collected earlier, after it.
    send_service_snapshot_at(&mut client, SERVICE_ID, "completed", "2026-01-01T10:01:00Z").await;
    send_service_snapshot_at(&mut client, SERVICE_ID, "updating", "2026-01-01T10:00:00Z").await;
    sync_session(&fixture.hub, &mut client).await;

    let stored = get_service(&fixture.db, SERVICE_ID).await.unwrap();
    assert_eq!(stored.collected_at, "2026-01-01T10:01:00Z");
    assert_eq!(
        stored.update_state.as_deref(),
        Some("completed"),
        "the stale write must not overwrite the fresher one"
    );
    let transitions = transition_states(&fixture.db, SERVICE_ID).await;
    assert!(
        transitions.is_empty(),
        "the stale write must not record a transition never applied, got {transitions:?}"
    );
}

/// Go: `TestPruneServicesNotIn_RemovesRowLastWrittenByADifferentAgent`
#[tokio::test]
async fn prune_services_not_in_removes_row_last_written_by_a_different_agent() {
    const SERVICE_ID: &str = "svc-prune-owner-1";
    let fixture = setup(Options::default()).await;
    let (mut client_a, mut client_b) = dial_second_agent(&fixture).await;

    // Two claims from A confirm it.
    send_service_snapshot_at(&mut client_a, SERVICE_ID, "", "2020-01-01T00:00:00Z").await;
    wait_for_service(
        &fixture.db,
        SERVICE_ID,
        "agent A's snapshot to land",
        |svc| svc.collected_at == "2020-01-01T00:00:00Z",
    )
    .await;
    send_service_snapshot_at(&mut client_a, SERVICE_ID, "", "2020-01-01T00:00:01Z").await;
    wait_for_service(
        &fixture.db,
        SERVICE_ID,
        "agent A's second snapshot",
        |svc| svc.collected_at == "2020-01-01T00:00:01Z",
    )
    .await;

    // B's fresher report makes it the row's owner, and displaces and fences A.
    send_service_snapshot_at(&mut client_b, SERVICE_ID, "", "2021-01-01T00:00:00Z").await;
    wait_for_service(
        &fixture.db,
        SERVICE_ID,
        "agent B to become the row's owner",
        |svc| svc.agent_id.as_deref() == Some(AGENT_B),
    )
    .await;

    // A reconnects, a new session unfenced from the start, and confirms again.
    drop(client_a);
    wait_session_gone(&fixture.hub, fixture.agent_id).await;
    let mut client_a2 = fixture.dial(fixture.agent_id).await;
    send_service_snapshot_at(&mut client_a2, SERVICE_ID, "", "2022-01-01T00:00:00Z").await;
    wait_for_service(
        &fixture.db,
        SERVICE_ID,
        "reconnected A's first snapshot",
        |svc| svc.collected_at == "2022-01-01T00:00:00Z",
    )
    .await;
    send_service_snapshot_at(&mut client_a2, SERVICE_ID, "", "2022-01-01T00:00:01Z").await;
    wait_for_service(
        &fixture.db,
        SERVICE_ID,
        "reconnected A's confirming snapshot",
        |svc| svc.collected_at == "2022-01-01T00:00:01Z",
    )
    .await;

    // Zero services from the confirmed A: the row B owns by agent ID is pruned all the same.
    let mut empty = snapshot(&[InventoryKind::Service], "2022-01-01T00:00:02Z", true);
    empty.services = Some(Vec::new());
    write_snapshot(&mut client_a2, &empty, "snapshot-empty").await;
    eventually(
        "agent A's empty snapshot to prune the row owned by agent B",
        || async { get_service(&fixture.db, SERVICE_ID).await.is_none() },
    )
    .await;
}

/// Go: `TestServiceSnapshot_PublishesStatusChangedForSameSnapshotTaskTransition`
#[tokio::test]
async fn service_snapshot_publishes_status_changed_for_same_snapshot_task_transition() {
    let fixture = setup(Options {
        with_bus: true,
        ..Options::default()
    })
    .await;
    let mut subscription = fixture.bus.as_ref().unwrap().subscribe();
    let mut client = fixture.dial(fixture.agent_id).await;
    drain_events(&mut subscription).await;

    let with_task = |collected_at: &str, task_state: &str, task_version: i64, task_at: &str| {
        let mut payload = snapshot(
            &[
                InventoryKind::Task,
                InventoryKind::Service,
                InventoryKind::Node,
            ],
            collected_at,
            true,
        );
        let mut record = service("svc-task-driven", "svc-task-driven", "2026-01-01T00:00:00Z");
        record.replicas_desired = 1;
        record.replicas_running = 1;
        record.version = 1;
        payload.services = Some(vec![record]);
        payload.tasks = Some(vec![TaskRecord {
            task_id: "task-1".to_owned(),
            service_id: "svc-task-driven".to_owned(),
            current_state: task_state.to_owned(),
            desired_state: "running".to_owned(),
            image_ref: "nginx:latest".to_owned(),
            version: task_version,
            collected_at: task_at.to_owned(),
            ..TaskRecord::default()
        }]);
        payload
    };

    let initial = with_task("2026-01-01T00:00:00Z", "running", 1, "2026-01-01T00:00:00Z");
    write_snapshot(&mut client, &initial, "snapshot-initial").await;
    sync_session(&fixture.hub, &mut client).await;
    drain_events(&mut subscription).await;
    wait_for_service(
        &fixture.db,
        "svc-task-driven",
        "initial replicas_running=1",
        |svc| svc.replicas_running == Some(1),
    )
    .await;

    // The service record still says 1, but its task failed in this same snapshot.
    let transition = with_task("2026-01-01T00:01:00Z", "failed", 2, "2026-01-01T00:01:00Z");
    write_snapshot(&mut client, &transition, "snapshot-transition").await;
    let event = next_event(
        &mut subscription,
        EventType::ServiceStatusChanged,
        Duration::from_secs(2),
    )
    .await
    .expect("a service.status_changed event for the same-snapshot task transition");
    assert_eq!(event["serviceId"], "svc-task-driven");
    assert_eq!(event["status"], "0/1");
    assert_eq!(event["previousStatus"], "1/1");
}

/// Go: `TestConnect_ScrubsDanglingTaskReferences`
#[tokio::test]
async fn connect_scrubs_dangling_task_references() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let collected_at = now(&fixture);
    let mut payload = snapshot(&[InventoryKind::Container], &collected_at, false);
    // No node and no service: the task's references dangle on arrival.
    payload.tasks = Some(vec![TaskRecord {
        task_id: "task-orphan-1".to_owned(),
        service_id: "service-does-not-exist".to_owned(),
        node_id: "node-does-not-exist".to_owned(),
        image_ref: "alpine:3.19".to_owned(),
        current_state: "shutdown".to_owned(),
        desired_state: "shutdown".to_owned(),
        collected_at: collected_at.clone(),
        ..TaskRecord::default()
    }]);
    payload.containers = Some(vec![ContainerRecord {
        container_id: "container-after-orphan-task-1".to_owned(),
        name: "after-orphan-task".to_owned(),
        image_ref: "alpine:3.19".to_owned(),
        status: "running".to_owned(),
        collected_at,
        ..ContainerRecord::default()
    }]);
    write_snapshot(&mut client, &payload, "orphan-task-snapshot-001").await;
    sync_session(&fixture.hub, &mut client).await;

    let (service_id, node_id) = task_refs(&fixture.db, "task-orphan-1").await.unwrap();
    assert_eq!(service_id, None, "a dangling service reference is scrubbed");
    assert_eq!(node_id, None, "a dangling node reference is scrubbed");
    let container = containers::get_container_by_id(&fixture.db, "container-after-orphan-task-1")
        .await
        .unwrap();
    assert!(
        container.is_some(),
        "the container step must still run despite the orphan task"
    );
}

/// Go: `TestInventoryDelta_ServiceRemovalIsNotHandled`
#[tokio::test]
async fn inventory_delta_service_removal_is_not_handled() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let mut payload = snapshot(&[InventoryKind::Service], "2026-01-01T00:00:00Z", true);
    let mut record = service(
        "svc-delta-remove",
        "svc-delta-remove",
        "2026-01-01T00:00:00Z",
    );
    record.version = 5;
    payload.services = Some(vec![record]);
    write_snapshot(&mut client, &payload, "snapshot-initial").await;
    wait_for_service(
        &fixture.db,
        "svc-delta-remove",
        "initial service write",
        |_| true,
    )
    .await;

    let delta = InventoryDeltaPayload {
        remove: Some(vec![DeltaItem {
            kind: InventoryKind::Service,
            id: "svc-delta-remove".to_owned(),
        }]),
        ..InventoryDeltaPayload::default()
    };
    write(
        &mut client,
        &envelope(MessageType::InventoryDelta, "delta-service-remove", &delta),
    )
    .await;
    sync_session(&fixture.hub, &mut client).await;
    assert!(
        row_exists(&fixture.db, "services", "service_id", "svc-delta-remove").await,
        "a service must survive a service-removal delta"
    );
}
