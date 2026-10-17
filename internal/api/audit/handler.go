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
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	auditmodel "github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/redact"
)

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
	// Outcome is omitempty rather than an explicit null like the pointers above it: every row
	// recorded before migration 040 has none, and those would otherwise carry "outcome": null
	// forever. runId set the same precedent.
	Outcome *auditmodel.Outcome `json:"outcome,omitempty"`
}

type paginationMeta struct {
	Total  int64 `json:"total"`
	Limit  int   `json:"limit"`
	Offset int   `json:"offset"`
}

type auditListResponse struct {
	Events []auditEventJSON `json:"events"`
	Meta   paginationMeta   `json:"meta"`
	// Facets is present only when the caller asked for it with facets=true.
	Facets *facetsJSON `json:"facets,omitempty"`
}

// facetCountJSON is one value of a filter-bar facet and how many events choosing it would leave.
type facetCountJSON struct {
	Value string `json:"value"`
	Count int64  `json:"count"`
}

// facetsJSON carries the per-value counts behind the Activity filter-bar menus.
type facetsJSON struct {
	TargetTypes []facetCountJSON `json:"targetTypes"`
	Nodes       []facetCountJSON `json:"nodes"`
	Actions     []facetCountJSON `json:"actions"`
	Results     []facetCountJSON `json:"results"`
	Triggers    []facetCountJSON `json:"triggers"`
}

// Handler serves GET /api/audit and GET /api/audit/{operationId}.
type Handler struct {
	queries *db.Queries
}

// New returns a Handler.
func New(queries *db.Queries) *Handler {
	return &Handler{queries: queries}
}

// Accepted values of the order query parameter.
const (
	orderDesc = "desc"
	orderAsc  = "asc"
)

// maxSearchRunes caps the q parameter. A search is something typed into a box; anything longer is
// not one, and each character is matched against every stored field of every event.
const maxSearchRunes = 200

// List handles GET /api/audit.
// Optional filters: actor, target_type, target_id, action, result, trigger, node_id,
// run_id, since, until, and q, a search over the stored fields. order is desc (default, newest
// first) or asc.
// Pagination: limit (default 100, max 500), offset (default 0).
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	limit, offset := apierr.ParsePagination(req)
	queryParams := req.URL.Query()

	filterParams, invalid := parseFilters(queryParams)
	if invalid != "" {
		apierr.WriteError(resp, http.StatusBadRequest, "invalid_param", invalid)

		return
	}

	filterParams.Limit = int64(limit)
	filterParams.Offset = int64(offset)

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

	var facets *facetsJSON

	if queryParams.Get("facets") == "true" {
		counts, facetErr := hdl.queries.CountAuditEventFacets(ctx, &filterParams)
		if facetErr != nil {
			apierr.WriteInternal(resp, "count audit event facets", facetErr)

			return
		}

		facets = groupFacets(counts)
	}

	apierr.WriteJSON(resp, "encode audit list", auditListResponse{
		Events: events,
		Meta: paginationMeta{
			Total:  total,
			Limit:  limit,
			Offset: offset,
		},
		Facets: facets,
	})
}

// parseFilters reads the filters List and Export share. A non-empty second value is the message of
// the 400 a malformed parameter answers with.
func parseFilters(queryParams url.Values) (filterParams db.AuditFilterParams, invalid string) {
	filterParams = db.AuditFilterParams{
		Actor:      queryParams.Get("actor"),
		TargetType: queryParams.Get("target_type"),
		TargetID:   queryParams.Get("target_id"),
		Action:     queryParams.Get("action"),
		Result:     queryParams.Get("result"),
		RunID:      queryParams.Get("run_id"),
		Trigger:    queryParams.Get("trigger"),
		NodeID:     queryParams.Get("node_id"),
	}

	// The cap applies to q as sent, which is what the spec's maxLength describes; trimming is only
	// so that surrounding spaces typed into the box do not narrow the search.
	search := queryParams.Get("q")
	if utf8.RuneCountInString(search) > maxSearchRunes {
		return filterParams, fmt.Sprintf("q must be at most %d characters", maxSearchRunes)
	}

	filterParams.Query = strings.TrimSpace(search)

	sinceStr := queryParams.Get("since")
	if sinceStr != "" {
		since, err := time.Parse(time.RFC3339, sinceStr)
		if err != nil {
			return filterParams, "since must be RFC3339 date-time"
		}

		filterParams.Since = since.UTC()
	}

	untilStr := queryParams.Get("until")
	if untilStr != "" {
		until, err := time.Parse(time.RFC3339, untilStr)
		if err != nil {
			return filterParams, "until must be RFC3339 date-time"
		}

		filterParams.Until = until.UTC()
	}

	switch queryParams.Get("order") {
	case "", orderDesc:
	case orderAsc:
		filterParams.Ascending = true
	default:
		return filterParams, "order must be desc or asc"
	}

	return filterParams, ""
}

// groupFacets sorts the flat per-facet rows into their menus, each ordered by value. Every menu is
// a non-nil slice so an empty one serializes as [] rather than null.
func groupFacets(counts []db.AuditFacetCount) *facetsJSON {
	facets := &facetsJSON{
		TargetTypes: []facetCountJSON{},
		Nodes:       []facetCountJSON{},
		Actions:     []facetCountJSON{},
		Results:     []facetCountJSON{},
		Triggers:    []facetCountJSON{},
	}

	byFacet := map[string]*[]facetCountJSON{
		"target_type": &facets.TargetTypes,
		"node_id":     &facets.Nodes,
		"action":      &facets.Actions,
		"result":      &facets.Results,
		"trigger":     &facets.Triggers,
	}

	for idx := range counts {
		menu, known := byFacet[counts[idx].Facet]
		if !known {
			continue
		}

		*menu = append(*menu, facetCountJSON{Value: counts[idx].Value, Count: counts[idx].Count})
	}

	for _, menu := range byFacet {
		sort.Slice(*menu, func(i, j int) bool { return (*menu)[i].Value < (*menu)[j].Value })
	}

	return facets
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

	apierr.WriteJSON(resp, "encode audit event", evt)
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

	// Rows written before the insert site redacted still hold raw text, so every projection
	// redacts again on the way out (security.md §5.7).
	if row.ErrorDetails.Valid {
		errorDetails := redact.Credentials(row.ErrorDetails.String)
		evt.ErrorDetails = &errorDetails
	}

	if row.EndedAt.Valid {
		endedAt := row.EndedAt.Time.UTC().Format(time.RFC3339)
		evt.EndedAt = &endedAt
	}

	// A stored outcome is validated on the way out, not trusted: part of it originated in an
	// agent's answer, and the row may predate the vocabulary it names. One that does not validate
	// is omitted — the row keeps its other fields and the console falls back.
	if row.Outcome.Valid {
		outcome, ok := auditmodel.ParseOutcome([]byte(row.Outcome.String))
		if ok {
			evt.Outcome = outcome
		}
	}

	return evt
}
