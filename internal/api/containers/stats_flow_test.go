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
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/containers"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/transport/hub"
)

// containerStatsResponse mirrors the ContainerStats schema; the figures are pointers so a failed
// sample decodes as null rather than as a confident zero.
type containerStatsResponse struct {
	CPUPercent        *float64 `json:"cpuPercent"`
	MemoryBytes       *uint64  `json:"memoryBytes"`
	Error             string   `json:"error"`
	AccountingWarning string   `json:"accountingWarning"`
}

// TestContainerStats_AccountingWarning: an unconfirmed reading keeps its figures and names why
// they may cover the whole engine; only the agent's confirmation clears the warning, so a reading
// from an agent that predates the check is reported as unchecked; a failed sample has no figures
// to qualify.
func TestContainerStats_AccountingWarning(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		sample      dockerclient.ContainerStats
		wantFigures bool
		wantWarning string
	}{
		{
			name: "confirmed",
			sample: dockerclient.ContainerStats{
				MemoryBytes: 100,
				Accounting:  dockerclient.AccountingConfirmed,
			},
			wantFigures: true,
		},
		{
			name: "cgroup driver none",
			sample: dockerclient.ContainerStats{
				MemoryBytes: 100,
				Accounting:  dockerclient.AccountingCgroupDriverNone,
			},
			wantFigures: true,
			wantWarning: "cgroup_driver_none",
		},
		{
			name: "engine info failed",
			sample: dockerclient.ContainerStats{
				MemoryBytes: 100,
				Accounting:  dockerclient.AccountingEngineInfoFailed,
			},
			wantFigures: true,
			wantWarning: "engine_info_failed",
		},
		{
			name:        "agent predates the check",
			sample:      dockerclient.ContainerStats{MemoryBytes: 100},
			wantFigures: true,
			wantWarning: "agent_unchecked",
		},
		{
			name:        "unrecognized value",
			sample:      dockerclient.ContainerStats{MemoryBytes: 100, Accounting: "something_new"},
			wantFigures: true,
			wantWarning: "agent_unchecked",
		},
		{
			name:   "failed sample",
			sample: dockerclient.ContainerStats{Err: "no such container"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			queries := setupContainerDB(t, "agent-stats", "c-stats", "stats-c", sql.NullString{})

			sample := tc.sample
			sample.ContainerID = "c-stats"

			inline, err := json.Marshal([]dockerclient.ContainerStats{sample})
			if err != nil {
				t.Fatalf("encode sample: %v", err)
			}

			agentHub := hub.New(queries, nil)
			apitest.AnswerOnce(t, agentHub, "agent-stats", inline)

			hdl := containers.New(
				queries,
				dispatcher.New(agentHub, contNoopAuditor{}, queries),
				contNoopAuditor{},
				nil,
			)

			router := chi.NewRouter()
			router.Get("/containers/{id}/stats", hdl.Stats)

			req := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				"/containers/c-stats/stats",
				http.NoBody,
			)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			apitest.RequireStatus(t, rec, http.StatusOK)

			body := apitest.Decode[containerStatsResponse](t, rec)

			if gotFigures := body.CPUPercent != nil &&
				body.MemoryBytes != nil; gotFigures != tc.wantFigures {
				t.Errorf(
					"figures present = %v, want %v (body %+v)",
					gotFigures,
					tc.wantFigures,
					body,
				)
			}

			if !tc.wantFigures && body.Error == "" {
				t.Errorf("error is empty, want the failure carried")
			}

			if body.AccountingWarning != tc.wantWarning {
				t.Errorf("accountingWarning = %q, want %q", body.AccountingWarning, tc.wantWarning)
			}
		})
	}
}
