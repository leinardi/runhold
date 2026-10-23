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

// Package containers implements HTTP handlers for /api/containers.
package containers

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/runtimestats"
)

const contentTypeJSON = "application/json"

type containerJSON struct {
	ContainerID    string           `json:"containerId"`
	AgentID        *string          `json:"agentId"`
	NodeID         *string          `json:"nodeId"`
	Name           string           `json:"name"`
	ImageRef       string           `json:"imageRef"`
	ImageID        *string          `json:"imageId"`
	ImageDigest    *string          `json:"imageDigest,omitempty"`
	Status         string           `json:"status"`
	HealthStatus   *string          `json:"healthStatus"`
	RestartCount   int64            `json:"restartCount"`
	Ports          *json.RawMessage `json:"ports"`
	Labels         *json.RawMessage `json:"labels"`
	ComposeProject *string          `json:"composeProject"`
	ComposeService *string          `json:"composeService"`
	SwarmTaskID    *string          `json:"taskId"`
	SwarmServiceID *string          `json:"serviceId"`
	CreatedAt      *string          `json:"createdAt"`
	StartedAt      *string          `json:"startedAt"`
	FinishedAt     *string          `json:"finishedAt"`
	ExitCode       *int64           `json:"exitCode"`
	OOMKilled      *bool            `json:"oomKilled"`
	Error          *string          `json:"error"`
	// TaskState and TaskDesiredState are the Swarm task's, for a task container whose task row is
	// known: an exited task container reads differently when Swarm replaced it than when it failed.
	TaskState        *string  `json:"taskState"`
	TaskDesiredState *string  `json:"taskDesiredState"`
	CollectedAt      string   `json:"collectedAt"`
	Flags            []string `json:"flags,omitempty"`
	// RepoDigests and Platform come from the inventory row, filled from the image inspect the agent
	// already makes for every container list; the container page shows them without a new call.
	RepoDigests []string `json:"repoDigests"`
	Platform    *string  `json:"platform"`
}

// Handler provides HTTP handlers for /api/containers.
type Handler struct {
	dispatcher *dispatcher.Dispatcher
	queries    *db.Queries
	sampler    *runtimestats.Sampler
	// auditor records the prune.protect_override event a manual removal must leave behind when an
	// admin overrides the protect label. The action's own audit event comes from the dispatcher.
	auditor audit.Auditor
	// projector supplies the declared Compose project model that orphan classification rests on.
	// Nil is valid and means there is no declaration authority at all, which suppresses the
	// orphaned-compose-container flag entirely — the same answer every unprovable case gives.
	projector *consumers.Projector
}

// New returns a Handler.
func New(
	queries *db.Queries,
	disp *dispatcher.Dispatcher,
	auditor audit.Auditor,
	projector *consumers.Projector,
) *Handler {
	return &Handler{
		queries:    queries,
		dispatcher: disp,
		sampler:    runtimestats.New(disp),
		auditor:    auditor,
		projector:  projector,
	}
}

// List handles GET /api/containers.
// Query params: agent_id, node_id, service_id, status, compose_project, compose_service, limit,
// offset.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	query := req.URL.Query()
	agentID := firstParam(query, "agent_id", "agentId")
	nodeID := firstParam(query, "node_id", "nodeId")
	serviceID := firstParam(query, "service_id", "serviceId")
	status := query.Get("status")

	rows, err := hdl.fetchContainers(req, agentID, nodeID, serviceID, status)
	if err != nil {
		apierr.WriteInternal(resp, "list containers", err)

		return
	}

	// The Compose labels narrow whatever the row source returned, because a Compose service is
	// (agent, project, service) and no single one of those is a row source of its own. Applied
	// before pagination, so total counts the matches rather than the page.
	rows = filterCompose(rows, query.Get("compose_project"), query.Get("compose_service"))

	lookups, lookupsErr := hdl.loadContainerLookups(req.Context())
	if lookupsErr != nil {
		apierr.WriteInternal(resp, "list container flag lookups", lookupsErr)

		return
	}

	apierr.RespondPage(
		resp,
		req,
		"encode containers list",
		rows,
		func(row *db.Container) containerJSON {
			return containerToJSON(row, lookups)
		},
	)
}

// Get handles GET /api/containers/{id}.
func (hdl *Handler) Get(resp http.ResponseWriter, req *http.Request) {
	containerID := chi.URLParam(req, "id")

	row, err := hdl.queries.GetContainerByID(req.Context(), containerID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get container", err)

		return
	}

	lookups, lookupsErr := hdl.loadContainerLookups(req.Context())
	if lookupsErr != nil {
		apierr.WriteInternal(resp, "get container flag lookups", lookupsErr)

		return
	}

	apierr.WriteJSON(resp, "encode container", containerToJSON(row, lookups))
}

