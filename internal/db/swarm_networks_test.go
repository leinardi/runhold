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

package db_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

// seedScopedNetworks gives two agents one row each of every shape the network prunes tell apart:
// agent-a owns a local network, a swarm-scoped overlay it last reported, and one the leader's list
// will keep; agent-b owns another local network.
func seedScopedNetworks(t *testing.T) *db.Queries {
	t.Helper()

	return seedScopedNetworksIn(t, dbtest.Open(t))
}

func seedScopedNetworksIn(t *testing.T, sqlDB *sql.DB) *db.Queries {
	t.Helper()

	queries := db.New(sqlDB)
	ctx := context.Background()

	for _, agentID := range []string{"agent-a", "agent-b"} {
		err := queries.InsertAgent(ctx, &db.InsertAgentParams{
			AgentID:       agentID,
			TokenHash:     "hash",
			Hostname:      agentID + "-host",
			OS:            "linux",
			Arch:          "amd64",
			EngineVersion: "27.0.0",
			SwarmRole:     "manager",
			EnrolledAt:    time.Now().UTC(),
		})
		if err != nil {
			t.Fatalf("insert agent %s: %v", agentID, err)
		}
	}

	rows := []struct{ id, agent, scope string }{
		{"net-local-a", "agent-a", "local"},
		{"net-local-b", "agent-b", "local"},
		{"net-overlay-gone", "agent-a", "swarm"},
		{"net-overlay-kept", "agent-b", "swarm"},
	}

	for _, row := range rows {
		err := queries.UpsertNetwork(ctx, &db.UpsertNetworkParams{
			NetworkID:   row.id,
			AgentID:     sql.NullString{String: row.agent, Valid: true},
			Name:        row.id,
			Driver:      "overlay",
			Scope:       row.scope,
			CollectedAt: "2026-01-01T00:00:00Z",
		})
		if err != nil {
			t.Fatalf("seed network %s: %v", row.id, err)
		}
	}

	return queries
}

func requireNetworkRow(t *testing.T, queries *db.Queries, networkID string, wantPresent bool) {
	t.Helper()

	_, err := queries.GetNetworkByID(context.Background(), networkID)

	switch {
	case wantPresent && err != nil:
		t.Errorf("network %s must remain: %v", networkID, err)
	case !wantPresent && !errors.Is(err, sql.ErrNoRows):
		t.Errorf("network %s must be gone, got err=%v", networkID, err)
	}
}

func requireNetworkTombstone(
	t *testing.T,
	queries *db.Queries,
	networkID string,
	wantTombstone bool,
) {
	t.Helper()

	tomb, err := queries.GetResourceTombstone(context.Background(), "network", networkID)

	switch {
	case wantTombstone && err != nil:
		t.Errorf("network %s must be tombstoned: %v", networkID, err)
	case wantTombstone && (tomb.Version != 0 || tomb.CollectedAt != "2026-01-01T00:00:00Z"):
		t.Errorf("network %s tombstone: got version %d collected %q, want 0 and the row's own",
			networkID, tomb.Version, tomb.CollectedAt)
	case !wantTombstone && !errors.Is(err, sql.ErrNoRows):
		t.Errorf("network %s must not be tombstoned, got %+v err=%v", networkID, tomb, err)
	}
}

// TestPruneSwarmNetworksNotIn_OnlySwarmRowsWithTombstones pins the leader's prune: every
// swarm-scoped row the list omits goes, whichever agent last reported it, and is tombstoned so a
// delayed snapshot cannot insert it back; a local row is never its business, even one the list
// does not mention.
func TestPruneSwarmNetworksNotIn_OnlySwarmRowsWithTombstones(t *testing.T) {
	t.Parallel()

	queries := seedScopedNetworks(t)

	err := queries.PruneSwarmNetworksNotIn(context.Background(), []string{"net-overlay-kept"})
	if err != nil {
		t.Fatalf("prune swarm networks: %v", err)
	}

	requireNetworkRow(t, queries, "net-overlay-gone", false)
	requireNetworkTombstone(t, queries, "net-overlay-gone", true)

	requireNetworkRow(t, queries, "net-overlay-kept", true)
	requireNetworkTombstone(t, queries, "net-overlay-kept", false)

	for _, local := range []string{"net-local-a", "net-local-b"} {
		requireNetworkRow(t, queries, local, true)
		requireNetworkTombstone(t, queries, local, false)
	}
}

