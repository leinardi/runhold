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

package hub_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// overlayID is the swarm-scoped network every case here seeds and then watches: present or not,
// tombstoned or not.
const overlayID = "net-overlay"

// swarmNetworkFixture is two connected agents over one hub, with the overlay row seeded as last
// reported by ownerOfOverlay.
type swarmNetworkFixture struct {
	fixture        *hubServer
	agentA, agentB string
	connA, connB   *websocket.Conn
}

func newSwarmNetworkFixture(t *testing.T, overlayOwnerIsB bool) *swarmNetworkFixture {
	t.Helper()

	return newSwarmNetworkFixtureAt(t, overlayOwnerIsB, wire.ProtocolVersionNetworkLeaderClaim)
}

// newSwarmNetworkFixtureAt is newSwarmNetworkFixture with both agents saying hello at
// protocolVersion, which decides whether their network-only lists carry a leadership answer.
func newSwarmNetworkFixtureAt(
	t *testing.T,
	overlayOwnerIsB bool,
	protocolVersion int,
) *swarmNetworkFixture {
	t.Helper()

	fixture := setupHubServer(t, hubServerOptions{})
	ctx := t.Context()

	connA, connB, agentB := dialSecondTestAgent(t, ctx, fixture, fixture.agentID)

	for _, conn := range []*websocket.Conn{connA, connB} {
		sendHello(
			t,
			ctx,
			conn,
			&wire.HelloPayload{ProtocolVersion: protocolVersion, DockerAvailable: true},
		)
		syncSession(t, ctx, fixture.hub, conn)
	}

	owner := fixture.agentID
	if overlayOwnerIsB {
		owner = agentB
	}

	seedNetworkRow(t, ctx, fixture.queries, overlayID, owner, "swarm")

	return &swarmNetworkFixture{
		fixture: fixture,
		agentA:  fixture.agentID,
		agentB:  agentB,
		connA:   connA,
		connB:   connB,
	}
}

func seedNetworkRow(
	t *testing.T,
	ctx context.Context,
	queries *db.Queries,
	networkID, agentID, scope string,
) {
	t.Helper()

	err := queries.UpsertNetwork(ctx, &db.UpsertNetworkParams{
		NetworkID:   networkID,
		AgentID:     sql.NullString{String: agentID, Valid: true},
		Name:        networkID,
		Driver:      "overlay",
		Scope:       scope,
		CollectedAt: "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("seed network %s: %v", networkID, err)
	}
}

// networkList is a network-only envelope, the shape the collector sends on a network event. withOverlay
// decides whether the overlay is one of the networks it lists.
func networkList(collectedAt string, isLeader, withOverlay bool) *wire.InventorySnapshotPayload {
	networks := []wire.NetworkRecord{
		{
			NetworkID:   "net-ingress",
			Name:        "ingress",
			Driver:      "overlay",
			Scope:       "swarm",
			CollectedAt: collectedAt,
		},
	}

	if withOverlay {
		networks = append(networks, wire.NetworkRecord{
			NetworkID:   overlayID,
			Name:        overlayID,
			Driver:      "overlay",
			Scope:       "swarm",
			CollectedAt: collectedAt,
		})
	}

	return &wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindNetwork},
		CollectedAt: collectedAt,
		IsLeader:    isLeader,
		Networks:    networks,
	}
}

// fullSnapshot is a manager's (withManagerKinds) or a worker's full snapshot, listing no overlay.
func fullSnapshot(
	collectedAt string,
	isLeader, withManagerKinds bool,
) *wire.InventorySnapshotPayload {
	payload := networkList(collectedAt, isLeader, false)
	payload.Kinds = []wire.InventoryKind{wire.KindContainer, wire.KindNetwork, wire.KindVolume}
	payload.Containers = []wire.ContainerRecord{}
	payload.Volumes = []wire.VolumeRecord{}

	if withManagerKinds {
		payload.Kinds = append(payload.Kinds, wire.KindService, wire.KindConfig, wire.KindSecret)
		payload.Services = []wire.ServiceRecord{}
		payload.Configs = []wire.ConfigRecord{}
		payload.Secrets = []wire.SecretRecord{}
	}

	return payload
}

func (fix *swarmNetworkFixture) send(
	t *testing.T,
	conn *websocket.Conn,
	payload *wire.InventorySnapshotPayload,
) {
	t.Helper()

	writeSnapshot(t, t.Context(), conn, payload, nextSyncProbeID("network-snapshot-"))
	syncSession(t, t.Context(), fix.fixture.hub, conn)
}

