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

package containers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/driftlock/internal/api/apierr"
	"github.com/leinardi/driftlock/internal/audit"
	"github.com/leinardi/driftlock/internal/db"
	"github.com/leinardi/driftlock/internal/dispatcher"
	"github.com/leinardi/driftlock/internal/logger"
	"github.com/leinardi/driftlock/internal/transport/wire"
)

const (
	labelProtect       = "driftlock.prune.protect"
	swarmServiceLabel  = "com.docker.swarm.service.id"
	headerOverride     = "X-Driftlock-Override"
	queryOverride      = "override"
	overrideTrue       = "true"
	actionAccepted     = "accepted"
	msgRestartAccepted = "container restart accepted"
	msgStopAccepted    = "container stop accepted"
	msgRemoveAccepted  = "container remove accepted"
)

// actionAcceptedResponse is the 202 body for async actions.
type actionAcceptedResponse struct {
	OperationID string `json:"operationId"`
	Status      string `json:"status"`
	Message     string `json:"message"`
}

// Restart handles POST /api/containers/{id}/restart.
func (hdl *Handler) Restart(resp http.ResponseWriter, req *http.Request) {
	containerID := chi.URLParam(req, "id")

	cont, err := hdl.queries.GetContainerByID(req.Context(), containerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternalError(resp, err)

		return
	}

	if !cont.AgentID.Valid {
		apierr.WriteError(
			resp,
			http.StatusBadGateway,
			"no_agent",
			"container has no associated agent",
		)

		return
	}

	prevState := buildContainerPrevState(cont)

	result, err := hdl.dispatcher.Run(req.Context(), &dispatcher.Options{
		AgentID:    cont.AgentID.String,
		Action:     wire.ActionContainerRestart,
		TargetID:   containerID,
		TargetType: audit.TargetContainer,
		TargetName: cont.Name,
		NodeID:     cont.NodeID.String,
		PrevState:  prevState,
	})
	if err != nil {
		writeDispatchError(resp, err)

		return
	}

	if result.Status == wire.ActionStatusFailure {
		writeActionFailure(resp, result)

		return
	}

	writeAccepted(resp, result.OperationID, msgRestartAccepted)
}

// Stop handles POST /api/containers/{id}/stop.
func (hdl *Handler) Stop(resp http.ResponseWriter, req *http.Request) {
	containerID := chi.URLParam(req, "id")

	cont, err := hdl.queries.GetContainerByID(req.Context(), containerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternalError(resp, err)

		return
	}

	if !cont.AgentID.Valid {
		apierr.WriteError(
			resp,
			http.StatusBadGateway,
			"no_agent",
			"container has no associated agent",
		)

		return
	}

	if isSwarmManaged(cont.Labels.String) && !hasOverride(req) {
		apierr.WriteError(resp, http.StatusConflict, "swarm_managed",
			fmt.Sprintf("container %q is Swarm-managed; use service.* action instead", cont.Name))

		return
	}

	prevState := buildContainerPrevState(cont)

	result, err := hdl.dispatcher.Run(req.Context(), &dispatcher.Options{
		AgentID:    cont.AgentID.String,
		Action:     wire.ActionContainerStop,
		TargetID:   containerID,
		TargetType: audit.TargetContainer,
		TargetName: cont.Name,
		NodeID:     cont.NodeID.String,
		PrevState:  prevState,
	})
	if err != nil {
		writeDispatchError(resp, err)

		return
	}

	if result.Status == wire.ActionStatusFailure {
		writeActionFailure(resp, result)

		return
	}

	writeAccepted(resp, result.OperationID, msgStopAccepted)
}

// Inspect handles GET /api/containers/{id}/inspect by dispatching an
// inspect action to the owning agent and returning the raw Docker JSON.
func (hdl *Handler) Inspect(resp http.ResponseWriter, req *http.Request) {
	containerID := chi.URLParam(req, "id")

	cont, err := hdl.queries.GetContainerByID(req.Context(), containerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternalError(resp, err)

		return
	}

	if !cont.AgentID.Valid {
		apierr.WriteError(
			resp,
			http.StatusBadGateway,
			"no_agent",
			"container has no associated agent",
		)

		return
	}

	writeInspectResult(resp, hdl.dispatcher, req, &dispatcher.Options{
		AgentID:    cont.AgentID.String,
		Action:     wire.ActionInspectContainer,
		TargetID:   containerID,
		TargetType: audit.TargetContainer,
		TargetName: cont.Name,
		NodeID:     cont.NodeID.String,
	})
}

