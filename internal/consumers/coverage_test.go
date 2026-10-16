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

package consumers_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

func TestProject_UnusedResourceIsSafeWhenCovered(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-idle", "idle", agentA)

	got := w.project().Networks["net-idle"]

	if got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("safeToRemove: got %q (%s), want %q",
			got.SafeToRemove, got.UnknownReason, consumers.SafetySafe)
	}

	if len(got.UsedBy) != 0 {
		t.Errorf("usedBy: got %+v, want empty", got.UsedBy)
	}
}

func TestProject_ContainerAttachmentMakesNetworkInUse(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-used", "frontend", agentA)
	w.addContainer("ctr-1", "web", agentA,
		[]wire.ObjectRef{{ID: "net-used", Name: "frontend"}}, nil)

	got := w.project().Networks["net-used"]

	if got.SafeToRemove != consumers.SafetyInUse {
		t.Fatalf("safeToRemove: got %q, want %q", got.SafeToRemove, consumers.SafetyInUse)
	}

	if len(got.UsedBy) != 1 ||
		got.UsedBy[0].Type != consumers.ConsumerContainer ||
		got.UsedBy[0].ID != "ctr-1" {
		t.Errorf("usedBy: got %+v", got.UsedBy)
	}
}

// TestProject_StoppedContainerStillConsumes: a container's mere existence is the evidence, not its
// status. A stopped container still holds its attachment and would break if the network vanished.
func TestProject_StoppedContainerStillConsumes(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-stopped", "frontend", agentA)
	w.addContainer("ctr-stopped", "web", agentA,
		[]wire.ObjectRef{{ID: "net-stopped"}}, nil)

	err := w.queries.UpsertContainer(w.ctx, &db.UpsertContainerParams{
		ContainerID:  "ctr-stopped",
		AgentID:      sql.NullString{String: agentA, Valid: true},
		Name:         "web",
		ImageRef:     "nginx:1.27",
		Status:       "exited",
		CollectedAt:  w.now.Format(time.RFC3339),
		NetworksJSON: mustJSON(t, []wire.ObjectRef{{ID: "net-stopped"}}),
		MountsJSON:   mustJSON(t, []wire.MountRef{}),
	})
	if err != nil {
		t.Fatalf("upsert stopped container: %v", err)
	}

	if got := w.project().Networks["net-stopped"]; got.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("a stopped container still consumes: got %q", got.SafeToRemove)
	}
}

// TestProject_ScaledToZeroServiceStillHoldsConfigAndSecret is the case the whole declared-evidence
// half exists for: a service with no running task still owns its configs and secrets, and removing
// them would break it the moment it scales up.
func TestProject_ScaledToZeroServiceStillHoldsConfigAndSecret(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.sessions.Authority = agentA
	w.addConfig("cfg-1", "nginx-conf")
	w.addSecret("sec-1", "db-password")
	w.addService("svc-zero", "zero", nil,
		[]wire.ObjectRef{{ID: "cfg-1", Name: "nginx-conf"}},
		[]wire.ObjectRef{{ID: "sec-1", Name: "db-password"}})
	w.scaleToZero("svc-zero")

	projection := w.project()

	if got := projection.Configs["cfg-1"]; got.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("config: got %q (%s), want in-use", got.SafeToRemove, got.UnknownReason)
	}

	if got := projection.Secrets["sec-1"]; got.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("secret: got %q (%s), want in-use", got.SafeToRemove, got.UnknownReason)
	}
}

// TestProject_TombstonedServiceDoesNotSustainInUse: a resource is not in use by a service the
// controller has authoritatively concluded no longer exists.
func TestProject_TombstonedServiceDoesNotSustainInUse(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.sessions.Authority = agentA
	w.addConfig("cfg-ghost", "ghost-conf")
	w.addService("svc-ghost", "ghost", nil,
		[]wire.ObjectRef{{ID: "cfg-ghost"}}, nil)

	w.tombstoneService("svc-ghost")

	got := w.project().Configs["cfg-ghost"]

	if got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("a tombstoned service must not sustain in-use: got %q (%+v)",
			got.SafeToRemove, got.UsedBy)
	}
}

