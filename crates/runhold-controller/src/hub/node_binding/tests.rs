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

//! Node bindings over a real connection, and the inventory fencing and membership tests that
//! share their Go file (`node_binding_test.go`).
//!
//! The tests whose assertions read what an inventory snapshot wrote are ignored until the
//! inventory handlers are ported: their stub persists nothing.

use std::time::Duration;

use jiff::SignedDuration;
use runhold_protocol::wire::{
    Envelope, HelloPayload, InventoryKind, InventorySnapshotPayload, MessageType, NodeRecord,
    ServiceRecord, TaskRecord,
};
use serde_json::value::RawValue;
use sqlx::SqlitePool;

use super::super::intake::tests::eventually;
use super::super::testing::{
    Client, Fixture, Options, enroll, envelope, setup, sync_session, write,
};
use crate::db::repo::agent_node_bindings::{self, AgentNodeBinding};
use crate::db::repo::agents;
use crate::db::stamp;

/// The second agent [`dial_second_agent`] enrolls.
const AGENT_B: &str = "test-agent-hub-2";

/// How long a binding wait polls (`waitForAgentNodeBinding`'s 2 s).
const BINDING_WAIT: Duration = Duration::from_secs(2);

/// Writes `hello` (`sendHello`).
async fn send_hello(client: &mut Client, hello: &HelloPayload) {
    let id = format!("hello-{}", hello.self_node_id);
    write(client, &envelope(MessageType::Hello, &id, hello)).await;
}

/// Writes a heartbeat from arbitrary JSON (`sendRawHeartbeat`), for an older agent's shape.
async fn send_raw_heartbeat(client: &mut Client, json: &str) {
    write(
        client,
        &Envelope {
            message_type: MessageType::Heartbeat,
            id: "heartbeat-raw".to_owned(),
            payload: Some(RawValue::from_string(json.to_owned()).expect("raw JSON")),
            ..Envelope::default()
        },
    )
    .await;
}

/// The agent's binding, the default when it has none.
async fn binding(db: &SqlitePool, agent_id: &str) -> AgentNodeBinding {
    agent_node_bindings::get_agent_node_binding(db, agent_id)
        .await
        .expect("get agent node binding")
        .unwrap_or_default()
}

/// Polls the agent's binding until `matches` holds (`waitForAgentNodeBinding`).
async fn wait_for_binding(
    db: &SqlitePool,
    agent_id: &str,
    matches: impl Fn(&AgentNodeBinding) -> bool,
    what: &str,
) {
    eventually(BINDING_WAIT, what, || async {
        matches(&binding(db, agent_id).await).then_some(())
    })
    .await;
}

fn is_swarm_node(binding: &AgentNodeBinding, node_id: &str) -> bool {
    binding.state == "swarm_node" && binding.node_id.as_deref() == Some(node_id)
}

fn is_unbound(binding: &AgentNodeBinding, state: &str) -> bool {
    binding.state == state && binding.node_id.is_none()
}

/// A manager hello claiming `node_id`.
fn claim(node_id: &str) -> HelloPayload {
    HelloPayload {
        swarm_role: "manager".to_owned(),
        docker_available: true,
        self_node_id: node_id.to_owned(),
        ..HelloPayload::default()
    }
}

/// Enrolls [`AGENT_B`] and dials both agents (`dialSecondTestAgent`).
async fn dial_second_agent(fixture: &Fixture) -> (Client, Client) {
    enroll(&fixture.db, AGENT_B, "hub-test-host-2").await;
    let first = fixture.dial(fixture.agent_id).await;
    let second = fixture.dial(AGENT_B).await;
    (first, second)
}

/// A hello claims an unbound node, and the node's `agent_id` then follows the binding.
/// Go: `TestBindAgentNode_ClaimsUnboundNodeOnHello`
#[tokio::test]
async fn bind_agent_node_claims_unbound_node_on_hello() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let hello = HelloPayload {
        hostname: "manager-1".to_owned(),
        os: "linux".to_owned(),
        arch: "amd64".to_owned(),
        engine_version: "27.0.0".to_owned(),
        ..claim("node-claim-1")
    };
    send_hello(&mut client, &hello).await;
    wait_for_binding(
        &fixture.db,
        fixture.agent_id,
        |binding| is_swarm_node(binding, "node-claim-1"),
        "agent to claim node-claim-1",
    )
    .await;

    // Once the node is reported, nodes.agent_id comes from the binding, not from whichever
    // agent upserted the node's facts.
    send_node_snapshot(&fixture, &mut client, "node-claim-1", "ready").await;
    wait_for_node(
        &fixture.db,
        "node-claim-1",
        |node| node.agent_id.as_deref() == Some(fixture.agent_id),
        "node-claim-1.agent_id to be set from the binding",
    )
    .await;
}

