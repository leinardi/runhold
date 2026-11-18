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

package workloads

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/composeplan"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/opctx"
	"github.com/leinardi/runhold/internal/transport/wire"
	"github.com/leinardi/runhold/internal/workloadid"
)

// refreshAcceptedJSON is the 202 body: what was accepted, and the command it will run.
//
// The command is echoed back deliberately. This endpoint is the authorization point for a child
// process on someone's node, and the response is the record of what was authorized — the same
// string the confirmation dialog showed, from the same builder, so the two cannot describe
// different operations.
type refreshAcceptedJSON struct {
	OperationID string   `json:"operationId"`
	Status      string   `json:"status"`
	Message     string   `json:"message"`
	Command     []string `json:"command,omitempty"`
}

// RefreshDigest handles POST /api/workloads/{id}/refresh-digest for a Compose workload.
//
// The operation is long — a cold pull is minutes — so the request does not wait for it. What the
// request does do is every check that can be answered from the controller's own state, so an
// operator gets a real answer now rather than a 202 followed by a silent refusal: the workload
// exists, its agent is connected, its instances agree on one image, its project is one the agent
// says it can refresh, and nothing is already running against it.
//
// None of those checks is trusted by the agent. Every one is made again on the node, against what
// is actually there, immediately before the command runs — this is the fast path, not the gate.
//
//nolint:contextcheck // the refresh runs on an operation context that outlives this request.
func (hdl *Handler) RefreshDigest(resp http.ResponseWriter, req *http.Request) {
	parsed, err := workloadid.Parse(chi.URLParam(req, "id"))
	if err != nil || parsed.Kind != workloadid.KindCompose {
		// A Swarm service has its own endpoint and a very different operation behind it; a
		// standalone container has no declared image to refresh against at all.
		apierr.WriteError(resp, http.StatusBadRequest, "unsupported_target",
			"digest refresh through this endpoint is for Compose workloads only")

		return
	}

	if hdl.dispatcher == nil || hdl.refresher == nil {
		apierr.WriteError(resp, http.StatusServiceUnavailable, "no_dispatcher",
			"this controller cannot dispatch actions")

		return
	}

	plan, apiErr := hdl.planRefresh(req.Context(), &parsed)
	if apiErr != nil {
		apiErr.write(resp)

		return
	}

	ident, _ := identity.FromContext(req.Context())

	actor := ident.Actor
	if actor == "" {
		actor = "unknown"
	}

	// One operation owns the whole refresh: the claim, the wait, and the history row that records
	// what happened. Created here rather than inside Begin so that it also covers the history
	// write, which happens after the dispatcher has returned. Begin detaches again from this one,
	// which reuses it and hands back a no-op Cancel, so the dispatcher cannot end an operation it
	// does not own.
	operation, detachErr := opctx.Detach(req.Context(), composeRefreshOperationBudget)
	if detachErr != nil {
		apierr.WriteDispatchError(resp, "start operation", detachErr)

		return
	}

	// Claimed synchronously: the quarantine that blocks a target whose last outcome was never
	// resolved, and the lease that blocks one whose refresh is still running, are both fast local
	// writes — and an operator told "accepted" for an operation that was refused before it started
	// would be worse than being told nothing. Only the agent round trip is detached.
	pending, err := hdl.dispatcher.Begin(operation.Ctx, dispatchOptions(plan))
	if err != nil {
		// Nothing was claimed, so there is no operation left to run: end it here rather than
		// leaving a context alive for fourteen minutes with nobody to cancel it.
		operation.Cancel()

		apierr.WriteDispatchError(resp, "dispatch "+string(wire.ActionComposeDigestRefresh), err)

		return
	}

	go hdl.runRefresh(operation, pending, plan, actor, time.Now().UTC())

	// The same header every other accepted action sets: where the outcome will be, once there is
	// one.
	resp.Header().Set("Location", "/api/audit/"+pending.OperationID)

	encErr := apierr.EncodeJSON(resp, http.StatusAccepted, refreshAcceptedJSON{
		OperationID: pending.OperationID,
		Status:      "accepted",
		Message:     "compose digest refresh accepted",
		Command:     plan.command,
	})
	if encErr != nil {
		logger.L().Warn("encode workload action response", slog.String("err", encErr.Error()))
	}
}