// TestProject_TaskContainerCountsAsItsService: a Swarm task's container and the service it runs
// for are one workload, so the network both of them use lists the service once rather than the
// service and its task. An orphaned task container — its service unknown or tombstoned — still
// holds the network, and stays a container consumer. Either way the network is in use.
func TestProject_TaskContainerCountsAsItsService(t *testing.T) {
	cases := []struct {
		name string
		// arrange adds the service the task container names, or does not.
		arrange  func(w *world)
		wantType consumers.ConsumerType
		wantID   string
	}{
		{
			name: "a live service",
			arrange: func(w *world) {
				w.addService("svc-web", "web", []wire.ObjectRef{{ID: "net-app"}}, nil, nil)
			},
			wantType: consumers.ConsumerService,
			wantID:   "svc-web",
		},
		{
			name:     "a service never seen",
			arrange:  func(*world) {},
			wantType: consumers.ConsumerContainer,
			wantID:   "task-web-1",
		},
		{
			name: "a tombstoned service",
			arrange: func(w *world) {
				w.addService("svc-web", "web", []wire.ObjectRef{{ID: "net-app"}}, nil, nil)
				w.tombstoneService("svc-web")
			},
			wantType: consumers.ConsumerContainer,
			wantID:   "task-web-1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := fullyCoveredSingleHost(t)
			w.sessions.Authority = agentA
			w.addNetwork("net-app", "app", agentA)
			w.addTaskContainer("task-web-1", "svc-web", []wire.ObjectRef{{ID: "net-app"}})
			tc.arrange(w)

			got := w.project().Networks["net-app"]

			if got.SafeToRemove != consumers.SafetyInUse {
				t.Errorf("safety = %q (%s), want in-use", got.SafeToRemove, got.UnknownReason)
			}

			if len(got.UsedBy) != 1 || got.UsedBy[0].Type != tc.wantType ||
				got.UsedBy[0].ID != tc.wantID {
				t.Errorf("used by = %+v, want only %s %q", got.UsedBy, tc.wantType, tc.wantID)
			}
		})
	}
}

