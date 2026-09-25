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

package dispatcher_test

import (
	"errors"
	"testing"

	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/removal"
	"github.com/leinardi/runhold/internal/transport/hub"
)

const (
	managerAgent = "agent-manager"
	workerAgent  = "agent-worker"
)

// The real hub is what the controller passes in, so its method set is part of the router's
// contract: a signature change there must fail here rather than at the one call site that wires
// them together.
var _ dispatcher.Presence = (*hub.Hub)(nil)

// fakePresence is a fixed view of who is connected, who holds confirmed cluster authority, and who
// merely claims Swarm leadership. A confirmed holder is also a claimant, so claimant falls back to
// authority when it is empty.
type fakePresence struct {
	connected map[string]bool
	authority string
	claimant  string
}

func (f fakePresence) CurrentSessionID(agentID string) (string, bool) {
	if !f.connected[agentID] {
		return "", false
	}

	return "session-" + agentID, true
}

func (f fakePresence) ClusterAuthorityAgentID() (string, bool) {
	if f.authority == "" {
		return "", false
	}

	return f.authority, true
}

func (f fakePresence) ClusterLeaderClaimAgentID() (string, bool) {
	if f.claimant != "" {
		return f.claimant, true
	}

	return f.ClusterAuthorityAgentID()
}

// bothOnline is the ordinary cluster: a confirmed manager and a worker, both connected.
func bothOnline() fakePresence {
	return fakePresence{
		connected: map[string]bool{managerAgent: true, workerAgent: true},
		authority: managerAgent,
	}
}

// TestRouter_Network_SwarmScopeIgnoresTheLastReporter is the case the router exists for.
//
// Every node in a Swarm sees the same overlay network, and UpsertNetwork overwrites agent_id with
// whoever reported last — routinely a worker. Routing off that recorded agent would send a
// cluster-wide removal to a node that cannot perform it, and the failure would look like a Docker
// problem rather than the routing bug it is.
func TestRouter_Network_SwarmScopeIgnoresTheLastReporter(t *testing.T) {
	t.Parallel()

	router := dispatcher.NewRouter(bothOnline())

	agentID, err := router.Network(removal.ScopeSwarm, workerAgent)
	if err != nil {
		t.Fatalf("Network: %v", err)
	}

	if agentID != managerAgent {
		t.Errorf("dispatch target = %q, want the confirmed manager %q", agentID, managerAgent)
	}
}

// TestRouter_Network_LocalScopeUsesTheOwner: a local network exists on exactly one node, and the
// recorded agent really is its owner there — no other agent can see it, let alone remove it.
func TestRouter_Network_LocalScopeUsesTheOwner(t *testing.T) {
	t.Parallel()

	router := dispatcher.NewRouter(bothOnline())

	agentID, err := router.Network(removal.ScopeLocal, workerAgent)
	if err != nil {
		t.Fatalf("Network: %v", err)
	}

	if agentID != workerAgent {
		t.Errorf("dispatch target = %q, want the owning agent %q", agentID, workerAgent)
	}
}

func TestRouter_Network_UnroutableScope(t *testing.T) {
	t.Parallel()

	router := dispatcher.NewRouter(bothOnline())

	for _, scope := range []string{removal.ScopeGlobal, "", "something-new"} {
		_, err := router.Network(scope, workerAgent)
		if !errors.Is(err, dispatcher.ErrUnroutableScope) {
			t.Errorf("Network(%q): got %v, want ErrUnroutableScope", scope, err)
		}
	}
}

// TestRouter_Volume_AlwaysTheOwningAgent: volume names are only meaningful per node, so there is no
// scope decision — the caller has already chosen which node's volume it means.
func TestRouter_Volume_AlwaysTheOwningAgent(t *testing.T) {
	t.Parallel()

	router := dispatcher.NewRouter(bothOnline())

	agentID, err := router.Volume(workerAgent)
	if err != nil {
		t.Fatalf("Volume: %v", err)
	}

	if agentID != workerAgent {
		t.Errorf("dispatch target = %q, want the owning agent %q", agentID, workerAgent)
	}
}

