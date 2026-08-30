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

// UpsertNetworkParams holds the parameters for UpsertNetwork.
type UpsertNetworkParams struct {
	NetworkID   string
	AgentID     sql.NullString
	Name        string
	Driver      string
	Scope       string
	IPAMJson    sql.NullString // JSON object
	Labels      sql.NullString // JSON object
	Internal    bool
	Attachable  bool
	Ingress     bool
	CollectedAt string // RFC 3339 UTC
}

// UpsertNetwork inserts or updates a network row identified by network_id.
func (qrs *Queries) UpsertNetwork(ctx context.Context, params *UpsertNetworkParams) error {
	err := qrs.generated.UpsertNetwork(ctx, sqlcgen.UpsertNetworkParams{
		NetworkID:   params.NetworkID,
		AgentID:     params.AgentID,
		Name:        params.Name,
		Driver:      params.Driver,
		Scope:       params.Scope,
		IpamJson:    params.IPAMJson,
		Labels:      params.Labels,
		Internal:    boolToInt64(params.Internal),
		Attachable:  boolToInt64(params.Attachable),
		Ingress:     boolToInt64(params.Ingress),
		CollectedAt: params.CollectedAt,
	})
	if err != nil {
		return fmt.Errorf("upsert network %q: %w", params.NetworkID, err)
	}

	return nil
}

// GetNetworkByID returns the network with the given ID, or sql.ErrNoRows if not found.
func (qrs *Queries) GetNetworkByID(ctx context.Context, networkID string) (*Network, error) {
	row, err := qrs.generated.GetNetworkByID(ctx, networkID)
	if err != nil {
		return nil, fmt.Errorf("get network %q: %w", networkID, err)
	}

	n := networkFromRow(&row)

	return &n, nil
}

// ListNetworks returns all networks ordered by name ascending.
func (qrs *Queries) ListNetworks(ctx context.Context) ([]Network, error) {
	rows, err := qrs.generated.ListNetworks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list networks: %w", err)
	}

	networks := make([]Network, 0, len(rows))

	for idx := range rows {
		networks = append(networks, networkFromRow(&rows[idx]))
	}

	return networks, nil
}

// ListNetworksByAgent returns networks visible to the given agent.
func (qrs *Queries) ListNetworksByAgent(ctx context.Context, agentID string) ([]Network, error) {
	rows, err := qrs.generated.ListNetworksByAgent(
		ctx,
		sql.NullString{String: agentID, Valid: true},
	)
	if err != nil {
		return nil, fmt.Errorf("list networks by agent %q: %w", agentID, err)
	}

	networks := make([]Network, 0, len(rows))

	for idx := range rows {
		networks = append(networks, networkFromRow(&rows[idx]))
	}

	return networks, nil
}

// DeleteStaleNetworks removes network rows collected before the given RFC 3339 timestamp.
func (qrs *Queries) DeleteStaleNetworks(ctx context.Context, before string) error {
	err := qrs.generated.DeleteStaleNetworks(ctx, before)
	if err != nil {
		return fmt.Errorf("delete stale networks: %w", err)
	}

	return nil
}

// DeleteNetworkByID removes the network row with the given id.
func (qrs *Queries) DeleteNetworkByID(ctx context.Context, networkID string) error {
	err := qrs.generated.DeleteNetworkByID(ctx, networkID)
	if err != nil {
		return fmt.Errorf("delete network %q: %w", networkID, err)
	}

	return nil
}

// ForgetNetwork removes a network row and tombstones it, in one transaction.
//
// The tombstone matters most for swarm-scope overlay networks: every node reports them,
// so a snapshot collected before the removal but delivered after it would otherwise INSERT the
// network straight back.
func (qrs *Queries) ForgetNetwork(ctx context.Context, networkID, collectedAt string) error {
	return qrs.forgetAndTombstone(ctx, "network", networkID, collectedAt, func(qtx *Queries) error {
		return qtx.DeleteNetworkByID(ctx, networkID)
	})
}

func networkFromRow(row *sqlcgen.Network) Network {
	return Network{
		ID:          row.ID,
		NetworkID:   row.NetworkID,
		AgentID:     row.AgentID,
		Name:        row.Name,
		Driver:      row.Driver,
		Scope:       row.Scope,
		IPAMJson:    row.IpamJson,
		Labels:      row.Labels,
		Internal:    row.Internal != 0,
		Attachable:  row.Attachable != 0,
		Ingress:     row.Ingress != 0,
		CollectedAt: row.CollectedAt,
	}
}

// PruneNetworksNotIn removes network rows for the given agent whose network_id
// is not in the provided set. Empty keep removes all rows for the agent.
func (qrs *Queries) PruneNetworksNotIn(ctx context.Context, agentID string, keep []string) error {
	return qrs.pruneByAgentNotIn(ctx, "networks", "network_id", agentID, keep)
}

func boolToInt64(b bool) int64 {
	if b {
		return 1
	}

	return 0
}
