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
)

// AgentStateNone reports a node with no agent enrolled at all — distinct from "offline" (agent
// enrolled but its websocket is disconnected).
const AgentStateNone = "none"

// JobTargetNode identifies one node a job would currently target, and its agent's live
// reachability (mirrors agents.status, plus AgentStateNone).
type JobTargetNode struct {
	NodeID     string
	Hostname   string
	AgentState string
}

// ResolveJobTargets returns the current target node set for every configured job, keyed by job
// name. It fetches nodes/services/agents once regardless of how many jobs exist — reused against
// each job's own filters — rather than letting each job's resolution re-query independently.
//
// Per-type semantics (maintenance.md §10.11):
//   - scan: read-only and controller-side, never dispatches to a node — always empty.
//   - digest_refresh: nodes hosting the label-filtered service set (discoverTargets).
//   - prune: the resolved node list itself (discoverPruneTargets).
func (rn *Runner) ResolveJobTargets(ctx context.Context) (map[string][]JobTargetNode, error) {
	nodes, err := rn.queries.ListNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}

	services, err := rn.queries.ListServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}

	agentStatus := rn.agentStatusByNodeAgentID(ctx)

	nodeByAgentID := make(map[string]*db.Node, len(nodes))
	for idx := range nodes {
		if nodes[idx].AgentID.Valid {
			nodeByAgentID[nodes[idx].AgentID.String] = &nodes[idx]
		}
	}

	result := make(map[string][]JobTargetNode, len(rn.jobs))

	for name := range rn.jobs {
		job := rn.jobs[name]

		switch job.Type {
		case JobTypeScan:
			result[name] = []JobTargetNode{}
		case JobTypePrune:
			result[name] = pruneTargetNodes(filterPruneTargets(nodes, &job), agentStatus)
		case JobTypeDigestRefresh:
			result[name] = digestRefreshTargetNodes(
				filterDigestRefreshTargets(services, &job),
				nodeByAgentID,
				agentStatus,
			)
		}
	}

	return result, nil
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
