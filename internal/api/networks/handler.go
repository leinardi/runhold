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

// Package networks implements HTTP handlers for GET /api/networks.
package networks

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/api/consumerview"
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/removal"
)

const contentTypeJSON = "application/json"

type networkJSON struct {
	consumerview.Fields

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
	queries   *db.Queries
	projector *consumers.Projector
}

// New returns a Handler. projector supplies the v0.6 consumer answers (see internal/consumers).
func New(queries *db.Queries, projector *consumers.Projector) *Handler {
	return &Handler{queries: queries, projector: projector}
}

// consumerFields returns the shared consumer/removal block for one network.
//
// The projection is computed per request rather than cached: it is one transaction over the
// inventory tables, and a cache would have to be invalidated on every snapshot from every agent —
// a stale "safe" is precisely the answer this feature must never give.
func consumerFields(
	projection *consumers.Projection,
	row *db.Network,
) consumerview.Fields {
	rem := removal.Network(row.Name, row.Driver, row.Scope, row.Ingress)

	verdict, ok := projection.Networks[row.NetworkID]
	if !ok {
		return consumerview.Missing(rem)
	}

	return consumerview.From(verdict, rem)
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

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project network consumers", err)

		return
	}

	total := len(rows)
	page := apierr.Paginate(rows, offset, limit)

	items := make([]networkJSON, 0, len(page))
	for idx := range page {
		items = append(items, networkToJSON(&page[idx], consumerFields(projection, &page[idx])))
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

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project network consumers", err)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(
		networkToJSON(row, consumerFields(projection, row)),
	)
	if encErr != nil {
		apierr.WriteInternal(resp, "encode network", encErr)
	}
}

func networkToJSON(row *db.Network, fields consumerview.Fields) networkJSON {
	rec := networkJSON{
		Fields:      fields,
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
