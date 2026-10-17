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
	"database/sql"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/apitest"
	apiAudit "github.com/leinardi/runhold/internal/api/audit"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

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

	apitest.RequireStatus(t, rec, http.StatusOK)

	return apitest.Decode[auditListBody](t, rec)
}

func TestList_ReturnsEvents(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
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

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		Events []map[string]any `json:"events"`
		Meta   struct {
			Total int `json:"total"`
		} `json:"meta"`
	}](t, rec)

	if body.Meta.Total != 2 {
		t.Errorf("total: got %d, want 2", body.Meta.Total)
	}

	if len(body.Events) != 2 {
		t.Errorf("events count: got %d, want 2", len(body.Events))
	}
}

func TestList_FilterByActor(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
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

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		Events []map[string]any `json:"events"`
		Meta   struct {
			Total int `json:"total"`
		} `json:"meta"`
	}](t, rec)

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

	queries := dbtest.Queries(t)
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

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		Events []map[string]any `json:"events"`
		Meta   struct {
			Total int `json:"total"`
		} `json:"meta"`
	}](t, rec)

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

	queries := dbtest.Queries(t)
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

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		Events []map[string]any `json:"events"`
		Meta   struct {
			Total int `json:"total"`
		} `json:"meta"`
	}](t, rec)

	if body.Meta.Total != 1 {
		t.Errorf("total: got %d, want 1", body.Meta.Total)
	}
}

func TestList_InvalidSince_Returns400(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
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

	queries := dbtest.Queries(t)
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
	req = apitest.WithChiParam(req, "operationId", "op-xyz")
	rec := httptest.NewRecorder()

	hdl.Get(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[map[string]any](t, rec)

	if body["operationId"] != "op-xyz" {
		t.Errorf("operationId: got %v, want op-xyz", body["operationId"])
	}

	if body["actor"] != "alice" {
		t.Errorf("actor: got %v, want alice", body["actor"])
	}
}

func TestGet_NotFound_Returns404(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	hdl := apiAudit.New(queries)

	req := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		"/api/audit/nonexistent",
		http.NoBody,
	)
	req = apitest.WithChiParam(req, "operationId", "nonexistent")
	rec := httptest.NewRecorder()

	hdl.Get(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status: got %d, want 404", rec.Code)
	}
}

func TestList_NoPrevState_InResponse(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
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

	body := apitest.Decode[struct {
		Events []map[string]any `json:"events"`
	}](t, rec)

	if len(body.Events) == 0 {
		t.Fatal("expected at least one event")
	}

	if _, hasPrevState := body.Events[0]["prev_state"]; hasPrevState {
		t.Error("prev_state must not appear in the API response")
	}
}

// insertRawAuditRow writes a row straight to the table so a test can store an outcome the writing
// side would never produce — including one that does not validate.
func insertRawAuditRow(t *testing.T, database *sql.DB, operationID, outcome string) {
	t.Helper()

	_, err := database.ExecContext(
		t.Context(),
		`INSERT INTO audit_events
		 (operation_id, trigger, actor, target_type, target_id, action, result, started_at, outcome)
		 VALUES (?, 'manual', 'alice', 'container', 'ctr-1', 'container.remove', 'success', ?, ?)`,
		operationID,
		time.Now().UTC().Format(time.RFC3339),
		outcome,
	)
	if err != nil {
		t.Fatalf("insert raw audit event: %v", err)
	}
}

func TestList_OutcomeInResponse(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	aud := audit.New(queries)

	err := aud.Record(context.Background(), &audit.Event{
		OperationID: "op-outcome",
		Trigger:     audit.TriggerManual,
		Actor:       "alice",
		TargetType:  audit.TargetContainer,
		TargetID:    "ctr-1",
		Action:      "container.remove",
		Result:      audit.ResultSuccess,
		StartedAt:   time.Now().UTC(),
		Outcome: &audit.Outcome{
			Kind: audit.KindLifecycle,
			Lifecycle: &audit.LifecycleOutcome{
				Op:         audit.LifecycleRemove,
				ObjectKind: audit.TargetContainer,
				PriorState: audit.PriorExited,
			},
		},
	})
	if err != nil {
		t.Fatalf("record: %v", err)
	}

	body := listAudit(t, queries, "/api/audit")

	if len(body.Events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(body.Events))
	}

	outcome, ok := body.Events[0]["outcome"].(map[string]any)
	if !ok {
		t.Fatalf("outcome missing from the response: %v", body.Events[0])
	}

	if outcome["kind"] != "lifecycle" {
		t.Errorf("outcome kind = %v, want lifecycle", outcome["kind"])
	}

	arm, ok := outcome["lifecycle"].(map[string]any)
	if !ok {
		t.Fatalf("lifecycle arm missing: %v", outcome)
	}

	if arm["op"] != "remove" || arm["priorState"] != "exited" {
		t.Errorf("lifecycle arm = %v, want the remove/exited facts", arm)
	}
}