/// An unreachable engine reports unknown, whatever the role and node ID say.
/// Go: `TestBindAgentNode_DockerUnavailableReportsUnknown`
#[tokio::test]
async fn bind_agent_node_docker_unavailable_reports_unknown() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let hello = HelloPayload {
        hostname: "manager-1".to_owned(),
        docker_available: false,
        ..claim("node-unreachable")
    };
    send_hello(&mut client, &hello).await;
    wait_for_binding(
        &fixture.db,
        fixture.agent_id,
        |binding| is_unbound(binding, "unknown"),
        "agent to report unknown while Docker is unavailable",
    )
    .await;
}

/// A host outside any Swarm reports `non_swarm`.
/// Go: `TestBindAgentNode_NonSwarmHostReportsNonSwarm`
#[tokio::test]
async fn bind_agent_node_non_swarm_host_reports_non_swarm() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let hello = HelloPayload {
        hostname: "standalone-1".to_owned(),
        swarm_role: "none".to_owned(),
        docker_available: true,
        ..HelloPayload::default()
    };
    send_hello(&mut client, &hello).await;
    wait_for_binding(
        &fixture.db,
        fixture.agent_id,
        |binding| is_unbound(binding, "non_swarm"),
        "agent to report non_swarm",
    )
    .await;
}

/// A manager role without a node ID, as a pre-v0.6 agent sends, is unknown, not `non_swarm`.
/// Go: `TestBindAgentNode_PreV06AgentSwarmRoleReportsUnknownNotNonSwarm`
#[tokio::test]
async fn bind_agent_node_pre_v06_agent_swarm_role_reports_unknown_not_non_swarm() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let hello = HelloPayload {
        hostname: "manager-1".to_owned(),
        ..claim("")
    };
    send_hello(&mut client, &hello).await;
    wait_for_binding(
        &fixture.db,
        fixture.agent_id,
        |binding| is_unbound(binding, "unknown"),
        "agent to report unknown, not non_swarm, when SwarmRole/SelfNodeID disagree",
    )
    .await;
}

/// A competing claim is refused while the incumbent is online.
/// Go: `TestBindAgentNode_RefusesCompetingClaimWhileIncumbentOnline`
#[tokio::test]
async fn bind_agent_node_refuses_competing_claim_while_incumbent_online() {
    let fixture = setup(Options::default()).await;
    let (mut first, mut second) = dial_second_agent(&fixture).await;
    send_hello(&mut first, &claim("node-contested")).await;
    wait_for_binding(
        &fixture.db,
        fixture.agent_id,
        |binding| is_swarm_node(binding, "node-contested"),
        "agent A to claim node-contested",
    )
    .await;

    send_hello(&mut second, &claim("node-contested")).await;
    wait_for_binding(
        &fixture.db,
        AGENT_B,
        |binding| is_unbound(binding, "unknown"),
        "agent B's refused claim to report unknown",
    )
    .await;
    let owner = agent_node_bindings::get_node_binding_owner(&fixture.db, "node-contested")
        .await
        .expect("get node binding owner")
        .expect("an owner");
    assert_eq!(owner.agent_id, fixture.agent_id, "the refused claim won");
}

/// The same agent re-asserting its own node is not a competing claim.
/// Go: `TestBindAgentNode_SameAgentReclaimingItsOwnNodeIsNotRefused`
#[tokio::test]
async fn bind_agent_node_same_agent_reclaiming_its_own_node_is_not_refused() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send_hello(&mut client, &claim("node-self")).await;
    wait_for_binding(
        &fixture.db,
        fixture.agent_id,
        |binding| is_swarm_node(binding, "node-self"),
        "agent to claim node-self",
    )
    .await;

    send_raw_heartbeat(
        &mut client,
        r#"{"dockerAvailable":true,"report":{"version":1,"selfNodeId":"node-self"}}"#,
    )
    .await;
    wait_for_binding(
        &fixture.db,
        fixture.agent_id,
        |binding| is_swarm_node(binding, "node-self"),
        "agent's own re-claim of node-self to remain bound (not refused)",
    )
    .await;
}