// dispatchOptions is how a Compose refresh is dispatched: its own action, its own target type, and
// the two policies that make it different from every other mutation.
func dispatchOptions(plan *refreshPlan) *dispatcher.Options {
	return &dispatcher.Options{
		AgentID:        plan.agentID,
		Action:         wire.ActionComposeDigestRefresh,
		TargetID:       plan.target.ID,
		TargetType:     audit.TargetComposeService,
		TargetName:     plan.target.Name,
		NodeID:         plan.nodeID,
		ComposeRefresh: plan.request,
		// Well above the agent's own budget, so the agent — which can look at the node afterwards
		// and say what happened — is what decides the operation is over.
		Timeout: dispatcher.ComposeRefreshTimeout,
		// `up` creates and recreates, so an outcome nobody can account for must block the next
		// dispatch until an operator says otherwise. Retrying into an in-flight `compose up` is how
		// one ambiguous timeout becomes two concurrent mutations.
		QuarantineOnIndeterminate: true,
		// Same builder the scheduled path uses: one operator-facing phrase per determination,
		// whoever asked for the refresh.
		OutcomeFn: maintenance.ComposeOutcomeOf,
	}
}

// historyWriteTimeout bounds the history write, the last thing the operation does.
const historyWriteTimeout = 10 * time.Second

// composeRefreshOperationBudget is how long the whole refresh may take: the dispatcher's own
// budget for this action, plus the history write that happens after it.
//
// The dispatcher's budget is the action timeout plus its settle headroom, and that headroom is
// spoken for -- classifying the outcome, appending the audit event, writing any quarantine.
// Adding the history write's time on top rather than expecting it to fit in what settle leaves is
// the point: a `compose up` that ran the full fourteen minutes and then timed out is exactly the
// case that quarantines a target, and it is also the case whose history row nothing retries.
//
// It stays under dispatcher.IntentExpiry, so the sweep still never settles an action that is
// still live: 14m + 30s + 10s against 15m.
var composeRefreshOperationBudget = dispatcher.OperationBudgetFor(
	dispatcher.ComposeRefreshTimeout,
) + historyWriteTimeout

// refreshPlan is everything a dispatch needs, resolved from one consistent read of the controller's
// own state.
type refreshPlan struct {
	target  maintenance.TargetRef
	agentID string
	// nodeID is the node the instances run on, when the engine reported one. Recorded on the audit
	// event so a Compose refresh names its node the way every other node-scoped mutation does,
	// rather than leaving it to be decoded out of the target ID.
	nodeID  string
	request *wire.ComposeRefreshRequest
	// imageRef and oldDigest are what the instances run now, recorded on the history row so the
	// refresh can be compared against what it started from.
	imageRef  string
	oldDigest string
	command   []string
	// instance is one of the instances the refresh covers, which the registry re-check after it is
	// built from: its reference, labels and platform, never its digest.
	instance *db.Container
}

// runRefresh waits out the dispatch and records what it did.
//
// It runs after the response, so its only outputs are the audit event the dispatcher writes and the
// history row written here. A dispatch that ended without reaching the node — an agent that went
// away mid-operation — is recorded too: the operator authorized something, and "nothing happened,
// here is why" is an outcome rather than silence.
func (hdl *Handler) runRefresh(
	operation *opctx.Op,
	pending *dispatcher.PendingAction,
	plan *refreshPlan,
	actor string,
	startedAt time.Time,
) {
	// The operation ends here and nowhere earlier: the history write below is the last thing it
	// covers, and it is the one write worth keeping that nothing retries.
	defer operation.Cancel()

	result, err := pending.Wait()
	if err != nil {
		// The request is long gone, so this log line is the only place a refusal that never reached
		// the node — a lease held by another operation, a quarantine, an agent that went away — is
		// visible as it happens. The history row below records it durably.
		logger.L().Warn("compose refresh dispatch",
			slog.String("target_id", plan.target.ID),
			slog.String("err", err.Error()))
	}

	// Still the operation's context: Wait's own Cancel is the no-op one Begin handed back, so the
	// operation this handler created is still live here, and its budget was sized to leave room
	// for this write. The write gets a short deadline of its own on top of it, because a history
	// row is a local insert and a slow one is a sign of something else being wrong rather than
	// something worth waiting out.
	recordCtx, cancel := context.WithTimeout(operation.Ctx, historyWriteTimeout)
	defer cancel()

	// The same completion the scheduled path runs: the history row, then the registry re-check.
	recordErr := hdl.refresher.SettleComposeRefresh(recordCtx, &maintenance.ComposeSettlement{
		Record: maintenance.DispatchRecord{
			Target:    plan.target,
			ImageRef:  plan.imageRef,
			OldDigest: plan.oldDigest,
			Actor:     actor,
			StartedAt: startedAt,
			Result:    result,
			Err:       err,
		},
		Instance: plan.instance,
	})
	if recordErr != nil {
		logger.L().Warn("record compose refresh history",
			slog.String("target_id", plan.target.ID),
			slog.String("err", recordErr.Error()))
	}
}

