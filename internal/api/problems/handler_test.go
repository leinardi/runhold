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
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/problems"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

type listResponse struct {
	Items []struct {
		ID         string `json:"id"`
		Kind       string `json:"kind"`
		Severity   string `json:"severity"`
		Title      string `json:"title"`
		Detail     string `json:"detail"`
		TargetType string `json:"targetType"`
		TargetID   string `json:"targetId"`
		NodeID     string `json:"nodeId"`
		Since      string `json:"since"`
	} `json:"items"`
	Total int `json:"total"`
}

func list(t *testing.T, hdl *problems.Handler) listResponse {
	t.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/problems",
		http.NoBody,
	)
	rec := httptest.NewRecorder()

	hdl.List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	return apitest.Decode[listResponse](t, rec)
}

func thresholds() problems.Thresholds {
	return problems.Thresholds{
		DiskWarnPercent:     85,
		DiskCriticalPercent: 95,
		DiskStaleAfter:      30 * time.Minute,
		RestartWindow:       15 * time.Minute,
	}
}

// An empty controller answers with the envelope, not with null items — a client mapping over the
// list must not have to guard against nil.
func TestListEmpty(t *testing.T) {
	t.Parallel()

	hdl := problems.New(dbtest.Queries(t), nil, thresholds())

	body := list(t, hdl)
	if body.Total != 0 || len(body.Items) != 0 {
		t.Fatalf("empty controller returned %+v", body)
	}
}

func nullInt(value int64) sql.NullInt64 {
	return sql.NullInt64{Int64: value, Valid: true}
}

// The handler gathers from every table the projection reads and encodes what it produced.
func TestListReportsSeededProblems(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	const agentID = "22222222-2222-4222-8222-222222222222"

	// A newly enrolled agent is offline, which is the problem this asserts on.
	apitest.SeedAgent(t, queries, &db.InsertAgentParams{
		AgentID:   agentID,
		Hostname:  "worker-1",
		SwarmRole: "none",
	})

	// A second agent is connected but cannot reach its Docker daemon.
	const degradedAgentID = "33333333-3333-4333-8333-333333333333"

	const dockerError = "Cannot connect to the Docker daemon at unix:///var/run/docker.sock"

	apitest.SeedAgent(t, queries, &db.InsertAgentParams{
		AgentID:   degradedAgentID,
		Hostname:  "worker-2",
		SwarmRole: "none",
	})

	err := queries.UpdateAgentStatus(context.Background(), db.UpdateAgentStatusParams{
		AgentID:   degradedAgentID,
		Status:    "degraded",
		LastError: dockerError,
	})
	if err != nil {
		t.Fatalf("mark agent degraded: %v", err)
	}

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID:       "svc-1",
		Name:            "api",
		ImageRef:        "nginx:latest",
		ReplicasDesired: nullInt(2),
	})

	hdl := problems.New(queries, nil, thresholds())
	body := list(t, hdl)

	if body.Total != len(body.Items) {
		t.Errorf("total = %d, items = %d", body.Total, len(body.Items))
	}

	byKind := make(map[string]bool, len(body.Items))
	for _, item := range body.Items {
		byKind[item.Kind] = true

		if item.Kind == "agent_degraded" && !strings.Contains(item.Detail, dockerError) {
			t.Errorf("degraded detail = %q, want the Docker error", item.Detail)
		}

		if item.ID == "" || item.Title == "" || item.TargetType == "" || item.TargetID == "" {
			t.Errorf("incomplete item: %+v", item)
		}
	}

	// No running tasks were seeded, so the service is 0/2 — a deficit — and the agent has never
	// connected, so it is offline; the second agent is degraded.
	for _, want := range []string{"replica_deficit", "agent_offline", "agent_degraded"} {
		if !byKind[want] {
			t.Errorf("missing %s in %v", want, byKind)
		}
	}

	// Danger before warn.
	if body.Items[0].Severity != "danger" {
		t.Errorf("first item severity = %q, want danger", body.Items[0].Severity)
	}
}
