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

package consumers

import (
	"fmt"
	"sort"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// agentStatusOnline is the only agent status whose inventory can satisfy coverage. "degraded" is
// reachable over the transport but cannot reach Docker, so its inventory is stale by definition;
// "offline" speaks for itself.
const agentStatusOnline = "online"

// coverageKey identifies one (agent, inventory kind) coverage claim.
type coverageKey struct {
	agentID string
	kind    wire.InventoryKind
}

// coverage answers, per evidence source, whether the projection is entitled to conclude that a
// resource is unused. It implements Steps 1 and 2 of the algorithm in docs/features/data-model.md
// ("Coverage evaluation algorithm"), which is normative — this code does not get to redefine it.
type coverage struct {
	// usable is Step 1: whether a given agent's report of a given kind is currently trustworthy.
	usable map[coverageKey]bool

	// Leader-supplied evidence, tracked per kind rather than as one flag. Conflating them would
	// make a missing secret inventory turn every network answer unknown, which is exactly the
	// per-evidence-source model's opposite: each answer must depend only on the evidence it
	// actually rests on. Declared network references come from service inventory; a config's
	// answer needs service inventory (to know what references it) and config inventory (to trust
	// the row itself); a secret's, the same with secret inventory.
	leaderService bool
	leaderConfig  bool
	leaderSecret  bool
	leaderReason  map[wire.InventoryKind]string

	// liveAttachments covers the observed half — container network attachments across every agent
	// that could be running containers.
	liveAttachments bool
	liveReason      string
}

// declaredCovered reports whether the leader-supplied evidence of one kind is currently usable.
func (cov *coverage) declaredCovered(kind wire.InventoryKind) bool {
	switch kind {
	case wire.KindService:
		return cov.leaderService
	case wire.KindConfig:
		return cov.leaderConfig
	case wire.KindSecret:
		return cov.leaderSecret
	case wire.KindNode, wire.KindTask, wire.KindContainer, wire.KindNetwork, wire.KindVolume:
		return false
	default:
		return false
	}
}

// evaluateCoverage builds the coverage answer from persisted state plus the live hub lookups the
// algorithm's Steps 1.3 and 2 require (see SessionSource for why those two facts cannot be
// persisted).
func (prj *Projector) evaluateCoverage(snap *snapshot, now time.Time) *coverage {
	cov := &coverage{usable: make(map[coverageKey]bool, len(snap.coverageRows))}

	statusByAgent := make(map[string]string, len(snap.agents))
	for idx := range snap.agents {
		statusByAgent[snap.agents[idx].AgentID] = snap.agents[idx].Status
	}

	for idx := range snap.coverageRows {
		row := &snap.coverageRows[idx]
		key := coverageKey{agentID: row.AgentID, kind: wire.InventoryKind(row.Kind)}
		cov.usable[key] = prj.rowUsable(row, statusByAgent[row.AgentID], now)
	}

	prj.leaderCoverage(snap, cov)
	cov.liveAttachments, cov.liveReason = liveCoverage(snap, cov)

	return cov
}

// rowUsable is Step 1: every clause must hold, with no partial credit and no grace period beyond
// the single configured threshold.
func (prj *Projector) rowUsable(
	row *db.InventoryCoverage,
	agentStatus string,
	now time.Time,
) bool {
	// 1.2 — the agent's own collection of this kind did not complete, so whatever it did include
	// is applied but earns no coverage credit.
	if !row.Complete {
		return false
	}

	// 1.3 — a row from a superseded connection is never current, however recent its collected_at.
	// "No live session" fails this too, which is the fail-closed direction.
	current, ok := prj.sessions.CurrentSessionID(row.AgentID)
	if !ok || current != row.SessionID {
		return false
	}

	// 1.4 — degraded and offline agents are both unusable.
	if agentStatus != agentStatusOnline {
		return false
	}

	// 1.5 — freshness.
	collectedAt, err := time.Parse(time.RFC3339, row.CollectedAt)
	if err != nil {
		// An unparseable timestamp cannot establish freshness, so it does not.
		return false
	}

	age := now.Sub(collectedAt)

	// A timestamp in the future is rejected outright rather than being allowed to satisfy the
	// window with a negative age. collected_at is the agent's own clock, and an agent running
	// fast would otherwise keep coverage "fresh" indefinitely no matter how long ago it actually
	// reported — turning stale evidence into `safe` answers, which is the one direction this
	// whole model exists to prevent.
	//
	// The opposite skew needs no guard: an agent running slow makes its own coverage look older
	// than it is, which yields `unknown`. Erring toward unknown is always allowed.
	if age < 0 {
		return false
	}

	return age < prj.staleAfter
}

// leaderCoverage is Step 2 for leader-only evidence: config and secret declarations, and the Swarm
// service network references that supply the declared half of a network's answer. Only the session
// currently holding confirmed cluster-wide authority can supply any of them.
//
// Each kind is decided on its own. Requiring all three for every answer would let a single missing
// secret inventory turn every network in the deployment unknown, which defeats the per-evidence-
// source model this whole design exists to provide.
//
// A deployment with no Swarm *right now* is covered vacuously. There is nothing for a leader to
// report: Docker config and secret objects are Swarm-only, and a host outside a Swarm runs no Swarm
// services, so requiring leader evidence there would pin every network on a plain Compose host to
// unknown forever.
func (prj *Projector) leaderCoverage(snap *snapshot, cov *coverage) {
	cov.leaderReason = make(map[wire.InventoryKind]string, 3)

	presence, presenceReason := prj.swarmPresence(snap)

	switch presence {
	case swarmAbsent:
		cov.leaderService = true
		cov.leaderConfig = true
		cov.leaderSecret = true

		return
	case swarmUnknown:
		for _, kind := range []wire.InventoryKind{
			wire.KindService, wire.KindConfig, wire.KindSecret,
		} {
			cov.leaderReason[kind] = presenceReason
		}

		return
	case swarmPresent:
	}

	holder, ok := prj.sessions.ClusterAuthorityAgentID()
	if !ok {
		const reason = "no agent currently holds confirmed Swarm cluster authority"

		for _, kind := range []wire.InventoryKind{
			wire.KindService, wire.KindConfig, wire.KindSecret,
		} {
			cov.leaderReason[kind] = reason
		}

		return
	}

	covered := map[wire.InventoryKind]bool{}

	for _, kind := range []wire.InventoryKind{
		wire.KindService, wire.KindConfig, wire.KindSecret,
	} {
		covered[kind] = cov.agentKindUsable(holder, kind)
		if !covered[kind] {
			cov.leaderReason[kind] = fmt.Sprintf(
				"the cluster-authority agent %q has no fresh, complete %s inventory",
				holder, kind,
			)
		}
	}

	cov.leaderService = covered[wire.KindService]
	cov.leaderConfig = covered[wire.KindConfig]
	cov.leaderSecret = covered[wire.KindSecret]
}

// liveCoverage is Step 2 for observed evidence: a fresh container snapshot from every agent that
// could be running containers.
//
// That set is derived rather than assumed, because neither "every enrolled agent" nor "every Swarm
// member node" is right on its own:
//
//   - every node a confirmed leader reports as a current member must have an agent bound to it, and
//     that agent must have fresh container coverage. A member node with no binding is an uncovered
//     hole — its containers are unaccounted for, which is not the same as it having none.
//   - every agent that is NOT bound to a Swarm node is required too: a plain Compose host, or an
//     agent whose Swarm identity is still unknown, runs containers no node list mentions.
//
// An agent bound to a node the leader has marked departed is excluded: the authoritative membership
// list says that node has left, and requiring evidence from it would pin coverage to "incomplete"
// forever after any node removal.
func liveCoverage(snap *snapshot, cov *coverage) (covered bool, reason string) {
	required := make(map[string]bool)

	for idx := range snap.nodes {
		node := &snap.nodes[idx]
		if !node.IsCurrentMember() {
			continue
		}

		agentID, bound := snap.agentForNode[node.NodeID]
		if !bound {
			return false, fmt.Sprintf(
				"node %q is a current Swarm member but no agent is bound to it",
				node.NodeID,
			)
		}

		required[agentID] = true
	}

	for idx := range snap.agents {
		agentID := snap.agents[idx].AgentID
		if _, boundToNode := snap.nodeForAgent[agentID]; !boundToNode {
			required[agentID] = true
		}
	}

	// Sorted so the reported reason is deterministic when several agents are uncovered — an
	// unstable reason string would churn API responses for an unchanged cluster.
	agentIDs := make([]string, 0, len(required))
	for agentID := range required {
		agentIDs = append(agentIDs, agentID)
	}

	sort.Strings(agentIDs)

	for _, agentID := range agentIDs {
		if !cov.usable[coverageKey{agentID: agentID, kind: wire.KindContainer}] {
			return false, fmt.Sprintf(
				"agent %q has no fresh, complete container inventory",
				agentID,
			)
		}
	}

	return true, ""
}

// agentKindUsable reports Step 1's answer for one (agent, kind) pair, treating an agent that has
// never reported the kind at all as unusable — absence of a row is absence of evidence.
func (cov *coverage) agentKindUsable(agentID string, kind wire.InventoryKind) bool {
	return cov.usable[coverageKey{agentID: agentID, kind: kind}]
}

// swarmKnowledge is what the projection knows about whether this deployment is a Swarm right now.
// It is deliberately three-valued: "no binding has been reported" and "an agent definitively
// reported it is not in a Swarm" are different facts, and collapsing them is exactly the
// conflation the binding model forbids.
type swarmKnowledge int

const (
	// swarmUnknown means the evidence does not settle it. Treated as "a leader may be required",
	// which is the fail-closed direction: it yields unknown rather than a vacuous safe.
	swarmUnknown swarmKnowledge = iota
	// swarmPresent means positive current evidence of a Swarm.
	swarmPresent
	// swarmAbsent means every agent that could tell us has definitively said it is not in a Swarm.
	swarmAbsent
)

// swarmPresence decides, from current evidence only, whether leader-supplied evidence can be
// required at all.
//
// Positive evidence, any one of which settles it:
//
//   - a node a confirmed leader still vouches for (`IsCurrentMember`). A retained departed-node row
//     does not count: rows survive departure by design, so their existence would demand a cluster
//     authority that a deployment which has left Swarm can never have again.
//   - a config or secret object, which can only exist in a Swarm.
//   - an agent whose binding says `swarm_node` **on its current session**. The session fence is the
//     point: a binding outlives the connection that reported it, so an unfenced one would keep
//     asserting a Swarm long after the agent that claimed it disconnected.
//
// Absence is only concluded from a definitive report, never from silence: every enrolled agent must
// have a `non_swarm` binding on its current session. An agent that is offline, or that predates
// binding reports, therefore leaves the answer unknown rather than granting vacuous coverage — the
// binding model's own rule is that `unknown` is never conflated with `non_swarm`, and a startup or
// rolling upgrade where nothing has reported yet is precisely when a fail-open answer would be
// wrong.
func (prj *Projector) swarmPresence(snap *snapshot) (known swarmKnowledge, reason string) {
	if snap.memberNodePresent {
		return swarmPresent, ""
	}

	if len(snap.configIDs) > 0 || len(snap.secretIDs) > 0 {
		return swarmPresent, ""
	}

	definitivelyOut := len(snap.agents) > 0

	for idx := range snap.agents {
		agentID := snap.agents[idx].AgentID

		binding, ok := snap.bindingByAgent[agentID]
		if !ok {
			definitivelyOut = false

			continue
		}

		current, live := prj.sessions.CurrentSessionID(agentID)
		if !live || current != binding.SessionID {
			// A binding from a superseded or ended session is not current evidence of anything,
			// in either direction.
			definitivelyOut = false

			continue
		}

		if binding.State == db.AgentNodeBindingStateSwarmNode {
			return swarmPresent, ""
		}

		if binding.State != db.AgentNodeBindingStateNonSwarm {
			// "unknown" — the agent could not reach Docker when it last reported.
			definitivelyOut = false
		}
	}

	if definitivelyOut {
		return swarmAbsent, ""
	}

	return swarmUnknown, "whether this deployment is a Swarm is not currently established: " +
		"no confirmed member node, and not every agent has reported a current non-Swarm binding"
}
