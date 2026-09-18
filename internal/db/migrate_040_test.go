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

// TestMigrate_040_ExistingAuditEventsHaveNoOutcome: the column is added without a backfill because
// there is nothing to backfill with. An event recorded before the outcome existed says only what it
// said then, and inventing a phrase for it would put words in the record's mouth. The console falls
// back to errorDetails, then to targetType · trigger, for exactly these rows.
func TestMigrate_040_ExistingAuditEventsHaveNoOutcome(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	provider, err := goose.NewProvider(goose.DialectSQLite3, database, migrations.FS)
	if err != nil {
		t.Fatalf("create goose provider: %v", err)
	}

	_, err = provider.UpTo(ctx, 39)
	if err != nil {
		t.Fatalf("migrate to v39: %v", err)
	}

	_, err = database.ExecContext(ctx,
		`INSERT INTO audit_events
		 (operation_id, trigger, actor, target_type, target_id, action, result, started_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		"op-pre-040", "manual", "roberto", "container", "ctr-1", "container.restart",
		"success", "2026-01-01T00:00:00Z",
	)
	if err != nil {
		t.Fatalf("seed pre-040 audit event: %v", err)
	}

	_, err = provider.UpTo(ctx, 40)
	if err != nil {
		t.Fatalf("migrate to v40: %v", err)
	}

	var outcome sql.NullString

	err = database.QueryRowContext(ctx,
		"SELECT outcome FROM audit_events WHERE operation_id = ?", "op-pre-040",
	).Scan(&outcome)
	if err != nil {
		t.Fatalf("read outcome: %v", err)
	}

	if outcome.Valid {
		t.Errorf("outcome = %q, want NULL for a row that predates the column", outcome.String)
	}

	// The row survives the rollback; only the column goes.
	_, err = provider.Down(ctx)
	if err != nil {
		t.Fatalf("roll back v40: %v", err)
	}

	var count int

	err = database.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM pragma_table_info('audit_events') WHERE name = 'outcome'",
	).Scan(&count)
	if err != nil {
		t.Fatalf("inspect audit_events columns after rollback: %v", err)
	}

	if count != 0 {
		t.Errorf("outcome column count after rollback = %d, want 0", count)
	}

	err = database.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_events").Scan(&count)
	if err != nil {
		t.Fatalf("count audit events after rollback: %v", err)
	}

	if count != 1 {
		t.Errorf("audit events after rollback = %d, want 1", count)
	}
}
