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
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestCompleteness_FalseSuppressesServicePruneButStillUpserts covers the fix for incomplete
// snapshots still pruning cluster-wide inventory: Completeness[service]=false must stop an omitted
// service from being pruned (and, since services use pruneAndTombstone, permanently tombstoned),
// while a service the snapshot DOES include is still upserted normally.
func TestCompleteness_FalseSuppressesServicePruneButStillUpserts(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID, queries := fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := fixture.dialAgent(t, agentID)
	defer conn.CloseNow()

	// Two leader-confirming snapshots reporting both services, complete.
	sendCompletenessServiceSnapshot(
		t,
		ctx,
		conn,
		"2020-02-01T00:00:00Z",
		true,
		"svc-comp-a",
		"svc-comp-b",
	)
	waitForServiceField(t, ctx, queries, "svc-comp-a", func(svc *db.Service) bool {
		return svc.CollectedAt == "2020-02-01T00:00:00Z"
	}, "first snapshot to land")
	sendCompletenessServiceSnapshot(
		t,
		ctx,
		conn,
		"2020-02-01T00:00:01Z",
		true,
		"svc-comp-a",
		"svc-comp-b",
	)
	waitForServiceField(t, ctx, queries, "svc-comp-a", func(svc *db.Service) bool {
		return svc.CollectedAt == "2020-02-01T00:00:01Z"
	}, "confirming snapshot to land")

	// Third snapshot omits svc-comp-b but marks the service kind incomplete: svc-comp-b must
	// survive, and svc-comp-a (still included) must still be upserted with the fresher timestamp.
	sendCompletenessServiceSnapshot(t, ctx, conn, "2020-02-01T00:00:02Z", false, "svc-comp-a")
	waitForServiceField(t, ctx, queries, "svc-comp-a", func(svc *db.Service) bool {
		return svc.CollectedAt == "2020-02-01T00:00:02Z"
	}, "incomplete snapshot's included service to still be upserted")

	syncSession(t, ctx, agentHub, conn)

	_, err := queries.GetServiceByID(ctx, "svc-comp-b")
	if err != nil {
		t.Fatalf("svc-comp-b must survive an incomplete snapshot, got: %v", err)
	}

	// Fourth snapshot: complete again, still omitting svc-comp-b — now it must be pruned.
	sendCompletenessServiceSnapshot(t, ctx, conn, "2020-02-01T00:00:03Z", true, "svc-comp-a")

	deadline := time.After(2 * time.Second)

	for {
		_, getErr := queries.GetServiceByID(ctx, "svc-comp-b")
		if errors.Is(getErr, sql.ErrNoRows) {
			break
		}

		select {
		case <-deadline:
			t.Fatal("timed out waiting for svc-comp-b to be pruned by a complete snapshot")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// TestCompleteness_FalseSuppressesNodeMembershipRemoval covers the same fix for node membership:
// an incomplete node snapshot must not mark a currently-present node removed.
func TestCompleteness_FalseSuppressesNodeMembershipRemoval(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID, queries := fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := fixture.dialAgent(t, agentID)
	defer conn.CloseNow()

	sendNodesAndServiceSnapshot(
		t,
		ctx,
		conn,
		"2020-02-02T00:00:00Z",
		"node-comp-stays",
		"node-comp-leaves",
	)
	waitForNodeField(t, ctx, queries, "node-comp-leaves", func(node *db.Node) bool {
		return node.CollectedAt == "2020-02-02T00:00:00Z"
	}, "first snapshot to land")
	sendNodesAndServiceSnapshot(
		t,
		ctx,
		conn,
		"2020-02-02T00:00:01Z",
		"node-comp-stays",
		"node-comp-leaves",
	)
	waitForNodeField(t, ctx, queries, "node-comp-leaves", func(node *db.Node) bool {
		return node.CollectedAt == "2020-02-02T00:00:01Z"
	}, "confirming snapshot to land")

	// Third snapshot omits node-comp-leaves but marks the node kind incomplete.
	sendNodesAndServiceSnapshotIncomplete(t, ctx, conn, "2020-02-02T00:00:02Z", "node-comp-stays")

	syncSession(t, ctx, agentHub, conn)

	node, err := queries.GetNodeByID(ctx, "node-comp-leaves")
	if err != nil {
		t.Fatalf("get node-comp-leaves: %v", err)
	}

	if node.RemovedAt.Valid {
		t.Error("an incomplete node snapshot must not mark an omitted node removed")
	}
}

// TestCompleteness_MissingEntryInPresentMapIsIncomplete locks in the resolution rule the wire
// contract states and kindComplete implements: in a Completeness map the agent actually sent, a
// kind with no entry is INCOMPLETE, exactly like an explicit false. Only a wholly nil map (a
// pre-completeness agent) defaults to complete.
//
// Without this, a malformed or partially-populated map would re-enable the destructive paths the
// gate exists to suppress — and would disagree with recordInventoryCoverage, which resolves the
// same fact through the same helper and would persist the kind as complete=false while the prune
// treated it as complete.
func TestCompleteness_MissingEntryInPresentMapIsIncomplete(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID, queries := fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := fixture.dialAgent(t, agentID)
	defer conn.CloseNow()

	sendNodesAndServiceSnapshot(
		t, ctx, conn, "2020-04-04T00:00:00Z", "node-miss-stays", "node-miss-leaves",
	)
	waitForNodeField(t, ctx, queries, "node-miss-leaves", func(node *db.Node) bool {
		return node.CollectedAt == "2020-04-04T00:00:00Z"
	}, "first snapshot to land")
	sendNodesAndServiceSnapshot(
		t, ctx, conn, "2020-04-04T00:00:01Z", "node-miss-stays", "node-miss-leaves",
	)
	waitForNodeField(t, ctx, queries, "node-miss-leaves", func(node *db.Node) bool {
		return node.CollectedAt == "2020-04-04T00:00:01Z"
	}, "confirming snapshot to land")

	// Omits node-miss-leaves, and its Completeness map has no KindNode entry at all.
	sendNodesAndServiceSnapshotMissingNodeCompleteness(
		t, ctx, conn, "2020-04-04T00:00:02Z", "node-miss-stays",
	)
	waitForNodeField(t, ctx, queries, "node-miss-stays", func(node *db.Node) bool {
		return node.CollectedAt == "2020-04-04T00:00:02Z"
	}, "third snapshot to land")

	// The upserts run before recordInventoryCoverage (see handleInventorySnapshot), so waiting for
	// the node upsert alone can still read the coverage row the previous snapshot wrote.
	syncSession(t, ctx, agentHub, conn)

	node, err := queries.GetNodeByID(ctx, "node-miss-leaves")
	if err != nil {
		t.Fatalf("get node-miss-leaves: %v", err)
	}

	if node.RemovedAt.Valid {
		t.Error(
			"a missing Completeness entry in a present map must not authorize membership removal",
		)
	}

	coverage, err := queries.ListInventoryCoverage(ctx)
	if err != nil {
		t.Fatalf("list inventory coverage: %v", err)
	}

	var found bool

	for idx := range coverage {
		if coverage[idx].Kind != string(wire.KindNode) {
			continue
		}

		found = true

		if coverage[idx].Complete {
			t.Error("coverage must record the same incompleteness the prune gate acted on")
		}
	}

	if !found {
		t.Fatal("expected an inventory_coverage row for the node kind")
	}
}

// TestNodeMembership_NonLeaderUpsertDoesNotConfirmMembership locks in leader-only membership
// authority as a property of the stored state: the ordinary per-node upsert runs for every
// manager-role snapshot, leader or not, so a node it creates must land unconfirmed rather than
// implicitly present. Only a confirmed-leader snapshot may promote it.
func TestNodeMembership_NonLeaderUpsertDoesNotConfirmMembership(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentID, queries := fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := fixture.dialAgent(t, agentID)
	defer conn.CloseNow()

	// A node-only snapshot with no leader claim: the row must exist but stay unconfirmed.
	sendNodeSnapshot(t, ctx, conn, "node-unconfirmed", "ready")
	waitForNodeField(t, ctx, queries, "node-unconfirmed", func(node *db.Node) bool {
		return node.NodeID == "node-unconfirmed"
	}, "non-leader node upsert to land")

	node, err := queries.GetNodeByID(ctx, "node-unconfirmed")
	if err != nil {
		t.Fatalf("get node-unconfirmed: %v", err)
	}

	if node.MembershipConfirmedAt.Valid {
		t.Error("a non-leader snapshot must not stamp membership_confirmed_at")
	}

	if node.IsCurrentMember() {
		t.Error("a node no confirmed leader has vouched for must not be a current member")
	}

	if node.RemovedAt.Valid {
		t.Error("an unconfirmed node must not be marked departed either")
	}

	// Two leader snapshots (the second confirms the authority claim) listing the same node.
	sendNodesAndServiceSnapshot(t, ctx, conn, "2020-05-05T00:00:00Z", "node-unconfirmed")
	sendNodesAndServiceSnapshot(t, ctx, conn, "2020-05-05T00:00:01Z", "node-unconfirmed")
	waitForNodeField(t, ctx, queries, "node-unconfirmed", func(node *db.Node) bool {
		return node.IsCurrentMember()
	}, "confirmed leader snapshot to promote the node to current member")
}

// TestCoverageAccessors_SessionAndClusterAuthority covers the two live-hub lookups the coverage
// evaluation algorithm depends on (docs/features/data-model.md): the session fence in Step 1.3 and
// the leader-evidence holder in Step 2. Both are in-memory by design, and both must report "none"
// rather than a stale value once the connection is gone — "none" fails the corresponding coverage
// clause, which is the fail-closed direction.
func TestCoverageAccessors_SessionAndClusterAuthority(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID, queries := fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, ok := agentHub.CurrentSessionID(agentID); ok {
		t.Error("an agent with no connection must have no current session ID")
	}

	if _, ok := agentHub.ClusterAuthorityAgentID(); ok {
		t.Error("no session has claimed leadership yet, so nobody may hold cluster authority")
	}

	conn := fixture.dialAgent(t, agentID)

	sessionID, ok := agentHub.CurrentSessionID(agentID)
	if !ok || sessionID == "" {
		t.Fatalf("connected agent must have a current session ID, got %q ok=%v", sessionID, ok)
	}

	// One leader claim is not yet confirmed (clusterAuthorityConfirmThreshold is 2).
	sendNodesAndServiceSnapshot(t, ctx, conn, "2020-06-06T00:00:00Z", "node-auth")
	waitForNodeField(t, ctx, queries, "node-auth", func(node *db.Node) bool {
		return node.CollectedAt == "2020-06-06T00:00:00Z"
	}, "first leader snapshot to land")

	if _, ok = agentHub.ClusterAuthorityAgentID(); ok {
		t.Error("a single unconfirmed leader claim must not yet grant cluster authority")
	}

	sendNodesAndServiceSnapshot(t, ctx, conn, "2020-06-06T00:00:01Z", "node-auth")
	waitForNodeField(t, ctx, queries, "node-auth", func(node *db.Node) bool {
		return node.IsCurrentMember()
	}, "confirming leader snapshot to land")

	holder, ok := agentHub.ClusterAuthorityAgentID()
	if !ok || holder != agentID {
		t.Errorf("cluster authority holder: got %q ok=%v, want %q", holder, ok, agentID)
	}

	conn.CloseNow()

	deadline := time.After(2 * time.Second)

	for {
		_, stillOK := agentHub.CurrentSessionID(agentID)
		if !stillOK {
			break
		}

		select {
		case <-deadline:
			t.Fatal("a disconnected agent must stop reporting a current session ID")
		case <-time.After(20 * time.Millisecond):
		}
	}

	if _, ok = agentHub.ClusterAuthorityAgentID(); ok {
		t.Error("cluster authority must not survive its holder's disconnect")
	}
}

// TestClusterLeaderClaimAgentID_TracksTheUnconfirmedClaim covers the looser accessor manager-only
// reads route through: it names the session claiming leadership from its first leader snapshot,
// before ClusterAuthorityAgentID confirms it, and like that accessor it reports "none" as soon as
// the claim is withdrawn or its connection is gone.
func TestClusterLeaderClaimAgentID_TracksTheUnconfirmedClaim(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID := fixture.hub, fixture.agentID

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, ok := agentHub.ClusterLeaderClaimAgentID(); ok {
		t.Error("no session has claimed leadership yet, so there must be no claimant")
	}

	conn := fixture.dialAgent(t, agentID)

	// One leader snapshot: a claimant, not yet a confirmed holder.
	sendNodesAndServiceSnapshot(t, ctx, conn, "2020-07-07T00:00:00Z", "node-claim")
	syncSession(t, ctx, agentHub, conn)

	claimant, ok := agentHub.ClusterLeaderClaimAgentID()
	if !ok || claimant != agentID {
		t.Errorf(
			"leader claimant after one leader snapshot: got %q ok=%v, want %q",
			claimant,
			ok,
			agentID,
		)
	}

	if _, ok = agentHub.ClusterAuthorityAgentID(); ok {
		t.Error("one leader snapshot must not yet confirm cluster authority")
	}

	// A non-leader snapshot withdraws the claim.
	nonLeader := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2020-07-07T00:00:01Z",
		IsLeader:    false,
		Services:    []wire.ServiceRecord{},
	}
	writeSnapshot(t, ctx, conn, &nonLeader, "claim-non-leader")
	syncSession(t, ctx, agentHub, conn)

	if _, ok = agentHub.ClusterLeaderClaimAgentID(); ok {
		t.Error("a non-leader snapshot must withdraw the leader claim")
	}

	// Claim again, then disconnect: the claim must not outlive its connection.
	sendNodesAndServiceSnapshot(t, ctx, conn, "2020-07-07T00:00:02Z", "node-claim")
	syncSession(t, ctx, agentHub, conn)

	if _, ok = agentHub.ClusterLeaderClaimAgentID(); !ok {
		t.Fatal("a fresh leader snapshot must re-establish the claim")
	}

	conn.CloseNow()

	testsync.WaitFor(t, 2*time.Second, "the leader claim to end with its connection", func() bool {
		_, claimed := agentHub.ClusterLeaderClaimAgentID()

		return !claimed
	})
}

// TestHandleInventorySnapshot_RejectsUnknownInventoryKind covers the fix bounding
// inventory_coverage growth: a snapshot naming a kind outside the fixed wire.InventoryKind set is
// rejected outright — nothing from it is applied or recorded as coverage — rather than persisted
// under an arbitrary, never-repeating key.
func TestHandleInventorySnapshot_RejectsUnknownInventoryKind(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentID, queries := fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := fixture.dialAgent(t, agentID)
	defer conn.CloseNow()

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type: wire.TypeInventorySnapshot,
		ID:   "bogus-kind",
		Payload: json.RawMessage(
			`{"collectedAt":"2020-02-03T00:00:00Z","kinds":["bogus-kind-xyz"]}`,
		),
	})
	if writeErr != nil {
		t.Fatalf("write bogus-kind snapshot: %v", writeErr)
	}

	// The connection must stay usable (a bad message is rejected, not fatal to the session) — a
	// subsequent good snapshot must still land normally.
	sendNodeSnapshot(t, ctx, conn, "node-after-bogus-kind", "ready")

	deadline := time.After(2 * time.Second)

	for {
		_, err := queries.GetNodeByID(ctx, "node-after-bogus-kind")
		if err == nil {
			break
		}

		select {
		case <-deadline:
			t.Fatal("timed out waiting for the snapshot after the rejected bogus-kind one to land")
		case <-time.After(20 * time.Millisecond):
		}
	}

	coverage, err := queries.ListInventoryCoverage(ctx)
	if err != nil {
		t.Fatalf("list inventory coverage: %v", err)
	}

	for _, row := range coverage {
		if row.Kind == "bogus-kind-xyz" {
			t.Errorf("rejected unknown kind must never be persisted as coverage, got: %+v", row)
		}
	}
}

