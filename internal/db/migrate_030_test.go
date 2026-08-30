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

// TestMigrate_030_PreservesAuditEventsAcrossTheRebuild is the guard for the one migration in this
// milestone that cannot be written as an ALTER.
//
// SQLite cannot widen a CHECK constraint in place, so 030 creates a new audit_events, copies every
// row, drops the old table and renames — a sequence in which a mistyped column list or a missing
// index silently costs an immutable log its contents. audit_events is the one table Runhold must
// never lose: it is the record of every mutation the product has ever performed, and external
// sinks read from it.
//
// It also has to carry migration 019's run_id column and its index through the rebuild. A naive
// create-copy-rename against 001's original schema would drop both, unlinking every scheduled
// action from the maintenance run that caused it.
func TestMigrate_030_PreservesAuditEventsAcrossTheRebuild(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	provider, err := goose.NewProvider(goose.DialectSQLite3, database, migrations.FS)
	if err != nil {
		t.Fatalf("create goose provider: %v", err)
	}

	_, err = provider.UpTo(ctx, 29)
	if err != nil {
		t.Fatalf("migrate to v29: %v", err)
	}

	// Two rows a pre-v0.6 controller could have written: an ordinary manual action, and a
	// scheduled one carrying the run_id that links it to its maintenance run.
	_, err = database.ExecContext(ctx,
		`INSERT INTO audit_events
		   (operation_id, trigger, actor, target_type, target_id, target_name, node_id,
		    action, prev_state, result, error_details, started_at, ended_at, run_id)
		 VALUES
		   (?, 'manual', 'alice', 'container', 'ctr-1', 'web', 'node-1',
		    'container.restart', '{"status":"running"}', 'success', NULL, '2026-01-01T00:00:00Z',
		    '2026-01-01T00:00:01Z', NULL),
		   (?, 'schedule', 'scheduler', 'service', 'svc-1', 'api', NULL,
		    'image.digest.refresh', NULL, 'failure', 'registry unreachable',
		    '2026-01-02T00:00:00Z', '2026-01-02T00:00:05Z', ?)`,
		"op-manual", "op-scheduled", "run-42",
	)
	if err != nil {
		t.Fatalf("seed pre-030 audit rows: %v", err)
	}

	_, err = provider.UpTo(ctx, 30)
	if err != nil {
		t.Fatalf("migrate to v30: %v", err)
	}

	var count int

	err = database.QueryRowContext(ctx, "SELECT COUNT(*) FROM audit_events").Scan(&count)
	if err != nil {
		t.Fatalf("count after v30: %v", err)
	}

	if count != 2 {
		t.Fatalf("audit rows after the rebuild: got %d, want 2", count)
	}

	// Every column, not merely the row count: a rebuild that copied columns in the wrong order
	// would preserve the count while scrambling what each event says.
	var (
		trigger, actor, targetType, targetID, targetName, nodeID string
		action, prevState, result, startedAt, endedAt            string
	)

	err = database.QueryRowContext(ctx,
		`SELECT trigger, actor, target_type, target_id, target_name, node_id,
		        action, prev_state, result, started_at, ended_at
		   FROM audit_events WHERE operation_id = ?`, "op-manual",
	).Scan(&trigger, &actor, &targetType, &targetID, &targetName, &nodeID,
		&action, &prevState, &result, &startedAt, &endedAt)
	if err != nil {
		t.Fatalf("read preserved manual event: %v", err)
	}

	for _, field := range []struct{ got, want, name string }{
		{trigger, "manual", "trigger"},
		{actor, "alice", "actor"},
		{targetType, "container", "target_type"},
		{targetID, "ctr-1", "target_id"},
		{targetName, "web", "target_name"},
		{nodeID, "node-1", "node_id"},
		{action, "container.restart", "action"},
		{prevState, `{"status":"running"}`, "prev_state"},
		{result, "success", "result"},
		{startedAt, "2026-01-01T00:00:00Z", "started_at"},
		{endedAt, "2026-01-01T00:00:01Z", "ended_at"},
	} {
		if field.got != field.want {
			t.Errorf("%s = %q, want %q", field.name, field.got, field.want)
		}
	}

	// Migration 019's column, which a naive rebuild off 001's schema would have dropped.
	var runID string

	err = database.QueryRowContext(ctx,
		"SELECT run_id FROM audit_events WHERE operation_id = ?", "op-scheduled",
	).Scan(&runID)
	if err != nil {
		t.Fatalf("read preserved run_id: %v", err)
	}

	if runID != "run-42" {
		t.Errorf("run_id = %q, want run-42 — the run↔audit link must survive the rebuild", runID)
	}

	// And every index the rebuild recreates, 019's included: without them the Activity page's
	// filters degrade to table scans on the largest table in the database, and the unique index on
	// operation_id is what makes the claim-append-delete primitive's exactly-once guarantee hold.
	for _, index := range []string{
		"idx_audit_events_operation_id",
		"idx_audit_events_started_at",
		"idx_audit_events_target",
		"idx_audit_events_actor",
		"idx_audit_events_run_id",
	} {
		assertIndexExists(t, ctx, database, index)
	}

	// The ids are copied explicitly, and the list endpoint orders by them: a rebuild that let
	// SQLite reassign them would silently reorder every operator's activity history.
	var firstID, secondID int64

	err = database.QueryRowContext(ctx,
		"SELECT id FROM audit_events WHERE operation_id = ?", "op-manual",
	).Scan(&firstID)
	if err != nil {
		t.Fatalf("read preserved id: %v", err)
	}

	err = database.QueryRowContext(ctx,
		"SELECT id FROM audit_events WHERE operation_id = ?", "op-scheduled",
	).Scan(&secondID)
	if err != nil {
		t.Fatalf("read preserved id: %v", err)
	}

	if firstID != 1 || secondID != 2 {
		t.Errorf("preserved ids = (%d, %d), want (1, 2)", firstID, secondID)
	}

	// The whole reason for the rebuild: the widened CHECKs now accept what v0.6 emits.
	_, err = database.ExecContext(ctx,
		`INSERT INTO audit_events
		   (operation_id, trigger, actor, target_type, target_id, action, result, started_at)
		 VALUES (?, 'manual', 'alice', 'volume', 'agent-1:data', 'volume.remove',
		         'indeterminate', '2026-01-03T00:00:00Z')`,
		"op-v06",
	)
	if err != nil {
		t.Fatalf("insert a v0.6 event the widened CHECKs must accept: %v", err)
	}

	// And still reject what they were never widened to: a target type nobody defined.
	_, err = database.ExecContext(ctx,
		`INSERT INTO audit_events
		   (operation_id, trigger, actor, target_type, target_id, action, result, started_at)
		 VALUES (?, 'manual', 'alice', 'not_a_target', 'x', 'x.remove', 'success',
		         '2026-01-03T00:00:00Z')`,
		"op-bogus",
	)
	if err == nil {
		t.Error("an unknown target_type must still be rejected by the rebuilt CHECK")
	}
}

// assertIndexExists fails when the named index is missing from the schema.
func assertIndexExists(t *testing.T, ctx context.Context, database *sql.DB, name string) {
	t.Helper()

	var found string

	err := database.QueryRowContext(ctx,
		"SELECT name FROM sqlite_master WHERE type = 'index' AND name = ?", name,
	).Scan(&found)
	if err != nil {
		t.Fatalf("index %q missing after the rebuild: %v", name, err)
	}
}
