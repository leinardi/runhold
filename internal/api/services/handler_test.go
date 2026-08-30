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

package services_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/services"
	"github.com/leinardi/runhold/internal/db"
)

func TestServicesList_Empty(t *testing.T) {
	queries := openTestDB(t)
	hdl := services.New(queries, nil, nil, nil, nil)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusOK)
	}

	var resp struct {
		Items []any `json:"items"`
		Total int   `json:"total"`
	}

	err := json.NewDecoder(rec.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if resp.Total != 0 {
		t.Errorf("total: got %d want 0", resp.Total)
	}
}

func TestServicesGet_NotFound(t *testing.T) {
	queries := openTestDB(t)
	hdl := services.New(queries, nil, nil, nil, nil)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services/nonexistent",
		http.NoBody,
	)
	req = withChi(req, "nonexistent")
	rec := httptest.NewRecorder()
	hdl.Get(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusNotFound)
	}
}

func TestServicesList_WithData(t *testing.T) {
	queries := openTestDB(t)

	err := queries.UpsertService(context.Background(), &db.UpsertServiceParams{
		ServiceID: "svc-1",
		Name:      "web",
		Mode:      "replicated",
		ImageRef:  "nginx:latest",
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	err = queries.UpsertImageCheck(context.Background(), &db.UpsertImageCheckParams{
		ImageRef:      "nginx:latest",
		Platform:      "linux/amd64",
		RemoteDigest:  sql.NullString{String: "sha256:remote", Valid: true},
		LastCheckAt:   1,
		LastSuccessAt: sql.NullInt64{Int64: 1, Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}

	hdl := services.New(queries, nil, nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusOK)
	}

	var resp struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}

	err = json.NewDecoder(rec.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if resp.Total != 1 {
		t.Errorf("total: got %d want 1", resp.Total)
	}

	if resp.Items[0]["serviceId"] != "svc-1" {
		t.Errorf("serviceId: got %v", resp.Items[0]["serviceId"])
	}

	if resp.Items[0]["remoteDigest"] != "sha256:remote" {
		t.Errorf("remoteDigest: got %v", resp.Items[0]["remoteDigest"])
	}
}

// TestServicesList_MixedPlatformFailure_WorstStateWins verifies that when one platform succeeds
// and another fails in the same scan (identical last_check_at, so a naive "first row" pick would
// tie-break on platform name and silently pick whichever platform sorts first alphabetically),
// the service reports the failure — never a success that hides a same-scan platform failure.
func TestServicesList_MixedPlatformFailure_WorstStateWins(t *testing.T) {
	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-mixed-platform",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "ghcr.io/org/app:latest",
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	// amd64 succeeds; arm64 fails with no_credential. Same last_check_at — "linux/amd64" sorts
	// before "linux/arm64", so a naive first-row pick (ListImageChecks' platform ASC tie-break)
	// would silently discard the arm64 failure.
	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef: "ghcr.io/org/app:latest",
		Platform: "linux/amd64",
		RemoteDigest: sql.NullString{
			String: "sha256:amd64success0000000000000000000000000000",
			Valid:  true,
		},
		LastCheckAt:   1,
		LastSuccessAt: sql.NullInt64{Int64: 1, Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert amd64 check: %v", err)
	}

	err = queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:     "ghcr.io/org/app:latest",
		Platform:     "linux/arm64",
		FailureClass: sql.NullString{String: "no_credential", Valid: true},
		FailureDetail: sql.NullString{
			String: `no credential configured for "ghcr.io"`,
			Valid:  true,
		},
		LastCheckAt: 1,
	})
	if err != nil {
		t.Fatalf("upsert arm64 check: %v", err)
	}

	hdl := services.New(queries, nil, nil, nil, nil)
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/services", http.NoBody)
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

	got, _ := resp.Items[0]["updateState"].(string)
	if got != "no-credential" {
		t.Errorf(
			"updateState: got %q, want %q (arm64's failure must win over amd64's same-scan success)",
			got,
			"no-credential",
		)
	}
}

func TestServicesList_SemverPinnedState(t *testing.T) {
	queries := openTestDB(t)

	err := queries.UpsertService(context.Background(), &db.UpsertServiceParams{
		ServiceID: "svc-semver",
		Name:      "app",
		Mode:      "replicated",
		ImageRef:  "nginx:1.27.3",
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}

	hdl := services.New(queries, nil, nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusOK)
	}

	var resp struct {
		Items []map[string]any `json:"items"`
		Total int              `json:"total"`
	}

	err = json.NewDecoder(rec.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if resp.Total != 1 {
		t.Fatalf("total: got %d want 1", resp.Total)
	}

	got, _ := resp.Items[0]["updateState"].(string)
	if got != "semver-pinned" {
		t.Errorf("updateState: got %q want %q", got, "semver-pinned")
	}

	src, _ := resp.Items[0]["policySource"].(string)
	if src != "inferred" {
		t.Errorf("policySource: got %q want %q", src, "inferred")
	}
}

// TestServicesList_PinnedBaseWithFloatingOverride_ChecksOverride verifies pin classification
// uses the effective resolved reference (runhold.declared-image override), not the base
// svc.ImageRef — a digest-pinned base with a floating override is actually checked against the
// override by the engine, so it must not be reported as "pinned" (which would hide a recorded
// failure entirely, since a pinned image is never re-checked).
func TestServicesList_PinnedBaseWithFloatingOverride_ChecksOverride(t *testing.T) {
	queries := openTestDB(t)
	ctx := context.Background()

	pinnedRef := "nginx@sha256:aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111"

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-pinned-override",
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

	hdl := services.New(queries, nil, nil, nil, nil)
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/services", http.NoBody)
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

	got, _ := resp.Items[0]["updateState"].(string)
	if got != "no-credential" {
		t.Errorf(
			"updateState: got %q, want %q (declared-image override makes the pinned base ref irrelevant to classification)",
			got,
			"no-credential",
		)
	}
}

// TestServicesList_FloatingBaseWithPinnedOverride_ClassifiesPinned is the reverse case: a
// floating base reference whose declared-image override is itself digest-pinned must classify as
// pinned, since that is what the engine actually resolves against and never re-checks.
func TestServicesList_FloatingBaseWithPinnedOverride_ClassifiesPinned(t *testing.T) {
	queries := openTestDB(t)
	ctx := context.Background()

	overrideRef := "ghcr.io/org/app@sha256:bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222"

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-floating-pinned-override",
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

	hdl := services.New(queries, nil, nil, nil, nil)
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/services", http.NoBody)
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

	got, _ := resp.Items[0]["updateState"].(string)
	if got != "pinned" {
		t.Errorf(
			"updateState: got %q, want %q (floating base with a pinned override must classify as pinned)",
			got,
			"pinned",
		)
	}
}

// TestServicesList_MonitorOnlyWithFailure_SurfacesFailureNotMonitor verifies a recorded
// registry failure (no-credential here) is not masked behind "monitor" for a monitor-only
// service — monitor mode still runs checks and depends on registry connectivity, so hiding the
// failure would silently defeat images.md §9.10.2's "no credential configured" visibility goal.
func TestServicesList_MonitorOnlyWithFailure_SurfacesFailureNotMonitor(t *testing.T) {
	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-monitor-fail",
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

	hdl := services.New(queries, nil, nil, nil, nil)
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/services", http.NoBody)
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

	got, _ := resp.Items[0]["updateState"].(string)
	if got != "no-credential" {
		t.Errorf(
			"updateState: got %q, want %q (monitor-only must not mask a recorded failure)",
			got, "no-credential",
		)
	}
}

// TestServicesList_DeclaredImageLabelOverride_ReasonNamesOverrideHost verifies the reported
// no-credential reason names the registry actually resolved against (the runhold.declared-image
// override), not the host parsed from svc.ImageRef, which can be a different registry entirely.
func TestServicesList_DeclaredImageLabelOverride_ReasonNamesOverrideHost(t *testing.T) {
	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-declared-override",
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
	// not the declared svc.ImageRef — see resolvedImageRef).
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

	hdl := services.New(queries, nil, nil, nil, nil)
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/services", http.NoBody)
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
			"reason: got %q, must not name docker.io — that is svc.ImageRef's host, not the resolved one",
			reason,
		)
	}
}

