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
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/api/releaseview"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/imagestate"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/rollout"
	"github.com/leinardi/runhold/internal/runtimestats"
)

const contentTypeJSON = "application/json"

// maxForensicFailures bounds the per-service failed-task list surfaced in the forensic panel
// to the most recent entries; older failures remain visible in the Instances table.
const maxForensicFailures = 5

type serviceJSON struct {
	ServiceID       string  `json:"serviceId"`
	AgentID         *string `json:"agentId"`
	Name            string  `json:"name"`
	Mode            string  `json:"mode"`
	ReplicasDesired *int64  `json:"replicasDesired"`
	ReplicasRunning *int64  `json:"replicasRunning"`
	ImageRef        string  `json:"imageRef"`
	ImageDigest     *string `json:"imageDigest"`
	RemoteDigest    *string `json:"remoteDigest"`
	UpdateState     *string `json:"updateState,omitempty"`
	PolicySource    *string `json:"policySource,omitempty"`
	Reason          *string `json:"reason,omitempty"`
	Decision        *string `json:"decision,omitempty"`
	// Release is what release detection found for this service's image, under this service's own
	// policy. Separate from updateState, which answers whether the tag it already runs has moved.
	Release   *releaseview.ReleaseJSON `json:"release,omitempty"`
	Forensics *forensicsJSON           `json:"forensics,omitempty"`
	Stack     *string                  `json:"stack"`
	// Group and Description are runhold.group and runhold.description read out of the label blob.
	// They are already in Labels, and are lifted here so a client does not have to know the label
	// vocabulary to render the two fields the console shows; both are read-only, because the
	// declaration owns them.
	Group       *string          `json:"group,omitempty"`
	Description *string          `json:"description,omitempty"`
	Ports       *json.RawMessage `json:"ports"`
	Labels      *json.RawMessage `json:"labels"`
	Flags       []string         `json:"flags,omitempty"`
	CollectedAt string           `json:"collectedAt"`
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
	// Transitions is the rollout sequence this service passed through, newest first. The services
	// row only ever holds the current state, so without it a panel reading that row shows the last
	// step of a rollout and nothing about what led there. Populated on Get only -- see
	// loadTransitions.
	Transitions []transitionJSON `json:"transitions,omitempty"`
}

type failureJSON struct {
	Task   string `json:"task"`
	Node   string `json:"node"`
	Reason string `json:"reason"`
}

type transitionJSON struct {
	State         string  `json:"state"`
	PreviousState *string `json:"previousState,omitempty"`
	Message       *string `json:"message,omitempty"`
	OccurredAt    string  `json:"occurredAt"`
}

type serviceListResponse struct {
	Items []serviceJSON `json:"items"`
	Total int           `json:"total"`
}

