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
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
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

// Request is one resource's removal, after the handler has resolved which object it means.
type Request struct {
	Dispatcher dispatcher.Runner
	// AgentID is the agent that must execute the removal, already resolved by dispatcher.Router.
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

// WriteRouteError maps a dispatcher.Router failure onto its HTTP response.
//
// All of them mean nothing was dispatched. They are 502s rather than 500s because the controller is
// working correctly and the missing piece is upstream — an agent that owns the object, or a manager
// that can act cluster-wide — except an unroutable scope, which is a property of the object itself
// and belongs with the other removal refusals.
//
// action names the routing the caller was doing, for the log line the default branch writes: an
// unrecognized routing failure is the one outcome here that nobody has classified yet, so the log
// has to say which resource's route produced it.
func WriteRouteError(resp http.ResponseWriter, action string, err error) {
	switch {
	case errors.Is(err, dispatcher.ErrOwnerUnknown):
		apierr.WriteError(resp, http.StatusBadGateway, CodeNoAgent, err.Error())

	case errors.Is(err, dispatcher.ErrOwnerOffline):
		apierr.WriteError(resp, http.StatusBadGateway, CodeAgentOffline, err.Error())

	// One code for both: a removal waits for a confirmed manager and a read only for a leader
	// claimant, but either way the missing piece is a manager, and the client handles it the same.
	case errors.Is(err, dispatcher.ErrNoConfirmedManager), errors.Is(err, dispatcher.ErrNoManager):
		apierr.WriteError(resp, http.StatusBadGateway, CodeNoManager, err.Error())

	case errors.Is(err, dispatcher.ErrUnroutableScope):
		apierr.WriteError(resp, http.StatusConflict, CodeRemovalUnsupported, err.Error())

	default:
		apierr.WriteInternal(resp, action, err)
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
	operation, detachErr := opctx.Detach(req.Context(), 0)
	if detachErr != nil {
		apierr.WriteDispatchError(resp, "start operation", detachErr)

		return
	}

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
		// One outcome for four resource kinds: the kind is already the thing that distinguishes
		// them, and none of a network, volume, config or secret is in a runtime state to record.
		Outcome: audit.Lifecycle(audit.LifecycleRemove, removal.TargetType, "", ""),
	})
	if err != nil {
		apierr.WriteDispatchError(resp, "dispatch "+string(removal.Action), err)

		return
	}

	if result.Status == wire.ActionStatusFailure {
		writeActionFailure(resp, result)

		return
	}

	if removal.Forget != nil {
		forgetErr := removal.Forget(operation.Ctx)
		if forgetErr != nil {
			// A real warning, not LogDegraded: this runs on the detached operation context, which a
			// client hanging up cannot cancel.
			logger.L().Warn("forget removed resource",
				slog.String("target_type", string(removal.TargetType)),
				slog.String("target_id", removal.TargetID),
				slog.String("err", forgetErr.Error()))
		}
	}

	apierr.WriteActionAccepted(resp, result.OperationID, acceptedMessage)
}

// acceptedMessage is what a resource removal's 202 says. The body around it is the one every
// dispatched action answers with, so it comes from apierr rather than from a copy here.
const acceptedMessage = "removal accepted"

// NodeLookup is the one inventory question NodeIDForAgent asks.
type NodeLookup interface {
	GetNodeByAgentID(ctx context.Context, agentID string) (*db.Node, error)
}

// NodeIDForAgent resolves the node an agent is bound to, so the audit event can say which machine a
// node-scoped resource was removed from. Best-effort: an unresolvable node leaves the field empty
// rather than failing a removal that is otherwise fully authorized.
func NodeIDForAgent(ctx context.Context, nodes NodeLookup, agentID string) string {
	if agentID == "" {
		return ""
	}

	node, err := nodes.GetNodeByAgentID(ctx, agentID)
	if err != nil {
		return ""
	}

	return node.NodeID
}

// IdentityPrevState is the prior state of a Swarm object whose content Runhold must never record:
// its name and when it was created, and nothing else.
//
// Configs and secrets share this because there is nothing else about them that may be audited --
// the value is the resource, and an audit event is not a place to put one. That makes the shape a
// property of the resource rather than a coincidence, which is why it is shared and the network,
// volume, container and service prior states are not: those record driver, scope, mount point or
// image, genuinely different facts that happen to be marshaled the same way.
//
// An unmarshalable state yields the empty string, which is the audit's "nothing known": a prior
// state that cannot be built must not take the removal down with it.
func IdentityPrevState(name, createdAt string) string {
	state, err := json.Marshal(map[string]any{
		"name":      name,
		"createdAt": createdAt,
	})
	if err != nil {
		return ""
	}

	return string(state)
}

// writeActionFailure reports an agent-side failure with the agent's own error code, so a resource
// the daemon refused to remove is distinguishable from one Runhold refused to try.
//
// It stays here rather than becoming apierr.WriteActionFailure, which the container and service
// actions share: this one answers 409 for a refusal the daemon explained and 502 only for an
// unexplained one, because "this network still has endpoints" is the resource's state and not a
// controller fault. Same job, deliberately different answers -- merging them would have to pick
// one of the two mappings and silently change the other family's status codes.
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
