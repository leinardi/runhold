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

package dispatchroute_test

import (
	"errors"
	"testing"

	"github.com/leinardi/runhold/internal/dispatchroute"
	"github.com/leinardi/runhold/internal/removal"
	"github.com/leinardi/runhold/internal/transport/hub"
)

const (
	managerAgent = "agent-manager"
	workerAgent  = "agent-worker"
)

// The real hub is what the controller passes in, so its method set is part of this package's
// contract: a signature change there must fail here rather than at the one call site that wires
// them together.
var _ dispatchroute.Presence = (*hub.Hub)(nil)

// fakePresence is a fixed view of who is connected and who holds confirmed cluster authority.
type fakePresence struct {
	connected map[string]bool
	authority string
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

// bothOnline is the ordinary cluster: a confirmed manager and a worker, both connected.
func bothOnline() fakePresence {
	return fakePresence{
		connected: map[string]bool{managerAgent: true, workerAgent: true},
		authority: managerAgent,
	}
}

// TestRouter_Network_SwarmScopeIgnoresTheLastReporter is the case the whole package exists for.
//
// Every node in a Swarm sees the same overlay network, and UpsertNetwork overwrites agent_id with
// whoever reported last — routinely a worker. Routing off that recorded agent would send a
// cluster-wide removal to a node that cannot perform it, and the failure would look like a Docker
// problem rather than the routing bug it is.
func TestRouter_Network_SwarmScopeIgnoresTheLastReporter(t *testing.T) {
	t.Parallel()

	router := dispatchroute.New(bothOnline())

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

	router := dispatchroute.New(bothOnline())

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

	router := dispatchroute.New(bothOnline())

	for _, scope := range []string{removal.ScopeGlobal, "", "something-new"} {
		_, err := router.Network(scope, workerAgent)
		if !errors.Is(err, dispatchroute.ErrUnroutableScope) {
			t.Errorf("Network(%q): got %v, want ErrUnroutableScope", scope, err)
		}
	}
}

// TestRouter_Volume_AlwaysTheOwningAgent: volume names are only meaningful per node, so there is no
// scope decision — the caller has already chosen which node's volume it means.
func TestRouter_Volume_AlwaysTheOwningAgent(t *testing.T) {
	t.Parallel()

	router := dispatchroute.New(bothOnline())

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

		router := dispatchroute.New(bothOnline())

		_, err := router.Volume("")
		if !errors.Is(err, dispatchroute.ErrOwnerUnknown) {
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
		router := dispatchroute.New(presence)

		_, err := router.Volume(workerAgent)
		if !errors.Is(err, dispatchroute.ErrOwnerOffline) {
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

		agentID, err := dispatchroute.New(bothOnline()).SwarmObject()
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
		router := dispatchroute.New(presence)

		_, err := router.SwarmObject()
		if !errors.Is(err, dispatchroute.ErrNoConfirmedManager) {
			t.Errorf("SwarmObject: got %v, want ErrNoConfirmedManager", err)
		}

		// The same refusal covers swarm-scoped networks: connected agents are not the question.
		_, err = router.Network(removal.ScopeSwarm, workerAgent)
		if !errors.Is(err, dispatchroute.ErrNoConfirmedManager) {
			t.Errorf("Network(swarm): got %v, want ErrNoConfirmedManager", err)
		}
	})

	// An authority holder whose session has gone is no longer a dispatch target: every path out of
	// this package must name an agent that is connected right now.
	t.Run("authority holder disconnected", func(t *testing.T) {
		t.Parallel()

		presence := fakePresence{
			connected: map[string]bool{workerAgent: true},
			authority: managerAgent,
		}

		_, err := dispatchroute.New(presence).SwarmObject()
		if !errors.Is(err, dispatchroute.ErrNoConfirmedManager) {
			t.Errorf("SwarmObject: got %v, want ErrNoConfirmedManager", err)
		}
	})
}
