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

// TestMigrate_044_AddsContainersExitState checks a container that existed before the migration
// keeps its row with exit_code, oom_killed and error all NULL -- unknown, never a clean exit --
// that the new columns then store values, and that rolling back drops them without losing a row.
func TestMigrate_044_AddsContainersExitState(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	provider, err := goose.NewProvider(goose.DialectSQLite3, database, migrations.FS)
	if err != nil {
		t.Fatalf("create goose provider: %v", err)
	}

	_, err = provider.UpTo(ctx, 43)
	if err != nil {
		t.Fatalf("migrate to v43: %v", err)
	}

	_, err = database.ExecContext(ctx,
		`INSERT INTO containers (container_id, name, image_ref, status, collected_at)
		 VALUES ('ctr-old', 'web', 'nginx:latest', 'exited', '2026-05-01T00:00:00Z')`)
	if err != nil {
		t.Fatalf("seed container: %v", err)
	}

	_, err = provider.UpTo(ctx, 44)
	if err != nil {
		t.Fatalf("migrate to v44: %v", err)
	}

	var (
		exitCode  sql.NullInt64
		oomKilled sql.NullInt64
		errText   sql.NullString
	)

	err = database.QueryRowContext(ctx,
		"SELECT exit_code, oom_killed, error FROM containers WHERE container_id = 'ctr-old'",
	).Scan(&exitCode, &oomKilled, &errText)
	if err != nil {
		t.Fatalf("read exit state after v44: %v", err)
	}

	if exitCode.Valid || oomKilled.Valid || errText.Valid {
		t.Errorf("exit state of a pre-existing container = %v/%v/%v, want all NULL (unknown)",
			exitCode, oomKilled, errText)
	}

	_, err = database.ExecContext(ctx,
		`UPDATE containers SET exit_code = 137, oom_killed = 1, error = 'boom'
		 WHERE container_id = 'ctr-old'`)
	if err != nil {
		t.Fatalf("store exit state: %v", err)
	}

	_, err = provider.Down(ctx)
	if err != nil {
		t.Fatalf("roll back v44: %v", err)
	}

	var count int

	err = database.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pragma_table_info('containers')
		 WHERE name IN ('exit_code', 'oom_killed', 'error')`,
	).Scan(&count)
	if err != nil {
		t.Fatalf("inspect containers columns after rollback: %v", err)
	}

	if count != 0 {
		t.Errorf("exit-state column count after rollback = %d, want 0", count)
	}

	err = database.QueryRowContext(ctx, "SELECT COUNT(*) FROM containers").Scan(&count)
	if err != nil {
		t.Fatalf("count containers after rollback: %v", err)
	}

	if count != 1 {
		t.Errorf("containers after rollback = %d, want 1", count)
	}
}
