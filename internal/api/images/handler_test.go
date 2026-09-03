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
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/images"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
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

func (noopChecker) Sweep(
	_ context.Context,
) (imagecheck.Summary, imagecheck.ReleaseSummary, error) {
	return imagecheck.Summary{}, imagecheck.ReleaseSummary{}, nil
}

func (noopChecker) CheckReleasesForRefs(
	_ context.Context,
	_ []string,
	_ bool,
) ([]imagecheck.ReleaseResult, error) {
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

// TestImagesList_ConcurrentServicesSameDeclaredRef_DifferentOverrides_NoCrossContamination
// verifies the /api/images aggregation itself (buildImageAggregates / deriveImageStateForService)
// does not blend two services' check data together when they share one declared ImageRef but
// override to different registries with opposite outcomes. Each service must surface its own,
// independently correct state.
func TestImagesList_ConcurrentServicesSameDeclaredRef_DifferentOverrides_NoCrossContamination(
	t *testing.T,
) {
	t.Parallel()

	queries := openTestDB(t)
	ctx := context.Background()

	const declaredRef = "nginx:latest"

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-img-a",
		Name:      "app-a",
		Mode:      "replicated",
		ImageRef:  declaredRef,
		Labels: sql.NullString{
			String: `{"runhold.declared-image":"ghcr.io/org/app-a:latest"}`,
			Valid:  true,
		},
	})
	if err != nil {
		t.Fatalf("upsert service A: %v", err)
	}

	err = queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-img-b",
		Name:      "app-b",
		Mode:      "replicated",
		ImageRef:  declaredRef,
		Labels: sql.NullString{
			String: `{"runhold.declared-image":"ghcr.io/org/app-b:latest"}`,
			Valid:  true,
		},
	})
	if err != nil {
		t.Fatalf("upsert service B: %v", err)
	}

	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:     "ghcr.io/org/app-a:latest",
		Platform:     "linux/amd64",
		FailureClass: sql.NullString{String: "no_credential", Valid: true},
		FailureDetail: sql.NullString{
			String: `no credential configured for "ghcr.io"`,
			Valid:  true,
		},
		LastCheckAt: 1,
	})
	if err != nil {
		t.Fatalf("upsert image check A: %v", err)
	}

	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef: "ghcr.io/org/app-b:latest",
		Platform: "linux/amd64",
		RemoteDigest: sql.NullString{
			String: "sha256:credentialedsuccess0000000000000000000000",
			Valid:  true,
		},
		LastCheckAt:   1,
		LastSuccessAt: sql.NullInt64{Int64: 1, Valid: true},
		Anonymous:     false,
	})
	if err != nil {
		t.Fatalf("upsert image check B: %v", err)
	}

	hdl := images.New(queries, noopChecker{})
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/images", http.NoBody)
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

	// Both services declare the same imageRef, so they aggregate into a single row; the
	// higher-priority (failure) state must win, sourced from A's own check — never blended with
	// or overwritten by B's unrelated, independently-succeeded override.
	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	gotState, _ := resp.Items[0]["updateState"].(string)
	if gotState != imagecheck.StateNoCredential {
		t.Errorf("updateState: got %q, want %q", gotState, imagecheck.StateNoCredential)
	}

	gotAnonymous, hasAnonymous := resp.Items[0]["anonymous"].(bool)
	if hasAnonymous && gotAnonymous {
		t.Errorf(
			"anonymous: got %v, want unset/false — must reflect A's failed check, never B's unrelated credentialed success",
			resp.Items[0]["anonymous"],
		)
	}

	gotDigest, _ := resp.Items[0]["remoteDigest"].(string)
	if gotDigest == "sha256:credentialedsuccess0000000000000000000000" {
		t.Error("remoteDigest: leaked B's digest onto A's failure-state row")
	}
}