func TestServicesGet_ForensicsRollbackAndFailures(t *testing.T) {
	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertNode(ctx, &db.UpsertNodeParams{
		NodeID:        "node-1",
		Hostname:      "pollux",
		Role:          "worker",
		Availability:  "active",
		Status:        "ready",
		EngineVersion: "27.4.0",
		OS:            "linux",
		Arch:          "amd64",
	})
	if err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	err = queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:       "svc-rollback",
		Name:            "web",
		Mode:            "replicated",
		ImageRef:        "nginx:1.27",
		UpdateState:     sql.NullString{String: "rollback_started", Valid: true},
		UpdateMsg:       sql.NullString{String: "update failed: task rejected", Valid: true},
		UpdateStartedAt: sql.NullString{String: "2026-01-02T15:04:05Z", Valid: true},
		PreviousImage:   sql.NullString{String: "nginx:1.26", Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	err = queries.UpsertTask(ctx, &db.UpsertTaskParams{
		TaskID:       "task-1",
		ServiceID:    sql.NullString{String: "svc-rollback", Valid: true},
		NodeID:       sql.NullString{String: "node-1", Valid: true},
		ImageRef:     "nginx:1.27",
		CurrentState: "rejected",
		DesiredState: "running",
		Error:        sql.NullString{String: "task rejected: healthcheck failed", Valid: true},
		CollectedAt:  "2026-01-02T15:04:10Z",
	})
	if err != nil {
		t.Fatalf("upsert task: %v", err)
	}

	hdl := services.New(queries, nil, nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services/svc-rollback",
		http.NoBody,
	)
	req = withChi(req, "svc-rollback")
	rec := httptest.NewRecorder()
	hdl.Get(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d want %d", rec.Code, http.StatusOK)
	}

	var resp map[string]any

	err = json.NewDecoder(rec.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	forensics, ok := resp["forensics"].(map[string]any)
	if !ok {
		t.Fatalf("forensics: missing or wrong type, got %#v", resp["forensics"])
	}

	if got, _ := forensics["rollback"].(bool); !got {
		t.Errorf("rollback: got %v want true", forensics["rollback"])
	}

	if got, _ := forensics["rollbackPhase"].(string); got != "started" {
		t.Errorf("rollbackPhase: got %q want %q", got, "started")
	}

	if got, _ := forensics["updateState"].(string); got != "rollback_started" {
		t.Errorf("updateState: got %q want %q", got, "rollback_started")
	}

	if got, _ := forensics["previousImage"].(string); got != "nginx:1.26" {
		t.Errorf("previousImage: got %q want %q", got, "nginx:1.26")
	}

	failures, ok := forensics["failures"].([]any)
	if !ok || len(failures) != 1 {
		t.Fatalf("failures: got %#v, want 1 entry", forensics["failures"])
	}

	failure, _ := failures[0].(map[string]any)
	if failure["node"] != "pollux" {
		t.Errorf(
			"failures[0].node: got %v want %q (hostname, not raw node ID)",
			failure["node"],
			"pollux",
		)
	}

	if failure["task"] != "task-1" {
		t.Errorf("failures[0].task: got %v want %q", failure["task"], "task-1")
	}
}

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

// withChi injects the chi "id" URL param into the request context.
func withChi(req *http.Request, value string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", value)

	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
}
