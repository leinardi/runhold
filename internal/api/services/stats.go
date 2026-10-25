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

package services

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/runtimestats"
)

// runningStatus is the container status that can produce a stats reading; a stopped container has
// no CPU or memory to report.
const runningStatus = "running"

// serviceStatsJSON is the summed CPU/memory of a service's running task containers.
//
// Containers versus Sampled is the honesty knob: it says how much of the service the numbers
// actually cover, so a partially reachable service does not silently read as a low-usage one.
// The sums are pointers so "nothing could be sampled" serializes as null rather than as zero.
type serviceStatsJSON struct {
	ServiceID        string   `json:"serviceId"`
	CPUPercent       *float64 `json:"cpuPercent"`
	MemoryBytes      *uint64  `json:"memoryBytes"`
	MemoryLimitBytes *uint64  `json:"memoryLimitBytes"`
	Containers       int      `json:"containers"`
	Sampled          int      `json:"sampled"`
	// Unconfirmed counts the sampled replicas whose figures may include engine-wide usage.
	Unconfirmed int    `json:"unconfirmed"`
	SampledAt   string `json:"sampledAt"`
}

// Stats handles GET /api/services/{id}/stats: live CPU/memory for a service, summed over its
// running task containers and sampled now through the owning agents. Read-only, not audited.
//
// A service whose replicas are all down or whose agents are offline returns 200 with null sums
// and sampled=0; the Runtime tiles render "—" for that, which beats an error on a polling page.
func (hdl *Handler) Stats(resp http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	serviceID := chi.URLParam(req, "id")

	_, err := hdl.queries.GetServiceByID(ctx, serviceID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get service", err)

		return
	}

	conts, err := hdl.queries.ListContainersBySwarmService(ctx, serviceID)
	if err != nil {
		apierr.WriteInternal(resp, "list service containers", err)

		return
	}

	byAgent, total := groupRunningByAgent(conts)

	samples := hdl.sampler.SampleAll(ctx, serviceID, byAgent)
	agg := runtimestats.Sum(samples)

	body := serviceStatsJSON{
		ServiceID:   serviceID,
		Containers:  total,
		Sampled:     agg.Sampled,
		Unconfirmed: agg.Unconfirmed,
		SampledAt:   time.Now().UTC().Format(time.RFC3339),
	}

	if agg.Sampled > 0 {
		body.CPUPercent = &agg.CPUPercent
		body.MemoryBytes = &agg.MemoryBytes
		body.MemoryLimitBytes = &agg.MemoryLimitBytes
	}

	writeServiceStats(resp, &body)
}

// groupRunningByAgent buckets the service's running containers by owning agent so each agent is
// asked once, and returns how many containers were considered in total.
func groupRunningByAgent(conts []db.Container) (byAgent map[string][]string, total int) {
	byAgent = make(map[string][]string)

	for idx := range conts {
		cont := &conts[idx]
		if cont.Status != runningStatus {
			continue
		}

		total++

		if !cont.AgentID.Valid {
			continue
		}

		byAgent[cont.AgentID.String] = append(byAgent[cont.AgentID.String], cont.ContainerID)
	}

	return byAgent, total
}

func writeServiceStats(resp http.ResponseWriter, body *serviceStatsJSON) {
	data, err := json.Marshal(body)
	if err != nil {
		apierr.WriteInternal(resp, "encode service stats", err)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)
	_, _ = resp.Write(data)
}
