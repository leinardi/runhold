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

package registry

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/leinardi/runhold/internal/db"
)

// BackoffQueries is the persistence a database-backed BackoffStore needs.  It is
// declared here, narrowly, so the store depends on three statements rather than
// on the whole query surface.
type BackoffQueries interface {
	UpsertRegistryHostBackoff(ctx context.Context, params *db.UpsertRegistryHostBackoffParams) error
	GetRegistryHostBackoff(ctx context.Context, host, class string) (*db.RegistryHostBackoff, error)
	DeleteRegistryHostBackoffOlderThan(
		ctx context.Context,
		host, class string,
		startedAt int64,
	) error
}

// NewDBBackoffStore returns a BackoffStore backed by the database, so a backoff a
// registry asked for outlives the process that was told about it.  A controller
// that restarts mid-backoff would otherwise resume asking immediately, which is
// the behavior the registry was objecting to.
//
//nolint:ireturn // the interface is the boundary callers hold
func NewDBBackoffStore(queries BackoffQueries) BackoffStore {
	return &dbBackoffStore{queries: queries}
}

type dbBackoffStore struct {
	queries BackoffQueries
}

func (dbs *dbBackoffStore) Get(
	ctx context.Context,
	host string,
	class OpClass,
) (BackoffState, bool, error) {
	row, err := dbs.queries.GetRegistryHostBackoff(ctx, host, string(class))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return BackoffState{}, false, nil
		}

		return BackoffState{}, false, fmt.Errorf("read host backoff: %w", err)
	}

	state := BackoffState{
		Attempt:       int(row.Attempt),
		NextAttemptAt: time.Unix(0, row.NextAttemptAt),
		SetAt:         time.Unix(0, row.SetAt),
	}

	if row.LastError.Valid {
		state.LastError = row.LastError.String
	}

	return state, true, nil
}

func (dbs *dbBackoffStore) Set(
	ctx context.Context,
	host string,
	class OpClass,
	state BackoffState,
) error {
	err := dbs.queries.UpsertRegistryHostBackoff(ctx, &db.UpsertRegistryHostBackoffParams{
		Host:          host,
		Class:         string(class),
		Attempt:       int64(state.Attempt),
		NextAttemptAt: state.NextAttemptAt.UnixNano(),
		SetAt:         state.SetAt.UnixNano(),
		LastError:     sql.NullString{String: state.LastError, Valid: state.LastError != ""},
		UpdatedAt:     state.SetAt.UnixNano(),
	})
	if err != nil {
		return fmt.Errorf("record host backoff: %w", err)
	}

	return nil
}

func (dbs *dbBackoffStore) ClearOlderThan(
	ctx context.Context,
	host string,
	class OpClass,
	startedAt time.Time,
) error {
	err := dbs.queries.DeleteRegistryHostBackoffOlderThan(
		ctx,
		host,
		string(class),
		startedAt.UnixNano(),
	)
	if err != nil {
		return fmt.Errorf("clear host backoff: %w", err)
	}

	return nil
}
