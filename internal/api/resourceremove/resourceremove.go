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

// Package resourceremove is the shared half of the network, volume, config and secret removal
// endpoints: the safety gate every one of them must pass, the routing-error mapping, and the
// dispatch-and-respond sequence.
//
// It exists for the same reason internal/api/consumerview does. Four hand-copied versions of a
// destructive preflight would eventually disagree about what `unknown` means or which status a
// blocked removal answers with, and the one that drifted would be the one that deleted something it
// should not have.
package resourceremove

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/api/consumerview"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/dispatchroute"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/opctx"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// Error codes for a refused removal. Stable snake_case, like every other code in the API.
const (
	// CodeInUse means the resource has live consumers.
	CodeInUse = "in_use"
	// CodeSafetyUnknown means Runhold could not establish that nothing is using the resource.
	CodeSafetyUnknown = "safety_unknown"
	// CodeRemovalUnsupported means Runhold does not support removing this kind of resource.
	CodeRemovalUnsupported = "removal_unsupported"
	// CodeNoAgent means no agent is recorded as owning the resource.
	CodeNoAgent = "no_agent"
	// CodeAgentOffline means the owning agent is not connected.
	CodeAgentOffline = "agent_offline"
	// CodeNoManager means no confirmed Swarm manager is available to run a cluster-wide removal.
	CodeNoManager = "no_manager"
)

// Dispatcher is the subset of *dispatcher.Dispatcher this package needs.
type Dispatcher interface {
	Run(ctx context.Context, opts *dispatcher.Options) (wire.ActionResultPayload, error)
}

// Request is one resource's removal, after the handler has resolved which object it means.
type Request struct {
	Dispatcher Dispatcher
	// AgentID is the agent that must execute the removal, already resolved by dispatchroute.
	AgentID string
	Action  wire.ActionType
	// TargetID identifies the object for the dispatch lease, the quarantine and the audit row: a
	// Docker ID for networks, configs and secrets, and a node-qualified name for volumes, whose
	// bare name is not unique across the cluster.
	TargetID string
	// WireTargetID is what the agent is asked to remove, when that differs from TargetID.
	WireTargetID string
	TargetType   audit.TargetType
	TargetName   string
	NodeID       string
	PrevState    string
	// RecordOverride, when set, records the prune.protect_override event for a removal whose
	// protect label an admin dropped. Called on the operation context immediately before the
	// dispatch and only once every gate has passed — a removal refused for being in use, for
	// unknown safety or for having nowhere to run overrode nothing, and must leave no record
	// claiming otherwise. A failure here refuses the removal: dropping the label unrecorded is the
	// one outcome this must never produce.
	RecordOverride func(ctx context.Context) error
	// Forget removes the resource's inventory row once the agent reports success, so a removed
	// resource stops being listed before the next collection cycle. Failure to forget is logged,
	// never surfaced: the resource really is gone, and the next snapshot prunes the row anyway.
	Forget func(ctx context.Context) error
}

// GateSafety re-validates a resource's removability server-side and writes the refusal when it
// fails, reporting whether the caller may proceed.
//
// The client's own check is advisory. It was computed from a page the operator may have been
// looking at for a while, and by a client Runhold does not control — so the decision that actually
// governs a destructive action is made here, against a projection read in this request.
//
// `unknown` blocks. It is not a weaker `safe`: it means the evidence needed to prove nothing is
// using the resource was stale, incomplete, or from an agent that is gone. Removing on that basis
// would be removing something Runhold cannot see the users of.
func GateSafety(resp http.ResponseWriter, fields consumerview.Fields) bool {
	if !fields.RemovalEligible {
		reason := "Runhold does not support removing this resource"
		if fields.RemovalBlockedReason != nil {
			reason = *fields.RemovalBlockedReason
		}

		apierr.WriteError(resp, http.StatusConflict, CodeRemovalUnsupported, reason)

		return false
	}

	switch consumers.Safety(fields.SafeToRemove) {
	case consumers.SafetySafe:
		return true

	case consumers.SafetyInUse:
		apierr.WriteError(resp, http.StatusConflict, CodeInUse,
			"the resource is still in use; remove or detach its consumers first")

		return false

	case consumers.SafetyUnknown:
		reason := "Runhold cannot currently establish whether anything is using this resource"
		if fields.UnknownReason != nil {
			reason = *fields.UnknownReason
		}

		apierr.WriteError(resp, http.StatusConflict, CodeSafetyUnknown, reason)

		return false

	default:
		// An unrecognized answer is not a permission to remove anything.
		apierr.WriteError(resp, http.StatusConflict, CodeSafetyUnknown,
			"the removal-safety answer for this resource is not one Runhold understands")

		return false
	}
}

