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

// Package services implements HTTP handlers for /api/services.
package services

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/runtimestats"
)

const contentTypeJSON = "application/json"

// rollbackStatePrefix marks the swarm.UpdateState values that indicate an in-progress or
// completed rollback (rollback_started, rollback_paused, rollback_completed).
const rollbackStatePrefix = "rollback_"

// maxForensicFailures bounds the per-service failed-task list surfaced in the forensic panel
// to the most recent entries; older failures remain visible in the Instances table.
const maxForensicFailures = 5

type serviceJSON struct {
	ServiceID       string           `json:"serviceId"`
	AgentID         *string          `json:"agentId"`
	Name            string           `json:"name"`
	Mode            string           `json:"mode"`
	ReplicasDesired *int64           `json:"replicasDesired"`
	ReplicasRunning *int64           `json:"replicasRunning"`
	ImageRef        string           `json:"imageRef"`
	ImageDigest     *string          `json:"imageDigest"`
	RemoteDigest    *string          `json:"remoteDigest"`
	UpdateState     *string          `json:"updateState,omitempty"`
	PolicySource    *string          `json:"policySource,omitempty"`
	Reason          *string          `json:"reason,omitempty"`
	Decision        *string          `json:"decision,omitempty"`
	Forensics       *forensicsJSON   `json:"forensics,omitempty"`
	Stack           *string          `json:"stack"`
	Ports           *json.RawMessage `json:"ports"`
	Labels          *json.RawMessage `json:"labels"`
	Flags           []string         `json:"flags,omitempty"`
	CollectedAt     string           `json:"collectedAt"`
}

// forensicsJSON backs the ForensicsPanel.vue shape.
type forensicsJSON struct {
	DeclaredRef    string        `json:"declaredRef"`
	ResolvedDigest string        `json:"resolvedDigest"`
	PreviousImage  *string       `json:"previousImage,omitempty"`
	UpdateState    *string       `json:"updateState,omitempty"`
	UpdateMsg      *string       `json:"updateMsg,omitempty"`
	Decision       *string       `json:"decision,omitempty"`
	LastStart      *string       `json:"lastStart,omitempty"`
	LastEnd        *string       `json:"lastEnd,omitempty"`
	Rollback       bool          `json:"rollback"`
	RollbackPhase  *string       `json:"rollbackPhase,omitempty"`
	Failures       []failureJSON `json:"failures,omitempty"`
}

type failureJSON struct {
	Task   string `json:"task"`
	Node   string `json:"node"`
	Reason string `json:"reason"`
}

type serviceListResponse struct {
	Items []serviceJSON `json:"items"`
	Total int           `json:"total"`
}

type refreshRunJSON struct {
	ID            string  `json:"id"`
	ServiceID     string  `json:"serviceId"`
	ImageRef      string  `json:"imageRef"`
	OldDigest     *string `json:"oldDigest,omitempty"`
	NewDigest     *string `json:"newDigest,omitempty"`
	Outcome       string  `json:"outcome"`
	Decision      string  `json:"decision"`
	FailureClass  *string `json:"failureClass,omitempty"`
	FailureDetail *string `json:"failureDetail,omitempty"`
	Actor         string  `json:"actor"`
	StartedAt     string  `json:"startedAt"`
	FinishedAt    *string `json:"finishedAt,omitempty"`
}

// imageChecker is the subset of imagecheck.Engine used by RefreshDigest.
type imageChecker interface {
	Check(ctx context.Context, svc *db.Service) (imagecheck.Result, error)
	// CheckForce is like Check but bypasses pin/semver/monitor early exits so force
	// refresh (X-Runhold-Override) can reach the registry for pinned/monitor services.
	CheckForce(ctx context.Context, svc *db.Service) (imagecheck.Result, error)
	// Defaults returns the controller-wide policy defaults for label resolution.
	Defaults() labels.Defaults
}

// Handler provides HTTP handlers for /api/services.
type Handler struct {
	queries    *db.Queries
	dispatcher *dispatcher.Dispatcher
	checker    imageChecker
	bus        *eventbus.Bus
	refresher  *maintenance.Refresher
	sampler    *runtimestats.Sampler
	// auditor records the prune.protect_override event a manual removal must leave behind when an
	// admin overrides the protect label. The action's own audit event comes from the dispatcher.
	auditor audit.Auditor
}

