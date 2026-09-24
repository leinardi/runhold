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
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestServiceSnapshot_NonLeaderSnapshotIgnoredForClusterWideKinds exercises the full wire path: a
// manager that does not currently observe itself as Swarm leader (IsLeader=false) must never
// mutate cluster-wide inventory — not even to upsert, let alone prune — see clusterWideKindsStep
// and InventorySnapshotPayload.IsLeader for why no version or cluster-version field can stand in
// for this (SwarmKit's list handlers answer from a local, possibly-stale store.View()).
func TestServiceSnapshot_NonLeaderSnapshotIgnoredForClusterWideKinds(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentA, queries := fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := fixture.dialAgent(t, agentA)

	nonLeader := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:00:00Z",
		IsLeader:    false,
		Services: []wire.ServiceRecord{
			{
				ServiceID:   "svc-non-leader",
				Name:        "svc-non-leader",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     1,
				CollectedAt: "2026-01-01T00:00:00Z",
			},
		},
	}

	writeSnapshot(t, ctx, conn, &nonLeader, "snapshot-non-leader")
	syncSession(t, ctx, agentHub, conn)

	_, err := queries.GetServiceByID(ctx, "svc-non-leader")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf(
			"a non-leader's cluster-wide snapshot must not upsert, got err=%v (want sql.ErrNoRows)",
			err,
		)
	}
}

// TestServiceSnapshot_NewCandidateLeaderCanUpsertButNotYetPrune exercises the grace period a
// brand-new leader claim gets before its absence-based prune decisions are trusted — the scenario
// a real failover produces: an old leader wrote svc-b and is now gone; a new manager takes over
// and dials in claiming IsLeader=true. Its first snapshot may upsert immediately (Raft only
// elects an already-caught-up candidate) but must not prune svc-b just because this one snapshot
// doesn't list it — a single report isn't enough to rule out this specific manager's local
// store.View() simply not being caught up yet (see clusterWideKindsStep). Only once the same
// agent reports a second consecutive cluster-wide snapshot is it confirmed and its absence-based
// prune trusted — including for that same, confirming snapshot.
func TestServiceSnapshot_NewCandidateLeaderCanUpsertButNotYetPrune(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentA, queries := fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// svc-b as if written earlier by a now-departed leader; agentA has never reported anything.
	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-b",
		Name:        "svc-b",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     1,
		CollectedAt: "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("seed svc-b: %v", err)
	}

	conn := fixture.dialAgent(t, agentA)

	// agentA's first-ever cluster-wide snapshot: claims leadership, lists only svc-a. Candidate,
	// streak=1 — not yet confirmed.
	candidate := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:01:00Z",
		IsLeader:    true,
		Services: []wire.ServiceRecord{
			{
				ServiceID:   "svc-a",
				Name:        "svc-a",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     1,
				CollectedAt: "2026-01-01T00:01:00Z",
			},
		},
	}

	writeSnapshot(t, ctx, conn, &candidate, "snapshot-candidate")
	syncSession(t, ctx, fixture.hub, conn)

	waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
		return svc.Version == 1
	}, "svc-a's candidate-round write to land")

	_, err = queries.GetServiceByID(ctx, "svc-b")
	if err != nil {
		t.Fatalf(
			"svc-b must survive an unconfirmed candidate's first absence report: %v", err)
	}

	// Same agent's second consecutive cluster-wide snapshot, still only svc-a: streak reaches the
	// confirm threshold on this call, and this call's own prune decision is now trusted.
	confirmed := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:02:00Z",
		IsLeader:    true,
		Services: []wire.ServiceRecord{
			{
				ServiceID:   "svc-a",
				Name:        "svc-a",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     2,
				CollectedAt: "2026-01-01T00:02:00Z",
			},
		},
	}

	writeSnapshot(t, ctx, conn, &confirmed, "snapshot-confirmed")
	syncSession(t, ctx, fixture.hub, conn)

	waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
		return svc.Version == 2
	}, "svc-a's confirming-round write to land")

	_, err = queries.GetServiceByID(ctx, "svc-b")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("svc-b should now be pruned by the confirmed leader's absence report, got err=%v",
			err)
	}
}

