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
	"encoding/json"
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

// DeleteNetworkByID removes the network row with the given id.
func (qrs *Queries) DeleteNetworkByID(ctx context.Context, networkID string) error {
	err := qrs.generated.DeleteNetworkByID(ctx, networkID)
	if err != nil {
		return fmt.Errorf("delete network %q: %w", networkID, err)
	}

	return nil
}

// DeleteLocalNetwork removes the network row with the given id when agentID owns it and it is not
// swarm-scoped, and does nothing otherwise. It is how an agent's removal report is applied: a
// node-local network is that node's own object, while a swarm-scoped one is a cluster-wide object
// whose node-local destroy (its last task leaving the node) is not a removal at all. See
// PruneSwarmNetworksNotIn for how a swarm-scoped network does leave the inventory.
func (qrs *Queries) DeleteLocalNetwork(ctx context.Context, networkID, agentID string) error {
	err := qrs.generated.DeleteLocalNetworkByAgent(ctx, sqlcgen.DeleteLocalNetworkByAgentParams{
		NetworkID: networkID,
		AgentID:   sql.NullString{String: agentID, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("delete local network %q for agent %q: %w", networkID, agentID, err)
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

// PruneLocalNetworksNotIn removes the given agent's non-swarm network rows whose network_id is not
// in keep. Empty keep removes all of them. Swarm-scoped rows are never touched here, whoever last
// reported them: a node lists an overlay only while one of its tasks uses it, so its absence from
// one node's list says nothing about the network — see PruneSwarmNetworksNotIn.
func (qrs *Queries) PruneLocalNetworksNotIn(
	ctx context.Context,
	agentID string,
	keep []string,
) error {
	return qrs.pruneByAgentNotInWhere(
		ctx,
		"networks",
		"network_id",
		networkNotSwarmScoped,
		agentID,
		keep,
	)
}

// PruneSwarmNetworksNotIn removes every swarm-scoped network row whose network_id is not in keep,
// whichever agent last reported it, and tombstones each one in the same transaction.
//
// A swarm-scoped network is one cluster-wide object, like a service, so it is pruned the way
// services are (pruneAndTombstone): only from a list the caller has established as authoritative —
// the confirmed Swarm leader's, see internal/transport/hub.clusterWideKindsStep — and with a
// permanent tombstone, because Swarm never reuses an ID and a worker's snapshot collected before
// the removal must not insert the row back (inventorystore.UpsertNetwork refuses tombstoned IDs).
// Networks carry no Swarm version, so the tombstone records version 0 and the row's own
// collected_at, as ForgetNetwork does.
func (qrs *Queries) PruneSwarmNetworksNotIn(ctx context.Context, keep []string) error {
	return qrs.pruneAndTombstoneSelected(ctx, "networks", "network_id", "network",
		func(pruneTx *sql.Tx) ([]pruneCandidate, error) {
			return selectSwarmNetworkPruneCandidates(ctx, pruneTx, keep)
		})
}

// networkNotSwarmScoped is the condition that keeps an agent-scoped network prune away from
// swarm-scoped rows.
const networkNotSwarmScoped = "scope <> 'swarm'"

// selectSwarmNetworkPruneCandidates returns every swarm-scoped network row (within pruneTx) whose
// network_id is not in keep, each with version 0: the networks table has no version column. keep
// travels as one JSON array parameter, read back with json_each, so the statement text is the same
// constant whatever the list holds.
func selectSwarmNetworkPruneCandidates(
	ctx context.Context,
	pruneTx *sql.Tx,
	keep []string,
) ([]pruneCandidate, error) {
	if keep == nil {
		keep = []string{}
	}

	keepJSON, err := json.Marshal(keep)
	if err != nil {
		return nil, fmt.Errorf("marshal swarm network keep list: %w", err)
	}

	rows, err := pruneTx.QueryContext(ctx, `
		SELECT network_id, 0, collected_at FROM networks
		WHERE scope = 'swarm' AND network_id NOT IN (SELECT value FROM json_each(?))`,
		string(keepJSON),
	)
	if err != nil {
		return nil, fmt.Errorf("select swarm network prune candidates: %w", err)
	}

	return scanPruneCandidates(rows, "networks")
}

func boolToInt64(b bool) int64 {
	if b {
		return 1
	}

	return 0
}