// TestPruneSwarmNetworksNotIn_TombstoneFailureKeepsTheRow: the delete and its tombstone commit
// together or not at all. A deleted row with no tombstone is exactly the state a delayed worker
// snapshot turns back into a row, so a tombstone that cannot be written must leave the row in
// place.
func TestPruneSwarmNetworksNotIn_TombstoneFailureKeepsTheRow(t *testing.T) {
	t.Parallel()

	sqlDB := dbtest.Open(t)
	queries := seedScopedNetworksIn(t, sqlDB)

	_, err := sqlDB.ExecContext(context.Background(), `
		CREATE TRIGGER refuse_tombstones BEFORE INSERT ON resource_tombstones
		BEGIN SELECT RAISE(ABORT, 'tombstone refused'); END`)
	if err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	err = queries.PruneSwarmNetworksNotIn(context.Background(), []string{"net-overlay-kept"})
	if err == nil {
		t.Fatal("prune must fail when its tombstone cannot be written")
	}

	requireNetworkRow(t, queries, "net-overlay-gone", true)
}

// TestPruneSwarmNetworksNotIn_EmptyKeep: an authoritative list with no networks at all removes
// every swarm-scoped row, and still no local one.
func TestPruneSwarmNetworksNotIn_EmptyKeep(t *testing.T) {
	t.Parallel()

	queries := seedScopedNetworks(t)

	err := queries.PruneSwarmNetworksNotIn(context.Background(), nil)
	if err != nil {
		t.Fatalf("prune swarm networks: %v", err)
	}

	requireNetworkRow(t, queries, "net-overlay-gone", false)
	requireNetworkRow(t, queries, "net-overlay-kept", false)
	requireNetworkRow(t, queries, "net-local-a", true)
	requireNetworkRow(t, queries, "net-local-b", true)
}

// TestPruneLocalNetworksNotIn_LeavesSwarmRows: an agent's own list prunes only its own local rows.
// A swarm-scoped row it last reported survives, because a node lists an overlay only while one of
// its tasks uses it.
func TestPruneLocalNetworksNotIn_LeavesSwarmRows(t *testing.T) {
	t.Parallel()

	queries := seedScopedNetworks(t)

	err := queries.PruneLocalNetworksNotIn(context.Background(), "agent-a", nil)
	if err != nil {
		t.Fatalf("prune local networks: %v", err)
	}

	requireNetworkRow(t, queries, "net-local-a", false)
	requireNetworkTombstone(t, queries, "net-local-a", false)
	requireNetworkRow(t, queries, "net-overlay-gone", true)
	requireNetworkRow(t, queries, "net-local-b", true)
}

// TestDeleteLocalNetwork_OwnerAndScope: a removal deletes only a local network the reporting agent
// owns.
func TestDeleteLocalNetwork_OwnerAndScope(t *testing.T) {
	t.Parallel()

	queries := seedScopedNetworks(t)
	ctx := context.Background()

	for _, attempt := range []struct{ id, agent string }{
		{"net-overlay-gone", "agent-a"}, // swarm-scoped, even though agent-a owns it
		{"net-local-b", "agent-a"},      // someone else's
	} {
		err := queries.DeleteLocalNetwork(ctx, attempt.id, attempt.agent)
		if err != nil {
			t.Fatalf("delete %s as %s: %v", attempt.id, attempt.agent, err)
		}
	}

	requireNetworkRow(t, queries, "net-overlay-gone", true)
	requireNetworkRow(t, queries, "net-local-b", true)

	err := queries.DeleteLocalNetwork(ctx, "net-local-a", "agent-a")
	if err != nil {
		t.Fatalf("delete own local network: %v", err)
	}

	requireNetworkRow(t, queries, "net-local-a", false)
}
