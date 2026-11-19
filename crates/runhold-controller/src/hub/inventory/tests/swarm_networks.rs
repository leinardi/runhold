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

//! Ported from `internal/transport/hub/swarm_networks_test.go`: two connected agents over one
//! hub, with the overlay seeded as last reported by one of them.

use std::time::Duration;

use runhold_protocol::wire::{
    DeltaItem, HelloPayload, InventoryDeltaPayload, InventoryKind, InventorySnapshotPayload,
    MessageType, NetworkRecord, PROTOCOL_VERSION_NETWORK_LEADER_CLAIM,
};
use sqlx::SqlitePool;

use crate::db::repo::networks::{self, UpsertNetwork};
use crate::hub::inventory::test_support::{
    AGENT_B, dial_second_agent, row_exists, snapshot, tombstoned, write_snapshot,
};
use crate::hub::testing::{
    Client, Fixture, Options, closed_within, envelope, probe_id, setup, sync_session, write,
};

/// The swarm-scoped network every case seeds and watches (`overlayID`).
const OVERLAY_ID: &str = "net-overlay";

/// `swarmNetworkFixture`.
struct NetworkFixture {
    fixture: Fixture,
    client_a: Client,
    client_b: Client,
}

/// Seeds a network row as last reported by `agent_id` (`seedNetworkRow`).
async fn seed_network_row(db: &SqlitePool, network_id: &str, agent_id: &str, scope: &str) {
    networks::upsert_network(
        db,
        &UpsertNetwork {
            network_id: network_id.to_owned(),
            agent_id: Some(agent_id.to_owned()),
            name: network_id.to_owned(),
            driver: "overlay".to_owned(),
            scope: scope.to_owned(),
            collected_at: "2026-01-01T00:00:00Z".to_owned(),
            ..UpsertNetwork::default()
        },
    )
    .await
    .expect("seed network");
}

/// A network-only list, the overlay in it or not (`networkList`).
fn network_list(
    collected_at: &str,
    is_leader: bool,
    with_overlay: bool,
) -> InventorySnapshotPayload {
    let network = |id: &str, name: &str| NetworkRecord {
        network_id: id.to_owned(),
        name: name.to_owned(),
        driver: "overlay".to_owned(),
        scope: "swarm".to_owned(),
        collected_at: collected_at.to_owned(),
        ..NetworkRecord::default()
    };
    let mut networks = vec![network("net-ingress", "ingress")];
    if with_overlay {
        networks.push(network(OVERLAY_ID, OVERLAY_ID));
    }
    let mut payload = snapshot(&[InventoryKind::Network], collected_at, is_leader);
    payload.networks = Some(networks);
    payload
}

/// A manager's or a worker's full snapshot, listing no overlay (`fullSnapshot`).
fn full_snapshot(
    collected_at: &str,
    is_leader: bool,
    with_manager_kinds: bool,
) -> InventorySnapshotPayload {
    let mut payload = network_list(collected_at, is_leader, false);
    let mut kinds = vec![
        InventoryKind::Container,
        InventoryKind::Network,
        InventoryKind::Volume,
    ];
    payload.containers = Some(Vec::new());
    payload.volumes = Some(Vec::new());
    if with_manager_kinds {
        kinds.extend([
            InventoryKind::Service,
            InventoryKind::Config,
            InventoryKind::Secret,
        ]);
        payload.services = Some(Vec::new());
        payload.configs = Some(Vec::new());
        payload.secrets = Some(Vec::new());
    }
    payload.kinds = Some(kinds);
    payload
}

impl NetworkFixture {
    /// Both agents said hello at `protocol_version`, the overlay owned by B or A
    /// (`newSwarmNetworkFixtureAt`).
    async fn new_at(overlay_owner_is_b: bool, protocol_version: i64) -> Self {
        let fixture = setup(Options::default()).await;
        let (mut client_a, mut client_b) = dial_second_agent(&fixture).await;
        for client in [&mut client_a, &mut client_b] {
            let hello = HelloPayload {
                protocol_version,
                docker_available: true,
                ..HelloPayload::default()
            };
            write(client, &envelope(MessageType::Hello, "hello-test", &hello)).await;
            sync_session(&fixture.hub, client).await;
        }
        let owner = if overlay_owner_is_b {
            AGENT_B
        } else {
            fixture.agent_id
        };
        seed_network_row(&fixture.db, OVERLAY_ID, owner, "swarm").await;
        Self {
            fixture,
            client_a,
            client_b,
        }
    }

    /// `newSwarmNetworkFixture`.
    async fn new(overlay_owner_is_b: bool) -> Self {
        Self::new_at(overlay_owner_is_b, PROTOCOL_VERSION_NETWORK_LEADER_CLAIM).await
    }

    fn client(&mut self, from_b: bool) -> &mut Client {
        if from_b {
            &mut self.client_b
        } else {
            &mut self.client_a
        }
    }

