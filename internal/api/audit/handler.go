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

// Package audit implements HTTP handlers for /api/audit.
package audit

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/db"
)

const contentTypeJSON = "application/json"

type auditEventJSON struct {
	OperationID  string  `json:"operationId"`
	RunID        *string `json:"runId,omitempty"`
	Trigger      string  `json:"trigger"`
	Actor        string  `json:"actor"`
	TargetType   string  `json:"targetType"`
	TargetID     string  `json:"targetId"`
	TargetName   *string `json:"targetName"`
	NodeID       *string `json:"nodeId"`
	Action       string  `json:"action"`
	Result       string  `json:"result"`
	ErrorDetails *string `json:"errorDetails"`
	StartedAt    string  `json:"startedAt"`
	EndedAt      *string `json:"endedAt"`
}

type paginationMeta struct {
	Total  int64 `json:"total"`
	Limit  int   `json:"limit"`
	Offset int   `json:"offset"`
}

type auditListResponse struct {
	Events []auditEventJSON `json:"events"`
	Meta   paginationMeta   `json:"meta"`
}

// Handler serves GET /api/audit and GET /api/audit/{operationId}.
type Handler struct {
	queries *db.Queries
}

// New returns a Handler.
func New(queries *db.Queries) *Handler {
	return &Handler{queries: queries}
}

// List handles GET /api/audit.
// Optional filters: actor, target_type, target_id, action, result, trigger, node_id,
// run_id, since, until.
// Pagination: limit (default 100, max 500), offset (default 0).
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	limit, offset := apierr.ParsePagination(req)
	queryParams := req.URL.Query()

	filterParams := db.AuditFilterParams{
		Actor:      queryParams.Get("actor"),
		TargetType: queryParams.Get("target_type"),
		TargetID:   queryParams.Get("target_id"),
		Action:     queryParams.Get("action"),
		Result:     queryParams.Get("result"),
		RunID:      queryParams.Get("run_id"),
		Trigger:    queryParams.Get("trigger"),
		NodeID:     queryParams.Get("node_id"),
		Limit:      int64(limit),
		Offset:     int64(offset),
	}

	sinceStr := queryParams.Get("since")
	if sinceStr != "" {
		since, err := time.Parse(time.RFC3339, sinceStr)
		if err != nil {
			apierr.WriteError(
				resp,
				http.StatusBadRequest,
				"invalid_param",
				"since must be RFC3339 date-time",
			)

			return
		}

		filterParams.Since = since.UTC()
	}

	untilStr := queryParams.Get("until")
	if untilStr != "" {
		until, err := time.Parse(time.RFC3339, untilStr)
		if err != nil {
			apierr.WriteError(
				resp,
				http.StatusBadRequest,
				"invalid_param",
				"until must be RFC3339 date-time",
			)

			return
		}

		filterParams.Until = until.UTC()
	}

	ctx := req.Context()

	total, err := hdl.queries.CountAuditEventsFiltered(ctx, &filterParams)
	if err != nil {
		apierr.WriteInternal(resp, "count audit events", err)

		return
	}

	rows, err := hdl.queries.ListAuditEventsFiltered(ctx, &filterParams)
	if err != nil {
		apierr.WriteInternal(resp, "list audit events", err)

		return
	}

	events := make([]auditEventJSON, 0, len(rows))
	for idx := range rows {
		events = append(events, auditEventToJSON(&rows[idx]))
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(auditListResponse{
		Events: events,
		Meta: paginationMeta{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
	})
	if encErr != nil {
		apierr.WriteInternal(resp, "encode audit list", encErr)
	}
}

// Get handles GET /api/audit/{operationId}.
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	operationID := chi.URLParam(req, "operationId")

	row, err := hdl.queries.GetAuditEventByOperationID(req.Context(), operationID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get audit event", err)

		return
	}

	evt := auditEventToJSON(&row)

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(evt)
	if encErr != nil {
		apierr.WriteInternal(resp, "encode audit event", encErr)
	}
}

func auditEventToJSON(row *db.AuditEvent) auditEventJSON {
	evt := auditEventJSON{
		OperationID: row.OperationID,
		Trigger:     row.Trigger,
		Actor:       row.Actor,
		TargetType:  row.TargetType,
		TargetID:    row.TargetID,
		Action:      row.Action,
		Result:      row.Result,
		StartedAt:   row.StartedAt.UTC().Format(time.RFC3339),
	}

	if row.RunID.Valid {
		evt.RunID = &row.RunID.String
	}

	if row.TargetName.Valid {
		evt.TargetName = &row.TargetName.String
	}

	if row.NodeID.Valid {
		evt.NodeID = &row.NodeID.String
	}

	if row.ErrorDetails.Valid {
		evt.ErrorDetails = &row.ErrorDetails.String
	}

	if row.EndedAt.Valid {
		endedAt := row.EndedAt.Time.UTC().Format(time.RFC3339)
		evt.EndedAt = &endedAt
	}

	return evt
}
