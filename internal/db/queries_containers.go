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

package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/leinardi/runhold/internal/db/sqlcgen"
)

// UpsertContainerParams holds the parameters for UpsertContainer.
type UpsertContainerParams struct {
	ContainerID    string
	AgentID        sql.NullString
	NodeID         sql.NullString
	Name           string
	ImageRef       string
	ImageID        sql.NullString
	ImageDigest    sql.NullString // repo digest reported by the agent, e.g. nginx@sha256:...
	Status         string
	HealthStatus   sql.NullString
	RestartCount   int64
	Ports          sql.NullString // JSON array
	Labels         sql.NullString // JSON object
	ComposeProject sql.NullString
	ComposeService sql.NullString
	SwarmTaskID    sql.NullString
	SwarmServiceID sql.NullString
	CreatedAt      sql.NullString // RFC 3339 UTC
	StartedAt      sql.NullString // RFC 3339 UTC
	FinishedAt     sql.NullString // RFC 3339 UTC
	CollectedAt    string         // RFC 3339 UTC

	// NetworksJson and MountsJson are JSON arrays of identity-only references (see
	// wire.ObjectRef / wire.MountRef) -- the live-attachment evidence the v0.6 consumer
	// projection answers "what is using this network / this volume" from. PlatformOs and
	// PlatformArch are this container's own platform, not its node's.
	//
	// All four are NULL-preserving on update (COALESCE in queries/containers.sql): an agent that
	// predates v0.6 Phase 2.1 leaves them unset, and its snapshot must not erase what a 2.1 agent
	// already reported for the same container mid-rolling-upgrade. An agent that does report them
	// always sends a value -- "[]" when nothing is attached -- so a genuine change to "nothing"
	// still lands.
	NetworksJSON sql.NullString
	MountsJSON   sql.NullString
	PlatformOS   sql.NullString
	PlatformArch sql.NullString

	// RepoDigestsJSON is a JSON array of every repo digest the image inspect reported, NULL when
	// there were none. Overwritten on update, not COALESCEd, like ImageDigest: both come from the
	// same inspect, so a list that is gone now must not survive from an earlier reading.
	RepoDigestsJSON sql.NullString

	// ExitCode, OOMKilled (0/1) and Error are overwritten on update: the caller decides what a
	// snapshot that could not read them carries (inventorystore.ContainerRunState).
	ExitCode  sql.NullInt64
	OOMKilled sql.NullInt64
	Error     sql.NullString
}

// UpsertContainer inserts or updates a container row identified by container_id.
func (qrs *Queries) UpsertContainer(ctx context.Context, params *UpsertContainerParams) error {
	err := qrs.generated.UpsertContainer(ctx, sqlcgen.UpsertContainerParams{
		ContainerID:     params.ContainerID,
		AgentID:         params.AgentID,
		NodeID:          params.NodeID,
		Name:            params.Name,
		ImageRef:        params.ImageRef,
		ImageID:         params.ImageID,
		ImageDigest:     params.ImageDigest,
		Status:          params.Status,
		HealthStatus:    params.HealthStatus,
		RestartCount:    params.RestartCount,
		Ports:           params.Ports,
		Labels:          params.Labels,
		ComposeProject:  params.ComposeProject,
		ComposeService:  params.ComposeService,
		SwarmTaskID:     params.SwarmTaskID,
		SwarmServiceID:  params.SwarmServiceID,
		CreatedAt:       params.CreatedAt,
		StartedAt:       params.StartedAt,
		FinishedAt:      params.FinishedAt,
		CollectedAt:     params.CollectedAt,
		NetworksJson:    params.NetworksJSON,
		MountsJson:      params.MountsJSON,
		PlatformOs:      params.PlatformOS,
		PlatformArch:    params.PlatformArch,
		RepoDigestsJson: params.RepoDigestsJSON,
		ExitCode:        params.ExitCode,
		OomKilled:       params.OOMKilled,
		Error:           params.Error,
	})
	if err != nil {
		return fmt.Errorf("upsert container %q: %w", params.ContainerID, err)
	}

	return nil
}

// GetContainerByID returns the container with the given ID, or sql.ErrNoRows if not found.
func (qrs *Queries) GetContainerByID(ctx context.Context, containerID string) (*Container, error) {
	row, err := qrs.generated.GetContainerByID(ctx, containerID)
	if err != nil {
		return nil, fmt.Errorf("get container %q: %w", containerID, err)
	}

	c := containerFromRow(&row)

	return &c, nil
}

// ListContainers returns all containers ordered by name ascending.
func (qrs *Queries) ListContainers(ctx context.Context) ([]Container, error) {
	rows, err := qrs.generated.ListContainers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}

	containers := make([]Container, 0, len(rows))

	for idx := range rows {
		containers = append(containers, containerFromRow(&rows[idx]))
	}

	return containers, nil
}

