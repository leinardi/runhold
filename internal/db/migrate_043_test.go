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

package db_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/leinardi/runhold/internal/db/migrations"
)

// TestMigrate_043_AddsServicesCreatedAt checks a service that existed before the migration keeps
// every row with created_at NULL -- unknown, never backfilled from collected_at -- that the new
// column then stores a value, and that rolling back drops the column without losing a row.
func TestMigrate_043_AddsServicesCreatedAt(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	provider, err := goose.NewProvider(goose.DialectSQLite3, database, migrations.FS)
	if err != nil {
		t.Fatalf("create goose provider: %v", err)
	}

	_, err = provider.UpTo(ctx, 42)
	if err != nil {
		t.Fatalf("migrate to v42: %v", err)
	}

	_, err = database.ExecContext(ctx,
		`INSERT INTO services (service_id, name, mode, image_ref, collected_at)
		 VALUES ('svc-old', 'web', 'replicated', 'nginx:latest', '2026-05-01T00:00:00Z')`)
	if err != nil {
		t.Fatalf("seed service: %v", err)
	}

	_, err = provider.UpTo(ctx, 43)
	if err != nil {
		t.Fatalf("migrate to v43: %v", err)
	}

	var createdAt sql.NullString

	err = database.QueryRowContext(ctx,
		"SELECT created_at FROM services WHERE service_id = 'svc-old'",
	).Scan(&createdAt)
	if err != nil {
		t.Fatalf("read created_at after v43: %v", err)
	}

	if createdAt.Valid {
		t.Errorf("created_at of a pre-existing service = %q, want NULL (unknown)", createdAt.String)
	}

	_, err = database.ExecContext(ctx,
		"UPDATE services SET created_at = '2026-04-02T09:30:00Z' WHERE service_id = 'svc-old'")
	if err != nil {
		t.Fatalf("store created_at: %v", err)
	}

	_, err = provider.Down(ctx)
	if err != nil {
		t.Fatalf("roll back v43: %v", err)
	}

	var count int

	err = database.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM pragma_table_info('services') WHERE name = 'created_at'",
	).Scan(&count)
	if err != nil {
		t.Fatalf("inspect services columns after rollback: %v", err)
	}

	if count != 0 {
		t.Errorf("created_at column count after rollback = %d, want 0", count)
	}

	err = database.QueryRowContext(ctx, "SELECT COUNT(*) FROM services").Scan(&count)
	if err != nil {
		t.Fatalf("count services after rollback: %v", err)
	}

	if count != 1 {
		t.Errorf("services after rollback = %d, want 1", count)
	}
}
