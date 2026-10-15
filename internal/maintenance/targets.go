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

package maintenance

import (
	"context"
	"fmt"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/labels"
)

// AgentStateNone reports a node with no agent enrolled at all — distinct from "offline" (agent
// enrolled but its websocket is disconnected).
const AgentStateNone = "none"

// JobTargetNode identifies one node a job would currently target, and its agent's live
// reachability (mirrors agents.status, plus AgentStateNone).
type JobTargetNode struct {
	// NodeID is the Swarm node this target lives on, empty for a target whose host has none — a
	// plain Docker host is not a Swarm node, and putting an agent ID here would hand every client a
	// value it would resolve as a node and find nothing.
	NodeID string
	// AgentID names the host instead when NodeID is empty. One of the two is always set.
	AgentID    string
	Hostname   string
	AgentState string
}

// JobTargets is what a job would currently act on: the nodes it reaches and, for a job that acts on
// workloads, how many of them.
type JobTargets struct {
	Nodes []JobTargetNode
	// WorkloadCount is the number of workloads a digest-refresh run would evaluate right now — the
	// same discovery and label filters the run applies, so it matches a run's scanned count. Nil for
	// a job that acts on nodes (prune) or reads registries (scan): neither has a workload set.
	WorkloadCount *int
}

// ResolveJobTargets returns the current targets for every configured job, keyed by job
// name. It fetches nodes/services/agents once regardless of how many jobs exist — reused against
// each job's own filters — rather than letting each job's resolution re-query independently.
//
// Per-type semantics (maintenance.md §10.11):
//   - scan: read-only and controller-side, never dispatches to a node — always empty.
//   - digest_refresh: the nodes its enabled target kinds resolve to — Swarm services hosted on a
//     node, Compose workloads owned by an agent, or both. A kind that is disabled contributes no
//     nodes, because the job will never dispatch to them.
//   - prune: the resolved node list itself (discoverPruneTargets).
func (rn *Runner) ResolveJobTargets(ctx context.Context) (map[string]JobTargets, error) {
	nodes, err := rn.queries.ListNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}

	services, err := rn.queries.ListServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}

	// Read once for every job, and only when some job asks for it: a fleet's Compose workloads are
	// the other half of what a digest-refresh job can target, but a deployment with no such job
	// should not pay a container-table scan to be told so.
	var containers []db.Container

	if rn.anyComposeTargets() {
		containers, err = rn.queries.ListContainers(ctx)
		if err != nil {
			return nil, fmt.Errorf("list containers: %w", err)
		}
	}

	// A failed read fails the call rather than answering with an empty status map, which is a
	// change from the helper this replaced: with no agent rows every node reads as having no agent
	// at all, and a jobs list that reported the whole fleet unreachable because of one transient
	// read would be worse than one that reported nothing.
	agents, err := rn.queries.ListAgents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}

	agentByID := make(map[string]*db.Agent, len(agents))
	agentStatus := make(map[string]string, len(agents))

	for idx := range agents {
		agentByID[agents[idx].AgentID] = &agents[idx]
		agentStatus[agents[idx].AgentID] = agents[idx].Status
	}

	nodeByAgentID := make(map[string]*db.Node, len(nodes))
	for idx := range nodes {
		if nodes[idx].AgentID.Valid {
			nodeByAgentID[nodes[idx].AgentID.String] = &nodes[idx]
		}
	}

	result := make(map[string]JobTargets, len(rn.jobs))

	for name := range rn.jobs {
		job := rn.jobs[name]

		switch job.Type {
		case JobTypeScan:
			result[name] = JobTargets{Nodes: []JobTargetNode{}}
		case JobTypePrune:
			result[name] = JobTargets{
				Nodes: pruneTargetNodes(filterPruneTargets(nodes, &job), agentStatus),
			}
		case JobTypeDigestRefresh:
			result[name] = digestRefreshTargets(
				&job, services, containers, agentByID, nodeByAgentID, agentStatus)
		}
	}

	return result, nil
}

// anyComposeTargets reports whether any configured job would act on Compose workloads.
func (rn *Runner) anyComposeTargets() bool {
	for name := range rn.jobs {
		job := rn.jobs[name]
		if job.Type == JobTypeDigestRefresh && job.Targets.ComposeContainers.Enabled {
			return true
		}
	}

	return false
}

func resolveAgentState(node *db.Node, agentStatus map[string]string) string {
	if !node.AgentID.Valid {
		return AgentStateNone
	}

	status, ok := agentStatus[node.AgentID.String]
	if !ok {
		return AgentStateNone
	}

	return status
}

func pruneTargetNodes(nodes []db.Node, agentStatus map[string]string) []JobTargetNode {
	targets := make([]JobTargetNode, 0, len(nodes))

	for idx := range nodes {
		targets = append(targets, JobTargetNode{
			NodeID:     nodes[idx].NodeID,
			Hostname:   nodes[idx].Hostname,
			AgentState: resolveAgentState(&nodes[idx], agentStatus),
		})
	}

	return targets
}

