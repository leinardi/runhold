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
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/leinardi/runhold/internal/db"
)

// ComposeProjectRef identifies one configured Compose project.
//
// The agent is part of the identity, never the project name alone: two nodes each running a project
// called "media" are running two unrelated projects, and one node's declarations say nothing about
// the other's containers.
type ComposeProjectRef struct {
	AgentID string
	Project string
}

// ComposeAuthority is what the fleet's configured Compose projects declare, restricted to the agents
// whose statement may be relied on right now.
//
// It exists so that anything asking "does this project still declare this service?" gets the same
// answer, derived from the same freshness rules as the consumer projection — the declarations, the
// coverage envelope they arrived in, and the session that envelope belongs to are one model, and a
// second implementation of it would eventually disagree with this one about whether an agent's
// statement is current.
//
// A project an agent has not configured is simply absent here, and absence is deliberately not an
// answer: `compose_projects` is the authoritative gate (docs/features/environments.md §3.2), so an
// unconfigured project is one Runhold was never told about rather than one that is gone.
type ComposeAuthority struct {
	// declaredServices holds, per configured project, the service names its Compose files declare.
	// Present only for agents whose latest declaration envelope is complete, current-session and
	// fresh: anything less cannot distinguish "this project no longer declares that service" from
	// "we could not ask".
	declaredServices map[ComposeProjectRef]map[string]bool
}

// ComposeAuthorityRows is the three row sets the authority is built from. Exported so a caller that
// already reads them inside its own transaction can hand them over instead of opening a second one —
// see BuildComposeAuthority.
type ComposeAuthorityRows struct {
	Agents       []db.Agent
	Declarations []db.ComposeProjectDeclaration
	Coverage     []db.ComposeDeclarationCoverage
}

// ComposeAuthority reads the declared project model and decides, per agent, whether it may be
// relied on.
//
// Separate from Project's snapshot because the two are asked at different times and about different
// things: this one answers a question about containers, and loading every network, volume, config
// and secret to answer it would make every container list pay for evidence it never reads.
func (prj *Projector) ComposeAuthority(ctx context.Context) (*ComposeAuthority, error) {
	rows, err := prj.loadComposeAuthorityRows(ctx)
	if err != nil {
		return nil, err
	}

	return prj.BuildComposeAuthority(rows), nil
}

// BuildComposeAuthority decides the same thing from rows the caller already has.
//
// The freshness clauses are the projector's, not the caller's: which envelopes count as current is
// one rule shared with the consumer projection, and a caller reimplementing it would eventually
// disagree with it.
func (prj *Projector) BuildComposeAuthority(rows *ComposeAuthorityRows) *ComposeAuthority {
	now := prj.now().UTC()

	statusByAgent := make(map[string]string, len(rows.Agents))
	for idx := range rows.Agents {
		statusByAgent[rows.Agents[idx].AgentID] = rows.Agents[idx].Status
	}

	usable := make(map[string]bool, len(rows.Coverage))

	for idx := range rows.Coverage {
		row := &rows.Coverage[idx]
		usable[row.AgentID] = prj.composeRowUsable(row, statusByAgent[row.AgentID], now)
	}

	auth := &ComposeAuthority{
		declaredServices: make(map[ComposeProjectRef]map[string]bool, len(rows.Declarations)),
	}

	for idx := range rows.Declarations {
		decl := &rows.Declarations[idx]
		if !usable[decl.AgentID] {
			continue
		}

		services := make(map[string]bool, len(decl.Services))
		for _, service := range decl.Services {
			services[service] = true
		}

		auth.declaredServices[ComposeProjectRef{
			AgentID: decl.AgentID,
			Project: decl.Project,
		}] = services
	}

	return auth
}

// OrphanedComposeContainer reports whether a Compose container is provably a leftover: its project
// is configured on the node it runs on, that node's declarations are current, and the project does
// not declare its service.
//
// Everything else answers false, because everything else is a guess:
//
//   - An unconfigured project is not evidence of anything. Runhold was never told what it declares,
//     and `compose_projects` is the authoritative gate for exactly this reason.
//   - An agent whose declaration envelope is missing, partial, superseded or stale cannot tell "the
//     service was removed from the file" from "we could not ask".
//   - A project that declares no services at all is treated as unprovable rather than as proof that
//     every one of its containers is an orphan. A Compose file with zero services is not valid, so
//     an empty set means the acquisition produced something unexpected — and reading it as "delete
//     all of these" is the single worst way to be wrong here.
//
// The asymmetry is the point. A missing badge understates what Runhold knows; a wrong one tells an
// operator to delete containers a deployment still owns.
//
// The nil receiver is a real case, not defensive padding: a caller with no projector wired has no
// declaration authority at all, which is the same "cannot prove it" answer as every branch below.
func (auth *ComposeAuthority) OrphanedComposeContainer(agentID, project, service string) bool {
	// Both Compose labels are required, matching the grouping rule: the project label alone can be
	// set by anything (`docker run --label` included) and does not mean Compose owns the container.
	if auth == nil || agentID == "" || project == "" || service == "" {
		return false
	}

	declared, configured := auth.declaredServices[ComposeProjectRef{
		AgentID: agentID,
		Project: project,
	}]
	if !configured || len(declared) == 0 {
		return false
	}

	return !declared[service]
}

// loadComposeAuthorityRows reads the three sets inside one read transaction, for the same reason
// the consumer projection does: a declaration set and the coverage row that says whether it is
// whole must come from one state of the world, or a snapshot landing between the two reads would be
// judged by the previous envelope's completeness.
func (prj *Projector) loadComposeAuthorityRows(
	ctx context.Context,
) (*ComposeAuthorityRows, error) {
	readTx, qtx, err := prj.queries.BeginTx(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin compose authority transaction: %w", err)
	}

	defer func() { _ = readTx.Rollback() }() // read-only: rollback is the normal exit

	rows := &ComposeAuthorityRows{}

	rows.Declarations, err = qtx.ListComposeProjectDeclarations(ctx)
	if err != nil {
		return nil, fmt.Errorf("list compose declarations: %w", err)
	}

	rows.Coverage, err = qtx.ListComposeDeclarationCoverage(ctx)
	if err != nil {
		return nil, fmt.Errorf("list compose declaration coverage: %w", err)
	}

	rows.Agents, err = qtx.ListAgents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}

	err = readTx.Rollback()
	if err != nil && !errors.Is(err, sql.ErrTxDone) {
		return nil, fmt.Errorf("close compose authority transaction: %w", err)
	}

	return rows, nil
}
