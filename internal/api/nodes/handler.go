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
	"io"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/protectoverride"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const contentTypeJSON = "application/json"

// percentScale turns a used/total ratio into the percentage the console renders and the
// telemetry.disk thresholds are expressed in.
const percentScale = 100

// planner is the subset of *maintenance.Runner the handler needs for the node-scoped prune
// preview and its execution — kept narrow so tests can fake it without a real Runner.
type planner interface {
	PlanNodePrune(ctx context.Context, nodeID string) (maintenance.NodePrunePlan, error)
	RunNodePrune(
		ctx context.Context,
		nodeID string,
		opts maintenance.RunOptions,
	) (maintenance.RunReport, error)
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

// nodePruneRequestJSON is the body of a node prune. Only the protect override is a choice the
// request makes; everything else — which categories, whether volumes are included — is the prune
// job's configured policy, and a per-request policy would be a second place to define what a prune
// means (maintenance.md §10.6).
type nodePruneRequestJSON struct {
	Override bool `json:"override"`
}

// nodePruneAcceptedJSON is the run this request started, the same shape a job run is accepted with,
// so a client polls one endpoint for the outcome of either.
type nodePruneAcceptedJSON struct {
	RunID  string `json:"runId"`
	Status string `json:"status"`
}

// Prune handles POST /api/nodes/{id}/prune — a prune of one node now, on an operator's request.
//
// It is the prune job's own policy applied to a single target, recorded in the same run history
// under job_name `prune` with trigger `manual`, so prune history reads as one story regardless of
// what triggered a given run. Admin-only (server.go's adminRouter) and audited twice over: the run
// itself through recordRunAudit, and the node.prune dispatch through dispatcher.Run.
//
// 202 with the run id rather than the outcome: a prune reclaims space on a live daemon and can take
// as long as it takes, and the run report is where the answer lands.
func (hdl *Handler) Prune(resp http.ResponseWriter, req *http.Request) {
	nodeID := chi.URLParam(req, "id")

	var body nodePruneRequestJSON

	// An empty body is a prune with no override, which is the ordinary request; anything else that
	// fails to decode is malformed. Chunked requests report ContentLength == -1, so the body itself
	// is what is gated on rather than the header.
	decErr := json.NewDecoder(req.Body).Decode(&body)
	if decErr != nil && !errors.Is(decErr, io.EOF) {
		apierr.WriteError(resp, http.StatusBadRequest, "invalid_body", "invalid request body")

		return
	}

	ident, _ := identity.FromContext(req.Context())

	actor := ident.Actor
	if actor == "" {
		actor = "unknown"
	}

	// Either spelling of the override is honored, the same as the prune job's own manual run: the
	// body for a client that has one, the header/query for a command that does not.
	override := body.Override || protectoverride.Requested(req)

	report, err := hdl.planner.RunNodePrune(req.Context(), nodeID, maintenance.RunOptions{
		Trigger:  audit.TriggerManual,
		Actor:    actor,
		Persist:  true,
		Override: override,
	})
	if err != nil {
		writeNodePruneError(resp, err)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)
	resp.WriteHeader(http.StatusAccepted)

	encErr := json.NewEncoder(resp).Encode(nodePruneAcceptedJSON{
		RunID:  report.RunID,
		Status: report.Status,
	})
	if encErr != nil {
		logger.L().Error("encode node prune acceptance", slog.String("err", encErr.Error()))
	}
}

func writeNodePruneError(resp http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		apierr.WriteNotFound(resp)
	case errors.Is(err, maintenance.ErrUnknownJob):
		// No prune job is configured, so there is no policy to apply. A 404 on the node would be a
		// lie about the node; this says the action has nothing to run.
		apierr.WriteError(
			resp,
			http.StatusConflict,
			"no_prune_job",
			"no prune job is configured, so there is no prune policy to apply",
		)
	case errors.Is(err, maintenance.ErrAgentOffline):
		apierr.WriteError(
			resp,
			http.StatusConflict,
			"agent_offline",
			"the node's agent is offline, so a prune cannot be dispatched to it",
		)
	case errors.Is(err, maintenance.ErrJobLocked):
		apierr.WriteError(
			resp,
			http.StatusConflict,
			"job_locked",
			"a conflicting maintenance job is already running",
		)
	default:
		apierr.WriteInternal(resp, "run node prune", err)
	}
}

