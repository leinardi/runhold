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

//! What the inventory and authority tests share (`hub_test.go`'s snapshot helpers): snapshots
//! written as an agent writes them, a second agent, and polls over the rows they produce.

use std::collections::BTreeMap;
use std::time::Duration;

use runhold_protocol::wire::{
    InventoryKind, InventorySnapshotPayload, MessageType, NodeRecord, ServiceRecord,
};
use sqlx::SqlitePool;
use tokio::time::Instant;

use crate::db::repo::nodes::{self, Node};
use crate::db::repo::services::{self, Service, UpsertService};
use crate::eventbus::{EventType, Subscription};
use crate::hub::inventory::events::StringPayload;
use crate::hub::testing::{Client, Fixture, enroll, envelope, write};

/// The second agent [`dial_second_agent`] enrolls.
pub(crate) const AGENT_B: &str = "test-agent-hub-2";

/// How long a poll waits for a row (`waitForServiceField`'s 2s).
pub(crate) const ROW_WAIT: Duration = Duration::from_secs(2);

/// How often a poll re-reads.
const POLL: Duration = Duration::from_millis(20);

/// Writes `payload` as an `inventory.snapshot` with envelope ID `id` (`writeSnapshot`).
pub(crate) async fn write_snapshot(
    client: &mut Client,
    payload: &InventorySnapshotPayload,
    id: &str,
) {
    write(
        client,
        &envelope(MessageType::InventorySnapshot, id, payload),
    )
    .await;
}

/// A minimal replicated service record.
pub(crate) fn service(service_id: &str, name: &str, collected_at: &str) -> ServiceRecord {
    ServiceRecord {
        service_id: service_id.to_owned(),
        name: name.to_owned(),
        mode: "replicated".to_owned(),
        image_ref: "nginx:latest".to_owned(),
        collected_at: collected_at.to_owned(),
        ..ServiceRecord::default()
    }
}

/// A ready worker node record.
pub(crate) fn node(node_id: &str, hostname: &str, status: &str, collected_at: &str) -> NodeRecord {
    NodeRecord {
        node_id: node_id.to_owned(),
        hostname: hostname.to_owned(),
        role: "worker".to_owned(),
        availability: "active".to_owned(),
        status: status.to_owned(),
        engine_version: "27.0.0".to_owned(),
        os: "linux".to_owned(),
        arch: "amd64".to_owned(),
        collected_at: collected_at.to_owned(),
        ..NodeRecord::default()
    }
}

/// A snapshot declaring `kinds`, collected at `collected_at`.
pub(crate) fn snapshot(
    kinds: &[InventoryKind],
    collected_at: &str,
    is_leader: bool,
) -> InventorySnapshotPayload {
    InventorySnapshotPayload {
        kinds: Some(kinds.to_vec()),
        collected_at: collected_at.to_owned(),
        is_leader,
        ..InventorySnapshotPayload::default()
    }
}

/// A one-node snapshot of `status`, not claiming leadership (`sendNodeSnapshot`).
pub(crate) async fn send_node_snapshot(
    fixture: &Fixture,
    client: &mut Client,
    node_id: &str,
    status: &str,
) {
    let collected_at = crate::db::stamp::rfc3339(fixture.hub.clock().now());
    let mut payload = snapshot(&[InventoryKind::Node], &collected_at, false);
    let mut record = node(node_id, "node-status-host", status, "");
    record.collected_at = String::new();
    payload.nodes = Some(vec![record]);
    write_snapshot(client, &payload, &format!("snapshot-{status}")).await;
}

/// A leader-claiming one-service snapshot with `update_state`, collected at `collected_at`
/// (`sendServiceSnapshotAt`).
pub(crate) async fn send_service_snapshot_at(
    client: &mut Client,
    service_id: &str,
    update_state: &str,
    collected_at: &str,
) {
    let mut payload = snapshot(&[InventoryKind::Service], collected_at, true);
    let mut record = service(service_id, "svc-status-name", collected_at);
    record.image_ref = "nginx:1.27".to_owned();
    record.update_state = update_state.to_owned();
    payload.services = Some(vec![record]);
    write_snapshot(
        client,
        &payload,
        &format!("snapshot-{update_state}-{collected_at}"),
    )
    .await;
}

/// A leader-claiming snapshot declaring nodes and services, one node per ID and one anchor
/// service, with `completeness` when given (`sendNodesAndServiceSnapshot` and its variants).
pub(crate) async fn send_nodes_and_service_snapshot(
    client: &mut Client,
    collected_at: &str,
    node_ids: &[&str],
    completeness: Option<BTreeMap<InventoryKind, bool>>,
) {
    let mut payload = snapshot(
        &[InventoryKind::Node, InventoryKind::Service],
        collected_at,
        true,
    );
    payload.nodes = Some(
        node_ids
            .iter()
            .map(|id| node(id, &format!("{id}-host"), "ready", collected_at))
            .collect(),
    );
    let mut anchor = service(
        "svc-membership-anchor",
        "svc-membership-anchor-name",
        collected_at,
    );
    anchor.image_ref = "nginx:1.27".to_owned();
    payload.services = Some(vec![anchor]);
    payload.completeness = completeness.unwrap_or_default();
    write_snapshot(client, &payload, &format!("nodes-service-{collected_at}")).await;
}

/// Enrolls [`AGENT_B`] and dials both agents, returning once both sessions are registered
/// (`dialSecondTestAgent`).
pub(crate) async fn dial_second_agent(fixture: &Fixture) -> (Client, Client) {
    enroll(&fixture.db, AGENT_B, "hub-test-host-2").await;
    let client_a = fixture.dial_unregistered(fixture.agent_id).await;
    let client_b = fixture.dial_unregistered(AGENT_B).await;
    fixture.wait_for_session(fixture.agent_id).await;
    fixture.wait_for_session(AGENT_B).await;
    (client_a, client_b)
}

