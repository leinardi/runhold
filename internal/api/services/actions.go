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

package services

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
	headerOverride     = "X-Driftlock-Override"
	queryOverride      = "override"
	overrideTrue       = "true"
	actionAccepted     = "accepted"
	actionAcceptedMsgR = "service restart accepted"
	actionAcceptedMsgD = "service remove accepted"
)

// actionAcceptedResponse is the 202 body for async actions.
type actionAcceptedResponse struct {
	OperationID string `json:"operationId"`
	Status      string `json:"status"`
	Message     string `json:"message"`
}

// Inspect handles GET /api/services/{id}/inspect by dispatching an
// inspect action to the owning agent and returning the raw Docker JSON.
func (hdl *Handler) Inspect(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	svc, err := hdl.queries.GetServiceByID(req.Context(), serviceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternalError(resp, err)

		return
	}

	if !svc.AgentID.Valid {
		apierr.WriteError(
			resp,
			http.StatusBadGateway,
			"no_agent",
			"service has no associated agent",
		)

		return
	}

	result, runErr := hdl.dispatcher.Run(req.Context(), &dispatcher.Options{
		AgentID:    svc.AgentID.String,
		Action:     wire.ActionInspectService,
		TargetID:   serviceID,
		TargetType: audit.TargetService,
		TargetName: svc.Name,
	})
	if runErr != nil {
		writeDispatchError(resp, runErr)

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

// Restart handles POST /api/services/{id}/restart.
func (hdl *Handler) Restart(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	svc, err := hdl.queries.GetServiceByID(req.Context(), serviceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternalError(resp, err)

		return
	}

	if !svc.AgentID.Valid {
		apierr.WriteError(
			resp,
			http.StatusBadGateway,
			"no_agent",
			"service has no associated agent",
		)

		return
	}

	prevState := buildServicePrevState(svc)

	result, err := hdl.dispatcher.Run(req.Context(), &dispatcher.Options{
		AgentID:    svc.AgentID.String,
		Action:     wire.ActionServiceRestart,
		TargetID:   serviceID,
		TargetType: audit.TargetService,
		TargetName: svc.Name,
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

	writeAccepted(resp, result.OperationID, actionAcceptedMsgR)
}

// Remove handles DELETE /api/services/{id}.
func (hdl *Handler) Remove(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	svc, err := hdl.queries.GetServiceByID(req.Context(), serviceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternalError(resp, err)

		return
	}

	if !svc.AgentID.Valid {
		apierr.WriteError(
			resp,
			http.StatusBadGateway,
			"no_agent",
			"service has no associated agent",
		)

		return
	}

	if isProtected(svc.Labels.String) && !hasOverride(req) {
		apierr.WriteError(
			resp,
			http.StatusConflict,
			"protected",
			fmt.Sprintf(
				"service %q has label %s=true; pass X-Driftlock-Override: true to proceed",
				svc.Name,
				labelProtect,
			),
		)

		return
	}

	prevState := buildServicePrevState(svc)

	result, err := hdl.dispatcher.Run(req.Context(), &dispatcher.Options{
		AgentID:    svc.AgentID.String,
		Action:     wire.ActionServiceRemove,
		TargetID:   serviceID,
		TargetType: audit.TargetService,
		TargetName: svc.Name,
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

	delErr := hdl.queries.DeleteServiceByID(req.Context(), serviceID)
	if delErr != nil {
		logger.L().Warn("delete service row",
			slog.String("service_id", serviceID),
			slog.String("err", delErr.Error()),
		)
	}

	writeAccepted(resp, result.OperationID, actionAcceptedMsgD)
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

// hasOverride returns true if X-Driftlock-Override header or ?override=true is present.
func hasOverride(req *http.Request) bool {
	return req.Header.Get(headerOverride) == overrideTrue ||
		req.URL.Query().Get(queryOverride) == overrideTrue
}

// buildServicePrevState captures relevant service fields for audit (no spec_json — may reference secrets).
func buildServicePrevState(svc *db.Service) string {
	type prevState struct {
		Name            string `json:"name"`
		ImageRef        string `json:"imageRef"`
		Mode            string `json:"mode"`
		ReplicasDesired *int64 `json:"replicasDesired,omitempty"`
	}

	var replicas *int64

	if svc.ReplicasDesired.Valid {
		val := svc.ReplicasDesired.Int64
		replicas = &val
	}

	data, err := json.Marshal(prevState{
		Name:            svc.Name,
		ImageRef:        svc.ImageRef,
		Mode:            svc.Mode,
		ReplicasDesired: replicas,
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
