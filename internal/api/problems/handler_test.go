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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/problems"
	"github.com/leinardi/runhold/internal/db"
)

// openTestDB creates an in-memory SQLite DB with migrations applied.
func openTestDB(t *testing.T) *db.Queries {
	t.Helper()

	sqlDB, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(context.Background(), sqlDB)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	return db.New(sqlDB)
}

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

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	var body listResponse

	err := json.Unmarshal(rec.Body.Bytes(), &body)
	if err != nil {
		t.Fatalf("decode response: %v", err)
	}

	return body
}

func thresholds() problems.Thresholds {
	return problems.Thresholds{
		DiskWarnPercent:     85,
		DiskCriticalPercent: 95,
		RestartWindow:       15 * time.Minute,
	}
}

// An empty controller answers with the envelope, not with null items — a client mapping over the
// list must not have to guard against nil.
func TestListEmpty(t *testing.T) {
	t.Parallel()

	hdl := problems.New(openTestDB(t), nil, thresholds())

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

	ctx := context.Background()
	queries := openTestDB(t)
	now := time.Now().UTC().Format(time.RFC3339)

	// Pre-computed bcrypt hash at MinCost — not a real credential.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	const agentID = "22222222-2222-4222-8222-222222222222"

	// InsertAgent enrolls offline, which is the problem this asserts on.
	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      "worker-1",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "none",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	err = queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:       "svc-1",
		Name:            "api",
		Mode:            "replicated",
		ImageRef:        "nginx:latest",
		ReplicasDesired: nullInt(2),
		CollectedAt:     now,
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	hdl := problems.New(queries, nil, thresholds())
	body := list(t, hdl)

	if body.Total != len(body.Items) {
		t.Errorf("total = %d, items = %d", body.Total, len(body.Items))
	}

	byKind := make(map[string]bool, len(body.Items))
	for _, item := range body.Items {
		byKind[item.Kind] = true

		if item.ID == "" || item.Title == "" || item.TargetType == "" || item.TargetID == "" {
			t.Errorf("incomplete item: %+v", item)
		}
	}

	// No running tasks were seeded, so the service is 0/2 — a deficit — and the agent has never
	// connected, so it is offline.
	for _, want := range []string{"replica_deficit", "agent_offline"} {
		if !byKind[want] {
			t.Errorf("missing %s in %v", want, byKind)
		}
	}

	// Danger before warn.
	if body.Items[0].Severity != "danger" {
		t.Errorf("first item severity = %q, want danger", body.Items[0].Severity)
	}
}
