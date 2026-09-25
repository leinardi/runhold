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

package dispatcher

import (
	"errors"
	"fmt"

	"github.com/leinardi/runhold/internal/removal"
)

// Routing errors. All of them mean "not dispatched", never "dispatched and failed" — nothing has
// been sent to any agent when one of these is returned.
var (
	// ErrOwnerUnknown means no agent is recorded as owning a node-scoped resource, so there is
	// nowhere to send the removal.
	ErrOwnerUnknown = errors.New("no agent owns this resource")

	// ErrOwnerOffline means the owning agent is not connected. Its node is the only place the
	// object exists, so this is a wait-and-retry condition, not a reason to pick another agent.
	ErrOwnerOffline = errors.New("the agent that owns this resource is not connected")

	// ErrNoConfirmedManager means no session currently holds confirmed cluster-wide authority, so
	// Runhold cannot name a manager to run a Swarm-scoped removal on.
	ErrNoConfirmedManager = errors.New("no confirmed Swarm manager is connected")

	// ErrNoManager means no connected session is even claiming Swarm leadership, so Runhold cannot
	// name a manager to serve a manager-only read on.
	ErrNoManager = errors.New("no Swarm manager is connected")

	// ErrUnroutableScope means the object's scope is one Runhold has no routing rule for.
	ErrUnroutableScope = errors.New("resource scope is not routable")
)

// Presence is the live view of which agents are connected, which one claims Swarm leadership, and
// whether that claim is confirmed.
//
// Deliberately live hub state rather than the persisted agents.status column: routing decides where
// an action runs *now*, and a persisted copy is a second answer that can disagree with
// the connection the dispatch would actually use. internal/transport/hub.Hub satisfies this.
type Presence interface {
	// CurrentSessionID reports the agent's current session, and false when it is not connected.
	CurrentSessionID(agentID string) (string, bool)
	// ClusterAuthorityAgentID reports the agent whose session holds confirmed cluster-wide
	// authority, and false when none does.
	ClusterAuthorityAgentID() (string, bool)
	// ClusterLeaderClaimAgentID reports the agent whose session currently claims Swarm leadership,
	// confirmed or not, and false when none does.
	ClusterLeaderClaimAgentID() (string, bool)
}

// Router is the target-resolution step of a resource removal or a manager-only read: it decides
// which agent must execute it.
//
// This is a separate question from whether the resource may be removed at all (internal/removal)
// and from whether anything is still using it (internal/consumers). It answers only: given that a
// removal or a read is going ahead, where does it have to run? Nothing is dispatched here; the
// Dispatcher runs the action on the agent this resolves, and records a removal's audit event as for
// every other mutation.
//
// The stored agent_id is not that answer. Inventory upserts set `agent_id = excluded.agent_id` on
// conflict, so a row's agent is whichever agent reported it most recently. Every node in a Swarm
// sees the same overlay network, so an overlay network's recorded agent is routinely a worker —
// and a worker cannot remove a Swarm-scoped object. Routing therefore comes from the object's
// Docker **scope**, decided at dispatch time against live session state:
//
//   - scope `local` (per-node networks, and volumes, which are node-qualified by nature) → the
//     owning agent, the only one that can see the object at all.
//   - scope `swarm` (overlay networks, configs, secrets) → a manager.
//
// Which manager depends on what the action can do. A removal routes through the confirmed manager
// (Network, SwarmObject): the one leadership claim the hub has verified. A read routes through the
// leader claimant (NetworkReader, SwarmReader): the connected agent currently claiming Swarm
// leadership, confirmed or not. The worst a stale claim does to a read is an error from that node,
// while confirmation takes a second cluster-wide snapshot — the agent's next resync, minutes after
// it connects — and would leave every manager-only read failing for that long.
//
// Scope, not driver: scope is one of local/swarm/global, while drivers are arbitrary strings a
// plugin can supply, so "bridge versus overlay" does not partition the space. Anything outside
// local/swarm is unroutable here — the removal allowlist refuses those kinds too, and this is the
// second, independent place that says no.
type Router struct {
	presence Presence
}

// NewRouter returns a Router reading from presence.
func NewRouter(presence Presence) *Router {
	return &Router{presence: presence}
}

