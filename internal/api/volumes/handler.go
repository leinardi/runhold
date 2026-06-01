/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

// Package volumes implements HTTP handlers for GET /api/volumes.
package volumes

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/driftlock/internal/api/apierr"
	"github.com/leinardi/driftlock/internal/db"
)

const contentTypeJSON = "application/json"

type volumeJSON struct {
	VolumeName  string           `json:"volumeName"`
	AgentID     *string          `json:"agentId"`
	Driver      string           `json:"driver"`
	Scope       string           `json:"scope"`
	Mountpoint  *string          `json:"mountpoint"`
	Labels      *json.RawMessage `json:"labels"`
	Options     *json.RawMessage `json:"options"`
	CollectedAt string           `json:"collectedAt"`
}

type volumeListResponse struct {
	Items []volumeJSON `json:"items"`
	Total int          `json:"total"`
}

// Handler provides HTTP handlers for /api/volumes.
type Handler struct {
	queries *db.Queries
}

// New returns a Handler.
func New(queries *db.Queries) *Handler {
	return &Handler{queries: queries}
}

// List handles GET /api/volumes.
// Query params: agent_id, limit, offset.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	agentID := req.URL.Query().Get("agent_id")
	limit, offset := apierr.ParsePagination(req)

	var (
		rows []db.Volume
		err  error
	)

	if agentID != "" {
		rows, err = hdl.queries.ListVolumesByAgent(req.Context(), agentID)
	} else {
		rows, err = hdl.queries.ListVolumes(req.Context())
	}

	if err != nil {
		apierr.WriteInternal(resp, "list volumes", err)

		return
	}

	total := len(rows)
	page := apierr.Paginate(rows, offset, limit)

	items := make([]volumeJSON, 0, len(page))
	for idx := range page {
		items = append(items, volumeToJSON(&page[idx]))
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(volumeListResponse{Items: items, Total: total})
	if encErr != nil {
		apierr.WriteInternal(resp, "encode volumes list", encErr)
	}
}

// Get handles GET /api/volumes/{name}.
// Query param: agent_id (optional).
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	volumeName := chi.URLParam(req, "name")
	agentID := req.URL.Query().Get("agent_id")

	row, err := hdl.queries.GetVolumeByNameAndAgent(req.Context(), volumeName, agentID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get volume", err)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(volumeToJSON(row))
	if encErr != nil {
		apierr.WriteInternal(resp, "encode volume", encErr)
	}
}

func volumeToJSON(row *db.Volume) volumeJSON {
	rec := volumeJSON{
		VolumeName:  row.VolumeName,
		Driver:      row.Driver,
		Scope:       row.Scope,
		CollectedAt: row.CollectedAt,
	}

	if row.AgentID.Valid {
		rec.AgentID = &row.AgentID.String
	}

	if row.Mountpoint.Valid {
		rec.Mountpoint = &row.Mountpoint.String
	}

	if row.Labels.Valid {
		raw := json.RawMessage(row.Labels.String)
		rec.Labels = &raw
	}

	if row.Options.Valid {
		raw := json.RawMessage(row.Options.String)
		rec.Options = &raw
	}

	return rec
}
