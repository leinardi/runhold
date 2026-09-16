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

package problems_test

import (
	"database/sql"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/problems"
)

func TestAgentOffline(t *testing.T) {
	t.Parallel()

	offlineAt := testNow.Add(-20 * time.Minute)
	snap := &problems.Snapshot{Agents: []db.Agent{{
		AgentID:      testAgentID,
		Hostname:     "worker-1",
		DisplayName:  "Kitchen NUC",
		Status:       "offline",
		NodeID:       text("node1"),
		OfflineSince: sql.NullTime{Time: offlineAt, Valid: true},
		LastSeenAt:   sql.NullTime{Time: testNow.Add(-time.Hour), Valid: true},
	}}}

	prob := find(t, problems.Project(snap, testOptions()), problems.KindAgentOffline)
	if prob.Title != "Kitchen NUC" {
		t.Errorf("title = %q, want the operator-facing name", prob.Title)
	}

	if prob.NodeID != "node1" {
		t.Errorf("nodeId = %q", prob.NodeID)
	}

	// OfflineSince is stamped at the disconnect; LastSeenAt can be a whole heartbeat earlier.
	if prob.Since != offlineAt.Format(time.RFC3339) {
		t.Errorf("since = %q, want the disconnect instant", prob.Since)
	}
}

func TestOnlineAgentIsNotAProblem(t *testing.T) {
	t.Parallel()

	snap := &problems.Snapshot{
		Agents: []db.Agent{{AgentID: testAgentID, Hostname: "worker-1", Status: "online"}},
	}
	if len(problems.Project(snap, testOptions())) != 0 {
		t.Error("an online agent is not a problem")
	}
}

func degradedAgent(lastError string) db.Agent {
	return db.Agent{
		AgentID:     testAgentID,
		Hostname:    "worker-1",
		DisplayName: "Kitchen NUC",
		Status:      "degraded",
		NodeID:      text("node1"),
		LastError:   text(lastError),
		LastSeenAt:  sql.NullTime{Time: testNow.Add(-5 * time.Second), Valid: true},
	}
}

const dockerError = "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?"

func TestAgentDegraded(t *testing.T) {
	t.Parallel()

	snap := &problems.Snapshot{Agents: []db.Agent{degradedAgent(dockerError)}}

	prob := find(t, problems.Project(snap, testOptions()), problems.KindAgentDegraded)
	if prob.Severity != problems.SeverityWarn {
		t.Errorf("severity = %q, want warn", prob.Severity)
	}

	if !strings.Contains(prob.Detail, "docker daemon unreachable") ||
		!strings.Contains(prob.Detail, dockerError) {
		t.Errorf("detail = %q, want the base and the Docker error", prob.Detail)
	}

	// Nothing dates the start of a degraded state, and LastSeenAt keeps moving while the agent
	// heartbeats — reporting it would make the row look new on every poll.
	if prob.Since != "" {
		t.Errorf("since = %q, want empty", prob.Since)
	}

	if prob.NodeID != "node1" {
		t.Errorf("nodeId = %q", prob.NodeID)
	}

	if prob.Title != "Kitchen NUC" {
		t.Errorf("title = %q, want the operator-facing name", prob.Title)
	}
}

func TestAgentDegradedWithoutLastError(t *testing.T) {
	t.Parallel()

	for _, lastError := range []string{"", "   "} {
		agent := degradedAgent("")
		agent.LastError = sql.NullString{String: lastError, Valid: lastError != ""}

		snap := &problems.Snapshot{Agents: []db.Agent{agent}}

		prob := find(t, problems.Project(snap, testOptions()), problems.KindAgentDegraded)
		if prob.Detail != "docker daemon unreachable" {
			t.Errorf("detail = %q, want the bare base", prob.Detail)
		}
	}
}

