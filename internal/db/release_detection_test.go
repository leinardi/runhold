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
	"errors"
	"testing"

	"github.com/leinardi/runhold/internal/db"
)

const (
	testRef  = "docker.io/library/nginx:1.2.3"
	testRepo = "docker.io/library/nginx"
	testHost = "docker.io"
)

// TestDeleteRegistryHostBackoffOlderThan_IsOrdered is the ordering fence of D4, at the layer that
// enforces it. A request that started before a concurrent 429 describes an earlier moment: its
// success must not erase the newer backoff, or Runhold resumes hammering a registry that just
// asked it to stop. The rule is expressed with two persisted timestamps rather than a
// process-local counter precisely so it also holds across a controller restart.
func TestDeleteRegistryHostBackoffOlderThan_IsOrdered(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	const (
		startedFirst = int64(1_000)
		setAt        = int64(2_000)
		startedLater = int64(3_000)
	)

	record := func() {
		t.Helper()

		err := queries.UpsertRegistryHostBackoff(ctx, &db.UpsertRegistryHostBackoffParams{
			Host:          testHost,
			Class:         "tags",
			Attempt:       1,
			NextAttemptAt: setAt + 30_000,
			SetAt:         setAt,
			LastError:     sql.NullString{String: "registry returned 429", Valid: true},
			UpdatedAt:     setAt,
		})
		if err != nil {
			t.Fatalf("record backoff: %v", err)
		}
	}

	record()

	// The stale success: started before the 429 was recorded, so it says nothing about it.
	err := queries.DeleteRegistryHostBackoffOlderThan(ctx, testHost, "tags", startedFirst)
	if err != nil {
		t.Fatalf("stale clear: %v", err)
	}

	state, err := queries.GetRegistryHostBackoff(ctx, testHost, "tags")
	if err != nil {
		t.Fatalf("read backoff after the stale clear: %v", err)
	}

	if state.Attempt != 1 {
		t.Errorf("attempt = %d, want 1 — the backoff must survive a stale success", state.Attempt)
	}

	// A clear for the other class must not touch this row either.
	err = queries.DeleteRegistryHostBackoffOlderThan(ctx, testHost, "manifests", startedLater)
	if err != nil {
		t.Fatalf("other-class clear: %v", err)
	}

	_, err = queries.GetRegistryHostBackoff(ctx, testHost, "tags")
	if err != nil {
		t.Fatalf("read backoff after the other-class clear: %v", err)
	}

	// The fresh success: started after the 429, so it is the newer fact and clears it.
	err = queries.DeleteRegistryHostBackoffOlderThan(ctx, testHost, "tags", startedLater)
	if err != nil {
		t.Fatalf("fresh clear: %v", err)
	}

	_, err = queries.GetRegistryHostBackoff(ctx, testHost, "tags")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("backoff after a newer success: got %v, want sql.ErrNoRows", err)
	}
}

// TestUpsertImageReleaseCheck_LeavesTheWatermarkAlone is the two-writer rule of D6. The engine
// rewrites detection state on every pass; if that also moved the delivery watermark, the very
// notification the detection was supposed to trigger would be suppressed as already sent.
func TestUpsertImageReleaseCheck_LeavesTheWatermarkAlone(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	detect := func(status, latestMajor string, checkedAt int64) {
		t.Helper()

		// A failed pass records no success, which is what makes last_success_at meaningful.
		succeeded := status != "check-failed"

		err := queries.UpsertImageReleaseCheck(ctx, &db.UpsertImageReleaseCheckParams{
			ImageRef:       testRef,
			Repository:     testRepo,
			RunningTag:     "1.2.3",
			Status:         status,
			LatestMajor:    sql.NullString{String: latestMajor, Valid: latestMajor != ""},
			CandidatesJSON: `[{"tag":"2.0.0","kind":"major"}]`,
			CheckedAt:      checkedAt,
			LastSuccessAt:  sql.NullInt64{Int64: checkedAt, Valid: succeeded},
		})
		if err != nil {
			t.Fatalf("upsert release check: %v", err)
		}
	}

	detect("major-available", "2.0.0", 1_700_000_000)

	row, err := queries.GetImageReleaseCheck(ctx, testRef)
	if err != nil {
		t.Fatalf("get release check: %v", err)
	}

	if row.NotifiedMajor.Valid {
		t.Error("detection set the delivery watermark")
	}

	err = queries.MarkImageReleaseNotified(ctx, testRef, db.ReleaseKindMajor, "2.0.0")
	if err != nil {
		t.Fatalf("mark notified: %v", err)
	}

	// A later detection pass — including one that fails and knows nothing — must leave the
	// watermark where the notifier put it.
	detect("check-failed", "", 1_700_000_100)

	row, err = queries.GetImageReleaseCheck(ctx, testRef)
	if err != nil {
		t.Fatalf("get release check after the failed pass: %v", err)
	}

	if row.NotifiedMajor.String != "2.0.0" {
		t.Errorf("notified_major = %q, want 2.0.0", row.NotifiedMajor.String)
	}

	if row.NotifiedMinorPatch.Valid {
		t.Error("marking a major moved the minor/patch watermark")
	}

	if row.LatestMajor.Valid {
		t.Error("a failed pass must not keep asserting a latest major it could not verify")
	}

	if !row.LastSuccessAt.Valid || row.LastSuccessAt.Int64 != 1_700_000_000 {
		t.Errorf(
			"last_success_at = %v, want the last successful pass to be remembered",
			row.LastSuccessAt,
		)
	}

	if row.CheckedAt != 1_700_000_100 {
		t.Errorf("checked_at = %d, want the failed pass", row.CheckedAt)
	}
}