func TestRouter_OwnerMustBeKnownAndConnected(t *testing.T) {
	t.Parallel()

	t.Run("unknown owner", func(t *testing.T) {
		t.Parallel()

		router := dispatcher.NewRouter(bothOnline())

		_, err := router.Volume("")
		if !errors.Is(err, dispatcher.ErrOwnerUnknown) {
			t.Errorf("got %v, want ErrOwnerUnknown", err)
		}
	})

	// The object exists on that node and nowhere else, so an offline owner means "not now",
	// never "send it somewhere else".
	t.Run("offline owner", func(t *testing.T) {
		t.Parallel()

		presence := fakePresence{
			connected: map[string]bool{managerAgent: true},
			authority: managerAgent,
		}
		router := dispatcher.NewRouter(presence)

		_, err := router.Volume(workerAgent)
		if !errors.Is(err, dispatcher.ErrOwnerOffline) {
			t.Fatalf("got %v, want ErrOwnerOffline", err)
		}

		// Specifically not the manager: substituting a reachable agent would remove a different
		// node's object that happens to share the name.
		agentID, netErr := router.Network(removal.ScopeLocal, workerAgent)
		if netErr == nil {
			t.Errorf("local network routed to %q despite its owner being offline", agentID)
		}
	})
}

// TestRouter_SwarmObject_RequiresConfirmedAuthority: swarm_role in the agents table is
// self-reported once at hello, so a demoted manager still claims to be one. Without a confirmed
// authority holder the removal is refused rather than aimed at a plausible-looking candidate.
func TestRouter_SwarmObject_RequiresConfirmedAuthority(t *testing.T) {
	t.Parallel()

	t.Run("confirmed", func(t *testing.T) {
		t.Parallel()

		agentID, err := dispatcher.NewRouter(bothOnline()).SwarmObject()
		if err != nil {
			t.Fatalf("SwarmObject: %v", err)
		}

		if agentID != managerAgent {
			t.Errorf("dispatch target = %q, want %q", agentID, managerAgent)
		}
	})

	t.Run("no authority holder", func(t *testing.T) {
		t.Parallel()

		presence := fakePresence{
			connected: map[string]bool{managerAgent: true, workerAgent: true},
		}
		router := dispatcher.NewRouter(presence)

		_, err := router.SwarmObject()
		if !errors.Is(err, dispatcher.ErrNoConfirmedManager) {
			t.Errorf("SwarmObject: got %v, want ErrNoConfirmedManager", err)
		}

		// The same refusal covers swarm-scoped networks: connected agents are not the question.
		_, err = router.Network(removal.ScopeSwarm, workerAgent)
		if !errors.Is(err, dispatcher.ErrNoConfirmedManager) {
			t.Errorf("Network(swarm): got %v, want ErrNoConfirmedManager", err)
		}
	})

	// An authority holder whose session has gone is no longer a dispatch target: every path out of
	// the router must name an agent that is connected right now.
	t.Run("authority holder disconnected", func(t *testing.T) {
		t.Parallel()

		presence := fakePresence{
			connected: map[string]bool{workerAgent: true},
			authority: managerAgent,
		}

		_, err := dispatcher.NewRouter(presence).SwarmObject()
		if !errors.Is(err, dispatcher.ErrNoConfirmedManager) {
			t.Errorf("SwarmObject: got %v, want ErrNoConfirmedManager", err)
		}
	})
}

// claimantOnly is a cluster right after a start: the manager has sent one leader snapshot, so it
// claims leadership, but the hub has not confirmed the claim yet.
func claimantOnly() fakePresence {
	return fakePresence{
		connected: map[string]bool{managerAgent: true, workerAgent: true},
		claimant:  managerAgent,
	}
}

