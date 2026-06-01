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

// Package networks implements HTTP handlers for GET /api/networks.
package networks

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/driftlock/internal/api/apierr"
	"github.com/leinardi/driftlock/internal/db"
)

const contentTypeJSON = "application/json"

type networkJSON struct {
	NetworkID   string           `json:"networkId"`
	AgentID     *string          `json:"agentId"`
	Name        string           `json:"name"`
	Driver      string           `json:"driver"`
	Scope       string           `json:"scope"`
	IPAM        *json.RawMessage `json:"ipam"`
	Labels      *json.RawMessage `json:"labels"`
	Internal    bool             `json:"internal"`
	Attachable  bool             `json:"attachable"`
	Ingress     bool             `json:"ingress"`
	CollectedAt string           `json:"collectedAt"`
}

type networkListResponse struct {
	Items []networkJSON `json:"items"`
	Total int           `json:"total"`
}

// Handler provides HTTP handlers for /api/networks.
type Handler struct {
	queries *db.Queries
}

// New returns a Handler.
func New(queries *db.Queries) *Handler {
	return &Handler{queries: queries}
}

// List handles GET /api/networks.
// Query params: agent_id, limit, offset.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	agentID := req.URL.Query().Get("agent_id")
	limit, offset := apierr.ParsePagination(req)

	var (
		rows []db.Network
		err  error
	)

	if agentID != "" {
		rows, err = hdl.queries.ListNetworksByAgent(req.Context(), agentID)
	} else {
		rows, err = hdl.queries.ListNetworks(req.Context())
	}

	if err != nil {
		apierr.WriteInternal(resp, "list networks", err)

		return
	}

	total := len(rows)
	page := apierr.Paginate(rows, offset, limit)

	items := make([]networkJSON, 0, len(page))
	for idx := range page {
		items = append(items, networkToJSON(&page[idx]))
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(networkListResponse{Items: items, Total: total})
	if encErr != nil {
		apierr.WriteInternal(resp, "encode networks list", encErr)
	}
}

// Get handles GET /api/networks/{id}.
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	networkID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetNetworkByID(req.Context(), networkID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get network", err)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(networkToJSON(row))
	if encErr != nil {
		apierr.WriteInternal(resp, "encode network", encErr)
	}
}

func networkToJSON(row *db.Network) networkJSON {
	rec := networkJSON{
		NetworkID:   row.NetworkID,
		Name:        row.Name,
		Driver:      row.Driver,
		Scope:       row.Scope,
		Internal:    row.Internal,
		Attachable:  row.Attachable,
		Ingress:     row.Ingress,
		CollectedAt: row.CollectedAt,
	}

	if row.AgentID.Valid {
		rec.AgentID = &row.AgentID.String
	}

	if row.IPAMJson.Valid {
		raw := json.RawMessage(row.IPAMJson.String)
		rec.IPAM = &raw
	}

	if row.Labels.Valid {
		raw := json.RawMessage(row.Labels.String)
		rec.Labels = &raw
	}

	return rec
}
