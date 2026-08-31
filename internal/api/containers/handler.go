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
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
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
	SwarmTaskID    *string          `json:"swarmTaskId"`
	SwarmServiceID *string          `json:"swarmServiceId"`
	CreatedAt      *string          `json:"createdAt"`
	StartedAt      *string          `json:"startedAt"`
	FinishedAt     *string          `json:"finishedAt"`
	CollectedAt    string           `json:"collectedAt"`
	Flags          []string         `json:"flags,omitempty"`
}

type containerListResponse struct {
	Items []containerJSON `json:"items"`
	Total int             `json:"total"`
}

// Handler provides HTTP handlers for /api/containers.
type Handler struct {
	dispatcher *dispatcher.Dispatcher
	queries    *db.Queries
	sampler    *runtimestats.Sampler
	// auditor records the prune.protect_override event a manual removal must leave behind when an
	// admin overrides the protect label. The action's own audit event comes from the dispatcher.
	auditor audit.Auditor
}

// New returns a Handler.
func New(queries *db.Queries, disp *dispatcher.Dispatcher, auditor audit.Auditor) *Handler {
	return &Handler{
		queries:    queries,
		dispatcher: disp,
		sampler:    runtimestats.New(disp),
		auditor:    auditor,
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
	limit, offset := apierr.ParsePagination(req)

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

	total := len(rows)
	page := apierr.Paginate(rows, offset, limit)

	items := make([]containerJSON, 0, len(page))
	for idx := range page {
		items = append(items, containerToJSON(&page[idx], lookups))
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(containerListResponse{Items: items, Total: total})
	if encErr != nil {
		apierr.WriteInternal(resp, "encode containers list", encErr)
	}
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

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(containerToJSON(row, lookups))
	if encErr != nil {
		apierr.WriteInternal(resp, "encode container", encErr)
	}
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

	if row.ImageDigest.Valid {
		rec.ImageDigest = &row.ImageDigest.String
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
	}

	if row.SwarmServiceID.Valid {
		rec.SwarmServiceID = &row.SwarmServiceID.String
	}

	if row.CreatedAt.Valid {
		rec.CreatedAt = &row.CreatedAt.String
	}

	if row.StartedAt.Valid {
		rec.StartedAt = &row.StartedAt.String
	}

	if row.FinishedAt.Valid {
		rec.FinishedAt = &row.FinishedAt.String
	}

	rec.Flags = containerFlags(row, lookups)

	return rec
}

// containerLookups holds cross-container/agent state used to compute drift condition flags.
// composeProjectKey identifies one Compose project on one node.
//
// A project name alone is not an identity: two agents each running a project called "media" are
// running two unrelated projects, and keying by name lets one node's running container vouch for
// another node's stopped one — or, worse, mark it orphaned because a same-named project elsewhere
// happens to be down.
type composeProjectKey struct {
	agentID string
	project string
}

type containerLookups struct {
	agentStatusByID map[string]string
	// composeProjectMembers counts how many containers each (agent, project) has, which is all
	// Runhold can honestly say about a project without the configured Compose model.
	composeProjectMembers map[composeProjectKey]int
}

// loadContainerLookups builds the lookups needed by containerFlags. It always scans the full
// container inventory (not the filtered/paginated result set) so orphaned-compose-container is
// judged against every container sharing a Compose project, not just the current page.
func (hdl *Handler) loadContainerLookups(ctx context.Context) (containerLookups, error) {
	agents, err := hdl.queries.ListAgents(ctx)
	if err != nil {
		return containerLookups{}, fmt.Errorf("list agents: %w", err)
	}

	agentStatusByID := make(map[string]string, len(agents))
	for idx := range agents {
		agentStatusByID[agents[idx].AgentID] = agents[idx].Status
	}

	allContainers, err := hdl.queries.ListContainers(ctx)
	if err != nil {
		return containerLookups{}, fmt.Errorf("list containers: %w", err)
	}

	members := make(map[composeProjectKey]int)

	for idx := range allContainers {
		cont := &allContainers[idx]
		if !cont.ComposeProject.Valid || cont.ComposeProject.String == "" {
			continue
		}

		members[composeProjectKey{
			agentID: cont.AgentID.String,
			project: cont.ComposeProject.String,
		}]++
	}

	return containerLookups{
		agentStatusByID:       agentStatusByID,
		composeProjectMembers: members,
	}, nil
}

// isOrphanedComposeContainer reports whether a container is a leftover from a Compose project.
//
// It answers false in every case Runhold cannot prove, which as of v0.6 Phase 4 is all of them.
// The shipped rule was "no member of this project is running", which called a deliberately stopped
// project — `docker compose stop`, an every-service-exited project, a project brought down for
// maintenance — entirely orphaned, and did it for every one of its containers at once. Nothing
// about a container's own state, or its siblings', distinguishes "the project was stopped on
// purpose" from "these containers outlived their project": that needs the *declared* project
// model, which arrives with the agent-side Compose configuration in Phase 6 and is optional even
// then.
//
// So the flag is suppressed rather than guessed. A missing badge understates what Runhold knows;
// a wrong one tells an operator to delete containers a deployment still owns.
//
// The (agent, project) scoping in composeProjectMembers is retained because Phase 6's real rule
// needs it: project authority is per node, since one agent's configured projects say nothing about
// another's.
//
//nolint:unparam // always false by design until 6.3 supplies project authority; see above.
func isOrphanedComposeContainer(row *db.Container, lookups containerLookups) bool {
	if !row.ComposeProject.Valid || row.ComposeProject.String == "" {
		return false
	}

	// Deliberately unused until 6.3 supplies project authority: the count proves membership, not
	// orphanhood.
	_ = lookups.composeProjectMembers[composeProjectKey{
		agentID: row.AgentID.String,
		project: row.ComposeProject.String,
	}]

	return false
}

// containerFlags computes the runtime drift condition badges for a container (see
// docs/design_system/components/badges.md — the fixed five-key vocabulary).
// image-digest-drift and rollback-detected never apply here: per-container update tracking
// belongs to the owning Swarm service, not the container record.
func containerFlags(row *db.Container, lookups containerLookups) []string {
	var flags []string

	var lblMap map[string]string

	if row.Labels.Valid {
		_ = json.Unmarshal([]byte(row.Labels.String), &lblMap)
	}

	if !labels.Read(lblMap, labels.Defaults{}).Managed {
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
