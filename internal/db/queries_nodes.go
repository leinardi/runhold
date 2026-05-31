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
)

const (
	sqlUpsertNode = `
INSERT INTO nodes (
    node_id, agent_id, hostname, role, availability, status, manager_status,
    engine_version, os, arch, addr, labels, cpu_count, mem_bytes, last_seen_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(node_id) DO UPDATE SET
    agent_id       = excluded.agent_id,
    hostname       = excluded.hostname,
    role           = excluded.role,
    availability   = excluded.availability,
    status         = excluded.status,
    manager_status = excluded.manager_status,
    engine_version = excluded.engine_version,
    os             = excluded.os,
    arch           = excluded.arch,
    addr           = excluded.addr,
    labels         = excluded.labels,
    cpu_count      = excluded.cpu_count,
    mem_bytes      = excluded.mem_bytes,
    last_seen_at   = excluded.last_seen_at`

	sqlListNodes = `
SELECT id, node_id, agent_id, hostname, role, availability, status, manager_status,
       engine_version, os, arch, addr, labels, cpu_count, mem_bytes, last_seen_at,
       last_prune_at, last_prune_result
FROM nodes
ORDER BY hostname ASC`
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
	LastSeenAt    sql.NullString
}

// UpsertNode inserts or updates a node row identified by node_id.
func (qrs *Queries) UpsertNode(ctx context.Context, params *UpsertNodeParams) error {
	_, err := qrs.db.ExecContext(
		ctx,
		sqlUpsertNode,
		params.NodeID,
		params.AgentID,
		params.Hostname,
		params.Role,
		params.Availability,
		params.Status,
		params.ManagerStatus,
		params.EngineVersion,
		params.OS,
		params.Arch,
		params.Addr,
		params.Labels,
		params.CPUCount,
		params.MemBytes,
		params.LastSeenAt,
	)
	if err != nil {
		return fmt.Errorf("upsert node %q: %w", params.NodeID, err)
	}

	return nil
}

// ListNodes returns all nodes ordered by hostname ascending.
func (qrs *Queries) ListNodes(ctx context.Context) ([]Node, error) {
	rows, err := qrs.db.QueryContext(ctx, sqlListNodes)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}

	defer rows.Close()

	var nodes []Node

	for rows.Next() {
		var node Node

		err = rows.Scan(
			&node.ID,
			&node.NodeID,
			&node.AgentID,
			&node.Hostname,
			&node.Role,
			&node.Availability,
			&node.Status,
			&node.ManagerStatus,
			&node.EngineVersion,
			&node.OS,
			&node.Arch,
			&node.Addr,
			&node.Labels,
			&node.CPUCount,
			&node.MemBytes,
			&node.LastSeenAt,
			&node.LastPruneAt,
			&node.LastPruneResult,
		)
		if err != nil {
			return nil, fmt.Errorf("scan node row: %w", err)
		}

		nodes = append(nodes, node)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("iterate nodes: %w", err)
	}

	return nodes, nil
}
