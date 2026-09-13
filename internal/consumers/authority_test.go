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
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestProject_SwarmAbsentCoversLeaderEvidenceVacuously: a plain Compose host has no leader and no
// Swarm services, so requiring leader evidence would pin every one of its networks to unknown.
func TestProject_SwarmAbsentCoversLeaderEvidenceVacuously(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-compose", "idle", agentA)

	// No authority holder, and no nodes or Swarm bindings anywhere.
	w.sessions.Authority = ""

	if got := w.project().Networks["net-compose"]; got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("non-Swarm host: got %q (%s), want safe", got.SafeToRemove, got.UnknownReason)
	}
}

// TestProject_SwarmPresentWithNoAuthorityYieldsUnknown is the same check's other side: once Swarm
// is positively established, missing leader evidence is a real gap.
func TestProject_SwarmPresentWithNoAuthorityYieldsUnknown(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-no-leader", "idle", agentA)

	err := w.queries.UpsertNode(w.ctx, &db.UpsertNodeParams{
		NodeID:        "node-a",
		Hostname:      "node-a.local",
		Role:          "manager",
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

	w.bind(agentA, "node-a")

	err = w.queries.ApplyNodeMembership(w.ctx, []string{"node-a"}, w.now)
	if err != nil {
		t.Fatalf("apply membership: %v", err)
	}

	w.sessions.Authority = ""

	if got := w.project().Networks["net-no-leader"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("Swarm with no authority holder: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_DepartedSwarmDoesNotRequireLeaderForever: node rows are retained after a node departs,
// so their existence alone must not keep demanding a cluster authority. A deployment that has left
// Swarm has no leader and can never have one again — reading history as current would pin its
// networks to unknown permanently.
func TestProject_DepartedSwarmDoesNotRequireLeaderForever(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addScopedNetwork("net-post-swarm", "bridge", agentA, "local")
	w.addNetwork("net-post-swarm-overlay", "overlay", agentA)

	err := w.queries.UpsertNode(w.ctx, &db.UpsertNodeParams{
		NodeID:        "node-departed",
		Hostname:      "node-departed.local",
		Role:          "manager",
		Availability:  "active",
		Status:        "down",
		EngineVersion: "27.0.0",
		OS:            "linux",
		Arch:          "amd64",
		CollectedAt:   w.now.Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	// The leader's last authoritative word: this node is gone, and nothing is a member now.
	err = w.queries.ApplyNodeMembership(w.ctx, nil, w.now)
	if err != nil {
		t.Fatalf("apply membership: %v", err)
	}

	// No authority holder — there is no Swarm any more.
	w.sessions.Authority = ""

	projection := w.project()

	if got := projection.Networks["net-post-swarm"]; got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("local network after leaving Swarm: got %q (%s), want safe",
			got.SafeToRemove, got.UnknownReason)
	}

	got := projection.Networks["net-post-swarm-overlay"]
	if got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("retained overlay network after leaving Swarm: got %q (%s), want safe",
			got.SafeToRemove, got.UnknownReason)
	}
}

// TestProject_ConfigRowAloneEstablishesSwarm is the other side of the same check: a config object
// can only exist in a Swarm, so one existing is current evidence and leader coverage is required.
func TestProject_ConfigRowAloneEstablishesSwarm(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA, wire.KindContainer, wire.KindNetwork, wire.KindVolume)
	w.addConfig("cfg-swarm-proof", "conf")
	w.addNetwork("net-swarm-proof", "overlay", agentA)
	w.sessions.Authority = ""

	projection := w.project()

	if got := projection.Configs["cfg-swarm-proof"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("config with no leader: got %q, want unknown", got.SafeToRemove)
	}

	if got := projection.Networks["net-swarm-proof"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("overlay network with no leader: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_UnreportedSwarmStateIsUnknownNotAbsent: silence is not a report. An agent that has
// not said whether it is in a Swarm leaves the question open, and the projection must refuse
// vacuous leader coverage rather than reading "no binding" as "no Swarm" — the binding model's own
// rule is that unknown is never conflated with non_swarm, and startup and rolling upgrade are
// exactly when a fail-open answer would be wrong.
func TestProject_UnreportedSwarmStateIsUnknownNotAbsent(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA,
		wire.KindContainer, wire.KindNetwork, wire.KindVolume,
		wire.KindService, wire.KindConfig, wire.KindSecret)
	w.addNetwork("net-unreported", "overlay", agentA)
	w.sessions.Authority = ""
	// Deliberately no binding report at all.

	got := w.project().Networks["net-unreported"]

	if got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("unreported Swarm state: got %q, want unknown", got.SafeToRemove)
	}

	if got.UnknownReason == "" {
		t.Error("unknown must carry a reason")
	}
}

// TestProject_StaleBindingIsNotCurrentSwarmEvidence: a binding outlives the connection that
// reported it, so an unfenced swarm_node binding would keep asserting a Swarm — and demanding a
// leader that no longer exists — long after the agent that claimed it disconnected. Only a binding
// on the agent's current session is current evidence.
func TestProject_StaleBindingIsNotCurrentSwarmEvidence(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA,
		wire.KindContainer, wire.KindNetwork, wire.KindVolume,
		wire.KindService, wire.KindConfig, wire.KindSecret)
	w.addScopedNetwork("net-stale-binding", "bridge", agentA, "local")

	// A swarm_node binding from a session that has since been superseded.
	w.applyBinding(agentA, db.AgentNodeBindingStateSwarmNode, "node-old", "sess-superseded")
	w.sessions.Authority = ""

	// The local network is owner-scoped, so it is answerable regardless — the point is that the
	// stale binding neither establishes a Swarm nor is trusted as the agent's current state.
	if got := w.project().Networks["net-stale-binding"]; got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("local network: got %q (%s), want safe", got.SafeToRemove, got.UnknownReason)
	}

	// Now the agent reports, on its current session, that it is not in a Swarm at all.
	w.bindNonSwarm(agentA)
	w.addNetwork("net-after-report", "overlay", agentA)

	if got := w.project().Networks["net-after-report"]; got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("after a definitive non-Swarm report: got %q (%s), want safe",
			got.SafeToRemove, got.UnknownReason)
	}
}