func TestProject_OfflineAgentYieldsUnknown(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-offline", "idle", agentA)

	err := w.queries.UpdateAgentStatus(w.ctx, db.UpdateAgentStatusParams{
		AgentID: agentA, Status: "offline",
	})
	if err != nil {
		t.Fatalf("set offline: %v", err)
	}

	if got := w.project().Networks["net-offline"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("offline agent: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_DegradedAgentYieldsUnknown: degraded is reachable over the transport but cannot reach
// Docker, so its inventory is stale by definition and cannot satisfy coverage.
func TestProject_DegradedAgentYieldsUnknown(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-degraded", "idle", agentA)

	err := w.queries.UpdateAgentStatus(w.ctx, db.UpdateAgentStatusParams{
		AgentID: agentA, Status: "degraded",
	})
	if err != nil {
		t.Fatalf("set degraded: %v", err)
	}

	if got := w.project().Networks["net-degraded"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("degraded agent: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_ReconnectInvalidatesCoverage: a coverage row from a superseded connection is never
// current, however recent its collected_at.
func TestProject_ReconnectInvalidatesCoverage(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-reconnect", "idle", agentA)

	// The agent reconnected: the hub minted a new session, and the stored rows name the old one.
	w.sessions.Current[agentA] = sessB

	if got := w.project().Networks["net-reconnect"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("after reconnect: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_NoLiveSessionYieldsUnknown: no session at all fails the same clause a superseded one
// does, which is the fail-closed direction.
func TestProject_NoLiveSessionYieldsUnknown(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-nosession", "idle", agentA)
	delete(w.sessions.Current, agentA)

	if got := w.project().Networks["net-nosession"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("no live session: got %q, want unknown", got.SafeToRemove)
	}
}

func TestProject_StaleCoverageYieldsUnknown(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindVolume)
	w.coverStale(agentA, sessA, wire.KindContainer)
	w.addNetwork("net-stale", "idle", agentA)

	if got := w.project().Networks["net-stale"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("stale container coverage: got %q, want unknown", got.SafeToRemove)
	}
}

func TestProject_IncompleteCoverageYieldsUnknown(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindVolume)
	w.coverIncomplete(agentA, sessA, wire.KindContainer)
	w.addNetwork("net-incomplete", "idle", agentA)

	if got := w.project().Networks["net-incomplete"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("incomplete container coverage: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_FailedCoverageFlipsInUseToUnknown is the milestone's own acceptance case: a container
// attached to a network makes it in-use, and stopping that container's agent flips it to unknown.
// Coverage gates the verdict outright — a retained attachment row under failed coverage is "this
// was attached when we last heard", not "this is attached".
func TestProject_FailedCoverageFlipsInUseToUnknown(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-flip", "frontend", agentA)
	w.addVolume("vol-flip", agentA, w.now.Add(-time.Hour), time.Time{}, nil)
	w.addContainer("ctr-flip", "web", agentA,
		[]wire.ObjectRef{{ID: "net-flip"}},
		[]wire.MountRef{{Type: "volume", Name: "vol-flip"}})

	volKey := consumers.VolumeKey{VolumeName: "vol-flip", AgentID: agentA}
	before := w.project()

	if got := before.Networks["net-flip"]; got.SafeToRemove != consumers.SafetyInUse {
		t.Fatalf("network before stop: got %q, want in-use", got.SafeToRemove)
	}

	if got := before.Volumes[volKey]; got.SafeToRemove != consumers.SafetyInUse {
		t.Fatalf("volume before stop: got %q, want in-use", got.SafeToRemove)
	}

	// The agent stops: its session is gone and the hub marked it offline.
	delete(w.sessions.Current, agentA)

	err := w.queries.UpdateAgentStatus(w.ctx, db.UpdateAgentStatusParams{
		AgentID: agentA, Status: "offline",
	})
	if err != nil {
		t.Fatalf("set offline: %v", err)
	}

	after := w.project()

	gotNet := after.Networks["net-flip"]
	if gotNet.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("network after stop: got %q, want unknown", gotNet.SafeToRemove)
	}

	// The stale list is still shown alongside the explicit unknown — it is the operator's best
	// available context; it just does not decide the verdict.
	if len(gotNet.UsedBy) != 1 {
		t.Errorf("usedBy should still be reported for context, got %+v", gotNet.UsedBy)
	}

	if gotNet.UnknownReason == "" {
		t.Error("unknown must carry a reason")
	}

	if got := after.Volumes[volKey]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("volume after stop: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_LocalNetworkUsesOwningAgentEvidence: a local network exists on one engine, so only
// that engine's containers can attach to it and no Swarm service declares it. An unrelated node
// going offline is not evidence about it.
func TestProject_LocalNetworkUsesOwningAgentEvidence(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.addAgent(agentB, "offline", "")
	w.cover(agentA, sessA, wire.KindContainer, wire.KindNetwork, wire.KindVolume)
	w.addScopedNetwork("net-local-a", "bridge", agentA, "local")
	w.addScopedNetwork("net-local-b", "bridge", agentB, "local")

	projection := w.project()

	gotA := projection.Networks["net-local-a"]
	if gotA.SafeToRemove != consumers.SafetySafe {
		t.Errorf("covered owner's local network: got %q (%s), want safe",
			gotA.SafeToRemove, gotA.UnknownReason)
	}

	// And a local network whose own owner is offline is unknown, not safe — the retained row
	// proves nothing about what is attached to it now.
	gotB := projection.Networks["net-local-b"]
	if gotB.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("offline owner's local network: got %q, want unknown", gotB.SafeToRemove)
	}
}

// TestProject_MissingSecretInventoryDoesNotAffectNetworks: leader evidence is tracked per kind, so
// one missing inventory must not turn unrelated answers unknown.
func TestProject_MissingSecretInventoryDoesNotAffectNetworks(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.sessions.Authority = agentA
	// Everything except the secret kind.
	w.cover(agentA, sessA,
		wire.KindContainer, wire.KindNetwork, wire.KindVolume,
		wire.KindService, wire.KindConfig)
	w.addNetwork("net-independent", "frontend", agentA)
	w.addConfig("cfg-independent", "conf")
	w.addSecret("sec-uncovered", "pass")

	projection := w.project()

	if got := projection.Networks["net-independent"]; got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("network: got %q (%s), want safe", got.SafeToRemove, got.UnknownReason)
	}

	if got := projection.Configs["cfg-independent"]; got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("config: got %q (%s), want safe", got.SafeToRemove, got.UnknownReason)
	}

	if got := projection.Secrets["sec-uncovered"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("secret: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_MemberNodeWithNoBoundAgentIsUncovered: a Swarm member node no agent claims is a hole
// in the evidence, not a node with no containers.
func TestProject_MemberNodeWithNoBoundAgentIsUncovered(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.sessions.Authority = agentA
	w.cover(agentA, sessA,
		wire.KindContainer, wire.KindNetwork, wire.KindVolume,
		wire.KindService, wire.KindConfig, wire.KindSecret)
	w.addNetwork("net-orphan-node", "idle", agentA)

	err := w.queries.UpsertNode(w.ctx, &db.UpsertNodeParams{
		NodeID:        "node-unclaimed",
		Hostname:      "node-unclaimed.local",
		Role:          "worker",
		Availability:  "active",
		Status:        "ready",
		EngineVersion: "27.0.0",
		OS:            "linux",
		Arch:          "amd64",
		CollectedAt:   w.now.Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	err = w.queries.ApplyNodeMembership(w.ctx, []string{"node-unclaimed"}, w.now)
	if err != nil {
		t.Fatalf("apply membership: %v", err)
	}

	got := w.project().Networks["net-orphan-node"]

	if got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("member node with no bound agent: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_DepartedNodeDoesNotBlockCoverage: once the leader marks a node departed, requiring
// evidence from it would pin coverage to incomplete forever after any node removal.
func TestProject_DepartedNodeDoesNotBlockCoverage(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.addAgent(agentB, "offline", "")
	w.sessions.Authority = agentA
	w.cover(agentA, sessA,
		wire.KindContainer, wire.KindNetwork, wire.KindVolume,
		wire.KindService, wire.KindConfig, wire.KindSecret)
	w.addNetwork("net-after-removal", "idle", agentA)

	for _, nodeID := range []string{"node-a", "node-gone"} {
		err := w.queries.UpsertNode(w.ctx, &db.UpsertNodeParams{
			NodeID:        nodeID,
			Hostname:      nodeID + ".local",
			Role:          "worker",
			Availability:  "active",
			Status:        "ready",
			EngineVersion: "27.0.0",
			OS:            "linux",
			Arch:          "amd64",
			CollectedAt:   w.now.Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("upsert node %q: %v", nodeID, err)
		}
	}

	w.bind(agentA, "node-a")
	w.bind(agentB, "node-gone")

	// The leader's authoritative list now omits node-gone.
	err := w.queries.ApplyNodeMembership(w.ctx, []string{"node-a"}, w.now)
	if err != nil {
		t.Fatalf("apply membership: %v", err)
	}

	got := w.project().Networks["net-after-removal"]

	if got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("departed node must not block coverage: got %q (%s)",
			got.SafeToRemove, got.UnknownReason)
	}
}

// TestProject_FutureCollectedAtIsNotFresh: collected_at is the agent's own clock, and an agent
// running fast would otherwise keep its coverage "fresh" indefinitely no matter how long ago it
// actually reported — turning stale evidence into safe answers.
func TestProject_FutureCollectedAtIsNotFresh(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addScopedNetwork("net-future", "bridge", agentA, "local")

	err := w.queries.UpsertInventoryCoverage(w.ctx, &db.UpsertInventoryCoverageParams{
		AgentID:     agentA,
		Kind:        string(wire.KindContainer),
		SessionID:   sessA,
		Generation:  2,
		Complete:    true,
		CollectedAt: w.now.Add(48 * time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert future coverage: %v", err)
	}

	got := w.project().Networks["net-future"]

	if got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("future collected_at must not count as fresh: got %q", got.SafeToRemove)
	}
}

// TestProject_UndecidableNetworkTargetResolvesBothWays covers the third ObjectRef shape: only here,
// with the network inventory in hand, can an ID-or-name target be settled.
func TestProject_UndecidableNetworkTargetResolvesBothWays(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.sessions.Authority = agentA
	w.addNetwork("net-by-id", "alpha", agentA)
	w.addNetwork("net-by-name-id", "beta", agentA)
	w.addService("svc-targets", "targets",
		[]wire.ObjectRef{{Target: "net-by-id"}, {Target: "beta"}}, nil, nil)

	projection := w.project()

	if got := projection.Networks["net-by-id"]; got.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("target resolved as ID: got %q", got.SafeToRemove)
	}

	if got := projection.Networks["net-by-name-id"]; got.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("target resolved as name: got %q", got.SafeToRemove)
	}
}