// New returns a Handler. RefreshDigest delegates its eligibility check and dispatch to a
// maintenance.Refresher built from the same checker/dispatcher/bus, so the manual HTTP trigger and
// the v0.4a scheduler share one code path.
func New(
	queries *db.Queries,
	disp *dispatcher.Dispatcher,
	checker imageChecker,
	bus *eventbus.Bus,
	auditor audit.Auditor,
) *Handler {
	return &Handler{
		queries:    queries,
		dispatcher: disp,
		checker:    checker,
		bus:        bus,
		refresher:  maintenance.NewRefresher(queries, checker, disp, bus),
		sampler:    runtimestats.New(disp),
		auditor:    auditor,
	}
}

// List handles GET /api/services.
// Query params: stack, limit, offset.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	stack := req.URL.Query().Get("stack")
	limit, offset := apierr.ParsePagination(req)

	var (
		rows []db.Service
		err  error
	)

	if stack != "" {
		rows, err = hdl.queries.ListServicesByStack(req.Context(), stack)
	} else {
		rows, err = hdl.queries.ListServices(req.Context())
	}

	if err != nil {
		apierr.WriteInternal(resp, "list services", err)

		return
	}

	checksByRef, checksErr := hdl.loadChecksByRef(req.Context())
	if checksErr != nil {
		apierr.WriteInternal(resp, "list image checks", checksErr)

		return
	}

	lookups, lookupsErr := hdl.loadForensicLookups(req.Context())
	if lookupsErr != nil {
		apierr.WriteInternal(resp, "list service forensics lookups", lookupsErr)

		return
	}

	total := len(rows)
	page := apierr.Paginate(rows, offset, limit)

	items := make([]serviceJSON, 0, len(page))
	for idx := range page {
		items = append(
			items,
			serviceToJSON(&page[idx], checksByRef, lookups, hdl.checkerDefaults()),
		)
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(serviceListResponse{Items: items, Total: total})
	if encErr != nil {
		apierr.WriteInternal(resp, "encode services list", encErr)
	}
}

// Get handles GET /api/services/{id}.
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetServiceByID(req.Context(), serviceID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get service", err)

		return
	}

	checksByRef, checksErr := hdl.loadChecksByRef(req.Context())
	if checksErr != nil {
		apierr.WriteInternal(resp, "get image check", checksErr)

		return
	}

	lookups, lookupsErr := hdl.loadForensicLookups(req.Context())
	if lookupsErr != nil {
		apierr.WriteInternal(resp, "get service forensics lookups", lookupsErr)

		return
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).
		Encode(serviceToJSON(row, checksByRef, lookups, hdl.checkerDefaults()))
	if encErr != nil {
		apierr.WriteInternal(resp, "encode service", encErr)
	}
}

// loadChecksByRef groups every image_checks row by the resolved reference it was persisted under
// (engine.go persistCheck) — see resolvedImageRef. All platform rows for one resolved reference
// are kept, not collapsed to one: a same-scan tie on last_check_at would otherwise tie-break on
// platform name and silently discard a failing platform's row in favor of a succeeding one (or
// vice versa). worstCheck derives the row that should actually drive display state.
//
//nolint:funcorder // helper immediately precedes the exported methods it serves
func (hdl *Handler) loadChecksByRef(ctx context.Context) (map[string][]db.ImageCheck, error) {
	checks, err := hdl.queries.ListImageChecks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list image checks: %w", err)
	}

	result := make(map[string][]db.ImageCheck, len(checks))

	for idx := range checks {
		result[checks[idx].ImageRef] = append(result[checks[idx].ImageRef], checks[idx])
	}

	return result, nil
}

