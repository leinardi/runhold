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

// Package inventorystore persists the inventory records agents report: one row per record, with the
// per-record guards (tombstones, collected_at ordering, fields a partial reading must not overwrite)
// and the transactions those guards share with their writes.
//
// It holds no session, authority or coverage state. Which records an envelope may apply, in what
// order, and whether a kind may be pruned are decided by the hub before it calls in here; what
// changed is reported back so the hub can publish it once the write has committed.
package inventorystore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/leinardi/runhold/internal/db"
)

// Store writes inventory records through queries.
type Store struct {
	queries *db.Queries
}

// New returns a Store over queries.
func New(queries *db.Queries) *Store {
	return &Store{queries: queries}
}

// UpsertAndPrune returns the step that upserts every item of one per-agent kind for the agent it is
// run for, then -- only when pruneAuthoritative, a decision that belongs to the caller (kind
// reported and complete) -- prunes that agent's rows of the kind whose IDs the items did not list.
// kindName names the kind in the prune error.
func UpsertAndPrune[T any](
	items []T,
	idFn func(*T) string,
	upsert func(context.Context, string, *T) error,
	prune func(context.Context, string, []string) error,
	kindName string,
	pruneAuthoritative bool,
) func(ctx context.Context, agentID string) error {
	return func(ctx context.Context, agentID string) error {
		ids := make([]string, 0, len(items))

		for idx := range items {
			err := upsert(ctx, agentID, &items[idx])
			if err != nil {
				return err
			}

			ids = append(ids, idFn(&items[idx]))
		}

		if pruneAuthoritative {
			err := prune(ctx, agentID, ids)
			if err != nil {
				return fmt.Errorf("prune %s: %w", kindName, err)
			}
		}

		return nil
	}
}

// marshalRefList marshals one of the v0.6 Phase 2.1 identity-only reference lists
// (wire.ObjectRef / wire.MountRef) to the JSON string its column expects.
//
// A nil list stays SQL NULL, and that distinction is the whole point: an agent predating Phase 2.1
// does not report these fields at all, and its snapshot must not overwrite what a 2.1 agent already
// reported for the same object during a rolling upgrade (the upsert queries COALESCE on exactly
// this). An agent that DOES report them always sends a non-nil slice -- an empty one when nothing
// is attached -- which marshals to "[]" and correctly records "reported, references nothing".
func marshalRefList[T any](refs []T, what string) (sql.NullString, error) {
	if refs == nil {
		return sql.NullString{}, nil
	}

	data, err := json.Marshal(refs)
	if err != nil {
		return sql.NullString{}, fmt.Errorf("marshal %s: %w", what, err)
	}

	return sql.NullString{String: string(data), Valid: true}, nil
}

func marshalLabels(labels map[string]string, kind string) (sql.NullString, error) {
	if len(labels) == 0 {
		return sql.NullString{}, nil
	}

	data, err := json.Marshal(labels)
	if err != nil {
		return sql.NullString{}, fmt.Errorf("marshal %s labels: %w", kind, err)
	}

	return sql.NullString{String: string(data), Valid: true}, nil
}
