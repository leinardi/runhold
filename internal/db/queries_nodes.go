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
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/db/sqlcgen"
)

// UpsertNodeParams holds the parameters for UpsertNode.
//
// There is deliberately no AgentID field: nodes.agent_id is derived inside the upsert statement
// itself from agent_node_bindings, never supplied by the caller — see queries/nodes.sql's
// UpsertNode for why passing a separately-read value would race a concurrent binding handoff.
type UpsertNodeParams struct {
	NodeID        string
	Hostname      string
	Role          string
	Availability  string
	Status        string
	ManagerStatus sql.NullString
	EngineVersion string
	OS            string
	Arch          string
	Addr          sql.NullString
	Labels        sql.NullString
	CPUCount      sql.NullInt64
	MemBytes      sql.NullInt64
	LastSeenAt    sql.NullString // RFC 3339 formatted by caller
	CollectedAt   string         // RFC 3339 UTC
	Version       int64          // Swarm raft object version; see dockerclient.ServiceInfo.Version
}

// UpsertNode inserts or updates a node row identified by node_id. The update branch is a no-op
// when params.CollectedAt is older than the row's current collected_at (see the guard on the
// underlying query) — callers that need to detect that no-op use UpsertNodeRows instead.
func (qrs *Queries) UpsertNode(ctx context.Context, params *UpsertNodeParams) error {
	_, err := qrs.UpsertNodeRows(ctx, params)

	return err
}

// UpsertNodeRows is UpsertNode's rows-affected variant: the returned count is 0 when the update
// branch was skipped as stale (see UpsertNode), letting the caller — hub.go's upsertNode —
// detect and skip the status-transition notification a stale write would otherwise trigger.
func (qrs *Queries) UpsertNodeRows(ctx context.Context, params *UpsertNodeParams) (int64, error) {
	rowsAffected, err := qrs.generated.UpsertNode(ctx, sqlcgen.UpsertNodeParams{
		NodeID: params.NodeID,
		// The generated second placeholder: the same node_id, bound again for the agent_id
		// subquery in queries/nodes.sql's UpsertNode.
		NodeID_2:      sql.NullString{String: params.NodeID, Valid: true},
		Hostname:      params.Hostname,
		Role:          params.Role,
		Availability:  params.Availability,
		Status:        params.Status,
		ManagerStatus: params.ManagerStatus,
		EngineVersion: params.EngineVersion,
		Os:            params.OS,
		Arch:          params.Arch,
		Addr:          params.Addr,
		Labels:        params.Labels,
		CpuCount:      params.CPUCount,
		MemBytes:      params.MemBytes,
		LastSeenAt:    params.LastSeenAt,
		CollectedAt:   params.CollectedAt,
		Version:       params.Version,
	})
	if err != nil {
		return 0, fmt.Errorf("upsert node %q: %w", params.NodeID, err)
	}

	return rowsAffected, nil
}

// ListNodes returns all nodes ordered by hostname ascending.
func (qrs *Queries) ListNodes(ctx context.Context) ([]Node, error) {
	rows, err := qrs.generated.ListNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}

	nodes := make([]Node, 0, len(rows))

	for idx := range rows {
		nodes = append(nodes, nodeFromRow(&rows[idx]))
	}

	return nodes, nil
}

// GetNodeByID returns the node with the given node_id, or sql.ErrNoRows if not found.
func (qrs *Queries) GetNodeByID(ctx context.Context, nodeID string) (*Node, error) {
	row, err := qrs.generated.GetNodeByID(ctx, nodeID)
	if err != nil {
		return nil, fmt.Errorf("get node %q: %w", nodeID, err)
	}

	node := nodeFromRow(&row)

	return &node, nil
}

