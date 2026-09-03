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

	"github.com/leinardi/runhold/internal/db"
)

// TestUpsertImageCheck_KeepsTheLastKnownSize: a check that could not establish a size says nothing
// about how big the image is, so it must not replace a known size with "unknown". Blanking it on
// every transient registry failure would leave the column empty most of the time, for a number
// whose only job is to be displayed.
func TestUpsertImageCheck_KeepsTheLastKnownSize(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	const (
		imageRef = "nginx:latest"
		platform = "linux/amd64"
	)

	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:     imageRef,
		Platform:     platform,
		RemoteDigest: sql.NullString{String: "sha256:aaaa", Valid: true},
		LastCheckAt:  1_700_000_000,
		SizeBytes:    sql.NullInt64{Int64: 42_000_000, Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert sized check: %v", err)
	}

	// A later check that failed: no digest, no size.
	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:     imageRef,
		Platform:     platform,
		FailureClass: sql.NullString{String: "transport", Valid: true},
		LastCheckAt:  1_700_000_100,
	})
	if err != nil {
		t.Fatalf("upsert failed check: %v", err)
	}

	row, err := queries.GetImageCheck(ctx, imageRef, platform)
	if err != nil {
		t.Fatalf("read image check: %v", err)
	}

	if !row.SizeBytes.Valid || row.SizeBytes.Int64 != 42_000_000 {
		t.Errorf("size_bytes = %v, want the size the successful check established", row.SizeBytes)
	}

	// A later successful check with a new size replaces it: the image behind the tag moved.
	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:     imageRef,
		Platform:     platform,
		RemoteDigest: sql.NullString{String: "sha256:bbbb", Valid: true},
		LastCheckAt:  1_700_000_200,
		SizeBytes:    sql.NullInt64{Int64: 51_000_000, Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert resized check: %v", err)
	}

	row, err = queries.GetImageCheck(ctx, imageRef, platform)
	if err != nil {
		t.Fatalf("read resized image check: %v", err)
	}

	if !row.SizeBytes.Valid || row.SizeBytes.Int64 != 51_000_000 {
		t.Errorf("size_bytes = %v, want 51000000", row.SizeBytes)
	}
}

// TestUpsertImageCheck_UnmeasuredPassKeepsTheSameImagesSize: a successful check that could not
// measure the image is common — the extra manifest fetch a multi-arch reference costs is refused
// by a deadline or a 429 often enough — and while the digest has not moved it is the same image
// whose size is already stored. Discarding it there would make the size flap empty on exactly the
// slow hosts an operator is looking at.
func TestUpsertImageCheck_UnmeasuredPassKeepsTheSameImagesSize(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	const (
		imageRef = "nginx:latest"
		platform = "linux/amd64"
	)

	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:     imageRef,
		Platform:     platform,
		RemoteDigest: sql.NullString{String: "sha256:aaaa", Valid: true},
		LastCheckAt:  1_700_000_000,
		SizeBytes:    sql.NullInt64{Int64: 42_000_000, Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert sized check: %v", err)
	}

	// Same digest, no size: the image did not change and only the measurement was missed.
	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:     imageRef,
		Platform:     platform,
		RemoteDigest: sql.NullString{String: "sha256:aaaa", Valid: true},
		LastCheckAt:  1_700_000_100,
	})
	if err != nil {
		t.Fatalf("upsert unmeasured check: %v", err)
	}

	row, err := queries.GetImageCheck(ctx, imageRef, platform)
	if err != nil {
		t.Fatalf("read image check: %v", err)
	}

	if !row.SizeBytes.Valid || row.SizeBytes.Int64 != 42_000_000 {
		t.Errorf("size_bytes = %v, want the size still true of this digest", row.SizeBytes)
	}
}

// TestUpsertImageCheck_NewDigestWithoutASizeClearsIt: the other half of the same rule. A different
// digest is a different image, and the stored number describes the old one — reporting it beside
// the new digest would state a weight nothing has.
func TestUpsertImageCheck_NewDigestWithoutASizeClearsIt(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	const (
		imageRef = "nginx:latest"
		platform = "linux/amd64"
	)

	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:     imageRef,
		Platform:     platform,
		RemoteDigest: sql.NullString{String: "sha256:aaaa", Valid: true},
		LastCheckAt:  1_700_000_000,
		SizeBytes:    sql.NullInt64{Int64: 42_000_000, Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert sized check: %v", err)
	}

	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:     imageRef,
		Platform:     platform,
		RemoteDigest: sql.NullString{String: "sha256:bbbb", Valid: true},
		LastCheckAt:  1_700_000_100,
	})
	if err != nil {
		t.Fatalf("upsert unmeasured check on a new digest: %v", err)
	}

	row, err := queries.GetImageCheck(ctx, imageRef, platform)
	if err != nil {
		t.Fatalf("read image check: %v", err)
	}

	if row.SizeBytes.Valid {
		t.Errorf("size_bytes = %d, want NULL: that size belongs to the previous image",
			row.SizeBytes.Int64)
	}
}

// TestUpsertImageCheck_SizesArePerPlatform: one reference, two platforms, two rows — an amd64 and
// an arm64 image of the same tag are different images and weigh different amounts.
func TestUpsertImageCheck_SizesArePerPlatform(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	const imageRef = "nginx:latest"

	sizes := map[string]int64{"linux/amd64": 42_000_000, "linux/arm64": 39_000_000}

	for platform, size := range sizes {
		err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
			ImageRef:     imageRef,
			Platform:     platform,
			RemoteDigest: sql.NullString{String: "sha256:" + platform, Valid: true},
			LastCheckAt:  1_700_000_000,
			SizeBytes:    sql.NullInt64{Int64: size, Valid: true},
		})
		if err != nil {
			t.Fatalf("upsert %s check: %v", platform, err)
		}
	}

	for platform, want := range sizes {
		row, err := queries.GetImageCheck(ctx, imageRef, platform)
		if err != nil {
			t.Fatalf("read %s check: %v", platform, err)
		}

		if !row.SizeBytes.Valid || row.SizeBytes.Int64 != want {
			t.Errorf("%s size_bytes = %v, want %d", platform, row.SizeBytes, want)
		}
	}
}