/// An incumbent offline past the threshold hands its node to the claimant.
/// Go: `TestBindAgentNode_HandoffAfterIncumbentOffline30Minutes`
#[tokio::test]
async fn bind_agent_node_handoff_after_incumbent_offline_30_minutes() {
    let fixture = setup(Options::default()).await;
    let (mut first, mut second) = dial_second_agent(&fixture).await;
    send_hello(&mut first, &claim("node-handoff")).await;
    wait_for_binding(
        &fixture.db,
        fixture.agent_id,
        |binding| is_swarm_node(binding, "node-handoff"),
        "agent A to claim node-handoff",
    )
    .await;

    // Agent A continuously offline well past the threshold, measured from offline_since.
    let now = fixture.hub.clock().now();
    agents::update_agent_status(&fixture.db, fixture.agent_id, "offline", "", now)
        .await
        .expect("update agent A status");
    agents::set_agent_offline_since(
        &fixture.db,
        fixture.agent_id,
        now - SignedDuration::from_mins(45),
    )
    .await
    .expect("set agent A offline_since");

    send_hello(&mut second, &claim("node-handoff")).await;
    wait_for_binding(
        &fixture.db,
        AGENT_B,
        |binding| is_swarm_node(binding, "node-handoff"),
        "agent B to receive the handed-off node-handoff binding",
    )
    .await;
    wait_for_binding(
        &fixture.db,
        fixture.agent_id,
        |binding| is_unbound(binding, "unknown"),
        "agent A's binding to be released by the handoff",
    )
    .await;
    let owner = agent_node_bindings::get_node_binding_owner(&fixture.db, "node-handoff")
        .await
        .expect("get node binding owner")
        .expect("an owner");
    assert_eq!(owner.agent_id, AGENT_B);
}

/// A heartbeat without a report, as a pre-v0.6 agent sends, leaves the binding alone.
/// Go: `TestBindAgentNode_PreV06HeartbeatDoesNotOverwriteBinding`
#[tokio::test]
async fn bind_agent_node_pre_v06_heartbeat_does_not_overwrite_binding() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send_hello(&mut client, &claim("node-preserved")).await;
    wait_for_binding(
        &fixture.db,
        fixture.agent_id,
        |binding| is_swarm_node(binding, "node-preserved"),
        "agent to claim node-preserved",
    )
    .await;

    send_raw_heartbeat(&mut client, r#"{"dockerAvailable":true}"#).await;
    sync_session(&fixture.hub, &mut client).await;
    let after = binding(&fixture.db, fixture.agent_id).await;
    assert!(
        is_swarm_node(&after, "node-preserved"),
        "binding after a pre-v0.6 heartbeat = {after:?}"
    );
}

/// A transient unknown from the binding's own agent does not release it.
/// Go: `TestBindAgentNode_TransientDockerUnavailableHeartbeatPreservesBinding`
#[tokio::test]
async fn bind_agent_node_transient_docker_unavailable_heartbeat_preserves_binding() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send_hello(&mut client, &claim("node-transient")).await;
    wait_for_binding(
        &fixture.db,
        fixture.agent_id,
        |binding| is_swarm_node(binding, "node-transient"),
        "agent to claim node-transient",
    )
    .await;

    send_raw_heartbeat(
        &mut client,
        r#"{"dockerAvailable":false,"report":{"version":1}}"#,
    )
    .await;
    sync_session(&fixture.hub, &mut client).await;
    let after = binding(&fixture.db, fixture.agent_id).await;
    assert!(
        is_swarm_node(&after, "node-transient"),
        "binding after a transient Docker-unavailable heartbeat = {after:?}"
    );
}

