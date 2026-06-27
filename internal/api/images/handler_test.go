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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/leinardi/runhold/internal/api/images"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/labels"
)

// noopChecker satisfies the images.Checker interface with no-op behavior.
type noopChecker struct{}

func (noopChecker) Check(_ context.Context, _ *db.Service) (imagecheck.Result, error) {
	return imagecheck.Result{}, nil
}

func (noopChecker) CheckAll(_ context.Context) (imagecheck.Summary, error) {
	return imagecheck.Summary{}, nil
}

func (noopChecker) CheckByRef(_ context.Context, _ string) ([]imagecheck.Result, error) {
	return nil, nil
}

func (noopChecker) Defaults() labels.Defaults { return labels.Defaults{} }

// openTestDB creates an in-memory SQLite DB with migrations applied.
func openTestDB(t *testing.T) *db.Queries {
	t.Helper()

	sqlDB, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(context.Background(), sqlDB)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	return db.New(sqlDB)
}

// TestImagesList_SemverPinnedState verifies that deriveImageStateForService returns
// StateSemverPinned (not the historical StatePinned mismap) for semver-pinned image refs.
func TestImagesList_SemverPinnedState(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)

	err := queries.UpsertService(context.Background(), &db.UpsertServiceParams{
		ServiceID: "svc-img-semver",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "nginx:1.27.3", // semver-pinned
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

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
		Items []map[string]any `json:"items"`
	}

	err = json.NewDecoder(rec.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if len(resp.Items) == 0 {
		t.Fatal("expected at least one image item")
	}

	gotState, _ := resp.Items[0]["updateState"].(string)
	if gotState != imagecheck.StateSemverPinned {
		t.Errorf(
			"updateState: got %q, want %q — semver-pinned mismap regression",
			gotState,
			imagecheck.StateSemverPinned,
		)
	}

	gotDecision, _ := resp.Items[0]["decision"].(string)
	if gotDecision != string(imagecheck.DecisionBlocked) {
		t.Errorf("decision: got %q, want %q", gotDecision, string(imagecheck.DecisionBlocked))
	}
}

// TestImagesList_DigestPinnedState verifies that a digest-only pinned ref returns StatePinned
// (DecisionUnsafe) and is not incorrectly mapped to StateSemverPinned.
func TestImagesList_DigestPinnedState(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)

	err := queries.UpsertService(context.Background(), &db.UpsertServiceParams{
		ServiceID: "svc-img-digest",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "nginx@sha256:aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111",
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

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
		Items []map[string]any `json:"items"`
	}

	err = json.NewDecoder(rec.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if len(resp.Items) == 0 {
		t.Fatal("expected at least one image item")
	}

	gotState, _ := resp.Items[0]["updateState"].(string)
	if gotState != imagecheck.StatePinned {
		t.Errorf("updateState: got %q, want %q", gotState, imagecheck.StatePinned)
	}

	gotDecision, _ := resp.Items[0]["decision"].(string)
	if gotDecision != string(imagecheck.DecisionUnsafe) {
		t.Errorf("decision: got %q, want %q", gotDecision, string(imagecheck.DecisionUnsafe))
	}
}