// sendCompletenessServiceSnapshot sends a leader-trusted snapshot declaring KindService, with an
// explicit Completeness[KindService] value, carrying one ServiceRecord per serviceID.
func sendCompletenessServiceSnapshot(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	collectedAt string,
	serviceComplete bool,
	serviceIDs ...string,
) {
	t.Helper()

	services := make([]wire.ServiceRecord, 0, len(serviceIDs))
	for _, id := range serviceIDs {
		services = append(services, wire.ServiceRecord{
			ServiceID:   id,
			Name:        id + "-name",
			Mode:        "replicated",
			ImageRef:    "nginx:1.27",
			CollectedAt: collectedAt,
		})
	}

	snapshot := wire.InventorySnapshotPayload{
		Kinds:        []wire.InventoryKind{wire.KindService},
		CollectedAt:  collectedAt,
		IsLeader:     true,
		Completeness: map[wire.InventoryKind]bool{wire.KindService: serviceComplete},
		Services:     services,
	}

	writeSnapshot(t, ctx, conn, &snapshot, "compl-svc-"+collectedAt)
}

// sendNodesAndServiceSnapshotIncomplete is sendNodesAndServiceSnapshot with an explicit
// Completeness[KindNode]=false, for node-membership completeness-gating tests.
func sendNodesAndServiceSnapshotIncomplete(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	collectedAt string,
	nodeIDs ...string,
) {
	t.Helper()

	nodes := make([]wire.NodeRecord, 0, len(nodeIDs))
	for _, nodeID := range nodeIDs {
		nodes = append(nodes, wire.NodeRecord{
			NodeID:        nodeID,
			Hostname:      nodeID + "-host",
			Role:          "worker",
			Availability:  "active",
			Status:        "ready",
			EngineVersion: "27.0.0",
			OS:            "linux",
			Arch:          "amd64",
			CollectedAt:   collectedAt,
		})
	}

	snapshot := wire.InventorySnapshotPayload{
		Kinds:        []wire.InventoryKind{wire.KindNode, wire.KindService},
		CollectedAt:  collectedAt,
		IsLeader:     true,
		Completeness: map[wire.InventoryKind]bool{wire.KindNode: false, wire.KindService: true},
		Nodes:        nodes,
		Services: []wire.ServiceRecord{{
			ServiceID:   "svc-membership-anchor",
			Name:        "svc-membership-anchor-name",
			Mode:        "replicated",
			ImageRef:    "nginx:1.27",
			CollectedAt: collectedAt,
		}},
	}

	writeSnapshot(t, ctx, conn, &snapshot, "compl-node-"+collectedAt)
}