/// A definitive `non_swarm` report releases the binding and the node's `agent_id`.
/// Go: `TestBindAgentNode_DefinitiveNonSwarmReleasesExistingBinding`
#[tokio::test]
async fn bind_agent_node_definitive_non_swarm_releases_existing_binding() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send_hello(&mut client, &claim("node-left-swarm")).await;
    wait_for_binding(
        &fixture.db,
        fixture.agent_id,
        |binding| is_swarm_node(binding, "node-left-swarm"),
        "agent to claim node-left-swarm",
    )
    .await;
    send_node_snapshot(&fixture, &mut client, "node-left-swarm", "ready").await;
    wait_for_node(
        &fixture.db,
        "node-left-swarm",
        |node| node.agent_id.as_deref() == Some(fixture.agent_id),
        "node-left-swarm.agent_id to be synced from the binding",
    )
    .await;

    let left = HelloPayload {
        swarm_role: "none".to_owned(),
        docker_available: true,
        ..HelloPayload::default()
    };
    send_hello(&mut client, &left).await;
    wait_for_binding(
        &fixture.db,
        fixture.agent_id,
        |binding| is_unbound(binding, "non_swarm"),
        "agent's definitive non_swarm report to release the binding",
    )
    .await;
    let node = read_node(&fixture.db, "node-left-swarm")
        .await
        .expect("node-left-swarm");
    assert_eq!(
        node.agent_id, None,
        "node-left-swarm.agent_id was not released"
    );
}

/// A node row's fields the membership tests read (M5's `GetNodeByID`, read at runtime here).
#[derive(Debug, sqlx::FromRow)]
struct NodeRow {
    agent_id: Option<String>,
    collected_at: String,
    removed_at: Option<String>,
}

async fn read_node(db: &SqlitePool, node_id: &str) -> Option<NodeRow> {
    sqlx::query_as("SELECT agent_id, collected_at, removed_at FROM nodes WHERE node_id = ?")
        .bind(node_id)
        .fetch_optional(db)
        .await
        .expect("get node")
}

/// Polls the node until `matches` holds (`waitForNodeField`).
async fn wait_for_node(
    db: &SqlitePool,
    node_id: &str,
    matches: impl Fn(&NodeRow) -> bool,
    what: &str,
) {
    eventually(BINDING_WAIT, what, || async {
        read_node(db, node_id)
            .await
            .filter(|node| matches(node))
            .map(|_| ())
    })
    .await;
}

/// The service's `collected_at` (M5's `GetServiceByID`), `None` when there is no such row.
async fn service_collected_at(db: &SqlitePool, service_id: &str) -> Option<String> {
    sqlx::query_scalar("SELECT collected_at FROM services WHERE service_id = ?")
        .bind(service_id)
        .fetch_optional(db)
        .await
        .expect("get service")
}

async fn wait_for_service_collected_at(db: &SqlitePool, service_id: &str, want: &str) {
    eventually(
        BINDING_WAIT,
        &format!("{service_id}.collected_at to become {want}"),
        || async {
            (service_collected_at(db, service_id).await.as_deref() == Some(want)).then_some(())
        },
    )
    .await;
}

async fn send_snapshot(client: &mut Client, id: &str, snapshot: &InventorySnapshotPayload) {
    write(
        client,
        &envelope(MessageType::InventorySnapshot, id, snapshot),
    )
    .await;
}

/// A node-only snapshot of one node (`sendNodeSnapshot`).
async fn send_node_snapshot(fixture: &Fixture, client: &mut Client, node_id: &str, status: &str) {
    let snapshot = InventorySnapshotPayload {
        kinds: Some(vec![InventoryKind::Node]),
        collected_at: stamp::rfc3339(fixture.hub.clock().now()),
        nodes: Some(vec![node_record(node_id, "node-status-host", status, "")]),
        ..InventorySnapshotPayload::default()
    };
    send_snapshot(client, &format!("snapshot-{status}"), &snapshot).await;
}

