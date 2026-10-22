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
	"log/slog"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
)

// discoverTargets lists the services a job should evaluate. Scan jobs have no target selector and
// check every service; digest-refresh jobs apply the configured include/exclude label filters
// (empty filters match every service — scheduled digest refresh is opt-out, not opt-in, by
// default: eligibility is inferred by the policy engine, and there is deliberately no
// runhold.managed-style opt-in label).
func (rn *Runner) discoverTargets(ctx context.Context, job *JobDefinition) ([]db.Service, error) {
	all, err := rn.queries.ListServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}

	return filterDigestRefreshTargets(all, job), nil
}

// filterDigestRefreshTargets is discoverTargets' filtering step, factored out so
// ResolveJobTargets (targets.go) can reuse it against a services snapshot it already fetched
// once for every job, instead of each job re-querying ListServices.
func filterDigestRefreshTargets(all []db.Service, job *JobDefinition) []db.Service {
	if job.Type != JobTypeDigestRefresh {
		return all
	}

	sel := job.Targets.SwarmServices
	if len(sel.IncludeLabels) == 0 && len(sel.ExcludeLabels) == 0 {
		return all
	}

	filtered := make([]db.Service, 0, len(all))

	for idx := range all {
		if matchesLabels(
			labels.DecodeNullJSON(all[idx].Labels),
			sel.IncludeLabels,
			sel.ExcludeLabels,
		) {
			filtered = append(filtered, all[idx])
		}
	}

	return filtered
}

// discoverPruneTargets lists the nodes a prune job should evaluate: every node when
// job.PruneTargets resolves to "all" (the default), otherwise only the explicitly configured node
// IDs (maintenance.md §10.5). The resolved set is further narrowed by IncludeLabels/ExcludeLabels
// node-label matching (maintenance.md §10.8) so different node classes can be targeted
// independently of the explicit ID list.
func (rn *Runner) discoverPruneTargets(ctx context.Context, job *JobDefinition) ([]db.Node, error) {
	all, err := rn.queries.ListNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}

	return filterPruneTargets(all, job), nil
}

// filterPruneTargets is discoverPruneTargets' filtering step, factored out so ResolveJobTargets
// (targets.go) can reuse it against a nodes snapshot it already fetched once for every job.
func filterPruneTargets(all []db.Node, job *JobDefinition) []db.Node {
	byID := all

	if !job.PruneTargets.IsAll() {
		selected := make(map[string]bool, len(job.PruneTargets.Nodes))
		for _, nodeID := range job.PruneTargets.Nodes {
			selected[nodeID] = true
		}

		byID = make([]db.Node, 0, len(all))

		for idx := range all {
			if selected[all[idx].NodeID] {
				byID = append(byID, all[idx])
			}
		}
	}

	include := job.PruneTargets.IncludeLabels

	exclude := job.PruneTargets.ExcludeLabels
	if len(include) == 0 && len(exclude) == 0 {
		return byID
	}

	filtered := make([]db.Node, 0, len(byID))

	for idx := range byID {
		if matchesLabels(labels.DecodeNullJSON(byID[idx].Labels), include, exclude) {
			filtered = append(filtered, byID[idx])
		}
	}

	return filtered
}

// agentStatusByNodeAgentID returns a map of agentID → status, used to skip prune targets whose
// agent cannot currently reach its local Docker daemon (edge-cases.md §15.12).
func (rn *Runner) agentStatusByNodeAgentID(ctx context.Context) map[string]string {
	statusMap, err := rn.agentStatuses(ctx)
	if err != nil {
		logger.L().Warn("list agents for prune target evaluation", slog.String("err", err.Error()))

		return nil
	}

	return statusMap
}

// agentStatuses is agentStatusByNodeAgentID for a caller that must not read a failed lookup as an
// answer. A sweep degrades to reporting its targets as failed, which is honest for a set it was
// asked to visit; a single-node request would instead have to state that this node's agent is
// offline, which is a claim about the node rather than about the lookup.
func (rn *Runner) agentStatuses(ctx context.Context) (map[string]string, error) {
	agents, err := rn.queries.ListAgents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}

	statusMap := make(map[string]string, len(agents))

	for idx := range agents {
		statusMap[agents[idx].AgentID] = agents[idx].Status
	}

	return statusMap, nil
}