// worstCheck picks the check row that should drive display state when a resolved reference has
// multiple platform rows: any recorded failure always outranks a success — a partial failure
// (e.g. arm64 no_credential while amd64 succeeds in the same scan) must never be hidden behind
// whichever platform happens to win an arbitrary tie-break. Among multiple failures, the most
// recently attempted wins; among multiple successes (no failure on any platform), the most
// recently succeeded wins — mirroring internal/imagecheck.Engine's own per-platform aggregation
// (statePriority / applyCheckData's bestSuccess).
func worstCheck(checks []db.ImageCheck) *db.ImageCheck {
	var worstFailure, bestSuccess *db.ImageCheck

	for idx := range checks {
		chk := &checks[idx]

		if chk.FailureClass.Valid && chk.FailureClass.String != "" {
			if worstFailure == nil || chk.LastCheckAt > worstFailure.LastCheckAt {
				worstFailure = chk
			}

			continue
		}

		if chk.LastSuccessAt.Valid &&
			(bestSuccess == nil || chk.LastSuccessAt.Int64 > bestSuccess.LastSuccessAt.Int64) {
			bestSuccess = chk
		}
	}

	if worstFailure != nil {
		return worstFailure
	}

	return bestSuccess
}

// forensicLookups bundles the cross-service data needed to populate ServiceForensics.Failures
// (§7.3.1): failed/rejected tasks grouped by service, and node hostnames so failure rows read
// "task rejected on node pollux" rather than a raw Swarm node ID.
type forensicLookups struct {
	failedTasksByService map[string][]db.Task
	nodeHostnames        map[string]string
	agentStatusByID      map[string]string
	nodeAgentByID        map[string]string
	serviceNodeIDs       map[string][]string
}

// loadForensicLookups loads the failed-task and node-hostname tables once per request, the
// same "load everything, index in Go" pattern loadChecksByRef uses for image checks. Both
// tables are small and bounded (task retention window; node count), so a single query each is
// cheaper than an N+1 lookup per service.
//
//nolint:funcorder // helper immediately precedes the exported methods it serves
func (hdl *Handler) loadForensicLookups(ctx context.Context) (forensicLookups, error) {
	failedTasks, err := hdl.queries.ListFailedTasks(ctx)
	if err != nil {
		return forensicLookups{}, fmt.Errorf("list failed tasks: %w", err)
	}

	nodes, err := hdl.queries.ListNodes(ctx)
	if err != nil {
		return forensicLookups{}, fmt.Errorf("list nodes: %w", err)
	}

	hostnames := make(map[string]string, len(nodes))
	for idx := range nodes {
		hostnames[nodes[idx].NodeID] = nodes[idx].Hostname
	}

	agents, err := hdl.queries.ListAgents(ctx)
	if err != nil {
		return forensicLookups{}, fmt.Errorf("list agents: %w", err)
	}

	agentStatusByID := make(map[string]string, len(agents))
	agentIDByHostname := make(map[string]string, len(agents))

	for idx := range agents {
		agentStatusByID[agents[idx].AgentID] = agents[idx].Status
		agentIDByHostname[agents[idx].Hostname] = agents[idx].AgentID
	}

	// nodes.agent_id is the inventory-reporting collector (typically a manager doing the
	// cluster-wide `docker node ls`), not the node's own local agent — resolve each node's
	// real agent by matching hostnames, which is how agents self-enroll (GetAgentByHostname).
	nodeAgentByID := make(map[string]string, len(nodes))

	for idx := range nodes {
		if agentID, ok := agentIDByHostname[nodes[idx].Hostname]; ok {
			nodeAgentByID[nodes[idx].NodeID] = agentID
		}
	}

	allTasks, err := hdl.queries.ListTasks(ctx)
	if err != nil {
		return forensicLookups{}, fmt.Errorf("list tasks: %w", err)
	}

	return forensicLookups{
		failedTasksByService: groupFailedTasksByService(failedTasks),
		nodeHostnames:        hostnames,
		agentStatusByID:      agentStatusByID,
		nodeAgentByID:        nodeAgentByID,
		serviceNodeIDs:       groupServiceNodeIDs(allTasks),
	}, nil
}

// groupFailedTasksByService buckets failed/rejected tasks by service, keeping at most
// maxForensicFailures entries per service for the forensics panel's failure timeline.
func groupFailedTasksByService(failedTasks []db.Task) map[string][]db.Task {
	failedByService := make(map[string][]db.Task, len(failedTasks))

	for idx := range failedTasks {
		task := failedTasks[idx]
		if !task.ServiceID.Valid || task.ServiceID.String == "" {
			continue
		}

		svcID := task.ServiceID.String
		if len(failedByService[svcID]) >= maxForensicFailures {
			continue
		}

		failedByService[svcID] = append(failedByService[svcID], task)
	}

	return failedByService
}

