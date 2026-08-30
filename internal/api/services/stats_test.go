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

	"github.com/leinardi/runhold/internal/api/services"
	"github.com/leinardi/runhold/internal/db"
)

// serviceStatsResponse mirrors the ServiceStats schema. The sums are pointers because "nothing
// could be sampled" must decode as null, not as a confident zero.
type serviceStatsResponse struct {
	ServiceID        string   `json:"serviceId"`
	CPUPercent       *float64 `json:"cpuPercent"`
	MemoryBytes      *uint64  `json:"memoryBytes"`
	MemoryLimitBytes *uint64  `json:"memoryLimitBytes"`
	Containers       int      `json:"containers"`
	Sampled          int      `json:"sampled"`
	SampledAt        string   `json:"sampledAt"`
}

func TestServiceStats_NotFound(t *testing.T) {
	queries := openTestDB(t)
	hdl := services.New(queries, nil, nil, nil, nil)

	req := withChi(httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services/nope/stats",
		http.NoBody,
	), "nope")
	rec := httptest.NewRecorder()
	hdl.Stats(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusNotFound)
	}
}

// A service with no running replica must still answer 200 with null readings: the Runtime tiles
// render "—" for that, and an error page on a polling detail view would be worse than useless.
func TestServiceStats_NoRunningContainers(t *testing.T) {
	queries := openTestDB(t)
	seedService(t, queries, "svc-idle")
	seedContainer(t, queries, containerSeed{
		id:        "ctr-stopped",
		serviceID: "svc-idle",
		status:    "exited",
	})

	body := requestServiceStats(t, queries, "svc-idle")

	if body.Containers != 0 || body.Sampled != 0 {
		t.Errorf("counts: got %d/%d want 0/0", body.Sampled, body.Containers)
	}

	if body.CPUPercent != nil || body.MemoryBytes != nil {
		t.Errorf("readings: got cpu=%v mem=%v, want both null", body.CPUPercent, body.MemoryBytes)
	}
}

// A running replica whose agent is unknown is counted but not sampled, so the response reports
// a partial aggregate rather than pretending the service is idle.
func TestServiceStats_RunningContainerWithoutAgent_CountedButNotSampled(t *testing.T) {
	queries := openTestDB(t)
	seedService(t, queries, "svc-orphan")
	seedContainer(t, queries, containerSeed{
		id:        "ctr-running",
		serviceID: "svc-orphan",
		status:    "running",
	})

	body := requestServiceStats(t, queries, "svc-orphan")

	if body.Containers != 1 {
		t.Errorf("containers: got %d want 1", body.Containers)
	}

	if body.Sampled != 0 {
		t.Errorf("sampled: got %d want 0", body.Sampled)
	}

	if body.CPUPercent != nil {
		t.Errorf("cpuPercent: got %v, want null when nothing was sampled", *body.CPUPercent)
	}
}

func requestServiceStats(t *testing.T, queries *db.Queries, serviceID string) serviceStatsResponse {
	t.Helper()

	hdl := services.New(queries, nil, nil, nil, nil)
	req := withChi(httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services/"+serviceID+"/stats",
		http.NoBody,
	), serviceID)
	rec := httptest.NewRecorder()
	hdl.Stats(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusOK)
	}

	var body serviceStatsResponse

	err := json.NewDecoder(rec.Body).Decode(&body)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if body.ServiceID != serviceID {
		t.Errorf("serviceId: got %q want %q", body.ServiceID, serviceID)
	}

	return body
}

func seedService(t *testing.T, queries *db.Queries, serviceID string) {
	t.Helper()

	err := queries.UpsertService(context.Background(), &db.UpsertServiceParams{
		ServiceID: serviceID,
		Name:      serviceID,
		Mode:      "replicated",
		ImageRef:  "nginx:latest",
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}
}

type containerSeed struct {
	id        string
	serviceID string
	status    string
}

func seedContainer(t *testing.T, queries *db.Queries, seed containerSeed) {
	t.Helper()

	err := queries.UpsertContainer(context.Background(), &db.UpsertContainerParams{
		ContainerID:    seed.id,
		Name:           seed.id,
		ImageRef:       "nginx:latest",
		Status:         seed.status,
		SwarmServiceID: sql.NullString{String: seed.serviceID, Valid: true},
		CollectedAt:    "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("upsert container: %v", err)
	}
}
