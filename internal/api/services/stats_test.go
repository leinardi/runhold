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

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/services"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/transport/hub"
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
	Unconfirmed      int      `json:"unconfirmed"`
	SampledAt        string   `json:"sampledAt"`
}

func TestServiceStats_NotFound(t *testing.T) {
	queries := dbtest.Queries(t)
	hdl := services.New(queries, nil, nil, nil, nil, nil)

	req := apitest.WithChiParam(httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services/nope/stats",
		http.NoBody,
	), "id", "nope")
	rec := httptest.NewRecorder()
	hdl.Stats(rec, req)

	apitest.RequireStatus(t, rec, http.StatusNotFound)
}

// A service with no running replica must still answer 200 with null readings: the Runtime tiles
// render "—" for that, and an error page on a polling detail view would be worse than useless.
func TestServiceStats_NoRunningContainers(t *testing.T) {
	queries := dbtest.Queries(t)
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
	queries := dbtest.Queries(t)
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

// TestServiceStats_UnconfirmedReplicas: a replica whose engine could not confirm per-container
// accounting still contributes its figures, and is counted in unconfirmed so the section can say
// the sums may include engine-wide usage; a failed replica contributes nothing and is not counted
// as sampled, so the aggregate never presents it as idle.
func TestServiceStats_UnconfirmedReplicas(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	apitest.SeedAgent(
		t,
		queries,
		&db.InsertAgentParams{AgentID: "agent-svc", Hostname: "test-host"},
	)
	seedService(t, queries, "svc-mixed")

	for _, id := range []string{"ctr-ok", "ctr-none", "ctr-gone"} {
		seedContainer(t, queries, containerSeed{
			id: id, serviceID: "svc-mixed", status: "running", agentID: "agent-svc",
		})
	}

	inline, err := json.Marshal([]dockerclient.ContainerStats{
		{ContainerID: "ctr-ok", MemoryBytes: 100, Accounting: dockerclient.AccountingConfirmed},
		{
			ContainerID: "ctr-none",
			MemoryBytes: 50,
			Accounting:  dockerclient.AccountingCgroupDriverNone,
		},
		{ContainerID: "ctr-gone", Err: "no such container"},
	})
	if err != nil {
		t.Fatalf("encode samples: %v", err)
	}

	agentHub := hub.New(queries, nil)
	apitest.AnswerOnce(t, agentHub, "agent-svc", inline)

	body := requestServiceStatsWith(t, queries, dispatcher.New(agentHub, nil, queries), "svc-mixed")

	if body.Containers != 3 || body.Sampled != 2 || body.Unconfirmed != 1 {
		t.Errorf("containers/sampled/unconfirmed = %d/%d/%d, want 3/2/1",
			body.Containers, body.Sampled, body.Unconfirmed)
	}

	if body.MemoryBytes == nil || *body.MemoryBytes != 150 {
		t.Errorf("memoryBytes = %v, want 150: the sum of the two readings, the failed one excluded",
			body.MemoryBytes)
	}
}

func requestServiceStats(t *testing.T, queries *db.Queries, serviceID string) serviceStatsResponse {
	t.Helper()

	return requestServiceStatsWith(t, queries, nil, serviceID)
}

func requestServiceStatsWith(
	t *testing.T,
	queries *db.Queries,
	disp *dispatcher.Dispatcher,
	serviceID string,
) serviceStatsResponse {
	t.Helper()

	hdl := services.New(queries, disp, nil, nil, nil, nil)
	req := apitest.WithChiParam(httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services/"+serviceID+"/stats",
		http.NoBody,
	), "id", serviceID)
	rec := httptest.NewRecorder()
	hdl.Stats(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[serviceStatsResponse](t, rec)

	if body.ServiceID != serviceID {
		t.Errorf("serviceId: got %q want %q", body.ServiceID, serviceID)
	}

	return body
}

func seedService(t *testing.T, queries *db.Queries, serviceID string) {
	t.Helper()

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: serviceID,
		Name:      serviceID,
		ImageRef:  "nginx:latest",
	})
}

type containerSeed struct {
	id        string
	serviceID string
	status    string
	agentID   string
}

func seedContainer(t *testing.T, queries *db.Queries, seed containerSeed) {
	t.Helper()

	apitest.SeedContainer(t, queries, &db.UpsertContainerParams{
		ContainerID:    seed.id,
		Name:           seed.id,
		ImageRef:       "nginx:latest",
		Status:         seed.status,
		SwarmServiceID: sql.NullString{String: seed.serviceID, Valid: true},
		AgentID:        sql.NullString{String: seed.agentID, Valid: seed.agentID != ""},
		CollectedAt:    "2026-01-01T00:00:00Z",
	})
}
