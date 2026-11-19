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

//! Ported from `internal/transport/hub/completeness_test.go`.

use std::collections::BTreeMap;

use runhold_protocol::wire::{InventoryKind, MessageType};
use serde_json::value::RawValue;

use crate::db::repo::inventory_coverage;
use crate::hub::inventory::test_support::{
    eventually, get_node, get_service, is_current_member, send_node_snapshot,
    send_nodes_and_service_snapshot, service, snapshot, wait_for_node, wait_for_service,
    write_snapshot,
};
use crate::hub::testing::{Client, Options, setup, sync_session, wait_session_gone, write};
use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::Envelope;

/// A leader-claiming service snapshot with an explicit service completeness
/// (`sendCompletenessServiceSnapshot`).
async fn send_completeness_service_snapshot(
    client: &mut Client,
    collected_at: &str,
    complete: bool,
    service_ids: &[&str],
) {
    let mut payload = snapshot(&[InventoryKind::Service], collected_at, true);
    payload.completeness = BTreeMap::from([(InventoryKind::Service, complete)]);
    payload.services = Some(
        service_ids
            .iter()
            .map(|id| {
                let mut record = service(id, &format!("{id}-name"), collected_at);
                record.image_ref = "nginx:1.27".to_owned();
                record
            })
            .collect(),
    );
    write_snapshot(client, &payload, &format!("compl-svc-{collected_at}")).await;
}

/// Go: `TestCompleteness_FalseSuppressesServicePruneButStillUpserts`
#[tokio::test]
async fn completeness_false_suppresses_service_prune_but_still_upserts() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let both = ["svc-comp-a", "svc-comp-b"];
    send_completeness_service_snapshot(&mut client, "2020-02-01T00:00:00Z", true, &both).await;
    wait_for_service(&fixture.db, "svc-comp-a", "first snapshot", |svc| {
        svc.collected_at == "2020-02-01T00:00:00Z"
    })
    .await;
    send_completeness_service_snapshot(&mut client, "2020-02-01T00:00:01Z", true, &both).await;
    wait_for_service(&fixture.db, "svc-comp-a", "confirming snapshot", |svc| {
        svc.collected_at == "2020-02-01T00:00:01Z"
    })
    .await;

    // Omits svc-comp-b but marks the kind incomplete: b survives, a is still upserted.
    send_completeness_service_snapshot(&mut client, "2020-02-01T00:00:02Z", false, &["svc-comp-a"])
        .await;
    wait_for_service(
        &fixture.db,
        "svc-comp-a",
        "the incomplete snapshot's upsert",
        |svc| svc.collected_at == "2020-02-01T00:00:02Z",
    )
    .await;
    sync_session(&fixture.hub, &mut client).await;
    assert!(
        get_service(&fixture.db, "svc-comp-b").await.is_some(),
        "svc-comp-b must survive an incomplete snapshot"
    );

    // Complete again, still omitting it: now it goes.
    send_completeness_service_snapshot(&mut client, "2020-02-01T00:00:03Z", true, &["svc-comp-a"])
        .await;
    eventually("svc-comp-b to be pruned by a complete snapshot", || async {
        get_service(&fixture.db, "svc-comp-b").await.is_none()
    })
    .await;
}

/// Go: `TestCompleteness_FalseSuppressesNodeMembershipRemoval`
#[tokio::test]
async fn completeness_false_suppresses_node_membership_removal() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let both = ["node-comp-stays", "node-comp-leaves"];
    send_nodes_and_service_snapshot(&mut client, "2020-02-02T00:00:00Z", &both, None).await;
    wait_for_node(&fixture.db, "node-comp-leaves", "first snapshot", |node| {
        node.collected_at == "2020-02-02T00:00:00Z"
    })
    .await;
    send_nodes_and_service_snapshot(&mut client, "2020-02-02T00:00:01Z", &both, None).await;
    wait_for_node(
        &fixture.db,
        "node-comp-leaves",
        "confirming snapshot",
        |node| node.collected_at == "2020-02-02T00:00:01Z",
    )
    .await;

    send_nodes_and_service_snapshot(
        &mut client,
        "2020-02-02T00:00:02Z",
        &["node-comp-stays"],
        Some(BTreeMap::from([
            (InventoryKind::Node, false),
            (InventoryKind::Service, true),
        ])),
    )
    .await;
    sync_session(&fixture.hub, &mut client).await;
    let node = get_node(&fixture.db, "node-comp-leaves").await.unwrap();
    assert!(
        node.removed_at.is_none(),
        "an incomplete node snapshot must not mark an omitted node removed"
    );
}

