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

package audit_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	apiAudit "github.com/leinardi/runhold/internal/api/audit"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
)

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

func withChiParam(req *http.Request, key, val string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add(key, val)

	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
}

func insertEvent(
	t *testing.T,
	aud audit.Auditor,
	operationID, actor, targetType, targetID, action, result string,
	startedAt time.Time,
) {
	t.Helper()

	err := aud.Record(context.Background(), &audit.Event{
		OperationID: operationID,
		Trigger:     audit.TriggerManual,
		Actor:       actor,
		TargetType:  audit.TargetType(targetType),
		TargetID:    targetID,
		Action:      action,
		Result:      audit.Result(result),
		StartedAt:   startedAt,
	})
	if err != nil {
		t.Fatalf("insert audit event: %v", err)
	}
}

type auditListBody struct {
	Events []map[string]any `json:"events"`
	Meta   struct {
		Total int `json:"total"`
	} `json:"meta"`
}

// listAudit calls the list handler with a query string and decodes the envelope.
func listAudit(t *testing.T, queries *db.Queries, target string) auditListBody {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
	rec := httptest.NewRecorder()

	apiAudit.New(queries).List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}

	var body auditListBody

	err := json.NewDecoder(rec.Body).Decode(&body)
	if err != nil {
		t.Fatalf("decode response: %v", err)
	}

	return body
}

func TestList_ReturnsEvents(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	aud := audit.New(queries)

	now := time.Now().UTC().Truncate(time.Second)

	insertEvent(t, aud, "op-1", "alice", "service", "svc-1", "service.restart", "success", now)
	insertEvent(
		t,
		aud,
		"op-2",
		"bob",
		"container",
		"ctr-1",
		"container.stop",
		"failure",
		now.Add(-time.Minute),
	)

	hdl := apiAudit.New(queries)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/audit", http.NoBody)
	rec := httptest.NewRecorder()

	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}

	var body struct {
		Events []map[string]any `json:"events"`
		Meta   struct {
			Total int `json:"total"`
		} `json:"meta"`
	}

	err := json.NewDecoder(rec.Body).Decode(&body)
	if err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if body.Meta.Total != 2 {
		t.Errorf("total: got %d, want 2", body.Meta.Total)
	}

	if len(body.Events) != 2 {
		t.Errorf("events count: got %d, want 2", len(body.Events))
	}
}

func TestList_FilterByActor(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	aud := audit.New(queries)

	now := time.Now().UTC()

	insertEvent(t, aud, "op-1", "alice", "service", "svc-1", "service.restart", "success", now)
	insertEvent(t, aud, "op-2", "bob", "container", "ctr-1", "container.stop", "failure", now)

	hdl := apiAudit.New(queries)

	req := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		"/api/audit?actor=alice",
		http.NoBody,
	)
	rec := httptest.NewRecorder()

	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}

	var body struct {
		Events []map[string]any `json:"events"`
		Meta   struct {
			Total int `json:"total"`
		} `json:"meta"`
	}

	err := json.NewDecoder(rec.Body).Decode(&body)
	if err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if body.Meta.Total != 1 {
		t.Errorf("total: got %d, want 1", body.Meta.Total)
	}

	if len(body.Events) != 1 {
		t.Fatalf("events count: got %d, want 1", len(body.Events))
	}

	if body.Events[0]["actor"] != "alice" {
		t.Errorf("actor: got %v, want alice", body.Events[0]["actor"])
	}
}

func TestList_FilterByRunID(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	aud := audit.New(queries)

	now := time.Now().UTC()

	err := aud.Record(context.Background(), &audit.Event{
		OperationID: "op-1",
		RunID:       "run-abc",
		Trigger:     audit.TriggerManual,
		Actor:       "scheduler",
		TargetType:  audit.TargetJob,
		TargetID:    "digest-refresh",
		Action:      "job.run",
		Result:      audit.ResultSuccess,
		StartedAt:   now,
	})
	if err != nil {
		t.Fatalf("record run-abc event: %v", err)
	}

	insertEvent(t, aud, "op-2", "bob", "container", "ctr-1", "container.stop", "failure", now)

	hdl := apiAudit.New(queries)

	req := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		"/api/audit?run_id=run-abc",
		http.NoBody,
	)
	rec := httptest.NewRecorder()

	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}

	var body struct {
		Events []map[string]any `json:"events"`
		Meta   struct {
			Total int `json:"total"`
		} `json:"meta"`
	}

	err = json.NewDecoder(rec.Body).Decode(&body)
	if err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if body.Meta.Total != 1 {
		t.Errorf("total: got %d, want 1", body.Meta.Total)
	}

	if len(body.Events) != 1 {
		t.Fatalf("events count: got %d, want 1", len(body.Events))
	}

	if body.Events[0]["runId"] != "run-abc" {
		t.Errorf("runId: got %v, want run-abc", body.Events[0]["runId"])
	}
}

func TestList_FilterBySince(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	aud := audit.New(queries)

	now := time.Now().UTC().Truncate(time.Second)
	past := now.Add(-time.Hour)

	insertEvent(t, aud, "op-old", "alice", "service", "svc-1", "service.restart", "success", past)
	insertEvent(t, aud, "op-new", "alice", "service", "svc-2", "service.restart", "success", now)

	hdl := apiAudit.New(queries)

	since := now.Add(-time.Minute).Format(time.RFC3339)
	req := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		"/api/audit?since="+since,
		http.NoBody,
	)
	rec := httptest.NewRecorder()

	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}

	var body struct {
		Events []map[string]any `json:"events"`
		Meta   struct {
			Total int `json:"total"`
		} `json:"meta"`
	}

	err := json.NewDecoder(rec.Body).Decode(&body)
	if err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if body.Meta.Total != 1 {
		t.Errorf("total: got %d, want 1", body.Meta.Total)
	}
}

