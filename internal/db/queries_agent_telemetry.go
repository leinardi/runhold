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

// UpsertAgentTelemetryParams holds one host reading from one agent.
//
// The byte fields are nullable because a reading that could not be taken is not zero bytes: an
// agent that cannot see Docker's data root has no total and no used, and reporting 0 would render
// as a disk that is entirely full or entirely empty depending on which field was read.
type UpsertAgentTelemetryParams struct {
	AgentID       string
	DiskAvailable bool
	// DockerRootDir is the path the reading was taken at, empty when there was none to take it at.
	// Kept even when DiskAvailable is false, because "could not read /var/lib/docker" is a more
	// useful answer to an operator than "could not read".
	DockerRootDir              string
	DiskTotalBytes             sql.NullInt64
	DiskUsedBytes              sql.NullInt64
	ReclaimableBytes           sql.NullInt64
	ImagesReclaimableBytes     sql.NullInt64
	ContainersReclaimableBytes sql.NullInt64
	VolumesReclaimableBytes    sql.NullInt64
	BuildCacheReclaimableBytes sql.NullInt64
	CollectedAt                string // RFC 3339 UTC
}

// UpsertAgentTelemetry replaces this agent's current host reading — see migration 038. There is one
// row per agent by design: this is the latest reading, not a series.
func (qrs *Queries) UpsertAgentTelemetry(
	ctx context.Context,
	params *UpsertAgentTelemetryParams,
) error {
	available := int64(0)
	if params.DiskAvailable {
		available = 1
	}

	err := qrs.generated.UpsertAgentTelemetry(ctx, sqlcgen.UpsertAgentTelemetryParams{
		AgentID:                    params.AgentID,
		DiskAvailable:              available,
		DockerRootDir:              params.DockerRootDir,
		DiskTotalBytes:             params.DiskTotalBytes,
		DiskUsedBytes:              params.DiskUsedBytes,
		ReclaimableBytes:           params.ReclaimableBytes,
		ImagesReclaimableBytes:     params.ImagesReclaimableBytes,
		ContainersReclaimableBytes: params.ContainersReclaimableBytes,
		VolumesReclaimableBytes:    params.VolumesReclaimableBytes,
		BuildCacheReclaimableBytes: params.BuildCacheReclaimableBytes,
		CollectedAt:                params.CollectedAt,
	})
	if err != nil {
		return fmt.Errorf("upsert agent telemetry %q: %w", params.AgentID, err)
	}

	return nil
}

// GetAgentTelemetry returns one agent's current reading. sql.ErrNoRows means this agent has never
// reported one, which is a different fact from a reading it could not take.
func (qrs *Queries) GetAgentTelemetry(ctx context.Context, agentID string) (AgentTelemetry, error) {
	row, err := qrs.generated.GetAgentTelemetry(ctx, agentID)
	if err != nil {
		return AgentTelemetry{}, fmt.Errorf("get agent telemetry %q: %w", agentID, err)
	}

	return agentTelemetryFromRow(&row), nil
}

// ListAgentTelemetry returns the current reading for every agent that has reported one. An agent
// with no row has never reported, which is a different fact from one whose reading was unavailable.
func (qrs *Queries) ListAgentTelemetry(ctx context.Context) ([]AgentTelemetry, error) {
	rows, err := qrs.generated.ListAgentTelemetry(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agent telemetry: %w", err)
	}

	telemetry := make([]AgentTelemetry, 0, len(rows))

	for idx := range rows {
		telemetry = append(telemetry, agentTelemetryFromRow(&rows[idx]))
	}

	return telemetry, nil
}

func agentTelemetryFromRow(row *sqlcgen.AgentTelemetry) AgentTelemetry {
	return AgentTelemetry{
		AgentID:                    row.AgentID,
		DiskAvailable:              row.DiskAvailable != 0,
		DockerRootDir:              row.DockerRootDir,
		DiskTotalBytes:             row.DiskTotalBytes,
		DiskUsedBytes:              row.DiskUsedBytes,
		ReclaimableBytes:           row.ReclaimableBytes,
		ImagesReclaimableBytes:     row.ImagesReclaimableBytes,
		ContainersReclaimableBytes: row.ContainersReclaimableBytes,
		VolumesReclaimableBytes:    row.VolumesReclaimableBytes,
		BuildCacheReclaimableBytes: row.BuildCacheReclaimableBytes,
		CollectedAt:                row.CollectedAt,
	}
}