// TestRouter_SwarmReader_UsesTheLeaderClaimant is the read half of the split: a manager-only read
// goes to whoever claims leadership now, without waiting for the second snapshot that confirms it.
func TestRouter_SwarmReader_UsesTheLeaderClaimant(t *testing.T) {
	t.Parallel()

	t.Run("unconfirmed claimant", func(t *testing.T) {
		t.Parallel()

		agentID, err := dispatcher.NewRouter(claimantOnly()).SwarmReader()
		if err != nil {
			t.Fatalf("SwarmReader: %v", err)
		}

		if agentID != managerAgent {
			t.Errorf("dispatch target = %q, want %q", agentID, managerAgent)
		}
	})

	t.Run("confirmed holder", func(t *testing.T) {
		t.Parallel()

		agentID, err := dispatcher.NewRouter(bothOnline()).SwarmReader()
		if err != nil {
			t.Fatalf("SwarmReader: %v", err)
		}

		if agentID != managerAgent {
			t.Errorf("dispatch target = %q, want %q", agentID, managerAgent)
		}
	})

	t.Run("no holder", func(t *testing.T) {
		t.Parallel()

		presence := fakePresence{
			connected: map[string]bool{managerAgent: true, workerAgent: true},
		}

		_, err := dispatcher.NewRouter(presence).SwarmReader()
		if !errors.Is(err, dispatcher.ErrNoManager) {
			t.Errorf("SwarmReader: got %v, want ErrNoManager", err)
		}
	})

	t.Run("holder disconnected", func(t *testing.T) {
		t.Parallel()

		presence := fakePresence{
			connected: map[string]bool{workerAgent: true},
			claimant:  managerAgent,
		}

		_, err := dispatcher.NewRouter(presence).SwarmReader()
		if !errors.Is(err, dispatcher.ErrNoManager) {
			t.Errorf("SwarmReader: got %v, want ErrNoManager", err)
		}
	})
}

func TestRouter_NetworkReader(t *testing.T) {
	t.Parallel()

	router := dispatcher.NewRouter(claimantOnly())

	t.Run("local goes to the owner", func(t *testing.T) {
		t.Parallel()

		agentID, err := router.NetworkReader(removal.ScopeLocal, workerAgent)
		if err != nil {
			t.Fatalf("NetworkReader(local): %v", err)
		}

		if agentID != workerAgent {
			t.Errorf("dispatch target = %q, want the owner %q", agentID, workerAgent)
		}
	})

	t.Run("swarm goes to the claimant, not the last reporter", func(t *testing.T) {
		t.Parallel()

		agentID, err := router.NetworkReader(removal.ScopeSwarm, workerAgent)
		if err != nil {
			t.Fatalf("NetworkReader(swarm): %v", err)
		}

		if agentID != managerAgent {
			t.Errorf("dispatch target = %q, want the claimant %q", agentID, managerAgent)
		}
	})

	t.Run("unroutable scope", func(t *testing.T) {
		t.Parallel()

		for _, scope := range []string{"global", ""} {
			_, err := router.NetworkReader(scope, workerAgent)
			if !errors.Is(err, dispatcher.ErrUnroutableScope) {
				t.Errorf("NetworkReader(%q): got %v, want ErrUnroutableScope", scope, err)
			}
		}
	})
}

// TestRouter_Removals_RefuseAnUnconfirmedClaimant pins the other half: the claim a read accepts is
// not enough for a removal.
func TestRouter_Removals_RefuseAnUnconfirmedClaimant(t *testing.T) {
	t.Parallel()

	router := dispatcher.NewRouter(claimantOnly())

	_, err := router.SwarmObject()
	if !errors.Is(err, dispatcher.ErrNoConfirmedManager) {
		t.Errorf("SwarmObject: got %v, want ErrNoConfirmedManager", err)
	}

	_, err = router.Network(removal.ScopeSwarm, workerAgent)
	if !errors.Is(err, dispatcher.ErrNoConfirmedManager) {
		t.Errorf("Network(swarm): got %v, want ErrNoConfirmedManager", err)
	}
}
