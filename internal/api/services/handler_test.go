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
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

// TestServicesList_GroupAndDescriptionAreLifted: both labels are in the labels blob already, and
// are lifted onto the payload so a client renders them without knowing the runhold.* vocabulary.
// Read-only: the declaration owns them, and there is no endpoint that writes either.
func TestServicesList_GroupAndDescriptionAreLifted(t *testing.T) {
	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-grouped",
		Name:      "proxy",
		Mode:      "replicated",
		ImageRef:  "traefik:3",
		Labels: sql.NullString{
			String: `{"runhold.group":"edge","runhold.description":"Internal reverse proxy"}`,
			Valid:  true,
		},
	})
	if err != nil {
		t.Fatalf("upsert grouped service: %v", err)
	}

	err = queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID: "svc-plain",
		Name:      "worker",
		Mode:      "replicated",
		ImageRef:  "worker:1",
	})
	if err != nil {
		t.Fatalf("upsert plain service: %v", err)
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

	byName := map[string]map[string]any{}

	for _, item := range resp.Items {
		name, _ := item["name"].(string)
		byName[name] = item
	}

	if got := byName["proxy"]["group"]; got != "edge" {
		t.Errorf("group: got %v want %q", got, "edge")
	}

	if got := byName["proxy"]["description"]; got != "Internal reverse proxy" {
		t.Errorf("description: got %v want %q", got, "Internal reverse proxy")
	}

	// Omitted rather than null or empty: a service with no group is not in a group named "".
	if _, present := byName["worker"]["group"]; present {
		t.Error("an unlabelled service must not carry a group key at all")
	}

	if _, present := byName["worker"]["description"]; present {
		t.Error("an unlabelled service must not carry a description key at all")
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

// TestServicesGet_ForensicsTransitions: the services row holds only the current rollout state, so a
// panel reading it alone shows a completed rollback and nothing about the update that led there.
// The detail endpoint carries the sequence; the list endpoint deliberately does not, since that
// would be one query per service for a panel only the detail page renders.
func TestServicesGet_ForensicsTransitions(t *testing.T) {
	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-transitions",
		Name:        "web",
		Mode:        "replicated",
		ImageRef:    "nginx:1.27",
		UpdateState: sql.NullString{String: "rollback_completed", Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	base := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	steps := []struct {
		state    string
		previous string
		message  string
	}{
		{state: "updating", previous: "", message: ""},
		{state: "paused", previous: "updating", message: "update paused due to failure"},
		{state: "rollback_started", previous: "paused", message: ""},
		{state: "rollback_completed", previous: "rollback_started", message: ""},
	}

	for idx, step := range steps {
		err = queries.InsertServiceUpdateTransition(ctx, &db.InsertServiceUpdateTransitionParams{
			ServiceID:     "svc-transitions",
			State:         step.state,
			PreviousState: step.previous,
			Message:       step.message,
			OccurredAt:    base.Add(time.Duration(idx) * time.Minute),
		})
		if err != nil {
			t.Fatalf("insert transition %s: %v", step.state, err)
		}
	}

	hdl := services.New(queries, nil, nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services/svc-transitions",
		http.NoBody,
	)
	req = withChi(req, "svc-transitions")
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

	transitions, ok := forensics["transitions"].([]any)
	if !ok || len(transitions) != len(steps) {
		t.Fatalf("transitions: got %#v, want %d entries", forensics["transitions"], len(steps))
	}

	// Newest first: the operator reads what just happened, then what led to it.
	newest, _ := transitions[0].(map[string]any)
	if newest["state"] != "rollback_completed" {
		t.Errorf("transitions[0].state: got %v want %q", newest["state"], "rollback_completed")
	}

	if newest["previousState"] != "rollback_started" {
		t.Errorf(
			"transitions[0].previousState: got %v want %q",
			newest["previousState"],
			"rollback_started",
		)
	}

	// The intermediate states are the point: without them the panel says a rollback finished and
	// never says the update paused first.
	paused, _ := transitions[2].(map[string]any)
	if paused["state"] != "paused" || paused["message"] != "update paused due to failure" {
		t.Errorf("transitions[2]: got %#v, want the paused step with its message", paused)
	}

	// The first state a service was ever seen in has nothing before it, and an empty string beside
	// it would read as a state called "".
	oldest, _ := transitions[len(steps)-1].(map[string]any)
	if _, present := oldest["previousState"]; present {
		t.Errorf("transitions[last].previousState: got %v, want it absent", oldest["previousState"])
	}
}

// The published contract says "up to the ten most recent". A service that rolls out often has more
// than ten, and a panel is not a log.
func TestServicesGet_ForensicsTransitionsCapped(t *testing.T) {
	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-many",
		Name:        "web",
		Mode:        "replicated",
		ImageRef:    "nginx:1.27",
		UpdateState: sql.NullString{String: "completed", Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	base := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)

	for idx := range 12 {
		err = queries.InsertServiceUpdateTransition(ctx, &db.InsertServiceUpdateTransitionParams{
			ServiceID:  "svc-many",
			State:      fmt.Sprintf("state-%02d", idx),
			OccurredAt: base.Add(time.Duration(idx) * time.Minute),
		})
		if err != nil {
			t.Fatalf("insert transition %d: %v", idx, err)
		}
	}

	// A row with no state at all: the hub writes one whenever the collected state differs from the
	// stored one, and Docker reporting no UpdateStatus makes that an empty string. It is not a step
	// and must not be rendered as an arrow pointing at nothing.
	err = queries.InsertServiceUpdateTransition(ctx, &db.InsertServiceUpdateTransitionParams{
		ServiceID:  "svc-many",
		State:      "",
		OccurredAt: base.Add(20 * time.Minute),
	})
	if err != nil {
		t.Fatalf("insert stateless transition: %v", err)
	}

	hdl := services.New(queries, nil, nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services/svc-many",
		http.NoBody,
	)
	req = withChi(req, "svc-many")
	rec := httptest.NewRecorder()
	hdl.Get(rec, req)

	var resp struct {
		Forensics struct {
			Transitions []struct {
				State string `json:"state"`
			} `json:"transitions"`
		} `json:"forensics"`
	}

	err = json.NewDecoder(rec.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	// Ten read, one of them dropped for having no state — the cap is on what is read, not on what
	// survives, so a stateless row costs a slot rather than being replaced by an older one.
	if len(resp.Forensics.Transitions) != 9 {
		t.Fatalf("transitions: got %d, want 9 (10 read, the stateless one dropped)",
			len(resp.Forensics.Transitions))
	}

	if resp.Forensics.Transitions[0].State != "state-11" {
		t.Errorf("transitions[0].state: got %q want %q",
			resp.Forensics.Transitions[0].State, "state-11")
	}

	if resp.Forensics.Transitions[8].State != "state-03" {
		t.Errorf("transitions[8].state: got %q want %q (the tenth-newest row)",
			resp.Forensics.Transitions[8].State, "state-03")
	}
}

// TestServicesList_OmitsTransitions: one query per service for a panel the list never renders is
// what this endpoint exists not to do.
func TestServicesList_OmitsTransitions(t *testing.T) {
	queries := openTestDB(t)
	ctx := context.Background()

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-transitions",
		Name:        "web",
		Mode:        "replicated",
		ImageRef:    "nginx:1.27",
		UpdateState: sql.NullString{String: "completed", Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert service: %v", err)
	}

	err = queries.InsertServiceUpdateTransition(ctx, &db.InsertServiceUpdateTransitionParams{
		ServiceID:  "svc-transitions",
		State:      "completed",
		OccurredAt: time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("insert transition: %v", err)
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

	var resp struct {
		Items []struct {
			Forensics struct {
				Transitions []any `json:"transitions"`
			} `json:"forensics"`
		} `json:"items"`
	}

	err = json.NewDecoder(rec.Body).Decode(&resp)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	if resp.Items[0].Forensics.Transitions != nil {
		t.Errorf("list transitions: got %#v, want none", resp.Items[0].Forensics.Transitions)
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
