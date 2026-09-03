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

package imagecheck

import (
	"context"
	"testing"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/registry"
)

// TestCheck_PersistsTheSizeTheRegistryDeclared: the size rides the same resolution the digest came
// from, so a check that resolved a digest has one to store.
func TestCheck_PersistsTheSizeTheRegistryDeclared(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-size", "nginx:latest", "sha256:running", "")
	svc := fetchCheckSvc(t, queries, "svc-size")

	client := &fakeRegistryClient{
		remote: registry.RemoteDigest{Digest: "sha256:new", SizeBytes: 42_000_000},
	}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	result, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.SizeBytes != 42_000_000 {
		t.Errorf("result size = %d, want 42000000", result.SizeBytes)
	}

	row := onlyCheckRow(t, queries, "nginx:latest")
	if !row.SizeBytes.Valid || row.SizeBytes.Int64 != 42_000_000 {
		t.Errorf("persisted size = %v, want 42000000", row.SizeBytes)
	}
}

// TestCheck_UnsizedResolutionStoresNothing: a resolution that could not be sized reports zero, and
// zero is "unknown" rather than "empty image" — storing it would claim the image weighs nothing.
func TestCheck_UnsizedResolutionStoresNothing(t *testing.T) {
	t.Parallel()

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, "svc-unsized", "nginx:latest", "sha256:running", "")
	svc := fetchCheckSvc(t, queries, "svc-unsized")

	client := &fakeRegistryClient{remote: registry.RemoteDigest{Digest: "sha256:new"}}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	_, err := eng.Check(context.Background(), svc)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	row := onlyCheckRow(t, queries, "nginx:latest")
	if row.SizeBytes.Valid {
		t.Errorf("persisted size = %d, want NULL", row.SizeBytes.Int64)
	}
}

func onlyCheckRow(t *testing.T, queries *db.Queries, imageRef string) *db.ImageCheck {
	t.Helper()

	rows, err := queries.ListImageChecksForRef(context.Background(), imageRef)
	if err != nil {
		t.Fatalf("list checks for %q: %v", imageRef, err)
	}

	if len(rows) != 1 {
		t.Fatalf("check rows = %d, want 1", len(rows))
	}

	return &rows[0]
}