func (hdl *Handler) fetchContainers(
	req *http.Request,
	agentID, nodeID, serviceID, status string,
) ([]db.Container, error) {
	ctx := req.Context()

	var (
		rows []db.Container
		err  error
	)

	switch {
	case agentID != "":
		rows, err = hdl.queries.ListContainersByAgent(ctx, agentID)
	case nodeID != "":
		rows, err = hdl.queries.ListContainersByNode(ctx, nodeID)
	case serviceID != "":
		rows, err = hdl.queries.ListContainersBySwarmService(ctx, serviceID)
	case status != "":
		rows, err = hdl.queries.ListContainersByStatus(ctx, status)
	default:
		rows, err = hdl.queries.ListContainers(ctx)
	}

	if err != nil {
		return nil, fmt.Errorf("fetch containers: %w", err)
	}

	return rows, nil
}

// firstParam reads the first of several spellings that is present.
//
// The shipped clients send snake_case while the OpenAPI document has always declared camelCase, so
// a client generated from the spec sent filters this handler ignored and got the whole inventory
// back — a wrong answer that looks like a complete one. Both are accepted rather than either being
// renamed, because renaming breaks whichever half of the callers uses the other spelling.
func firstParam(query url.Values, names ...string) string {
	for _, name := range names {
		if value := query.Get(name); value != "" {
			return value
		}
	}

	return ""
}

// filterCompose narrows rows to a Compose project and/or service. An empty filter matches
// everything; a container with no Compose labels matches neither.
func filterCompose(rows []db.Container, project, service string) []db.Container {
	if project == "" && service == "" {
		return rows
	}

	result := make([]db.Container, 0, len(rows))

	for idx := range rows {
		row := &rows[idx]

		if project != "" && row.ComposeProject.String != project {
			continue
		}

		if service != "" && row.ComposeService.String != service {
			continue
		}

		result = append(result, *row)
	}

	return result
}

func containerToJSON(row *db.Container, lookups containerLookups) containerJSON {
	rec := containerJSON{
		ContainerID:  row.ContainerID,
		Name:         row.Name,
		ImageRef:     row.ImageRef,
		Status:       row.Status,
		RestartCount: row.RestartCount,
		CollectedAt:  row.CollectedAt,
	}

	if row.AgentID.Valid {
		rec.AgentID = &row.AgentID.String
	}

	if row.NodeID.Valid {
		rec.NodeID = &row.NodeID.String
	}

	if row.ImageID.Valid {
		rec.ImageID = &row.ImageID.String
	}

	// Bare, the form every other digest the API serves takes: the row keeps the repo digest the
	// agent picked from RepoDigests, whose repository the repoDigests list already names.
	if row.ImageDigest.Valid {
		rec.ImageDigest = new(image.DigestOf(row.ImageDigest.String))
	}

	if row.HealthStatus.Valid {
		rec.HealthStatus = &row.HealthStatus.String
	}

	if row.Ports.Valid {
		raw := json.RawMessage(row.Ports.String)
		rec.Ports = &raw
	}

	if row.Labels.Valid {
		raw := json.RawMessage(row.Labels.String)
		rec.Labels = &raw
	}

	if row.ComposeProject.Valid {
		rec.ComposeProject = &row.ComposeProject.String
	}

	if row.ComposeService.Valid {
		rec.ComposeService = &row.ComposeService.String
	}

	if row.SwarmTaskID.Valid {
		rec.SwarmTaskID = &row.SwarmTaskID.String

		task, known := lookups.taskStates[row.SwarmTaskID.String]
		if known {
			rec.TaskState = &task.Current
			rec.TaskDesiredState = &task.Desired
		}
	}

	if row.SwarmServiceID.Valid {
		rec.SwarmServiceID = &row.SwarmServiceID.String
	}

	if row.CreatedAt.Valid {
		rec.CreatedAt = &row.CreatedAt.String
	}

	applyRunState(&rec, row)

	rec.Flags = containerFlags(row, lookups)
	rec.RepoDigests = storedRepoDigests(row)
	rec.Platform = containerPlatform(row)

	return rec
}