func (fix *swarmNetworkFixture) sendDelta(t *testing.T, conn *websocket.Conn, networkID string) {
	t.Helper()

	rawPayload, err := json.Marshal(wire.InventoryDeltaPayload{
		Remove: []wire.DeltaItem{{Kind: wire.KindNetwork, ID: networkID}},
	})
	if err != nil {
		t.Fatalf("marshal delta: %v", err)
	}

	err = wsjson.Write(t.Context(), conn, wire.Envelope{
		Type:    wire.TypeInventoryDelta,
		ID:      nextSyncProbeID("network-delta-"),
		Payload: rawPayload,
	})
	if err != nil {
		t.Fatalf("write delta: %v", err)
	}

	syncSession(t, t.Context(), fix.fixture.hub, conn)
}

// confirmA makes agent A the confirmed holder with two claims that both list the overlay.
func (fix *swarmNetworkFixture) confirmA(t *testing.T) {
	t.Helper()

	fix.send(t, fix.connA, networkList("2026-01-01T00:01:00Z", true, true))
	fix.send(t, fix.connA, networkList("2026-01-01T00:01:01Z", true, true))
	requireAuthority(t, fix.fixture.hub, fix.agentA)
	fix.requireOverlay(t, true, false)
}

// requireOverlay checks the overlay row and its tombstone.
func (fix *swarmNetworkFixture) requireOverlay(t *testing.T, wantPresent, wantTombstone bool) {
	t.Helper()

	requireNetworkState(t, t.Context(), fix.fixture.queries, overlayID, wantPresent, wantTombstone)
}

func requireNetworkState(
	t *testing.T,
	ctx context.Context,
	queries *db.Queries,
	networkID string,
	wantPresent, wantTombstone bool,
) {
	t.Helper()

	_, err := queries.GetNetworkByID(ctx, networkID)
	if present := err == nil; present != wantPresent {
		t.Errorf(
			"network %s present: got %v (err=%v), want %v",
			networkID,
			present,
			err,
			wantPresent,
		)
	}

	_, tombErr := queries.GetResourceTombstone(ctx, "network", networkID)
	if tombstoned := tombErr == nil; tombstoned != wantTombstone {
		if tombErr != nil && !errors.Is(tombErr, sql.ErrNoRows) {
			t.Fatalf("read tombstone %s: %v", networkID, tombErr)
		}

		t.Errorf("network %s tombstoned: got %v, want %v", networkID, tombstoned, wantTombstone)
	}
}

// requireAuthority checks who holds confirmed authority; an empty want means nobody does.
func requireAuthority(t *testing.T, agentHub *hub.Hub, want string) {
	t.Helper()

	got, ok := agentHub.ClusterAuthorityAgentID()
	if want == "" && ok {
		t.Errorf("confirmed authority: got %q, want none", got)
	}

	if want != "" && (!ok || got != want) {
		t.Errorf("confirmed authority: got %q (ok=%v), want %q", got, ok, want)
	}
}

// requireClaim checks who holds the leader claim, confirmed or not; an empty want means nobody.
func requireClaim(t *testing.T, agentHub *hub.Hub, want string) {
	t.Helper()

	got, ok := agentHub.ClusterLeaderClaimAgentID()
	if want == "" && ok {
		t.Errorf("leader claim: got %q, want none", got)
	}

	if want != "" && (!ok || got != want) {
		t.Errorf("leader claim: got %q (ok=%v), want %q", got, ok, want)
	}
}

// TestSwarmNetwork_WorkerCannotRemoveTheOverlay: a worker lists an overlay only while one of its
// tasks uses it, so neither its removal report nor a list without the overlay may take the row
// away — even when that worker is the agent that last reported it.
func TestSwarmNetwork_WorkerCannotRemoveTheOverlay(t *testing.T) {
	t.Parallel()

	fix := newSwarmNetworkFixture(t, true)

	fix.sendDelta(t, fix.connB, overlayID)
	fix.requireOverlay(t, true, false)

	fix.send(t, fix.connB, networkList("2026-01-01T00:01:00Z", false, false))
	fix.requireOverlay(t, true, false)
}