func TestAgentDegradedRedactsCredentials(t *testing.T) {
	t.Parallel()

	snap := &problems.Snapshot{Agents: []db.Agent{
		degradedAgent(
			"error during connect: Get \"tcp://user:hunter2@host:2376/v1.47/_ping\": dial tcp: lookup host: no such host",
		),
	}}

	prob := find(t, problems.Project(snap, testOptions()), problems.KindAgentDegraded)
	if strings.Contains(prob.Detail, "hunter2") || strings.Contains(prob.Detail, "user:") {
		t.Errorf("detail leaks credentials: %q", prob.Detail)
	}

	if !strings.Contains(prob.Detail, "tcp://***@host:2376") {
		t.Errorf("detail = %q, want the host kept with userinfo redacted", prob.Detail)
	}
}

func TestAgentDegradedDetailIsTruncated(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("é", 200) + "\n\t" + strings.Repeat("x", 300)
	snap := &problems.Snapshot{Agents: []db.Agent{degradedAgent(long)}}

	prob := find(t, problems.Project(snap, testOptions()), problems.KindAgentDegraded)

	if !strings.HasSuffix(prob.Detail, "…") {
		t.Errorf("detail = %q, want an ellipsis marking the cut", prob.Detail)
	}

	if runes := utf8.RuneCountInString(strings.TrimSuffix(prob.Detail, "…")); runes > 160 {
		t.Errorf("detail is %d runes before the ellipsis, want at most 160", runes)
	}

	if !utf8.ValidString(prob.Detail) || strings.ContainsAny(prob.Detail, "\r\n\t") {
		t.Errorf("detail must be one valid line: %q", prob.Detail)
	}
}

func TestAgentDegradedCollapsesLineBreaks(t *testing.T) {
	t.Parallel()

	snap := &problems.Snapshot{Agents: []db.Agent{degradedAgent("first line\r\n\tsecond line")}}

	prob := find(t, problems.Project(snap, testOptions()), problems.KindAgentDegraded)
	if prob.Detail != "docker daemon unreachable: first line second line" {
		t.Errorf("detail = %q", prob.Detail)
	}
}

// The cold start from the bug report: Docker was never up, so no node row exists for the agent.
func TestAgentDegradedNoNodeBinding(t *testing.T) {
	t.Parallel()

	agent := degradedAgent(dockerError)
	agent.NodeID = sql.NullString{}

	snap := &problems.Snapshot{Agents: []db.Agent{agent}}

	prob := find(t, problems.Project(snap, testOptions()), problems.KindAgentDegraded)
	if prob.NodeID != "" {
		t.Errorf("nodeId = %q, want empty", prob.NodeID)
	}

	if prob.TargetType != "agent" || prob.TargetID != testAgentID {
		t.Errorf("target = %s/%s, want agent/%s", prob.TargetType, prob.TargetID, testAgentID)
	}
}

func TestDegradedAndOfflineAreDistinctRows(t *testing.T) {
	t.Parallel()

	degraded := degradedAgent(dockerError)
	degraded.AgentID = "agent0"
	degraded.DisplayName = "A degraded host"

	snap := &problems.Snapshot{Agents: []db.Agent{
		degraded,
		{
			AgentID:     testAgentID,
			Hostname:    "worker-1",
			DisplayName: "Z offline host",
			Status:      "offline",
		},
	}}

	found := problems.Project(snap, testOptions())
	if len(found) != 2 {
		t.Fatalf("kinds = %v, want two rows", kinds(found))
	}

	if found[0].Kind != problems.KindAgentOffline || found[1].Kind != problems.KindAgentDegraded {
		t.Errorf("kinds = %v, want offline before degraded", kinds(found))
	}

	if found[0].ID == found[1].ID {
		t.Errorf("both rows share id %q", found[0].ID)
	}
}

func TestUnknownAgentStatusIsNotAProblem(t *testing.T) {
	t.Parallel()

	snap := &problems.Snapshot{
		Agents: []db.Agent{{AgentID: testAgentID, Hostname: "worker-1", Status: "weird"}},
	}
	if found := problems.Project(snap, testOptions()); len(found) != 0 {
		t.Errorf("an unknown status is not a problem: %v", kinds(found))
	}
}
