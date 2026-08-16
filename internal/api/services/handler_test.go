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

package services_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/services"
	"github.com/leinardi/runhold/internal/db"
)

func TestServicesList_Empty(t *testing.T) {
	queries := openTestDB(t)
	hdl := services.New(queries, nil, nil, nil)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusOK)
	}

	var resp struct {
		Items []any `json:"items"`
		Total int   `json:"total"`
	}

	err := json.NewDecoder(rec.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if resp.Total != 0 {
		t.Errorf("total: got %d want 0", resp.Total)
	}
}

func TestServicesGet_NotFound(t *testing.T) {
	queries := openTestDB(t)
	hdl := services.New(queries, nil, nil, nil)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services/nonexistent",
		http.NoBody,
	)
	req = withChi(req, "nonexistent")
	rec := httptest.NewRecorder()
	hdl.Get(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusNotFound)
	}
}

func TestServicesList_WithData(t *testing.T) {
	queries := openTestDB(t)

	err := queries.UpsertService(context.Background(), &db.UpsertServiceParams{
		ServiceID: "svc-1",
		Name:      "web",
		Mode:      "replicated",
		ImageRef:  "nginx:latest",
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	err = queries.UpsertImageCheck(context.Background(), &db.UpsertImageCheckParams{
		ImageRef:      "nginx:latest",
		Platform:      "linux/amd64",
		RemoteDigest:  sql.NullString{String: "sha256:remote", Valid: true},
		LastCheckAt:   1,
		LastSuccessAt: sql.NullInt64{Int64: 1, Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}

	hdl := services.New(queries, nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusOK)
	}

	var resp struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}

	err = json.NewDecoder(rec.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if resp.Total != 1 {
		t.Errorf("total: got %d want 1", resp.Total)
	}

	if resp.Items[0]["serviceId"] != "svc-1" {
		t.Errorf("serviceId: got %v", resp.Items[0]["serviceId"])
	}

	if resp.Items[0]["remoteDigest"] != "sha256:remote" {
		t.Errorf("remoteDigest: got %v", resp.Items[0]["remoteDigest"])
	}
}

func TestServicesList_SemverPinnedState(t *testing.T) {
	queries := openTestDB(t)

	err := queries.UpsertService(context.Background(), &db.UpsertServiceParams{
		ServiceID: "svc-semver",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "nginx:1.27.3",
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	hdl := services.New(queries, nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusOK)
	}

	var resp struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}

	err = json.NewDecoder(rec.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if resp.Total != 1 {
		t.Fatalf("total: got %d want 1", resp.Total)
	}

	got, _ := resp.Items[0]["updateState"].(string)
	if got != "semver-pinned" {
		t.Errorf("updateState: got %q want %q", got, "semver-pinned")
	}

	src, _ := resp.Items[0]["policySource"].(string)
	if src != "inferred" {
		t.Errorf("policySource: got %q want %q", src, "inferred")
	}
}

func TestServicesGet_ForensicsRollbackAndFailures(t *testing.T) {
	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertNode(ctx, &db.UpsertNodeParams{
		NodeID:        "node-1",
		Hostname:      "pollux",
		Role:          "worker",
		Availability:  "active",
		Status:        "ready",
		EngineVersion: "27.4.0",
		OS:            "linux",
		Arch:          "amd64",
	})
	if err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	err = queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:       "svc-rollback",
		Name:            "web",
		Mode:            "replicated",
		ImageRef:        "nginx:1.27",
		UpdateState:     sql.NullString{String: "rollback_started", Valid: true},
		UpdateMsg:       sql.NullString{String: "update failed: task rejected", Valid: true},
		UpdateStartedAt: sql.NullString{String: "2026-01-02T15:04:05Z", Valid: true},
		PreviousImage:   sql.NullString{String: "nginx:1.26", Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	err = queries.UpsertTask(ctx, &db.UpsertTaskParams{
		TaskID:       "task-1",
		ServiceID:    sql.NullString{String: "svc-rollback", Valid: true},
		NodeID:       sql.NullString{String: "node-1", Valid: true},
		ImageRef:     "nginx:1.27",
		CurrentState: "rejected",
		DesiredState: "running",
		Error:        sql.NullString{String: "task rejected: healthcheck failed", Valid: true},
		CollectedAt:  "2026-01-02T15:04:10Z",
	})
	if err != nil {
		t.Fatalf("upsert task: %v", err)
	}

	hdl := services.New(queries, nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services/svc-rollback",
		http.NoBody,
	)
	req = withChi(req, "svc-rollback")
	rec := httptest.NewRecorder()
	hdl.Get(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusOK)
	}

	var resp map[string]any

	err = json.NewDecoder(rec.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	forensics, ok := resp["forensics"].(map[string]any)
	if !ok {
		t.Fatalf("forensics: missing or wrong type, got %#v", resp["forensics"])
	}

	if got, _ := forensics["rollback"].(bool); !got {
		t.Errorf("rollback: got %v want true", forensics["rollback"])
	}

	if got, _ := forensics["rollbackPhase"].(string); got != "started" {
		t.Errorf("rollbackPhase: got %q want %q", got, "started")
	}

	if got, _ := forensics["updateState"].(string); got != "rollback_started" {
		t.Errorf("updateState: got %q want %q", got, "rollback_started")
	}

	if got, _ := forensics["previousImage"].(string); got != "nginx:1.26" {
		t.Errorf("previousImage: got %q want %q", got, "nginx:1.26")
	}

	failures, ok := forensics["failures"].([]any)
	if !ok || len(failures) != 1 {
		t.Fatalf("failures: got %#v, want 1 entry", forensics["failures"])
	}

	failure, _ := failures[0].(map[string]any)
	if failure["node"] != "pollux" {
		t.Errorf(
			"failures[0].node: got %v want %q (hostname, not raw node ID)",
			failure["node"],
			"pollux",
		)
	}

	if failure["task"] != "task-1" {
		t.Errorf("failures[0].task: got %v want %q", failure["task"], "task-1")
	}
}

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

// withChi injects the chi "id" URL param into the request context.
func withChi(req *http.Request, value string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", value)

	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
}