fn node_record(node_id: &str, hostname: &str, status: &str, collected_at: &str) -> NodeRecord {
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

fn service_record(service_id: &str, name: &str, collected_at: &str) -> ServiceRecord {
    ServiceRecord {
        service_id: service_id.to_owned(),
        name: name.to_owned(),
        mode: "replicated".to_owned(),
        image_ref: "nginx:1.27".to_owned(),
        collected_at: collected_at.to_owned(),
        ..ServiceRecord::default()
    }
}

/// A leader-trusted single-service snapshot with an explicit generation
/// (`sendGenerationedServiceSnapshot`).
async fn send_generationed_service_snapshot(
    client: &mut Client,
    service_id: &str,
    collected_at: &str,
    generation: i64,
) {
    let snapshot = InventorySnapshotPayload {
        kinds: Some(vec![InventoryKind::Service]),
        collected_at: collected_at.to_owned(),
        generation,
        is_leader: true,
        services: Some(vec![service_record(
            service_id,
            "svc-gen-name",
            collected_at,
        )]),
        ..InventorySnapshotPayload::default()
    };
    send_snapshot(client, &format!("gen-snapshot-{collected_at}"), &snapshot).await;
}

/// A leader-confirmable snapshot of `node_ids` and one anchor service
/// (`sendNodesAndServiceSnapshot`).
async fn send_nodes_and_service_snapshot(
    client: &mut Client,
    collected_at: &str,
    node_ids: &[&str],
) {
    let nodes = node_ids
        .iter()
        .map(|node_id| node_record(node_id, &format!("{node_id}-host"), "ready", collected_at))
        .collect();
    let snapshot = InventorySnapshotPayload {
        kinds: Some(vec![InventoryKind::Node, InventoryKind::Service]),
        collected_at: collected_at.to_owned(),
        is_leader: true,
        nodes: Some(nodes),
        services: Some(vec![service_record(
            "svc-membership-anchor",
            "svc-membership-anchor-name",
            collected_at,
        )]),
        ..InventorySnapshotPayload::default()
    };
    send_snapshot(client, &format!("nodes-service-{collected_at}"), &snapshot).await;
}

/// A same-session snapshot whose generation does not increase is dropped whole.
/// Go: `TestHandleInventorySnapshot_RejectsNonIncreasingGeneration`
#[tokio::test]
async fn handle_inventory_snapshot_rejects_non_increasing_generation() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send_generationed_service_snapshot(&mut client, "svc-gen", "2020-01-01T00:00:02Z", 2).await;
    wait_for_service_collected_at(&fixture.db, "svc-gen", "2020-01-01T00:00:02Z").await;

    send_generationed_service_snapshot(&mut client, "svc-gen", "2020-01-01T00:00:01Z", 1).await;
    sync_session(&fixture.hub, &mut client).await;
    assert_eq!(
        service_collected_at(&fixture.db, "svc-gen")
            .await
            .as_deref(),
        Some("2020-01-01T00:00:02Z")
    );

    send_generationed_service_snapshot(&mut client, "svc-gen", "2020-01-01T00:00:03Z", 3).await;
    wait_for_service_collected_at(&fixture.db, "svc-gen", "2020-01-01T00:00:03Z").await;
}

/// Generation 0 is no longer exempt once the session has sent a positive one.
/// Go: `TestHandleInventorySnapshot_RejectsZeroGenerationAfterPositiveEstablished`
#[tokio::test]
async fn handle_inventory_snapshot_rejects_zero_generation_after_positive_established() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send_generationed_service_snapshot(&mut client, "svc-gen-zero", "2020-01-02T00:00:02Z", 2)
        .await;
    wait_for_service_collected_at(&fixture.db, "svc-gen-zero", "2020-01-02T00:00:02Z").await;

    send_generationed_service_snapshot(&mut client, "svc-gen-zero", "2020-01-02T00:00:00Z", 0)
        .await;
    sync_session(&fixture.hub, &mut client).await;
    assert_eq!(
        service_collected_at(&fixture.db, "svc-gen-zero")
            .await
            .as_deref(),
        Some("2020-01-02T00:00:02Z")
    );
}

/// A negative generation is refused even as a session's first message.
/// Go: `TestHandleInventorySnapshot_RejectsNegativeGeneration`
#[tokio::test]
async fn handle_inventory_snapshot_rejects_negative_generation() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send_generationed_service_snapshot(&mut client, "svc-gen-neg", "2020-01-03T00:00:00Z", -1)
        .await;
    sync_session(&fixture.hub, &mut client).await;
    assert_eq!(service_collected_at(&fixture.db, "svc-gen-neg").await, None);
}