// TestList_InvalidOutcomeOmitted pins that a stored outcome this controller cannot read costs the
// row its phrase and nothing else: no 500, and every other field still answers. Each case is
// well-formed JSON, which is exactly why validation cannot be a json.Valid check.
func TestList_InvalidOutcomeOmitted(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		value string
	}{
		{"bare string", `"secret"`},
		{"mismatched kind and arm", `{"kind":"error","prune":{"reclaimedBytes":0,"removed":0}}`},
		{
			"agent-supplied error code of arbitrary prose",
			`{"kind":"error","error":{"code":"connect tcp://user:secret@host:2376 failed"}}`,
		},
		{"negative count", `{"kind":"run","run":{"scanned":-1}}`},
		{
			"malformed digest",
			`{"kind":"digest","digest":{"change":"refreshed","from":"sha256:beef"}}`,
		},
		{"truncated", `{"kind":"error","error":{"code":"timeo`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			database := dbtest.Open(t)
			queries := db.New(database)
			insertRawAuditRow(t, database, "op-invalid", tc.value)

			body := listAudit(t, queries, "/api/audit")

			if len(body.Events) != 1 {
				t.Fatalf("expected 1 event, got %d", len(body.Events))
			}

			_, present := body.Events[0]["outcome"]
			if present {
				t.Errorf("invalid outcome reached the response: %v", body.Events[0]["outcome"])
			}

			if body.Events[0]["operationId"] != "op-invalid" {
				t.Errorf("the rest of the row did not answer: %v", body.Events[0])
			}
		})
	}
}

// TestList_RedactsStoredCredentials pins that the response redacts on the way out, not only at the
// insert site: a row written before that redaction existed still carries a DOCKER_HOST credential
// (security.md §5.7).
func TestList_RedactsStoredCredentials(t *testing.T) {
	t.Parallel()

	database := dbtest.Open(t)
	queries := db.New(database)

	_, err := database.ExecContext(
		t.Context(),
		`INSERT INTO audit_events
		 (operation_id, trigger, actor, target_type, target_id, action, result, error_details, started_at)
		 VALUES ('op-raw', 'manual', 'alice', 'service', 'svc-1', 'service.restart', 'failure', ?, ?)`,
		"Cannot connect to the Docker daemon at tcp://user:secret@host:2376",
		time.Now().UTC().Format(time.RFC3339),
	)
	if err != nil {
		t.Fatalf("insert raw audit event: %v", err)
	}

	body := listAudit(t, queries, "/api/audit")

	if len(body.Events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(body.Events))
	}

	details, _ := body.Events[0]["errorDetails"].(string)

	if strings.Contains(details, "secret") {
		t.Errorf("credential leaked in the response: %q", details)
	}

	if !strings.Contains(details, "tcp://***@host:2376") {
		t.Errorf("errorDetails = %q, want the redacted host kept", details)
	}
}

