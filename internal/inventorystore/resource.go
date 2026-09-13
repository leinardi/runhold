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

package inventorystore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// UpsertTask writes a Swarm task record reported by agentID.
func (st *Store) UpsertTask(ctx context.Context, agentID string, rec *wire.TaskRecord) error {
	collectedAt := rec.CollectedAt
	if collectedAt == "" {
		collectedAt = time.Now().UTC().Format(time.RFC3339)
	}

	var exitCode sql.NullInt64
	if rec.ExitCode != nil {
		exitCode = sql.NullInt64{Int64: *rec.ExitCode, Valid: true}
	}

	params := &db.UpsertTaskParams{
		TaskID:       rec.TaskID,
		ServiceID:    sql.NullString{String: rec.ServiceID, Valid: rec.ServiceID != ""},
		NodeID:       sql.NullString{String: rec.NodeID, Valid: rec.NodeID != ""},
		AgentID:      sql.NullString{String: agentID, Valid: true},
		Slot:         sql.NullInt64{Int64: rec.Slot, Valid: rec.Slot > 0},
		ImageRef:     rec.ImageRef,
		ImageDigest:  sql.NullString{String: rec.ImageDigest, Valid: rec.ImageDigest != ""},
		CurrentState: rec.CurrentState,
		DesiredState: rec.DesiredState,
		Error:        sql.NullString{String: rec.Error, Valid: rec.Error != ""},
		ExitCode:     exitCode,
		ContainerID:  sql.NullString{String: rec.ContainerID, Valid: rec.ContainerID != ""},
		CollectedAt:  collectedAt,
		Version:      rec.Version,
		CreatedAt:    sql.NullString{String: rec.CreatedAt, Valid: rec.CreatedAt != ""},
		StartedAt:    sql.NullString{String: rec.StartedAt, Valid: rec.StartedAt != ""},
		FinishedAt:   sql.NullString{String: rec.FinishedAt, Valid: rec.FinishedAt != ""},
	}

	err := st.queries.UpsertTask(ctx, params)
	if err != nil {
		return fmt.Errorf("upsert task %q: %w", rec.TaskID, err)
	}

	return nil
}

// UpsertNetwork writes a network record reported by agentID, unless the network is tombstoned.
func (st *Store) UpsertNetwork(ctx context.Context, agentID string, rec *wire.NetworkRecord) error {
	labelsJSON, err := marshalLabels(rec.Labels, "network")
	if err != nil {
		return err
	}

	var ipamJSON sql.NullString

	if len(rec.IPAM) > 0 {
		data, mErr := json.Marshal(rec.IPAM)
		if mErr != nil {
			return fmt.Errorf("marshal network ipam: %w", mErr)
		}

		ipamJSON = sql.NullString{String: string(data), Valid: true}
	}

	collectedAt := rec.CollectedAt
	if collectedAt == "" {
		collectedAt = time.Now().UTC().Format(time.RFC3339)
	}

	// Same tombstone guard as the cluster-wide kinds, and for the same reason: a swarm-scope
	// overlay network is reported identically by every node, so a snapshot collected before a
	// removal — but delivered after it — would otherwise INSERT the network straight back.
	netTx, qtx, err := st.queries.BeginTx(ctx)
	if err != nil {
		return fmt.Errorf("begin network upsert transaction %q: %w", rec.NetworkID, err)
	}

	defer func() { _ = netTx.Rollback() }() // no-op once Commit has succeeded

	blocked, err := qtx.ResourceTombstoneBlocks(ctx, "network", rec.NetworkID)
	if err != nil {
		return fmt.Errorf("check network tombstone %q: %w", rec.NetworkID, err)
	}

	if blocked {
		return netTx.Commit() //nolint:wrapcheck // nothing was written; the commit closes the read
	}

	err = qtx.UpsertNetwork(ctx, &db.UpsertNetworkParams{
		NetworkID:   rec.NetworkID,
		AgentID:     sql.NullString{String: agentID, Valid: true},
		Name:        rec.Name,
		Driver:      rec.Driver,
		Scope:       rec.Scope,
		IPAMJson:    ipamJSON,
		Labels:      labelsJSON,
		Internal:    rec.Internal,
		Attachable:  rec.Attachable,
		Ingress:     rec.Ingress,
		CollectedAt: collectedAt,
	})
	if err != nil {
		return fmt.Errorf("upsert network %q: %w", rec.NetworkID, err)
	}

	err = netTx.Commit()
	if err != nil {
		return fmt.Errorf("commit network upsert %q: %w", rec.NetworkID, err)
	}

	return nil
}

