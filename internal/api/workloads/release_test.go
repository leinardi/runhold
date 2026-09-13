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

package workloads_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

func seedRelease(t *testing.T, queries *db.Queries, imageRef, status, latestMajor string) {
	t.Helper()

	now := time.Now().UTC()

	err := queries.UpsertImageReleaseCheck(context.Background(), &db.UpsertImageReleaseCheckParams{
		ImageRef:       imageRef,
		Repository:     "index.docker.io/library/" + imageRef,
		RunningTag:     "1.2.3",
		Status:         status,
		LatestMajor:    sql.NullString{String: latestMajor, Valid: latestMajor != ""},
		CandidatesJSON: `[{"tag":"2.0.0","kind":"major"}]`,
		CheckedAt:      now.Unix(),
		LastSuccessAt:  sql.NullInt64{Int64: now.Unix(), Valid: true},
	})
	if err != nil {
		t.Fatalf("seed release check %q: %v", imageRef, err)
	}
}

// TestWorkloads_ReleaseChipCountsAndFilter covers the chip the release column feeds: the count is
// over the whole matching set, and the filter returns exactly what the count claims.
//
// It is a separate chip from updatesAvailable because the two mean different things — one offers
// an action, the other reports something only an IaC change can adopt — so a workload with a newer
// release and a current digest must be counted here and not there.
func TestWorkloads_ReleaseChipCountsAndFilter(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	seedService(t, queries, &serviceSeed{
		id: "svc-major", name: "api", mode: "replicated",
		image: "api:1.2.3", desired: 1, running: 1,
	})
	seedService(t, queries, &serviceSeed{
		id: "svc-none", name: "web", mode: "replicated",
		image: "web:1.2.3", desired: 1, running: 1,
	})
	seedService(t, queries, &serviceSeed{
		id: "svc-off", name: "cache", mode: "replicated",
		image: "cache:1.2.3", desired: 1, running: 1,
		labels: `{"runhold.release-check":"off"}`,
	})

	seedRelease(t, queries, "api:1.2.3", "major-available", "2.0.0")
	seedRelease(t, queries, "web:1.2.3", "none", "")
	seedRelease(t, queries, "cache:1.2.3", "major-available", "2.0.0")

	list := listWorkloads(t, queries, "")

	if list.Counts.All != 3 {
		t.Fatalf("counts.all = %d, want 3", list.Counts.All)
	}

	// Only the one with a newer release its own policy admits: the opted-out service reads
	// disabled, and the one with nothing newer is not a release at all.
	if list.Counts.ReleasesAvailable != 1 {
		t.Errorf("counts.releasesAvailable = %d, want 1", list.Counts.ReleasesAvailable)
	}

	if list.Counts.UpdatesAvailable != 0 {
		t.Errorf(
			"counts.updatesAvailable = %d, want 0 — a newer release is not a digest update",
			list.Counts.UpdatesAvailable,
		)
	}

	filtered := listWorkloads(t, queries, "?chip=newRelease")

	if len(filtered.Items) != 1 || filtered.Items[0].Name != "api" {
		t.Fatalf("chip=newRelease returned %+v, want just the api workload", filtered.Items)
	}

	if filtered.Items[0].Release == nil ||
		filtered.Items[0].Release.Status != "major-available" {
		t.Errorf("release = %+v, want major-available", filtered.Items[0].Release)
	}

	// The chip's count and the filter's page have to agree, or the filter bar's tally is a number
	// nobody can act on.
	if filtered.Counts.ReleasesAvailable != len(filtered.Items) {
		t.Errorf(
			"counts.releasesAvailable = %d but the filter returned %d",
			filtered.Counts.ReleasesAvailable, len(filtered.Items),
		)
	}
}

// TestWorkloads_ReleasePolicyIsPerWorkload: the release row is shared by everything running the
// reference, so a workload that opted out is told disabled and is not raised to major-available.
func TestWorkloads_ReleasePolicyIsPerWorkload(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedAgent(t, queries, "online")

	seedService(t, queries, &serviceSeed{
		id: "svc-on", name: "api", mode: "replicated",
		image: "api:1.2.3", desired: 1, running: 1,
	})
	seedService(t, queries, &serviceSeed{
		id: "svc-off", name: "api-canary", mode: "replicated",
		image: "api:1.2.3", desired: 1, running: 1,
		labels: `{"runhold.release-check":"off"}`,
	})

	seedRelease(t, queries, "api:1.2.3", "major-available", "2.0.0")

	list := listWorkloads(t, queries, "")

	byName := make(map[string]workloadJSON, len(list.Items))
	for _, item := range list.Items {
		byName[item.Name] = item
	}

	on, ok := byName["api"]
	if !ok || on.Release == nil {
		t.Fatalf("api workload = %+v, want a release object", on)
	}

	if on.Release.Status != "major-available" {
		t.Errorf("api release.status = %q, want major-available", on.Release.Status)
	}

	off, ok := byName["api-canary"]
	if !ok || off.Release == nil {
		t.Fatalf("api-canary workload = %+v, want a release object", off)
	}

	if off.Release.Status != "disabled" {
		t.Errorf("api-canary release.status = %q, want disabled", off.Release.Status)
	}

	if off.UpdateState != nil && *off.UpdateState == "major-available" {
		t.Error("a workload that turned release detection off was raised to major-available")
	}
}