// TestImagesList_PinnedBaseWithFloatingOverride_ChecksOverride mirrors the services-package
// regression: pin classification must use the effective resolved reference (runhold.declared-image
// override), not the base image reference — a digest-pinned base with a floating override is
// actually checked against the override by the engine, so it must not be reported as "pinned"
// (which would hide a recorded failure entirely, since a pinned image is never re-checked).
func TestImagesList_PinnedBaseWithFloatingOverride_ChecksOverride(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	ctx := context.Background()

	pinnedRef := "nginx@sha256:aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111"

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-img-pinned-override",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  pinnedRef,
		Labels: sql.NullString{
			String: `{"runhold.declared-image":"ghcr.io/org/app:latest"}`,
			Valid:  true,
		},
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	// Persisted under the resolved override (engine.go persistCheck keys by result.ResolvedRef,
	// not the declared base ref — see resolvedImageRef).
	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:     "ghcr.io/org/app:latest",
		Platform:     "linux/amd64",
		FailureClass: sql.NullString{String: "no_credential", Valid: true},
		FailureDetail: sql.NullString{
			String: `no credential configured for "ghcr.io"`,
			Valid:  true,
		},
		LastCheckAt: 1,
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}

	hdl := images.New(queries, noopChecker{})
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/images", http.NoBody)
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

	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	gotState, _ := resp.Items[0]["updateState"].(string)
	if gotState != imagecheck.StateNoCredential {
		t.Errorf(
			"updateState: got %q, want %q (declared-image override makes the pinned base ref irrelevant to classification)",
			gotState,
			imagecheck.StateNoCredential,
		)
	}
}

// TestImagesList_FloatingBaseWithPinnedOverride_ClassifiesPinned is the reverse case: a floating
// base reference whose declared-image override is itself digest-pinned must classify as pinned.
func TestImagesList_FloatingBaseWithPinnedOverride_ClassifiesPinned(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	ctx := context.Background()

	overrideRef := "ghcr.io/org/app@sha256:bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222"

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-img-floating-pinned-override",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "nginx:latest",
		Labels: sql.NullString{
			String: `{"runhold.declared-image":"` + overrideRef + `"}`,
			Valid:  true,
		},
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	hdl := images.New(queries, noopChecker{})
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/images", http.NoBody)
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

	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	gotState, _ := resp.Items[0]["updateState"].(string)
	if gotState != imagecheck.StatePinned {
		t.Errorf(
			"updateState: got %q, want %q (floating base with a pinned override must classify as pinned)",
			gotState,
			imagecheck.StatePinned,
		)
	}
}

// TestImagesList_AnonymousFlag verifies a successful check with no matched credential
// surfaces anonymous: true on the Image DTO (images.md §9.10.2).
func TestImagesList_AnonymousFlag(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-img-anon",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "nginx:latest",
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:      "nginx:latest",
		Platform:      "linux/amd64",
		RemoteDigest:  sql.NullString{String: "sha256:anon1111", Valid: true},
		LastCheckAt:   1,
		LastSuccessAt: sql.NullInt64{Int64: 1, Valid: true},
		Anonymous:     true,
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}

	hdl := images.New(queries, noopChecker{})
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/images", http.NoBody)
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

	gotAnonymous, _ := resp.Items[0]["anonymous"].(bool)
	if !gotAnonymous {
		t.Errorf("anonymous: got %v, want true", resp.Items[0]["anonymous"])
	}
}

// TestImagesList_LastSuccessAt verifies lastSuccessAt (images.md §9.10.4, distinct from
// lastCheckAt) surfaces the most recently *succeeded* check, not merely the most recently
// attempted one.
func TestImagesList_LastSuccessAt(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-img-last-success",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "nginx:latest",
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:      "nginx:latest",
		Platform:      "linux/amd64",
		RemoteDigest:  sql.NullString{String: "sha256:success1111", Valid: true},
		LastCheckAt:   100,
		LastSuccessAt: sql.NullInt64{Int64: 100, Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}

	hdl := images.New(queries, noopChecker{})
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/images", http.NoBody)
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

	lastSuccessAt, ok := resp.Items[0]["lastSuccessAt"].(string)
	if !ok || lastSuccessAt == "" {
		t.Errorf(
			"lastSuccessAt: got %v, want a non-empty timestamp",
			resp.Items[0]["lastSuccessAt"],
		)
	}
}