/// Go: `TestCompleteness_MissingEntryInPresentMapIsIncomplete`
#[tokio::test]
async fn completeness_missing_entry_in_present_map_is_incomplete() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let both = ["node-miss-stays", "node-miss-leaves"];
    send_nodes_and_service_snapshot(&mut client, "2020-04-04T00:00:00Z", &both, None).await;
    wait_for_node(&fixture.db, "node-miss-leaves", "first snapshot", |node| {
        node.collected_at == "2020-04-04T00:00:00Z"
    })
    .await;
    send_nodes_and_service_snapshot(&mut client, "2020-04-04T00:00:01Z", &both, None).await;
    wait_for_node(
        &fixture.db,
        "node-miss-leaves",
        "confirming snapshot",
        |node| node.collected_at == "2020-04-04T00:00:01Z",
    )
    .await;

    // A present map with no node entry at all.
    send_nodes_and_service_snapshot(
        &mut client,
        "2020-04-04T00:00:02Z",
        &["node-miss-stays"],
        Some(BTreeMap::from([(InventoryKind::Service, true)])),
    )
    .await;
    wait_for_node(&fixture.db, "node-miss-stays", "third snapshot", |node| {
        node.collected_at == "2020-04-04T00:00:02Z"
    })
    .await;
    // The coverage is written after the upserts.
    sync_session(&fixture.hub, &mut client).await;

    let node = get_node(&fixture.db, "node-miss-leaves").await.unwrap();
    assert!(
        node.removed_at.is_none(),
        "a missing completeness entry in a present map must not authorize membership removal"
    );
    let coverage = inventory_coverage::list_inventory_coverage(&fixture.db)
        .await
        .unwrap();
    let node_rows: Vec<_> = coverage.iter().filter(|row| row.kind == "node").collect();
    assert!(
        !node_rows.is_empty(),
        "expected an inventory_coverage row for the node kind"
    );
    assert!(
        node_rows.iter().all(|row| !row.complete),
        "coverage must record the same incompleteness the prune gate acted on"
    );
}

/// The volume coverage a snapshot with `completeness` as its raw completeness field records,
/// `None` when the snapshot was refused.
async fn volume_coverage(completeness: &str) -> Option<bool> {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let raw = RawValue::from_string(format!(
        r#"{{"collectedAt":"2020-04-05T00:00:00Z","kinds":["volume"],"completeness":{completeness},"volumes":[]}}"#
    ))
    .unwrap();
    write(
        &mut client,
        &Envelope {
            message_type: MessageType::InventorySnapshot,
            id: "raw-completeness".to_owned(),
            ts: GoTime::default(),
            payload: Some(raw),
        },
    )
    .await;
    sync_session(&fixture.hub, &mut client).await;
    inventory_coverage::list_inventory_coverage(&fixture.db)
        .await
        .unwrap()
        .into_iter()
        .find(|row| row.kind == "volume")
        .map(|row| row.complete)
}

/// An empty completeness map is a map the agent sent, so every declared kind is incomplete, as
/// Go's non-nil empty map reads (no Go test: the decoded map alone cannot tell `{}` from none).
#[tokio::test]
async fn completeness_empty_present_map_is_incomplete() {
    assert_eq!(volume_coverage("{}").await, Some(false));
}

/// A `null` completeness, Go's nil map (every declared kind complete), is refused whole by the
/// wire decoder, where Go applied the snapshot: a known difference, fail-closed, and never sent
/// by a Go agent, whose field is `omitempty` (no Go test).
#[tokio::test]
async fn completeness_null_map_is_refused_by_the_wire_decoder() {
    assert_eq!(volume_coverage("null").await, None);
}

/// Go: `TestNodeMembership_NonLeaderUpsertDoesNotConfirmMembership`
#[tokio::test]
async fn node_membership_non_leader_upsert_does_not_confirm_membership() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    send_node_snapshot(&fixture, &mut client, "node-unconfirmed", "ready").await;
    let node = wait_for_node(
        &fixture.db,
        "node-unconfirmed",
        "non-leader node upsert",
        |_| true,
    )
    .await;
    assert!(
        node.membership_confirmed_at.is_none(),
        "a non-leader snapshot must not stamp membership_confirmed_at"
    );
    assert!(
        !is_current_member(&node),
        "a node no confirmed leader has vouched for must not be a current member"
    );
    assert!(
        node.removed_at.is_none(),
        "an unconfirmed node must not be marked departed either"
    );

    let one = ["node-unconfirmed"];
    send_nodes_and_service_snapshot(&mut client, "2020-05-05T00:00:00Z", &one, None).await;
    send_nodes_and_service_snapshot(&mut client, "2020-05-05T00:00:01Z", &one, None).await;
    wait_for_node(
        &fixture.db,
        "node-unconfirmed",
        "the confirmed leader snapshot to promote the node",
        is_current_member,
    )
    .await;
}