// TestServiceSnapshot_CompetingLeaderClaimRevokesOldAuthority guards the blocker scenario a
// review of the first version of this fix found: agent A is confirmed cluster-wide authority, B
// then claims leadership once and creates a brand-new service X that only B has ever seen (A's
// own view predates X's existence). This must displace AND fence A, AND force-close A's
// connection right there (see decideClusterWideAuthorityLocked): if the connection were left
// open, two of A's own already-in-flight/delayed snapshots (collected before X existed) could
// arrive consecutively afterward and — absent fencing — silently re-earn prune trust and
// permanently tombstone X, which B could then never legitimately restore. Closing the connection
// the moment A is fenced makes that scenario structurally impossible: A has nothing left to send
// on any longer, and its own eventual reconnect starts over unfenced (see
// TestClusterWideAuthority_FencedSessionMustReconnectToRegainAuthority).
func TestServiceSnapshot_CompetingLeaderClaimRevokesOldAuthority(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentA, queries := fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	connA, connB, _ := dialSecondTestAgent(t, ctx, fixture, agentA)

	// A confirms as authority, reporting only the pre-existing svc-old.
	sendServiceSnapshotAt(t, ctx, connA, "svc-old", "", "2020-01-01T00:00:00Z")
	syncSession(t, ctx, fixture.hub, connA)
	waitForServiceField(t, ctx, queries, "svc-old", func(svc *db.Service) bool {
		return svc.CollectedAt == "2020-01-01T00:00:00Z"
	}, "agent A's first snapshot to land")
	sendServiceSnapshotAt(t, ctx, connA, "svc-old", "", "2020-01-01T00:00:01Z")
	syncSession(t, ctx, fixture.hub, connA)
	waitForServiceField(t, ctx, queries, "svc-old", func(svc *db.Service) bool {
		return svc.CollectedAt == "2020-01-01T00:00:01Z"
	}, "agent A's confirming snapshot to land")

	// B claims leadership once and reports a brand-new service X that A has never seen. This
	// displaces AND fences A, and forces A's connection closed.
	sendServiceSnapshotAt(t, ctx, connB, "svc-new-from-b", "", "2021-01-01T00:00:00Z")
	syncSession(t, ctx, fixture.hub, connB)
	waitForServiceField(t, ctx, queries, "svc-new-from-b", func(*db.Service) bool {
		return true
	}, "agent B's new service to land")

	// A's connection must now be dead: any further attempt to send on it fails outright, so its
	// own already-in-flight or delayed snapshots (which this test cannot even construct anymore,
	// since there is no live connection left to send them on) can never reach the hub.
	deadline := time.After(2 * time.Second)

	for {
		writeErr := wsjson.Write(ctx, connA, wire.Envelope{
			Type:    wire.TypeInventorySnapshot,
			ID:      "snapshot-should-fail",
			Payload: json.RawMessage(`{}`),
		})
		if writeErr != nil {
			break
		}

		select {
		case <-deadline:
			t.Fatal("agent A's connection was never force-closed after being displaced by B")
		case <-time.After(20 * time.Millisecond):
		}
	}

	svcOld, err := queries.GetServiceByID(ctx, "svc-old")
	if err != nil {
		t.Fatalf("svc-old must still exist: %v", err)
	}

	if svcOld.Version != 0 {
		t.Errorf("svc-old.version: got %d, want 0 (unchanged)", svcOld.Version)
	}

	_, err = queries.GetServiceByID(ctx, "svc-new-from-b")
	if err != nil {
		t.Fatalf("svc-new-from-b must survive, got err=%v", err)
	}

	tomb, tombErr := queries.GetResourceTombstone(ctx, "service", "svc-new-from-b")
	if tombErr == nil {
		t.Fatalf("svc-new-from-b must not be tombstoned, got %+v", tomb)
	} else if !errors.Is(tombErr, sql.ErrNoRows) {
		t.Fatalf("check tombstone: %v", tombErr)
	}
}

// TestClusterWideAuthority_FencedSessionMustReconnectToRegainAuthority guards the only way back
// for a fenced session: reconnecting. A is displaced and fenced (and force-closed) by B; A
// reconnects — a genuinely new *session, never in the fenced set — and re-earns cluster-wide
// authority the normal way, via two fresh consecutive claims.
func TestClusterWideAuthority_FencedSessionMustReconnectToRegainAuthority(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentA, queries := fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	connA, connB, _ := dialSecondTestAgent(t, ctx, fixture, agentA)

	// Seed svc-b as if from an earlier, already-departed authority.
	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-b",
		Name:        "svc-b",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     1,
		CollectedAt: "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("seed svc-b: %v", err)
	}

	// A's first report.
	sendServiceSnapshotAt(t, ctx, connA, "svc-a", "", "2026-01-01T00:01:00Z")
	syncSession(t, ctx, fixture.hub, connA)
	waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
		return svc.CollectedAt == "2026-01-01T00:01:00Z"
	}, "agent A's first snapshot to land")

	// B claims once, displacing, fencing, and force-closing A's connection.
	sendServiceSnapshotAt(t, ctx, connB, "svc-b-owner-check", "", "2026-01-01T00:02:00Z")
	syncSession(t, ctx, fixture.hub, connB)
	waitForServiceField(t, ctx, queries, "svc-b-owner-check", func(*db.Service) bool {
		return true
	}, "agent B's interleaving snapshot to land")

	// A reconnects: a brand-new session, unfenced, that still needs two fresh consecutive claims.
	deadline := time.After(2 * time.Second)

	for {
		writeErr := wsjson.Write(ctx, connA, wire.Envelope{
			Type:    wire.TypeInventorySnapshot,
			ID:      "snapshot-should-fail",
			Payload: json.RawMessage(`{}`),
		})
		if writeErr != nil {
			break
		}

		select {
		case <-deadline:
			t.Fatal("agent A's connection was never force-closed after being displaced by B")
		case <-time.After(20 * time.Millisecond):
		}
	}

	connA2 := fixture.dialAgent(t, agentA)
	defer connA2.CloseNow()

	sendServiceSnapshotAt(t, ctx, connA2, "svc-a", "", "2026-01-01T00:06:00Z")
	syncSession(t, ctx, fixture.hub, connA2)
	waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
		return svc.CollectedAt == "2026-01-01T00:06:00Z"
	}, "reconnected A's first snapshot to land")

	_, err = queries.GetServiceByID(ctx, "svc-b")
	if err != nil {
		t.Fatalf("svc-b must survive reconnected A's first (unconfirmed) claim: %v", err)
	}

	sendServiceSnapshotAt(t, ctx, connA2, "svc-a", "", "2026-01-01T00:07:00Z")
	syncSession(t, ctx, fixture.hub, connA2)
	waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
		return svc.CollectedAt == "2026-01-01T00:07:00Z"
	}, "reconnected A's confirming snapshot to land")

	_, err = queries.GetServiceByID(ctx, "svc-b")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf(
			"svc-b should now be pruned by reconnected A's fresh confirmation, got err=%v", err)
	}
}