// Both filters narrow server-side because the log is unbounded: the console cannot enumerate
// triggers or nodes from the page it happens to hold.
func TestList_FilterByTrigger(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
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

	queries := dbtest.Queries(t)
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

type facetCount struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

type facetsBody struct {
	Facets *struct {
		TargetTypes []facetCount `json:"targetTypes"`
		Nodes       []facetCount `json:"nodes"`
		Actions     []facetCount `json:"actions"`
		Results     []facetCount `json:"results"`
		Triggers    []facetCount `json:"triggers"`
	} `json:"facets"`
}

func listFacets(t *testing.T, queries *db.Queries, target string) facetsBody {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
	rec := httptest.NewRecorder()

	apiAudit.New(queries).List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	return apitest.Decode[facetsBody](t, rec)
}

// TestList_FacetsIgnoreOnlyTheirOwnFilter: each Activity menu counts what the log would show if that
// value were chosen, so every other filter applies but its own does not. Honoring its own would show
// every alternative as zero.
func TestList_FacetsIgnoreOnlyTheirOwnFilter(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	aud := audit.New(queries)
	now := time.Now().UTC()

	record := func(opID, nodeID, action string, result audit.Result) {
		err := aud.Record(context.Background(), &audit.Event{
			OperationID: opID,
			Trigger:     audit.TriggerManual,
			Actor:       "alice",
			TargetType:  audit.TargetContainer,
			TargetID:    opID,
			NodeID:      nodeID,
			Action:      action,
			Result:      result,
			StartedAt:   now,
		})
		if err != nil {
			t.Fatalf("record %s: %v", opID, err)
		}
	}

	record("op-1", "node-a", "container.restart", audit.ResultSuccess)
	record("op-2", "node-a", "container.remove", audit.ResultFailure)
	record("op-3", "node-b", "container.restart", audit.ResultFailure)
	record("op-4", "", "container.restart", audit.ResultSuccess)

	if plain := listFacets(t, queries, "/api/audit"); plain.Facets != nil {
		t.Errorf("facets without facets=true = %+v, want absent", plain.Facets)
	}

	body := listFacets(t, queries, "/api/audit?facets=true&node_id=node-a&result=failure&limit=1")
	if body.Facets == nil {
		t.Fatal("facets absent with facets=true")
	}

	// Result applied, node not; the node-less event contributes no node entry.
	wantNodes := []facetCount{{Value: "node-a", Count: 1}, {Value: "node-b", Count: 1}}
	if !slices.Equal(body.Facets.Nodes, wantNodes) {
		t.Errorf("nodes = %v, want %v", body.Facets.Nodes, wantNodes)
	}

	// Node applied, result not.
	wantResults := []facetCount{{Value: "failure", Count: 1}, {Value: "success", Count: 1}}
	if !slices.Equal(body.Facets.Results, wantResults) {
		t.Errorf("results = %v, want %v", body.Facets.Results, wantResults)
	}

	// Both applied: only op-2 is left.
	wantActions := []facetCount{{Value: "container.remove", Count: 1}}
	if !slices.Equal(body.Facets.Actions, wantActions) {
		t.Errorf("actions = %v, want %v", body.Facets.Actions, wantActions)
	}
}

func operationIDs(body auditListBody) []string {
	ids := make([]string, 0, len(body.Events))
	for _, evt := range body.Events {
		id, _ := evt["operationId"].(string)
		ids = append(ids, id)
	}

	return ids
}

// Newest first unless the caller asks for oldest first; events that started in the same second are
// ordered by insertion id in the same direction, so offset paging is stable across pages.
func TestList_Order(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	aud := audit.New(queries)

	now := time.Now().UTC().Truncate(time.Second)
	insertEvent(
		t,
		aud,
		"op-a",
		"alice",
		"service",
		"svc-1",
		"service.restart",
		"success",
		now.Add(-time.Hour),
	)
	insertEvent(t, aud, "op-b", "alice", "service", "svc-1", "service.restart", "success", now)
	insertEvent(t, aud, "op-c", "alice", "service", "svc-1", "service.restart", "success", now)

	cases := []struct {
		query string
		want  []string
	}{
		{"/api/audit", []string{"op-c", "op-b", "op-a"}},
		{"/api/audit?order=desc", []string{"op-c", "op-b", "op-a"}},
		{"/api/audit?order=asc", []string{"op-a", "op-b", "op-c"}},
	}

	for _, tc := range cases {
		got := operationIDs(listAudit(t, queries, tc.query))
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.query, got, tc.want)
		}
	}
}

// The tie-break is what makes offset paging safe: two pages of one over equal timestamps must not
// return the same event twice.
func TestList_OrderPagesThroughEqualTimestamps(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	aud := audit.New(queries)

	now := time.Now().UTC().Truncate(time.Second)
	insertEvent(t, aud, "op-1", "alice", "service", "svc-1", "service.restart", "success", now)
	insertEvent(t, aud, "op-2", "alice", "service", "svc-1", "service.restart", "success", now)
	insertEvent(t, aud, "op-3", "alice", "service", "svc-1", "service.restart", "success", now)

	for _, order := range []string{"asc", "desc"} {
		seen := make([]string, 0, 3)

		for offset := range 3 {
			page := listAudit(
				t,
				queries,
				"/api/audit?limit=1&order="+order+"&offset="+strconv.Itoa(offset),
			)
			seen = append(seen, operationIDs(page)...)
		}

		slices.Sort(seen)

		if !slices.Equal(seen, []string{"op-1", "op-2", "op-3"}) {
			t.Errorf("order=%s: pages returned %v", order, seen)
		}
	}
}

