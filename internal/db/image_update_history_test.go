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
	"time"

	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/db"
)

// TestImageUpdateHistoryOutcomeVocabulary: migration 032 moved the vocabulary from a comment into
// a CHECK, so the five values a refresh can end in are accepted and nothing else is.
//
// The constraint is the point. The column previously took any string, which meant a typo or a
// value from a newer build would land silently and be rendered as an unstyled chip nobody could
// interpret.
func TestImageUpdateHistoryOutcomeVocabulary(t *testing.T) {
	t.Parallel()

	queries := migratedDB(t)
	ctx := context.Background()

	for _, outcome := range []string{"applied", "skipped", "failed", "partial", "timeout"} {
		err := insertRun(ctx, queries, "svc-1", outcome)
		if err != nil {
			t.Errorf("insert %q: %v", outcome, err)
		}
	}

	err := insertRun(ctx, queries, "svc-1", "mostly-fine")
	if err == nil {
		t.Error("a value outside the vocabulary was accepted")
	}
}

// TestListRecentFailedImageUpdateRunsIncludesPartialAndTimeout: this feed is what the dashboard
// reads as "refreshes that need looking at". A run that half-landed, or one Runhold could not
// account for, needs looking at more than a clean failure — leaving them out would make the
// quietest feed the one hiding the least resolved outcomes.
func TestListRecentFailedImageUpdateRunsIncludesPartialAndTimeout(t *testing.T) {
	t.Parallel()

	queries := migratedDB(t)
	ctx := context.Background()

	for _, outcome := range []string{"applied", "skipped", "failed", "partial", "timeout"} {
		err := insertRun(ctx, queries, "svc-"+outcome, outcome)
		if err != nil {
			t.Fatalf("insert %q: %v", outcome, err)
		}
	}

	runs, err := queries.ListRecentFailedImageUpdateRuns(ctx, 50)
	if err != nil {
		t.Fatalf("list failed runs: %v", err)
	}

	listed := map[string]bool{}
	for idx := range runs {
		listed[runs[idx].Outcome] = true
	}

	for _, outcome := range []string{"failed", "partial", "timeout"} {
		if !listed[outcome] {
			t.Errorf("%q is not in the feed of runs that need attention", outcome)
		}
	}

	for _, outcome := range []string{"applied", "skipped"} {
		if listed[outcome] {
			t.Errorf("%q is in the feed; nothing about it needs attention", outcome)
		}
	}
}

// TestListImageUpdateRunsByTargetSeparatesTheTypes: an ID is only half an identity now. A Compose
// project and a Swarm service that happen to share one are different targets, and a history view
// holding both would attribute one workload's refreshes to the other.
func TestListImageUpdateRunsByTargetSeparatesTheTypes(t *testing.T) {
	t.Parallel()

	queries := migratedDB(t)
	ctx := context.Background()

	shared := "same-id"

	err := insertTargetRun(ctx, queries, "service", shared, "applied")
	if err != nil {
		t.Fatalf("insert the service run: %v", err)
	}

	err = insertTargetRun(ctx, queries, "compose_service", shared, "partial")
	if err != nil {
		t.Fatalf("insert the Compose run: %v", err)
	}

	for _, targetType := range []string{"service", "compose_service"} {
		runs, listErr := queries.ListImageUpdateRunsByTarget(ctx, targetType, shared)
		if listErr != nil {
			t.Fatalf("list %s runs: %v", targetType, listErr)
		}

		if len(runs) != 1 || runs[0].TargetType != targetType {
			t.Errorf("%s history = %+v, want only that target's own run", targetType, runs)
		}
	}
}

func insertRun(ctx context.Context, queries *db.Queries, serviceID, outcome string) error {
	//nolint:wrapcheck // the caller asserts on the constraint violation itself
	return queries.InsertImageUpdateRun(ctx, &db.InsertImageUpdateRunParams{
		ID:         uuid.New().String(),
		TargetType: "service",
		TargetID:   serviceID,
		ImageRef:   "registry.example/api:1",
		Outcome:    outcome,
		Actor:      "scheduler",
		StartedAt:  time.Now().UTC().Unix(),
	})
}