// TestSwarmNetwork_ConfirmedLeaderPrunesAndTombstones: the confirmed holder's list is the one
// complete answer, so the overlay it omits goes and is tombstoned — and a worker snapshot collected
// before that, delivered after it, still listing the overlay, does not bring the row back.
func TestSwarmNetwork_ConfirmedLeaderPrunesAndTombstones(t *testing.T) {
	t.Parallel()

	fix := newSwarmNetworkFixture(t, true)
	fix.confirmA(t)

	fix.send(t, fix.connA, networkList("2026-01-01T00:02:00Z", true, false))
	fix.requireOverlay(t, false, true)

	fix.send(t, fix.connB, networkList("2026-01-01T00:01:30Z", false, true))
	fix.requireOverlay(t, false, true)
}

// TestSwarmNetwork_NewSessionsFirstClaimDoesNotPrune: one list from a session that has only just
// claimed leadership may come from a store that has not caught up, so it cannot prune; the second
// consecutive claim confirms and does.
func TestSwarmNetwork_NewSessionsFirstClaimDoesNotPrune(t *testing.T) {
	t.Parallel()

	fix := newSwarmNetworkFixture(t, false)

	fix.send(t, fix.connA, networkList("2026-01-01T00:01:00Z", true, false))
	fix.requireOverlay(t, true, false)
	requireAuthority(t, fix.fixture.hub, "")
	requireClaim(t, fix.fixture.hub, fix.agentA)

	fix.send(t, fix.connA, networkList("2026-01-01T00:01:01Z", true, false))
	fix.requireOverlay(t, false, true)
	requireAuthority(t, fix.fixture.hub, fix.agentA)
}

// TestSwarmNetwork_HolderDemotedByNetworkList: a network-only list is a claim like any other, so
// the holder's IsLeader=false list prunes nothing and gives up the authority it held.
func TestSwarmNetwork_HolderDemotedByNetworkList(t *testing.T) {
	t.Parallel()

	fix := newSwarmNetworkFixture(t, false)
	fix.confirmA(t)

	fix.send(t, fix.connA, networkList("2026-01-01T00:02:00Z", false, false))
	fix.requireOverlay(t, true, false)
	requireClaim(t, fix.fixture.hub, "")
	requireAuthority(t, fix.fixture.hub, "")
}

// TestSwarmNetwork_DemotedHolderRebuildsItsStreak: a holder that demoted itself and then claims
// again starts from one claim, like anyone else. Its first claim back must not prune on the old
// streak; only the claim after it does.
func TestSwarmNetwork_DemotedHolderRebuildsItsStreak(t *testing.T) {
	t.Parallel()

	fix := newSwarmNetworkFixture(t, false)
	fix.confirmA(t)

	fix.send(t, fix.connA, networkList("2026-01-01T00:02:00Z", false, false))
	fix.send(t, fix.connA, networkList("2026-01-01T00:02:01Z", true, false))
	fix.requireOverlay(t, true, false)
	requireAuthority(t, fix.fixture.hub, "")

	fix.send(t, fix.connA, networkList("2026-01-01T00:02:02Z", true, false))
	fix.requireOverlay(t, false, true)
	requireAuthority(t, fix.fixture.hub, fix.agentA)
}

// TestSwarmNetwork_CompetingNetworkClaimDisplacesTheHolder: another manager's network-only claim
// displaces and fences the holder exactly as a service claim would, and — being that manager's
// first claim — prunes nothing.
func TestSwarmNetwork_CompetingNetworkClaimDisplacesTheHolder(t *testing.T) {
	t.Parallel()

	fix := newSwarmNetworkFixture(t, false)
	fix.confirmA(t)

	fix.send(t, fix.connB, networkList("2026-01-01T00:02:00Z", true, false))
	fix.requireOverlay(t, true, false)
	requireClaim(t, fix.fixture.hub, fix.agentB)
	requireAuthority(t, fix.fixture.hub, "")
	assertConnDead(t, t.Context(), fix.connA)
}

// TestSwarmNetwork_FullSnapshotDecidesOnce: a full snapshot carries every cluster-wide kind and a
// complete network list, and all of it is one claim. A first snapshot that moved the streak twice
// would confirm itself and prune; it must not, and the second snapshot's network prune rides on the
// same decision as its other kinds.
func TestSwarmNetwork_FullSnapshotDecidesOnce(t *testing.T) {
	t.Parallel()

	fix := newSwarmNetworkFixture(t, false)

	fix.send(t, fix.connA, fullSnapshot("2026-01-01T00:01:00Z", true, true))
	fix.requireOverlay(t, true, false)
	requireAuthority(t, fix.fixture.hub, "")

	fix.send(t, fix.connA, fullSnapshot("2026-01-01T00:01:01Z", true, true))
	fix.requireOverlay(t, false, true)
	requireAuthority(t, fix.fixture.hub, fix.agentA)
}