// sendNodesAndServiceSnapshotMissingNodeCompleteness sends a snapshot whose Completeness map is
// present but simply has no entry for KindNode — the malformed/partially-populated shape, as
// opposed to an explicit false.
func sendNodesAndServiceSnapshotMissingNodeCompleteness(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	collectedAt string,
	nodeIDs ...string,
) {
	t.Helper()

	nodes := make([]wire.NodeRecord, 0, len(nodeIDs))
	for _, nodeID := range nodeIDs {
		nodes = append(nodes, wire.NodeRecord{
			NodeID:        nodeID,
			Hostname:      nodeID + "-host",
			Role:          "worker",
			Availability:  "active",
			Status:        "ready",
			EngineVersion: "27.0.0",
			OS:            "linux",
			Arch:          "amd64",
			CollectedAt:   collectedAt,
		})
	}

	snapshot := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindNode, wire.KindService},
		CollectedAt: collectedAt,
		IsLeader:    true,
		// KindNode deliberately absent from a non-nil map.
		Completeness: map[wire.InventoryKind]bool{wire.KindService: true},
		Nodes:        nodes,
		Services: []wire.ServiceRecord{{
			ServiceID:   "svc-membership-anchor",
			Name:        "svc-membership-anchor-name",
			Mode:        "replicated",
			ImageRef:    "nginx:1.27",
			CollectedAt: collectedAt,
		}},
	}

	writeSnapshot(t, ctx, conn, &snapshot, "compl-node-missing-"+collectedAt)
}