type refreshRunJSON struct {
	ID string `json:"id"`
	// TargetType, TargetID and TargetName are the run's target identity, the same triple the audit
	// log uses. ServiceID is kept beside them for the targets that have one -- every existing
	// client reads it -- and is absent for a Compose workload, which has no service ID rather than
	// one worth guessing at.
	TargetType    string  `json:"targetType"`
	TargetID      string  `json:"targetId"`
	TargetName    *string `json:"targetName,omitempty"`
	ServiceID     *string `json:"serviceId,omitempty"`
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

	releasesByRef := hdl.loadReleasesByRef(req.Context())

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
			serviceToJSON(
				&page[idx],
				checksByRef,
				releasesByRef,
				lookups,
				hdl.checkerDefaults(),
			),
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

	releasesByRef := hdl.loadReleasesByRef(req.Context())

	lookups, lookupsErr := hdl.loadForensicLookups(req.Context())
	if lookupsErr != nil {
		apierr.WriteInternal(resp, "get service forensics lookups", lookupsErr)

		return
	}

	record := serviceToJSON(row, checksByRef, releasesByRef, lookups, hdl.checkerDefaults())

	// Only here, never in List: this is one query per service, and a hundred-service list would
	// answer a hundred of them for a panel only the detail page renders.
	if record.Forensics != nil {
		record.Forensics.Transitions = hdl.loadTransitions(req.Context(), serviceID)
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(record)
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

// decodeLabelMap reads a stored label blob. Malformed content yields no labels, which means the
// controller-wide defaults apply — the same answer as a service carrying none.
func decodeLabelMap(raw string) map[string]string {
	if raw == "" {
		return nil
	}

	var lblMap map[string]string

	_ = json.Unmarshal([]byte(raw), &lblMap)

	return lblMap
}

// loadReleasesByRef reads the release rows, keyed by the reference release detection answered for.
//
// A read failure yields no rows rather than an error: the release object is informational, and
// losing a service listing over it would be the wrong trade.
//
//nolint:funcorder // helper sits with loadChecksByRef, the lookup it parallels
func (hdl *Handler) loadReleasesByRef(ctx context.Context) map[string]db.ImageReleaseCheck {
	releases, err := hdl.queries.ListImageReleaseChecks(ctx)
	if err != nil {
		logger.L().Warn("list image release checks", slog.String("err", err.Error()))

		return nil
	}

	result := make(map[string]db.ImageReleaseCheck, len(releases))
	for idx := range releases {
		result[releases[idx].ImageRef] = releases[idx]
	}

	return result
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

	runs, err := hdl.queries.ListImageUpdateRunsByTarget(
		req.Context(), string(audit.TargetService), serviceID)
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

// forensicsTransitionLimit is how much rollout history the panel shows. A rollout is a handful of
// states; ten covers the one being looked at and the one before it, which is what makes "this has
// happened before" visible without turning a panel into a log.
const forensicsTransitionLimit = 10

// loadTransitions reads the recent rollout states of one service.
//
// A failure here is logged and dropped rather than failing the request: the transitions are context
// beside the current state, and refusing to render a service's detail page because its history
// could not be read would be the worse answer.
func (hdl *Handler) loadTransitions(ctx context.Context, serviceID string) []transitionJSON {
	rows, err := hdl.queries.ListServiceUpdateTransitionsByService(
		ctx,
		serviceID,
		forensicsTransitionLimit,
	)
	if err != nil {
		logger.L().Warn("list service update transitions",
			slog.String("service_id", serviceID),
			slog.String("err", err.Error()),
		)

		return nil
	}

	out := make([]transitionJSON, 0, len(rows))

	for idx := range rows {
		// A stateless transition is not a step: the hub records a row whenever the collected state
		// differs from the stored one, and Docker reporting no UpdateStatus at all makes that an
		// empty string. Rendered, it is an arrow pointing at nothing.
		if rows[idx].State == "" {
			continue
		}

		entry := transitionJSON{
			State:      rows[idx].State,
			OccurredAt: rows[idx].OccurredAt.UTC().Format(time.RFC3339),
		}

		// Empty is how the store spells "there was no previous state" (the first one observed) and
		// "Swarm said nothing" — neither is a value worth printing beside a state.
		if rows[idx].PreviousState != "" {
			previous := rows[idx].PreviousState
			entry.PreviousState = &previous
		}

		if rows[idx].Message != "" {
			message := rows[idx].Message
			entry.Message = &message
		}

		out = append(out, entry)
	}

	return out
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
	releasesByRef map[string]db.ImageReleaseCheck,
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

	applyDeclaredLabels(&rec, row, defaults)

	// image_checks is keyed by the *resolved* reference (engine.go persistCheck), not the
	// declared row.ImageRef: two services can declare the same ImageRef but resolve to different
	// images via a runhold.declared-image override, and a lookup keyed by the declared ref would
	// silently pull one service's check result (including its no-credential/anonymous state)
	// onto another's row. Recompute the same resolution the engine performed so the lookup key
	// matches what was actually persisted.
	resolvedRefStr := imagestate.ResolvedImageRef(row, defaults)
	chkPtr := imagestate.WorstCheck(checksByRef[resolvedRefStr])

	if chkPtr != nil && chkPtr.RemoteDigest.Valid && chkPtr.RemoteDigest.String != "" {
		rec.RemoteDigest = &chkPtr.RemoteDigest.String
	}

	var storedRelease *db.ImageReleaseCheck

	stored, hasRelease := releasesByRef[resolvedRefStr]
	if hasRelease {
		storedRelease = &stored
	}

	releaseRow, releaseView := serviceRelease(row, storedRelease, defaults)
	rec.Release = releaseView

	state, polSrc, rsn := imagestate.Derive(row, chkPtr, releaseRow, defaults)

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

// applyDeclaredLabels lifts runhold.group and runhold.description onto the payload, so a client
// renders the two fields the console shows without knowing the runhold.* vocabulary. Both are
// read-only: the declaration owns them, and no endpoint writes either.
//
// Absent rather than empty: a service whose declaration carries no group is not in a group named
// "", and an empty description is not a description.
func applyDeclaredLabels(rec *serviceJSON, row *db.Service, defaults labels.Defaults) {
	pol := labels.Read(decodeLabelMap(row.Labels.String), defaults)

	if pol.Group != "" {
		rec.Group = &pol.Group
	}

	if pol.Description != "" {
		rec.Description = &pol.Description
	}
}

// serviceRelease reads a service's release answer under that service's own policy: the row is
// shared by every workload running the reference, and they can disagree about whether they want
// release detection at all.
//
// A zero row means release detection has not answered for this reference, which is reported as no
// release object rather than as "nothing newer".
func serviceRelease(
	row *db.Service,
	releaseRow *db.ImageReleaseCheck,
	defaults labels.Defaults,
) (*db.ImageReleaseCheck, *releaseview.ReleaseJSON) {
	if releaseRow == nil {
		return nil, nil
	}

	pol := labels.Read(decodeLabelMap(row.Labels.String), defaults)
	view := releaseview.Build(releaseRow, pol)

	return releaseRow, &view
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

		phase, rollingBack := rollout.Phase(svc)
		foren.Rollback = rollingBack

		if rollingBack {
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

func refreshRunToJSON(run *db.ImageUpdateHistory) refreshRunJSON {
	rec := refreshRunJSON{
		ID:         run.ID,
		TargetType: run.TargetType,
		TargetID:   run.TargetID,
		ImageRef:   run.ImageRef,
		Outcome:    run.Outcome,
		Decision:   maintenance.DecisionOfOutcome(run.Outcome),
		Actor:      run.Actor,
		StartedAt:  formatUnixSec(run.StartedAt),
	}

	if run.TargetName.Valid {
		rec.TargetName = &run.TargetName.String
	}

	// Only for a target that actually has a service ID: answering with a Compose workload's ID
	// here would hand a client something it would then look up as a Swarm service.
	if run.TargetType == string(audit.TargetService) {
		rec.ServiceID = &run.TargetID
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
