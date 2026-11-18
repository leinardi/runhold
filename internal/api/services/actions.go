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

package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/api/inspectdispatch"
	"github.com/leinardi/runhold/internal/api/removedispatch"
	"github.com/leinardi/runhold/internal/api/resourceremove"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/opctx"
	"github.com/leinardi/runhold/internal/protectoverride"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	actionAcceptedMsgR = "service restart accepted"
	actionAcceptedMsgD = "service remove accepted"
	actionAcceptedMsgF = "service image digest refresh accepted"
)

// Inspect handles GET /api/services/{id}/inspect by dispatching an inspect action to a manager and
// returning the raw Docker JSON.
//
// Service inspect is manager-only, so the row's agent_id is not the answer: it names the leader
// session whose snapshot last upserted the row, which after a leader change or an agent going
// offline is a node that can no longer serve it. The read goes to the leader claimant — the
// connected agent currently claiming Swarm leadership — without waiting for the claim to be
// confirmed, because the worst a stale claim does to a read is an error from that node. The row
// lookup stays so an unknown service is still a 404.
func (hdl *Handler) Inspect(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	svc, err := hdl.queries.GetServiceByID(req.Context(), serviceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "look up service to inspect", err)

		return
	}

	agentID, err := hdl.router.SwarmReader()
	if err != nil {
		resourceremove.WriteRouteError(resp, "route service inspect to a manager", err)

		return
	}

	inspectdispatch.Write(resp, hdl.dispatcher, req, &dispatcher.CallOptions{
		AgentID:  agentID,
		Action:   wire.ActionInspectService,
		TargetID: svc.ServiceID,
	})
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

		apierr.WriteInternal(resp, "look up service to restart", err)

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
		// Rolling is what a service restart is: Swarm replaces tasks under the service's own update
		// config. No task count — the honest one would have to come from the agent, and a number
		// this handler guessed would be worse than none.
		Outcome: audit.Lifecycle(
			audit.LifecycleRestart, audit.TargetService, "", audit.ModeRolling),
	})
	if err != nil {
		apierr.WriteDispatchError(resp, "dispatch "+string(wire.ActionServiceRestart), err)

		return
	}

	if result.Status == wire.ActionStatusFailure {
		apierr.WriteActionFailure(resp, result)

		return
	}

	apierr.WriteActionAccepted(resp, result.OperationID, actionAcceptedMsgR)
}

// Remove handles DELETE /api/services/{id}.
//
// The removal and its inventory cleanup run on the operation context, which deliberately outlives
// the request that started them; removedispatch owns that sequence.
func (hdl *Handler) Remove(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	svc, err := hdl.queries.GetServiceByID(req.Context(), serviceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "look up service to remove", err)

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

	overridden := false

	if labels.IsProtectedJSON(svc.Labels.String) {
		if !protectoverride.Requested(req) {
			apierr.WriteError(
				resp,
				http.StatusConflict,
				"protected",
				fmt.Sprintf(
					"service %q has label %s=true; pass X-Runhold-Override: true to proceed",
					svc.Name,
					labels.KeyPruneProtect,
				),
			)

			return
		}

		// Same gap as container removal, and the same fix: an override that leaves no
		// prune.protect_override event makes the label indistinguishable from one nobody honors.
		// Recorded below, on the operation context and only once the removal actually proceeds.
		overridden = true
	}

	removal := &removedispatch.Request{
		Dispatcher: hdl.dispatcher,
		Options: &dispatcher.Options{
			AgentID:    svc.AgentID.String,
			Action:     wire.ActionServiceRemove,
			TargetID:   serviceID,
			TargetType: audit.TargetService,
			TargetName: svc.Name,
			PrevState:  buildServicePrevState(svc),
			// No prior state: a service is not in one runtime state, its tasks are, and they are
			// not what this row is about.
			Outcome: audit.Lifecycle(audit.LifecycleRemove, audit.TargetService, "", ""),
		},
		Forget: func(ctx context.Context) error {
			return hdl.queries.DeleteServiceByID(ctx, serviceID)
		},
		AcceptedMessage: actionAcceptedMsgD,
	}

	if overridden {
		// Fails closed, like the container path: an unrecordable override refuses the removal,
		// before dispatch and on the operation context.
		removal.BeforeDispatch = func(ctx context.Context) error {
			return protectoverride.Record(ctx, hdl.auditor, protectoverride.Target{
				Type: audit.TargetService,
				ID:   serviceID,
				Name: svc.Name,
			})
		}
		removal.BeforeDispatchAction = "record protect override"
	}

	removedispatch.Run(resp, req, removal)
}

