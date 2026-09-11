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
	"encoding/json"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestUpsertNetwork_TombstonedNetworkIsNotResurrected covers the window a removal opens.
//
// A swarm-scope overlay network is reported by every node, so a snapshot collected before an
// operator removed it can still arrive afterwards. Without the tombstone that snapshot's upsert is
// a plain INSERT and the removed network reappears in the inventory — with a fresh collected_at, so
// staleness pruning would not clear it for a full cycle either. The operator would see a network
// they had just been told was gone.
func TestUpsertNetwork_TombstonedNetworkIsNotResurrected(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)

	const networkID = "net-tombstoned"

	sendNetworkSnapshot(t, ctx, conn, networkID)

	waitForNetwork(t, ctx, queries, networkID, true)

	// The removal path: forget the row and tombstone it, exactly as the API handler does.
	row, err := queries.GetNetworkByID(ctx, networkID)
	if err != nil {
		t.Fatalf("get network before removal: %v", err)
	}

	err = queries.ForgetNetwork(ctx, networkID, row.CollectedAt)
	if err != nil {
		t.Fatalf("forget network: %v", err)
	}

	// The delayed snapshot — same network, later timestamp, as a lagging agent would send.
	sendNetworkSnapshot(t, ctx, conn, networkID)

	// The assertion is about an absence, so there is no state change to wait for: wait until the hub
	// has handled the snapshot instead, then check the network did not come back.
	syncSession(t, ctx, agentHub, conn)

	waitForNetwork(t, ctx, queries, networkID, false)
}

func sendNetworkSnapshot(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	networkID string,
) {
	t.Helper()

	collectedAt := time.Now().UTC().Format(time.RFC3339)

	snapshot := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindNetwork},
		CollectedAt: collectedAt,
		Networks: []wire.NetworkRecord{{
			NetworkID:   networkID,
			Name:        "tombstone-net",
			Driver:      "overlay",
			Scope:       "swarm",
			CollectedAt: collectedAt,
		}},
	}

	rawPayload, marshalErr := json.Marshal(snapshot)
	if marshalErr != nil {
		t.Fatalf("marshal snapshot: %v", marshalErr)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeInventorySnapshot,
		ID:      "snapshot-network-" + collectedAt,
		Payload: rawPayload,
	})
	if writeErr != nil {
		t.Fatalf("write snapshot: %v", writeErr)
	}
}

// waitForNetwork asserts a network row is (or stays) present or absent.
func waitForNetwork(
	t *testing.T,
	ctx context.Context,
	queries *db.Queries,
	networkID string,
	want bool,
) {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)

	for {
		_, err := queries.GetNetworkByID(ctx, networkID)
		if (err == nil) == want {
			return
		}

		if time.Now().After(deadline) {
			t.Fatalf(
				"network %q present = %t, want %t (last err: %v)",
				networkID,
				err == nil,
				want,
				err,
			)
		}

		time.Sleep(20 * time.Millisecond)
	}
}