// TestClusterWideAuthority_FenceSurvivesDisplacingClaimantDeparture guards the blocker a review
// found: A is confirmed leader; B's claim displaces, fences, and force-closes A. If B itself then
// demotes or disconnects — its controller connection blipping does NOT mean B stopped being the
// real Swarm leader — that must NOT resurrect A's old (already-dead) connection or otherwise
// un-fence it: fencing is permanent per session and is never released as a side effect of a
// *different* session's departure (see clusterAuthorityFenced and
// decideClusterWideAuthorityLocked). A's only way back is its own reconnect, exercised here too.
func TestClusterWideAuthority_FenceSurvivesDisplacingClaimantDeparture(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		departB func(t *testing.T, ctx context.Context, agentHub *hub.Hub, connB *websocket.Conn, agentB string)
	}{
		{
			name: "demotes",
			departB: func(t *testing.T, ctx context.Context, agentHub *hub.Hub, connB *websocket.Conn, _ string) {
				t.Helper()

				bDemoted := wire.InventorySnapshotPayload{
					Kinds:       []wire.InventoryKind{wire.KindService},
					CollectedAt: "2026-01-01T00:01:01Z",
					IsLeader:    false,
					Services:    []wire.ServiceRecord{},
				}

				rawPayload, marshalErr := json.Marshal(bDemoted)
				if marshalErr != nil {
					panic(marshalErr) // test data; cannot fail
				}

				_ = wsjson.Write(ctx, connB, wire.Envelope{
					Type:    wire.TypeInventorySnapshot,
					ID:      "snapshot-b-demoted",
					Payload: rawPayload,
				})

				syncSession(t, ctx, agentHub, connB)
			},
		},
		{
			name: "disconnects",
			departB: func(t *testing.T, _ context.Context, agentHub *hub.Hub, connB *websocket.Conn, agentB string) {
				t.Helper()

				connB.CloseNow()
				waitSessionGone(t, agentHub, agentB)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fixture := setupHubServer(t, hubServerOptions{})
			agentHub, agentA, queries := fixture.hub, fixture.agentID, fixture.queries

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			connA, connB, agentB := dialSecondTestAgent(t, ctx, fixture, agentA)

			// A confirms as authority.
			sendServiceSnapshotAt(t, ctx, connA, "svc-a", "", "2026-01-01T00:00:00Z")
			syncSession(t, ctx, fixture.hub, connA)
			waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
				return svc.CollectedAt == "2026-01-01T00:00:00Z"
			}, "agent A's first snapshot to land")
			sendServiceSnapshotAt(t, ctx, connA, "svc-a", "", "2026-01-01T00:00:01Z")
			syncSession(t, ctx, fixture.hub, connA)
			waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
				return svc.CollectedAt == "2026-01-01T00:00:01Z"
			}, "agent A's confirming snapshot to land")

			// Seed svc-old, as if written by whichever authority holds it once B displaces A.
			err := queries.UpsertService(ctx, &db.UpsertServiceParams{
				ServiceID:   "svc-old",
				Name:        "svc-old",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     1,
				CollectedAt: "2026-01-01T00:00:02Z",
			})
			if err != nil {
				t.Fatalf("seed svc-old: %v", err)
			}

			// B's claim displaces, fences, and force-closes A.
			sendServiceSnapshotAt(t, ctx, connB, "svc-b", "", "2026-01-01T00:01:00Z")
			syncSession(t, ctx, fixture.hub, connB)
			waitForServiceField(t, ctx, queries, "svc-b", func(*db.Service) bool {
				return true
			}, "agent B's snapshot to land")

			// A's connection is already dead at this point.
			assertConnDead(t, ctx, connA)

			// B departs (either way) — this must not affect A's fence, since B's own departure
			// says nothing about A's eligibility.
			tc.departB(t, ctx, agentHub, connB, agentB)

			// svc-old and svc-b must be unaffected by any of this: nothing has been able to
			// mutate cluster-wide inventory since A was displaced.
			svcOld, err := queries.GetServiceByID(ctx, "svc-old")
			if err != nil {
				t.Fatalf("svc-old must survive B's departure: %v", err)
			}

			if svcOld.Version != 1 {
				t.Errorf("svc-old.version: got %d, want 1 (unchanged)", svcOld.Version)
			}

			_, err = queries.GetServiceByID(ctx, "svc-b")
			if err != nil {
				t.Fatalf("svc-b must survive B's own departure: %v", err)
			}

			// A's only way back is reconnecting — a fresh session, needing two fresh consecutive
			// claims like any other new candidate.
			connA2 := fixture.dialAgent(t, agentA)
			defer connA2.CloseNow()

			sendServiceSnapshotAt(t, ctx, connA2, "svc-a", "", "2026-01-01T00:02:00Z")
			syncSession(t, ctx, fixture.hub, connA2)
			waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
				return svc.CollectedAt == "2026-01-01T00:02:00Z"
			}, "reconnected A's first snapshot to land")

			_, err = queries.GetServiceByID(ctx, "svc-old")
			if err != nil {
				t.Fatalf(
					"svc-old must survive reconnected A's first (unconfirmed) claim: %v", err)
			}

			sendServiceSnapshotAt(t, ctx, connA2, "svc-a", "", "2026-01-01T00:03:00Z")
			syncSession(t, ctx, fixture.hub, connA2)
			waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
				return svc.CollectedAt == "2026-01-01T00:03:00Z"
			}, "reconnected A's confirming snapshot to land")

			_, err = queries.GetServiceByID(ctx, "svc-old")
			if !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf(
					"svc-old should now be pruned by reconnected A's fresh confirmation, got err=%v",
					err,
				)
			}
		})
	}
}