// applyRunState copies the container's run-state record — its last start and stop, exit code, OOM
// kill and engine error — leaving each one null where the row holds no reading.
func applyRunState(rec *containerJSON, row *db.Container) {
	if row.StartedAt.Valid {
		rec.StartedAt = &row.StartedAt.String
	}

	if row.FinishedAt.Valid {
		rec.FinishedAt = &row.FinishedAt.String
	}

	if row.ExitCode.Valid {
		rec.ExitCode = &row.ExitCode.Int64
	}

	if row.OOMKilled.Valid {
		rec.OOMKilled = new(row.OOMKilled.Int64 != 0)
	}

	if row.Error.Valid {
		rec.Error = &row.Error.String
	}
}

// containerLookups holds cross-container/agent state used to compute drift condition flags.
type containerLookups struct {
	agentStatusByID map[string]string
	// composeAuthority is what each node's configured Compose projects declare, and it is the only
	// thing that can settle whether a Compose container is an orphan. Nil when no declaration
	// authority is available, which suppresses the flag rather than falling back to a guess.
	composeAuthority *consumers.ComposeAuthority
	// serviceLabels is each Swarm service's label blob by service id. runhold.managed is declared on
	// the service spec, not on the task containers Swarm creates from it, so a task container's
	// managed reading is its service's.
	serviceLabels map[string]sql.NullString
	// taskStates is each Swarm task's current and desired state by task id.
	taskStates map[string]db.TaskState
}

// loadContainerLookups builds the lookups needed by containerFlags.
func (hdl *Handler) loadContainerLookups(ctx context.Context) (containerLookups, error) {
	agents, err := hdl.queries.ListAgents(ctx)
	if err != nil {
		return containerLookups{}, fmt.Errorf("list agents: %w", err)
	}

	agentStatusByID := make(map[string]string, len(agents))
	for idx := range agents {
		agentStatusByID[agents[idx].AgentID] = agents[idx].Status
	}

	serviceLabels, err := hdl.queries.ServiceLabelsByID(ctx)
	if err != nil {
		return containerLookups{}, fmt.Errorf("list service labels: %w", err)
	}

	taskStates, err := hdl.queries.TaskStatesByID(ctx)
	if err != nil {
		return containerLookups{}, fmt.Errorf("list task states: %w", err)
	}

	lookups := containerLookups{
		agentStatusByID: agentStatusByID,
		serviceLabels:   serviceLabels,
		taskStates:      taskStates,
	}

	if hdl.projector == nil {
		return lookups, nil
	}

	lookups.composeAuthority, err = hdl.projector.ComposeAuthority(ctx)
	if err != nil {
		return containerLookups{}, fmt.Errorf("load compose project authority: %w", err)
	}

	return lookups, nil
}

// isOrphanedComposeContainer reports whether a container is a leftover from a Compose project.
//
// The rule is the declared project model and nothing else: the container's project must be
// configured on the node it runs on, that node's declarations must be current, and the project must
// no longer declare the container's service. See consumers.ComposeAuthority for every case that
// answers false, and why each one is a case Runhold cannot prove rather than one it decided against.
//
// What this replaced is worth remembering, because it is the failure this badge invites: the v0.5
// rule was "no member of this project is running", which reported a deliberately stopped project —
// `docker compose stop`, a project brought down for maintenance — as entirely orphaned, and did it
// for every one of its containers at once. A container's own state says nothing about whether its
// project still wants it.
func isOrphanedComposeContainer(row *db.Container, lookups containerLookups) bool {
	return lookups.composeAuthority.OrphanedComposeContainer(
		row.AgentID.String,
		row.ComposeProject.String,
		row.ComposeService.String,
	)
}

// managedLabels is the label blob that decides whether a container is managed: its Swarm service's
// when the service row is known, its own otherwise — a standalone or Compose container, or a task
// container whose service row has already gone.
func managedLabels(row *db.Container, lookups containerLookups) sql.NullString {
	if row.SwarmServiceID.Valid {
		serviceLabels, ok := lookups.serviceLabels[row.SwarmServiceID.String]
		if ok {
			return serviceLabels
		}
	}

	return row.Labels
}

// containerFlags computes the runtime drift condition badges for a container (see
// docs/design_system/components/badges.md — the fixed five-key vocabulary).
// image-digest-drift and rollback-detected never apply here: per-container update tracking
// belongs to the owning Swarm service, not the container record.
func containerFlags(row *db.Container, lookups containerLookups) []string {
	var flags []string

	if !labels.Read(labels.DecodeNullJSON(managedLabels(row, lookups)), labels.Defaults{}).Managed {
		flags = append(flags, "unmanaged-resource")
	}

	if isOrphanedComposeContainer(row, lookups) {
		flags = append(flags, "orphaned-compose-container")
	}

	if row.AgentID.Valid && lookups.agentStatusByID[row.AgentID.String] == "offline" {
		flags = append(flags, "agent-offline")
	}

	return flags
}
