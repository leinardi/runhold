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

// Package nodes implements the HTTP handler for GET /api/nodes.
package nodes

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const contentTypeJSON = "application/json"

// planner is the subset of *maintenance.Runner the handler needs for the node-scoped prune
// preview — kept narrow so tests can fake it without a real Runner.
type planner interface {
	PlanNodePrune(ctx context.Context, nodeID string) (maintenance.NodePrunePlan, error)
}

// Handler provides the HTTP handler for the /api/nodes route.
type Handler struct {
	queries    *db.Queries
	dispatcher *dispatcher.Dispatcher
	planner    planner
}

// New returns a Handler.
func New(queries *db.Queries, disp *dispatcher.Dispatcher, pln planner) *Handler {
	return &Handler{queries: queries, dispatcher: disp, planner: pln}
}

// Inspect handles GET /api/nodes/{id}/inspect by dispatching an inspect
// action to the owning agent and returning the raw Docker JSON.
func (hdl *Handler) Inspect(resp http.ResponseWriter, req *http.Request) {
	nodeID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetNodeByID(req.Context(), nodeID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternalError(resp, err)

		return
	}

	if !row.AgentID.Valid {
		apierr.WriteError(resp, http.StatusBadGateway, "no_agent", "node has no associated agent")

		return
	}

	result, runErr := hdl.dispatcher.Run(req.Context(), &dispatcher.Options{
		AgentID:    row.AgentID.String,
		Action:     wire.ActionInspectNode,
		TargetID:   nodeID,
		TargetType: audit.TargetNode,
		TargetName: row.Hostname,
		NodeID:     nodeID,
		// An inspect reads the node's spec and changes nothing, so it must not take the target's
		// dispatch lease or be refused while the target is quarantined -- inspecting is how an
		// operator decides whether to acknowledge that quarantine.
		ReadOnly: true,
	})
	if runErr != nil {
		apierr.WriteDispatchError(resp, runErr)

		return
	}

	if result.Status == wire.ActionStatusFailure {
		code := "action_failed"
		msg := "action failed"

		if result.Error != nil {
			code = string(result.Error.Code)
			msg = result.Error.Message
		}

		apierr.WriteError(resp, http.StatusInternalServerError, code, msg)

		return
	}

	if result.OutputRef == nil || len(result.OutputRef.Inline) == 0 {
		apierr.WriteError(
			resp,
			http.StatusBadGateway,
			"no_output",
			"agent returned empty inspect payload",
		)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)
	_, _ = resp.Write(result.OutputRef.Inline)
}