/// Seeds a service row directly (`queries.UpsertService`).
pub(crate) async fn seed_service(
    db: &SqlitePool,
    service_id: &str,
    version: i64,
    collected_at: &str,
) {
    services::upsert_service_rows(
        db,
        &UpsertService {
            service_id: service_id.to_owned(),
            name: service_id.to_owned(),
            mode: "replicated".to_owned(),
            image_ref: "nginx:latest".to_owned(),
            version,
            collected_at: collected_at.to_owned(),
            ..UpsertService::default()
        },
    )
    .await
    .expect("seed service");
}

/// The service `service_id`, if stored.
pub(crate) async fn get_service(db: &SqlitePool, service_id: &str) -> Option<Service> {
    services::get_service_by_id(db, service_id)
        .await
        .expect("read service")
}

/// The node `node_id`, if stored.
pub(crate) async fn get_node(db: &SqlitePool, node_id: &str) -> Option<Node> {
    nodes::get_node_by_id(db, node_id).await.expect("read node")
}

/// Polls until `service_id` exists and `matches` (`waitForServiceField`).
pub(crate) async fn wait_for_service(
    db: &SqlitePool,
    service_id: &str,
    what: &str,
    matches: impl Fn(&Service) -> bool,
) -> Service {
    let deadline = Instant::now() + ROW_WAIT;
    loop {
        if let Some(service) = get_service(db, service_id).await
            && matches(&service)
        {
            return service;
        }
        assert!(Instant::now() < deadline, "timed out waiting for {what}");
        tokio::time::sleep(POLL).await;
    }
}

/// Polls until `node_id` exists and `matches` (`waitForNodeField`).
pub(crate) async fn wait_for_node(
    db: &SqlitePool,
    node_id: &str,
    what: &str,
    matches: impl Fn(&Node) -> bool,
) -> Node {
    let deadline = Instant::now() + ROW_WAIT;
    loop {
        if let Some(node) = get_node(db, node_id).await
            && matches(&node)
        {
            return node;
        }
        assert!(Instant::now() < deadline, "timed out waiting for {what}");
        tokio::time::sleep(POLL).await;
    }
}

/// Polls `check` until it holds, failing after [`ROW_WAIT`].
pub(crate) async fn eventually<F, Fut>(what: &str, mut check: F)
where
    F: FnMut() -> Fut,
    Fut: std::future::Future<Output = bool>,
{
    let deadline = Instant::now() + ROW_WAIT;
    while !check().await {
        assert!(Instant::now() < deadline, "timed out waiting for {what}");
        tokio::time::sleep(POLL).await;
    }
}

/// Whether a node is a confirmed, current Swarm member (`Node.IsCurrentMember`).
pub(crate) fn is_current_member(node: &Node) -> bool {
    node.membership_confirmed_at.is_some() && node.removed_at.is_none()
}

/// Discards every event queued, or arriving within 100ms (`drainEvents`).
pub(crate) async fn drain_events(subscription: &mut Subscription) {
    let deadline = Instant::now() + Duration::from_millis(100);
    while tokio::time::timeout_at(deadline, subscription.recv())
        .await
        .is_ok()
    {}
}

/// The payload of the next `event_type` event within `timeout`, other events discarded
/// (`nextNodeStatusEvent` and its siblings).
pub(crate) async fn next_event(
    subscription: &mut Subscription,
    event_type: EventType,
    timeout: Duration,
) -> Option<StringPayload> {
    let deadline = Instant::now() + timeout;
    loop {
        let event = tokio::time::timeout_at(deadline, subscription.recv())
            .await
            .ok()??;
        if event.event_type != event_type {
            continue;
        }
        if let Some(payload) = event.payload::<StringPayload>() {
            return Some(payload.clone());
        }
    }
}

/// Whether `table` has a row whose `column` is `id`: the `Get*ByID` reads only M5 handlers use,
/// as a test-only runtime query.
pub(crate) async fn row_exists(db: &SqlitePool, table: &str, column: &str, id: &str) -> bool {
    let count: i64 =
        // Table and column are test literals, never input.
        sqlx::query_scalar(sqlx::AssertSqlSafe(format!(
            "SELECT COUNT(*) FROM {table} WHERE {column} = ?"
        )))
            .bind(id)
            .fetch_one(db)
            .await
            .expect("count rows");
    count > 0
}

/// Whether a tombstone blocks `kind`'s `resource_id`.
pub(crate) async fn tombstoned(db: &SqlitePool, kind: &str, resource_id: &str) -> bool {
    crate::db::repo::resource_tombstones::get_resource_tombstone(db, kind, resource_id)
        .await
        .expect("read tombstone")
        .is_some()
}

/// A task's stored service and node references (`GetTaskByID`), `None` when it has no row.
pub(crate) async fn task_refs(
    db: &SqlitePool,
    task_id: &str,
) -> Option<(Option<String>, Option<String>)> {
    sqlx::query_as("SELECT service_id, node_id FROM tasks WHERE task_id = ?")
        .bind(task_id)
        .fetch_optional(db)
        .await
        .expect("read task")
}

/// A service's transition states, newest first (`ListServiceUpdateTransitionsByService`).
pub(crate) async fn transition_states(db: &SqlitePool, service_id: &str) -> Vec<String> {
    sqlx::query_scalar(
        "SELECT state FROM service_update_transitions WHERE service_id = ?
         ORDER BY occurred_at DESC, id DESC LIMIT 10",
    )
    .bind(service_id)
    .fetch_all(db)
    .await
    .expect("list transitions")
}
