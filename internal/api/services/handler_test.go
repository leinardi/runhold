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
	req = withChi(req, "id", "nonexistent")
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

// withChi injects a chi URL param into the request context.
func withChi(req *http.Request, key, value string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add(key, value)

	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
}
