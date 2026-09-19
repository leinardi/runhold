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
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/redact"
)

const (
	// degradedDetailBase is the evidence line for a degraded agent, extended with the Docker error
	// the agent reported when there is one.
	degradedDetailBase = "docker daemon unreachable"
	// maxDetailRunes caps a degraded row's detail. Problem.Detail renders as a single ellipsised
	// line, and the stock Docker connection error is already about 95 characters long.
	maxDetailRunes = 160
	detailEllipsis = "…"
)

// whitespaceRuns matches the line breaks and tabs a multi-line Docker error carries.
//
//nolint:gochecknoglobals // compiled once, never mutated
var whitespaceRuns = regexp.MustCompile(`[\r\n\t]+`)

// agentProblems reports agents that have stopped reporting: offline ones, whose session is gone,
// and degraded ones, which are connected but cannot reach their local Docker daemon. The row carries
// the node so a client can link straight to it — node-local actions stay disabled until the agent
// recovers, and the node page is where that is visible (ui/dashboard.md, ui/nodes.md).
func agentProblems(snap *Snapshot) []Problem {
	found := make([]Problem, 0, len(snap.Agents))

	for idx := range snap.Agents {
		prob, ok := agentProblem(&snap.Agents[idx])
		if ok {
			found = append(found, prob)
		}
	}

	return found
}

// agentProblem is the row for one agent, if its status is a problem.
func agentProblem(agent *db.Agent) (Problem, bool) {
	var (
		kind   Kind
		detail string
		since  string
	)

	// A revoked agent is offline by construction — revocation tears its session down — but that is
	// an operator's decision, not a fault, and the row is kept only so its history stays attached.
	// Reporting it would leave a permanent warning on the dashboard for every credential ever
	// withdrawn, with no action available to clear it.
	if agent.RevokedAt.Valid {
		return Problem{}, false
	}

	switch agent.Status {
	case agentStatusOffline:
		kind, detail, since = KindAgentOffline, "agent offline", offlineSince(agent)
	case agentStatusDegraded:
		// Degraded is its own kind rather than a variant of offline: the session is up, but the
		// agent cannot reach Docker, so its inventory has stopped moving and node-local actions are
		// blocked (docs/features/ui/nodes.md#agent-status). A separate kind also gives it a separate
		// problem ID, so a transition to or from offline reads as one row replacing another.
		//
		// Since stays empty on purpose. Nothing records when the agent became degraded, and
		// LastSeenAt is the last successful heartbeat — still moving — so using it would make the
		// row look like it began seconds ago on every poll.
		kind, detail = KindAgentDegraded, degradedDetail(agent)
	default:
		return Problem{}, false
	}

	title := agent.DisplayName
	if title == "" {
		title = agent.Hostname
	}

	return Problem{
		ID:         problemID(kind, string(audit.TargetAgent), agent.AgentID),
		Kind:       kind,
		Severity:   SeverityWarn,
		Title:      title,
		Detail:     detail,
		TargetType: string(audit.TargetAgent),
		TargetID:   agent.AgentID,
		NodeID:     agent.NodeID.String,
		Since:      since,
	}, true
}

// degradedDetail is the evidence line for a degraded agent: the fixed base, followed by the Docker
// error the agent reported when one was recorded.
func degradedDetail(agent *db.Agent) string {
	if !agent.LastError.Valid || strings.TrimSpace(agent.LastError.String) == "" {
		return degradedDetailBase
	}

	prefix := degradedDetailBase + ": "

	return prefix + sanitiseDockerError(
		agent.LastError.String,
		maxDetailRunes-utf8.RuneCountInString(prefix),
	)
}

// sanitiseDockerError makes a recorded Docker error fit for a one-line, exported detail. URL
// userinfo is redacted first — the controller redacts it before storing, but rows written by older
// controllers may still carry DOCKER_HOST credentials — then line breaks and tabs collapse to single
// spaces, and the result is cut to limit runes, with an ellipsis marking the cut.
func sanitiseDockerError(raw string, limit int) string {
	clean := redact.Credentials(raw)
	clean = strings.TrimSpace(whitespaceRuns.ReplaceAllString(clean, " "))

	if utf8.RuneCountInString(clean) <= limit {
		return clean
	}

	return string([]rune(clean)[:limit]) + detailEllipsis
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