func insertTargetRun(
	ctx context.Context,
	queries *db.Queries,
	targetType, targetID, outcome string,
) error {
	//nolint:wrapcheck // the caller asserts on the insert's own error
	return queries.InsertImageUpdateRun(ctx, &db.InsertImageUpdateRunParams{
		ID:         uuid.New().String(),
		TargetType: targetType,
		TargetID:   targetID,
		TargetName: sql.NullString{String: "web", Valid: true},
		ImageRef:   "registry.example/api:1",
		Outcome:    outcome,
		Actor:      "scheduler",
		StartedAt:  time.Now().UTC().Unix(),
	})
}

// TestListImageUpdateRunsByImageFindsEverySpelling: one image's history is every run recorded under
// any spelling of its base reference — a stack service's runs carry tag@digest, a different digest
// each time — and none recorded under another tag or another repository whose name merely contains
// this one's.
func TestListImageUpdateRunsByImageFindsEverySpelling(t *testing.T) {
	t.Parallel()

	const digest = "sha256:bbbb000000000000000000000000000000000000000000000000000000000000"

	queries := migratedDB(t)
	ctx := context.Background()

	refs := map[string]bool{
		"ghcr.io/acme/app:stable":           true,
		"ghcr.io/acme/app:stable@" + digest: true,
		"ghcr.io/acme/app:edge":             false,
		"ghcr.io/acme/app_two:stable":       false,
		"ghcr.io/other/app:stable":          false,
	}

	for ref := range refs {
		err := queries.InsertImageUpdateRun(ctx, &db.InsertImageUpdateRunParams{
			ID:         uuid.New().String(),
			TargetType: "service",
			TargetID:   "svc-1",
			ImageRef:   ref,
			Outcome:    "applied",
			Actor:      "scheduler",
			StartedAt:  time.Now().UTC().Unix(),
		})
		if err != nil {
			t.Fatalf("insert run for %q: %v", ref, err)
		}
	}

	runs, err := queries.ListImageUpdateRunsByImage(ctx, "ghcr.io/acme/app:stable@"+digest)
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}

	found := map[string]bool{}
	for _, run := range runs {
		found[run.ImageRef] = true
	}

	for ref, wanted := range refs {
		if found[ref] != wanted {
			t.Errorf("run under %q found = %v, want %v", ref, found[ref], wanted)
		}
	}
}

// TestListImageUpdateRunsByImageReadsPastAFullPage: candidates are read a page at a time, so an
// image's runs behind a page of newer runs for a sibling tag are still found.
func TestListImageUpdateRunsByImageReadsPastAFullPage(t *testing.T) {
	t.Parallel()

	queries := migratedDB(t)
	ctx := context.Background()
	now := time.Now().UTC().Unix()

	insert := func(ref string, startedAt int64) {
		t.Helper()

		err := queries.InsertImageUpdateRun(ctx, &db.InsertImageUpdateRunParams{
			ID:         uuid.New().String(),
			TargetType: "service",
			TargetID:   "svc-1",
			ImageRef:   ref,
			Outcome:    "applied",
			Actor:      "scheduler",
			StartedAt:  startedAt,
		})
		if err != nil {
			t.Fatalf("insert run for %q: %v", ref, err)
		}
	}

	insert("ghcr.io/acme/app:stable", now-1000)
	insert("ghcr.io/acme/app:stable", now-1001)

	// More than one page of newer candidates that are not this image.
	for idx := range 600 {
		insert("ghcr.io/acme/app:edge", now-int64(idx))
	}

	runs, err := queries.ListImageUpdateRunsByImage(ctx, "ghcr.io/acme/app:stable")
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}

	if len(runs) != 2 {
		t.Errorf("runs = %d, want the 2 behind the sibling tag's page", len(runs))
	}
}
