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

// TestMigrate_036_AddsImageSizeWithoutDisturbingChecks covers the one thing an ALTER on this table
// can get wrong: image_checks is written on every check of every reference, so a migration that
// rewrote it, or that gave the new column a default, would either lose state or claim every
// reference a pre-036 controller recorded weighs nothing.
//
// NULL is the answer for a row nobody has sized yet, and it has to stay NULL until a check writes
// one — "unknown" and "zero bytes" are different facts, and the UI renders them differently.
func TestMigrate_036_AddsImageSizeWithoutDisturbingChecks(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	provider, err := goose.NewProvider(goose.DialectSQLite3, database, migrations.FS)
	if err != nil {
		t.Fatalf("create goose provider: %v", err)
	}

	_, err = provider.UpTo(ctx, 35)
	if err != nil {
		t.Fatalf("migrate to v35: %v", err)
	}

	// A row a pre-036 controller wrote: a successful check with no size, because no controller
	// asked the registry for one yet.
	_, err = database.ExecContext(
		ctx,
		`INSERT INTO image_checks (image_ref, platform, remote_digest, last_check_at, last_success_at)
		 VALUES (?, 'linux/amd64', 'sha256:aaaa', 1700000000, 1700000000)`,
		"docker.io/library/nginx:1.2.3",
	)
	if err != nil {
		t.Fatalf("seed pre-036 image check: %v", err)
	}

	_, err = provider.UpTo(ctx, 36)
	if err != nil {
		t.Fatalf("migrate to v36: %v", err)
	}

	var (
		digest string
		size   sql.NullInt64
	)

	err = database.QueryRowContext(ctx,
		"SELECT remote_digest, size_bytes FROM image_checks WHERE image_ref = ?",
		"docker.io/library/nginx:1.2.3",
	).Scan(&digest, &size)
	if err != nil {
		t.Fatalf("read image check after v36: %v", err)
	}

	if digest != "sha256:aaaa" {
		t.Errorf(
			"remote_digest = %q, want sha256:aaaa: the ALTER must not rewrite existing state",
			digest,
		)
	}

	if size.Valid {
		t.Errorf("size_bytes = %d, want NULL: an unsized row is unknown, not zero", size.Int64)
	}

	// A check that did establish a size stores it, including the honest zero a scratch image has.
	_, err = database.ExecContext(ctx,
		`INSERT INTO image_checks (image_ref, platform, remote_digest, last_check_at, size_bytes)
		 VALUES (?, 'linux/amd64', 'sha256:bbbb', 1700000100, 0)`,
		"docker.io/library/scratch:1",
	)
	if err != nil {
		t.Fatalf("insert sized image check: %v", err)
	}

	err = database.QueryRowContext(ctx,
		"SELECT size_bytes FROM image_checks WHERE image_ref = ?",
		"docker.io/library/scratch:1",
	).Scan(&size)
	if err != nil {
		t.Fatalf("read sized image check: %v", err)
	}

	if !size.Valid || size.Int64 != 0 {
		t.Errorf("size_bytes = %v, want a valid 0: zero bytes is an answer", size)
	}
}

// TestMigrate_036_DownRemovesOnlyTheColumn: Down has to leave the table every earlier migration
// built, because rolling back a size column must not cost the controller its image checks.
func TestMigrate_036_DownRemovesOnlyTheColumn(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	provider, err := goose.NewProvider(goose.DialectSQLite3, database, migrations.FS)
	if err != nil {
		t.Fatalf("create goose provider: %v", err)
	}

	_, err = provider.UpTo(ctx, 36)
	if err != nil {
		t.Fatalf("migrate to v36: %v", err)
	}

	_, err = database.ExecContext(ctx,
		`INSERT INTO image_checks (image_ref, platform, remote_digest, last_check_at, size_bytes)
		 VALUES (?, 'linux/amd64', 'sha256:aaaa', 1700000000, 12345)`,
		"docker.io/library/nginx:1.2.3",
	)
	if err != nil {
		t.Fatalf("seed image check: %v", err)
	}

	_, err = provider.DownTo(ctx, 35)
	if err != nil {
		t.Fatalf("migrate down to v35: %v", err)
	}

	var digest string

	err = database.QueryRowContext(ctx,
		"SELECT remote_digest FROM image_checks WHERE image_ref = ?",
		"docker.io/library/nginx:1.2.3",
	).Scan(&digest)
	if err != nil {
		t.Fatalf("read image check after down: %v", err)
	}

	if digest != "sha256:aaaa" {
		t.Errorf("remote_digest = %q, want sha256:aaaa", digest)
	}

	var count int

	err = database.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM pragma_table_info('image_checks') WHERE name = 'size_bytes'",
	).Scan(&count)
	if err != nil {
		t.Fatalf("inspect image_checks columns: %v", err)
	}

	if count != 0 {
		t.Errorf("size_bytes column count after down = %d, want 0", count)
	}
}