// assertConnDead confirms conn's underlying connection no longer accepts writes — used to prove a
// session was force-closed (see decideClusterWideAuthorityLocked's fencing branch) without
// depending on the exact error string a given websocket implementation returns.
func assertConnDead(t *testing.T, ctx context.Context, conn *websocket.Conn) {
	t.Helper()

	deadline := time.After(2 * time.Second)

	for {
		writeErr := wsjson.Write(ctx, conn, wire.Envelope{
			Type:    wire.TypeInventorySnapshot,
			ID:      "snapshot-should-fail",
			Payload: json.RawMessage(`{}`),
		})
		if writeErr != nil {
			return
		}

		select {
		case <-deadline:
			t.Fatal("connection was never force-closed")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// TestClusterWideAuthority_ReconnectDoesNotResumeOldStreak guards that authority is bound to the
// specific session, not the agent ID: a disconnect and reconnect under the same agent ID must not
// let the new session inherit the old one's accumulated confirm streak, since the old session's
// trust says nothing about whether the new connection has actually re-observed the cluster
// consistently.
func TestClusterWideAuthority_ReconnectDoesNotResumeOldStreak(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID, queries := fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	firstConn := fixture.dialAgent(t, agentID)

	// firstConn's own two confirming snapshots include svc-old throughout, so its own
	// confirmation (which is itself authoritative to prune — see
	// decideClusterWideAuthorityLocked) never has cause to touch it. Only the *reconnected*
	// session's report will omit it, which is the scenario under test.
	svcOldRecord := wire.ServiceRecord{
		ServiceID:   "svc-old",
		Name:        "svc-old",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     1,
		CollectedAt: "2026-01-01T00:00:00Z",
	}

	first1 := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:01:00Z",
		IsLeader:    true,
		Services: []wire.ServiceRecord{svcOldRecord, {
			ServiceID:   "svc-x",
			Name:        "svc-x",
			Mode:        "replicated",
			ImageRef:    "nginx:latest",
			Version:     1,
			CollectedAt: "2026-01-01T00:01:00Z",
		}},
	}

	writeSnapshot(t, ctx, firstConn, &first1, "snapshot-first-1")
	syncSession(t, ctx, fixture.hub, firstConn)
	waitForServiceField(t, ctx, queries, "svc-x", func(svc *db.Service) bool {
		return svc.CollectedAt == "2026-01-01T00:01:00Z"
	}, "first session's first snapshot to land")

	first2 := first1
	first2.CollectedAt = "2026-01-01T00:02:00Z"
	first2.Services = []wire.ServiceRecord{svcOldRecord, {
		ServiceID:   "svc-x",
		Name:        "svc-x",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     2,
		CollectedAt: "2026-01-01T00:02:00Z",
	}}

	writeSnapshot(t, ctx, firstConn, &first2, "snapshot-first-2")
	syncSession(t, ctx, fixture.hub, firstConn)
	waitForServiceField(t, ctx, queries, "svc-x", func(svc *db.Service) bool {
		return svc.Version == 2
	}, "first session's confirming snapshot to land")

	_, err := queries.GetServiceByID(ctx, "svc-old")
	if err != nil {
		t.Fatalf("svc-old must still exist after firstConn's own confirmation: %v", err)
	}

	firstConn.CloseNow()
	waitSessionGone(t, agentHub, agentID) // the authority revoke happens with the unregister

	secondConn := fixture.dialAgent(t, agentID)
	defer secondConn.CloseNow()

	// The reconnected session's first report, omitting svc-old, must not be trusted to prune it —
	// it is a brand-new session with no accumulated streak, even though it shares agentID with a
	// session that was previously confirmed.
	notYetConfirmed := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:03:00Z",
		IsLeader:    true,
		Services: []wire.ServiceRecord{
			{
				ServiceID:   "svc-x",
				Name:        "svc-x",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     2,
				CollectedAt: "2026-01-01T00:03:00Z",
			},
		},
	}

	writeSnapshot(t, ctx, secondConn, &notYetConfirmed, "snapshot-reconnect-1")
	syncSession(t, ctx, fixture.hub, secondConn)

	waitForServiceField(t, ctx, queries, "svc-x", func(svc *db.Service) bool {
		return svc.Version == 2
	}, "reconnected session's first update to land")

	_, err = queries.GetServiceByID(ctx, "svc-old")
	if err != nil {
		t.Fatalf(
			"svc-old must survive the reconnected session's first (unconfirmed) report: %v", err)
	}

	// A second consecutive report from the same (reconnected) session confirms it fresh.
	confirmed := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:04:00Z",
		IsLeader:    true,
		Services: []wire.ServiceRecord{
			{
				ServiceID:   "svc-x",
				Name:        "svc-x",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     3,
				CollectedAt: "2026-01-01T00:04:00Z",
			},
		},
	}

	writeSnapshot(t, ctx, secondConn, &confirmed, "snapshot-reconnect-2")
	syncSession(t, ctx, fixture.hub, secondConn)

	waitForServiceField(t, ctx, queries, "svc-x", func(svc *db.Service) bool {
		return svc.Version == 3
	}, "reconnected session's second update to land")

	_, err = queries.GetServiceByID(ctx, "svc-old")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf(
			"svc-old should now be pruned by the reconnected session's own confirmation, got err=%v",
			err,
		)
	}
}

