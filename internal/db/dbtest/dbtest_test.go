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

package dbtest_test

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

func freshlyMigratedDB(t *testing.T) *sql.DB {
	t.Helper()

	database, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { _ = database.Close() })

	err = db.Migrate(context.Background(), database)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	return database
}

func schemaRows(t *testing.T, database *sql.DB) []string {
	t.Helper()

	rows, err := database.QueryContext(context.Background(),
		`SELECT type, name, tbl_name, COALESCE(sql, '') FROM sqlite_schema ORDER BY type, name`)
	if err != nil {
		t.Fatalf("query schema: %v", err)
	}

	defer func() { _ = rows.Close() }()

	var schema []string

	for rows.Next() {
		var kind, name, table, statement string

		err = rows.Scan(&kind, &name, &table, &statement)
		if err != nil {
			t.Fatalf("scan schema row: %v", err)
		}

		schema = append(schema, strings.Join([]string{kind, name, table, statement}, "|"))
	}

	err = rows.Err()
	if err != nil {
		t.Fatalf("iterate schema: %v", err)
	}

	return schema
}

func migrationVersion(t *testing.T, database *sql.DB) int64 {
	t.Helper()

	var version int64

	err := database.QueryRowContext(context.Background(), `SELECT MAX(version_id) FROM goose_db_version`).
		Scan(&version)
	if err != nil {
		t.Fatalf("read migration version: %v", err)
	}

	return version
}

func TestOpen_MatchesAFreshMigration(t *testing.T) {
	t.Parallel()

	want := freshlyMigratedDB(t)
	got := dbtest.Open(t)

	wantSchema := schemaRows(t, want)
	if len(wantSchema) == 0 {
		t.Fatal("fresh migration produced no schema")
	}

	if gotSchema := schemaRows(t, got); !slices.Equal(gotSchema, wantSchema) {
		t.Fatalf("schema differs from a fresh migration:\ngot  %q\nwant %q", gotSchema, wantSchema)
	}

	gotVersion := migrationVersion(t, got)
	wantVersion := migrationVersion(t, want)

	if gotVersion != wantVersion {
		t.Fatalf("migration version = %d, want %d", gotVersion, wantVersion)
	}
}

func TestOpen_KeepsConnectionPragmas(t *testing.T) {
	t.Parallel()

	database := dbtest.Open(t)

	for pragma, want := range map[string]int64{
		"foreign_keys": 1,
		"busy_timeout": 5000,
		"synchronous":  1, // NORMAL
		"cache_size":   -16384,
	} {
		var got int64

		err := database.QueryRowContext(context.Background(), "PRAGMA "+pragma).Scan(&got)
		if err != nil {
			t.Fatalf("read pragma %s: %v", pragma, err)
		}

		if got != want {
			t.Errorf("pragma %s = %d, want %d", pragma, got, want)
		}
	}
}

func TestOpen_EnforcesForeignKeys(t *testing.T) {
	t.Parallel()

	database := dbtest.Open(t)
	ctx := context.Background()

	_, err := database.ExecContext(ctx, `
		CREATE TABLE fk_parent (id INTEGER PRIMARY KEY);
		CREATE TABLE fk_child (parent_id INTEGER NOT NULL REFERENCES fk_parent (id));`)
	if err != nil {
		t.Fatalf("create tables: %v", err)
	}

	_, err = database.ExecContext(ctx, `INSERT INTO fk_child (parent_id) VALUES (42)`)
	if err == nil {
		t.Fatal("insert referencing a missing parent succeeded; foreign keys are not enforced")
	}
}

func TestOpen_IsolatesEachDatabase(t *testing.T) {
	t.Parallel()

	first := dbtest.Open(t)
	second := dbtest.Open(t)
	ctx := context.Background()

	_, err := first.ExecContext(ctx, `CREATE TABLE isolation_probe (id INTEGER PRIMARY KEY)`)
	if err != nil {
		t.Fatalf("create table: %v", err)
	}

	var count int

	err = second.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_schema WHERE name = 'isolation_probe'`).
		Scan(&count)
	if err != nil {
		t.Fatalf("query schema: %v", err)
	}

	if count != 0 {
		t.Fatal("a table created in one database is visible in another")
	}
}

func TestOpen_MigrateIsANoOp(t *testing.T) {
	t.Parallel()

	database := dbtest.Open(t)
	before := migrationVersion(t, database)

	err := db.Migrate(context.Background(), database)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	if after := migrationVersion(t, database); after != before {
		t.Fatalf("migration version moved from %d to %d", before, after)
	}
}

func TestQueries_UsesAMigratedDatabase(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	_, err := queries.ListAgents(context.Background())
	if err != nil {
		t.Fatalf("list agents: %v", err)
	}
}
