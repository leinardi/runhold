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

// Package workloads projects the inventory tables into the unit an operator actually thinks in: a
// Swarm service, a Compose service, or a standalone container.
//
// It is read-only. Nothing here mutates anything, and the actions a workload offers live on the
// existing per-resource endpoints — this package answers "what is deployed here", not "do something
// to it".
package workloads

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/composecap"
	"github.com/leinardi/runhold/internal/composelabels"
	"github.com/leinardi/runhold/internal/composeplan"
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/sessionsource"
)

// snapshot is every table this projection reads, taken together.
type snapshot struct {
	services    []db.Service
	tasks       []db.Task
	containers  []db.Container
	agents      []db.Agent
	nodes       []db.Node
	imageChecks []db.ImageCheck
	// releaseChecks is what release detection last found per resolved reference, read in the same
	// transaction as everything else: the release badge and the update badge sit side by side, and
	// a client would have no way to tell that one of them described a different moment.
	releaseChecks []db.ImageReleaseCheck
	// composeRows are the declared Compose project model and the coverage envelope it arrived in,
	// read here rather than through a second transaction of their own: `flags` is one of the fields
	// this endpoint promises describes the same moment as the rest, and orphan classification is
	// one of the flags.
	composeRows consumers.ComposeAuthorityRows
	// lastActions is the newest audit event per service, container and Compose service target, read
	// in the same transaction so the Last action sort describes the same moment as the rows it orders.
	lastActions []db.AuditLastAction
}

// readSnapshot reads every input table inside one explicit read transaction.
//
// Sequential sqlc calls are not snapshot-consistent: between listing services and listing their
// tasks an agent's inventory write can land, and the projection would then describe a service's
// replica count from one moment and its instances from another. Consistency is the entire reason
// this endpoint exists rather than the client joining four list calls itself, so it cannot be
// assembled from reads that disagree.
func readSnapshot(ctx context.Context, queries *db.Queries) (*snapshot, error) {
	readTx, qtx, err := queries.BeginTx(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin workload read transaction: %w", err)
	}

	defer func() { _ = readTx.Rollback() }()

	snap := &snapshot{}

	snap.services, err = qtx.ListServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}

	snap.tasks, err = qtx.ListTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}

	snap.containers, err = qtx.ListContainers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}

	snap.agents, err = qtx.ListAgents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}

	snap.nodes, err = qtx.ListNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}

	snap.imageChecks, err = qtx.ListImageChecks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list image checks: %w", err)
	}

	snap.releaseChecks, err = qtx.ListImageReleaseChecks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list image release checks: %w", err)
	}

	snap.composeRows.Agents = snap.agents

	snap.composeRows.Declarations, err = qtx.ListComposeProjectDeclarations(ctx)
	if err != nil {
		return nil, fmt.Errorf("list compose declarations: %w", err)
	}

	snap.composeRows.Coverage, err = qtx.ListComposeDeclarationCoverage(ctx)
	if err != nil {
		return nil, fmt.Errorf("list compose declaration coverage: %w", err)
	}

	snap.lastActions, err = qtx.ListAuditLastActionByTarget(ctx)
	if err != nil {
		return nil, fmt.Errorf("list audit last actions: %w", err)
	}

	err = readTx.Rollback()
	if err != nil {
		return nil, fmt.Errorf("close workload read transaction: %w", err)
	}

	return snap, nil
}

// lookups are the indexes the derivation needs, built once per request.
type lookups struct {
	agentStatus map[string]string
	// agentProtocol is what each agent advertises about itself, which is how "this agent will never
	// report Compose capability" is told apart from "it has not reported yet".
	agentProtocol map[string]int
	// composeCapability is each agent's stored capability report, absent for an agent that has not
	// sent one for its current session. Absence is never read as ineligible.
	composeCapability map[string]*composecap.Capability
	// composeReportSession is the hub session each stored report was made on, and composeSession is
	// the agent's live one. Both, because the fence is enforced in two places: the hub clears the
	// column on connect, and a reader still compares — a clear that failed and was logged, or a row
	// read concurrently with a reconnect, must not be able to produce an eligible answer.
	composeReportSession map[string]string
	composeSession       map[string]string
	nodeName             map[string]string
	// nodeAgent maps a Swarm node to the agent running on it, matched by hostname.
	//
	// A task's own agent_id is the agent that *reported* the snapshot — usually a manager — not
	// the agent on the node executing the task, so using it would report a workload as reachable
	// while the machine actually running it has no agent connected.
	nodeAgent map[string]string
	// checksByRef is keyed by the *resolved* reference the engine persisted under, not by a
	// service's declared image: two services can declare the same reference and resolve to
	// different images through a declared-image override, and a declared-ref lookup would pull one
	// service's check result — failures included — onto the other's row.
	checksByRef map[string][]db.ImageCheck
	// releasesByRef is keyed the same way, and for the same reason.
	releasesByRef map[string]db.ImageReleaseCheck
	// imageDefaults are the configured label defaults the policy read applies.
	imageDefaults labels.Defaults
	// tasksByService groups a service's tasks, which is where its instances' images and nodes come
	// from — the service row carries the spec, the tasks carry what is actually running.
	tasksByService map[string][]*db.Task
	// allTasksByService is every task Swarm retained for a service, shut-down and replaced ones
	// included. Status reads it, because a job's outcome lives on tasks whose desired state is no
	// longer complete and a crash loop on tasks that have already been replaced; so does the node
	// fallback for a service with no live task placed anywhere.
	allTasksByService map[string][]*db.Task
	// now is the moment the projection describes, for the questions that depend on how long ago a
	// task finished.
	now time.Time
	// composeAuthority is what each node's configured Compose projects declare. Nil when no
	// declaration authority is available, which suppresses the orphan flag rather than guessing.
	composeAuthority *consumers.ComposeAuthority
	// lastActionAt is the newest audit started_at per (target type, target id), keyed by
	// lastActionKey.
	lastActionAt map[string]string
}