/// Go: `TestCoverageAccessors_SessionAndClusterAuthority`
#[tokio::test]
async fn coverage_accessors_session_and_cluster_authority() {
    let fixture = setup(Options::default()).await;
    let hub = &fixture.hub;
    let agent_id = fixture.agent_id;
    assert_eq!(hub.current_session_id(agent_id), None);
    assert_eq!(hub.cluster_authority_agent_id(), None);

    let mut client = fixture.dial(agent_id).await;
    assert!(
        hub.current_session_id(agent_id)
            .is_some_and(|id| !id.is_empty())
    );

    // One leader claim is not yet confirmed.
    send_nodes_and_service_snapshot(&mut client, "2020-06-06T00:00:00Z", &["node-auth"], None)
        .await;
    wait_for_node(&fixture.db, "node-auth", "first leader snapshot", |node| {
        node.collected_at == "2020-06-06T00:00:00Z"
    })
    .await;
    assert_eq!(
        hub.cluster_authority_agent_id(),
        None,
        "a single unconfirmed leader claim must not yet grant cluster authority"
    );

    send_nodes_and_service_snapshot(&mut client, "2020-06-06T00:00:01Z", &["node-auth"], None)
        .await;
    wait_for_node(
        &fixture.db,
        "node-auth",
        "confirming leader snapshot",
        is_current_member,
    )
    .await;
    assert_eq!(hub.cluster_authority_agent_id().as_deref(), Some(agent_id));

    drop(client);
    wait_session_gone(hub, agent_id).await;
    assert_eq!(
        hub.cluster_authority_agent_id(),
        None,
        "cluster authority must not survive its holder's disconnect"
    );
}

/// Go: `TestClusterLeaderClaimAgentID_TracksTheUnconfirmedClaim`
#[tokio::test]
async fn cluster_leader_claim_agent_id_tracks_the_unconfirmed_claim() {
    let fixture = setup(Options::default()).await;
    let hub = &fixture.hub;
    let agent_id = fixture.agent_id;
    assert_eq!(hub.cluster_leader_claim_agent_id(), None);

    let mut client = fixture.dial(agent_id).await;
    send_nodes_and_service_snapshot(&mut client, "2020-07-07T00:00:00Z", &["node-claim"], None)
        .await;
    sync_session(hub, &mut client).await;
    assert_eq!(
        hub.cluster_leader_claim_agent_id().as_deref(),
        Some(agent_id)
    );
    assert_eq!(hub.cluster_authority_agent_id(), None);

    // A non-leader snapshot withdraws the claim.
    let mut non_leader = snapshot(&[InventoryKind::Service], "2020-07-07T00:00:01Z", false);
    non_leader.services = Some(Vec::new());
    write_snapshot(&mut client, &non_leader, "claim-non-leader").await;
    sync_session(hub, &mut client).await;
    assert_eq!(hub.cluster_leader_claim_agent_id(), None);

    // Claim again, then disconnect: the claim does not outlive its connection.
    send_nodes_and_service_snapshot(&mut client, "2020-07-07T00:00:02Z", &["node-claim"], None)
        .await;
    sync_session(hub, &mut client).await;
    assert!(hub.cluster_leader_claim_agent_id().is_some());
    drop(client);
    eventually("the leader claim to end with its connection", || async {
        hub.cluster_leader_claim_agent_id().is_none()
    })
    .await;
}

/// Go: `TestHandleInventorySnapshot_RejectsUnknownInventoryKind`
#[tokio::test]
async fn handle_inventory_snapshot_rejects_unknown_inventory_kind() {
    let fixture = setup(Options::default()).await;
    let mut client = fixture.dial(fixture.agent_id).await;
    let raw = RawValue::from_string(
        r#"{"collectedAt":"2020-02-03T00:00:00Z","kinds":["bogus-kind-xyz"]}"#.to_owned(),
    )
    .unwrap();
    write(
        &mut client,
        &Envelope {
            message_type: MessageType::InventorySnapshot,
            id: "bogus-kind".to_owned(),
            ts: GoTime::default(),
            payload: Some(raw),
        },
    )
    .await;
    // The session stays usable: the next good snapshot lands.
    send_node_snapshot(&fixture, &mut client, "node-after-bogus-kind", "ready").await;
    eventually("the snapshot after the rejected one to land", || async {
        get_node(&fixture.db, "node-after-bogus-kind")
            .await
            .is_some()
    })
    .await;
    let coverage = inventory_coverage::list_inventory_coverage(&fixture.db)
        .await
        .unwrap();
    assert!(
        coverage.iter().all(|row| row.kind != "bogus-kind-xyz"),
        "a rejected unknown kind must never be persisted as coverage: {coverage:?}"
    );
}