// Network resolves the agent that must remove a network.
//
// ownerAgentID is the network row's recorded agent — the last agent to report it. It is used only
// for `local` scope, where it genuinely is the owner because no other node can see that network.
// For `swarm` scope it is ignored outright: every node reports the same overlay network, so the
// recorded agent is simply whoever reported last, and acting on it would send a cluster-wide
// removal to a worker.
func (rtr *Router) Network(scope, ownerAgentID string) (string, error) {
	switch scope {
	case removal.ScopeLocal:
		return rtr.owner(ownerAgentID)
	case removal.ScopeSwarm:
		return rtr.manager()
	default:
		return "", fmt.Errorf("%w: network scope %q", ErrUnroutableScope, scope)
	}
}

// Volume resolves the agent that must remove a volume.
//
// Volumes are node-qualified: a name identifies a volume only together with the node it lives on,
// and two nodes routinely have different volumes with the same name. So there is no scope decision
// to make — removal always runs on the owning agent, and the caller must have picked which node's
// volume it means before getting here.
func (rtr *Router) Volume(ownerAgentID string) (string, error) {
	return rtr.owner(ownerAgentID)
}

// SwarmObject resolves the agent that must remove a Swarm config or secret.
//
// Both exist only in the Raft store, and only a manager can remove them.
func (rtr *Router) SwarmObject() (string, error) {
	return rtr.manager()
}

// NetworkReader resolves the agent that must serve a read of a network, such as Inspect.
//
// The same scope split as Network, except that a `swarm`-scope network goes to the leader claimant
// rather than the confirmed manager: a read needs no verified claim — see Router.
func (rtr *Router) NetworkReader(scope, ownerAgentID string) (string, error) {
	switch scope {
	case removal.ScopeLocal:
		return rtr.owner(ownerAgentID)
	case removal.ScopeSwarm:
		return rtr.SwarmReader()
	default:
		return "", fmt.Errorf("%w: network scope %q", ErrUnroutableScope, scope)
	}
}

// SwarmReader resolves the agent that must serve a manager-only Swarm read: service logs, and
// service, config, secret and overlay-network Inspect.
//
// It is the leader claimant, once it is connected. Never use it for a removal or any other
// destructive action: those route through the confirmed manager.
func (rtr *Router) SwarmReader() (string, error) {
	agentID, ok := rtr.presence.ClusterLeaderClaimAgentID()
	if !ok {
		return "", ErrNoManager
	}

	if _, connected := rtr.presence.CurrentSessionID(agentID); !connected {
		return "", ErrNoManager
	}

	return agentID, nil
}

// owner returns the recorded owning agent, once it is confirmed connected.
func (rtr *Router) owner(ownerAgentID string) (string, error) {
	if ownerAgentID == "" {
		return "", ErrOwnerUnknown
	}

	if _, connected := rtr.presence.CurrentSessionID(ownerAgentID); !connected {
		return "", fmt.Errorf("%w: agent %s", ErrOwnerOffline, ownerAgentID)
	}

	return ownerAgentID, nil
}

// manager returns an agent confirmed to be a Swarm manager right now.
//
// The confirmed cluster-authority holder is used because it is the only manager claim Runhold has
// actually verified: that session reported itself the Raft leader on consecutive snapshots and the
// hub cross-checked and fenced competing claims. The agents table's swarm_role, by contrast, is
// self-reported once at hello and can be stale by any amount — a demoted manager still says
// "manager". Dispatching a cluster-wide destructive action on an unverified self-claim is exactly
// the trade this router exists to avoid, so when no session holds confirmed authority the removal
// is refused rather than aimed at a plausible-looking candidate.
func (rtr *Router) manager() (string, error) {
	agentID, ok := rtr.presence.ClusterAuthorityAgentID()
	if !ok {
		return "", ErrNoConfirmedManager
	}

	// The authority holder is by construction a live session, but the check is cheap and makes the
	// postcondition — "this agent is connected" — true of every path out of the router.
	if _, connected := rtr.presence.CurrentSessionID(agentID); !connected {
		return "", ErrNoConfirmedManager
	}

	return agentID, nil
}
