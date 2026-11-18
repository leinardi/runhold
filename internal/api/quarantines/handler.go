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
	"fmt"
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

// AuditPublisher is notified of an audit event this package has already persisted.
//
// It does not write the event: the row is appended inside the same transaction as the
// acknowledgement it records, so that a cleared block and the record of who cleared it are one
// atomic fact. This hook is only how the browser stream and the external sinks learn about it, and
// it is deliberately called after the commit -- announcing a record the database might still
// reject would be worse than announcing it a moment late.
//
// Declared here rather than imported from the dispatcher or the agents handler, which have the
// identical shape, because that is what a consumer-side interface is for: this package says what
// it needs of its caller, and does not acquire a dependency on an unrelated resource's handler to
// say it. *server.busAuditor satisfies all three.
type AuditPublisher interface {
	PublishAudit(evt *audit.Event)
}

// errAlreadyAcknowledged is the answer when the guarded delete matches nothing: another
// acknowledgement of the same target committed first.
var errAlreadyAcknowledged = errors.New("quarantine already acknowledged")

// Handler serves /api/quarantines.
type Handler struct {
	queries   *db.Queries
	publisher AuditPublisher
}

// New returns a Handler.
//
// It takes a publisher rather than an audit.Auditor because it no longer asks anyone to write its
// audit row: that row goes in with the delete, through the transaction's own query layer.
func New(queries *db.Queries, publisher AuditPublisher) *Handler {
	return &Handler{queries: queries, publisher: publisher}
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
	operation, detachErr := opctx.Detach(req.Context(), 0)
	if detachErr != nil {
		apierr.WriteDispatchError(resp, "start operation", detachErr)

		return
	}

	defer operation.Cancel()

	evt, err := hdl.commitAcknowledgement(operation, quarantine)

	switch {
	case errors.Is(err, errAlreadyAcknowledged):
		// Someone acknowledged it between the read and the delete. Nothing was done here, so
		// nothing is audited here either.
		apierr.WriteNotFound(resp)

		return

	case err != nil:
		apierr.WriteInternal(resp, "acknowledge quarantine", err)

		return
	}

	// After the commit, and only then: a handler built without a publisher clears the block, keeps
	// the record and simply announces nothing, as dispatcher.New's own publisher does.
	if hdl.publisher != nil {
		hdl.publisher.PublishAudit(evt)
	}

	resp.WriteHeader(http.StatusNoContent)
}

// commitAcknowledgement clears the block and records who cleared it, in one transaction, and
// returns the event so the caller can announce it once that transaction has committed.
//
// The audit row shares the transaction with the delete it records, which is what makes the two
// inseparable. An audit insert that fails rolls the delete back, so the target stays blocked and
// the request fails -- there is no state in which a quarantine is cleared with no record of who
// cleared it, and none in which a record claims a block was cleared that is still there. That is
// also why no failure event is written: a failure of this transaction is an acknowledgement that
// did not happen.
//
// It is a change of policy from the previous version, which logged an audit failure and answered
// 204 anyway. An acknowledgement is an operator asserting they went and looked; the assertion is
// the whole value of the action, and clearing the block while losing the assertion keeps the part
// that is cheap to redo and drops the part that is not.
func (hdl *Handler) commitAcknowledgement(
	operation *opctx.Op,
	quarantine *db.ActionQuarantine,
) (*audit.Event, error) {
	ackTx, qtx, err := hdl.queries.BeginTx(operation.Ctx)
	if err != nil {
		return nil, fmt.Errorf("begin acknowledge transaction: %w", err)
	}

	defer func() { _ = ackTx.Rollback() }() // no-op once Commit has succeeded

	cleared, err := qtx.DeleteActionQuarantine(
		operation.Ctx,
		quarantine.TargetType,
		quarantine.TargetID,
	)
	if err != nil {
		return nil, fmt.Errorf("clear quarantine: %w", err)
	}

	if !cleared {
		return nil, errAlreadyAcknowledged
	}

	evt := acknowledgementEvent(operation, quarantine)

	err = audit.New(qtx).Record(operation.Ctx, evt)
	if err != nil {
		return nil, fmt.Errorf("record acknowledgement: %w", err)
	}

	err = ackTx.Commit()
	if err != nil {
		return nil, fmt.Errorf("commit acknowledgement: %w", err)
	}

	return evt, nil
}

// acknowledgementEvent builds the audit event for one cleared quarantine.
func acknowledgementEvent(operation *opctx.Op, quarantine *db.ActionQuarantine) *audit.Event {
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

	return &audit.Event{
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
	}
}