// RefreshDigest handles POST /api/services/{id}/refresh-digest.
// It resolves the current remote digest, validates the service is eligible for
// a same-reference digest refresh, then dispatches the action to the agent.
//
// Eligible states: update-available (always), semver-pinned/monitor (override uses
// CheckForce to resolve the registry digest even for policy-gated refs, then dispatches).
// Registry failure states (auth-failed, forbidden, registry-error, manifest-mismatch,
// no-credential) are never override-eligible — resolve the underlying registry issue first.
// Ineligible: current (nothing to apply), pinned (digest-only, no mutable tag).
//
// Eligibility classification and dispatch are delegated to maintenance.Refresher so this
// endpoint and the v0.4a scheduled digest-refresh job behave identically (roadmap §16.4a).
//
// Dispatch, the audit write and the image-update history row all run on the operation context,
// which deliberately outlives the request that started them.
//
//nolint:contextcheck // detaching from the request context is the point, not an oversight.
func (hdl *Handler) RefreshDigest(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	svc, err := hdl.queries.GetServiceByID(req.Context(), serviceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "look up service to refresh its digest", err)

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

	override := protectoverride.Requested(req)

	eval, err := hdl.refresher.Evaluate(req.Context(), svc, override)
	if err != nil {
		apierr.WriteInternal(resp, "evaluate digest refresh eligibility", err)

		return
	}

	if !writeIneligibleResponse(resp, &eval) {
		return
	}

	ident, _ := identity.FromContext(req.Context())

	actor := ident.Actor
	if actor == "" {
		actor = "unknown"
	}

	// From here on the work is the operation's, not the request's: a browser disconnect must not
	// cancel the dispatch, the audit write, or the image-update history row that records it. The
	// context is created here rather than inside the dispatcher because the history write in
	// Refresher.Apply happens after the dispatcher returns.
	operation, detachErr := opctx.Detach(req.Context(), 0)
	if detachErr != nil {
		apierr.WriteDispatchError(resp, "start operation", detachErr)

		return
	}

	defer operation.Cancel()

	if eval.Class == maintenance.ClassNoRemoteDigest {
		// Override bypasses policy gates (semver-pinned/monitor) but not registry failures.
		// A digest refresh requires a resolved remote digest — use the restart endpoint
		// for a restart-only operation when the registry is unreachable.
		_ = hdl.refresher.RecordSkip(operation.Ctx, svc, &eval, actor)

		apierr.WriteError(
			resp,
			http.StatusConflict,
			"no_remote_digest",
			"registry unreachable; cannot resolve remote digest — use restart for a restart-only operation",
		)

		return
	}

	applyResult, err := hdl.refresher.Apply(operation.Ctx, svc, &eval, actor)
	if err != nil {
		apierr.WriteDispatchError(resp, "dispatch "+string(maintenance.DigestRefreshAction), err)

		return
	}

	if applyResult.Result.Status == wire.ActionStatusFailure {
		apierr.WriteActionFailure(resp, applyResult.Result)

		return
	}

	apierr.WriteActionAccepted(resp, applyResult.Result.OperationID, actionAcceptedMsgF)
}

// writeIneligibleResponse writes the 409 response for every EligibilityClass that RefreshDigest
// must reject outright. Returns false when a response was written (caller should return
// immediately); returns true for ClassEligible and ClassNoRemoteDigest, which the caller handles
// itself.
func writeIneligibleResponse(resp http.ResponseWriter, eval *maintenance.Evaluation) bool {
	switch eval.Class {
	case maintenance.ClassEligible, maintenance.ClassNoRemoteDigest:
		// Handled by the caller.
		return true
	case maintenance.ClassDigestOnlyPinned:
		apierr.WriteError(
			resp,
			http.StatusConflict,
			"digest_only_pinned",
			"image is digest-pinned with no mutable tag; force refresh has no target",
		)

		return false
	case maintenance.ClassPinned:
		// A semver pin is a policy gate an override lifts, so it answers the way monitor-only
		// does. A digest pin has no tag for a refresh to follow at all.
		if eval.Check.UpdateState == checkmodel.StateSemverPinned {
			writePolicyBlocked(resp, eval)
		} else {
			writeNotEligible(resp, eval)
		}

		return false
	case maintenance.ClassPolicyBlocked:
		writePolicyBlocked(resp, eval)

		return false
	case maintenance.ClassRegistryFailure:
		apierr.WriteError(
			resp,
			http.StatusConflict,
			"not_override_eligible",
			fmt.Sprintf(
				"service update state is %q (%s); resolve the registry issue first",
				eval.Check.UpdateState,
				eval.Check.Reason,
			),
		)

		return false
	case maintenance.ClassNotEligible:
		writeNotEligible(resp, eval)

		return false
	default:
		// Refusing is the safe answer for a class this switch was never taught: the caller
		// dispatches on true.
		writeNotEligible(resp, eval)

		return false
	}
}

func writePolicyBlocked(resp http.ResponseWriter, eval *maintenance.Evaluation) {
	apierr.WriteError(
		resp,
		http.StatusConflict,
		"policy_blocked",
		fmt.Sprintf(
			"service update state is %q; pass X-Runhold-Override: true to force refresh",
			eval.Check.UpdateState,
		),
	)
}

func writeNotEligible(resp http.ResponseWriter, eval *maintenance.Evaluation) {
	apierr.WriteError(
		resp,
		http.StatusConflict,
		"not_eligible",
		fmt.Sprintf(
			"service update state is %q; digest refresh not applicable",
			eval.Check.UpdateState,
		),
	)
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
