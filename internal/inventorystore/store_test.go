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

package inventorystore_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/inventorystore"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const testAgentID = "agent-1"

// newStore returns a Store over a fresh database holding the agent every record is reported by.
func newStore(t *testing.T) (*inventorystore.Store, *db.Queries) {
	t.Helper()

	queries := dbtest.Queries(t)

	err := queries.InsertAgent(context.Background(), &db.InsertAgentParams{
		AgentID:       testAgentID,
		TokenHash:     "hash",
		Hostname:      "agent-1-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "manager",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	return inventorystore.New(queries), queries
}

// TestUpsertNetwork_TombstonedNetworkIsNotResurrected covers the window a removal opens.
//
// A swarm-scope overlay network is reported by every node, so a snapshot collected before an
// operator removed it can still arrive afterwards. Without the tombstone that snapshot's upsert is
// a plain INSERT and the removed network reappears in the inventory — with a fresh collected_at, so
// staleness pruning would not clear it for a full cycle either. The operator would see a network
// they had just been told was gone.
func TestUpsertNetwork_TombstonedNetworkIsNotResurrected(t *testing.T) {
	t.Parallel()

	store, queries := newStore(t)
	ctx := context.Background()

	const networkID = "net-tombstoned"

	record := func() *wire.NetworkRecord {
		return &wire.NetworkRecord{
			NetworkID:   networkID,
			Name:        "tombstone-net",
			Driver:      "overlay",
			Scope:       "swarm",
			CollectedAt: time.Now().UTC().Format(time.RFC3339),
		}
	}

	err := store.UpsertNetwork(ctx, testAgentID, record())
	if err != nil {
		t.Fatalf("upsert network: %v", err)
	}

	// The removal path: forget the row and tombstone it, exactly as the API handler does.
	row, err := queries.GetNetworkByID(ctx, networkID)
	if err != nil {
		t.Fatalf("get network before removal: %v", err)
	}

	err = queries.ForgetNetwork(ctx, networkID, row.CollectedAt)
	if err != nil {
		t.Fatalf("forget network: %v", err)
	}

	// The delayed record — same network, as a lagging agent would send it.
	err = store.UpsertNetwork(ctx, testAgentID, record())
	if err != nil {
		t.Fatalf("upsert delayed network: %v", err)
	}

	_, err = queries.GetNetworkByID(ctx, networkID)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("network after a delayed upsert: got err %v, want it to stay removed", err)
	}
}

// TestContainerState_UnreadableInspectPreservesStoredState is the guard on the one column whose
// meaning depends on its own previous value.
//
// A container's health verdict and restart counter come from a per-container inspect that can fail
// on its own, and both have a zero value that is also a real reading. A record that could not read
// them says so with StateKnown false, and the store must then keep what is stored: writing the zero
// would blank a genuinely unhealthy container's verdict, and — because restart_count_changed_at is
// stamped whenever the counter is seen to increase — would make the next successful reading look
// like a restart that never happened.
func TestContainerState_UnreadableInspectPreservesStoredState(t *testing.T) {
	t.Parallel()

	store, queries := newStore(t)
	ctx := context.Background()

	upsert := func(rec *wire.ContainerRecord) *db.Container {
		t.Helper()

		rec.ContainerID = "ctr-state"
		rec.Name = "state"
		rec.ImageRef = "nginx:1.27"
		rec.Status = "running"

		_, err := store.UpsertContainer(ctx, testAgentID, rec)
		if err != nil {
			t.Fatalf("upsert container: %v", err)
		}

		cont, err := queries.GetContainerByID(ctx, "ctr-state")
		if err != nil {
			t.Fatalf("get container: %v", err)
		}

		return cont
	}

	cont := upsert(&wire.ContainerRecord{
		HealthStatus: "unhealthy",
		RestartCount: 7,
		StateKnown:   true,
		CollectedAt:  "2026-04-01T00:00:00Z",
	})

	if cont.RestartCount != 7 || cont.HealthStatus.String != "unhealthy" {
		t.Fatalf(
			"measured state: got %d/%q, want 7/unhealthy",
			cont.RestartCount,
			cont.HealthStatus.String,
		)
	}

	stampedAt := cont.RestartCountChangedAt

	// The same container, one cycle later, with the inspect unreadable: no reading at all.
	cont = upsert(&wire.ContainerRecord{CollectedAt: "2026-04-01T00:00:01Z"})

	if cont.RestartCount != 7 {
		t.Errorf("restart_count after an unreadable inspect: got %d, want the stored 7",
			cont.RestartCount)
	}

	if cont.HealthStatus.String != "unhealthy" {
		t.Errorf("health_status after an unreadable inspect: got %q, want the stored unhealthy",
			cont.HealthStatus.String)
	}

	// The reading comes back unchanged, which must not read as a restart.
	cont = upsert(&wire.ContainerRecord{
		HealthStatus: "unhealthy",
		RestartCount: 7,
		StateKnown:   true,
		CollectedAt:  "2026-04-01T00:00:02Z",
	})

	if cont.RestartCountChangedAt != stampedAt {
		t.Errorf(
			"restart_count_changed_at moved to %v from %v: an unreadable inspect invented a restart",
			cont.RestartCountChangedAt,
			stampedAt,
		)
	}
}

// TestUpsertContainer_RepoDigestsRoundTrip pins how a container's repo digests are stored: the full
// list as a JSON array, and none at all as NULL. The column is overwritten, never kept: a later
// reading with no digests, whether nil or an empty list, clears it rather than leaving the earlier
// list to be shown as if it were still true.
func TestUpsertContainer_RepoDigestsRoundTrip(t *testing.T) {
	t.Parallel()

	store, queries := newStore(t)
	ctx := context.Background()

	upsert := func(digests []string) sql.NullString {
		t.Helper()

		_, err := store.UpsertContainer(ctx, testAgentID, &wire.ContainerRecord{
			ContainerID: "ctr-digests",
			Name:        "digests",
			ImageRef:    "nginx:1.27",
			Status:      "running",
			RepoDigests: digests,
		})
		if err != nil {
			t.Fatalf("upsert container: %v", err)
		}

		cont, err := queries.GetContainerByID(ctx, "ctr-digests")
		if err != nil {
			t.Fatalf("get container: %v", err)
		}

		return cont.RepoDigestsJSON
	}

	got := upsert([]string{"nginx@sha256:aaa", "mirror.example/nginx@sha256:aaa"})

	want := `["nginx@sha256:aaa","mirror.example/nginx@sha256:aaa"]`
	if !got.Valid || got.String != want {
		t.Fatalf("populated: got %+v, want %s", got, want)
	}

	got = upsert(nil)
	if got.Valid {
		t.Errorf("nil list after a populated one: got %q, want NULL", got.String)
	}

	upsert([]string{"nginx@sha256:aaa"})

	got = upsert([]string{})
	if got.Valid {
		t.Errorf("empty list after a populated one: got %q, want NULL", got.String)
	}
}

// TestUpsertService_ReportsTransitionsOnlyForRealChanges pins what UpsertService hands back for the
// hub to publish: a transition for a changed update state, and nothing for a repeat or a stale
// write.
func TestUpsertService_ReportsTransitionsOnlyForRealChanges(t *testing.T) {
	t.Parallel()

	store, _ := newStore(t)
	ctx := context.Background()

	upsert := func(state, collectedAt string) inventorystore.ServiceResult {
		t.Helper()

		result, err := store.UpsertService(ctx, testAgentID, &wire.ServiceRecord{
			ServiceID:   "svc-1",
			Name:        "web",
			Mode:        "replicated",
			ImageRef:    "nginx:1",
			UpdateState: state,
			CollectedAt: collectedAt,
		})
		if err != nil {
			t.Fatalf("upsert service: %v", err)
		}

		return result
	}

	cases := []struct {
		name        string
		state       string
		collectedAt string
		want        inventorystore.ServiceResult
	}{
		{name: "new and quiet", state: "", collectedAt: "2026-04-01T00:00:00Z"},
		{
			name: "update starts", state: "updating", collectedAt: "2026-04-01T00:00:01Z",
			want: inventorystore.ServiceResult{Transitioned: true, PreviousUpdateState: ""},
		},
		{
			name: "same state again", state: "updating", collectedAt: "2026-04-01T00:00:02Z",
			want: inventorystore.ServiceResult{PreviousUpdateState: "updating"},
		},
		// A stale write changes nothing, so it reports nothing either.
		{name: "stale write", state: "completed", collectedAt: "2026-03-01T00:00:00Z"},
		{
			name: "update completes", state: "completed", collectedAt: "2026-04-01T00:00:03Z",
			want: inventorystore.ServiceResult{Transitioned: true, PreviousUpdateState: "updating"},
		},
	}

	// Sequential on purpose: each step reads the state the previous one stored.
	for _, tc := range cases {
		got := upsert(tc.state, tc.collectedAt)
		if got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// TestUpsertService_PersistsCreatedAt checks the record's creation time is what lands in the row,
// and that a record without one -- an agent that predates reporting it -- stores NULL, not "".
func TestUpsertService_PersistsCreatedAt(t *testing.T) {
	t.Parallel()

	store, queries := newStore(t)
	ctx := context.Background()

	records := []*wire.ServiceRecord{
		{
			ServiceID: "svc-known", Name: "web", Mode: "replicated", ImageRef: "nginx:1",
			CollectedAt: "2026-05-01T00:00:00Z", CreatedAt: "2026-04-02T09:30:00Z",
		},
		{
			ServiceID: "svc-unknown", Name: "api", Mode: "replicated", ImageRef: "nginx:1",
			CollectedAt: "2026-05-01T00:00:00Z",
		},
	}

	for _, rec := range records {
		_, err := store.UpsertService(ctx, testAgentID, rec)
		if err != nil {
			t.Fatalf("upsert %s: %v", rec.ServiceID, err)
		}
	}

	known, err := queries.GetServiceByID(ctx, "svc-known")
	if err != nil {
		t.Fatalf("get svc-known: %v", err)
	}

	if !known.CreatedAt.Valid || known.CreatedAt.String != "2026-04-02T09:30:00Z" {
		t.Errorf("svc-known CreatedAt = %+v, want 2026-04-02T09:30:00Z", known.CreatedAt)
	}

	unknown, err := queries.GetServiceByID(ctx, "svc-unknown")
	if err != nil {
		t.Fatalf("get svc-unknown: %v", err)
	}

	if unknown.CreatedAt.Valid {
		t.Errorf("svc-unknown CreatedAt = %q, want NULL", unknown.CreatedAt.String)
	}
}

// An older agent reports "replicated_job"; the column is read against the API's spelling, so the
// store has to write that one whichever an agent sent.
func TestUpsertService_StoresJobModesInTheAPISpelling(t *testing.T) {
	t.Parallel()

	store, queries := newStore(t)
	ctx := context.Background()

	for reported, want := range map[string]string{
		"replicated_job": "replicated-job",
		"global_job":     "global-job",
		"replicated-job": "replicated-job",
		"global":         "global",
	} {
		rec := &wire.ServiceRecord{
			ServiceID: "svc-" + reported, Name: reported, Mode: reported, ImageRef: "busybox:1",
			CollectedAt: "2026-05-01T00:00:00Z",
		}

		_, err := store.UpsertService(ctx, testAgentID, rec)
		if err != nil {
			t.Fatalf("upsert %s: %v", reported, err)
		}

		row, err := queries.GetServiceByID(ctx, rec.ServiceID)
		if err != nil {
			t.Fatalf("get %s: %v", rec.ServiceID, err)
		}

		if row.Mode != want {
			t.Errorf("reported %q stored as %q, want %q", reported, row.Mode, want)
		}
	}
}

// TestUpsertNode_ReportsPreviousStatusAndStaleWrites pins what UpsertNode hands back for the hub to
// publish.
func TestUpsertNode_ReportsPreviousStatusAndStaleWrites(t *testing.T) {
	t.Parallel()

	store, _ := newStore(t)
	ctx := context.Background()

	upsert := func(status, collectedAt string) inventorystore.NodeResult {
		t.Helper()

		result, err := store.UpsertNode(ctx, &wire.NodeRecord{
			NodeID:       "node-1",
			Hostname:     "node-1",
			Role:         "worker",
			Availability: "active",
			Status:       status,
			CollectedAt:  collectedAt,
		})
		if err != nil {
			t.Fatalf("upsert node: %v", err)
		}

		return result
	}

	if got := upsert(
		"ready",
		"2026-04-01T00:00:00Z",
	); got != (inventorystore.NodeResult{Written: true}) {
		t.Errorf("new node: got %+v", got)
	}

	want := inventorystore.NodeResult{Written: true, PreviousStatus: "ready"}
	if got := upsert("down", "2026-04-01T00:00:01Z"); got != want {
		t.Errorf("status change: got %+v, want %+v", got, want)
	}

	if got := upsert("ready", "2026-03-01T00:00:00Z"); got.Written {
		t.Errorf("stale write: got %+v, want it skipped", got)
	}
}
