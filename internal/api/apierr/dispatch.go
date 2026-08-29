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
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/logger"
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
)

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
func WriteDispatchError(resp http.ResponseWriter, err error) {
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

	default:
		WriteInternalError(resp, err)
	}
}

// WriteIncompleteRecord writes the 207 Multi-Status body for a performed-but-unrecorded mutation.
//
// 207 rather than 200 or 500 because neither is true: the request did not wholly succeed, and it
// did not wholly fail. The operation ID is included so an operator can find the intent the sweep
// will settle, which is what will eventually produce the missing audit event.
func WriteIncompleteRecord(resp http.ResponseWriter, operationID string) {
	resp.Header().Set("Content-Type", "application/json")
	resp.WriteHeader(http.StatusMultiStatus)

	encErr := json.NewEncoder(resp).Encode(IncompleteRecordResponse{
		OperationID:       operationID,
		MutationPerformed: true,
		Code:              CodeAuditRecordIncomplete,
		Message: "the action was performed but its audit record could not be written; " +
			"do not retry — the pending intent will be settled automatically",
	})
	if encErr != nil {
		logger.L().Error("encode incomplete-record response",
			slog.String("err", encErr.Error()))
	}
}

// operationIDFromErr reads the operation ID off the dispatcher's typed error.
//
// Empty when the error is wrapped in something that dropped the type — the response is still
// correct about the important part (the mutation happened, do not retry), it just cannot name the
// operation.
func operationIDFromErr(err error) string {
	var incomplete *dispatcher.IncompleteRecordError
	if errors.As(err, &incomplete) {
		return incomplete.OperationID
	}

	return ""
}