// TestImagesList_LastSuccessAt_NeverSucceeded verifies a check that has only ever failed reports
// lastCheckAt but leaves lastSuccessAt absent.
func TestImagesList_LastSuccessAt_NeverSucceeded(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-img-never-success",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "nginx:latest",
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:     "nginx:latest",
		Platform:     "linux/amd64",
		FailureClass: sql.NullString{String: "auth", Valid: true},
		LastCheckAt:  100,
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}

	hdl := images.New(queries, noopChecker{})
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/images", http.NoBody)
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

	if _, ok := resp.Items[0]["lastSuccessAt"]; ok {
		t.Errorf(
			"lastSuccessAt: got %v, want absent (never succeeded)",
			resp.Items[0]["lastSuccessAt"],
		)
	}

	if _, ok := resp.Items[0]["lastCheckAt"]; !ok {
		t.Error("lastCheckAt: want present even though every check has failed")
	}
}

// TestImagesList_NoCredentialState verifies a failed check classified no_credential surfaces
// updateState "no-credential" with a reason naming the host, not "auth-failed".
func TestImagesList_NoCredentialState(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-img-no-cred",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "ghcr.io/org/app:latest",
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:     "ghcr.io/org/app:latest",
		Platform:     "linux/amd64",
		FailureClass: sql.NullString{String: "no_credential", Valid: true},
		FailureDetail: sql.NullString{
			String: "no credential configured for \"ghcr.io\"",
			Valid:  true,
		},
		LastCheckAt: 1,
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}

	hdl := images.New(queries, noopChecker{})
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/images", http.NoBody)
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
	if gotState != imagecheck.StateNoCredential {
		t.Errorf("updateState: got %q, want %q", gotState, imagecheck.StateNoCredential)
	}

	gotReason, _ := resp.Items[0]["reason"].(string)
	if got := gotReason; got == "" || got == "registry auth failed (401)" {
		t.Errorf("reason: got %q, want a host-naming no-credential message", got)
	}
}

// TestImagesList_MonitorOnlyWithFailure_SurfacesFailureNotMonitor verifies a recorded registry
// failure is not masked behind "monitor" for a monitor-only service (images.md §9.10.2) — mirrors
// the services-package regression in handler_test.go.
func TestImagesList_MonitorOnlyWithFailure_SurfacesFailureNotMonitor(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-img-monitor-fail",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "ghcr.io/org/app:latest",
		Labels:    sql.NullString{String: `{"runhold.update":"monitor-only"}`, Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:     "ghcr.io/org/app:latest",
		Platform:     "linux/amd64",
		FailureClass: sql.NullString{String: "no_credential", Valid: true},
		FailureDetail: sql.NullString{
			String: `no credential configured for "ghcr.io"`,
			Valid:  true,
		},
		LastCheckAt: 1,
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}

	hdl := images.New(queries, noopChecker{})
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/images", http.NoBody)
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

	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	gotState, _ := resp.Items[0]["updateState"].(string)
	if gotState != imagecheck.StateNoCredential {
		t.Errorf(
			"updateState: got %q, want %q (monitor-only must not mask a recorded failure)",
			gotState, imagecheck.StateNoCredential,
		)
	}
}

// TestImagesList_DeclaredImageLabelOverride_ReasonNamesOverrideHost mirrors the services-package
// regression: the reported reason must name the registry actually resolved against (the
// runhold.declared-image override), not the host parsed from the base image reference.
func TestImagesList_DeclaredImageLabelOverride_ReasonNamesOverrideHost(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-img-declared-override",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "nginx:latest",
		Labels: sql.NullString{
			String: `{"runhold.declared-image":"ghcr.io/org/app:stable"}`,
			Valid:  true,
		},
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	// Persisted under the resolved override (engine.go persistCheck keys by result.ResolvedRef,
	// not the declared base ref — see resolvedImageRef).
	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:     "ghcr.io/org/app:stable",
		Platform:     "linux/amd64",
		FailureClass: sql.NullString{String: "no_credential", Valid: true},
		FailureDetail: sql.NullString{
			String: `no credential configured for "ghcr.io"`,
			Valid:  true,
		},
		LastCheckAt: 1,
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}

	hdl := images.New(queries, noopChecker{})
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/images", http.NoBody)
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

	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	reason, _ := resp.Items[0]["reason"].(string)
	if !strings.Contains(reason, "ghcr.io") {
		t.Errorf("reason: got %q, want it to name the overridden host ghcr.io", reason)
	}

	if strings.Contains(reason, `"docker.io"`) {
		t.Errorf(
			"reason: got %q, must not name docker.io — that is the base ref's host, not the resolved one",
			reason,
		)
	}
}

