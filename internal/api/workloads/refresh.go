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
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/composecap"
	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/maintenance"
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

	// Claimed synchronously: the quarantine that blocks a target whose last outcome was never
	// resolved, and the lease that blocks one whose refresh is still running, are both fast local
	// writes — and an operator told "accepted" for an operation that was refused before it started
	// would be worse than being told nothing. Only the agent round trip is detached.
	pending, err := hdl.dispatcher.Begin(req.Context(), dispatchOptions(plan))
	if err != nil {
		apierr.WriteDispatchError(resp, err)

		return
	}

	// The request's values, not its cancellation: the operation outlives the response by design,
	// and a browser that navigates away must not cancel a `compose up` mid-pull.
	go hdl.runRefresh(context.WithoutCancel(req.Context()), pending, plan, actor, time.Now().UTC())

	// The same header every other accepted action sets: where the outcome will be, once there is
	// one.
	resp.Header().Set("Location", "/api/audit/"+pending.OperationID)

	writeJSON(resp, http.StatusAccepted, refreshAcceptedJSON{
		OperationID: pending.OperationID,
		Status:      "accepted",
		Message:     "compose digest refresh accepted",
		Command:     plan.command,
	})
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
	}
}

// historyWriteTimeout bounds the one write that happens after the operation is over.
const historyWriteTimeout = 10 * time.Second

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
}

// runRefresh waits out the dispatch and records what it did.
//
// It runs after the response, so its only outputs are the audit event the dispatcher writes and the
// history row written here. A dispatch that ended without reaching the node — an agent that went
// away mid-operation — is recorded too: the operator authorized something, and "nothing happened,
// here is why" is an outcome rather than silence.
func (hdl *Handler) runRefresh(
	ctx context.Context,
	pending *dispatcher.PendingAction,
	plan *refreshPlan,
	actor string,
	startedAt time.Time,
) {
	result, err := pending.Wait()
	if err != nil {
		// The request is long gone, so this log line is the only place a refusal that never reached
		// the node — a lease held by another operation, a quarantine, an agent that went away — is
		// visible as it happens. The history row below records it durably.
		logger.L().Warn("compose refresh dispatch",
			slog.String("target_id", plan.target.ID),
			slog.String("err", err.Error()))
	}

	// A context of its own, and deliberately not the operation's: Wait cancels that one on the way
	// out, and the history row is the durable record of what just happened — losing it because the
	// operation it describes has ended would be the one write worth keeping that nothing retries.
	recordCtx, cancel := context.WithTimeout(ctx, historyWriteTimeout)
	defer cancel()

	recordErr := hdl.refresher.RecordDispatch(recordCtx, &maintenance.DispatchRecord{
		Target:    plan.target,
		ImageRef:  plan.imageRef,
		OldDigest: plan.oldDigest,
		Actor:     actor,
		StartedAt: startedAt,
		Result:    result,
		Err:       err,
	})
	if recordErr != nil {
		logger.L().Warn("record compose refresh history",
			slog.String("target_id", plan.target.ID),
			slog.String("err", recordErr.Error()))
	}
}

// composeCapabilities reads each agent's stored capability report.
//
// A row with no report is absent here rather than false: "this agent has not told us yet" and "this
// agent says no" are different answers, and the second is the only one that names a problem an
// operator can act on. The hub clears the column on every connect, so anything present belongs to
// the connection the dispatch would use.
func composeCapabilities(agents []db.Agent) map[string]*composecap.Capability {
	result := make(map[string]*composecap.Capability, len(agents))

	for idx := range agents {
		agent := &agents[idx]

		if !agent.ComposeCapability.Valid || agent.ComposeCapability.String == "" {
			continue
		}

		var report composecap.Capability

		err := json.Unmarshal([]byte(agent.ComposeCapability.String), &report)
		if err != nil {
			// A report the controller wrote and cannot read back is a bug, not an answer about the
			// agent; treated as not reported rather than as a refusal.
			logger.L().Warn("decode stored compose capability",
				slog.String("agent_id", agent.AgentID))

			continue
		}

		result[agent.AgentID] = &report
	}

	return result
}

// writeJSON writes a status and a body, or nothing more if encoding fails after the header.
func writeJSON(resp http.ResponseWriter, status int, body any) {
	resp.Header().Set("Content-Type", "application/json")
	resp.WriteHeader(status)

	err := json.NewEncoder(resp).Encode(body)
	if err != nil {
		logger.L().Warn("encode workload action response", slog.String("err", err.Error()))
	}
}