// TestSwarmNetwork_WorkerFullSnapshotLeavesAuthorityAlone: a worker's full snapshot now reaches the
// authority decision, for its network list, and must change nothing there: the holder stays
// confirmed, with its streak intact — its very next claim still prunes.
func TestSwarmNetwork_WorkerFullSnapshotLeavesAuthorityAlone(t *testing.T) {
	t.Parallel()

	fix := newSwarmNetworkFixture(t, false)
	fix.confirmA(t)

	fix.send(t, fix.connB, fullSnapshot("2026-01-01T00:02:00Z", false, false))
	fix.requireOverlay(t, true, false)
	requireAuthority(t, fix.fixture.hub, fix.agentA)

	fix.send(t, fix.connA, networkList("2026-01-01T00:02:01Z", true, false))
	fix.requireOverlay(t, false, true)
}

// TestSwarmNetwork_LocalNetworkDeltas: a node-local network is still removed by its own agent's
// report, and only by that agent's.
func TestSwarmNetwork_LocalNetworkDeltas(t *testing.T) {
	t.Parallel()

	fix := newSwarmNetworkFixture(t, false)
	seedNetworkRow(t, t.Context(), fix.fixture.queries, "net-bridge-a", fix.agentA, "local")

	fix.sendDelta(t, fix.connB, "net-bridge-a")
	requireNetworkState(t, t.Context(), fix.fixture.queries, "net-bridge-a", true, false)

	fix.sendDelta(t, fix.connA, "net-bridge-a")
	requireNetworkState(t, t.Context(), fix.fixture.queries, "net-bridge-a", false, false)
}

// TestSwarmNetwork_NullNetworkListIsRejected: a confirmed leader's list is a keep list, so a
// declared network kind whose array is missing would read as "no networks" and tombstone every
// overlay for good. The snapshot is refused instead, as a missing service array is.
func TestSwarmNetwork_NullNetworkListIsRejected(t *testing.T) {
	t.Parallel()

	fix := newSwarmNetworkFixture(t, false)
	fix.confirmA(t)

	payload := networkList("2026-01-01T00:02:00Z", true, false)
	payload.Networks = nil

	fix.send(t, fix.connA, payload)
	fix.requireOverlay(t, true, false)
	requireAuthority(t, fix.fixture.hub, fix.agentA)
}

// TestSwarmNetwork_OlderAgentNetworkListsDoNotDecide: an agent below
// ProtocolVersionNetworkLeaderClaim sends every network-only list with IsLeader=false, whatever its
// node's role, so such a list is not a claim either way. It neither demotes the holder — which would
// happen on every network event the leader's node reports — nor prunes. That agent's full
// snapshots, whose leadership samples have always bracketed the network list, still decide and
// still prune.
func TestSwarmNetwork_OlderAgentNetworkListsDoNotDecide(t *testing.T) {
	t.Parallel()

	fix := newSwarmNetworkFixtureAt(t, false, wire.ProtocolVersionNetworkLeaderClaim-1)

	withOverlay := func(collectedAt string) *wire.InventorySnapshotPayload {
		payload := fullSnapshot(collectedAt, true, true)
		payload.Networks = networkList(collectedAt, true, true).Networks

		return payload
	}

	fix.send(t, fix.connA, withOverlay("2026-01-01T00:01:00Z"))
	fix.send(t, fix.connA, withOverlay("2026-01-01T00:01:01Z"))
	requireAuthority(t, fix.fixture.hub, fix.agentA)

	fix.send(t, fix.connA, networkList("2026-01-01T00:02:00Z", false, false))
	fix.requireOverlay(t, true, false)
	requireAuthority(t, fix.fixture.hub, fix.agentA)

	fix.send(t, fix.connA, networkList("2026-01-01T00:02:01Z", true, false))
	fix.requireOverlay(t, true, false)

	fix.send(t, fix.connA, fullSnapshot("2026-01-01T00:03:00Z", true, true))
	fix.requireOverlay(t, false, true)
}
