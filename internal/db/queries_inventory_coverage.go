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
	"fmt"

	"github.com/leinardi/runhold/internal/db/sqlcgen"
)

// UpsertInventoryCoverageParams holds the parameters for UpsertInventoryCoverage.
type UpsertInventoryCoverageParams struct {
	AgentID     string
	Kind        string
	SessionID   string
	Generation  int64
	Complete    bool
	CollectedAt string // RFC 3339 UTC
}

// UpsertInventoryCoverage records the most recent inventory.snapshot agentID reported for kind —
// see migration 029 and docs/features/data-model.md "Inventory completeness".
func (qrs *Queries) UpsertInventoryCoverage(
	ctx context.Context,
	params *UpsertInventoryCoverageParams,
) error {
	complete := int64(0)
	if params.Complete {
		complete = 1
	}

	err := qrs.generated.UpsertInventoryCoverage(ctx, sqlcgen.UpsertInventoryCoverageParams{
		AgentID:     params.AgentID,
		Kind:        params.Kind,
		SessionID:   params.SessionID,
		Generation:  params.Generation,
		Complete:    complete,
		CollectedAt: params.CollectedAt,
	})
	if err != nil {
		return fmt.Errorf("upsert inventory coverage %q/%q: %w", params.AgentID, params.Kind, err)
	}

	return nil
}

// ListInventoryCoverage returns every persisted (agent_id, kind) coverage row.
func (qrs *Queries) ListInventoryCoverage(ctx context.Context) ([]InventoryCoverage, error) {
	rows, err := qrs.generated.ListInventoryCoverage(ctx)
	if err != nil {
		return nil, fmt.Errorf("list inventory coverage: %w", err)
	}

	coverage := make([]InventoryCoverage, 0, len(rows))

	for idx := range rows {
		coverage = append(coverage, inventoryCoverageFromRow(&rows[idx]))
	}

	return coverage, nil
}

// GetInventoryCoverage returns the coverage row for (agentID, kind), or sql.ErrNoRows if the agent
// has never reported that kind.
func (qrs *Queries) GetInventoryCoverage(
	ctx context.Context,
	agentID, kind string,
) (InventoryCoverage, error) {
	row, err := qrs.generated.GetInventoryCoverage(ctx, sqlcgen.GetInventoryCoverageParams{
		AgentID: agentID,
		Kind:    kind,
	})
	if err != nil {
		return InventoryCoverage{}, fmt.Errorf(
			"get inventory coverage %q/%q: %w",
			agentID,
			kind,
			err,
		)
	}

	return inventoryCoverageFromRow(&row), nil
}

func inventoryCoverageFromRow(row *sqlcgen.InventoryCoverage) InventoryCoverage {
	return InventoryCoverage{
		AgentID:     row.AgentID,
		Kind:        row.Kind,
		SessionID:   row.SessionID,
		Generation:  row.Generation,
		Complete:    row.Complete != 0,
		CollectedAt: row.CollectedAt,
	}
}