// PrunePlan handles POST /api/nodes/{id}/prune/plan — a single-node dry-run prune preview using
// the configured prune job's policy, sharing TargetResult with the prune job's own dry run
// (maintenance.md §10.6; ui/maintenance.md "Node detail's Prune preview"). It never mutates, so
// unlike the other node/container/service mutating routes it needs no audit-accepted envelope:
// the underlying node.prune dispatch is still audited automatically (dispatcher.Run).
func (hdl *Handler) PrunePlan(resp http.ResponseWriter, req *http.Request) {
	nodeID := chi.URLParam(req, "id")

	target, err := hdl.planner.PlanNodePrune(req.Context(), nodeID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternalError(resp, err)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(target)
	if encErr != nil {
		logger.L().Error("encode node prune plan", slog.String("err", encErr.Error()))
	}
}

type nodeJSON struct {
	NodeID        string           `json:"nodeId"`
	AgentID       *string          `json:"agentId"`
	Hostname      string           `json:"hostname"`
	Role          string           `json:"role"`
	Availability  string           `json:"availability"`
	Status        string           `json:"status"`
	ManagerStatus *string          `json:"managerStatus"`
	EngineVersion string           `json:"engineVersion"`
	OS            string           `json:"os"`
	Arch          string           `json:"arch"`
	Addr          *string          `json:"addr"`
	Labels        *json.RawMessage `json:"labels"`
	CPUCount      *int64           `json:"cpuCount"`
	MemBytes      *int64           `json:"memBytes"`
	LastSeenAt    *string          `json:"lastSeenAt"`
	AgentStatus   *string          `json:"agentStatus"`
}

// List handles GET /api/nodes.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	nodeRows, err := hdl.queries.ListNodes(req.Context())
	if err != nil {
		logger.L().Error("list nodes", slog.String("err", err.Error()))
		http.Error(resp, "internal error", http.StatusInternalServerError)

		return
	}

	agentStatusByID := hdl.loadAgentStatusMap(req.Context())

	result := make([]nodeJSON, 0, len(nodeRows))

	for idx := range nodeRows {
		row := &nodeRows[idx]
		rec := nodeJSON{
			NodeID:        row.NodeID,
			Hostname:      row.Hostname,
			Role:          row.Role,
			Availability:  row.Availability,
			Status:        row.Status,
			EngineVersion: row.EngineVersion,
			OS:            row.OS,
			Arch:          row.Arch,
		}

		if row.AgentID.Valid {
			rec.AgentID = &row.AgentID.String

			if agentStatus, ok := agentStatusByID[row.AgentID.String]; ok {
				rec.AgentStatus = &agentStatus
			}
		}

		if row.ManagerStatus.Valid {
			rec.ManagerStatus = &row.ManagerStatus.String
		}

		if row.Addr.Valid {
			rec.Addr = &row.Addr.String
		}

		if row.Labels.Valid {
			raw := json.RawMessage(row.Labels.String)
			rec.Labels = &raw
		}

		if row.CPUCount.Valid {
			rec.CPUCount = &row.CPUCount.Int64
		}

		if row.MemBytes.Valid {
			rec.MemBytes = &row.MemBytes.Int64
		}

		if row.LastSeenAt.Valid {
			rec.LastSeenAt = &row.LastSeenAt.String
		}

		result = append(result, rec)
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(result)
	if encErr != nil {
		logger.L().Error("encode nodes list", slog.String("err", encErr.Error()))
	}
}

// Get handles GET /api/nodes/{id}.
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	nodeID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetNodeByID(req.Context(), nodeID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(
				resp,
				`{"code":"not_found","message":"resource not found"}`,
				http.StatusNotFound,
			)

			return
		}

		logger.L().Error("get node", slog.String("err", err.Error()))
		http.Error(resp, "internal error", http.StatusInternalServerError)

		return
	}

	rec := nodeJSON{
		NodeID:        row.NodeID,
		Hostname:      row.Hostname,
		Role:          row.Role,
		Availability:  row.Availability,
		Status:        row.Status,
		EngineVersion: row.EngineVersion,
		OS:            row.OS,
		Arch:          row.Arch,
	}

	if row.AgentID.Valid {
		rec.AgentID = &row.AgentID.String

		agentStatusByID := hdl.loadAgentStatusMap(req.Context())
		if agentStatus, ok := agentStatusByID[row.AgentID.String]; ok {
			rec.AgentStatus = &agentStatus
		}
	}

	if row.ManagerStatus.Valid {
		rec.ManagerStatus = &row.ManagerStatus.String
	}

	if row.Addr.Valid {
		rec.Addr = &row.Addr.String
	}

	if row.Labels.Valid {
		raw := json.RawMessage(row.Labels.String)
		rec.Labels = &raw
	}

	if row.CPUCount.Valid {
		rec.CPUCount = &row.CPUCount.Int64
	}

	if row.MemBytes.Valid {
		rec.MemBytes = &row.MemBytes.Int64
	}

	if row.LastSeenAt.Valid {
		rec.LastSeenAt = &row.LastSeenAt.String
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(rec)
	if encErr != nil {
		logger.L().Error("encode node", slog.String("err", encErr.Error()))
	}
}

// loadAgentStatusMap returns a map of agentID → status for fast node enrichment.
func (hdl *Handler) loadAgentStatusMap(ctx context.Context) map[string]string {
	agents, err := hdl.queries.ListAgents(ctx)
	if err != nil {
		logger.L().Warn("list agents for node status", slog.String("err", err.Error()))

		return nil
	}

	statusMap := make(map[string]string, len(agents))

	for idx := range agents {
		statusMap[agents[idx].AgentID] = agents[idx].Status
	}

	return statusMap
}