// TestImagesList_MultiPlatformAnonymous_UsesLatestSuccess verifies that RemoteDigest and
// Anonymous are sourced from the platform with the greatest last_success_at, not merely the most
// recently *checked* platform. Scenario: amd64 succeeds anonymously, then arm64 succeeds with a
// credential (later), then amd64 fails (most recent check overall, preserving its stale success
// fields via COALESCE). The aggregate must reflect arm64's newer, credentialed success — not
// amd64's stale anonymous one, which a naive "first row in last_check_at order" pick would return.
func TestImagesList_MultiPlatformAnonymous_UsesLatestSuccess(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-img-multi-anon",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "nginx:latest",
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	// t1: amd64 succeeds anonymously.
	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:      "nginx:latest",
		Platform:      "linux/amd64",
		RemoteDigest:  sql.NullString{String: "sha256:amd64old0000000000000000000000", Valid: true},
		LastCheckAt:   1,
		LastSuccessAt: sql.NullInt64{Int64: 1, Valid: true},
		Anonymous:     true,
	})
	if err != nil {
		t.Fatalf("upsert amd64 anonymous success: %v", err)
	}

	// t2: arm64 succeeds with a matched credential — the latest success overall.
	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:      "nginx:latest",
		Platform:      "linux/arm64",
		RemoteDigest:  sql.NullString{String: "sha256:arm64new0000000000000000000000", Valid: true},
		LastCheckAt:   2,
		LastSuccessAt: sql.NullInt64{Int64: 2, Valid: true},
		Anonymous:     false,
	})
	if err != nil {
		t.Fatalf("upsert arm64 credentialed success: %v", err)
	}

	// t3: amd64 fails — the most recent check overall, but not the most recent success.
	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:     "nginx:latest",
		Platform:     "linux/amd64",
		FailureClass: sql.NullString{String: "transport", Valid: true},
		LastCheckAt:  3,
	})
	if err != nil {
		t.Fatalf("upsert amd64 failure: %v", err)
	}

	hdl := images.New(queries, noopChecker{})
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/images", http.NoBody)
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

	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	gotDigest, _ := resp.Items[0]["remoteDigest"].(string)
	if gotDigest != "sha256:arm64new0000000000000000000000" {
		t.Errorf(
			"remoteDigest: got %q, want the most-recently-succeeded platform's digest %q",
			gotDigest, "sha256:arm64new0000000000000000000000",
		)
	}

	gotAnonymous, hasAnonymous := resp.Items[0]["anonymous"].(bool)
	if !hasAnonymous || gotAnonymous {
		t.Errorf(
			"anonymous: got %v, want false (arm64's later credentialed success must win over amd64's stale anonymous one)",
			resp.Items[0]["anonymous"],
		)
	}
}

