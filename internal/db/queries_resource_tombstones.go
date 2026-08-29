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
	"errors"
	"fmt"

	"github.com/leinardi/runhold/internal/db/sqlcgen"
)

// ResourceTombstone mirrors a row in the resource_tombstones table — see the migration comment
// for why this table exists (rejecting a delayed snapshot from resurrecting a resource another,
// fresher snapshot already legitimately deleted).
type ResourceTombstone struct {
	Kind        string
	ResourceID  string
	Version     int64
	CollectedAt string
}

// UpsertResourceTombstoneParams holds the parameters for UpsertResourceTombstone.
type UpsertResourceTombstoneParams struct {
	Kind        string
	ResourceID  string
	Version     int64
	CollectedAt string
}

// UpsertResourceTombstone records (or advances) a tombstone for kind/resourceID. The update
// branch is a guarded no-op when params is not fresher than the existing tombstone (see the
// query comment), mirroring the row-level upsert guards.
func (qrs *Queries) UpsertResourceTombstone(
	ctx context.Context,
	params *UpsertResourceTombstoneParams,
) error {
	err := qrs.generated.UpsertResourceTombstone(ctx, sqlcgen.UpsertResourceTombstoneParams{
		Kind:        params.Kind,
		ResourceID:  params.ResourceID,
		Version:     params.Version,
		CollectedAt: params.CollectedAt,
	})
	if err != nil {
		return fmt.Errorf(
			"upsert resource tombstone %s/%s: %w",
			params.Kind,
			params.ResourceID,
			err,
		)
	}

	return nil
}

// GetResourceTombstone returns the tombstone for kind/resourceID, or sql.ErrNoRows if none exists.
func (qrs *Queries) GetResourceTombstone(
	ctx context.Context,
	kind, resourceID string,
) (*ResourceTombstone, error) {
	row, err := qrs.generated.GetResourceTombstone(ctx, sqlcgen.GetResourceTombstoneParams{
		Kind:       kind,
		ResourceID: resourceID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, sql.ErrNoRows
		}

		return nil, fmt.Errorf("get resource tombstone %s/%s: %w", kind, resourceID, err)
	}

	return &ResourceTombstone{
		Kind:        row.Kind,
		ResourceID:  row.ResourceID,
		Version:     row.Version,
		CollectedAt: row.CollectedAt,
	}, nil
}

// ResourceTombstoneBlocks reports whether an incoming write for kind/resourceID must be rejected
// because a tombstone exists. A tombstone is permanent — Swarm never reuses object IDs, so a
// resource_id that was legitimately deleted once can never legitimately reappear — there is no
// write strong enough to clear it. Call this before every cluster-wide upsert
// (services/configs/secrets), inside the same transaction as the upsert itself, so the tombstone
// check and the write it gates cannot be interleaved by a concurrent snapshot from another
// manager.
func (qrs *Queries) ResourceTombstoneBlocks(
	ctx context.Context,
	kind, resourceID string,
) (bool, error) {
	_, err := qrs.GetResourceTombstone(ctx, kind, resourceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}

		return false, err
	}

	return true, nil
}

// ListResourceTombstonesByKind returns every tombstoned resource ID of one kind, as a set.
//
// The consumer projection reads it once per projection rather than probing per candidate consumer:
// a consumer the controller has authoritatively concluded no longer exists must not sustain an
// "in use" answer for the resources it referenced — a resource is not in use by a service that is
// gone.
func (qrs *Queries) ListResourceTombstonesByKind(
	ctx context.Context,
	kind string,
) (map[string]bool, error) {
	ids, err := qrs.generated.ListResourceTombstonesByKind(ctx, kind)
	if err != nil {
		return nil, fmt.Errorf("list %s tombstones: %w", kind, err)
	}

	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}

	return set, nil
}
