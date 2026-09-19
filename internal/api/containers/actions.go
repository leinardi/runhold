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

package containers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/opctx"
	"github.com/leinardi/runhold/internal/protectoverride"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	swarmServiceLabel  = "com.docker.swarm.service.id"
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
		Outcome: audit.Lifecycle(
			audit.LifecycleRestart, audit.TargetContainer, audit.PriorStateOf(cont.Status), ""),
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

	if isSwarmManaged(cont.Labels.String) && !protectoverride.Requested(req) {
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
		Outcome: audit.Lifecycle(
			audit.LifecycleStop, audit.TargetContainer, audit.PriorStateOf(cont.Status), ""),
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
		// Reads never take the lease: see Options.ReadOnly.
		ReadOnly: true,
	})
}

// Remove handles DELETE /api/containers/{id}.
//
// The removal and its inventory cleanup run on the operation context, which deliberately outlives
// the request that started them.
//
//nolint:contextcheck // detaching from the request context is the point, not an oversight.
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

	if isSwarmManaged(cont.Labels.String) && !protectoverride.Requested(req) {
		apierr.WriteError(resp, http.StatusConflict, "swarm_managed",
			fmt.Sprintf("container %q is Swarm-managed; use service.* action instead", cont.Name))

		return
	}

	overridden := false

	if isProtected(cont.Labels.String) {
		if !protectoverride.Requested(req) {
			apierr.WriteError(
				resp,
				http.StatusConflict,
				"protected",
				fmt.Sprintf(
					"container %q has label %s=true; pass X-Runhold-Override: true to proceed",
					cont.Name,
					labels.KeyPruneProtect,
				),
			)

			return
		}

		// Until v0.6 this override was silent: the label was dropped and nothing recorded that
		// anyone had dropped it, so the only trace of a protected container's removal was the
		// removal itself. labels.md has always required a prune.protect_override event.
		//
		// Recorded below rather than here: an override is only an override once the removal it
		// authorizes actually goes ahead, and it must be written on the operation context so a
		// disconnecting client cannot drop the record while the removal proceeds anyway.
		overridden = true
	}

	prevState := buildContainerPrevState(cont)

	// The removal and the inventory-row cleanup that follows it are the operation's work, not the
	// request's: a disconnect must not leave a removed container still listed.
	operation := opctx.Detach(req.Context(), 0)
	defer operation.Cancel()

	if overridden {
		// Fails closed: dropping a protect label with no record of who dropped it is the one
		// outcome this must never produce, so an unrecordable override refuses the removal.
		overrideErr := protectoverride.Record(operation.Ctx, hdl.auditor, protectoverride.Target{
			Type:   audit.TargetContainer,
			ID:     containerID,
			Name:   cont.Name,
			NodeID: cont.NodeID.String,
		})
		if overrideErr != nil {
			apierr.WriteInternal(resp, "record protect override", overrideErr)

			return
		}
	}

	result, err := hdl.dispatcher.Run(operation.Ctx, &dispatcher.Options{
		AgentID:    cont.AgentID.String,
		Action:     wire.ActionContainerRemove,
		TargetID:   containerID,
		TargetType: audit.TargetContainer,
		TargetName: cont.Name,
		NodeID:     cont.NodeID.String,
		PrevState:  prevState,
		// The state it was in is read here, before the removal: afterwards there is no row to ask,
		// and "removed a stopped container" is a materially different record from "removed a
		// running one".
		Outcome: audit.Lifecycle(
			audit.LifecycleRemove, audit.TargetContainer, audit.PriorStateOf(cont.Status), ""),
	})
	if err != nil {
		writeDispatchError(resp, err)

		return
	}

	if result.Status == wire.ActionStatusFailure {
		writeActionFailure(resp, result)

		return
	}

	delErr := hdl.queries.DeleteContainerByID(operation.Ctx, containerID)
	if delErr != nil {
		logger.L().Warn("delete container row",
			slog.String("container_id", containerID),
			slog.String("err", delErr.Error()),
		)
	}

	writeAccepted(resp, result.OperationID, msgRemoveAccepted)
}

// isProtected returns true if labels JSON contains "runhold.prune.protect": "true".
func isProtected(labelsJSON string) bool {
	return labels.IsProtected(labels.DecodeJSONStrict(labelsJSON))
}

// isSwarmManaged returns true if labels contain a Swarm service ID label.
func isSwarmManaged(labelsJSON string) bool {
	return labels.DecodeJSONStrict(labelsJSON)[swarmServiceLabel] != ""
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

// writeDispatchError delegates to the shared mapper so every dispatching handler reports the
// action-lifecycle outcomes identically -- timeout, target busy, target quarantined, and the
// performed-but-unrecorded case.
func writeDispatchError(resp http.ResponseWriter, err error) {
	apierr.WriteDispatchError(resp, err)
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
	apierr.WriteAccepted(resp, operationID, actionAcceptedResponse{
		OperationID: operationID,
		Status:      actionAccepted,
		Message:     message,
	})
}