// TestImagesList_ContainerOnlyRow_GetsCheckData verifies that an image aggregate whose only
// current tracker is a container (no service currently resolves to this reference — e.g. the
// service that used to declare it was removed) still surfaces lastCheckAt/lastSuccessAt from a
// matching image_checks row, not just usedByContainers. The services-only merge loop must not
// leave a container-tracked row's check data unpopulated.
func TestImagesList_ContainerOnlyRow_GetsCheckData(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	ctx := context.Background()

	const trackedRef = "ghcr.io/acme/orphaned-service-app:latest"

	// No service declares trackedRef — only a container does.
	err := queries.UpsertContainer(ctx, &db.UpsertContainerParams{
		ContainerID: "c1",
		Name:        "orphaned-app",
		ImageRef:    trackedRef,
		Status:      "running",
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert container: %v", err)
	}

	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef: trackedRef,
		Platform: "linux/amd64",
		RemoteDigest: sql.NullString{
			String: "sha256:containeronly000000000000000000000",
			Valid:  true,
		},
		LastCheckAt:   100,
		LastSuccessAt: sql.NullInt64{Int64: 100, Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}

	hdl := images.New(queries, noopChecker{})
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/images", http.NoBody)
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

	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	if _, ok := resp.Items[0]["lastCheckAt"]; !ok {
		t.Errorf("lastCheckAt missing for a container-only tracked row: %+v", resp.Items[0])
	}

	if _, ok := resp.Items[0]["lastSuccessAt"]; !ok {
		t.Errorf("lastSuccessAt missing for a container-only tracked row: %+v", resp.Items[0])
	}
}

// TestCheckAll_FullSweep_PublishesImageCheckStale verifies that the manual POST /api/images/check
// full-sweep branch (no ref in the request body) triggers image_check.stale publication just like
// the scheduled scan job and the startup sweep — a manually triggered scan is also "a scan run"
// per images.md §9.10.4, not a silent exception.
func TestCheckAll_FullSweep_PublishesImageCheckStale(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	ctx := context.Background()

	const trackedRef = "ghcr.io/acme/app:latest"

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-1",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  trackedRef,
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	// Pre-populate a stale row (never succeeded) — noopChecker's CheckAll is a no-op, so this row
	// is what PublishStaleImageChecks must find and report; the test only needs CheckAll to
	// *return* as if a scan happened, not to actually perform registry I/O.
	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:    trackedRef,
		Platform:    "linux/amd64",
		LastCheckAt: 100,
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}

	bus := eventbus.New()
	sub := bus.Subscribe()

	t.Cleanup(sub.Unsubscribe)

	hdl := images.New(queries, noopChecker{})
	hdl.SetScanRunDiagnostics(bus, time.Hour, nil)

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/images/check", http.NoBody)
	rec := httptest.NewRecorder()
	hdl.CheckAll(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusOK)
	}

	deadline := time.Now().Add(2 * time.Second)

	for time.Now().Before(deadline) {
		select {
		case evt := <-sub.C():
			if evt.Type == eventbus.EventImageCheckStale {
				return
			}
		case <-time.After(50 * time.Millisecond):
		}
	}

	t.Fatal("expected an image_check.stale event from the full-sweep CheckAll branch, none arrived")
}

// errFailingCheckAll is returned unconditionally by failingChecker.CheckAll.
var errFailingCheckAll = errors.New("registry infrastructure failure")

// failingChecker's CheckAll always fails, letting a test exercise CheckAll's error branch without
// depending on any specific reason a real sweep could fail.
type failingChecker struct{ noopChecker }

func (failingChecker) CheckAll(_ context.Context) (imagecheck.Summary, error) {
	return imagecheck.Summary{}, errFailingCheckAll
}

// Sweep fails the same way: the endpoint calls it rather than CheckAll, and the digest half of a
// sweep is what its error is about.
func (failingChecker) Sweep(
	_ context.Context,
) (imagecheck.Summary, imagecheck.ReleaseSummary, error) {
	return imagecheck.Summary{}, imagecheck.ReleaseSummary{}, errFailingCheckAll
}

// logCapture is a minimal slog.Handler that records every log record's message, letting a test
// assert a warning fired without depending on log output formatting.
type logCapture struct {
	mu   sync.Mutex
	msgs []string
}

func (*logCapture) Enabled(context.Context, slog.Level) bool { return true }

//nolint:gocritic // slog.Handler requires slog.Record by value; cannot change the signature.
func (lc *logCapture) Handle(_ context.Context, rec slog.Record) error {
	lc.mu.Lock()
	defer lc.mu.Unlock()

	lc.msgs = append(lc.msgs, rec.Message)

	return nil
}

func (lc *logCapture) WithAttrs(_ []slog.Attr) slog.Handler { return lc }
func (lc *logCapture) WithGroup(_ string) slog.Handler      { return lc }

func (lc *logCapture) messages() []string {
	lc.mu.Lock()
	defer lc.mu.Unlock()

	return append([]string(nil), lc.msgs...)
}

func withCapturedLogs(t *testing.T) *logCapture {
	t.Helper()

	capture := &logCapture{}
	original := logger.L()

	logger.Set(slog.New(capture))

	t.Cleanup(func() {
		logger.Set(original)
	})

	return capture
}

// TestCheckAll_FullSweep_WarnsUnmatchedRegistryHost locks in that the manual full-sweep branch of
// POST /api/images/check also runs the unmatched-registry-host check (images.md §9.10.1), not only
// image_check.stale — a manually triggered scan is "a scan run" for both end-of-scan-run
// diagnostics, not a silent exception for either one.
func TestCheckAll_FullSweep_WarnsUnmatchedRegistryHost(t *testing.T) {
	// Not t.Parallel(): withCapturedLogs mutates the process-wide logger.
	capture := withCapturedLogs(t)

	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-1",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "nginx:latest",
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	hdl := images.New(queries, noopChecker{})
	hdl.SetScanRunDiagnostics(eventbus.New(), time.Hour, []string{"ghrc.io"})

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/images/check", http.NoBody)
	rec := httptest.NewRecorder()
	hdl.CheckAll(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusOK)
	}

	found := false

	for _, msg := range capture.messages() {
		if strings.Contains(msg, "matches no tracked image") {
			found = true
		}
	}

	if !found {
		t.Errorf(
			"expected an unmatched-registry-host warning from the full-sweep CheckAll branch, got: %v",
			capture.messages(),
		)
	}
}

