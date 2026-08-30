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

package db //nolint:dupl // structurally identical to queries_secrets.go by design — both tables are metadata-only with the same CRUD shape

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/leinardi/runhold/internal/db/sqlcgen"
)

// UpsertConfigParams holds the parameters for UpsertConfig.
// Secret values are never stored — metadata only.
type UpsertConfigParams struct {
	ConfigID    string
	AgentID     sql.NullString
	Name        string
	Labels      sql.NullString // JSON object
	CreatedAt   sql.NullString // RFC 3339 UTC
	UpdatedAt   sql.NullString // RFC 3339 UTC
	CollectedAt string         // RFC 3339 UTC
	Version     int64          // Swarm raft object version; see dockerclient.ServiceInfo.Version
}

// UpsertConfig inserts or updates a config row identified by config_id.
func (qrs *Queries) UpsertConfig(ctx context.Context, params *UpsertConfigParams) error {
	err := qrs.generated.UpsertConfig(ctx, sqlcgen.UpsertConfigParams{
		ConfigID:    params.ConfigID,
		AgentID:     params.AgentID,
		Name:        params.Name,
		Labels:      params.Labels,
		CreatedAt:   params.CreatedAt,
		UpdatedAt:   params.UpdatedAt,
		CollectedAt: params.CollectedAt,
		Version:     params.Version,
	})
	if err != nil {
		return fmt.Errorf("upsert config %q: %w", params.ConfigID, err)
	}

	return nil
}

// GetConfigByID returns the config with the given ID, or sql.ErrNoRows if not found.
func (qrs *Queries) GetConfigByID(ctx context.Context, configID string) (*Config, error) {
	row, err := qrs.generated.GetConfigByID(ctx, configID)
	if err != nil {
		return nil, fmt.Errorf("get config %q: %w", configID, err)
	}

	c := configFromRow(&row)

	return &c, nil
}

// ListConfigs returns all configs ordered by name ascending.
func (qrs *Queries) ListConfigs(ctx context.Context) ([]Config, error) {
	rows, err := qrs.generated.ListConfigs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list configs: %w", err)
	}

	configs := make([]Config, 0, len(rows))

	for idx := range rows {
		configs = append(configs, configFromRow(&rows[idx]))
	}

	return configs, nil
}

// ListConfigsByAgent returns configs visible to the given agent.
func (qrs *Queries) ListConfigsByAgent(ctx context.Context, agentID string) ([]Config, error) {
	rows, err := qrs.generated.ListConfigsByAgent(ctx, sql.NullString{String: agentID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list configs by agent %q: %w", agentID, err)
	}

	configs := make([]Config, 0, len(rows))

	for idx := range rows {
		configs = append(configs, configFromRow(&rows[idx]))
	}

	return configs, nil
}

// DeleteStaleConfigs removes config rows collected before the given RFC 3339 timestamp.
func (qrs *Queries) DeleteStaleConfigs(ctx context.Context, before string) error {
	err := qrs.generated.DeleteStaleConfigs(ctx, before)
	if err != nil {
		return fmt.Errorf("delete stale configs: %w", err)
	}

	return nil
}

// DeleteConfigByID removes the config row with the given id.
func (qrs *Queries) DeleteConfigByID(ctx context.Context, configID string) error {
	err := qrs.generated.DeleteConfigByID(ctx, configID)
	if err != nil {
		return fmt.Errorf("delete config %q: %w", configID, err)
	}

	return nil
}

// ForgetConfig removes a config row and tombstones it, in one transaction.
//
// A manager snapshot collected before the removal can still be in flight, and without the
// tombstone the next upsert would re-insert the config Runhold has just removed.
func (qrs *Queries) ForgetConfig(ctx context.Context, configID, collectedAt string) error {
	return qrs.forgetAndTombstone(ctx, "config", configID, collectedAt, func(qtx *Queries) error {
		return qtx.DeleteConfigByID(ctx, configID)
	})
}

func configFromRow(row *sqlcgen.Config) Config {
	return Config{
		ID:          row.ID,
		ConfigID:    row.ConfigID,
		AgentID:     row.AgentID,
		Name:        row.Name,
		Labels:      row.Labels,
		CreatedAt:   row.CreatedAt,
		UpdatedAt:   row.UpdatedAt,
		CollectedAt: row.CollectedAt,
		Version:     row.Version,
	}
}

// PruneConfigsNotIn removes config rows whose config_id is not in keep. Configs are a
// cluster-wide Swarm resource every connected manager agent lists in full (not owned by any
// single agent), so this deliberately does not scope by agent_id. Callers must only invoke this
// with a keep list from a snapshot already established as authoritative (the confirmed Swarm
// leader — see internal/transport/hub.clusterWideKindsStep) — see pruneAndTombstone.
func (qrs *Queries) PruneConfigsNotIn(ctx context.Context, keep []string) error {
	return qrs.pruneAndTombstone(ctx, "configs", "config_id", "config", keep)
}