// WriteRouteError maps a dispatchroute failure onto its HTTP response.
//
// All of them mean nothing was dispatched. They are 502s rather than 500s because the controller is
// working correctly and the missing piece is upstream — an agent that owns the object, or a manager
// that can act cluster-wide — except an unroutable scope, which is a property of the object itself
// and belongs with the other removal refusals.
func WriteRouteError(resp http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, dispatchroute.ErrOwnerUnknown):
		apierr.WriteError(resp, http.StatusBadGateway, CodeNoAgent, err.Error())

	case errors.Is(err, dispatchroute.ErrOwnerOffline):
		apierr.WriteError(resp, http.StatusBadGateway, CodeAgentOffline, err.Error())

	case errors.Is(err, dispatchroute.ErrNoConfirmedManager):
		apierr.WriteError(resp, http.StatusBadGateway, CodeNoManager, err.Error())

	case errors.Is(err, dispatchroute.ErrUnroutableScope):
		apierr.WriteError(resp, http.StatusConflict, CodeRemovalUnsupported, err.Error())

	default:
		apierr.WriteInternalError(resp, err)
	}
}

// Dispatch sends the removal and writes the response.
//
// The whole sequence — dispatch, audit, inventory cleanup — runs on an operation context, so a
// browser that goes away mid-request cannot cancel a removal the agent is already performing or
// lose the record of it.
//
//nolint:contextcheck // detaching from the request context is the point, not an oversight.
func Dispatch(resp http.ResponseWriter, req *http.Request, removal *Request) {
	operation := opctx.Detach(req.Context(), 0)
	defer operation.Cancel()

	if removal.RecordOverride != nil {
		err := removal.RecordOverride(operation.Ctx)
		if err != nil {
			apierr.WriteInternal(resp, "record protect override", err)

			return
		}
	}

	result, err := removal.Dispatcher.Run(operation.Ctx, &dispatcher.Options{
		AgentID:      removal.AgentID,
		Action:       removal.Action,
		TargetID:     removal.TargetID,
		WireTargetID: removal.WireTargetID,
		TargetType:   removal.TargetType,
		TargetName:   removal.TargetName,
		NodeID:       removal.NodeID,
		PrevState:    removal.PrevState,
	})
	if err != nil {
		apierr.WriteDispatchError(resp, err)

		return
	}

	if result.Status == wire.ActionStatusFailure {
		writeActionFailure(resp, result)

		return
	}

	if removal.Forget != nil {
		forgetErr := removal.Forget(operation.Ctx)
		if forgetErr != nil {
			logger.L().Warn("forget removed resource",
				slog.String("target_type", string(removal.TargetType)),
				slog.String("target_id", removal.TargetID),
				slog.String("err", forgetErr.Error()))
		}
	}

	writeAccepted(resp, result.OperationID)
}

// acceptedResponse is the ActionAccepted body, identical to the one the container and service
// actions return — a removal is accepted the same way every other dispatched action is.
type acceptedResponse struct {
	OperationID string `json:"operationId"`
	Status      string `json:"status"`
	Message     string `json:"message"`
}

func writeAccepted(resp http.ResponseWriter, operationID string) {
	resp.Header().Set("Content-Type", "application/json")
	resp.Header().Set("Location", "/api/audit/"+operationID)
	resp.WriteHeader(http.StatusAccepted)

	data, err := json.Marshal(acceptedResponse{
		OperationID: operationID,
		Status:      "accepted",
		Message:     "removal accepted",
	})
	if err != nil {
		return
	}

	_, _ = resp.Write(data)
}

// writeActionFailure reports an agent-side failure with the agent's own error code, so a resource
// the daemon refused to remove is distinguishable from one Runhold refused to try.
func writeActionFailure(resp http.ResponseWriter, result wire.ActionResultPayload) {
	code := string(wire.ErrorCodeInternal)
	message := "the agent could not remove the resource"

	if result.Error != nil {
		if result.Error.Code != "" {
			code = string(result.Error.Code)
		}

		if result.Error.Message != "" {
			message = result.Error.Message
		}
	}

	status := http.StatusConflict
	if code == string(wire.ErrorCodeInternal) {
		status = http.StatusBadGateway
	}

	apierr.WriteError(resp, status, code, message)
}