// TestFullSnapshot_OneEnvelopeConfirmsAtMostOnce guards the blocker a review found: a single full
// snapshot declares service, config, AND secret in one envelope. If authority were decided
// separately per kind, the service kind's decision would advance the streak to 1, the config
// kind's to 2 (reaching the confirm threshold and pruning), and the secret kind's to 3 (also
// pruning) — all within this agent's first-ever message, defeating the two-envelope confirmation
// requirement entirely. Authority must be decided exactly once per envelope and reused for all
// three kinds, so a lone full snapshot can only ever count as ONE confirmation step.
func TestFullSnapshot_OneEnvelopeConfirmsAtMostOnce(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID, queries := fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Pre-existing config/secret, as if from an earlier authoritative source.
	err := queries.UpsertConfig(ctx, &db.UpsertConfigParams{
		ConfigID:    "cfg-old",
		Name:        "cfg-old",
		CollectedAt: "2026-01-01T00:00:00Z",
		Version:     1,
	})
	if err != nil {
		t.Fatalf("seed cfg-old: %v", err)
	}

	err = queries.UpsertSecret(ctx, &db.UpsertSecretParams{
		SecretID:    "sec-old",
		Name:        "sec-old",
		CollectedAt: "2026-01-01T00:00:00Z",
		Version:     1,
	})
	if err != nil {
		t.Fatalf("seed sec-old: %v", err)
	}

	conn := fixture.dialAgent(t, agentID)

	fullSnapshot := func(collectedAt string) *wire.InventorySnapshotPayload {
		return &wire.InventorySnapshotPayload{
			Kinds: []wire.InventoryKind{
				wire.KindService,
				wire.KindConfig,
				wire.KindSecret,
			},
			CollectedAt: collectedAt,
			IsLeader:    true,
			// Explicit, non-nil empty arrays: a legitimate report that every one of them was
			// removed, distinct from an omitted/null array (which the hub now rejects outright —
			// see validateClusterWideArraysPresent). cfg-old/sec-old must survive unless and
			// until two SEPARATE envelopes confirm this agent as authority.
			Services: []wire.ServiceRecord{},
			Configs:  []wire.ConfigRecord{},
			Secrets:  []wire.SecretRecord{},
		}
	}

	writeSnapshot(t, ctx, conn, fullSnapshot("2026-01-01T00:01:00Z"), "snapshot-1")
	syncSession(t, ctx, agentHub, conn)

	_, err = queries.GetConfigByID(ctx, "cfg-old")
	if err != nil {
		t.Fatalf("cfg-old must survive a single envelope's report, got err=%v", err)
	}

	_, err = queries.GetSecretByID(ctx, "sec-old")
	if err != nil {
		t.Fatalf("sec-old must survive a single envelope's report, got err=%v", err)
	}

	// A second, separate envelope reaches the confirm threshold; now pruning is trusted.
	writeSnapshot(t, ctx, conn, fullSnapshot("2026-01-01T00:02:00Z"), "snapshot-2")
	syncSession(t, ctx, agentHub, conn)

	_, err = queries.GetConfigByID(ctx, "cfg-old")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("cfg-old should now be pruned by the second envelope's confirmation, got err=%v",
			err)
	}

	_, err = queries.GetSecretByID(ctx, "sec-old")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("sec-old should now be pruned by the second envelope's confirmation, got err=%v",
			err)
	}
}

