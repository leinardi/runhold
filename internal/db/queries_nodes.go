/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/leinardi/driftlock/internal/db/sqlcgen"
)

// UpsertNodeParams holds the parameters for UpsertNode.
type UpsertNodeParams struct {
	NodeID        string
	AgentID       sql.NullString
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
}

// UpsertNode inserts or updates a node row identified by node_id.
func (qrs *Queries) UpsertNode(ctx context.Context, params *UpsertNodeParams) error {
	err := qrs.generated.UpsertNode(ctx, sqlcgen.UpsertNodeParams{
		NodeID:        params.NodeID,
		AgentID:       params.AgentID,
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
	})
	if err != nil {
		return fmt.Errorf("upsert node %q: %w", params.NodeID, err)
	}

	return nil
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
	}
}