// groupServiceNodeIDs maps each service to the distinct set of node IDs currently running (or
// having run) one of its tasks — used to resolve agent-offline via each node's own agent, since
// a service's own AgentID is only the inventory-reporting collector, not a task's host node.
func groupServiceNodeIDs(tasks []db.Task) map[string][]string {
	serviceNodeIDs := make(map[string][]string)

	for idx := range tasks {
		task := &tasks[idx]
		if !task.ServiceID.Valid || task.ServiceID.String == "" {
			continue
		}

		if !task.NodeID.Valid || task.NodeID.String == "" {
			continue
		}

		// Swarm retains shutdown/replaced task history in the same table; only a task whose
		// desired state is still "running" reflects the service's current node allocation.
		// Without this, a service rescheduled off a since-recovered-or-removed offline node
		// would keep tripping agent-offline off its old, no-longer-live task history.
		if task.DesiredState != "running" {
			continue
		}

		svcID := task.ServiceID.String
		nodeID := task.NodeID.String

		if slices.Contains(serviceNodeIDs[svcID], nodeID) {
			continue
		}

		serviceNodeIDs[svcID] = append(serviceNodeIDs[svcID], nodeID)
	}

	return serviceNodeIDs
}

// RefreshHistory returns the digest-refresh operation history for a service.
func (hdl *Handler) RefreshHistory(resp http.ResponseWriter, req *http.Request) {
	serviceID := chi.URLParam(req, "id")

	runs, err := hdl.queries.ListImageUpdateRunsByService(req.Context(), serviceID)
	if err != nil {
		apierr.WriteInternalError(resp, err)

		return
	}

	items := make([]refreshRunJSON, 0, len(runs))
	for idx := range runs {
		items = append(items, refreshRunToJSON(&runs[idx]))
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(struct {
		Items []refreshRunJSON `json:"items"`
		Total int              `json:"total"`
	}{Items: items, Total: len(items)})
	if encErr != nil {
		logger.L().Warn("encode refresh history response", slog.String("err", encErr.Error()))
	}
}

func (hdl *Handler) checkerDefaults() labels.Defaults {
	if hdl.checker == nil {
		return labels.Defaults{}
	}

	return hdl.checker.Defaults()
}

func serviceToJSON(
	row *db.Service,
	checksByRef map[string][]db.ImageCheck,
	lookups forensicLookups,
	defaults labels.Defaults,
) serviceJSON {
	rec := serviceJSON{
		ServiceID:   row.ServiceID,
		Name:        row.Name,
		Mode:        row.Mode,
		ImageRef:    row.ImageRef,
		CollectedAt: row.CollectedAt,
	}

	if row.AgentID.Valid {
		rec.AgentID = &row.AgentID.String
	}

	if row.ReplicasDesired.Valid {
		rec.ReplicasDesired = &row.ReplicasDesired.Int64
	}

	if row.ReplicasRunning.Valid {
		rec.ReplicasRunning = &row.ReplicasRunning.Int64
	}

	if row.ImageDigest.Valid {
		rec.ImageDigest = &row.ImageDigest.String
	}

	if row.Stack.Valid {
		rec.Stack = &row.Stack.String
	}

	if row.Ports.Valid {
		raw := json.RawMessage(row.Ports.String)
		rec.Ports = &raw
	}

	if row.Labels.Valid {
		raw := json.RawMessage(row.Labels.String)
		rec.Labels = &raw
	}

	// image_checks is keyed by the *resolved* reference (engine.go persistCheck), not the
	// declared row.ImageRef: two services can declare the same ImageRef but resolve to different
	// images via a runhold.declared-image override, and a lookup keyed by the declared ref would
	// silently pull one service's check result (including its no-credential/anonymous state)
	// onto another's row. Recompute the same resolution the engine performed so the lookup key
	// matches what was actually persisted.
	resolvedRefStr := resolvedImageRef(row, defaults)
	chkPtr := worstCheck(checksByRef[resolvedRefStr])

	if chkPtr != nil && chkPtr.RemoteDigest.Valid && chkPtr.RemoteDigest.String != "" {
		rec.RemoteDigest = &chkPtr.RemoteDigest.String
	}

	state, polSrc, rsn := serviceImageState(row, chkPtr, defaults)

	if state != "" {
		rec.UpdateState = &state
		dec := string(imagecheck.DecisionForState(state, rsn))
		rec.Decision = &dec
	}

	if polSrc != "" {
		rec.PolicySource = &polSrc
	}

	if rsn != "" {
		rec.Reason = &rsn
	}

	rec.Forensics = serviceForensics(row, chkPtr, state, taskFailures(row.ServiceID, lookups))
	rec.Flags = serviceFlags(row, rec.Forensics, state, lookups)

	return rec
}

// resolvedImageRef reproduces the same reference the engine actually resolved and persisted
// image_checks under (engine.go DetermineResolveRef / persistCheck), so a lookup by this value
// matches the check row for this specific service rather than colliding with another service
// that happens to share the same declared ImageRef.
func resolvedImageRef(svc *db.Service, defaults labels.Defaults) string {
	parsed, _ := image.Parse(svc.ImageRef)

	var lblMap map[string]string
	if svc.Labels.Valid {
		_ = json.Unmarshal([]byte(svc.Labels.String), &lblMap)
	}

	pol := labels.Read(lblMap, defaults)
	_, resolvedRefStr := imagecheck.DetermineResolveRef(svc, &pol, parsed)

	return resolvedRefStr
}

// serviceImageState derives (updateState, policySource) from a service row and its
// latest cached image check. Returns empty strings when state cannot be determined.
func serviceImageState(
	svc *db.Service,
	chk *db.ImageCheck,
	defaults labels.Defaults,
) (state, policySource, reason string) {
	parsed, parseErr := image.Parse(svc.ImageRef)

	var lblMap map[string]string

	if svc.Labels.Valid {
		_ = json.Unmarshal([]byte(svc.Labels.String), &lblMap)
	}

	pol := labels.Read(lblMap, defaults)
	polSrc := string(pol.UpdateSource)

	// Pin classification must use the effective resolved reference (runhold.declared-image label
	// or DeclaredImageRef override), not the base svc.ImageRef — a pinned base reference with a
	// floating override is checked against the override (engine.go DetermineResolveRef doc), so
	// classifying off the base ref alone can call a floating, actively-checked image "pinned" and
	// hide its real state (including a recorded no-credential/auth failure) entirely.
	if parseErr == nil {
		resolveRef, _ := imagecheck.DetermineResolveRef(svc, &pol, parsed)

		pinState, pinReason, isPinned := pinnedRefState(resolveRef)
		if isPinned {
			return pinState, pinPolicySource(&pol, polSrc), pinReason
		}
	}

	// runhold.update=disabled means "stop observing entirely" — a stale cached failure from
	// before the label was set must not leak through. This is the one case that legitimately
	// takes priority over a recorded failure.
	if pol.Update == labels.UpdateDisabled {
		return imagecheck.StateMonitor, polSrc, "update checks disabled by runhold.update=disabled label"
	}

	// A recorded registry failure always surfaces, even under monitor-only policy: monitor mode
	// still runs checks and depends on registry connectivity, so hiding a no-credential or
	// auth-failed check behind "monitor" is exactly the silent-degradation images.md §9.10.2
	// exists to prevent.
	if chk != nil && chk.FailureClass.Valid && chk.FailureClass.String != "" {
		return checkFailureState(svc, &pol, parsed, chk.FailureClass.String, polSrc)
	}

	if pol.Update == labels.UpdateMonitorOnly {
		return imagecheck.StateMonitor, polSrc, "monitor-only policy; showing status without updating"
	}

	if chk == nil {
		return "", polSrc, ""
	}

	digestState, digestReason := checkDigestState(svc, chk)

	return digestState, polSrc, digestReason
}

// pinPolicySource mirrors engine.go's Check(): a pin classification only overrides the policy
// source to "inferred" when the update policy did not come from an explicit runhold.update
// label — an explicit label's source is preserved even though pin detection itself is structural.
func pinPolicySource(pol *labels.Policy, polSrc string) string {
	if pol.UpdateSource != labels.SourceLabel {
		return string(labels.SourceInferred)
	}

	return polSrc
}

// pinnedRefState reports the digest-pinned / semver-pinned state for an already-parsed image
// reference, and whether either applied.
func pinnedRefState(parsed image.Ref) (state, reason string, ok bool) {
	if image.IsDigestPinned(parsed) {
		return imagecheck.StatePinned, "image is digest-pinned with an immutable reference", true
	}

	if image.IsSemverPinned(parsed) {
		return imagecheck.StateSemverPinned, fmt.Sprintf(
			"%q is a semver-pinned tag; same-reference digest refresh not applicable",
			parsed.Tag,
		), true
	}

	return "", "", false
}

// checkDigestState compares a successfully resolved remote digest against the service's running
// digest. Returns empty strings when the check never resolved a digest (chk.RemoteDigest unset).
func checkDigestState(svc *db.Service, chk *db.ImageCheck) (state, reason string) {
	if !chk.RemoteDigest.Valid || chk.RemoteDigest.String == "" {
		return "", ""
	}

	runningDigest := ""
	if svc.ImageDigest.Valid {
		runningDigest = svc.ImageDigest.String
	}

	if runningDigest != "" && runningDigest == chk.RemoteDigest.String {
		return imagecheck.StateCurrent, "running digest matches remote digest; image is up to date"
	}

	return imagecheck.StateUpdateAvailable, fmt.Sprintf(
		"%q is a floating tag; remote digest differs from running digest",
		svc.ImageRef,
	)
}

// checkFailureState derives (state, policySource, reason) for a recorded registry-check
// failure. host is derived the same way the engine resolved it (declared-image override aware),
// not from svc.ImageRef alone, so a no-credential reason names the registry actually checked
// rather than whatever registry the base image reference happens to parse to.
func checkFailureState(
	svc *db.Service,
	pol *labels.Policy,
	parsed image.Ref,
	failureClass, policySource string,
) (state, policySourceOut, reason string) {
	resolveRef, _ := imagecheck.DetermineResolveRef(svc, pol, parsed)

	return imagecheck.FailureState(
			failureClass,
		), policySource, imagecheck.FailureReason(
			failureClass,
			resolveRef.Registry,
		)
}

// serviceForensics builds the update/rollback forensic panel (§7.3.1). Decision is derived
// from the image-freshness updateState (registry digest checks, same as the top-level
// serviceJSON.Decision); UpdateState/UpdateMsg/LastStart/LastEnd/Rollback/RollbackPhase are
// Docker's own Swarm rollout state, agent-collected into svc.UpdateState etc. — a distinct
// signal from image freshness.
func serviceForensics(
	svc *db.Service,
	chk *db.ImageCheck,
	updateState string,
	failures []failureJSON,
) *forensicsJSON {
	foren := &forensicsJSON{
		DeclaredRef: svc.ImageRef,
		Failures:    failures,
	}

	if svc.ImageDigest.Valid {
		foren.ResolvedDigest = svc.ImageDigest.String
	}

	if updateState != "" {
		rsn := ""
		if chk != nil && chk.FailureDetail.Valid {
			rsn = chk.FailureDetail.String
		}

		dec := string(imagecheck.DecisionForState(updateState, rsn))
		foren.Decision = &dec
	}

	applySwarmUpdateStatus(foren, svc)

	return foren
}

// applySwarmUpdateStatus fills the Docker-native rollout fields of a forensic panel —
// UpdateState/UpdateMsg/LastStart/LastEnd/Rollback/RollbackPhase/PreviousImage — from the
// agent-collected swarm.Service.UpdateStatus / PreviousSpec columns. Split out of
// serviceForensics to keep that function's complexity within the project's gocyclo budget.
func applySwarmUpdateStatus(foren *forensicsJSON, svc *db.Service) {
	if svc.PreviousImage.Valid && svc.PreviousImage.String != "" {
		prev := svc.PreviousImage.String
		foren.PreviousImage = &prev
	}

	if svc.UpdateState.Valid && svc.UpdateState.String != "" {
		swarmState := svc.UpdateState.String
		foren.UpdateState = &swarmState
		foren.Rollback = strings.HasPrefix(swarmState, rollbackStatePrefix)

		if foren.Rollback {
			phase := strings.TrimPrefix(swarmState, rollbackStatePrefix)
			foren.RollbackPhase = &phase
		}
	}

	if svc.UpdateMsg.Valid && svc.UpdateMsg.String != "" {
		msg := svc.UpdateMsg.String
		foren.UpdateMsg = &msg
	}

	if svc.UpdateStartedAt.Valid && svc.UpdateStartedAt.String != "" {
		start := svc.UpdateStartedAt.String
		foren.LastStart = &start
	}

	if svc.UpdateCompletedAt.Valid && svc.UpdateCompletedAt.String != "" {
		end := svc.UpdateCompletedAt.String
		foren.LastEnd = &end
	}
}

// serviceFlags computes the runtime drift condition badges for a service (see
// docs/design_system/components/badges.md — the fixed five-key vocabulary).
// orphaned-compose-container never applies here: the services table holds Swarm
// services only, which never carry Compose project labels.
func serviceFlags(
	row *db.Service,
	foren *forensicsJSON,
	updateState string,
	lookups forensicLookups,
) []string {
	var flags []string

	if updateState == imagecheck.StateUpdateAvailable {
		flags = append(flags, "image-digest-drift")
	}

	if foren.Rollback {
		flags = append(flags, "rollback-detected")
	}

	var lblMap map[string]string

	if row.Labels.Valid {
		_ = json.Unmarshal([]byte(row.Labels.String), &lblMap)
	}

	if !labels.Read(lblMap, labels.Defaults{}).Managed {
		flags = append(flags, "unmanaged-resource")
	}

	if serviceAgentOffline(row, lookups) {
		flags = append(flags, "agent-offline")
	}

	return flags
}

// serviceAgentOffline reports whether any node currently running a task for this service has
// an offline agent. row.AgentID is the collector/reporting agent for the inventory snapshot —
// often a manager node — not the node(s) actually executing the service's tasks, so it cannot
// be used directly here.
func serviceAgentOffline(row *db.Service, lookups forensicLookups) bool {
	for _, nodeID := range lookups.serviceNodeIDs[row.ServiceID] {
		agentID, ok := lookups.nodeAgentByID[nodeID]
		if !ok {
			continue
		}

		if lookups.agentStatusByID[agentID] == "offline" {
			return true
		}
	}

	return false
}

// taskFailures returns the most recent failed/rejected tasks for a service, with node IDs
// resolved to hostnames where known.
func taskFailures(serviceID string, lookups forensicLookups) []failureJSON {
	tasks := lookups.failedTasksByService[serviceID]
	if len(tasks) == 0 {
		return nil
	}

	failures := make([]failureJSON, 0, len(tasks))

	for idx := range tasks {
		task := &tasks[idx]

		node := ""
		if task.NodeID.Valid {
			node = task.NodeID.String
			if hostname, known := lookups.nodeHostnames[node]; known {
				node = hostname
			}
		}

		reason := ""
		if task.Error.Valid {
			reason = task.Error.String
		}

		failures = append(failures, failureJSON{
			Task:   task.TaskID,
			Node:   node,
			Reason: reason,
		})
	}

	return failures
}

func refreshRunDecision(outcome string) string {
	switch outcome {
	case outcomeApplied:
		return string(imagecheck.DecisionApplied)
	case outcomeFailed:
		return string(imagecheck.DecisionUnknown)
	default: // skipped
		return string(imagecheck.DecisionSkipped)
	}
}

func refreshRunToJSON(run *db.ImageUpdateHistory) refreshRunJSON {
	rec := refreshRunJSON{
		ID:        run.ID,
		ServiceID: run.ServiceID,
		ImageRef:  run.ImageRef,
		Outcome:   run.Outcome,
		Decision:  refreshRunDecision(run.Outcome),
		Actor:     run.Actor,
		StartedAt: formatUnixSec(run.StartedAt),
	}

	if run.OldDigest.Valid {
		rec.OldDigest = &run.OldDigest.String
	}

	if run.NewDigest.Valid {
		rec.NewDigest = &run.NewDigest.String
	}

	if run.FailureClass.Valid {
		rec.FailureClass = &run.FailureClass.String
	}

	if run.FailureDetail.Valid {
		rec.FailureDetail = &run.FailureDetail.String
	}

	if run.FinishedAt.Valid {
		ts := formatUnixSec(run.FinishedAt.Int64)
		rec.FinishedAt = &ts
	}

	return rec
}

func formatUnixSec(unixSec int64) string {
	return time.Unix(unixSec, 0).UTC().Format(time.RFC3339)
}