// TestSnapshot_StaleFollowerServiceDoesNotBreakTaskFKScrub guards the fix for a bug where the
// tasks step's FK scrub trusted raw payload.Services rather than what was actually persisted: a
// non-leader (or not-yet-confirmed) snapshot's service records are rejected outright (never
// upserted), but if the tasks step still treated them as "known" because they were merely present
// in the payload, a task referencing one of them would violate the tasks.service_id FK and abort
// the rest of the snapshot's processing (containers, networks, volumes — everything after the
// tasks step in snapshotSteps). The scrub must be checked against the database's actual state.
func TestSnapshot_StaleFollowerServiceDoesNotBreakTaskFKScrub(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID, queries := fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := fixture.dialAgent(t, agentID)

	// This agent has never claimed leadership (IsLeader=false): its service record for
	// "svc-stale" is rejected outright, so the row is never created. The same envelope also
	// reports a new task referencing that same, never-persisted service ID, plus a container —
	// both of which must still be recorded rather than the whole snapshot aborting on an FK
	// violation.
	payload := wire.InventorySnapshotPayload{
		Kinds: []wire.InventoryKind{
			wire.KindService,
			wire.KindTask,
			wire.KindNode,
			wire.KindContainer,
		},
		CollectedAt: "2026-01-01T00:00:00Z",
		IsLeader:    false,
		Services: []wire.ServiceRecord{
			{
				ServiceID:   "svc-stale",
				Name:        "svc-stale",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     1,
				CollectedAt: "2026-01-01T00:00:00Z",
			},
		},
		Tasks: []wire.TaskRecord{
			{
				TaskID:       "task-stale-follower",
				ServiceID:    "svc-stale",
				CurrentState: "running",
				DesiredState: "running",
				ImageRef:     "nginx:latest",
				CollectedAt:  "2026-01-01T00:00:00Z",
			},
		},
		Containers: []wire.ContainerRecord{
			{
				ContainerID: "container-after-tasks-step",
				Name:        "container-after-tasks-step",
				ImageRef:    "nginx:latest",
				Status:      "running",
				CollectedAt: "2026-01-01T00:00:00Z",
			},
		},
	}

	writeSnapshot(t, ctx, conn, &payload, "snapshot-stale-follower")
	syncSession(t, ctx, agentHub, conn)

	_, err := queries.GetServiceByID(ctx, "svc-stale")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("svc-stale must never be persisted (non-leader report), got err=%v", err)
	}

	task, err := queries.GetTaskByID(ctx, "task-stale-follower")
	if err != nil {
		t.Fatalf(
			"task-stale-follower must still be recorded (with its dangling FK scrubbed), got err=%v",
			err,
		)
	}

	if task.ServiceID.Valid {
		t.Errorf(
			"task-stale-follower.service_id: got %q, want scrubbed to NULL (svc-stale was never persisted)",
			task.ServiceID.String,
		)
	}

	// The steps after tasks (containers) must still have run — this is what a snapshot-aborting
	// FK violation would have prevented.
	_, err = queries.GetContainerByID(ctx, "container-after-tasks-step")
	if err != nil {
		t.Fatalf(
			"container-after-tasks-step must be recorded (snapshot must not abort at the tasks step): %v",
			err,
		)
	}
}

