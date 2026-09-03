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

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/migrations"
)

// TestMigrate_035_AddsReleaseDetectionTables covers the schema release detection is built on: the
// tables appear, what was already there is untouched, and Down removes exactly what Up added.
//
// The column split matters more than the columns: detection state and the delivery watermark live
// in one row with two owners, and a row can carry a detected major with no watermark — the
// "found but not yet notified" state the notifier acts on.
func TestMigrate_035_AddsReleaseDetectionTables(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	provider, err := goose.NewProvider(goose.DialectSQLite3, database, migrations.FS)
	if err != nil {
		t.Fatalf("create goose provider: %v", err)
	}

	_, err = provider.UpTo(ctx, 34)
	if err != nil {
		t.Fatalf("migrate to v34: %v", err)
	}

	// A pre-035 controller has image checks but no release rows; the reference below is the one
	// the release row seeded after the migration belongs to.
	_, err = database.ExecContext(ctx,
		`INSERT INTO image_checks (image_ref, platform, remote_digest, last_check_at)
		 VALUES (?, 'linux/amd64', 'sha256:aaaa', 1700000000)`,
		"docker.io/library/nginx:1.2.3",
	)
	if err != nil {
		t.Fatalf("seed pre-035 image check: %v", err)
	}

	_, err = provider.UpTo(ctx, 35)
	if err != nil {
		t.Fatalf("migrate to v35: %v", err)
	}

	// The pre-existing row is untouched: 035 adds tables and must not rewrite anything.
	var digest string

	err = database.QueryRowContext(ctx,
		"SELECT remote_digest FROM image_checks WHERE image_ref = ?",
		"docker.io/library/nginx:1.2.3",
	).Scan(&digest)
	if err != nil {
		t.Fatalf("read image check after v35: %v", err)
	}

	if digest != "sha256:aaaa" {
		t.Errorf("remote_digest = %q, want sha256:aaaa", digest)
	}

	assertIndexExists(t, ctx, database, "idx_image_release_checks_repository")

	// Detection state and the delivery watermark are separate column groups with separate writers;
	// a row can carry a detected major with no watermark, which is exactly the "found but not yet
	// notified" state the notifier acts on.
	_, err = database.ExecContext(ctx,
		`INSERT INTO image_release_checks
		   (image_ref, repository, running_tag, status, latest_major, checked_at)
		 VALUES (?, ?, '1.2.3', 'major-available', '2.0.0', 1700000000)`,
		"docker.io/library/nginx:1.2.3", "docker.io/library/nginx",
	)
	if err != nil {
		t.Fatalf("insert release check: %v", err)
	}

	var (
		candidates    string
		notifiedMajor *string
	)

	err = database.QueryRowContext(ctx,
		"SELECT candidates_json, notified_major FROM image_release_checks WHERE image_ref = ?",
		"docker.io/library/nginx:1.2.3",
	).Scan(&candidates, &notifiedMajor)
	if err != nil {
		t.Fatalf("read release check: %v", err)
	}

	if candidates != "[]" {
		t.Errorf("candidates_json default = %q, want []", candidates)
	}

	if notifiedMajor != nil {
		t.Errorf(
			"notified_major = %q, want NULL — detection must not set the watermark",
			*notifiedMajor,
		)
	}

	_, err = provider.Down(ctx)
	if err != nil {
		t.Fatalf("roll back v35: %v", err)
	}

	for _, table := range []string{
		"image_tag_lists",
		"image_release_checks",
		"registry_host_backoff",
	} {
		var count int

		err = database.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?", table,
		).Scan(&count)
		if err != nil {
			t.Fatalf("look for %s after rollback: %v", table, err)
		}

		if count != 0 {
			t.Errorf("%s still exists after Down", table)
		}
	}
}

// TestMigrate_035_EnforcesItsVocabularies covers the two CHECK constraints, which are the part of
// this schema that has to refuse rather than store. A status outside the release vocabulary would
// reach a projection with no rendering for it; a backoff class outside manifests/tags would be a
// key nothing consults, which reads as "not backed off" — the failure mode the class key exists to
// prevent.
func TestMigrate_035_EnforcesItsVocabularies(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	err := db.Migrate(ctx, database)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	_, err = database.ExecContext(ctx,
		`INSERT INTO image_release_checks (image_ref, repository, running_tag, status, checked_at)
		 VALUES ('x', 'y', '1', 'update-available', 1700000000)`,
	)
	if err == nil {
		t.Error("status accepted a value outside the release vocabulary")
	}

	// Backoff is keyed by (host, class): the same host may be backed off for tag listing while
	// digest resolution proceeds, which is what keeps release detection from refusing a
	// same-reference refresh.
	_, err = database.ExecContext(ctx,
		`INSERT INTO registry_host_backoff
		   (host, class, attempt, next_attempt_at, set_at, last_error, updated_at)
		 VALUES ('docker.io', 'tags', 1, 100, 50, 'registry returned 429', 50),
		        ('docker.io', 'manifests', 2, 200, 60, 'registry returned 429', 60)`,
	)
	if err != nil {
		t.Fatalf("insert both classes for one host: %v", err)
	}

	_, err = database.ExecContext(ctx,
		`INSERT INTO registry_host_backoff
		   (host, class, attempt, next_attempt_at, set_at, updated_at)
		 VALUES ('docker.io', 'blobs', 1, 100, 50, 50)`,
	)
	if err == nil {
		t.Error("class accepted a value outside manifests/tags")
	}
}