/// A node absent from the confirmed leader's list is marked removed, and rejoining clears it.
/// Go: `TestNodeMembership_LeaderConfirmedRemovalAndRejoin`
#[tokio::test]
async fn node_membership_leader_confirmed_removal_and_rejoin() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let both = ["node-stays", "node-leaves"];
    send_nodes_and_service_snapshot(&mut client, "2020-01-01T00:00:00Z", &both).await;
    wait_for_node(
        &fixture.db,
        "node-leaves",
        |node| node.collected_at == "2020-01-01T00:00:00Z",
        "first snapshot to land",
    )
    .await;
    // The second report from the same session confirms the leader.
    send_nodes_and_service_snapshot(&mut client, "2020-01-01T00:00:01Z", &both).await;
    wait_for_node(
        &fixture.db,
        "node-leaves",
        |node| node.collected_at == "2020-01-01T00:00:01Z",
        "confirming snapshot to land",
    )
    .await;

    send_nodes_and_service_snapshot(&mut client, "2020-01-01T00:00:02Z", &["node-stays"]).await;
    wait_for_node(
        &fixture.db,
        "node-leaves",
        |node| node.removed_at.is_some(),
        "node-leaves to be marked removed",
    )
    .await;
    let stays = read_node(&fixture.db, "node-stays")
        .await
        .expect("node-stays");
    assert_eq!(stays.removed_at, None);

    send_nodes_and_service_snapshot(&mut client, "2020-01-01T00:00:03Z", &both).await;
    wait_for_node(
        &fixture.db,
        "node-leaves",
        |node| node.removed_at.is_none(),
        "node-leaves to rejoin and clear removed_at",
    )
    .await;
}

/// A worker's node-only snapshot never prunes.
/// Go: `TestNodeMembership_WorkerOnlySnapshotNeverPrunes`
#[tokio::test]
async fn node_membership_worker_only_snapshot_never_prunes() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let visible = ["node-worker-visible"];
    send_nodes_and_service_snapshot(&mut client, "2020-01-01T00:00:00Z", &visible).await;
    wait_for_node(
        &fixture.db,
        "node-worker-visible",
        |node| node.collected_at == "2020-01-01T00:00:00Z",
        "first snapshot to land",
    )
    .await;
    send_nodes_and_service_snapshot(&mut client, "2020-01-01T00:00:01Z", &visible).await;
    wait_for_node(
        &fixture.db,
        "node-worker-visible",
        |node| node.collected_at == "2020-01-01T00:00:01Z",
        "confirming snapshot to land",
    )
    .await;

    let worker = InventorySnapshotPayload {
        kinds: Some(vec![InventoryKind::Node]),
        collected_at: "2020-01-01T00:00:02Z".to_owned(),
        nodes: Some(Vec::new()),
        ..InventorySnapshotPayload::default()
    };
    send_snapshot(&mut client, "worker-snapshot", &worker).await;
    sync_session(&fixture.hub, &mut client).await;
    let node = read_node(&fixture.db, "node-worker-visible")
        .await
        .expect("node-worker-visible");
    assert_eq!(
        node.removed_at, None,
        "a worker-only snapshot marked a node removed"
    );
}

/// A task keeps the node ID of a persisted node its own snapshot does not list.
/// Go: `TestTaskIngestion_KeepsNodeIDForDepartedButPersistedNode`
#[tokio::test]
async fn task_ingestion_keeps_node_id_for_departed_but_persisted_node() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send_node_snapshot(&fixture, &mut client, "node-task-owner", "ready").await;
    wait_for_node(
        &fixture.db,
        "node-task-owner",
        |_| true,
        "node-task-owner to be persisted",
    )
    .await;

    let collected_at = stamp::rfc3339(fixture.hub.clock().now());
    let snapshot = InventorySnapshotPayload {
        kinds: Some(vec![
            InventoryKind::Task,
            InventoryKind::Service,
            InventoryKind::Node,
        ]),
        collected_at: collected_at.clone(),
        is_leader: true,
        services: Some(vec![service_record(
            "svc-task-owner",
            "svc-task-owner-name",
            "",
        )]),
        tasks: Some(vec![TaskRecord {
            task_id: "task-departed-node".to_owned(),
            service_id: "svc-task-owner".to_owned(),
            node_id: "node-task-owner".to_owned(),
            current_state: "running".to_owned(),
            desired_state: "running".to_owned(),
            image_ref: "nginx:1.27".to_owned(),
            collected_at,
            ..TaskRecord::default()
        }]),
        nodes: Some(Vec::new()),
        ..InventorySnapshotPayload::default()
    };
    send_snapshot(&mut client, "task-snapshot", &snapshot).await;

    let node_id: Option<String> =
        eventually(BINDING_WAIT, "task-departed-node to land", || async {
            sqlx::query_scalar("SELECT node_id FROM tasks WHERE task_id = ?")
                .bind("task-departed-node")
                .fetch_optional(&fixture.db)
                .await
                .expect("get task")
        })
        .await;
    assert_eq!(node_id.as_deref(), Some("node-task-owner"));
}
