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

// Package removedispatch is the tail every dispatched removal shares: detach from the request, run
// what must happen before dispatch, map the result, forget the inventory row, respond.
//
// It is deliberately lower-level than internal/api/resourceremove. That package encodes the
// consumer-safety semantics of networks, volumes, configs and secrets -- an "is anything using
// this" gate, its routing errors, its verdict vocabulary -- and none of that is the right question
// to ask about a container or a service, whose removal is gated on Swarm management and a protect
// label instead. What the two families genuinely share is only the sequence below, so only the
// sequence is here: every decision about whether a removal may happen stays in the handler that
// knows the resource.
//
// The ordering is the contract, not an implementation detail:
//
//   - the operation context is taken first, so nothing after it can be canceled by the client. A
//     browser that goes away mid-request must not cancel a removal the agent is already performing,
//     nor drop the record of it;
//   - BeforeDispatch runs on that context and fails closed. It is where the protect-override audit
//     goes: an override nobody recorded is the one outcome a manual removal must never produce, so
//     an unrecordable one dispatches nothing;
//   - Forget runs only after the agent reported success. A row deleted before the removal was
//     confirmed would hide a resource that is still there.
package removedispatch

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/opctx"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// Request is one removal the handler has already decided may proceed.
type Request struct {
	// Dispatcher sends the action. Required.
	Dispatcher dispatcher.Runner
	// Options is the dispatch, built whole by the caller: the target, its prior state and the
	// audit outcome are resource-specific and this package has no opinion about them. Required.
	Options *dispatcher.Options
	// BeforeDispatch runs on the operation context before anything is sent, and an error aborts
	// the removal with nothing dispatched. Nil when there is nothing to do first.
	BeforeDispatch func(ctx context.Context) error
	// BeforeDispatchAction names what BeforeDispatch was doing, for the 500 its error produces --
	// "record protect override". Set it whenever BeforeDispatch is; an empty one falls back to
	// defaultBeforeDispatchAction rather than logging a request-fatal error with no name on it.
	BeforeDispatchAction string
	// Forget drops the inventory row for a resource the agent has removed, on the operation
	// context. Its error is logged, not returned: the removal happened either way, and reporting
	// a failure would invite a retry of something already done. Nil when there is no row.
	Forget func(ctx context.Context) error
	// AcceptedMessage is the message the 202 body carries. Required.
	AcceptedMessage string
}

// acceptedResponse is the ActionAccepted body every dispatched action returns.
type acceptedResponse struct {
	OperationID string `json:"operationId"`
	Status      string `json:"status"`
	Message     string `json:"message"`
}

// accepted is the status string in that body.
const accepted = "accepted"

// defaultBeforeDispatchAction names an unnamed pre-dispatch step. A caller that forgot to name its
// own still gets a log line that says which half of the removal failed.
const defaultBeforeDispatchAction = "prepare removal"

// Run performs the removal and writes the response.
//
//nolint:contextcheck // detaching from the request context is the point, not an oversight.
func Run(resp http.ResponseWriter, req *http.Request, removal *Request) {
	operation := opctx.Detach(req.Context(), 0)
	defer operation.Cancel()

	if removal.BeforeDispatch != nil {
		err := removal.BeforeDispatch(operation.Ctx)
		if err != nil {
			action := removal.BeforeDispatchAction
			if action == "" {
				action = defaultBeforeDispatchAction
			}

			apierr.WriteInternal(resp, action, err)

			return
		}
	}

	result, err := removal.Dispatcher.Run(operation.Ctx, removal.Options)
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
			// A real warning, not LogDegraded: this runs on the detached operation context, which
			// a client hanging up cannot cancel.
			logger.L().Warn("forget removed resource",
				slog.String("target_type", string(removal.Options.TargetType)),
				slog.String("target_id", removal.Options.TargetID),
				slog.String("err", forgetErr.Error()))
		}
	}

	apierr.WriteAccepted(resp, result.OperationID, acceptedResponse{
		OperationID: result.OperationID,
		Status:      accepted,
		Message:     removal.AcceptedMessage,
	})
}

// writeActionFailure reports an action the agent ran and refused, carrying the agent's own code and
// message so a client can tell "no such container" from "device or resource busy".
func writeActionFailure(resp http.ResponseWriter, result wire.ActionResultPayload) {
	code := "action_failed"
	msg := "action failed"

	if result.Error != nil {
		code = string(result.Error.Code)
		msg = result.Error.Message
	}

	apierr.WriteError(resp, http.StatusInternalServerError, code, msg)
}
