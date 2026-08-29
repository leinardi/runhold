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

// Package secrets implements HTTP handlers for GET /api/secrets.
// Secret values are NEVER exposed — metadata only.
package secrets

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

// secretJSON is the JSON response for a secret. Values are never included — metadata only.
type secretJSON struct {
	consumerview.Fields

	SecretID    string           `json:"secretId"`
	AgentID     *string          `json:"agentId"`
	Name        string           `json:"name"`
	Labels      *json.RawMessage `json:"labels"`
	CreatedAt   *string          `json:"createdAt"`
	UpdatedAt   *string          `json:"updatedAt"`
	CollectedAt string           `json:"collectedAt"`
}

type secretListResponse struct {
	Items []secretJSON `json:"items"`
	Total int          `json:"total"`
}

// Handler provides HTTP handlers for /api/secrets.
type Handler struct {
	queries   *db.Queries
	projector *consumers.Projector
}

// New returns a Handler. projector supplies the v0.6 consumer answers (see internal/consumers).
//
// A secret's consumers are the Swarm services declaring it, and that answer is complete by
// construction: Docker secret objects are Swarm-only, so nothing outside a service can hold one —
// including a service scaled to zero, which still owns what it declares.
func New(queries *db.Queries, projector *consumers.Projector) *Handler {
	return &Handler{queries: queries, projector: projector}
}

// consumerFields returns the shared consumer/removal block for one secret.
func consumerFields(projection *consumers.Projection, id string) consumerview.Fields {
	rem := removal.SwarmObject()

	verdict, ok := projection.Secrets[id]
	if !ok {
		return consumerview.Missing(rem)
	}

	return consumerview.From(verdict, rem)
}

// List handles GET /api/secrets.
// Query params: agent_id, limit, offset.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	agentID := req.URL.Query().Get("agent_id")
	limit, offset := apierr.ParsePagination(req)

	var (
		rows []db.Secret
		err  error
	)

	if agentID != "" {
		rows, err = hdl.queries.ListSecretsByAgent(req.Context(), agentID)
	} else {
		rows, err = hdl.queries.ListSecrets(req.Context())
	}

	if err != nil {
		apierr.WriteInternal(resp, "list secrets", err)

		return
	}

	total := len(rows)
	page := apierr.Paginate(rows, offset, limit)

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project secret consumers", err)

		return
	}

	items := make([]secretJSON, 0, len(page))

	for idx := range page {
		fields := consumerFields(projection, page[idx].SecretID)
		items = append(items, secretToJSON(&page[idx], fields))
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(secretListResponse{Items: items, Total: total})
	if encErr != nil {
		apierr.WriteInternal(resp, "encode secrets list", encErr)
	}
}

// Get handles GET /api/secrets/{id}.
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	secretID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetSecretByID(req.Context(), secretID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get secret", err)

		return
	}

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project secret consumers", err)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(
		secretToJSON(row, consumerFields(projection, row.SecretID)),
	)
	if encErr != nil {
		apierr.WriteInternal(resp, "encode secret", encErr)
	}
}

func secretToJSON(row *db.Secret, fields consumerview.Fields) secretJSON {
	rec := secretJSON{
		SecretID:    row.SecretID,
		Name:        row.Name,
		CollectedAt: row.CollectedAt,
		Fields:      fields,
	}

	if row.AgentID.Valid {
		rec.AgentID = &row.AgentID.String
	}

	if row.Labels.Valid {
		raw := json.RawMessage(row.Labels.String)
		rec.Labels = &raw
	}

	if row.CreatedAt.Valid {
		rec.CreatedAt = &row.CreatedAt.String
	}

	if row.UpdatedAt.Valid {
		rec.UpdatedAt = &row.UpdatedAt.String
	}

	return rec
}
