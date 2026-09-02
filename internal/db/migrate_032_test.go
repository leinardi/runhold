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
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/leinardi/runhold/internal/db/migrations"
)

// TestMigrate_032_PreservesHistoryAndBackfillsTheVocabulary guards the second rebuild of this
// milestone.
//
// SQLite cannot add a CHECK in place, so 032 creates a new image_update_history, copies every row,
// drops the old table and renames. Two things can go wrong in that sequence and only one of them
// is loud: a mistyped column list scrambles what each run says, and a value the new CHECK rejects
// fails the migration outright — which, since migrations run at startup, takes the controller down
// on a database that was working a moment earlier. The copy is written as a backfill for exactly
// that reason, and this proves both halves.
func TestMigrate_032_PreservesHistoryAndBackfillsTheVocabulary(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	provider, err := goose.NewProvider(goose.DialectSQLite3, database, migrations.FS)
	if err != nil {
		t.Fatalf("create goose provider: %v", err)
	}

	_, err = provider.UpTo(ctx, 31)
	if err != nil {
		t.Fatalf("migrate to v31: %v", err)
	}

	// Three rows a pre-v0.6 controller could have written, plus one that no build writes on
	// purpose: the old column carried no constraint at all, so nothing stopped a value like this
	// from being stored.
	//
	// Seeded through placeholders rather than inline literals so a NULL column is a nil argument:
	// the columns are positional, and a hand-written VALUES list with several nulls in a row is
	// exactly where a miscount hides.
	const seed = `INSERT INTO image_update_history
	   (id, service_id, image_ref, old_digest, new_digest, outcome,
	    failure_class, failure_detail, actor, started_at, finished_at)
	 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	for _, row := range []struct {
		id            string
		serviceID     string
		imageRef      string
		oldDigest     any
		newDigest     any
		outcome       string
		failureClass  any
		failureDetail any
		actor         string
		startedAt     int64
		finishedAt    int64
	}{
		{
			id: "run-1", serviceID: "svc-1", imageRef: "registry.example/api:1",
			oldDigest: "sha256:old", newDigest: "sha256:new", outcome: "applied",
			actor: "alice", startedAt: 1000, finishedAt: 1005,
		},
		{
			id: "run-2", serviceID: "svc-1", imageRef: "registry.example/api:1",
			oldDigest: "sha256:old", outcome: "failed",
			failureClass: "auth", failureDetail: "registry refused the credential",
			actor: "scheduler", startedAt: 2000, finishedAt: 2003,
		},
		{
			id: "run-3", serviceID: "svc-2", imageRef: "registry.example/web:2",
			outcome:      "skipped",
			failureClass: "no_remote_digest", failureDetail: "registry unreachable",
			actor: "scheduler", startedAt: 3000, finishedAt: 3001,
		},
		{
			id: "run-4", serviceID: "svc-2", imageRef: "registry.example/web:2",
			outcome: "weird",
			actor:   "scheduler", startedAt: 4000, finishedAt: 4001,
		},
	} {
		_, err = database.ExecContext(ctx, seed,
			row.id, row.serviceID, row.imageRef, row.oldDigest, row.newDigest, row.outcome,
			row.failureClass, row.failureDetail, row.actor, row.startedAt, row.finishedAt)
		if err != nil {
			t.Fatalf("seed pre-032 history row %q: %v", row.id, err)
		}
	}

	_, err = provider.UpTo(ctx, 32)
	if err != nil {
		t.Fatalf("migrate to v32: %v", err)
	}

	var count int

	err = database.QueryRowContext(ctx, "SELECT COUNT(*) FROM image_update_history").Scan(&count)
	if err != nil {
		t.Fatalf("count after v32: %v", err)
	}

	const seeded = 4

	if count != seeded {
		t.Fatalf("history rows after the rebuild: got %d, want %d", count, seeded)
	}

	// Every column of one row, not merely the count: a rebuild that copied columns in the wrong
	// order would keep the count while scrambling which digest each run landed.
	var (
		serviceID, imageRef, oldDigest, newDigest, outcome, actor string
		startedAt, finishedAt                                     int64
	)

	err = database.QueryRowContext(ctx,
		`SELECT service_id, image_ref, old_digest, new_digest, outcome, actor,
		        started_at, finished_at
		   FROM image_update_history WHERE id = 'run-1'`,
	).Scan(&serviceID, &imageRef, &oldDigest, &newDigest, &outcome, &actor,
		&startedAt, &finishedAt)
	if err != nil {
		t.Fatalf("read preserved run: %v", err)
	}

	for _, field := range []struct{ got, want, name string }{
		{serviceID, "svc-1", "service_id"},
		{imageRef, "registry.example/api:1", "image_ref"},
		{oldDigest, "sha256:old", "old_digest"},
		{newDigest, "sha256:new", "new_digest"},
		{outcome, "applied", "outcome"},
		{actor, "alice", "actor"},
	} {
		if field.got != field.want {
			t.Errorf("%s = %q, want %q", field.name, field.got, field.want)
		}
	}

	if startedAt != 1000 || finishedAt != 1005 {
		t.Errorf("timestamps = (%d, %d), want (1000, 1005)", startedAt, finishedAt)
	}

	// The unclassifiable row survived as `failed`. It could not stay as it was — the new CHECK
	// rejects it — and dropping it would have deleted history, so it lands on the value that
	// understates rather than one that claims a refresh applied.
	err = database.QueryRowContext(ctx,
		"SELECT outcome FROM image_update_history WHERE id = 'run-4'").Scan(&outcome)
	if err != nil {
		t.Fatalf("read backfilled run: %v", err)
	}

	if outcome != "failed" {
		t.Errorf("backfilled outcome = %q, want failed", outcome)
	}

	// Both indexes are back: the rebuild drops them with the old table, and a lookup by service or
	// by image is what every history view does.
	var indexes int

	err = database.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master
		  WHERE type = 'index' AND tbl_name = 'image_update_history'
		    AND name IN ('idx_image_update_history_service', 'idx_image_update_history_image')`,
	).Scan(&indexes)
	if err != nil {
		t.Fatalf("count indexes: %v", err)
	}

	const wantIndexes = 2

	if indexes != wantIndexes {
		t.Errorf("indexes after the rebuild: got %d, want %d", indexes, wantIndexes)
	}
}