// GetNodeByAgentID returns the node an agent is bound to, or a not-found error when the agent has
// no node binding yet.
func (qrs *Queries) GetNodeByAgentID(ctx context.Context, agentID string) (*Node, error) {
	row, err := qrs.generated.GetNodeByAgentID(ctx, sql.NullString{String: agentID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("get node for agent %q: %w", agentID, err)
	}

	node := nodeFromRow(&row)

	return &node, nil
}

// nodeFromRow maps sqlcgen's generated row to Node.
func nodeFromRow(row *sqlcgen.Node) Node {
	return Node{
		ID:              row.ID,
		NodeID:          row.NodeID,
		AgentID:         row.AgentID,
		Hostname:        row.Hostname,
		Role:            row.Role,
		Availability:    row.Availability,
		Status:          row.Status,
		ManagerStatus:   row.ManagerStatus,
		EngineVersion:   row.EngineVersion,
		OS:              row.Os,
		Arch:            row.Arch,
		Addr:            row.Addr,
		Labels:          row.Labels,
		CPUCount:        row.CpuCount,
		MemBytes:        row.MemBytes,
		LastSeenAt:      row.LastSeenAt,
		LastPruneAt:     row.LastPruneAt,
		LastPruneResult: row.LastPruneResult,
		CollectedAt:     row.CollectedAt,
		Version:         row.Version,
		RemovedAt:       row.RemovedAt,

		MembershipConfirmedAt: row.MembershipConfirmedAt,
	}
}

// ApplyNodeMembership marks node membership as a state, never a deletion (see migration 029 and
// docs/features/data-model.md "Inventory completeness"): every node_id in present is marked a
// confirmed current member (removed_at cleared, membership_confirmed_at stamped), and every node
// not currently marked removed but absent from present is marked removed as of removedAt.
// Rejoining clears removed_at back to NULL rather than creating a new row.
//
// This is the ONLY writer of membership_confirmed_at, which is what makes leader-only membership
// authority a property of the stored state rather than of one call path. Node rows themselves are
// created by the ordinary per-node upsert, which every manager-role agent performs whether or not
// it is the leader — so "removed_at IS NULL" alone would let a non-leader's report silently
// establish a node as a current member. A row with membership_confirmed_at NULL is unconfirmed:
// its facts are known, its membership is not.
//
// The caller (internal/transport/hub.clusterWideKindsStep) is responsible for gating this to a
// confirmed, stable, complete Swarm leader snapshot — see clusterWideKindsStep's doc for why a
// non-leader's or not-yet-confirmed candidate's node list cannot be trusted as complete.
func (qrs *Queries) ApplyNodeMembership(
	ctx context.Context,
	present []string,
	removedAt time.Time,
) error {
	membershipTx, err := qrs.sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin node membership transaction: %w", err)
	}
	defer func() { _ = membershipTx.Rollback() }() // no-op once Commit has succeeded

	removedAtStr := removedAt.UTC().Format(time.RFC3339)

	if len(present) > 0 {
		placeholders := strings.Repeat("?,", len(present)-1) + "?"
		// membership_confirmed_at is stamped here and nowhere else: this is the only write path
		// gated on a confirmed-leader, complete snapshot, so it is the only one entitled to say a
		// node is a current member. The ordinary per-node upsert (which every manager runs,
		// leader or not) creates rows with it NULL — "unconfirmed" — precisely so a non-leader's
		// report can never promote a node to member. See migration 029.
		//nolint:gosec // placeholders is only "?," tokens, not caller input
		query := "UPDATE nodes SET removed_at = NULL, membership_confirmed_at = ? " +
			"WHERE node_id IN (" + placeholders + ")"

		args := make([]any, 0, len(present)+1)
		args = append(args, removedAtStr)

		for _, id := range present {
			args = append(args, id)
		}

		_, err = membershipTx.ExecContext(ctx, query, args...)
		if err != nil {
			return fmt.Errorf("mark present nodes: %w", err)
		}
	}

	if len(present) == 0 {
		_, err = membershipTx.ExecContext(ctx,
			"UPDATE nodes SET removed_at = ? WHERE removed_at IS NULL", removedAtStr)
	} else {
		placeholders := strings.Repeat("?,", len(present)-1) + "?"
		//nolint:gosec // placeholders is only "?," tokens, not caller input
		query := "UPDATE nodes SET removed_at = ? WHERE removed_at IS NULL AND node_id NOT IN (" +
			placeholders + ")"

		args := make([]any, 0, len(present)+1)
		args = append(args, removedAtStr)

		for _, id := range present {
			args = append(args, id)
		}

		_, err = membershipTx.ExecContext(ctx, query, args...)
	}

	if err != nil {
		return fmt.Errorf("mark absent nodes removed: %w", err)
	}

	err = membershipTx.Commit()
	if err != nil {
		return fmt.Errorf("commit node membership: %w", err)
	}

	return nil
}