// Remove handles DELETE /api/containers/{id}.
func (hdl *Handler) Remove(resp http.ResponseWriter, req *http.Request) {
	containerID := chi.URLParam(req, "id")

	cont, err := hdl.queries.GetContainerByID(req.Context(), containerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternalError(resp, err)

		return
	}

	if !cont.AgentID.Valid {
		apierr.WriteError(
			resp,
			http.StatusBadGateway,
			"no_agent",
			"container has no associated agent",
		)

		return
	}

	if isSwarmManaged(cont.Labels.String) && !hasOverride(req) {
		apierr.WriteError(resp, http.StatusConflict, "swarm_managed",
			fmt.Sprintf("container %q is Swarm-managed; use service.* action instead", cont.Name))

		return
	}

	if isProtected(cont.Labels.String) && !hasOverride(req) {
		apierr.WriteError(
			resp,
			http.StatusConflict,
			"protected",
			fmt.Sprintf(
				"container %q has label %s=true; pass X-Driftlock-Override: true to proceed",
				cont.Name,
				labelProtect,
			),
		)

		return
	}

	prevState := buildContainerPrevState(cont)

	result, err := hdl.dispatcher.Run(req.Context(), &dispatcher.Options{
		AgentID:    cont.AgentID.String,
		Action:     wire.ActionContainerRemove,
		TargetID:   containerID,
		TargetType: audit.TargetContainer,
		TargetName: cont.Name,
		NodeID:     cont.NodeID.String,
		PrevState:  prevState,
	})
	if err != nil {
		writeDispatchError(resp, err)

		return
	}

	if result.Status == wire.ActionStatusFailure {
		writeActionFailure(resp, result)

		return
	}

	delErr := hdl.queries.DeleteContainerByID(req.Context(), containerID)
	if delErr != nil {
		logger.L().Warn("delete container row",
			slog.String("container_id", containerID),
			slog.String("err", delErr.Error()),
		)
	}

	writeAccepted(resp, result.OperationID, msgRemoveAccepted)
}

// isProtected returns true if labels JSON contains "driftlock.prune.protect": "true".
func isProtected(labelsJSON string) bool {
	if labelsJSON == "" {
		return false
	}

	var labels map[string]string

	err := json.Unmarshal([]byte(labelsJSON), &labels)
	if err != nil {
		return false
	}

	return labels[labelProtect] == overrideTrue
}

// isSwarmManaged returns true if labels contain a Swarm service ID label.
func isSwarmManaged(labelsJSON string) bool {
	if labelsJSON == "" {
		return false
	}

	var labels map[string]string

	err := json.Unmarshal([]byte(labelsJSON), &labels)
	if err != nil {
		return false
	}

	return labels[swarmServiceLabel] != ""
}

// hasOverride returns true if X-Driftlock-Override header or ?override=true is present.
func hasOverride(req *http.Request) bool {
	return req.Header.Get(headerOverride) == overrideTrue ||
		req.URL.Query().Get(queryOverride) == overrideTrue
}

// buildContainerPrevState captures container fields for audit (no volume data).
func buildContainerPrevState(cont *db.Container) string {
	type prevState struct {
		Name     string `json:"name"`
		ImageRef string `json:"imageRef"`
		Status   string `json:"status"`
	}

	data, err := json.Marshal(prevState{
		Name:     cont.Name,
		ImageRef: cont.ImageRef,
		Status:   cont.Status,
	})
	if err != nil {
		return ""
	}

	return string(data)
}

func writeDispatchError(resp http.ResponseWriter, err error) {
	if errors.Is(err, dispatcher.ErrAgentTimeout) {
		apierr.WriteError(
			resp,
			http.StatusGatewayTimeout,
			"timeout",
			"agent did not respond in time",
		)

		return
	}

	apierr.WriteInternalError(resp, err)
}

func writeInspectResult(
	resp http.ResponseWriter,
	disp *dispatcher.Dispatcher,
	req *http.Request,
	opts *dispatcher.Options,
) {
	result, err := disp.Run(req.Context(), opts)
	if err != nil {
		writeDispatchError(resp, err)

		return
	}

	if result.Status == wire.ActionStatusFailure {
		writeActionFailure(resp, result)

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

func writeActionFailure(resp http.ResponseWriter, result wire.ActionResultPayload) {
	code := "action_failed"
	msg := "action failed"

	if result.Error != nil {
		code = string(result.Error.Code)
		msg = result.Error.Message
	}

	apierr.WriteError(resp, http.StatusInternalServerError, code, msg)
}

func writeAccepted(resp http.ResponseWriter, operationID, message string) {
	resp.Header().Set("Content-Type", contentTypeJSON)
	resp.Header().Set("Location", "/api/audit/"+operationID)
	resp.WriteHeader(http.StatusAccepted)

	body := actionAcceptedResponse{
		OperationID: operationID,
		Status:      actionAccepted,
		Message:     message,
	}

	data, err := json.Marshal(body)
	if err != nil {
		return
	}

	_, _ = resp.Write(data)
}