// TestCheckAll_FullSweep_WarnsUnmatchedRegistryHost_EvenWhenCheckAllFails locks in that a failed
// full sweep (a registry/infrastructure error from Engine.CheckAll) still runs the unmatched-
// registry-host check — it does not depend on anything CheckAll itself produced, so a registry
// failure must not also suppress this unrelated, local diagnostic.
func TestCheckAll_FullSweep_WarnsUnmatchedRegistryHost_EvenWhenCheckAllFails(t *testing.T) {
	// Not t.Parallel(): withCapturedLogs mutates the process-wide logger.
	capture := withCapturedLogs(t)

	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-1",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "nginx:latest",
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	hdl := images.New(queries, failingChecker{})
	hdl.SetScanRunDiagnostics(eventbus.New(), time.Hour, []string{"ghrc.io"})

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/images/check", http.NoBody)
	rec := httptest.NewRecorder()
	hdl.CheckAll(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusInternalServerError)
	}

	found := false

	for _, msg := range capture.messages() {
		if strings.Contains(msg, "matches no tracked image") {
			found = true
		}
	}

	if !found {
		t.Errorf(
			"expected the unmatched-registry-host warning even though CheckAll failed, got: %v",
			capture.messages(),
		)
	}
}

// orderRecorder captures the relative order in which independent parts of a request fire, so a
// test can assert on ordering directly rather than merely on presence.
type orderRecorder struct {
	mu     sync.Mutex
	events []string
}

func (or *orderRecorder) record(name string) {
	or.mu.Lock()
	defer or.mu.Unlock()

	or.events = append(or.events, name)
}

func (or *orderRecorder) recorded() []string {
	or.mu.Lock()
	defer or.mu.Unlock()

	return append([]string(nil), or.events...)
}

// orderTrackingChecker records "checkall" into a shared orderRecorder on every CheckAll call.
type orderTrackingChecker struct {
	noopChecker

	order *orderRecorder
}

func (c orderTrackingChecker) Sweep(
	ctx context.Context,
) (imagecheck.Summary, imagecheck.ReleaseSummary, error) {
	sum, err := c.CheckAll(ctx)

	return sum, imagecheck.ReleaseSummary{}, err
}

func (c orderTrackingChecker) CheckAll(ctx context.Context) (imagecheck.Summary, error) {
	c.order.record("checkall")

	return c.noopChecker.CheckAll(ctx)
}

// orderTrackingHandler is a slog.Handler that records "warn" into a shared orderRecorder whenever
// the unmatched-host warning is logged, alongside whatever else logCapture already does.
type orderTrackingHandler struct {
	*logCapture

	order *orderRecorder
}

//nolint:gocritic // slog.Handler requires slog.Record by value; cannot change the signature.
func (oh *orderTrackingHandler) Handle(ctx context.Context, rec slog.Record) error {
	if strings.Contains(rec.Message, "matches no tracked image") {
		oh.order.record("warn")
	}

	return oh.logCapture.Handle(ctx, rec)
}

