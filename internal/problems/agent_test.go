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
	"testing"
	"time"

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
