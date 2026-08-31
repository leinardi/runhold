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

	// composePublishes is whether an agent advertises a protocol that publishes Compose
	// declarations at all, and composeCurrent whether its latest envelope is one that may be
	// relied on. Kept apart because the difference between "never had anything to say" and "had
	// something to say and we do not have it" is the whole of composeUsable.
	composePublishes map[string]bool
	composeCurrent   map[string]bool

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

	prj.composeCoverage(snap, cov, now)
	prj.leaderCoverage(snap, cov)
	cov.liveAttachments, cov.liveReason = liveCoverage(snap, cov)

	return cov
}

// composeCoverage decides, per agent, whether its declared Compose project set may be relied on.
//
// The clauses mirror rowUsable's, for the same reasons: an incomplete envelope earns no credit, a
// envelope from a superseded connection is not current however recent it looks, an offline or
// degraded agent's statement is not current evidence, and a set older than the freshness window
// says what was true rather than what is.
func (prj *Projector) composeCoverage(snap *snapshot, cov *coverage, now time.Time) {
	cov.composePublishes = make(map[string]bool, len(snap.agents))
	cov.composeCurrent = make(map[string]bool, len(snap.composeCoverage))

	statusByAgent := make(map[string]string, len(snap.agents))

	for idx := range snap.agents {
		agent := &snap.agents[idx]
		statusByAgent[agent.AgentID] = agent.Status
		// What the agent says about itself, not what it omits -- the same rule capability
		// reporting uses to tell "will never send one" from "has not sent one yet".
		cov.composePublishes[agent.AgentID] = agent.ProtocolVersion >= wire.ProtocolVersionComposeDeclarations
	}

	for idx := range snap.composeCoverage {
		row := &snap.composeCoverage[idx]
		cov.composeCurrent[row.AgentID] = prj.composeRowUsable(row, statusByAgent[row.AgentID], now)
	}
}

// rowUsable is Step 1: every clause must hold, with no partial credit and no grace period beyond
// the single configured threshold.
func (prj *Projector) rowUsable(
	row *db.InventoryCoverage,
	agentStatus string,
	now time.Time,
) bool {
	return prj.reportUsable(&reportedSet{
		agentID:     row.AgentID,
		sessionID:   row.SessionID,
		complete:    row.Complete,
		collectedAt: row.CollectedAt,
	}, agentStatus, now)
}

// composeRowUsable applies the same clauses to a declared-project envelope. It is the same
// question about a different statement: whether what an agent said about its own state may still
// be relied on, right now.
func (prj *Projector) composeRowUsable(
	row *db.ComposeDeclarationCoverage,
	agentStatus string,
	now time.Time,
) bool {
	return prj.reportUsable(&reportedSet{
		agentID:     row.AgentID,
		sessionID:   row.SessionID,
		complete:    row.Complete,
		collectedAt: row.CollectedAt,
	}, agentStatus, now)
}

// reportedSet is the part of any agent-reported set the usability clauses actually read: who said
// it, on which connection, whether they got to the end of it, and when.
type reportedSet struct {
	agentID     string
	sessionID   string
	complete    bool
	collectedAt string
}

// reportUsable decides whether one reported set is current evidence.
//
// Shared by inventory coverage and Compose declarations because the clauses are not per-kind
// reasoning, they are what "still true" means for anything an agent said: a set the agent itself
// could not finish, a set from a connection that has been replaced, a set from an agent that is no
// longer healthy, and a set older than the freshness window are all statements about the past.
func (prj *Projector) reportUsable(
	report *reportedSet,
	agentStatus string,
	now time.Time,
) bool {
	// 1.2 — the agent's own collection did not complete, so whatever it did include is applied but
	// earns no coverage credit.
	if !report.complete {
		return false
	}

	// 1.3 — a set from a superseded connection is never current, however recent its collected_at.
	// "No live session" fails this too, which is the fail-closed direction.
	current, ok := prj.sessions.CurrentSessionID(report.agentID)
	if !ok || current != report.sessionID {
		return false
	}

	// 1.4 — degraded and offline agents are both unusable.
	if agentStatus != agentStatusOnline {
		return false
	}

	// 1.5 — freshness.
	collectedAt, err := time.Parse(time.RFC3339, report.collectedAt)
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
	required, unbound := requiredAgents(snap)
	if unbound != "" {
		return false, unbound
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

// composeUsable reports whether one agent's Compose declarations may be relied on, and why not.
//
// Three states, and the middle one is the reason this exists:
//
//   - The agent publishes declarations (it says so through its protocol version) and its latest
//     envelope is complete, current-session and fresh: its declarations are evidence, and a project
//     that declares a network or volume makes it in use even while every one of its containers is
//     stopped.
//   - The agent publishes declarations and its latest envelope is missing, partial, superseded or
//     stale: nothing here can distinguish "this project declares nothing" from "we could not ask",
//     so its resources cannot be called unused. Unknown, with the reason.
//   - The agent predates declaration publishing: it never had anything to say, so nothing changes
//     for it. That leaves the old honest limit standing for pre-v0.6 agents — a stopped Compose
//     project's network reads unused there — rather than turning every resource on every older
//     agent unknown, which would be strictness with no new evidence behind it.
func (cov *coverage) composeUsable(agentID string) (usable bool, reason string) {
	if !cov.composePublishes[agentID] {
		return true, ""
	}

	if cov.composeCurrent[agentID] {
		return true, ""
	}

	return false, fmt.Sprintf(
		"the agent %q has not reported a complete, current set of what its Compose projects declare",
		agentID,
	)
}

// composeFleetUsable is composeUsable for an answer no single agent owns.
//
// A swarm-scoped network can be declared by a project on any node, so it is only safe to call
// unused when every agent that could be running one has a current set. One agent that could not
// report leaves open the possibility that the project declaring this network is exactly the one
// that is missing.
//
// The agent set is the same one live container evidence requires, and for the same reason: an agent
// bound to a node the leader has marked departed is excluded, because requiring evidence from it
// would pin every swarm-scoped network to unknown forever after any node removal -- with nothing an
// operator could do about it short of deleting the agent row.
func (cov *coverage) composeFleetUsable(snap *snapshot) (usable bool, reason string) {
	required, unbound := requiredAgents(snap)
	if unbound != "" {
		return false, unbound
	}

	// In agent order, so two identical projections give the same reason rather than whichever the
	// map happened to yield first.
	agents := make([]string, 0, len(required))
	for agentID := range required {
		agents = append(agents, agentID)
	}

	sort.Strings(agents)

	for _, agentID := range agents {
		agentUsable, agentReason := cov.composeUsable(agentID)
		if !agentUsable {
			return false, agentReason
		}
	}

	return true, ""
}

// requiredAgents is the set of agents that could be running containers right now, and the reason
// the set cannot be built when a current member node has no agent bound to it.
//
// Derived rather than assumed, because neither "every enrolled agent" nor "every Swarm member node"
// is right on its own -- see liveCoverage, which this was extracted from so the fleet-wide Compose
// question asks about the same agents rather than about every row in the agents table.
func requiredAgents(snap *snapshot) (required map[string]bool, unboundReason string) {
	required = make(map[string]bool)

	for idx := range snap.nodes {
		node := &snap.nodes[idx]
		if !node.IsCurrentMember() {
			continue
		}

		agentID, bound := snap.agentForNode[node.NodeID]
		if !bound {
			return nil, fmt.Sprintf(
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

	return required, ""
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
