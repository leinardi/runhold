/*
 * Copyright 2026 Roberto Leinardi.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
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
