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

package containers_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/containers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

func TestContainersList_Empty(t *testing.T) {
	hdl := containers.New(dbtest.Queries(t), nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/containers",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)
}

func TestContainersGet_NotFound(t *testing.T) {
	hdl := containers.New(dbtest.Queries(t), nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/containers/nope",
		http.NoBody,
	)
	req = apitest.WithChiParam(req, "id", "nope")
	rec := httptest.NewRecorder()
	hdl.Get(rec, req)

	apitest.RequireStatus(t, rec, http.StatusNotFound)
}

// TestContainersList_TaskStates: a task container carries its Swarm task's current and desired
// state, which is what tells a task Swarm replaced from one that failed. A container that is not a
// task, and one whose task row is gone, carry null rather than a guess.
func TestContainersList_TaskStates(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	now := time.Now().UTC().Format(time.RFC3339)

	apitest.SeedService(
		t,
		queries,
		&db.UpsertServiceParams{ServiceID: "svc-1", ImageRef: "nginx:1"},
	)

	err := queries.UpsertTask(context.Background(), &db.UpsertTaskParams{
		TaskID:       "task-1",
		ServiceID:    sql.NullString{String: "svc-1", Valid: true},
		ImageRef:     "nginx:1",
		CurrentState: "shutdown",
		DesiredState: "shutdown",
		CollectedAt:  now,
		Version:      1,
	})
	if err != nil {
		t.Fatalf("seed task: %v", err)
	}

	for _, seed := range []struct{ id, taskID string }{
		{id: "ctr-task", taskID: "task-1"},
		{id: "ctr-gone", taskID: "task-gone"},
		{id: "ctr-plain"},
	} {
		apitest.SeedContainer(t, queries, &db.UpsertContainerParams{
			ContainerID: seed.id,
			ImageRef:    "nginx:1",
			Status:      "exited",
			SwarmTaskID: sql.NullString{String: seed.taskID, Valid: seed.taskID != ""},
			CollectedAt: now,
		})
	}

	hdl := containers.New(queries, nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(), http.MethodGet, "/api/containers", http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		Items []struct {
			ContainerID      string  `json:"containerId"`
			TaskState        *string `json:"taskState"`
			TaskDesiredState *string `json:"taskDesiredState"`
		} `json:"items"`
	}](t, rec)

	want := map[string][2]string{
		"ctr-task":  {"shutdown", "shutdown"},
		"ctr-gone":  {},
		"ctr-plain": {},
	}

	for _, item := range body.Items {
		expected, ok := want[item.ContainerID]
		if !ok {
			t.Fatalf("unexpected container %q", item.ContainerID)
		}

		if got := [2]string{deref(item.TaskState), deref(item.TaskDesiredState)}; got != expected {
			t.Errorf("%s: task states = %v, want %v", item.ContainerID, got, expected)
		}

		if expected == [2]string{} && (item.TaskState != nil || item.TaskDesiredState != nil) {
			t.Errorf(
				"%s: task states must be null, got %v/%v",
				item.ContainerID,
				item.TaskState,
				item.TaskDesiredState,
			)
		}
	}

	if len(body.Items) != len(want) {
		t.Errorf("items = %d, want %d", len(body.Items), len(want))
	}
}

func deref(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}
