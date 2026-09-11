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

// Package dbtest hands unit tests a fresh in-memory SQLite database that already carries the full
// migrated schema.
//
// Running every goose migration for each test is the dominant cost of the unit suite under the race
// detector, because the pure-Go SQLite engine is instrumented end to end. The migrations therefore
// run once per test binary; each Open deserializes a copy of that image into its own connection.
package dbtest

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/leinardi/runhold/internal/db"
)

const memoryPath = ":memory:"

// reappliedPragmas are the settings db.Open applies that sqlite3_deserialize can reset, because it
// reopens the main schema. Keep them in step with the pragma constants in internal/db/db.go.
// journal_mode=WAL is left out: an in-memory database never runs in WAL mode.
var reappliedPragmas = []string{
	"PRAGMA busy_timeout=5000;",
	"PRAGMA foreign_keys=ON;",
	"PRAGMA synchronous=NORMAL;",
	"PRAGMA cache_size=-16384;",
}

var errNoSerialization = errors.New("sqlite driver connection does not support serialization")

// serializer is the part of the modernc.org/sqlite driver connection this package relies on.
type serializer interface {
	Serialize() ([]byte, error)
	Deserialize(buf []byte) error
}

// template is the migrated database image, built once per test binary. Deserialize copies the image
// into memory SQLite owns, so parallel tests can share it.
var template struct {
	once  sync.Once
	image []byte
	err   error
}

// Open returns a fresh in-memory database with every migration applied. The database is closed when
// the test ends, and nothing written to it is visible to any other Open.
func Open(tb testing.TB) *sql.DB {
	tb.Helper()

	image, err := migratedImage()
	if err != nil {
		tb.Fatalf("build migrated database image: %v", err)
	}

	ctx := context.Background()

	database, err := db.Open(ctx, memoryPath)
	if err != nil {
		tb.Fatalf("open db: %v", err)
	}

	tb.Cleanup(func() { _ = database.Close() })

	err = withDriverConn(ctx, database, func(conn serializer) error {
		deserializeErr := conn.Deserialize(image)
		if deserializeErr != nil {
			return fmt.Errorf("deserialize: %w", deserializeErr)
		}

		return nil
	})
	if err != nil {
		tb.Fatalf("load migrated database image: %v", err)
	}

	for _, pragma := range reappliedPragmas {
		_, err = database.ExecContext(ctx, pragma)
		if err != nil {
			tb.Fatalf("exec pragma %q: %v", pragma, err)
		}
	}

	return database
}

// Queries is Open wrapped in the sqlc query layer.
func Queries(tb testing.TB) *db.Queries {
	tb.Helper()

	return db.New(Open(tb))
}

func migratedImage() ([]byte, error) {
	template.once.Do(func() {
		template.image, template.err = buildImage(context.Background())
	})

	return template.image, template.err
}

func buildImage(ctx context.Context) ([]byte, error) {
	database, err := db.Open(ctx, memoryPath)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	defer func() { _ = database.Close() }()

	err = db.Migrate(ctx, database)
	if err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}

	var image []byte

	err = withDriverConn(ctx, database, func(conn serializer) error {
		serialized, serializeErr := conn.Serialize()
		if serializeErr != nil {
			return fmt.Errorf("serialize: %w", serializeErr)
		}

		image = serialized

		return nil
	})
	if err != nil {
		return nil, err
	}

	return image, nil
}

// withDriverConn runs use against the driver connection behind database. db.Open caps the pool at one
// connection, and for an in-memory database that connection is the database itself, so releasing it
// back to the pool keeps its contents.
func withDriverConn(ctx context.Context, database *sql.DB, use func(conn serializer) error) error {
	conn, err := database.Conn(ctx)
	if err != nil {
		return fmt.Errorf("acquire connection: %w", err)
	}

	defer func() { _ = conn.Close() }()

	err = conn.Raw(func(driverConn any) error {
		sqliteConn, ok := driverConn.(serializer)
		if !ok {
			return errNoSerialization
		}

		return use(sqliteConn)
	})
	if err != nil {
		return fmt.Errorf("driver connection: %w", err)
	}

	return nil
}