func TestList_InvalidSince_Returns400(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	hdl := apiAudit.New(queries)

	req := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		"/api/audit?since=not-a-date",
		http.NoBody,
	)
	rec := httptest.NewRecorder()

	hdl.List(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status: got %d, want 400", rec.Code)
	}
}

func TestGet_ReturnsEvent(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	aud := audit.New(queries)

	now := time.Now().UTC()

	insertEvent(t, aud, "op-xyz", "alice", "service", "svc-1", "service.restart", "success", now)

	hdl := apiAudit.New(queries)

	req := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		"/api/audit/op-xyz",
		http.NoBody,
	)
	req = withChiParam(req, "operationId", "op-xyz")
	rec := httptest.NewRecorder()

	hdl.Get(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200", rec.Code)
	}

	var body map[string]any

	err := json.NewDecoder(rec.Body).Decode(&body)
	if err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if body["operationId"] != "op-xyz" {
		t.Errorf("operationId: got %v, want op-xyz", body["operationId"])
	}

	if body["actor"] != "alice" {
		t.Errorf("actor: got %v, want alice", body["actor"])
	}
}

func TestGet_NotFound_Returns404(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	hdl := apiAudit.New(queries)

	req := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		"/api/audit/nonexistent",
		http.NoBody,
	)
	req = withChiParam(req, "operationId", "nonexistent")
	rec := httptest.NewRecorder()

	hdl.Get(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", rec.Code)
	}
}

func TestList_NoPrevState_InResponse(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	aud := audit.New(queries)

	now := time.Now().UTC()

	err := aud.Record(context.Background(), &audit.Event{
		OperationID: "op-prev",
		Trigger:     audit.TriggerManual,
		Actor:       "alice",
		TargetType:  audit.TargetService,
		TargetID:    "svc-1",
		Action:      "service.remove",
		Result:      audit.ResultSuccess,
		PrevState:   `{"image":"nginx:1.25"}`,
		StartedAt:   now,
	})
	if err != nil {
		t.Fatalf("record: %v", err)
	}

	hdl := apiAudit.New(queries)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/audit", http.NoBody)
	rec := httptest.NewRecorder()

	hdl.List(rec, req)

	var body struct {
		Events []map[string]any `json:"events"`
	}

	decErr := json.NewDecoder(rec.Body).Decode(&body)
	if decErr != nil {
		t.Fatalf("decode: %v", decErr)
	}

	if len(body.Events) == 0 {
		t.Fatal("expected at least one event")
	}

	if _, hasPrevState := body.Events[0]["prev_state"]; hasPrevState {
		t.Error("prev_state must not appear in the API response")
	}
}

// Both filters narrow server-side because the log is unbounded: the console cannot enumerate
// triggers or nodes from the page it happens to hold.
func TestList_FilterByTrigger(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	aud := audit.New(queries)

	now := time.Now().UTC()

	err := aud.Record(context.Background(), &audit.Event{
		OperationID: "op-sched",
		Trigger:     audit.TriggerSchedule,
		Actor:       "scheduler",
		TargetType:  audit.TargetJob,
		TargetID:    "digest-refresh",
		Action:      "job.run",
		Result:      audit.ResultSuccess,
		StartedAt:   now,
	})
	if err != nil {
		t.Fatalf("record scheduled event: %v", err)
	}

	insertEvent(
		t,
		aud,
		"op-manual",
		"bob",
		"container",
		"ctr-1",
		"container.restart",
		"success",
		now,
	)

	body := listAudit(t, queries, "/api/audit?trigger=schedule")

	if body.Meta.Total != 1 {
		t.Errorf("total: got %d, want 1", body.Meta.Total)
	}

	if len(body.Events) != 1 {
		t.Fatalf("events count: got %d, want 1", len(body.Events))
	}

	if body.Events[0]["operationId"] != "op-sched" {
		t.Errorf("operationId: got %v, want op-sched", body.Events[0]["operationId"])
	}
}

func TestList_FilterByNodeID(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	aud := audit.New(queries)

	now := time.Now().UTC()

	err := aud.Record(context.Background(), &audit.Event{
		OperationID: "op-node",
		Trigger:     audit.TriggerManual,
		Actor:       "alice",
		TargetType:  audit.TargetContainer,
		TargetID:    "ctr-1",
		NodeID:      "node-a",
		Action:      "container.restart",
		Result:      audit.ResultSuccess,
		StartedAt:   now,
	})
	if err != nil {
		t.Fatalf("record node-a event: %v", err)
	}

	err = aud.Record(context.Background(), &audit.Event{
		OperationID: "op-other",
		Trigger:     audit.TriggerManual,
		Actor:       "alice",
		TargetType:  audit.TargetContainer,
		TargetID:    "ctr-2",
		NodeID:      "node-b",
		Action:      "container.restart",
		Result:      audit.ResultSuccess,
		StartedAt:   now,
	})
	if err != nil {
		t.Fatalf("record node-b event: %v", err)
	}

	body := listAudit(t, queries, "/api/audit?node_id=node-a")

	if body.Meta.Total != 1 {
		t.Errorf("total: got %d, want 1", body.Meta.Total)
	}

	if len(body.Events) != 1 {
		t.Fatalf("events count: got %d, want 1", len(body.Events))
	}

	if body.Events[0]["nodeId"] != "node-a" {
		t.Errorf("nodeId: got %v, want node-a", body.Events[0]["nodeId"])
	}
}