// TestSnapshot_UndeclaredKindsCannotBypassClusterWideAuthority guards a bypass a review found: a
// non-leader agent (IsLeader=false) that declares only wire.KindTask in Kinds — omitting
// service/config/secret entirely — while still populating Services/Configs/Secrets records must
// not have them upserted anyway. clusterWideKindsStep used to skip the authority decision
// whenever Kinds didn't declare a cluster-wide kind (reasoning that "a snapshot that doesn't
// carry the kind can't affect leader state"), which also meant it defaulted canUpsert=true
// unconditionally — a real agent always keeps Kinds in sync with what it populates
// (collector.go), so this only ever mattered for a non-leader (or malicious) sender omitting
// Kinds specifically to bypass leader gating on its cluster-wide records. Authority must be
// decided whenever the records are present, regardless of what Kinds claims.
func TestSnapshot_UndeclaredKindsCannotBypassClusterWideAuthority(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID, queries := fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := fixture.dialAgent(t, agentID)

	payload := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindTask},
		CollectedAt: "2026-01-01T00:00:00Z",
		IsLeader:    false,
		Services: []wire.ServiceRecord{
			{
				ServiceID:   "svc-smuggled",
				Name:        "svc-smuggled",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     1,
				CollectedAt: "2026-01-01T00:00:00Z",
			},
		},
		Configs: []wire.ConfigRecord{
			{
				ConfigID:    "cfg-smuggled",
				Name:        "cfg-smuggled",
				CollectedAt: "2026-01-01T00:00:00Z",
				Version:     1,
			},
		},
		Secrets: []wire.SecretRecord{
			{
				SecretID:    "sec-smuggled",
				Name:        "sec-smuggled",
				CollectedAt: "2026-01-01T00:00:00Z",
				Version:     1,
			},
		},
	}

	writeSnapshot(t, ctx, conn, &payload, "snapshot-undeclared-kinds")
	syncSession(t, ctx, agentHub, conn)

	_, err := queries.GetServiceByID(ctx, "svc-smuggled")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf(
			"svc-smuggled must not be upserted: a non-leader can't bypass authority by omitting"+
				" its kind from Kinds, got err=%v", err)
	}

	_, err = queries.GetConfigByID(ctx, "cfg-smuggled")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("cfg-smuggled must not be upserted via the same bypass, got err=%v", err)
	}

	_, err = queries.GetSecretByID(ctx, "sec-smuggled")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("sec-smuggled must not be upserted via the same bypass, got err=%v", err)
	}
}

// assertMalformedSnapshotDoesNotCountTowardAuthority seeds svc-seeded, sends a malformed envelope
// via sendMalformed, then proves that envelope was rejected outright rather than merely upserting
// nothing: a single well-formed envelope alone can never prune anything (the confirm threshold
// requires two), so testing only "svc-seeded survives one malformed envelope" would pass even
// without validation — it would pass for the same reason ANY unconfirmed first message can't
// prune. This instead sends the malformed envelope, then a first VALID one (asserting survival —
// if the malformed one had wrongly counted toward the streak, this valid one would be the
// CONFIRMING second and would prune), then a second VALID one (asserting the row IS now pruned —
// proving the guard doesn't block authority forever either, only the malformed input itself).
func assertMalformedSnapshotDoesNotCountTowardAuthority(
	t *testing.T,
	ctx context.Context,
	agentHub *hub.Hub,
	conn *websocket.Conn,
	queries *db.Queries,
	sendMalformed func(),
) {
	t.Helper()

	const serviceID = "svc-seeded"

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   serviceID,
		Name:        serviceID,
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     1,
		CollectedAt: "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("seed %s: %v", serviceID, err)
	}

	sendMalformed()

	valid1 := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:01:00Z",
		IsLeader:    true,
		Services:    []wire.ServiceRecord{},
	}
	writeSnapshot(t, ctx, conn, &valid1, "snapshot-valid-1")
	syncSession(t, ctx, agentHub, conn)

	svc, err := queries.GetServiceByID(ctx, serviceID)
	if err != nil {
		t.Fatalf(
			"%s must survive the first valid envelope — the malformed one sent before it must"+
				" not have counted toward the confirm streak, got err=%v", serviceID, err)
	}

	if svc.Version != 1 {
		t.Errorf("%s.version: got %d, want 1 (unchanged) — the malformed envelope must not have"+
			" upserted anything either", serviceID, svc.Version)
	}

	valid2 := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:02:00Z",
		IsLeader:    true,
		Services:    []wire.ServiceRecord{},
	}
	writeSnapshot(t, ctx, conn, &valid2, "snapshot-valid-2")
	syncSession(t, ctx, agentHub, conn)

	_, err = queries.GetServiceByID(ctx, serviceID)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf(
			"%s should now be pruned by the second valid envelope's confirmation (proving normal"+
				" authority progression still works, and was only ever blocked by the malformed"+
				" input itself), got err=%v", serviceID, err)
	}
}

