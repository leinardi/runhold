// Benchmark touch: measures a change in a package nearly everything imports.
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

	_ "modernc.org/sqlite" // register "sqlite" driver
)

const (
	driverName        = "sqlite"
	pragmaWAL         = "PRAGMA journal_mode=WAL;"
	pragmaBusyTimeout = "PRAGMA busy_timeout=5000;"
	pragmaForeignKeys = "PRAGMA foreign_keys=ON;"
	pragmaSynchronous = "PRAGMA synchronous=NORMAL;"
	pragmaCacheSize   = "PRAGMA cache_size=-16384;"
	maxOpenConns      = 1
)

// Open opens a SQLite database at path with production-safe pragmas applied.
func Open(ctx context.Context, path string) (*sql.DB, error) {
	database, err := sql.Open(driverName, path)
	if err != nil {
		return nil, fmt.Errorf("open database %q: %w", path, err)
	}

	// SQLite is single-writer; one connection prevents busy-lock contention.
	database.SetMaxOpenConns(maxOpenConns)

	pragmas := []string{
		pragmaWAL,
		pragmaBusyTimeout,
		pragmaForeignKeys,
		pragmaSynchronous,
		pragmaCacheSize,
	}

	for _, pragma := range pragmas {
		_, err = database.ExecContext(ctx, pragma)
		if err != nil {
			return nil, fmt.Errorf("exec pragma %q: %w", pragma, err)
		}
	}

	return database, nil
}
