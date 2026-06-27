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
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	headerOverride     = "X-Runhold-Override"
	queryOverride      = "override"
	overrideTrue       = "true"
	actionAccepted     = "accepted"
	actionAcceptedMsgR = "service restart accepted"
	actionAcceptedMsgD = "service remove accepted"
	actionAcceptedMsgF = "service image digest refresh accepted"

	paramDigest = "digest"

	outcomeApplied = "applied"
	outcomeFailed  = "failed"
	outcomeSkipped = "skipped"
)

// actionAcceptedResponse is the 202 body for async actions.
type actionAcceptedResponse struct {
	OperationID string `json:"operationId"`
	Status      string `json:"status"`
	Message     string `json:"message"`
}

// Inspect handles GET /api/services/{id}/inspect by dispatching an
// inspect action to the owning agent and returning the raw Docker JSON.
func (hdl *Handler) Inspect(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	svc, err := hdl.queries.GetServiceByID(req.Context(), serviceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternalError(resp, err)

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

	result, runErr := hdl.dispatcher.Run(req.Context(), &dispatcher.Options{
		AgentID:    svc.AgentID.String,
		Action:     wire.ActionInspectService,
		TargetID:   serviceID,
		TargetType: audit.TargetService,
		TargetName: svc.Name,
	})
	if runErr != nil {
		writeDispatchError(resp, runErr)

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

// Restart handles POST /api/services/{id}/restart.
func (hdl *Handler) Restart(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	svc, err := hdl.queries.GetServiceByID(req.Context(), serviceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternalError(resp, err)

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
	})
	if err != nil {
		writeDispatchError(resp, err)

		return
	}

	if result.Status == wire.ActionStatusFailure {
		writeActionFailure(resp, result)

		return
	}

	writeAccepted(resp, result.OperationID, actionAcceptedMsgR)
}

// Remove handles DELETE /api/services/{id}.
func (hdl *Handler) Remove(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	svc, err := hdl.queries.GetServiceByID(req.Context(), serviceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternalError(resp, err)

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

	if isProtected(svc.Labels.String) && !hasOverride(req) {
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

	prevState := buildServicePrevState(svc)

	result, err := hdl.dispatcher.Run(req.Context(), &dispatcher.Options{
		AgentID:    svc.AgentID.String,
		Action:     wire.ActionServiceRemove,
		TargetID:   serviceID,
		TargetType: audit.TargetService,
		TargetName: svc.Name,
		PrevState:  prevState,
	})
	if err != nil {
		writeDispatchError(resp, err)

		return
	}

	if result.Status == wire.ActionStatusFailure {
		writeActionFailure(resp, result)

		return
	}

	delErr := hdl.queries.DeleteServiceByID(req.Context(), serviceID)
	if delErr != nil {
		logger.L().Warn("delete service row",
			slog.String("service_id", serviceID),
			slog.String("err", delErr.Error()),
		)
	}

	writeAccepted(resp, result.OperationID, actionAcceptedMsgD)
}

// RefreshDigest handles POST /api/services/{id}/refresh-digest.
// It resolves the current remote digest, validates the service is eligible for
// a same-reference digest refresh, then dispatches the action to the agent.
//
// Eligible states: update-available (always), semver-pinned/monitor (override uses
// CheckForce to resolve the registry digest even for policy-gated refs, then dispatches).
// Registry failure states (auth-failed, forbidden, registry-error, manifest-mismatch) are
// never override-eligible — resolve the underlying registry issue first.
// Ineligible: current (nothing to apply), pinned (digest-only, no mutable tag).
//
//nolint:gocyclo,cyclop,funlen,maintidx // inherent: eligibility check + override + history + dispatch + event
func (hdl *Handler) RefreshDigest(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	svc, err := hdl.queries.GetServiceByID(req.Context(), serviceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternalError(resp, err)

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

	override := hasOverride(req)

	var (
		checkResult imagecheck.Result
		checkErr    error
	)

	if override {
		checkResult, checkErr = hdl.checker.CheckForce(req.Context(), svc)
	} else {
		checkResult, checkErr = hdl.checker.Check(req.Context(), svc)
	}

	if checkErr != nil {
		apierr.WriteInternalError(resp, checkErr)

		return
	}

	// digest_only_pinned is set by CheckForce when the ref has no mutable tag — check
	// before the update-state switch so StatePinned does not fall to the default branch.
	if checkResult.FailureClass == imagecheck.FailureClassDigestOnlyPinned {
		apierr.WriteError(
			resp,
			http.StatusConflict,
			"digest_only_pinned",
			"image is digest-pinned with no mutable tag; force refresh has no target",
		)

		return
	}

	switch checkResult.UpdateState {
	case imagecheck.StateUpdateAvailable:
		// always allowed
	case imagecheck.StateSemverPinned, imagecheck.StateMonitor:
		if !override {
			apierr.WriteError(
				resp,
				http.StatusConflict,
				"policy_blocked",
				fmt.Sprintf(
					"service update state is %q; pass X-Runhold-Override: true to force refresh",
					checkResult.UpdateState,
				),
			)

			return
		}
	case imagecheck.StateAuthFailed, imagecheck.StateForbidden,
		imagecheck.StateRegistryError, imagecheck.StateManifestMismatch:
		apierr.WriteError(
			resp,
			http.StatusConflict,
			"not_override_eligible",
			fmt.Sprintf(
				"service update state is %q; resolve the registry issue first",
				checkResult.UpdateState,
			),
		)

		return
	default:
		apierr.WriteError(
			resp,
			http.StatusConflict,
			"not_eligible",
			fmt.Sprintf(
				"service update state is %q; digest refresh not applicable",
				checkResult.UpdateState,
			),
		)

		return
	}

	ident, _ := identity.FromContext(req.Context())

	actor := ident.Actor
	if actor == "" {
		actor = "unknown"
	}

	oldDigest := sql.NullString{}
	if svc.ImageDigest.Valid {
		oldDigest = svc.ImageDigest
	}

	startedAt := time.Now().UTC()
	prevState := buildRefreshPrevState(svc)

	if checkResult.RemoteDigest == "" {
		// Override bypasses policy gates (semver-pinned/monitor) but not registry failures.
		// A digest refresh requires a resolved remote digest — use the restart endpoint
		// for a restart-only operation when the registry is unreachable.
		failClass := "no_remote_digest"
		if checkResult.FailureClass != "" {
			failClass = checkResult.FailureClass
		}

		_ = hdl.queries.InsertImageUpdateRun(req.Context(), &db.InsertImageUpdateRunParams{
			ID:           uuid.New().String(),
			ServiceID:    serviceID,
			ImageRef:     svc.ImageRef,
			OldDigest:    oldDigest,
			Outcome:      outcomeSkipped,
			FailureClass: sql.NullString{String: failClass, Valid: true},
			FailureDetail: sql.NullString{
				String: "registry unreachable; remote digest could not be resolved",
				Valid:  true,
			},
			Actor:      actor,
			StartedAt:  startedAt.Unix(),
			FinishedAt: sql.NullInt64{Int64: time.Now().UTC().Unix(), Valid: true},
		})

		apierr.WriteError(
			resp,
			http.StatusConflict,
			"no_remote_digest",
			"registry unreachable; cannot resolve remote digest — use restart for a restart-only operation",
		)

		return
	}

	result, err := hdl.dispatcher.Run(req.Context(), &dispatcher.Options{
		AgentID:    svc.AgentID.String,
		Action:     wire.ActionServiceDigestRefresh,
		TargetID:   serviceID,
		TargetType: audit.TargetService,
		TargetName: svc.Name,
		PrevState:  prevState,
		Params:     map[string]string{paramDigest: checkResult.RemoteDigest},
	})

	outcome, failureDetail := outcomeApplied, ""
	newDigest := sql.NullString{String: checkResult.RemoteDigest, Valid: true}

	if err != nil {
		outcome = outcomeFailed
		failureDetail = err.Error()
		newDigest = sql.NullString{}
	} else if result.Status == wire.ActionStatusFailure {
		outcome = outcomeFailed

		if result.Error != nil {
			failureDetail = result.Error.Message
		}

		newDigest = sql.NullString{}
	}

	histFailureClass := sql.NullString{}

	if outcome == outcomeFailed {
		cls := "refresh_error"
		if checkResult.FailureClass != "" {
			cls = checkResult.FailureClass
		}

		histFailureClass = sql.NullString{String: cls, Valid: true}
	}

	histErr := hdl.queries.InsertImageUpdateRun(req.Context(), &db.InsertImageUpdateRunParams{
		ID:            uuid.New().String(),
		ServiceID:     serviceID,
		ImageRef:      svc.ImageRef,
		OldDigest:     oldDigest,
		NewDigest:     newDigest,
		Outcome:       outcome,
		FailureClass:  histFailureClass,
		FailureDetail: sql.NullString{String: failureDetail, Valid: failureDetail != ""},
		Actor:         actor,
		StartedAt:     startedAt.Unix(),
		FinishedAt:    sql.NullInt64{Int64: time.Now().UTC().Unix(), Valid: true},
	})
	if histErr != nil {
		logger.L().Warn("record refresh history",
			slog.String("service", serviceID),
			slog.String("err", histErr.Error()))
	}

	if hdl.bus != nil {
		evtType := eventbus.EventDigestRefreshApplied

		switch outcome {
		case outcomeFailed:
			evtType = eventbus.EventDigestRefreshFailed
		case outcomeSkipped:
			evtType = eventbus.EventDigestRefreshSkipped
		}

		hdl.bus.Publish(eventbus.Event{
			Type: evtType,
			Payload: map[string]string{
				"serviceId": serviceID,
				"imageRef":  svc.ImageRef,
				"outcome":   outcome,
				"actor":     actor,
			},
		})
	}

	if err != nil {
		writeDispatchError(resp, err)

		return
	}

	if result.Status == wire.ActionStatusFailure {
		writeActionFailure(resp, result)

		return
	}

	writeAccepted(resp, result.OperationID, actionAcceptedMsgF)
}

// buildRefreshPrevState captures the service's image fields for audit.
func buildRefreshPrevState(svc *db.Service) string {
	type prevState struct {
		Name        string `json:"name"`
		ImageRef    string `json:"imageRef"`
		ImageDigest string `json:"imageDigest,omitempty"`
	}

	digest := ""
	if svc.ImageDigest.Valid {
		digest = svc.ImageDigest.String
	}

	data, err := json.Marshal(prevState{
		Name:        svc.Name,
		ImageRef:    svc.ImageRef,
		ImageDigest: digest,
	})
	if err != nil {
		return ""
	}

	return string(data)
}

// isProtected returns true if labels JSON contains "runhold.prune.protect": "true".
func isProtected(labelsJSON string) bool {
	if labelsJSON == "" {
		return false
	}

	var lbls map[string]string

	err := json.Unmarshal([]byte(labelsJSON), &lbls)
	if err != nil {
		return false
	}

	return labels.IsProtected(lbls)
}

// hasOverride returns true if X-Runhold-Override header or ?override=true is present.
func hasOverride(req *http.Request) bool {
	return req.Header.Get(headerOverride) == overrideTrue ||
		req.URL.Query().Get(queryOverride) == overrideTrue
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

func writeDispatchError(resp http.ResponseWriter, err error) {
	if errors.Is(err, dispatcher.ErrAgentTimeout) {
		apierr.WriteError(
			resp,
			http.StatusGatewayTimeout,
			"timeout",
			"agent did not respond in time",
		)

		return
	}

	apierr.WriteInternalError(resp, err)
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
	resp.Header().Set("Content-Type", contentTypeJSON)
	resp.Header().Set("Location", "/api/audit/"+operationID)
	resp.WriteHeader(http.StatusAccepted)

	body := actionAcceptedResponse{
		OperationID: operationID,
		Status:      actionAccepted,
		Message:     message,
	}

	data, err := json.Marshal(body)
	if err != nil {
		return
	}

	_, _ = resp.Write(data)
}
