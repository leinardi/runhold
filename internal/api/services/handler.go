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

// Package services implements HTTP handlers for /api/services.
package services

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/imagecheck"
)

const contentTypeJSON = "application/json"

type serviceJSON struct {
	ServiceID       string           `json:"serviceId"`
	AgentID         *string          `json:"agentId"`
	Name            string           `json:"name"`
	Mode            string           `json:"mode"`
	ReplicasDesired *int64           `json:"replicasDesired"`
	ReplicasRunning *int64           `json:"replicasRunning"`
	ImageRef        string           `json:"imageRef"`
	ImageDigest     *string          `json:"imageDigest"`
	UpdateState     *string          `json:"updateState,omitempty"`
	PolicySource    *string          `json:"policySource,omitempty"`
	Forensics       *forensicsJSON   `json:"forensics,omitempty"`
	Stack           *string          `json:"stack"`
	Ports           *json.RawMessage `json:"ports"`
	Labels          *json.RawMessage `json:"labels"`
	CollectedAt     string           `json:"collectedAt"`
}

// forensicsJSON backs the ForensicsPanel.vue shape.
type forensicsJSON struct {
	DeclaredRef    string        `json:"declaredRef"`
	ResolvedDigest string        `json:"resolvedDigest"`
	PreviousImage  *string       `json:"previousImage,omitempty"`
	UpdateState    *string       `json:"updateState,omitempty"`
	UpdateMsg      *string       `json:"updateMsg,omitempty"`
	LastStart      *string       `json:"lastStart,omitempty"`
	LastEnd        *string       `json:"lastEnd,omitempty"`
	Rollback       bool          `json:"rollback"`
	RollbackPhase  *string       `json:"rollbackPhase,omitempty"`
	Failures       []failureJSON `json:"failures,omitempty"`
}

type failureJSON struct {
	Task   string `json:"task"`
	Node   string `json:"node"`
	Reason string `json:"reason"`
}

type serviceListResponse struct {
	Items []serviceJSON `json:"items"`
	Total int           `json:"total"`
}

// imageChecker is the subset of imagecheck.Engine used by RefreshDigest.
type imageChecker interface {
	Check(ctx context.Context, svc *db.Service) (imagecheck.Result, error)
}

// Handler provides HTTP handlers for /api/services.
type Handler struct {
	queries    *db.Queries
	dispatcher *dispatcher.Dispatcher
	checker    imageChecker
}

// New returns a Handler.
func New(queries *db.Queries, disp *dispatcher.Dispatcher, checker imageChecker) *Handler {
	return &Handler{queries: queries, dispatcher: disp, checker: checker}
}

// List handles GET /api/services.
// Query params: stack, limit, offset.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	stack := req.URL.Query().Get("stack")
	limit, offset := apierr.ParsePagination(req)

	var (
		rows []db.Service
		err  error
	)

	if stack != "" {
		rows, err = hdl.queries.ListServicesByStack(req.Context(), stack)
	} else {
		rows, err = hdl.queries.ListServices(req.Context())
	}

	if err != nil {
		apierr.WriteInternal(resp, "list services", err)

		return
	}

	total := len(rows)
	page := apierr.Paginate(rows, offset, limit)

	items := make([]serviceJSON, 0, len(page))
	for idx := range page {
		items = append(items, serviceToJSON(&page[idx]))
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(serviceListResponse{Items: items, Total: total})
	if encErr != nil {
		apierr.WriteInternal(resp, "encode services list", encErr)
	}
}

// Get handles GET /api/services/{id}.
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetServiceByID(req.Context(), serviceID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get service", err)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(serviceToJSON(row))
	if encErr != nil {
		apierr.WriteInternal(resp, "encode service", encErr)
	}
}

func serviceToJSON(row *db.Service) serviceJSON {
	rec := serviceJSON{
		ServiceID:   row.ServiceID,
		Name:        row.Name,
		Mode:        row.Mode,
		ImageRef:    row.ImageRef,
		CollectedAt: row.CollectedAt,
	}

	if row.AgentID.Valid {
		rec.AgentID = &row.AgentID.String
	}

	if row.ReplicasDesired.Valid {
		rec.ReplicasDesired = &row.ReplicasDesired.Int64
	}

	if row.ReplicasRunning.Valid {
		rec.ReplicasRunning = &row.ReplicasRunning.Int64
	}

	if row.ImageDigest.Valid {
		rec.ImageDigest = &row.ImageDigest.String
	}

	if row.Stack.Valid {
		rec.Stack = &row.Stack.String
	}

	if row.Ports.Valid {
		raw := json.RawMessage(row.Ports.String)
		rec.Ports = &raw
	}

	if row.Labels.Valid {
		raw := json.RawMessage(row.Labels.String)
		rec.Labels = &raw
	}

	return rec
}
