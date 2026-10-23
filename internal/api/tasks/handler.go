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

// Package tasks implements HTTP handlers for GET /api/tasks.
package tasks

import (
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/db"
)

type taskJSON struct {
	TaskID       string  `json:"taskId"`
	ServiceID    string  `json:"serviceId"`
	Slot         *int64  `json:"slot"`
	NodeID       *string `json:"nodeId"`
	DesiredState string  `json:"desiredState"`
	CurrentState string  `json:"currentState"`
	Error        *string `json:"error"`
	ExitCode     *int64  `json:"exitCode"`
	Image        string  `json:"image"`
	ImageDigest  *string `json:"imageDigest"`
	ContainerID  *string `json:"containerId"`
	CreatedAt    *string `json:"createdAt"`
	StartedAt    *string `json:"startedAt"`
	FinishedAt   *string `json:"finishedAt"`
}

// Handler provides HTTP handlers for /api/tasks.
type Handler struct {
	queries *db.Queries
}

// New returns a Handler.
func New(queries *db.Queries) *Handler {
	return &Handler{queries: queries}
}

// List handles GET /api/tasks.
// Query params: serviceId, nodeId, currentState (each also accepted in snake_case), limit, offset.
// The filters are exclusive, not combined: the first one present, in that order, is the one
// applied. A service's list is its whole retained history, current tasks first.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	query := req.URL.Query()
	serviceID := apierr.FirstParam(query, "serviceId", "service_id")
	nodeID := apierr.FirstParam(query, "nodeId", "node_id")
	currentState := apierr.FirstParam(query, "currentState", "current_state")

	rows, err := hdl.fetchTasks(req, serviceID, nodeID, currentState)
	if err != nil {
		apierr.WriteInternal(resp, "list tasks", err)

		return
	}

	apierr.RespondPage(resp, req, "encode tasks list", rows, taskToJSON)
}

// Get handles GET /api/tasks/{id}.
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	taskID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetTaskByID(req.Context(), taskID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get task", err)

		return
	}

	apierr.WriteJSON(resp, "encode task", taskToJSON(row))
}

func (hdl *Handler) fetchTasks(
	req *http.Request,
	serviceID, nodeID, currentState string,
) ([]db.Task, error) {
	ctx := req.Context()

	var (
		rows []db.Task
		err  error
	)

	switch {
	case serviceID != "":
		// Every retained task, not one per slot: a replaced or failed attempt is what an operator
		// reads to find out what happened to the service.
		rows, err = hdl.queries.ListServiceTaskHistory(ctx, serviceID)
	case nodeID != "":
		rows, err = hdl.queries.ListTasksByNode(ctx, nodeID)
	case currentState != "":
		rows, err = hdl.queries.ListTasksByState(ctx, currentState)
	default:
		rows, err = hdl.queries.ListTasks(ctx)
	}

	if err != nil {
		return nil, fmt.Errorf("fetch tasks: %w", err)
	}

	return rows, nil
}

func taskToJSON(row *db.Task) taskJSON {
	rec := taskJSON{
		TaskID:       row.TaskID,
		ServiceID:    row.ServiceID.String,
		Image:        row.ImageRef,
		CurrentState: row.CurrentState,
		DesiredState: row.DesiredState,
	}

	if row.NodeID.Valid {
		rec.NodeID = &row.NodeID.String
	}

	if row.Slot.Valid {
		rec.Slot = &row.Slot.Int64
	}

	if row.ImageDigest.Valid {
		rec.ImageDigest = &row.ImageDigest.String
	}

	if row.Error.Valid {
		rec.Error = &row.Error.String
	}

	if row.ExitCode.Valid {
		rec.ExitCode = &row.ExitCode.Int64
	}

	if row.ContainerID.Valid {
		rec.ContainerID = &row.ContainerID.String
	}

	if row.CreatedAt.Valid {
		rec.CreatedAt = &row.CreatedAt.String
	}

	if row.StartedAt.Valid {
		rec.StartedAt = &row.StartedAt.String
	}

	if row.FinishedAt.Valid {
		rec.FinishedAt = &row.FinishedAt.String
	}

	return rec
}
