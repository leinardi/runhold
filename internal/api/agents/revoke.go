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

package agents

import (
	"context"
	"database/sql"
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
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/opctx"
)

// ActionAgentRevoke is the audited action name for withdrawing an agent's credential.
const ActionAgentRevoke = "agent.revoke"

// SessionFence runs a revocation behind the fence that serializes it against the agent's live
// session: nothing that agent says is acted on while the revocation commits, and nothing it says
// afterwards is acted on at all. Satisfied by *hub.Hub.
//
// The fence takes the mutation as a callback rather than performing it, so the ordering the
// revocation needs — fence, commit, tear the session down, release — lives in one place, and a
// commit that fails leaves the session exactly as it was.
type SessionFence interface {
	RevokeAgent(ctx context.Context, agentID string, commit func(context.Context) error) error
}

// AuditPublisher is notified of an audit event this package has already persisted.
//
// It does not write the event: the row is appended inside the same transaction as the revocation
// it records, so that a revoked credential and its audit trail are one atomic fact. This hook is
// only how the browser stream and the external sinks learn about it, and it is deliberately called
// after the commit — announcing a record that the database might still reject would be worse than
// announcing it a moment late. Shaped like dispatcher.AuditPublisher, which *server.busAuditor
// already satisfies.
type AuditPublisher interface {
	PublishAudit(evt *audit.Event)
}

// errAlreadyRevoked is the answer when the guarded update matches nothing: another revocation of
// the same agent committed first.
var errAlreadyRevoked = errors.New("agent already revoked")

// revokedStateJSON is the before-state recorded with a revocation: what the agent was when its
// credential was withdrawn. It goes in prev_state, the documented place for a JSON snapshot of the
// before-state — never error_details, which sinks export as the message of a failed action.
type revokedStateJSON struct {
	Hostname string `json:"hostname"`
	Status   string `json:"status"`
}

// Revoke handles POST /api/agents/{agentId}/revoke.
//
// Admin-only and audited. It is a controller-local mutation: nothing is dispatched to the agent,
// which may well be unreachable — and which, by the time this returns, is no longer trusted to be
// told anything. It changes no deployment intent either; the workloads on that host keep running
// exactly as declared, and the controller simply stops accepting what the host reports.
func (hdl *Handler) Revoke(resp http.ResponseWriter, req *http.Request) {
	agentID := chi.URLParam(req, "agentId")

	agentRec, err := hdl.queries.GetAgentByID(req.Context(), agentID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get agent", err)

		return
	}

	if agentRec.RevokedAt.Valid {
		writeAlreadyRevoked(resp)

		return
	}

	// Revocation is a mutation of controller state, so it runs on an operation-owned context: a
	// browser that disconnects mid-request must not withdraw a credential and then lose the record
	// of who withdrew it.
	operation, detachErr := opctx.Detach(req.Context(), 0)
	if detachErr != nil {
		apierr.WriteDispatchError(resp, "start operation", detachErr)

		return
	}

	defer operation.Cancel()

	//nolint:contextcheck // detaching from the request context is the point, not an oversight.
	err = hdl.fence.RevokeAgent(operation.Ctx, agentID, func(ctx context.Context) error {
		return hdl.commitRevocation(ctx, agentRec, operation.Actor, operation.Trigger)
	})

	switch {
	case errors.Is(err, errAlreadyRevoked):
		writeAlreadyRevoked(resp)
	case err != nil:
		apierr.WriteInternal(resp, "revoke agent", err)
	default:
		logger.L().Info("agent credential revoked",
			slog.String("agent_id", agentID),
			slog.String("hostname", agentRec.Hostname),
		)

		resp.WriteHeader(http.StatusNoContent)
	}
}

// commitRevocation writes the revocation and its audit row in one transaction and announces the
// event once that transaction has committed. Called inside the hub's per-agent fence.
//
// The audit row shares the transaction with the mutation it records, which is what makes the two
// inseparable: an audit insert that fails rolls the revocation back, so the token stays valid, the
// session is untouched and the request fails — there is no state in which a credential is withdrawn
// without a record of who withdrew it. That is also why no failure event is written here: a failure
// of this transaction is a revocation that did not happen, and the request says so with a 500.
func (hdl *Handler) commitRevocation(
	ctx context.Context,
	agentRec *db.Agent,
	actor string,
	trigger audit.Trigger,
) error {
	revokeTx, qtx, err := hdl.queries.BeginTx(ctx)
	if err != nil {
		return fmt.Errorf("begin revoke transaction: %w", err)
	}

	defer func() { _ = revokeTx.Rollback() }() // no-op once Commit has succeeded

	now := time.Now().UTC()

	revoked, err := qtx.RevokeAgent(ctx, agentRec.AgentID, now)
	if err != nil {
		return fmt.Errorf("revoke agent: %w", err)
	}

	if !revoked {
		return errAlreadyRevoked
	}

	evt := revocationEvent(agentRec, actor, trigger, now)

	err = audit.New(qtx).Record(ctx, evt)
	if err != nil {
		return fmt.Errorf("record revocation: %w", err)
	}

	err = revokeTx.Commit()
	if err != nil {
		return fmt.Errorf("commit revocation: %w", err)
	}

	// A handler built without a publisher records everything and simply announces nothing, as
	// dispatcher.New's own publisher does — this interface is shaped after it.
	if hdl.publisher != nil {
		hdl.publisher.PublishAudit(evt)
	}

	return nil
}

// revocationEvent builds the audit event for one revocation.
func revocationEvent(
	agentRec *db.Agent,
	actor string,
	trigger audit.Trigger,
	now time.Time,
) *audit.Event {
	prevState, marshalErr := json.Marshal(revokedStateJSON{
		Hostname: agentRec.Hostname,
		Status:   agentRec.Status,
	})
	if marshalErr != nil {
		// Losing the provenance must not lose the event: the revocation still happened.
		logger.L().Error("encode revoked agent state", slog.String("err", marshalErr.Error()))

		prevState = nil
	}

	return &audit.Event{
		OperationID: uuid.New().String(),
		Trigger:     trigger,
		Actor:       actor,
		TargetType:  audit.TargetAgent,
		TargetID:    agentRec.AgentID,
		TargetName:  displayName(agentRec),
		NodeID:      agentRec.NodeID.String,
		Action:      ActionAgentRevoke,
		PrevState:   string(prevState),
		Result:      audit.ResultSuccess,
		StartedAt:   now,
		EndedAt:     now,
	}
}

// writeAlreadyRevoked answers a revocation of a credential that is already withdrawn. A conflict
// rather than a success: the request asked to change something, and nothing changed — including,
// importantly, no second audit row claiming this caller did it.
func writeAlreadyRevoked(resp http.ResponseWriter) {
	apierr.WriteError(
		resp,
		http.StatusConflict,
		"agent_revoked",
		"this agent's credential has already been revoked",
	)
}
