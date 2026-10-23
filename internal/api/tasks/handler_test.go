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

package tasks_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/tasks"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

func TestTasksList_Empty(t *testing.T) {
	hdl := tasks.New(dbtest.Queries(t))
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/tasks",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)
}

func TestTasksGet_NotFound(t *testing.T) {
	hdl := tasks.New(dbtest.Queries(t))
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/tasks/nope",
		http.NoBody,
	)
	req = apitest.WithChiParam(req, "id", "nope")
	rec := httptest.NewRecorder()
	hdl.Get(rec, req)

	apitest.RequireStatus(t, rec, http.StatusNotFound)
}

// TestTasksList_FiltersAcceptBothSpellings: the contract spells the filters in camelCase and older
// clients send snake_case. Both are read, camelCase first, and the filters are exclusive.
func TestTasksList_FiltersAcceptBothSpellings(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	now := time.Now().UTC().Format(time.RFC3339)

	for _, svc := range []string{"svc-a", "svc-b"} {
		apitest.SeedService(
			t,
			queries,
			&db.UpsertServiceParams{ServiceID: svc, ImageRef: "nginx:1"},
		)
	}

	for _, node := range []string{"node-1", "node-2"} {
		apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: node, Hostname: node + ".local"})
	}

	for _, seed := range []struct{ id, service, node, state string }{
		{id: "task-a1", service: "svc-a", node: "node-1", state: "running"},
		{id: "task-b1", service: "svc-b", node: "node-2", state: "failed"},
	} {
		err := queries.UpsertTask(context.Background(), &db.UpsertTaskParams{
			TaskID:       seed.id,
			ServiceID:    sql.NullString{String: seed.service, Valid: true},
			NodeID:       sql.NullString{String: seed.node, Valid: true},
			Slot:         sql.NullInt64{Int64: 1, Valid: true},
			ImageRef:     "nginx:1",
			CurrentState: seed.state,
			DesiredState: "running",
			CollectedAt:  now,
			Version:      1,
		})
		if err != nil {
			t.Fatalf("seed %s: %v", seed.id, err)
		}
	}

	cases := []struct {
		query string
		want  []string
	}{
		{query: "serviceId=svc-a", want: []string{"task-a1"}},
		{query: "service_id=svc-a", want: []string{"task-a1"}},
		{query: "nodeId=node-2", want: []string{"task-b1"}},
		{query: "node_id=node-2", want: []string{"task-b1"}},
		{query: "currentState=failed", want: []string{"task-b1"}},
		{query: "current_state=failed", want: []string{"task-b1"}},
		{query: "serviceId=svc-a&service_id=svc-b", want: []string{"task-a1"}},
		{query: "serviceId=svc-a&nodeId=node-2", want: []string{"task-a1"}},
	}

	hdl := tasks.New(queries)

	for _, tc := range cases {
		req := httptest.NewRequestWithContext(
			context.Background(), http.MethodGet, "/api/tasks?"+tc.query, http.NoBody,
		)
		rec := httptest.NewRecorder()
		hdl.List(rec, req)

		apitest.RequireStatus(t, rec, http.StatusOK)

		body := apitest.Decode[struct {
			Items []struct {
				TaskID string `json:"taskId"`
			} `json:"items"`
		}](t, rec)

		got := make([]string, 0, len(body.Items))
		for _, item := range body.Items {
			got = append(got, item.TaskID)
		}

		slices.Sort(got)

		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: tasks = %v, want %v", tc.query, got, tc.want)
		}
	}
}

// TestTasksList_ServiceHistoryIsOrdered: a service's list is every task Swarm retains, so a
// replaced or failed attempt stays visible — current tasks first, then by slot, then the newest
// attempt first.
func TestTasksList_ServiceHistoryIsOrdered(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	now := time.Now().UTC().Format(time.RFC3339)

	apitest.SeedService(
		t,
		queries,
		&db.UpsertServiceParams{ServiceID: "svc-a", ImageRef: "nginx:1"},
	)

	for _, seed := range []struct {
		id, current, desired, finished, started string
		slot                                    int64
	}{
		{id: "slot2-old", slot: 2, current: "shutdown", desired: "shutdown", started: "2026-01-01T00:00:00Z", finished: "2026-01-01T01:00:00Z"},
		{id: "slot1-older", slot: 1, current: "failed", desired: "shutdown", started: "2026-01-01T00:00:00Z", finished: "2026-01-01T00:10:00Z"},
		{id: "slot2-now", slot: 2, current: "running", desired: "running", started: "2026-01-01T01:00:00Z"},
		{id: "slot1-old", slot: 1, current: "shutdown", desired: "shutdown", started: "2026-01-01T00:20:00Z", finished: "2026-01-01T02:00:00Z"},
		{id: "slot1-now", slot: 1, current: "running", desired: "running", started: "2026-01-01T02:00:00Z"},
	} {
		err := queries.UpsertTask(context.Background(), &db.UpsertTaskParams{
			TaskID:       seed.id,
			ServiceID:    sql.NullString{String: "svc-a", Valid: true},
			Slot:         sql.NullInt64{Int64: seed.slot, Valid: true},
			ImageRef:     "nginx:1",
			CurrentState: seed.current,
			DesiredState: seed.desired,
			CollectedAt:  now,
			Version:      1,
			StartedAt:    sql.NullString{String: seed.started, Valid: seed.started != ""},
			FinishedAt:   sql.NullString{String: seed.finished, Valid: seed.finished != ""},
		})
		if err != nil {
			t.Fatalf("seed %s: %v", seed.id, err)
		}
	}

	req := httptest.NewRequestWithContext(
		context.Background(), http.MethodGet, "/api/tasks?serviceId=svc-a", http.NoBody,
	)
	rec := httptest.NewRecorder()
	tasks.New(queries).List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		Items []struct {
			TaskID string `json:"taskId"`
		} `json:"items"`
	}](t, rec)

	got := make([]string, 0, len(body.Items))
	for _, item := range body.Items {
		got = append(got, item.TaskID)
	}

	want := []string{"slot1-now", "slot2-now", "slot1-old", "slot1-older", "slot2-old"}
	if !slices.Equal(got, want) {
		t.Errorf("tasks = %v, want %v", got, want)
	}
}
