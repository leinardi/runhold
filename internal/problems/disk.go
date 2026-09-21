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

package problems

import (
	"fmt"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
)

// percentScale converts a used/total ratio to the percentage the disk thresholds are expressed in.
const percentScale = 100

// diskProblems reports hosts whose Docker data root has crossed a configured threshold.
//
// A reading is used only when the agent could actually take one. An agent typically runs in a
// container without Docker's data root mounted into it, and that case reports disk_available = 0
// with no bytes at all — reading those NULLs as zero would render as a disk that is either entirely
// full or entirely empty, neither of which anybody measured.
//
// A reading from an offline or degraded agent is skipped for the same reason the containers of one
// are: the row stops moving the moment the session drops or the agent loses its Docker daemon, and
// what it last said is a frozen fact, not a current one. The agent is itself reported, which is the
// honest answer — Runhold does not know what that host's disk is doing now, and node-local actions
// are disabled until it comes back. A reading older than telemetry.disk.stale_after is skipped too,
// whatever the agent's status: an agent that stopped sampling still leaves its last row in place.
func diskProblems(snap *Snapshot, opts *Options) []Problem {
	nodesByAgent, hostnamesByAgent := agentHostIndex(snap)
	unreporting := unreportingAgents(snap.Agents)
	found := make([]Problem, 0, len(snap.Telemetry))

	for idx := range snap.Telemetry {
		reading := &snap.Telemetry[idx]
		if unreporting[reading.AgentID] {
			continue
		}

		// An online agent whose sampling was disabled or keeps failing leaves its last row behind;
		// past the window it is no longer a current fact about the disk.
		if !reading.FreshAt(opts.Now, opts.DiskStaleAfter) {
			continue
		}

		percent, ok := usedPercent(reading)
		if !ok {
			continue
		}

		severity, over := diskSeverity(percent, opts)
		if !over {
			continue
		}

		nodeID := nodesByAgent[reading.AgentID]
		targetType, targetID := string(audit.TargetNode), nodeID

		// A host running no Swarm has no node record to point at, so the row names the agent
		// instead. Reporting it under an empty node id would produce a link to nothing.
		if nodeID == "" {
			targetType, targetID = string(audit.TargetAgent), reading.AgentID
		}

		found = append(found, Problem{
			ID:         problemID(KindNodeDiskPressure, targetType, targetID),
			Kind:       KindNodeDiskPressure,
			Severity:   severity,
			Title:      hostnamesByAgent[reading.AgentID],
			Detail:     diskDetail(percent, reading.DockerRootDir),
			TargetType: targetType,
			TargetID:   targetID,
			NodeID:     nodeID,
			// Deliberately undated. Nothing records when the disk crossed the threshold — only
			// the latest reading is kept (migration 038 stores no series) — and reporting the
			// sample time would move `since` forward on every telemetry upsert, making a problem
			// that has persisted for days look like it started minutes ago.
		})
	}

	return found
}

func diskDetail(percent float64, root string) string {
	detail := fmt.Sprintf("disk %.0f%% used", percent)
	if root != "" {
		detail += " on " + root
	}

	return detail
}

// diskSeverity places a reading on the configured ladder. A non-positive threshold is not a
// threshold — 0% used is true of every disk that reports at all — so an unconfigured ladder reports
// nothing rather than reporting every host. Controller configuration rejects such values outright
// (config.validateTelemetryThresholds); this is what keeps a caller that supplies none from
// manufacturing a cluster-wide alarm.
func diskSeverity(percent float64, opts *Options) (severity Severity, over bool) {
	if opts.DiskCriticalPercent > 0 && percent >= float64(opts.DiskCriticalPercent) {
		return SeverityDanger, true
	}

	if opts.DiskWarnPercent > 0 && percent >= float64(opts.DiskWarnPercent) {
		return SeverityWarn, true
	}

	return "", false
}

func usedPercent(reading *db.AgentTelemetry) (percent float64, ok bool) {
	if !reading.DiskAvailable || !reading.DiskTotalBytes.Valid || !reading.DiskUsedBytes.Valid {
		return 0, false
	}

	if reading.DiskTotalBytes.Int64 <= 0 {
		return 0, false
	}

	return float64(
		reading.DiskUsedBytes.Int64,
	) / float64(
		reading.DiskTotalBytes.Int64,
	) * percentScale, true
}

// agentHostIndex maps each agent to the node it is bound to, if any, and to the name a person would
// call that host.
//
// The agent's own name wins: agents.display_name is what an operator called this host (migration
// 037) and it survives a rename of the machine, so it outranks both the agent's self-reported
// hostname and the node record's. The node's hostname is the fallback for an agent that supplied
// neither, which is the only case where it is the better of the two answers.
func agentHostIndex(snap *Snapshot) (nodes, hostnames map[string]string) {
	nodes = make(map[string]string, len(snap.Nodes))
	hostnames = make(map[string]string, len(snap.Agents))

	for idx := range snap.Agents {
		agent := &snap.Agents[idx]

		name := agent.DisplayName
		if name == "" {
			name = agent.Hostname
		}

		hostnames[agent.AgentID] = name
	}

	for idx := range snap.Nodes {
		node := &snap.Nodes[idx]
		if !node.AgentID.Valid || node.AgentID.String == "" {
			continue
		}

		nodes[node.AgentID.String] = node.NodeID

		if _, named := hostnames[node.AgentID.String]; !named {
			hostnames[node.AgentID.String] = node.Hostname
		}
	}

	return nodes, hostnames
}