// TestCheckAll_FullSweep_WarnsUnmatchedRegistryHost_AfterCheckAll locks in that the unmatched-
// registry-host warning fires strictly after CheckAll returns, not before it — "a scan run" per
// images.md §9.10.1 means this attempt's actual outcome, not a snapshot taken before it started.
func TestCheckAll_FullSweep_WarnsUnmatchedRegistryHost_AfterCheckAll(t *testing.T) {
	order := &orderRecorder{}
	capture := withCapturedLogs(t)
	logger.Set(slog.New(&orderTrackingHandler{logCapture: capture, order: order}))

	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-1",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "nginx:latest",
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	hdl := images.New(queries, orderTrackingChecker{order: order})
	hdl.SetScanRunDiagnostics(eventbus.New(), time.Hour, []string{"ghrc.io"})

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/images/check", http.NoBody)
	rec := httptest.NewRecorder()
	hdl.CheckAll(rec, req)

	events := order.recorded()

	checkAllIdx, warnIdx := -1, -1

	for i, ev := range events {
		switch ev {
		case "checkall":
			if checkAllIdx == -1 {
				checkAllIdx = i
			}
		case "warn":
			if warnIdx == -1 {
				warnIdx = i
			}
		}
	}

	if checkAllIdx == -1 || warnIdx == -1 {
		t.Fatalf("expected both a checkall event and a warn event, got: %v", events)
	}

	if warnIdx < checkAllIdx {
		t.Errorf(
			"expected the unmatched-host warning to fire after CheckAll returns, got order: %v",
			events,
		)
	}
}

// TestRefreshHistoryFailed_ComposeTargetOmitsServiceID is the phase's central promise, on the one
// path that can serve a Compose run today.
//
// A Compose workload has no service ID. Emitting `targetId` under `serviceId` would hand a client
// a value it would then resolve as a Swarm service and find nothing, so the field is absent and the
// generic identity carries the target instead.
func TestRefreshHistoryFailed_ComposeTargetOmitsServiceID(t *testing.T) {
	t.Parallel()

	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.InsertImageUpdateRun(ctx, &db.InsertImageUpdateRunParams{
		ID:         "run-compose",
		TargetType: "compose_service",
		TargetID:   "cmp_media_web",
		TargetName: sql.NullString{String: "media/web", Valid: true},
		ImageRef:   "registry.example/web:1",
		Outcome:    "timeout",
		Actor:      "scheduler",
		StartedAt:  time.Now().UTC().Unix(),
	})
	if err != nil {
		t.Fatalf("insert compose run: %v", err)
	}

	err = queries.InsertImageUpdateRun(ctx, &db.InsertImageUpdateRunParams{
		ID:         "run-service",
		TargetType: "service",
		TargetID:   "svc-1",
		TargetName: sql.NullString{String: "api", Valid: true},
		ImageRef:   "registry.example/api:1",
		Outcome:    "failed",
		Actor:      "scheduler",
		StartedAt:  time.Now().UTC().Unix(),
	})
	if err != nil {
		t.Fatalf("insert service run: %v", err)
	}

	hdl := images.New(queries, noopChecker{})

	req := httptest.NewRequestWithContext(
		ctx, http.MethodGet, "/api/images/refresh-history/failed", http.NoBody)
	rec := httptest.NewRecorder()

	hdl.RefreshHistoryFailed(rec, req)

	var resp struct {
		Items []struct {
			ID         string  `json:"id"`
			TargetType string  `json:"targetType"`
			TargetID   string  `json:"targetId"`
			TargetName *string `json:"targetName"`
			ServiceID  *string `json:"serviceId"`
		} `json:"items"`
	}

	decErr := json.NewDecoder(rec.Body).Decode(&resp)
	if decErr != nil {
		t.Fatalf("decode response: %v", decErr)
	}

	byID := map[string]int{}
	for idx := range resp.Items {
		byID[resp.Items[idx].ID] = idx
	}

	compose, ok := byID["run-compose"]
	if !ok {
		t.Fatalf("the Compose run is missing from the feed: %+v", resp.Items)
	}

	item := resp.Items[compose]

	if item.TargetType != "compose_service" || item.TargetID != "cmp_media_web" {
		t.Errorf("target = %q/%q, want the Compose workload", item.TargetType, item.TargetID)
	}

	if item.ServiceID != nil {
		t.Errorf("serviceId = %q, want it absent: a Compose workload has none", *item.ServiceID)
	}

	if item.TargetName == nil || *item.TargetName != "media/web" {
		t.Errorf("targetName = %v, want the workload's name", item.TargetName)
	}

	// The Swarm row alongside it still carries the field every existing client reads.
	service, ok := byID["run-service"]
	if !ok {
		t.Fatalf("the Swarm run is missing from the feed: %+v", resp.Items)
	}

	if resp.Items[service].ServiceID == nil || *resp.Items[service].ServiceID != "svc-1" {
		t.Errorf("serviceId = %v, want the Swarm service's own ID", resp.Items[service].ServiceID)
	}
}
