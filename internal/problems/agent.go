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
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
)

// agentProblems reports agents whose session is gone. The row carries the node so a client can link
// straight to it — node-local actions stay disabled until the heartbeat resumes, and the node page
// is where that is visible (ui/dashboard.md, ui/nodes.md).
func agentProblems(snap *Snapshot) []Problem {
	found := make([]Problem, 0, len(snap.Agents))

	for idx := range snap.Agents {
		agent := &snap.Agents[idx]
		if agent.Status != agentStatusOffline {
			continue
		}

		title := agent.DisplayName
		if title == "" {
			title = agent.Hostname
		}

		found = append(found, Problem{
			ID:         problemID(KindAgentOffline, string(audit.TargetAgent), agent.AgentID),
			Kind:       KindAgentOffline,
			Severity:   SeverityWarn,
			Title:      title,
			Detail:     "agent offline",
			TargetType: string(audit.TargetAgent),
			TargetID:   agent.AgentID,
			NodeID:     agent.NodeID.String,
			Since:      offlineSince(agent),
		})
	}

	return found
}

// offlineSince prefers the disconnect instant over the last heartbeat: OfflineSince is stamped the
// moment the session drops, while LastSeenAt is the last heartbeat before it, which can be a whole
// heartbeat interval earlier.
func offlineSince(agent *db.Agent) string {
	if agent.OfflineSince.Valid {
		return agent.OfflineSince.Time.UTC().Format(time.RFC3339)
	}

	if agent.LastSeenAt.Valid {
		return agent.LastSeenAt.Time.UTC().Format(time.RFC3339)
	}

	return ""
}
