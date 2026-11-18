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

package apierr

import (
	"errors"
	"net/http"

	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// Error codes for the action-lifecycle outcomes. Stable snake_case, like every other code in this
// package.
const (
	// CodeTimeout is a decided non-answer from the agent within the action budget.
	CodeTimeout = "timeout"
	// CodeTargetBusy means another operation holds the target's dispatch lease.
	CodeTargetBusy = "target_busy"
	// CodeTargetQuarantined means the target's last outcome was never resolved and an operator has
	// not yet acknowledged it.
	CodeTargetQuarantined = "target_quarantined"
	// CodeAuditRecordIncomplete means the mutation was performed but its record did not land.
	CodeAuditRecordIncomplete = "audit_record_incomplete"
	// CodeAgentDisconnected means the agent's session ended after the action was sent and before
	// it answered.
	CodeAgentDisconnected = "agent_disconnected"
	// CodeShuttingDown means the controller has stopped admitting operations.
	CodeShuttingDown = "shutting_down"
)

// shuttingDownRetryAfter is the Retry-After, in seconds, on a refused admission: long enough for
// a restarting controller to come back, short enough that a client retrying it is not idle long.
const shuttingDownRetryAfter = "5"

// IncompleteRecordResponse is the 207 Multi-Status body for a mutation that happened but could not
// be fully recorded.
//
// MutationPerformed is the field that matters: it is what tells a client not to retry. A plain 500
// would invite exactly the retry that must not happen, because the action already took effect and
// repeating it would apply it twice.
type IncompleteRecordResponse struct {
	OperationID       string `json:"operationId"`
	MutationPerformed bool   `json:"mutationPerformed"`
	Code              string `json:"code"`
	Message           string `json:"message"`
}

// WriteDispatchError maps a dispatcher error onto its HTTP response.
//
// One mapper for every handler that dispatches, so the four outcomes cannot drift apart per
// resource — a caller that learns to handle `target_busy` on containers should not meet a bare 500
// for the same condition on networks.
//
// action names what the caller was dispatching, for the log line the default branch writes. Every
// other branch is a recognized outcome that speaks for itself; the default is the one that ends up
// in the log as a failure somebody has to place, so it must not say "internal error" and stop
// there.
func WriteDispatchError(resp http.ResponseWriter, action string, err error) {
	switch {
	case errors.Is(err, dispatcher.ErrAgentTimeout):
		WriteError(resp, http.StatusGatewayTimeout, CodeTimeout,
			"agent did not respond in time")

	case errors.Is(err, dispatcher.ErrTargetBusy):
		// 409, not 429: the caller is not being rate limited, it is being told that this specific
		// target already has work in flight. The message names the holding operation.
		WriteError(resp, http.StatusConflict, CodeTargetBusy, err.Error())

	case errors.Is(err, dispatcher.ErrTargetQuarantined):
		WriteError(resp, http.StatusConflict, CodeTargetQuarantined, err.Error())

	case errors.Is(err, dispatcher.ErrAuditIncomplete):
		WriteIncompleteRecord(resp, operationIDFromErr(err))

	case errors.Is(err, dispatcher.ErrAgentDisconnected):
		writeAgentDisconnected(resp, err)

	case errors.Is(err, dispatcher.ErrShuttingDown):
		WriteShuttingDown(resp)

	default:
		WriteInternal(resp, action, err)
	}
}

// writeAgentDisconnected answers 502 for an exchange whose agent went away before replying. 502
// rather than 504: the agent did not run out of time, it went away. A mutation names its operation,
// whose audit row is indeterminate, because the action may still have taken effect on the node.
func writeAgentDisconnected(resp http.ResponseWriter, err error) {
	message := dispatcher.ErrAgentDisconnected.Error()

	if disconnected, ok := errors.AsType[*dispatcher.DisconnectedError](err); ok {
		message += "; the action may have taken effect (operation " + disconnected.OperationID + ")"
	}

	WriteError(resp, http.StatusBadGateway, CodeAgentDisconnected, message)
}

// WriteShuttingDown answers 503 for an operation refused because the controller is shutting down.
// Nothing was started, so the request is safe to retry against the next controller.
func WriteShuttingDown(resp http.ResponseWriter) {
	resp.Header().Set("Retry-After", shuttingDownRetryAfter)
	WriteError(resp, http.StatusServiceUnavailable, CodeShuttingDown,
		"the controller is shutting down; retry shortly")
}

// CodeActionFailed is the fallback code for an action the agent refused without saying why.
const CodeActionFailed = "action_failed"

// ActionAcceptedResponse is the 202 body every dispatched action answers with.
//
// The operation ID is repeated in the body rather than left to the Location header because that is
// what clients read; Status is a constant so a client can branch on the shape without parsing
// prose, and Message is the only field that differs between actions.
type ActionAcceptedResponse struct {
	OperationID string `json:"operationId"`
	Status      string `json:"status"`
	Message     string `json:"message"`
}

// statusAccepted is the Status field of every ActionAcceptedResponse.
const statusAccepted = "accepted"

// WriteActionAccepted answers 202 for an action handed to an agent.
//
// One writer, because restart, stop, remove and digest refresh are accepted the same way whatever
// resource they act on. Two packages had their own copy of this body and its "accepted" constant,
// which is two chances for a client to meet a field it does not recognize on one resource and not
// another.
func WriteActionAccepted(resp http.ResponseWriter, operationID, message string) {
	WriteAccepted(resp, operationID, ActionAcceptedResponse{
		OperationID: operationID,
		Status:      statusAccepted,
		Message:     message,
	})
}

// WriteActionFailure reports an action the agent ran and refused, carrying the agent's own code and
// message so a client can tell "no such container" from "device or resource busy".
//
// 500 in general: the controller worked, the agent worked, and the operation did not. The one
// exception is a policy refusal the agent made before touching the engine -- a service update that
// would change what the service declares -- which is 409: nothing failed, the request conflicts
// with the state of the resource, and it will keep conflicting until the resource changes. A
// failure reported without any detail still gets a code and a sentence rather than an empty
// envelope, because a client that switches on the code must always find one.
func WriteActionFailure(resp http.ResponseWriter, result wire.ActionResultPayload) {
	code := CodeActionFailed
	message := "action failed"
	status := http.StatusInternalServerError

	if result.Error != nil {
		code = string(result.Error.Code)
		message = result.Error.Message

		if result.Error.Code == wire.ErrorCodeServiceUpdateUnsupported {
			status = http.StatusConflict
		}
	}

	WriteError(resp, status, code, message)
}

// WriteIncompleteRecord writes the 207 Multi-Status body for a performed-but-unrecorded mutation.
//
// 207 rather than 200 or 500 because neither is true: the request did not wholly succeed, and it
// did not wholly fail. The operation ID is included so an operator can find the intent the sweep
// will settle, which is what will eventually produce the missing audit event.
func WriteIncompleteRecord(resp http.ResponseWriter, operationID string) {
	WriteJSONStatus(
		resp,
		http.StatusMultiStatus,
		"encode incomplete-record response",
		IncompleteRecordResponse{
			OperationID:       operationID,
			MutationPerformed: true,
			Code:              CodeAuditRecordIncomplete,
			Message: "the action was performed but its audit record could not be written; " +
				"do not retry — the pending intent will be settled automatically",
		},
	)
}

// operationIDFromErr reads the operation ID off the dispatcher's typed error.
//
// Empty when the error is wrapped in something that dropped the type — the response is still
// correct about the important part (the mutation happened, do not retry), it just cannot name the
// operation.
func operationIDFromErr(err error) string {
	if incomplete, ok := errors.AsType[*dispatcher.IncompleteRecordError](err); ok {
		return incomplete.OperationID
	}

	return ""
}