    /// Writes `payload` from A or B and waits until it was handled (`send`).
    async fn send(&mut self, from_b: bool, payload: &InventorySnapshotPayload) {
        let hub = self.fixture.hub.clone();
        let client = self.client(from_b);
        write_snapshot(client, payload, &probe_id("network-snapshot-")).await;
        sync_session(&hub, client).await;
    }

    /// A network removal delta from A or B (`sendDelta`).
    async fn send_delta(&mut self, from_b: bool, network_id: &str) {
        let hub = self.fixture.hub.clone();
        let client = self.client(from_b);
        let delta = InventoryDeltaPayload {
            remove: Some(vec![DeltaItem {
                kind: InventoryKind::Network,
                id: network_id.to_owned(),
            }]),
            ..InventoryDeltaPayload::default()
        };
        write(
            client,
            &envelope(
                MessageType::InventoryDelta,
                &probe_id("network-delta-"),
                &delta,
            ),
        )
        .await;
        sync_session(&hub, client).await;
    }

    /// Makes A the confirmed holder with two claims that list the overlay (`confirmA`).
    async fn confirm_a(&mut self) {
        self.send(false, &network_list("2026-01-01T00:01:00Z", true, true))
            .await;
        self.send(false, &network_list("2026-01-01T00:01:01Z", true, true))
            .await;
        self.require_authority(Some(self.fixture.agent_id));
        self.require_overlay(true, false).await;
    }

    /// The overlay row and its tombstone (`requireOverlay`).
    async fn require_overlay(&self, present: bool, tombstone: bool) {
        require_network_state(&self.fixture.db, OVERLAY_ID, present, tombstone).await;
    }

    /// Who holds confirmed authority (`requireAuthority`).
    fn require_authority(&self, want: Option<&str>) {
        assert_eq!(
            self.fixture.hub.cluster_authority_agent_id().as_deref(),
            want,
            "confirmed authority"
        );
    }

    /// Who holds the leader claim (`requireClaim`).
    fn require_claim(&self, want: Option<&str>) {
        assert_eq!(
            self.fixture.hub.cluster_leader_claim_agent_id().as_deref(),
            want,
            "leader claim"
        );
    }
}

/// `requireNetworkState`.
async fn require_network_state(db: &SqlitePool, network_id: &str, present: bool, tombstone: bool) {
    assert_eq!(
        row_exists(db, "networks", "network_id", network_id).await,
        present,
        "network {network_id} present"
    );
    assert_eq!(
        tombstoned(db, "network", network_id).await,
        tombstone,
        "network {network_id} tombstoned"
    );
}

/// Go: `TestSwarmNetwork_WorkerCannotRemoveTheOverlay`
#[tokio::test]
async fn swarm_network_worker_cannot_remove_the_overlay() {
    let mut fix = NetworkFixture::new(true).await;
    fix.send_delta(true, OVERLAY_ID).await;
    fix.require_overlay(true, false).await;
    fix.send(true, &network_list("2026-01-01T00:01:00Z", false, false))
        .await;
    fix.require_overlay(true, false).await;
}

/// Go: `TestSwarmNetwork_ConfirmedLeaderPrunesAndTombstones`
#[tokio::test]
async fn swarm_network_confirmed_leader_prunes_and_tombstones() {
    let mut fix = NetworkFixture::new(true).await;
    fix.confirm_a().await;
    fix.send(false, &network_list("2026-01-01T00:02:00Z", true, false))
        .await;
    fix.require_overlay(false, true).await;
    // A worker list collected before the prune, delivered after it, does not bring it back.
    fix.send(true, &network_list("2026-01-01T00:01:30Z", false, true))
        .await;
    fix.require_overlay(false, true).await;
}

/// Go: `TestSwarmNetwork_NewSessionsFirstClaimDoesNotPrune`
#[tokio::test]
async fn swarm_network_new_sessions_first_claim_does_not_prune() {
    let mut fix = NetworkFixture::new(false).await;
    fix.send(false, &network_list("2026-01-01T00:01:00Z", true, false))
        .await;
    fix.require_overlay(true, false).await;
    fix.require_authority(None);
    fix.require_claim(Some(fix.fixture.agent_id));
    fix.send(false, &network_list("2026-01-01T00:01:01Z", true, false))
        .await;
    fix.require_overlay(false, true).await;
    fix.require_authority(Some(fix.fixture.agent_id));
}

/// Go: `TestSwarmNetwork_HolderDemotedByNetworkList`
#[tokio::test]
async fn swarm_network_holder_demoted_by_network_list() {
    let mut fix = NetworkFixture::new(false).await;
    fix.confirm_a().await;
    fix.send(false, &network_list("2026-01-01T00:02:00Z", false, false))
        .await;
    fix.require_overlay(true, false).await;
    fix.require_claim(None);
    fix.require_authority(None);
}