// UpsertVolume writes a volume record reported by agentID.
func (st *Store) UpsertVolume(ctx context.Context, agentID string, rec *wire.VolumeRecord) error {
	labelsJSON, err := marshalLabels(rec.Labels, "volume")
	if err != nil {
		return err
	}

	var optsJSON sql.NullString

	if len(rec.Options) > 0 {
		data, mErr := json.Marshal(rec.Options)
		if mErr != nil {
			return fmt.Errorf("marshal volume options: %w", mErr)
		}

		optsJSON = sql.NullString{String: string(data), Valid: true}
	}

	collectedAt := rec.CollectedAt
	if collectedAt == "" {
		collectedAt = time.Now().UTC().Format(time.RFC3339)
	}

	err = st.queries.UpsertVolume(ctx, &db.UpsertVolumeParams{
		VolumeName:  rec.VolumeName,
		AgentID:     sql.NullString{String: agentID, Valid: true},
		Driver:      rec.Driver,
		Scope:       rec.Scope,
		Mountpoint:  sql.NullString{String: rec.Mountpoint, Valid: rec.Mountpoint != ""},
		Labels:      labelsJSON,
		Options:     optsJSON,
		CollectedAt: collectedAt,
		// Only ever applied on insert -- the query COALESCEs it against the stored value, so this
		// is "when Runhold first saw the volume", not "when it was last reported". See migration
		// 029: reclaim-candidacy needs the age of the observation, not of the report.
		//
		// Controller receipt time, deliberately NOT rec.CollectedAt: the agent's clock is not
		// trusted for this. A skewed or long-delayed agent could otherwise backdate a volume the
		// controller is seeing for the very first time past the reclaim threshold, defeating the
		// observation-age gate the column exists to provide.
		FirstSeenAt: sql.NullString{
			String: time.Now().UTC().Format(time.RFC3339),
			Valid:  true,
		},
	})
	if err != nil {
		return fmt.Errorf("upsert volume %q: %w", rec.VolumeName, err)
	}

	return nil
}

// UpsertConfig writes a cluster-wide config record reported by agentID, unless it is tombstoned.
//
//nolint:dupl // UpsertConfig and UpsertSecret are deliberately separate per-kind functions
func (st *Store) UpsertConfig(ctx context.Context, agentID string, rec *wire.ConfigRecord) error {
	labelsJSON, err := marshalLabels(rec.Labels, "config")
	if err != nil {
		return err
	}

	collectedAt := rec.CollectedAt
	if collectedAt == "" {
		collectedAt = time.Now().UTC().Format(time.RFC3339)
	}

	// See UpsertService's tombstone check for why this must run in the same transaction as the
	// upsert it gates.
	cfgTx, qtx, err := st.queries.BeginTx(ctx)
	if err != nil {
		return fmt.Errorf("begin config upsert transaction %q: %w", rec.ConfigID, err)
	}
	defer func() { _ = cfgTx.Rollback() }() // no-op once Commit has succeeded

	blocked, err := qtx.ResourceTombstoneBlocks(ctx, "config", rec.ConfigID)
	if err != nil {
		return fmt.Errorf("check config tombstone %q: %w", rec.ConfigID, err)
	}

	if !blocked {
		err = qtx.UpsertConfig(ctx, &db.UpsertConfigParams{
			ConfigID:    rec.ConfigID,
			AgentID:     sql.NullString{String: agentID, Valid: true},
			Name:        rec.Name,
			Labels:      labelsJSON,
			CreatedAt:   sql.NullString{String: rec.CreatedAt, Valid: rec.CreatedAt != ""},
			UpdatedAt:   sql.NullString{String: rec.UpdatedAt, Valid: rec.UpdatedAt != ""},
			CollectedAt: collectedAt,
			Version:     rec.Version,
		})
		if err != nil {
			return fmt.Errorf("upsert config %q: %w", rec.ConfigID, err)
		}
	}

	err = cfgTx.Commit()
	if err != nil {
		return fmt.Errorf("commit config upsert %q: %w", rec.ConfigID, err)
	}

	return nil
}

// UpsertSecret writes a cluster-wide secret record reported by agentID, unless it is tombstoned.
//
//nolint:dupl // UpsertConfig and UpsertSecret are deliberately separate per-kind functions
func (st *Store) UpsertSecret(ctx context.Context, agentID string, rec *wire.SecretRecord) error {
	labelsJSON, err := marshalLabels(rec.Labels, "secret")
	if err != nil {
		return err
	}

	collectedAt := rec.CollectedAt
	if collectedAt == "" {
		collectedAt = time.Now().UTC().Format(time.RFC3339)
	}

	// See UpsertService's tombstone check for why this must run in the same transaction as the
	// upsert it gates.
	secTx, qtx, err := st.queries.BeginTx(ctx)
	if err != nil {
		return fmt.Errorf("begin secret upsert transaction %q: %w", rec.SecretID, err)
	}
	defer func() { _ = secTx.Rollback() }() // no-op once Commit has succeeded

	blocked, err := qtx.ResourceTombstoneBlocks(ctx, "secret", rec.SecretID)
	if err != nil {
		return fmt.Errorf("check secret tombstone %q: %w", rec.SecretID, err)
	}

	if !blocked {
		err = qtx.UpsertSecret(ctx, &db.UpsertSecretParams{
			SecretID:    rec.SecretID,
			AgentID:     sql.NullString{String: agentID, Valid: true},
			Name:        rec.Name,
			Labels:      labelsJSON,
			CreatedAt:   sql.NullString{String: rec.CreatedAt, Valid: rec.CreatedAt != ""},
			UpdatedAt:   sql.NullString{String: rec.UpdatedAt, Valid: rec.UpdatedAt != ""},
			CollectedAt: collectedAt,
			Version:     rec.Version,
		})
		if err != nil {
			return fmt.Errorf("upsert secret %q: %w", rec.SecretID, err)
		}
	}

	err = secTx.Commit()
	if err != nil {
		return fmt.Errorf("commit secret upsert %q: %w", rec.SecretID, err)
	}

	return nil
}