// TestSnapshot_MissingCollectedAtRejectedWithoutPruning guards handleInventorySnapshot's
// collectedAt validation directly: an empty collectedAt must reject the whole snapshot rather
// than being silently accepted as some default ordering value — and, critically, must not count
// toward the cluster-wide confirm streak either (see
// assertMalformedSnapshotDoesNotCountTowardAuthority).
func TestSnapshot_MissingCollectedAtRejectedWithoutPruning(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID, queries := fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := fixture.dialAgent(t, agentID)

	assertMalformedSnapshotDoesNotCountTowardAuthority(t, ctx, agentHub, conn, queries, func() {
		payload := wire.InventorySnapshotPayload{
			Kinds:       []wire.InventoryKind{wire.KindService},
			CollectedAt: "",
			IsLeader:    true,
			Services:    []wire.ServiceRecord{},
		}
		writeSnapshot(t, ctx, conn, &payload, "snapshot-missing-collected-at")
		syncSession(t, ctx, fixture.hub, conn)
	})
}

// TestSnapshot_InvalidCollectedAtRejectedWithoutPruning is
// TestSnapshot_MissingCollectedAtRejectedWithoutPruning's counterpart for a non-empty but
// non-RFC-3339 collectedAt (e.g. a truncated or garbled timestamp) — the same rejection must
// apply, not just to the empty-string case.
func TestSnapshot_InvalidCollectedAtRejectedWithoutPruning(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID, queries := fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := fixture.dialAgent(t, agentID)

	assertMalformedSnapshotDoesNotCountTowardAuthority(t, ctx, agentHub, conn, queries, func() {
		payload := wire.InventorySnapshotPayload{
			Kinds:       []wire.InventoryKind{wire.KindService},
			CollectedAt: "not-a-real-timestamp",
			IsLeader:    true,
			Services:    []wire.ServiceRecord{},
		}
		writeSnapshot(t, ctx, conn, &payload, "snapshot-invalid-collected-at")
		syncSession(t, ctx, fixture.hub, conn)
	})
}

// TestSnapshot_NullClusterWideArrayRejectedWithoutPruning guards
// validateClusterWideArraysPresent's null-array branch directly: Kinds declares "service"
// authoritative but Services is left as its Go zero value (nil), which encoding/json serializes
// as an explicit JSON null rather than omitting the key. The whole snapshot must be rejected —
// including not counting toward the confirm streak — rather than being treated as
// "authoritatively confirmed gone".
func TestSnapshot_NullClusterWideArrayRejectedWithoutPruning(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID, queries := fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := fixture.dialAgent(t, agentID)

	assertMalformedSnapshotDoesNotCountTowardAuthority(t, ctx, agentHub, conn, queries, func() {
		payload := wire.InventorySnapshotPayload{
			Kinds:       []wire.InventoryKind{wire.KindService},
			CollectedAt: "2026-01-01T00:00:30Z",
			IsLeader:    true,
			// Services deliberately left nil, not []wire.ServiceRecord{} — encoding/json
			// serializes a nil slice as an explicit JSON null.
		}

		rawPayload, marshalErr := json.Marshal(payload)
		if marshalErr != nil {
			t.Fatalf("marshal snapshot: %v", marshalErr)
		}

		if !strings.Contains(string(rawPayload), `"services":null`) {
			t.Fatalf(
				"test precondition failed: expected the marshaled payload to contain"+
					` "services":null, got %s`, rawPayload)
		}

		writeSnapshot(t, ctx, conn, &payload, "snapshot-null-services")
		syncSession(t, ctx, fixture.hub, conn)
	})
}

// TestSnapshot_OmittedClusterWideArrayRejectedWithoutPruning guards
// validateClusterWideArraysPresent's entirely-missing-key branch, distinct from the explicit-null
// case above: a hand-built raw envelope declares "service" authoritative in kinds but never
// includes a "services" key in the JSON object at all (not reachable via a normal
// wire.InventorySnapshotPayload{} struct literal, since encoding/json always emits the key for
// that field — this is what a genuinely malformed or hand-crafted malicious message looks like).
// Must be rejected outright, including not counting toward the confirm streak.
func TestSnapshot_OmittedClusterWideArrayRejectedWithoutPruning(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID, queries := fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := fixture.dialAgent(t, agentID)

	assertMalformedSnapshotDoesNotCountTowardAuthority(t, ctx, agentHub, conn, queries, func() {
		// No "services" key at all, even though kinds declares "service" authoritative.
		rawPayload := json.RawMessage(
			`{"collectedAt":"2026-01-01T00:00:30Z","isLeader":true,"kinds":["service"]}`,
		)

		writeErr := wsjson.Write(ctx, conn, wire.Envelope{
			Type:    wire.TypeInventorySnapshot,
			ID:      "snapshot-omitted-services",
			Payload: rawPayload,
		})
		if writeErr != nil {
			t.Fatalf("write snapshot: %v", writeErr)
		}
	})
}
