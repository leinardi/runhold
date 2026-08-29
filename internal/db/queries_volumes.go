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

// UpsertVolumeParams holds the parameters for UpsertVolume.
type UpsertVolumeParams struct {
	VolumeName  string
	AgentID     sql.NullString
	Driver      string
	Scope       string
	Mountpoint  sql.NullString
	Labels      sql.NullString // JSON object
	Options     sql.NullString // JSON object
	CollectedAt string         // RFC 3339 UTC
	// FirstSeenAt is written only on insert -- the underlying query COALESCEs it, so a later
	// upsert never moves it. It records when Runhold first observed this volume, which is what
	// stops a long-lived named volume discovered only just now from being judged reclaimable
	// because "never seen in use" really means "never seen at all". See migration 029.
	FirstSeenAt sql.NullString // RFC 3339 UTC
}

// UpsertVolume inserts or updates a volume row identified by (volume_name, agent_id).
func (qrs *Queries) UpsertVolume(ctx context.Context, params *UpsertVolumeParams) error {
	err := qrs.generated.UpsertVolume(ctx, sqlcgen.UpsertVolumeParams{
		VolumeName:  params.VolumeName,
		AgentID:     params.AgentID,
		Driver:      params.Driver,
		Scope:       params.Scope,
		Mountpoint:  params.Mountpoint,
		Labels:      params.Labels,
		Options:     params.Options,
		FirstSeenAt: params.FirstSeenAt,
		CollectedAt: params.CollectedAt,
	})
	if err != nil {
		return fmt.Errorf("upsert volume %q: %w", params.VolumeName, err)
	}

	return nil
}

// GetVolumeByNameAndAgent returns the volume with the given name and agent, or sql.ErrNoRows.
func (qrs *Queries) GetVolumeByNameAndAgent(
	ctx context.Context,
	volumeName, agentID string,
) (*Volume, error) {
	row, err := qrs.generated.GetVolumeByNameAndAgent(
		ctx,
		sqlcgen.GetVolumeByNameAndAgentParams{
			VolumeName: volumeName,
			AgentID:    sql.NullString{String: agentID, Valid: agentID != ""},
		},
	)
	if err != nil {
		return nil, fmt.Errorf("get volume %q agent %q: %w", volumeName, agentID, err)
	}

	v := volumeFromRow(&row)

	return &v, nil
}

// ListVolumes returns all volumes ordered by volume_name ascending.
func (qrs *Queries) ListVolumes(ctx context.Context) ([]Volume, error) {
	rows, err := qrs.generated.ListVolumes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list volumes: %w", err)
	}

	volumes := make([]Volume, 0, len(rows))

	for idx := range rows {
		volumes = append(volumes, volumeFromRow(&rows[idx]))
	}

	return volumes, nil
}

// ListVolumesByAgent returns volumes owned by the given agent.
func (qrs *Queries) ListVolumesByAgent(ctx context.Context, agentID string) ([]Volume, error) {
	rows, err := qrs.generated.ListVolumesByAgent(ctx, sql.NullString{String: agentID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list volumes by agent %q: %w", agentID, err)
	}

	volumes := make([]Volume, 0, len(rows))

	for idx := range rows {
		volumes = append(volumes, volumeFromRow(&rows[idx]))
	}

	return volumes, nil
}

// DeleteStaleVolumes removes volume rows collected before the given RFC 3339 timestamp.
func (qrs *Queries) DeleteStaleVolumes(ctx context.Context, before string) error {
	err := qrs.generated.DeleteStaleVolumes(ctx, before)
	if err != nil {
		return fmt.Errorf("delete stale volumes: %w", err)
	}

	return nil
}

// DeleteVolumeByNameAndAgentParams holds the parameters for DeleteVolumeByNameAndAgent.
type DeleteVolumeByNameAndAgentParams struct {
	VolumeName string
	AgentID    string
}

// DeleteVolumeByNameAndAgent removes the volume row identified by name and owning agent.
func (qrs *Queries) DeleteVolumeByNameAndAgent(
	ctx context.Context,
	params *DeleteVolumeByNameAndAgentParams,
) error {
	err := qrs.generated.DeleteVolumeByNameAndAgent(ctx, sqlcgen.DeleteVolumeByNameAndAgentParams{
		VolumeName: params.VolumeName,
		AgentID:    sql.NullString{String: params.AgentID, Valid: params.AgentID != ""},
	})
	if err != nil {
		return fmt.Errorf(
			"delete volume %q for agent %q: %w",
			params.VolumeName,
			params.AgentID,
			err,
		)
	}

	return nil
}

func volumeFromRow(row *sqlcgen.Volume) Volume {
	return Volume{
		ID:          row.ID,
		VolumeName:  row.VolumeName,
		AgentID:     row.AgentID,
		Driver:      row.Driver,
		Scope:       row.Scope,
		Mountpoint:  row.Mountpoint,
		Labels:      row.Labels,
		Options:     row.Options,
		CollectedAt: row.CollectedAt,
		FirstSeenAt: row.FirstSeenAt,

		LastSeenUsedAt: row.LastSeenUsedAt,
	}
}

// PruneVolumesNotIn removes volume rows for the given agent whose volume_name
// is not in the provided set. Empty keep removes all rows for the agent.
func (qrs *Queries) PruneVolumesNotIn(ctx context.Context, agentID string, keep []string) error {
	return qrs.pruneByAgentNotIn(ctx, "volumes", "volume_name", agentID, keep)
}

// MarkVolumeUsed stamps last_seen_used_at for one node-scoped volume, recording that a container on
// that agent was observed mounting it. Together with FirstSeenAt this is what reclaim candidacy is
// judged from — see migration 029. A volume nothing is observed mounting simply keeps whatever
// value it had, since "not seen used this cycle" is not evidence about earlier cycles.
//
// usedAt must be controller observation time, not the agent's collected_at: the agent's clock is
// not trusted for a threshold that decides whether a volume may be offered for reclaim. The query
// additionally refuses to move the timestamp backwards, so a delayed or re-delivered snapshot
// cannot age a recently-mounted volume past the idle threshold.
//
// A no-op when no such row exists yet: the volume's own inventory has not landed, and the next
// cycle stamps it.
func (qrs *Queries) MarkVolumeUsed(
	ctx context.Context,
	volumeName, agentID, usedAt string,
) error {
	stamp := sql.NullString{String: usedAt, Valid: true}

	err := qrs.generated.MarkVolumeUsed(ctx, sqlcgen.MarkVolumeUsedParams{
		LastSeenUsedAt:   stamp,
		VolumeName:       volumeName,
		AgentID:          sql.NullString{String: agentID, Valid: true},
		LastSeenUsedAt_2: stamp,
	})
	if err != nil {
		return fmt.Errorf("mark volume %q used: %w", volumeName, err)
	}

	return nil
}