/// Go: `TestSwarmNetwork_DemotedHolderRebuildsItsStreak`
#[tokio::test]
async fn swarm_network_demoted_holder_rebuilds_its_streak() {
    let mut fix = NetworkFixture::new(false).await;
    fix.confirm_a().await;
    fix.send(false, &network_list("2026-01-01T00:02:00Z", false, false))
        .await;
    fix.send(false, &network_list("2026-01-01T00:02:01Z", true, false))
        .await;
    fix.require_overlay(true, false).await;
    fix.require_authority(None);
    fix.send(false, &network_list("2026-01-01T00:02:02Z", true, false))
        .await;
    fix.require_overlay(false, true).await;
    fix.require_authority(Some(fix.fixture.agent_id));
}

/// Go: `TestSwarmNetwork_CompetingNetworkClaimDisplacesTheHolder`
#[tokio::test]
async fn swarm_network_competing_network_claim_displaces_the_holder() {
    let mut fix = NetworkFixture::new(false).await;
    fix.confirm_a().await;
    fix.send(true, &network_list("2026-01-01T00:02:00Z", true, false))
        .await;
    fix.require_overlay(true, false).await;
    fix.require_claim(Some(AGENT_B));
    fix.require_authority(None);
    assert!(
        closed_within(&mut fix.client_a, Duration::from_secs(2)).await,
        "the displaced holder's connection was never force-closed"
    );
}

/// Go: `TestSwarmNetwork_FullSnapshotDecidesOnce`
#[tokio::test]
async fn swarm_network_full_snapshot_decides_once() {
    let mut fix = NetworkFixture::new(false).await;
    fix.send(false, &full_snapshot("2026-01-01T00:01:00Z", true, true))
        .await;
    fix.require_overlay(true, false).await;
    fix.require_authority(None);
    fix.send(false, &full_snapshot("2026-01-01T00:01:01Z", true, true))
        .await;
    fix.require_overlay(false, true).await;
    fix.require_authority(Some(fix.fixture.agent_id));
}

/// Go: `TestSwarmNetwork_WorkerFullSnapshotLeavesAuthorityAlone`
#[tokio::test]
async fn swarm_network_worker_full_snapshot_leaves_authority_alone() {
    let mut fix = NetworkFixture::new(false).await;
    fix.confirm_a().await;
    fix.send(true, &full_snapshot("2026-01-01T00:02:00Z", false, false))
        .await;
    fix.require_overlay(true, false).await;
    fix.require_authority(Some(fix.fixture.agent_id));
    fix.send(false, &network_list("2026-01-01T00:02:01Z", true, false))
        .await;
    fix.require_overlay(false, true).await;
}

/// Go: `TestSwarmNetwork_LocalNetworkDeltas`
#[tokio::test]
async fn swarm_network_local_network_deltas() {
    let mut fix = NetworkFixture::new(false).await;
    seed_network_row(
        &fix.fixture.db,
        "net-bridge-a",
        fix.fixture.agent_id,
        "local",
    )
    .await;
    fix.send_delta(true, "net-bridge-a").await;
    require_network_state(&fix.fixture.db, "net-bridge-a", true, false).await;
    fix.send_delta(false, "net-bridge-a").await;
    require_network_state(&fix.fixture.db, "net-bridge-a", false, false).await;
}

/// Go: `TestSwarmNetwork_NullNetworkListIsRejected`
#[tokio::test]
async fn swarm_network_null_network_list_is_rejected() {
    let mut fix = NetworkFixture::new(false).await;
    fix.confirm_a().await;
    let mut payload = network_list("2026-01-01T00:02:00Z", true, false);
    payload.networks = None;
    fix.send(false, &payload).await;
    fix.require_overlay(true, false).await;
    fix.require_authority(Some(fix.fixture.agent_id));
}

/// Go: `TestSwarmNetwork_OlderAgentNetworkListsDoNotDecide`
#[tokio::test]
async fn swarm_network_older_agent_network_lists_do_not_decide() {
    let mut fix = NetworkFixture::new_at(false, PROTOCOL_VERSION_NETWORK_LEADER_CLAIM - 1).await;
    let with_overlay = |collected_at: &str| {
        let mut payload = full_snapshot(collected_at, true, true);
        payload.networks = network_list(collected_at, true, true).networks;
        payload
    };
    fix.send(false, &with_overlay("2026-01-01T00:01:00Z")).await;
    fix.send(false, &with_overlay("2026-01-01T00:01:01Z")).await;
    fix.require_authority(Some(fix.fixture.agent_id));

    fix.send(false, &network_list("2026-01-01T00:02:00Z", false, false))
        .await;
    fix.require_overlay(true, false).await;
    fix.require_authority(Some(fix.fixture.agent_id));

    fix.send(false, &network_list("2026-01-01T00:02:01Z", true, false))
        .await;
    fix.require_overlay(true, false).await;

    fix.send(false, &full_snapshot("2026-01-01T00:03:00Z", true, true))
        .await;
    fix.require_overlay(false, true).await;
}
