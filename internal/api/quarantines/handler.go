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

// Package quarantines implements the action-quarantine API: listing targets blocked after an
// unresolved outcome, and the admin acknowledgement that clears one.
//
// A quarantine says "the last mutation against this target may still be running". Only a person can
// end that state, because only a person can go and look. Nothing automatic clears it — in
// particular not an inventory cycle, since inventory reporting a plausible-looking state is not
// evidence that the in-flight mutation finished.
package quarantines

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/opctx"
)

// ActionQuarantineAcknowledge is the audited action name for clearing a quarantine.
const ActionQuarantineAcknowledge = "quarantine.acknowledge"

type quarantineJSON struct {
	TargetType  string `json:"targetType"`
	TargetID    string `json:"targetId"`
	OperationID string `json:"operationId"`
	Reason      string `json:"reason"`
	CreatedAt   string `json:"createdAt"`
}

// acknowledgedJSON is the prev_state snapshot of the block an acknowledgement cleared, so the
// audit trail links the acknowledgement to the operation it is acknowledging.
type acknowledgedJSON struct {
	OperationID string `json:"operationId"`
	Reason      string `json:"reason"`
	CreatedAt   string `json:"createdAt"`
}

type quarantineListResponse struct {
	Items []quarantineJSON `json:"items"`
	Total int              `json:"total"`
}

// Handler serves /api/quarantines.
type Handler struct {
	queries *db.Queries
	auditor audit.Auditor
}

// New returns a Handler.
func New(queries *db.Queries, auditor audit.Auditor) *Handler {
	return &Handler{queries: queries, auditor: auditor}
}

// List handles GET /api/quarantines.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	rows, err := hdl.queries.ListActionQuarantines(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "list quarantines", err)

		return
	}

	items := make([]quarantineJSON, 0, len(rows))
	for idx := range rows {
		items = append(items, quarantineJSON{
			TargetType:  rows[idx].TargetType,
			TargetID:    rows[idx].TargetID,
			OperationID: rows[idx].OperationID,
			Reason:      rows[idx].Reason,
			CreatedAt:   rows[idx].CreatedAt.Format(time.RFC3339),
		})
	}

	apierr.WriteJSON(resp, "encode quarantines", quarantineListResponse{
		Items: items,
		Total: len(items),
	})
}

// Acknowledge handles POST /api/quarantines/{targetType}/{targetId}/acknowledge.
//
// Admin-only, and audited under its own action name naming the operation being acknowledged: an
// operator is asserting that they have checked what the unresolved mutation actually did, which is
// itself a decision worth a record.
func (hdl *Handler) Acknowledge(resp http.ResponseWriter, req *http.Request) {
	targetType := chi.URLParam(req, "targetType")
	targetID := chi.URLParam(req, "targetId")

	quarantine, err := hdl.queries.GetActionQuarantine(req.Context(), targetType, targetID)
	if err != nil {
		if errors.Is(err, db.ErrNoQuarantine) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get quarantine", err)

		return
	}

	// The acknowledgement is itself a mutation of controller state, so it runs on an
	// operation-owned context: a browser disconnect must not clear the block and then lose the
	// record of who cleared it.
	operation := opctx.Detach(req.Context(), 0)
	defer operation.Cancel()

	cleared, err := hdl.queries.DeleteActionQuarantine(operation.Ctx, targetType, targetID)
	if err != nil {
		apierr.WriteInternal(resp, "clear quarantine", err)

		return
	}

	if !cleared {
		// Someone acknowledged it between the read and the delete. Nothing was done here, so
		// nothing is audited here either.
		apierr.WriteNotFound(resp)

		return
	}

	hdl.recordAcknowledgement(operation, quarantine)

	resp.WriteHeader(http.StatusNoContent)
}

// recordAcknowledgement appends the audit event for a cleared quarantine.
//
// Failure is logged through the auditor's own error path and does not fail the request: the block
// really is cleared, and reporting an error the caller might act on by retrying would be worse than
// an incomplete record of an operator-initiated, idempotent action.
func (hdl *Handler) recordAcknowledgement(operation *opctx.Op, quarantine *db.ActionQuarantine) {
	ident, _ := identity.FromContext(operation.Ctx)
	now := time.Now().UTC()

	// The block being cleared goes in prev_state, the documented place for a JSON snapshot of the
	// before-state. Not error_details: that column is defined as the error message for a failed
	// action and external sinks export it verbatim, so a consumer alerting on non-empty
	// error_details would be paged by a successful acknowledgement.
	prevState, marshalErr := json.Marshal(acknowledgedJSON{
		OperationID: quarantine.OperationID,
		Reason:      quarantine.Reason,
		CreatedAt:   quarantine.CreatedAt.Format(time.RFC3339),
	})
	if marshalErr != nil {
		// Losing the provenance must not lose the event: the acknowledgement still happened.
		logger.L().Error("encode acknowledged quarantine",
			slog.String("err", marshalErr.Error()))

		prevState = nil
	}

	_ = hdl.auditor.Record(operation.Ctx, &audit.Event{
		OperationID: uuid.New().String(),
		Trigger:     operation.Trigger,
		Actor:       ident.Actor,
		TargetType:  audit.TargetType(quarantine.TargetType),
		TargetID:    quarantine.TargetID,
		Action:      ActionQuarantineAcknowledge,
		Result:      audit.ResultSuccess,
		PrevState:   string(prevState),
		// Cleared, not blocked: this row is the operator lifting the block, and the block's own
		// provenance is in prev_state above.
		Outcome: &audit.Outcome{
			Kind: audit.KindReason,
			Reason: &audit.ReasonOutcome{
				Phase:  audit.PhaseCleared,
				Reason: audit.ReasonQuarantined,
			},
		},
		StartedAt: now,
		EndedAt:   now,
	})
}
