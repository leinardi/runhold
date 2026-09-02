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

// TestMigrate_034_PreservesHistoryAndBackfillsTheTarget: the rebuild that lets a Compose workload
// have a refresh history at all.
//
// `service_id TEXT NOT NULL` is what made this a rebuild rather than an ALTER, and a rebuild is
// where a mistyped column list silently rewrites what every past run says. Every existing row must
// come back intact, attributed to the target it always had.
func TestMigrate_034_PreservesHistoryAndBackfillsTheTarget(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	provider, err := goose.NewProvider(goose.DialectSQLite3, database, migrations.FS)
	if err != nil {
		t.Fatalf("create goose provider: %v", err)
	}

	_, err = provider.UpTo(ctx, 33)
	if err != nil {
		t.Fatalf("migrate to v33: %v", err)
	}

	const seed = `INSERT INTO image_update_history
	   (id, service_id, image_ref, old_digest, new_digest, outcome,
	    failure_class, failure_detail, actor, started_at, finished_at)
	 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	_, err = database.ExecContext(ctx, seed,
		"run-1", "svc-1", "registry.example/api:1", "sha256:old", "sha256:new", "applied",
		nil, nil, "alice", 1000, 1005)
	if err != nil {
		t.Fatalf("seed pre-034 history row: %v", err)
	}

	_, err = provider.UpTo(ctx, 34)
	if err != nil {
		t.Fatalf("migrate to v34: %v", err)
	}

	var (
		targetType, targetID, imageRef, oldDigest, newDigest, outcome, actor string
		targetName                                                           *string
		startedAt, finishedAt                                                int64
	)

	err = database.QueryRowContext(ctx,
		`SELECT target_type, target_id, target_name, image_ref, old_digest, new_digest,
		        outcome, actor, started_at, finished_at
		   FROM image_update_history WHERE id = 'run-1'`,
	).Scan(&targetType, &targetID, &targetName, &imageRef, &oldDigest, &newDigest,
		&outcome, &actor, &startedAt, &finishedAt)
	if err != nil {
		t.Fatalf("read migrated run: %v", err)
	}

	for _, field := range []struct{ got, want, name string }{
		{targetType, "service", "target_type"},
		{targetID, "svc-1", "target_id"},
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

	// Deliberately null: the run never recorded a name, and filling it from today's services would
	// attribute a name to a run that happened when the service may have been called something else.
	if targetName != nil {
		t.Errorf("target_name = %q, want null for a run that predates generic targets", *targetName)
	}

	if startedAt != 1000 || finishedAt != 1005 {
		t.Errorf("timestamps = (%d, %d), want (1000, 1005)", startedAt, finishedAt)
	}

	// A Compose workload has no service ID, so this insert is the whole reason for the rebuild: it
	// could not have been written against the old table at all.
	_, err = database.ExecContext(ctx,
		`INSERT INTO image_update_history
		   (id, target_type, target_id, target_name, image_ref, outcome, actor, started_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		"run-2", "compose_service", "cmp_media_web", "media/web",
		"registry.example/web:1", "applied", "scheduler", 2000)
	if err != nil {
		t.Fatalf("insert a Compose run: %v", err)
	}

	// And a target type outside the vocabulary is refused, so a typo cannot produce history that
	// belongs to nothing.
	_, err = database.ExecContext(ctx,
		`INSERT INTO image_update_history
		   (id, target_type, target_id, image_ref, outcome, actor, started_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"run-3", "compose-service", "cmp_x", "registry.example/x:1", "applied", "scheduler", 3000)
	if err == nil {
		t.Error("a target type outside the vocabulary was accepted")
	}

	var indexes int

	err = database.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master
		  WHERE type = 'index' AND tbl_name = 'image_update_history'
		    AND name IN ('idx_image_update_history_target', 'idx_image_update_history_image')`,
	).Scan(&indexes)
	if err != nil {
		t.Fatalf("count indexes: %v", err)
	}

	const wantIndexes = 2

	if indexes != wantIndexes {
		t.Errorf("indexes after the rebuild: got %d, want %d", indexes, wantIndexes)
	}
}