// apiError is a response the plan could not be built for.
//
// It is control-flow data, not a second error envelope: planRefresh returns one instead of writing
// a response, because it is several reads deep and the caller is the one that owns the response.
// Writing it goes through apierr.WriteError like everything else, so the envelope on the wire is
// still the single one.
type apiError struct {
	status  int
	code    string
	message string
}

func (e *apiError) write(resp http.ResponseWriter) {
	apierr.WriteError(resp, e.status, e.code, e.message)
}

// planRefresh resolves the workload and everything the dispatch needs, or names why it cannot.
//
// One read of the same consistent snapshot the list endpoint uses, because the answers have to
// agree with each other: the instances, their image, the agent's status and its capability are four
// facts about one moment, and four separate reads could describe four different ones.
func (hdl *Handler) planRefresh(
	ctx context.Context,
	wanted *workloadid.ID,
) (*refreshPlan, *apiError) {
	snap, err := readSnapshot(ctx, hdl.queries)
	if err != nil {
		// Logged here rather than where the apiError is written: the error itself does not travel
		// with the apiError, and a 500 nobody can place in a log is the thing every other 500 in
		// this package now avoids. The list endpoint logs the same failure under its own name.
		apierr.LogFailure("read workloads for compose refresh", err)

		return nil, &apiError{
			http.StatusInternalServerError,
			"internal_error",
			"read workloads",
		}
	}

	lkp := hdl.lookups(snap)

	var found *workload

	all := derive(snap, lkp)
	for idx := range all {
		if sameWorkload(all[idx].ID, wanted) {
			found = &all[idx]

			break
		}
	}

	if found == nil {
		return nil, &apiError{http.StatusNotFound, "not_found", "workload not found"}
	}

	if found.RefreshBlockedReason != "" {
		// The same sentence the workload itself carries, so the API's answer and the UI's disabled
		// reason cannot disagree about why a refresh is unavailable.
		return nil, &apiError{http.StatusConflict, "refresh_blocked", found.RefreshBlockedReason}
	}

	instances := composeplan.Instances(
		snap.containers, wanted.AgentID, wanted.Project, wanted.Service)
	if len(instances) == 0 {
		return nil, &apiError{http.StatusNotFound, "not_found", "workload has no instances"}
	}

	return buildPlan(snap, wanted, found, instances)
}

// buildPlan turns the resolved workload into a dispatch, or names what is missing.
func buildPlan(
	snap *snapshot,
	wanted *workloadid.ID,
	found *workload,
	instances []*db.Container,
) (*refreshPlan, *apiError) {
	if found.platform == "" || found.registryHost == "" {
		return nil, &apiError{
			http.StatusConflict, "platform_unknown",
			"the engine did not report one platform and registry for this workload, so the image " +
				"check it was made against cannot be tied to what is running",
		}
	}

	// The same facts the availability decision was made from, carried rather than re-derived: a
	// workload offered a refresh and then dispatched against different registry evidence would be
	// refused on the node for a reason the controller had already decided against.
	binding := composeplan.Binding(instances[0], composeplan.Facts{
		RegistryHost:        found.registryHost,
		AnonymouslyResolved: found.anonymouslyResolved,
	})

	capability := composeplan.Capabilities(snap.agents)[wanted.AgentID]

	return &refreshPlan{
		target: maintenance.TargetRef{
			Type: audit.TargetComposeService,
			ID:   found.ID,
			Name: wanted.Project + "/" + wanted.Service,
		},
		agentID: wanted.AgentID,
		nodeID:  nodeOf(instances[0]),
		request: &wire.ComposeRefreshRequest{
			Version: wire.ComposeRefreshRequestVersion,
			Project: wanted.Project,
			Service: wanted.Service,
			Binding: binding,
		},
		imageRef:  instances[0].ImageRef,
		oldDigest: digestOf(instances[0]),
		instance:  instances[0],
		command: composeplan.Command(
			composeplan.ProjectInvocation(capability, wanted.Project),
			wanted.Project,
			wanted.Service,
			len(instances),
		),
	}, nil
}

// nodeOf is the node an instance runs on, empty when the engine reported none — a non-Swarm host
// has no node ID of its own.
func nodeOf(cont *db.Container) string {
	if cont.NodeID.Valid {
		return cont.NodeID.String
	}

	return ""
}

// digestOf is the digest an instance runs now, empty when the engine did not report one.
func digestOf(cont *db.Container) string {
	if cont.ImageDigest.Valid {
		return cont.ImageDigest.String
	}

	return ""
}