// apiError is a response the plan could not be built for.
type apiError struct {
	status  int
	code    string
	message string
}

func (e *apiError) write(resp http.ResponseWriter) {
	apierr.WriteError(resp, e.status, e.code, e.message)
}

// refreshCommand renders the exact command this refresh will run.
//
// Through composecli's own argv builder — the same code the child process is started with — from
// the invocation the agent reported. A controller-side approximation would eventually describe a
// different command than the one that runs, which is the one thing a dangerous-action preflight
// must not do.
func refreshCommand(
	invocation *composecap.Invocation,
	project, service string,
	scale int,
) []string {
	if invocation == nil {
		return nil
	}

	args, err := composecli.RefreshArgs(&config.ComposeProjectConfig{
		ProjectName: project,
		WorkingDir:  invocation.WorkingDir,
		ConfigFiles: invocation.ConfigFiles,
		EnvFiles:    invocation.EnvFiles,
		Profiles:    invocation.Profiles,
	}, service, scale)
	if err != nil {
		return nil
	}

	return append([]string{invocation.Plugin}, args...)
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
		return nil, &apiError{http.StatusInternalServerError, "internal", "read workloads"}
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

	instances := composeInstances(snap, wanted)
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
	binding, apiErr := composeBinding(found, instances)
	if apiErr != nil {
		return nil, apiErr
	}

	capability := composeCapabilities(snap.agents)[wanted.AgentID]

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
		command: refreshCommand(
			projectInvocation(capability, wanted.Project),
			wanted.Project,
			wanted.Service,
			len(instances),
		),
	}, nil
}

// composeInstances is the running containers backing one Compose workload on its own node.
//
// Running only, and that is the frozen count `--scale` is pinned to. A stopped instance is not one
// `up` would refresh — it is one `up` would *start*, which is a deployment rather than a digest
// refresh, and the agent's preflight refuses the whole operation when it sees one.
func composeInstances(snap *snapshot, wanted *workloadid.ID) []*db.Container {
	var instances []*db.Container

	for idx := range snap.containers {
		cont := &snap.containers[idx]

		if !cont.AgentID.Valid || cont.AgentID.String != wanted.AgentID ||
			cont.ComposeProject.String != wanted.Project ||
			cont.ComposeService.String != wanted.Service {
			continue
		}

		if cont.Status != statusRunning {
			continue
		}

		// The same exclusions the projection makes, and for the same reason they matter here: a
		// `compose run` one-off carries the project's labels without being one of its instances,
		// and a Swarm task container belongs to a service Docker reconciles. Counting either would
		// pin `--scale` to a number that is not what is deployed — and would put a count in the
		// confirmation dialog that the agent's own frozen count then contradicts.
		if isComposeOneOff(containerLabels(cont)) {
			continue
		}

		if cont.SwarmServiceID.String != "" || cont.SwarmTaskID.String != "" {
			continue
		}

		instances = append(instances, cont)
	}

	return instances
}

// composeBinding is the set of facts the agent re-verifies before it runs anything.
//
// Every field is one the node can check for itself, which is the point: the controller states what
// it decided against, and the agent refuses if the node does not agree. A fact the controller cannot
// establish — a platform Docker never reported — is refused here rather than sent as a guess the
// agent would then compare against.
func composeBinding(
	found *workload,
	instances []*db.Container,
) (wire.ComposeRefreshBinding, *apiError) {
	first := instances[0]

	if found.platform == "" || found.registryHost == "" {
		return wire.ComposeRefreshBinding{}, &apiError{
			http.StatusConflict, "platform_unknown",
			"the engine did not report one platform and registry for this workload, so the image " +
				"check it was made against cannot be tied to what is running",
		}
	}

	return wire.ComposeRefreshBinding{
		ImageRef:     first.ImageRef,
		PlatformOS:   first.PlatformOS.String,
		PlatformArch: first.PlatformArch.String,
		RegistryHost: found.registryHost,
		// The controller's own registry evidence, and the same row the availability decision was
		// made from: whether a past check resolved this image with no credential at all is not
		// something the node can observe, so the agent consumes it as policy rather than pretending
		// to re-derive it.
		AnonymouslyResolved: found.anonymouslyResolved,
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

// projectInvocation is the reported invocation for one project on one agent.
func projectInvocation(capability *composecap.Capability, project string) *composecap.Invocation {
	if capability == nil {
		return nil
	}

	for idx := range capability.Projects {
		if capability.Projects[idx].ProjectName == project {
			return capability.Projects[idx].Invocation
		}
	}

	return nil
}
