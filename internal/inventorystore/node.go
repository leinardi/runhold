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
	"errors"
	"fmt"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// NodeResult is what UpsertNode changed, for the caller to publish.
type NodeResult struct {
	// Written is false when the collected_at guard skipped the update as stale.
	Written bool
	// PreviousStatus is the Swarm status stored before this upsert, empty for a new node.
	PreviousStatus string
}

// UpsertNode writes a Swarm node record. It takes no reporting agent: nodes.agent_id comes from the
// agent_node_bindings mapping, never from whichever manager listed the node (see below).
func (st *Store) UpsertNode(ctx context.Context, nodeRec *wire.NodeRecord) (NodeResult, error) {
	labelsJSON := sql.NullString{}

	if len(nodeRec.Labels) > 0 {
		data, marshalErr := json.Marshal(nodeRec.Labels)
		if marshalErr != nil {
			return NodeResult{}, fmt.Errorf("marshal node labels: %w", marshalErr)
		}

		labelsJSON = sql.NullString{String: string(data), Valid: true}
	}

	previousStatus, err := st.NodeStatus(ctx, nodeRec.NodeID)
	if err != nil {
		return NodeResult{}, err
	}

	now := time.Now().UTC().Format(time.RFC3339)

	collectedAt := nodeRec.CollectedAt
	if collectedAt == "" {
		collectedAt = now
	}

	// nodes.agent_id is not set from here at all: it comes from the agent_node_bindings mapping,
	// derived inside the upsert statement itself (see queries/nodes.sql's UpsertNode). Every
	// manager-role agent independently lists the whole cluster's nodes, so stamping the reporter's
	// own ID would make the controller unable to tell a Swarm node apart from the agent actually
	// running on it — see docs/features/data-model.md "Inventory completeness" and
	// node_binding.go. Reading the binding here and passing it in would be equally wrong for a
	// different reason: a concurrent ApplyAgentNodeBinding handoff committing between that read
	// and this write would then be silently reverted to the previous owner.
	params := &db.UpsertNodeParams{
		NodeID:       nodeRec.NodeID,
		Hostname:     nodeRec.Hostname,
		Role:         nodeRec.Role,
		Availability: nodeRec.Availability,
		Status:       nodeRec.Status,
		ManagerStatus: sql.NullString{
			String: nodeRec.ManagerStatus,
			Valid:  nodeRec.ManagerStatus != "",
		},
		EngineVersion: nodeRec.EngineVersion,
		OS:            nodeRec.OS,
		Arch:          nodeRec.Arch,
		Addr:          sql.NullString{String: nodeRec.Addr, Valid: nodeRec.Addr != ""},
		Labels:        labelsJSON,
		CPUCount:      sql.NullInt64{Int64: nodeRec.CPUCount, Valid: nodeRec.CPUCount > 0},
		MemBytes:      sql.NullInt64{Int64: nodeRec.MemBytes, Valid: nodeRec.MemBytes > 0},
		LastSeenAt:    sql.NullString{String: now, Valid: true},
		CollectedAt:   collectedAt,
		Version:       nodeRec.Version,
	}

	rowsAffected, err := st.queries.UpsertNodeRows(ctx, params)
	if err != nil {
		return NodeResult{}, fmt.Errorf("upsert node %q: %w", nodeRec.NodeID, err)
	}

	// The query's collected_at guard skipped the update: this is a stale, out-of-order write
	// from a manager whose snapshot was collected before a fresher one already landed. Publish
	// nothing — the persisted state already reflects the newer snapshot.
	if rowsAffected == 0 {
		return NodeResult{}, nil
	}

	return NodeResult{Written: true, PreviousStatus: previousStatus}, nil
}

// NodeStatus returns nodeID's currently persisted Swarm status, or "" if the node has not been
// seen before (a brand-new node's first snapshot is not a "transition" worth notifying on).
func (st *Store) NodeStatus(ctx context.Context, nodeID string) (string, error) {
	node, err := st.queries.GetNodeByID(ctx, nodeID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}

		return "", fmt.Errorf("get node %q: %w", nodeID, err)
	}

	return node.Status, nil
}