// digestRefreshTargets is the node set a digest-refresh job would act on, and how many workloads,
// from the kinds it enables.
//
// Both halves are gated, because a job that names one kind must not be reported as targeting the
// other's nodes: a Compose-only job shown as covering every Swarm-service node would describe work
// it will never do, and the nodes its Compose targets actually live on would be missing.
func digestRefreshTargets(
	job *JobDefinition,
	services []db.Service,
	containers []db.Container,
	agents map[string]*db.Agent,
	nodeByAgentID map[string]*db.Node,
	agentStatus map[string]string,
) JobTargets {
	targets := []JobTargetNode{}
	seen := map[string]bool{}
	workloads := 0

	if job.Targets.SwarmServices.Enabled {
		inScope := filterDigestRefreshTargets(services, job)
		workloads += len(inScope)
		targets = appendTargetNodes(
			targets,
			seen,
			digestRefreshTargetNodes(inScope, nodeByAgentID, agentStatus),
		)
	}

	if job.Targets.ComposeContainers.Enabled {
		inScope := composeTargetsInScope(job, containers)
		workloads += len(inScope)
		targets = appendTargetNodes(targets, seen,
			composeTargetNodes(inScope, agents, nodeByAgentID, agentStatus))
	}

	return JobTargets{Nodes: targets, WorkloadCount: &workloads}
}

// composeTargetsInScope is the Compose workloads this job's label filters admit — every one of
// them is a line in a run, whether or not its host can be resolved.
func composeTargetsInScope(job *JobDefinition, containers []db.Container) []composeTarget {
	candidates := composeTargets(containers)
	inScope := make([]composeTarget, 0, len(candidates))

	for idx := range candidates {
		if matchesLabels(labels.DecodeJSON(candidates[idx].labels),
			job.Targets.ComposeContainers.IncludeLabels,
			job.Targets.ComposeContainers.ExcludeLabels) {
			inScope = append(inScope, candidates[idx])
		}
	}

	return inScope
}

// composeTargetNodes is the nodes the given Compose workloads run on.
func composeTargetNodes(
	candidates []composeTarget,
	agents map[string]*db.Agent,
	nodeByAgentID map[string]*db.Node,
	agentStatus map[string]string,
) []JobTargetNode {
	targets := make([]JobTargetNode, 0, len(candidates))

	for idx := range candidates {
		target := &candidates[idx]

		node, bound := nodeByAgentID[target.agentID]
		if bound {
			targets = append(targets, JobTargetNode{
				NodeID:     node.NodeID,
				Hostname:   node.Hostname,
				AgentState: resolveAgentState(node, agentStatus),
			})

			continue
		}

		// A standalone Docker host has no node row at all — nodes come from Swarm, and a
		// non-manager reports none — and that is the deployment Compose refresh is documented for.
		// Reporting no target node there would say a job that dispatches on every tick reaches
		// nothing, so the agent itself stands in for its host.
		agent, known := agents[target.agentID]
		if !known {
			continue
		}

		targets = append(targets, JobTargetNode{
			AgentID:    agent.AgentID,
			Hostname:   agent.Hostname,
			AgentState: agentStatus[agent.AgentID],
		})
	}

	return targets
}

// appendTargetNodes merges one kind's nodes into the job's set, once each: a node hosting both a
// Swarm service and a Compose workload is one node the job targets, not two.
func appendTargetNodes(
	into []JobTargetNode,
	seen map[string]bool,
	more []JobTargetNode,
) []JobTargetNode {
	for _, node := range more {
		// Keyed on whichever identity the target carries, and kept in separate namespaces: an agent
		// ID and a node ID are different kinds of name, and a collision between them would drop a
		// real target.
		key := "node:" + node.NodeID
		if node.NodeID == "" {
			key = "agent:" + node.AgentID
		}

		if seen[key] {
			continue
		}

		seen[key] = true

		into = append(into, node)
	}

	return into
}

// digestRefreshTargetNodes resolves the node hosting each service via the service's own agent ID
// (services carry an agent ID, not a node ID — see internal/db/models.go), deduplicated since
// several services commonly share one node.
func digestRefreshTargetNodes(
	services []db.Service,
	nodeByAgentID map[string]*db.Node,
	agentStatus map[string]string,
) []JobTargetNode {
	seen := make(map[string]bool, len(services))
	targets := make([]JobTargetNode, 0, len(services))

	for idx := range services {
		if !services[idx].AgentID.Valid {
			continue
		}

		node, ok := nodeByAgentID[services[idx].AgentID.String]
		if !ok || seen[node.NodeID] {
			continue
		}

		seen[node.NodeID] = true
		targets = append(targets, JobTargetNode{
			NodeID:     node.NodeID,
			Hostname:   node.Hostname,
			AgentState: resolveAgentState(node, agentStatus),
		})
	}

	return targets
}