// TestDeleteImageReleaseChecksNotIn_KeepsFreshRows covers reconciliation and the fence that stops
// it discarding work that landed while it was deciding.
func TestDeleteImageReleaseChecksNotIn_KeepsFreshRows(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	const reconciledAt = int64(1_700_000_000)

	seed := func(ref string, checkedAt int64) {
		t.Helper()

		err := queries.UpsertImageReleaseCheck(ctx, &db.UpsertImageReleaseCheckParams{
			ImageRef:       ref,
			Repository:     testRepo,
			RunningTag:     "1.2.3",
			Status:         "none",
			CandidatesJSON: "[]",
			CheckedAt:      checkedAt,
		})
		if err != nil {
			t.Fatalf("seed %q: %v", ref, err)
		}
	}

	seed("tracked", reconciledAt-10)
	seed("untracked", reconciledAt-10)
	seed("written-during-reconciliation", reconciledAt+10)

	err := queries.DeleteImageReleaseChecksNotIn(ctx, []string{"tracked"}, reconciledAt)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	rows, err := queries.ListImageReleaseChecks(ctx)
	if err != nil {
		t.Fatalf("list: %v", err)
	}

	kept := make(map[string]bool, len(rows))
	for idx := range rows {
		kept[rows[idx].ImageRef] = true
	}

	if !kept["tracked"] {
		t.Error("a tracked reference was deleted")
	}

	if kept["untracked"] {
		t.Error("an untracked reference survived reconciliation")
	}

	if !kept["written-during-reconciliation"] {
		t.Error(
			"a row written after reconciliation began was deleted; its answer was the newer one",
		)
	}
}

// TestUpsertImageTagList_KeepsTheLastGoodList proves a failed fetch records the failure without
// discarding the list that did arrive: an empty list would report that every repository suddenly
// has nothing newer, which is a confident wrong answer rather than an absent one.
func TestUpsertImageTagList_KeepsTheLastGoodList(t *testing.T) {
	queries := migratedDB(t)
	ctx := context.Background()

	err := queries.UpsertImageTagList(ctx, &db.UpsertImageTagListParams{
		Repository:    testRepo,
		TagsJson:      sql.NullString{String: `["1.2.3","2.0.0"]`, Valid: true},
		FetchedAt:     1_700_000_000,
		LastSuccessAt: sql.NullInt64{Int64: 1_700_000_000, Valid: true},
	})
	if err != nil {
		t.Fatalf("record successful fetch: %v", err)
	}

	err = queries.UpsertImageTagList(ctx, &db.UpsertImageTagListParams{
		Repository:    testRepo,
		FetchedAt:     1_700_000_100,
		FailureClass:  sql.NullString{String: "rate_limited", Valid: true},
		FailureDetail: sql.NullString{String: "registry returned 429", Valid: true},
		NextAttemptAt: sql.NullInt64{Int64: 1_700_000_400, Valid: true},
	})
	if err != nil {
		t.Fatalf("record failed fetch: %v", err)
	}

	list, err := queries.GetImageTagList(ctx, testRepo)
	if err != nil {
		t.Fatalf("get tag list: %v", err)
	}

	if list.TagsJson.String != `["1.2.3","2.0.0"]` {
		t.Errorf("tags_json = %q, want the last good list", list.TagsJson.String)
	}

	if list.FailureClass.String != "rate_limited" {
		t.Errorf("failure_class = %q, want rate_limited", list.FailureClass.String)
	}

	if list.LastSuccessAt.Int64 != 1_700_000_000 {
		t.Errorf("last_success_at = %d, want the successful fetch", list.LastSuccessAt.Int64)
	}

	if list.FetchedAt != 1_700_000_100 {
		t.Errorf("fetched_at = %d, want the failed attempt", list.FetchedAt)
	}
}
