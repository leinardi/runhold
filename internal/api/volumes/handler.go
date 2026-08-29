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

// Package volumes implements HTTP handlers for GET /api/volumes.
package volumes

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

type volumeJSON struct {
	consumerview.Fields

	VolumeName string  `json:"volumeName"`
	AgentID    *string `json:"agentId"`
	Driver     string  `json:"driver"`
	Scope      string  `json:"scope"`
	// mountPoint, not mountpoint: the OpenAPI Volume schema, the generated TS types and
	// ResourcesPage.vue all spell it camelCase. The mismatch made the column render "—"
	// against a real controller while working in demo mode, which is why it went unnoticed.
	Mountpoint  *string          `json:"mountPoint"`
	Labels      *json.RawMessage `json:"labels"`
	Options     *json.RawMessage `json:"options"`
	CollectedAt string           `json:"collectedAt"`

	// LastSeenUsedAt, Protected and ReclaimCandidate are volume-only: reclaim candidacy is a
	// judgement about storage that has sat unused, which has no analog for the other kinds.
	LastSeenUsedAt   *string `json:"lastSeenUsedAt"`
	Protected        bool    `json:"protected"`
	ReclaimCandidate bool    `json:"reclaimCandidate"`
}

type volumeListResponse struct {
	Items []volumeJSON `json:"items"`
	Total int          `json:"total"`
}

// Handler provides HTTP handlers for /api/volumes.
type Handler struct {
	queries   *db.Queries
	projector *consumers.Projector
}

// New returns a Handler. projector supplies the v0.6 consumer answers (see internal/consumers).
func New(queries *db.Queries, projector *consumers.Projector) *Handler {
	return &Handler{queries: queries, projector: projector}
}

// volumeVerdict looks up one volume's answer. Identity is (volumeName, agentId) — the same name can
// exist independently on every node, so a bare name would collide across agents.
func volumeVerdict(
	projection *consumers.Projection,
	row *db.Volume,
) (consumers.VolumeVerdict, removal.Verdict) {
	rem := removal.Volume(row.Driver, row.Scope)

	verdict, ok := projection.Volumes[consumers.VolumeKey{
		VolumeName: row.VolumeName,
		AgentID:    row.AgentID.String,
	}]
	if !ok {
		verdict = consumers.VolumeVerdict{Verdict: consumerview.MissingVerdict()}
	}

	return verdict, rem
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

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project volume consumers", err)

		return
	}

	total := len(rows)
	page := apierr.Paginate(rows, offset, limit)

	items := make([]volumeJSON, 0, len(page))

	for idx := range page {
		verdict, rem := volumeVerdict(projection, &page[idx])
		items = append(items, volumeToJSON(&page[idx], &verdict, rem))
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

	projection, err := hdl.projector.Project(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "project volume consumers", err)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	verdict, rem := volumeVerdict(projection, row)

	encErr := json.NewEncoder(resp).Encode(volumeToJSON(row, &verdict, rem))
	if encErr != nil {
		apierr.WriteInternal(resp, "encode volume", encErr)
	}
}

func volumeToJSON(
	row *db.Volume,
	verdict *consumers.VolumeVerdict,
	rem removal.Verdict,
) volumeJSON {
	rec := volumeJSON{
		VolumeName:       row.VolumeName,
		Driver:           row.Driver,
		Scope:            row.Scope,
		CollectedAt:      row.CollectedAt,
		Fields:           consumerview.From(verdict.Verdict, rem),
		Protected:        verdict.Protected,
		ReclaimCandidate: verdict.ReclaimCandidate,
	}

	if verdict.LastSeenUsedAt != "" {
		rec.LastSeenUsedAt = &verdict.LastSeenUsedAt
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
