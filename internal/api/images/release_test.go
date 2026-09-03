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

package images_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/images"
	"github.com/leinardi/runhold/internal/db"
)

// releaseTestRef is the one reference every service in these tests runs.
const releaseTestRef = "nginx:1.2.3"

type releaseImageItem struct {
	ImageRef    string  `json:"imageRef"`
	UpdateState *string `json:"updateState"`
	Release     *struct {
		Status       string `json:"status"`
		PolicySource string `json:"policySource"`
		LatestMajor  string `json:"latestMajor"`
	} `json:"release"`
}

func listImagesForRelease(t *testing.T, queries *db.Queries) []releaseImageItem {
	t.Helper()

	hdl := images.New(queries, noopChecker{})
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/images",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusOK)
	}

	var resp struct {
		Items []releaseImageItem `json:"items"`
	}

	err := json.NewDecoder(rec.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	return resp.Items
}

func seedReleaseRow(t *testing.T, queries *db.Queries) {
	t.Helper()

	now := time.Now().UTC()

	err := queries.UpsertImageReleaseCheck(context.Background(), &db.UpsertImageReleaseCheckParams{
		ImageRef:       releaseTestRef,
		Repository:     "index.docker.io/library/nginx",
		RunningTag:     "1.2.3",
		Status:         "major-available",
		LatestMajor:    sql.NullString{String: "2.0.0", Valid: true},
		CandidatesJSON: `[{"tag":"2.0.0","kind":"major"}]`,
		CheckedAt:      now.Unix(),
		LastSuccessAt:  sql.NullInt64{Int64: now.Unix(), Valid: true},
	})
	if err != nil {
		t.Fatalf("seed release check: %v", err)
	}
}

func seedReleaseService(t *testing.T, queries *db.Queries, id, labelsJSON string) {
	t.Helper()

	err := queries.UpsertService(context.Background(), &db.UpsertServiceParams{
		ServiceID:   id,
		Name:        id,
		Mode:        "replicated",
		ImageRef:    releaseTestRef,
		Labels:      sql.NullString{String: labelsJSON, Valid: labelsJSON != ""},
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed service %q: %v", id, err)
	}
}

// TestImagesList_ReleaseFoldsAcrossUsers is the Images-tab half of the same fixture the services
// test uses: one reference, three services, three policies.
//
// The row here belongs to the reference rather than to any one workload, so the answer is folded.
// The detection stands because someone is still asking, and the policy source is `mixed` because
// the ones still asking reached their policy from different places — reporting either of theirs
// would credit a policy the row does not universally reflect.
func TestImagesList_ReleaseFoldsAcrossUsers(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)

	seedReleaseService(t, queries, "svc-off", `{"runhold.release-check":"off"}`)
	seedReleaseService(
		t,
		queries,
		"svc-labeled",
		`{"runhold.release-check":"semver"}`,
	)
	seedReleaseService(t, queries, "svc-default", "")
	seedReleaseRow(t, queries)

	items := listImagesForRelease(t, queries)

	if len(items) != 1 {
		t.Fatalf("images = %d, want 1 aggregate row", len(items))
	}

	release := items[0].Release
	if release == nil {
		t.Fatal("the aggregate carries no release object")
	}

	if release.Status != "major-available" {
		t.Errorf("release.status = %q, want major-available while a user is still asking",
			release.Status)
	}

	if release.PolicySource != "mixed" {
		t.Errorf("release.policySource = %q, want mixed", release.PolicySource)
	}
}

// TestImagesList_ReleaseDisabledWhenEveryUserOptedOut: the fold reports what the users say, and
// when every one of them has turned release detection off, that is the answer — not the detection
// they all declined.
func TestImagesList_ReleaseDisabledWhenEveryUserOptedOut(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)

	seedReleaseService(t, queries, "svc-off-a", `{"runhold.release-check":"off"}`)
	seedReleaseService(t, queries, "svc-off-b", `{"runhold.update":"disabled"}`)
	seedReleaseRow(t, queries)

	items := listImagesForRelease(t, queries)

	if len(items) != 1 {
		t.Fatalf("images = %d, want 1 aggregate row", len(items))
	}

	release := items[0].Release
	if release == nil {
		t.Fatal("the aggregate carries no release object")
	}

	if release.Status != "disabled" {
		t.Errorf("release.status = %q, want disabled", release.Status)
	}

	// The two got there differently — one set runhold.release-check, the other runhold.update — so
	// the fold over them reports mixed. That is the point of folding rather than picking: neither
	// user's source describes the row on its own.
	if release.PolicySource != "mixed" {
		t.Errorf("release.policySource = %q, want mixed", release.PolicySource)
	}
}

// TestImagesList_MajorAvailableMatchesTheOtherSurfaces: the Images tab derives its own aggregate
// state, so the major-available overlay has to be applied here too — otherwise the same image
// reads major-available on Workloads and current on Images, and an operator has to decide which
// page is lying.
func TestImagesList_MajorAvailableMatchesTheOtherSurfaces(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)

	seedReleaseService(t, queries, "svc-default", "")
	seedReleaseRow(t, queries)

	items := listImagesForRelease(t, queries)

	if len(items) != 1 {
		t.Fatalf("images = %d, want 1 aggregate row", len(items))
	}

	if items[0].UpdateState == nil || *items[0].UpdateState != "major-available" {
		t.Errorf("updateState = %v, want major-available", items[0].UpdateState)
	}
}

// TestImagesList_MajorAvailableRespectsAnOptedOutUser: the overlay reads the contributing
// service's own policy, so a service that declined release detection is not raised by it.
func TestImagesList_MajorAvailableRespectsAnOptedOutUser(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)

	seedReleaseService(t, queries, "svc-off", `{"runhold.release-check":"off"}`)
	seedReleaseRow(t, queries)

	items := listImagesForRelease(t, queries)

	if len(items) != 1 {
		t.Fatalf("images = %d, want 1 aggregate row", len(items))
	}

	if items[0].UpdateState != nil && *items[0].UpdateState == "major-available" {
		t.Error("an image whose only user opted out was still raised to major-available")
	}
}

// TestImagesList_ReleaseAbsentWithoutARow: a reference release detection has never answered for
// carries no release object at all. "No answer" and "nothing newer" are different facts.
func TestImagesList_ReleaseAbsentWithoutARow(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)

	seedReleaseService(t, queries, "svc-unchecked", "")

	items := listImagesForRelease(t, queries)

	if len(items) != 1 {
		t.Fatalf("images = %d, want 1 aggregate row", len(items))
	}

	if items[0].Release != nil {
		t.Errorf("release = %+v, want none for a reference nothing has checked", items[0].Release)
	}
}
