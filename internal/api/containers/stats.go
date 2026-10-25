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

package containers

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/runtimestats"
)

// containerStatsJSON is one on-demand CPU/memory reading.
//
// The numeric fields are pointers so an unavailable reading serializes as null: zero CPU is a
// real answer (an idle container) and must not be indistinguishable from "could not sample".
type containerStatsJSON struct {
	ContainerID      string   `json:"containerId"`
	Name             string   `json:"name,omitempty"`
	CPUPercent       *float64 `json:"cpuPercent"`
	MemoryBytes      *uint64  `json:"memoryBytes"`
	MemoryLimitBytes *uint64  `json:"memoryLimitBytes"`
	SampledAt        string   `json:"sampledAt"`
	Error            string   `json:"error,omitempty"`
	// AccountingWarning keeps the figures but says they may cover the whole engine; see
	// runtimestats.AccountingWarning.
	AccountingWarning string `json:"accountingWarning,omitempty"`
}

// Stats handles GET /api/containers/{id}/stats: one live CPU/memory reading for a container,
// taken now via its owning agent. Read-only, not audited, nothing stored.
//
// A container that cannot be sampled (stopped, agent offline) returns 200 with null readings and
// an error string rather than a failure status — the detail tile renders "—" either way, and a
// polling page should not surface an error banner because a replica happens to be down.
func (hdl *Handler) Stats(resp http.ResponseWriter, req *http.Request) {
	containerID := chi.URLParam(req, "id")

	cont, err := hdl.queries.GetContainerByID(req.Context(), containerID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get container", err)

		return
	}

	if !cont.AgentID.Valid {
		writeContainerStats(
			resp,
			unavailableStats(containerID, cont.Name, "container has no associated agent"),
		)

		return
	}

	samples, err := hdl.sampler.SampleAgent(
		req.Context(),
		cont.AgentID.String,
		containerID,
		[]string{containerID},
	)
	if err != nil || len(samples) == 0 {
		detail := "agent returned no sample"
		if err != nil {
			detail = err.Error()
		}

		writeContainerStats(resp, unavailableStats(containerID, cont.Name, detail))

		return
	}

	sample := statsToJSON(&samples[0])
	if sample.Name == "" {
		sample.Name = cont.Name
	}

	writeContainerStats(resp, sample)
}

// statsToJSON converts an agent sample, leaving the numbers null when the sample carries an error.
func statsToJSON(sample *dockerclient.ContainerStats) *containerStatsJSON {
	out := &containerStatsJSON{
		ContainerID: sample.ContainerID,
		Name:        sample.Name,
		SampledAt:   sample.SampledAt,
		Error:       sample.Err,
	}

	if out.SampledAt == "" {
		out.SampledAt = time.Now().UTC().Format(time.RFC3339)
	}

	if sample.Err != "" {
		return out
	}

	cpu := sample.CPUPercent
	mem := sample.MemoryBytes
	limit := sample.MemoryLimitBytes
	out.CPUPercent = &cpu
	out.MemoryBytes = &mem
	out.MemoryLimitBytes = &limit
	out.AccountingWarning = runtimestats.AccountingWarning(sample)

	return out
}

func unavailableStats(containerID, name, detail string) *containerStatsJSON {
	return &containerStatsJSON{
		ContainerID: containerID,
		Name:        name,
		SampledAt:   time.Now().UTC().Format(time.RFC3339),
		Error:       detail,
	}
}

func writeContainerStats(resp http.ResponseWriter, body *containerStatsJSON) {
	data, err := json.Marshal(body)
	if err != nil {
		apierr.WriteInternal(resp, "encode container stats", err)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)
	_, _ = resp.Write(data)
}