// lastActionKey is the lastActionAt index for one audit target.
func lastActionKey(targetType audit.TargetType, targetID string) string {
	return string(targetType) + "\x00" + targetID
}

// latestAction is the newest audit time across the given targets, empty when none has one. The
// stored values are RFC3339 UTC text, so the lexical maximum is the chronological one.
func (lkp *lookups) latestAction(targetType audit.TargetType, targetIDs ...string) string {
	latest := ""

	for _, targetID := range targetIDs {
		if at := lkp.lastActionAt[lastActionKey(targetType, targetID)]; at > latest {
			latest = at
		}
	}

	return latest
}

// release returns the release row for a resolved reference, or nil when release detection has not
// answered for it. nil is the honest answer: an absent row means no release check has run, which
// the projection reports as no release object rather than as "nothing newer".
func (lkp *lookups) release(resolvedRef string) *db.ImageReleaseCheck {
	row, ok := lkp.releasesByRef[resolvedRef]
	if !ok {
		return nil
	}

	return &row
}

func buildLookups(
	snap *snapshot,
	defaults labels.Defaults,
	presence sessionsource.CurrentSessionSource,
) *lookups {
	lkp := &lookups{
		agentStatus:          make(map[string]string, len(snap.agents)),
		agentProtocol:        make(map[string]int, len(snap.agents)),
		composeCapability:    composeplan.Capabilities(snap.agents),
		composeReportSession: make(map[string]string, len(snap.agents)),
		composeSession:       make(map[string]string, len(snap.agents)),
		nodeName:             make(map[string]string, len(snap.nodes)),
		nodeAgent:            make(map[string]string, len(snap.nodes)),
		tasksByService:       make(map[string][]*db.Task),
		allTasksByService:    make(map[string][]*db.Task),
		now:                  time.Now().UTC(),
		checksByRef:          make(map[string][]db.ImageCheck),
		releasesByRef:        make(map[string]db.ImageReleaseCheck, len(snap.releaseChecks)),
		imageDefaults:        defaults,
		lastActionAt:         make(map[string]string, len(snap.lastActions)),
	}

	for idx := range snap.lastActions {
		row := &snap.lastActions[idx]
		lkp.lastActionAt[lastActionKey(audit.TargetType(row.TargetType), row.TargetID)] = row.LastActionAt
	}

	for idx := range snap.imageChecks {
		ref := snap.imageChecks[idx].ImageRef
		lkp.checksByRef[ref] = append(lkp.checksByRef[ref], snap.imageChecks[idx])
	}

	for idx := range snap.releaseChecks {
		lkp.releasesByRef[snap.releaseChecks[idx].ImageRef] = snap.releaseChecks[idx]
	}

	for idx := range snap.agents {
		agent := &snap.agents[idx]

		lkp.agentStatus[agent.AgentID] = agent.Status
		lkp.agentProtocol[agent.AgentID] = agent.ProtocolVersion

		if agent.ComposeCapabilitySession.Valid {
			lkp.composeReportSession[agent.AgentID] = agent.ComposeCapabilitySession.String
		}

		if presence != nil {
			session, connected := presence.CurrentSessionID(agent.AgentID)
			if connected {
				lkp.composeSession[agent.AgentID] = session
			}
		}
	}

	agentByHostname := make(map[string]string, len(snap.agents))
	for idx := range snap.agents {
		agentByHostname[snap.agents[idx].Hostname] = snap.agents[idx].AgentID
	}

	for idx := range snap.nodes {
		lkp.nodeName[snap.nodes[idx].NodeID] = snap.nodes[idx].Hostname

		if agentID, ok := agentByHostname[snap.nodes[idx].Hostname]; ok {
			lkp.nodeAgent[snap.nodes[idx].NodeID] = agentID
		}
	}

	// Only live tasks. Swarm retains shutdown and replaced tasks in the same table until they age
	// out, so an unfiltered set means a service that finished a rollout still carries its previous
	// image (reported as a mixed-image group, with refresh blocked), and one failed task from days
	// ago pins the service at "failed" forever. A job's tasks are live with a desired state of
	// "complete" — that is the state Swarm schedules them towards — and dropping them would leave a
	// finished job with no node and no image of its own.
	for idx := range snap.tasks {
		task := &snap.tasks[idx]
		if !task.ServiceID.Valid {
			continue
		}

		lkp.allTasksByService[task.ServiceID.String] = append(
			lkp.allTasksByService[task.ServiceID.String], task,
		)

		if task.DesiredState != "running" && task.DesiredState != taskStateComplete {
			continue
		}

		lkp.tasksByService[task.ServiceID.String] = append(
			lkp.tasksByService[task.ServiceID.String], task,
		)
	}

	return lkp
}

// composeQuery is what the capability decision is made from, assembled per agent and project.
func (lkp *lookups) composeQuery(agentID, project string) composecap.Query {
	return composecap.Query{
		ProtocolVersion: lkp.agentProtocol[agentID],
		Capability:      lkp.composeCapability[agentID],
		ReportSession:   lkp.composeReportSession[agentID],
		CurrentSession:  lkp.composeSession[agentID],
		ProjectName:     project,
	}
}

// isComposeOneOff reports whether a container is a Compose one-off.
//
// Docker writes "True", capitalised. The comparison is case-insensitive anyway: this is a label
// Runhold reads rather than writes, and misreading it would silently promote a one-shot command
// into a workload of its own.
func isComposeOneOff(lbls map[string]string) bool {
	return strings.EqualFold(lbls[composelabels.OneOff], "true")
}
