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

	"github.com/leinardi/runhold/internal/db"
)

// TestUpsertContainer_RestartCountChangedAt covers the one thing containers.restart_count cannot
// say on its own: when. The counter is a running total, so a container that crash-looped last month
// and one crash-looping this minute report the same number forever; the upsert is the only place
// the previous count still exists, so it is the only place the increase can be dated.
func TestUpsertContainer_RestartCountChangedAt(t *testing.T) {
	t.Parallel()

	queries := migratedDB(t)
	ctx := context.Background()

	upsert := func(restarts int64, collectedAt string) {
		t.Helper()

		err := queries.UpsertContainer(ctx, &db.UpsertContainerParams{
			ContainerID:  "ctr-1",
			Name:         "api",
			ImageRef:     "api:1",
			Status:       "running",
			RestartCount: restarts,
			CollectedAt:  collectedAt,
		})
		if err != nil {
			t.Fatalf("upsert container: %v", err)
		}
	}

	changedAt := func() (string, bool) {
		t.Helper()

		cont, err := queries.GetContainerByID(ctx, "ctr-1")
		if err != nil {
			t.Fatalf("get container: %v", err)
		}

		return cont.RestartCountChangedAt.String, cont.RestartCountChangedAt.Valid
	}

	// A container this controller has only just seen has no observed increase, whatever its count
	// already is: the restarts happened before anyone was watching, and dating them to now would
	// report a long-quiet container as one that just restarted.
	upsert(3, "2026-01-01T00:00:00Z")

	if _, ok := changedAt(); ok {
		t.Error("a first insert must leave restart_count_changed_at unset")
	}

	// A cycle that reports the same count is not a restart. This is the common case — the collector
	// re-reports every container every cycle — so a stamp here would make the column meaningless.
	upsert(3, "2026-01-01T00:05:00Z")

	if _, ok := changedAt(); ok {
		t.Error("an unchanged count must not stamp a restart")
	}

	upsert(4, "2026-01-01T00:10:00Z")

	stamp, ok := changedAt()
	if !ok || stamp != "2026-01-01T00:10:00Z" {
		t.Fatalf(
			"restart_count_changed_at = %q (set: %t), want the collection time of the increase",
			stamp,
			ok,
		)
	}

	// A later cycle at the same count keeps the stamp: the restart still happened when it happened.
	upsert(4, "2026-01-01T00:15:00Z")

	stamp, _ = changedAt()
	if stamp != "2026-01-01T00:10:00Z" {
		t.Errorf(
			"restart_count_changed_at = %q, want it unchanged at the time of the increase",
			stamp,
		)
	}

	// Strictly greater, never merely different. A recreated container starts counting from 0 again,
	// and reading that drop as a restart would report a fresh container as crash-looping.
	upsert(0, "2026-01-01T00:20:00Z")

	stamp, _ = changedAt()
	if stamp != "2026-01-01T00:10:00Z" {
		t.Errorf("restart_count_changed_at = %q, want a reset counter to leave it alone", stamp)
	}
}