func TestList_InvalidOrder_Returns400(t *testing.T) {
	t.Parallel()

	req := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		"/api/audit?order=sideways",
		http.NoBody,
	)
	rec := httptest.NewRecorder()

	apiAudit.New(dbtest.Queries(t)).List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusBadRequest)
}

// TestList_TerminalCommandNotInResponse: the outcome is the one terminal field the API does return,
// so the command and the shell candidates have to be absent from it as well as from prev_state.
func TestList_TerminalCommandNotInResponse(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	aud := audit.New(queries)

	err := aud.Record(context.Background(), &audit.Event{
		OperationID: "op-terminal",
		Trigger:     audit.TriggerManual,
		Actor:       "alice",
		TargetType:  audit.TargetContainer,
		TargetID:    "ctr-1",
		Action:      "terminal.start",
		Result:      audit.ResultSuccess,
		PrevState:   `{"cmd":"mysql -phunter2","shell":"/bin/bash,/bin/sh"}`,
		Outcome: &audit.Outcome{
			Kind:     audit.KindTerminal,
			Terminal: &audit.TerminalOutcome{Event: audit.TerminalStart, Custom: true},
		},
		StartedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("record: %v", err)
	}

	hdl := apiAudit.New(queries)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/audit", http.NoBody)
	rec := httptest.NewRecorder()

	hdl.List(rec, req)

	encoded := rec.Body.String()
	for _, forbidden := range []string{"mysql -phunter2", "hunter2", "/bin/bash", "/bin/sh"} {
		if strings.Contains(encoded, forbidden) {
			t.Errorf("response %q carries %q", encoded, forbidden)
		}
	}

	if !strings.Contains(encoded, `"custom":true`) {
		t.Errorf("response %q lost the outcome the Activity row renders", encoded)
	}
}

// The search runs on the server over every event, so the total and the facet counts describe the
// matching set rather than the page the console happened to load.
func TestList_SearchesStoredFieldsAndCountsTheMatches(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	aud := audit.New(queries)
	now := time.Now().UTC().Truncate(time.Second)

	insertEvent(
		t,
		aud,
		"op-1",
		"alice",
		"container",
		"3f9c2a71be04",
		"container.restart",
		"success",
		now,
	)
	insertEvent(
		t,
		aud,
		"op-2",
		"bob",
		"container",
		"77aa01bb02cc",
		"container.stop",
		"failure",
		now,
	)
	insertEvent(t, aud, "op-3", "alice", "service", "svc-1", "service.restart", "success", now)

	// Trimmed and case-insensitive: the box is typed into, not composed.
	const search = "/api/audit?facets=true&limit=1&q=%202A71BE%20"

	body := listAudit(t, queries, search)
	if body.Meta.Total != 1 || !slices.Equal(operationIDs(body), []string{"op-1"}) {
		t.Fatalf(
			"search by part of a container ID: total %d, events %v",
			body.Meta.Total,
			operationIDs(body),
		)
	}

	facets := listFacets(t, queries, search)

	wantActions := []facetCount{{Value: "container.restart", Count: 1}}
	if facets.Facets == nil || !slices.Equal(facets.Facets.Actions, wantActions) {
		t.Errorf("facets under a search = %+v, want actions %v", facets.Facets, wantActions)
	}

	combined := listAudit(t, queries, "/api/audit?q=restart&actor=alice&target_type=service")
	if got := operationIDs(combined); !slices.Equal(got, []string{"op-3"}) {
		t.Errorf("search combined with filters = %v, want [op-3]", got)
	}
}

func TestList_SearchTooLong_Returns400(t *testing.T) {
	t.Parallel()

	target := "/api/audit?q=" + strings.Repeat("x", 201)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
	rec := httptest.NewRecorder()

	apiAudit.New(dbtest.Queries(t)).List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusBadRequest)

	atCap := listAudit(t, dbtest.Queries(t), "/api/audit?q="+strings.Repeat("x", 200))
	if atCap.Meta.Total != 0 {
		t.Errorf("total at the cap = %d, want 0", atCap.Meta.Total)
	}

	// The cap is on q as sent, which is what the spec's maxLength describes: surrounding spaces
	// count, even though the search itself is trimmed.
	padded := "/api/audit?q=%20" + strings.Repeat("x", 199) + "%20"
	padReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, padded, http.NoBody)
	padRec := httptest.NewRecorder()

	apiAudit.New(dbtest.Queries(t)).List(padRec, padReq)

	apitest.RequireStatus(t, padRec, http.StatusBadRequest)
}