// nodeTelemetryJSON is the host reading the node's own agent took (migration 038).
//
// It hangs off the node rather than being a resource of its own because that is where an operator
// asks the question, but it comes from the agent: a Swarm manager listing the cluster can say a node
// exists and what Docker thinks of it, and cannot see that node's filesystem.
//
// Every byte figure is nullable, and they are nullable independently because they have separate
// sources. The disk figures come from the filesystem under Docker's data root and are absent
// together; ReclaimableBytes comes from the daemon's own accounting and does not depend on them. An
// agent container without the data root mounted in — the common case — therefore reports what a
// prune would free while reporting no disk figures at all. Absent rather than zero, which would
// render as a disk either entirely full or entirely empty.
type nodeTelemetryJSON struct {
	DiskUsedPercent *float64 `json:"diskUsedPercent"`
	DiskTotalBytes  *int64   `json:"diskTotalBytes"`
	// ReclaimableBytes is what `docker system df` would call reclaimable on this host — a
	// maintenance opportunity, never evidence of disk pressure.
	ReclaimableBytes *int64 `json:"reclaimableBytes"`
	CollectedAt      string `json:"collectedAt"`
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
	// Telemetry is absent when this node's agent has never reported a reading, which is a
	// different fact from a reading that could not be taken — see nodeTelemetryJSON.
	Telemetry *nodeTelemetryJSON `json:"telemetry,omitempty"`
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
	telemetryByAgent := hdl.loadTelemetryMap(req.Context())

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

			rec.Telemetry = telemetryByAgent[row.AgentID.String]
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

		rec.Telemetry = hdl.loadTelemetry(req.Context(), row.AgentID.String)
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

// loadTelemetryMap returns a map of agentID → host reading for fast node enrichment.
//
// A failure to read telemetry is logged and returns nothing rather than failing the request: the
// node list is what tells an operator their cluster exists, and losing it because a disk reading
// could not be loaded would be a far worse answer than a list without disk figures.
func (hdl *Handler) loadTelemetryMap(ctx context.Context) map[string]*nodeTelemetryJSON {
	rows, err := hdl.queries.ListAgentTelemetry(ctx)
	if err != nil {
		logger.L().Warn("list agent telemetry for nodes", slog.String("err", err.Error()))

		return nil
	}

	byAgent := make(map[string]*nodeTelemetryJSON, len(rows))
	for idx := range rows {
		byAgent[rows[idx].AgentID] = telemetryToJSON(&rows[idx])
	}

	return byAgent
}

// loadTelemetry returns one agent's reading, or nil when it has never reported one. Same
// best-effort contract as loadTelemetryMap, for the same reason.
func (hdl *Handler) loadTelemetry(ctx context.Context, agentID string) *nodeTelemetryJSON {
	row, err := hdl.queries.GetAgentTelemetry(ctx, agentID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			logger.L().Warn("get agent telemetry for node", slog.String("err", err.Error()))
		}

		return nil
	}

	return telemetryToJSON(&row)
}

// telemetryToJSON maps one stored reading onto the wire shape.
//
// Only a reading the agent could actually take carries bytes, and the percentage is only meaningful
// against a positive total — a zero total is a division, not a full disk. Everything else stays
// null: null says nobody measured, zero says somebody measured nothing, and the two must not be
// collapsed.
func telemetryToJSON(row *db.AgentTelemetry) *nodeTelemetryJSON {
	rec := &nodeTelemetryJSON{CollectedAt: row.CollectedAt}

	if row.DiskAvailable && row.DiskTotalBytes.Valid && row.DiskTotalBytes.Int64 > 0 {
		total := row.DiskTotalBytes.Int64
		rec.DiskTotalBytes = &total

		if row.DiskUsedBytes.Valid {
			percent := float64(row.DiskUsedBytes.Int64) / float64(total) * percentScale
			rec.DiskUsedPercent = &percent
		}
	}

	if row.ReclaimableBytes.Valid {
		reclaimable := row.ReclaimableBytes.Int64
		rec.ReclaimableBytes = &reclaimable
	}

	return rec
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
