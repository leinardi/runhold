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

package nodes_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/nodes"
	"github.com/leinardi/runhold/internal/db"
)

const (
	testAgentID = "33333333-3333-4333-8333-333333333333"
	testNodeID  = "node-telemetry"
	// Pre-computed bcrypt hash at MinCost — not a real credential.
	testTokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."
)

// telemetryJSON mirrors the handler's own nodeTelemetryJSON, which is unexported. Pointers
// throughout so the tests can tell an absent figure from a zero one — the distinction the mapping
// exists to preserve.
type telemetryJSON struct {
	DiskUsedPercent  *float64 `json:"diskUsedPercent"`
	DiskTotalBytes   *int64   `json:"diskTotalBytes"`
	ReclaimableBytes *int64   `json:"reclaimableBytes"`
	CollectedAt      string   `json:"collectedAt"`
}

type nodeJSON struct {
	NodeID    string         `json:"nodeId"`
	Telemetry *telemetryJSON `json:"telemetry"`
}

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

// seedBoundNode creates an agent bound to a node, which is what makes a host reading reachable
// from the node surface at all.
func seedBoundNode(t *testing.T, queries *db.Queries) string {
	t.Helper()

	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)

	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       testAgentID,
		TokenHash:     testTokenHash,
		Hostname:      "worker-1",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	err = queries.UpsertNode(ctx, &db.UpsertNodeParams{
		NodeID:        testNodeID,
		Hostname:      "worker-1.local",
		Role:          "worker",
		Availability:  "active",
		Status:        "ready",
		EngineVersion: "27.0.0",
		OS:            "linux",
		Arch:          "amd64",
		CollectedAt:   now,
	})
	if err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	_, err = queries.ApplyAgentNodeBinding(ctx, &db.ApplyAgentNodeBindingParams{
		AgentID:    testAgentID,
		State:      db.AgentNodeBindingStateSwarmNode,
		NodeID:     testNodeID,
		SessionID:  "session-1",
		ObservedAt: now,
	})
	if err != nil {
		t.Fatalf("bind agent to node: %v", err)
	}

	return now
}

func listNodes(t *testing.T, hdl *nodes.Handler) []nodeJSON {
	t.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/nodes",
		http.NoBody,
	)
	rec := httptest.NewRecorder()

	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}

	var body []nodeJSON

	err := json.Unmarshal(rec.Body.Bytes(), &body)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	return body
}

func getNode(t *testing.T, hdl *nodes.Handler) nodeJSON {
	t.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/nodes/"+testNodeID,
		http.NoBody,
	)

	routeCtx := chi.NewRouteContext()
	routeCtx.URLParams.Add("id", testNodeID)
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, routeCtx))

	rec := httptest.NewRecorder()

	hdl.Get(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}

	var body nodeJSON

	err := json.Unmarshal(rec.Body.Bytes(), &body)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	return body
}

// A reading the agent could take reports a percentage against its own total.
func TestNodeTelemetryReported(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	now := seedBoundNode(t, queries)

	const (
		total       = int64(100 * 1024 * 1024 * 1024)
		used        = int64(40 * 1024 * 1024 * 1024)
		reclaimable = int64(4 * 1024 * 1024 * 1024)
		wantPercent = 40.0
	)

	err := queries.UpsertAgentTelemetry(context.Background(), &db.UpsertAgentTelemetryParams{
		AgentID:          testAgentID,
		DiskAvailable:    true,
		DockerRootDir:    "/var/lib/docker",
		DiskTotalBytes:   sql.NullInt64{Int64: total, Valid: true},
		DiskUsedBytes:    sql.NullInt64{Int64: used, Valid: true},
		ReclaimableBytes: sql.NullInt64{Int64: reclaimable, Valid: true},
		CollectedAt:      now,
	})
	if err != nil {
		t.Fatalf("upsert telemetry: %v", err)
	}

	hdl := nodes.New(queries, nil, nil)

	// List and Get read the same reading through different queries; they must agree.
	for name, rec := range map[string]nodeJSON{"list": listNodes(t, hdl)[0], "get": getNode(t, hdl)} {
		if rec.Telemetry == nil {
			t.Fatalf("%s: telemetry absent", name)
		}

		if rec.Telemetry.DiskUsedPercent == nil || *rec.Telemetry.DiskUsedPercent != wantPercent {
			t.Errorf(
				"%s: diskUsedPercent = %v, want %v",
				name,
				rec.Telemetry.DiskUsedPercent,
				wantPercent,
			)
		}

		if rec.Telemetry.DiskTotalBytes == nil || *rec.Telemetry.DiskTotalBytes != total {
			t.Errorf("%s: diskTotalBytes = %v, want %d", name, rec.Telemetry.DiskTotalBytes, total)
		}

		if rec.Telemetry.ReclaimableBytes == nil || *rec.Telemetry.ReclaimableBytes != reclaimable {
			t.Errorf(
				"%s: reclaimableBytes = %v, want %d",
				name,
				rec.Telemetry.ReclaimableBytes,
				reclaimable,
			)
		}

		if rec.Telemetry.CollectedAt != now {
			t.Errorf("%s: collectedAt = %q, want %q", name, rec.Telemetry.CollectedAt, now)
		}
	}
}

// A reading the agent could not take reports no bytes at all. Zero would render as a disk that is
// entirely empty; null says nobody measured.
func TestNodeTelemetryUnavailableIsNull(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	now := seedBoundNode(t, queries)

	err := queries.UpsertAgentTelemetry(context.Background(), &db.UpsertAgentTelemetryParams{
		AgentID:       testAgentID,
		DiskAvailable: false,
		DockerRootDir: "/var/lib/docker",
		CollectedAt:   now,
	})
	if err != nil {
		t.Fatalf("upsert telemetry: %v", err)
	}

	rec := getNode(t, nodes.New(queries, nil, nil))
	if rec.Telemetry == nil {
		t.Fatal("an unavailable reading is still a reading and must be reported")
	}

	if rec.Telemetry.DiskUsedPercent != nil || rec.Telemetry.DiskTotalBytes != nil {
		t.Errorf("unavailable reading carried bytes: %+v", rec.Telemetry)
	}

	if rec.Telemetry.CollectedAt != now {
		t.Errorf("collectedAt = %q, want %q", rec.Telemetry.CollectedAt, now)
	}
}

// A zero total is a division, not a full disk.
func TestNodeTelemetryZeroTotalIsNull(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	now := seedBoundNode(t, queries)

	err := queries.UpsertAgentTelemetry(context.Background(), &db.UpsertAgentTelemetryParams{
		AgentID:        testAgentID,
		DiskAvailable:  true,
		DockerRootDir:  "/var/lib/docker",
		DiskTotalBytes: sql.NullInt64{Int64: 0, Valid: true},
		DiskUsedBytes:  sql.NullInt64{Int64: 0, Valid: true},
		CollectedAt:    now,
	})
	if err != nil {
		t.Fatalf("upsert telemetry: %v", err)
	}

	rec := getNode(t, nodes.New(queries, nil, nil))
	if rec.Telemetry.DiskUsedPercent != nil {
		t.Errorf("diskUsedPercent = %v, want null", *rec.Telemetry.DiskUsedPercent)
	}
}

// An agent that has never reported one is a different fact from a reading that failed.
func TestNodeTelemetryAbsentWhenNeverReported(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	seedBoundNode(t, queries)

	rec := getNode(t, nodes.New(queries, nil, nil))
	if rec.Telemetry != nil {
		t.Errorf("telemetry = %+v, want absent", rec.Telemetry)
	}
}