// ListContainersByAgent returns containers owned by the given agent.
func (qrs *Queries) ListContainersByAgent(
	ctx context.Context,
	agentID string,
) ([]Container, error) {
	rows, err := qrs.generated.ListContainersByAgent(
		ctx,
		sql.NullString{String: agentID, Valid: true},
	)
	if err != nil {
		return nil, fmt.Errorf("list containers by agent %q: %w", agentID, err)
	}

	containers := make([]Container, 0, len(rows))

	for idx := range rows {
		containers = append(containers, containerFromRow(&rows[idx]))
	}

	return containers, nil
}

// ListContainersByNode returns containers on the given node.
func (qrs *Queries) ListContainersByNode(ctx context.Context, nodeID string) ([]Container, error) {
	rows, err := qrs.generated.ListContainersByNode(
		ctx,
		sql.NullString{String: nodeID, Valid: true},
	)
	if err != nil {
		return nil, fmt.Errorf("list containers by node %q: %w", nodeID, err)
	}

	containers := make([]Container, 0, len(rows))

	for idx := range rows {
		containers = append(containers, containerFromRow(&rows[idx]))
	}

	return containers, nil
}

// ListContainersByStatus returns containers with the given status.
func (qrs *Queries) ListContainersByStatus(
	ctx context.Context,
	status string,
) ([]Container, error) {
	rows, err := qrs.generated.ListContainersByStatus(ctx, status)
	if err != nil {
		return nil, fmt.Errorf("list containers by status %q: %w", status, err)
	}

	containers := make([]Container, 0, len(rows))

	for idx := range rows {
		containers = append(containers, containerFromRow(&rows[idx]))
	}

	return containers, nil
}

// ListContainersBySwarmService returns containers belonging to the given Swarm service.
func (qrs *Queries) ListContainersBySwarmService(
	ctx context.Context,
	swarmServiceID string,
) ([]Container, error) {
	rows, err := qrs.generated.ListContainersBySwarmService(
		ctx,
		sql.NullString{String: swarmServiceID, Valid: true},
	)
	if err != nil {
		return nil, fmt.Errorf("list containers by swarm service %q: %w", swarmServiceID, err)
	}

	containers := make([]Container, 0, len(rows))

	for idx := range rows {
		containers = append(containers, containerFromRow(&rows[idx]))
	}

	return containers, nil
}

// DeleteContainerByID removes the container row with the given id.
func (qrs *Queries) DeleteContainerByID(ctx context.Context, containerID string) error {
	err := qrs.generated.DeleteContainerByID(ctx, containerID)
	if err != nil {
		return fmt.Errorf("delete container %q: %w", containerID, err)
	}

	return nil
}

// PruneContainersNotIn removes container rows for the given agent whose
// container_id is not in the provided set. If keep is empty, all containers
// for the agent are removed.
func (qrs *Queries) PruneContainersNotIn(ctx context.Context, agentID string, keep []string) error {
	return qrs.pruneByAgentNotIn(ctx, "containers", "container_id", agentID, keep)
}

// containerFromRow maps sqlcgen's generated row to Container.
//
// maps a distinct, unrelated struct (Node)
//

func containerFromRow(row *sqlcgen.Container) Container {
	return Container{
		ID:             row.ID,
		ContainerID:    row.ContainerID,
		AgentID:        row.AgentID,
		NodeID:         row.NodeID,
		Name:           row.Name,
		ImageRef:       row.ImageRef,
		ImageID:        row.ImageID,
		ImageDigest:    row.ImageDigest,
		Status:         row.Status,
		HealthStatus:   row.HealthStatus,
		RestartCount:   row.RestartCount,
		Ports:          row.Ports,
		Labels:         row.Labels,
		ComposeProject: row.ComposeProject,
		ComposeService: row.ComposeService,
		SwarmTaskID:    row.SwarmTaskID,
		SwarmServiceID: row.SwarmServiceID,
		CreatedAt:      row.CreatedAt,
		StartedAt:      row.StartedAt,
		FinishedAt:     row.FinishedAt,
		CollectedAt:    row.CollectedAt,
		NetworksJSON:   row.NetworksJson,
		MountsJSON:     row.MountsJson,
		PlatformOS:     row.PlatformOs,
		PlatformArch:   row.PlatformArch,
		// Derived by the upsert, never supplied: see queries/containers.sql.
		RestartCountChangedAt: row.RestartCountChangedAt,
		RepoDigestsJSON:       row.RepoDigestsJson,
		ExitCode:              row.ExitCode,
		OOMKilled:             row.OomKilled,
		Error:                 row.Error,
	}
}

// CountContainersByNode returns how many containers the inventory holds on each node, keyed by
// node id. A node with none is absent rather than zero; callers treat absence as zero.
func (qrs *Queries) CountContainersByNode(ctx context.Context) (map[string]int64, error) {
	rows, err := qrs.generated.CountContainersByNode(ctx)
	if err != nil {
		return nil, fmt.Errorf("count containers by node: %w", err)
	}

	counts := make(map[string]int64, len(rows))
	for idx := range rows {
		counts[rows[idx].NodeID.String] = rows[idx].ContainerCount
	}

	return counts, nil
}
