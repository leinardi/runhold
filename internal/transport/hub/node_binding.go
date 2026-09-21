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

package hub

import (
	"context"
	"log/slog"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// nodeBindingOfflineHandoffThreshold is the "conflict quarantine" duration from
// docs/features/data-model.md "Inventory completeness": a competing claim for a node already
// bound to another agent is refused while that incumbent is online and fresh, and only accepted
// once the incumbent has been continuously offline for at least this long (measured from
// agents.offline_since, not last_seen_at — see migration 029). Admin revocation (an operator
// releasing the binding, or removing the old agent) is the other, immediate path — this threshold
// only governs the unattended case.
const nodeBindingOfflineHandoffThreshold = 30 * time.Minute

// deriveHelloNodeBindingState derives the agent_node_bindings state/nodeID a Hello message
// asserts. SwarmRole is a cross-check against SelfNodeID's absence: a pre-v0.6 agent (which never
// populates SelfNodeID) reporting a manager/worker SwarmRole must not be read as a confirmed
// non-Swarm host — only an agent whose SwarmRole also agrees (empty or "none") is genuinely
// non-Swarm. "unknown" is the safe default whenever the two signals disagree, or when Docker is
// unavailable — see the "unknown" state's own doc in migration 029.
func deriveHelloNodeBindingState(hello *wire.HelloPayload) (state, nodeID string) {
	switch {
	case !hello.DockerAvailable:
		return db.AgentNodeBindingStateUnknown, ""
	case hello.SelfNodeID != "":
		return db.AgentNodeBindingStateSwarmNode, hello.SelfNodeID
	case hello.SwarmRole == "" || hello.SwarmRole == "none":
		return db.AgentNodeBindingStateNonSwarm, ""
	default:
		return db.AgentNodeBindingStateUnknown, ""
	}
}

// deriveHeartbeatNodeBindingState is deriveHelloNodeBindingState's Heartbeat counterpart. It never
// needs the SwarmRole cross-check: the caller only invokes this once hb.Report.Version confirms
// the sender is a v0.6+ agent that actually populates Report.SelfNodeID, so its absence is already
// a trustworthy "no Swarm node ID" rather than "doesn't report this".
func deriveHeartbeatNodeBindingState(hb *wire.HeartbeatPayload) (state, nodeID string) {
	switch {
	case !hb.DockerAvailable:
		return db.AgentNodeBindingStateUnknown, ""
	case hb.Report.SelfNodeID != "":
		return db.AgentNodeBindingStateSwarmNode, hb.Report.SelfNodeID
	default:
		return db.AgentNodeBindingStateNonSwarm, ""
	}
}

// bindAgentNode applies sess's self-reported node-binding fact (state/nodeID, already derived by
// the caller — see deriveHelloNodeBindingState/deriveHeartbeatNodeBindingState). The conflict
// lookup, offline-handoff eligibility check, incumbent release, claimant write, and nodes.agent_id
// synchronization all happen atomically inside internal/db.Queries.ApplyAgentNodeBinding — see its
// doc. Errors are logged and swallowed: this runs on every Hello and heartbeat, so it must never
// fail message handling or disconnect the session over a binding hiccup.
//
// The claim is asserted on every heartbeat but written only when it differs from the last one this
// session applied verbatim (see appliedBinding), so a steady agent costs one transaction per
// session rather than one per heartbeat.
func (hub *Hub) bindAgentNode(ctx context.Context, sess *session, state, nodeID string) {
	claim := appliedBinding{state: state, nodeID: nodeID, set: true}
	if sess.lastBinding == claim {
		return
	}

	// Cleared before the attempt, so every path below that does not reach the end -- an error, a
	// preserved binding, a refused claim -- leaves it unset.
	sess.lastBinding = appliedBinding{}

	result, err := hub.queries.ApplyAgentNodeBinding(ctx, &db.ApplyAgentNodeBindingParams{
		AgentID:              sess.agentID,
		State:                state,
		NodeID:               nodeID,
		SessionID:            sess.sessionID,
		ObservedAt:           time.Now().UTC().Format(time.RFC3339),
		OfflineHandoffCutoff: time.Now().Add(-nodeBindingOfflineHandoffThreshold),
	})
	if err != nil {
		logger.L().Warn("apply agent node binding failed",
			slog.String("agent_id", sess.agentID),
			slog.String("err", err.Error()),
		)

		return
	}

	if result.RefusedByAgentID != "" {
		logger.L().Warn(
			"agent node binding claim refused: node already bound to another online agent",
			slog.String("agent_id", sess.agentID),
			slog.String("node_id", nodeID),
			slog.String("incumbent_agent_id", result.RefusedByAgentID),
		)

		return
	}

	if result.Preserved {
		return
	}

	sess.lastBinding = claim
}

// appliedBinding is the node-binding claim a session last saw applied exactly as made. It is set
// only then: a refused claim leaves this agent's row at unknown and must be retried every heartbeat
// (the offline handoff depends on it), and a preserved one left the row at something other than
// the claim, so neither may suppress the next write. Once set, nothing else can change the row
// while the session lives: another agent may take the node only after this one has been offline
// for nodeBindingOfflineHandoffThreshold, which ends the session first.
type appliedBinding struct {
	state  string
	nodeID string
	set    bool
}
