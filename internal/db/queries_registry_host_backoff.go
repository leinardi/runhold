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

// UpsertRegistryHostBackoffParams holds the parameters for UpsertRegistryHostBackoff.
// Every timestamp is Unix nanoseconds.
type UpsertRegistryHostBackoffParams struct {
	Host          string
	Class         string
	Attempt       int64
	NextAttemptAt int64
	SetAt         int64
	LastError     sql.NullString
	UpdatedAt     int64
}

// UpsertRegistryHostBackoff records or replaces the backoff for one (host, class) pair.
func (qrs *Queries) UpsertRegistryHostBackoff(
	ctx context.Context,
	params *UpsertRegistryHostBackoffParams,
) error {
	err := qrs.generated.UpsertRegistryHostBackoff(ctx, sqlcgen.UpsertRegistryHostBackoffParams{
		Host:          params.Host,
		Class:         params.Class,
		Attempt:       params.Attempt,
		NextAttemptAt: params.NextAttemptAt,
		SetAt:         params.SetAt,
		LastError:     params.LastError,
		UpdatedAt:     params.UpdatedAt,
	})
	if err != nil {
		return fmt.Errorf("upsert registry host backoff %q %s: %w", params.Host, params.Class, err)
	}

	return nil
}

// GetRegistryHostBackoff returns the backoff for one (host, class) pair, or
// sql.ErrNoRows when the host is not backed off.
func (qrs *Queries) GetRegistryHostBackoff(
	ctx context.Context,
	host, class string,
) (*RegistryHostBackoff, error) {
	row, err := qrs.generated.GetRegistryHostBackoff(ctx, sqlcgen.GetRegistryHostBackoffParams{
		Host:  host,
		Class: class,
	})
	if err != nil {
		return nil, fmt.Errorf("get registry host backoff %q %s: %w", host, class, err)
	}

	result := registryHostBackoffFromRow(&row)

	return &result, nil
}

// ListRegistryHostBackoffs returns every recorded backoff.
func (qrs *Queries) ListRegistryHostBackoffs(ctx context.Context) ([]RegistryHostBackoff, error) {
	rows, err := qrs.generated.ListRegistryHostBackoffs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list registry host backoffs: %w", err)
	}

	backoffs := make([]RegistryHostBackoff, 0, len(rows))

	for idx := range rows {
		backoffs = append(backoffs, registryHostBackoffFromRow(&rows[idx]))
	}

	return backoffs, nil
}

// DeleteRegistryHostBackoffOlderThan clears the backoff for one (host, class)
// pair only when it was recorded before startedAt (Unix nanoseconds).
//
// This is the only delete the table has. A success clears the backoff it
// outlived and no other: a request that started before a concurrent 429
// describes an earlier moment, and letting it clear the newer backoff would
// resume hammering a registry that just asked Runhold to stop.
func (qrs *Queries) DeleteRegistryHostBackoffOlderThan(
	ctx context.Context,
	host, class string,
	startedAt int64,
) error {
	err := qrs.generated.DeleteRegistryHostBackoffOlderThan(
		ctx,
		sqlcgen.DeleteRegistryHostBackoffOlderThanParams{
			Host:  host,
			Class: class,
			SetAt: startedAt,
		},
	)
	if err != nil {
		return fmt.Errorf("clear registry host backoff %q %s: %w", host, class, err)
	}

	return nil
}

func registryHostBackoffFromRow(row *sqlcgen.RegistryHostBackoff) RegistryHostBackoff {
	return RegistryHostBackoff{
		Host:          row.Host,
		Class:         row.Class,
		Attempt:       row.Attempt,
		NextAttemptAt: row.NextAttemptAt,
		SetAt:         row.SetAt,
		LastError:     row.LastError,
		UpdatedAt:     row.UpdatedAt,
	}
}
