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

package workloads_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/workloads"
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
)

const (
	orphanFlag       = "orphaned-compose-container"
	testStaleAfter   = 15 * time.Minute
	testReclaimAfter = 30 * 24 * time.Hour
	testAgentID      = "agent-1"
	testSessionID    = "session-agent-1"
)

// TestWorkloads_ComposeOrphanFlag: the Workloads list answers the same question the Containers list
// does, from the same declared model. A grouped Compose workload whose service the configured
// project no longer declares is an orphan; one it still declares is not, however long it has been
// stopped.
func TestWorkloads_ComposeOrphanFlag(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	seedAgent(t, queries, "online")

	seedContainer(t, queries, &containerSeed{
		id: "ctr-web", name: "media_web_1", project: "media", service: "web",
		image: "nginx:1", status: "exited",
	})
	seedContainer(t, queries, &containerSeed{
		id: "ctr-cache", name: "media_cache_1", project: "media", service: "cache",
		image: "redis:7", status: "running",
	})

	declareProject(t, queries, "media", []string{"web", "db"})

	flags := workloadFlags(t, queries)

	if containsString(flags["web"], orphanFlag) {
		t.Errorf("a still-declared service must not be orphaned: %v", flags["web"])
	}

	if !containsString(flags["cache"], orphanFlag) {
		t.Errorf(
			"a service the configured project no longer declares must be orphaned: %v",
			flags["cache"],
		)
	}
}

// TestWorkloads_ComposeOrphanFlagNeedsAuthority: with no declaration authority wired, nothing can
// prove a container outlived its project, so nothing claims it did.
func TestWorkloads_ComposeOrphanFlagNeedsAuthority(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	seedAgent(t, queries, "online")

	seedContainer(t, queries, &containerSeed{
		id: "ctr-cache", name: "media_cache_1", project: "media", service: "cache",
		image: "redis:7", status: "running",
	})

	body := listWorkloads(t, queries, "")

	for idx := range body.Items {
		if containsString(body.Items[idx].Flags, orphanFlag) {
			t.Errorf(
				"%s: no declaration authority means no orphan flag: %v",
				body.Items[idx].Name, body.Items[idx].Flags,
			)
		}
	}
}

// workloadFlags lists the workloads through a handler that has declaration authority, keyed by
// workload name.
func workloadFlags(t *testing.T, queries *db.Queries) map[string][]string {
	t.Helper()

	sessions := &fakeSessions{current: map[string]string{testAgentID: testSessionID}}
	hdl := workloads.New(
		queries,
		nil,
		consumers.New(queries, sessions, testStaleAfter, testReclaimAfter),
	)

	req := httptest.NewRequestWithContext(
		context.Background(), http.MethodGet, "/api/workloads", http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("list workloads: status %d (%s)", rec.Code, rec.Body.String())
	}

	var body listJSON

	if json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		t.Fatalf("decode workload list: %s", rec.Body.String())
	}

	flags := make(map[string][]string, len(body.Items))
	for idx := range body.Items {
		flags[body.Items[idx].Name] = body.Items[idx].Flags
	}

	return flags
}

// declareProject applies a complete, current-session declaration envelope for the test agent.
func declareProject(t *testing.T, queries *db.Queries, project string, services []string) {
	t.Helper()

	now := time.Now().UTC().Format(time.RFC3339)

	applied, err := queries.ApplyComposeDeclarations(
		context.Background(),
		&db.ComposeDeclarationSnapshot{
			AgentID:     testAgentID,
			SessionID:   testSessionID,
			Generation:  1,
			Complete:    true,
			CollectedAt: now,
			Projects: []db.ComposeProjectDeclaration{{
				AgentID:     testAgentID,
				Project:     project,
				Services:    services,
				CollectedAt: now,
			}},
		},
		now,
	)
	if err != nil {
		t.Fatalf("apply declarations: %v", err)
	}

	if !applied {
		t.Fatalf("declarations were rejected as stale")
	}
}

// fakeSessions stands in for the hub's live connection state — the facts the freshness rules cannot
// read from the database (see consumers.SessionSource).
type fakeSessions struct {
	current map[string]string
}

func (f *fakeSessions) CurrentSessionID(agentID string) (string, bool) {
	sessionID, ok := f.current[agentID]

	return sessionID, ok
}

func (*fakeSessions) ClusterAuthorityAgentID() (string, bool) {
	return "", false
}
