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

package imageview_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/imageview"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
)

// listResponse is the items half of the list envelope GET /api/images serves.
type listResponse[T any] struct {
	Items []T `json:"items"`
}

// listImages runs imageview.List with no configured label defaults and decodes the rows through
// their JSON encoding, so assertions read the field names and null/absent semantics the endpoint
// serves.
func listImages[T any](t *testing.T, queries *db.Queries) listResponse[T] {
	t.Helper()

	items, err := imageview.List(context.Background(), queries, labels.Defaults{})
	if err != nil {
		t.Fatalf("list images: %v", err)
	}

	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatalf("encode images: %v", err)
	}

	var resp listResponse[T]

	err = json.Unmarshal(raw, &resp.Items)
	if err != nil {
		t.Fatalf("decode images: %v", err)
	}

	return resp
}

// TestImagesList_SemverPinnedState verifies that the aggregate reports
// StateSemverPinned (not the historical StatePinned mismap) for semver-pinned image refs.
func TestImagesList_SemverPinnedState(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-img-semver",
		Name:      "app",
		ImageRef:  "nginx:1.27.3", // semver-pinned
	})

	resp := listImages[map[string]any](t, queries)

	if len(resp.Items) == 0 {
		t.Fatal("expected at least one image item")
	}

	gotState, _ := resp.Items[0]["updateState"].(string)
	if gotState != checkmodel.StateSemverPinned {
		t.Errorf(
			"updateState: got %q, want %q — semver-pinned mismap regression",
			gotState,
			checkmodel.StateSemverPinned,
		)
	}

	gotDecision, _ := resp.Items[0]["decision"].(string)
	if gotDecision != string(checkmodel.DecisionBlocked) {
		t.Errorf("decision: got %q, want %q", gotDecision, string(checkmodel.DecisionBlocked))
	}
}

// TestImagesList_DisabledOutranksASemverPin: runhold.update=disabled on a semver-looking tag reads
// as the label in force — monitor, skipped — not as a pin the operator did not choose.
func TestImagesList_DisabledOutranksASemverPin(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-img-disabled",
		Name:      "app",
		ImageRef:  "busybox:1.36",
		Labels:    sql.NullString{String: `{"runhold.update":"disabled"}`, Valid: true},
	})

	resp := listImages[map[string]any](t, queries)
	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	if got := resp.Items[0]["updateState"]; got != checkmodel.StateMonitor {
		t.Errorf("updateState = %v, want %q", got, checkmodel.StateMonitor)
	}

	if got := resp.Items[0]["decision"]; got != string(checkmodel.DecisionSkipped) {
		t.Errorf("decision = %v, want %q", got, checkmodel.DecisionSkipped)
	}
}

// TestImagesList_DigestPinnedState verifies that a digest-only pinned ref returns StatePinned
// (DecisionUnsafe) and is not incorrectly mapped to StateSemverPinned.
func TestImagesList_DigestPinnedState(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-img-digest",
		Name:      "app",
		ImageRef:  "nginx@sha256:aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111",
	})

	resp := listImages[map[string]any](t, queries)

	if len(resp.Items) == 0 {
		t.Fatal("expected at least one image item")
	}

	gotState, _ := resp.Items[0]["updateState"].(string)
	if gotState != checkmodel.StatePinned {
		t.Errorf("updateState: got %q, want %q", gotState, checkmodel.StatePinned)
	}

	gotDecision, _ := resp.Items[0]["decision"].(string)
	if gotDecision != string(checkmodel.DecisionUnsafe) {
		t.Errorf("decision: got %q, want %q", gotDecision, string(checkmodel.DecisionUnsafe))
	}
}

// TestImagesList_ConcurrentServicesSameDeclaredRef_DifferentOverrides_NoCrossContamination
// verifies the /api/images aggregation itself (buildImageAggregates / serviceState)
// does not blend two services' check data together when they share one declared ImageRef but
// override to different registries with opposite outcomes. Each service must surface its own,
// independently correct state.
func TestImagesList_ConcurrentServicesSameDeclaredRef_DifferentOverrides_NoCrossContamination(
	t *testing.T,
) {
	t.Parallel()

	queries := dbtest.Queries(t)
	ctx := context.Background()

	const declaredRef = "nginx:latest"

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-img-a",
		Name:      "app-a",
		ImageRef:  declaredRef,
		Labels: sql.NullString{
			String: `{"runhold.declared-image":"ghcr.io/org/app-a:latest"}`,
			Valid:  true,
		},
	})

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-img-b",
		Name:      "app-b",
		ImageRef:  declaredRef,
		Labels: sql.NullString{
			String: `{"runhold.declared-image":"ghcr.io/org/app-b:latest"}`,
			Valid:  true,
		},
	})

	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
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

	resp := listImages[map[string]any](t, queries)

	// Both services declare the same imageRef, so they aggregate into a single row; the
	// higher-priority (failure) state must win, sourced from A's own check — never blended with
	// or overwritten by B's unrelated, independently-succeeded override.
	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	gotState, _ := resp.Items[0]["updateState"].(string)
	if gotState != checkmodel.StateNoCredential {
		t.Errorf("updateState: got %q, want %q", gotState, checkmodel.StateNoCredential)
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

	queries := dbtest.Queries(t)
	ctx := context.Background()

	pinnedRef := "nginx@sha256:aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111"

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-img-pinned-override",
		Name:      "app",
		ImageRef:  pinnedRef,
		Labels: sql.NullString{
			String: `{"runhold.declared-image":"ghcr.io/org/app:latest"}`,
			Valid:  true,
		},
	})

	// Persisted under the resolved override (imagecheck persist.go persistCheck keys by result.ResolvedRef,
	// not the declared base ref — see imagestate.ResolvedImageRef).
	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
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

	resp := listImages[map[string]any](t, queries)

	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	gotState, _ := resp.Items[0]["updateState"].(string)
	if gotState != checkmodel.StateNoCredential {
		t.Errorf(
			"updateState: got %q, want %q (declared-image override makes the pinned base ref irrelevant to classification)",
			gotState,
			checkmodel.StateNoCredential,
		)
	}
}

// TestImagesList_FloatingBaseWithPinnedOverride_ClassifiesPinned is the reverse case: a floating
// base reference whose declared-image override is itself digest-pinned must classify as pinned.
func TestImagesList_FloatingBaseWithPinnedOverride_ClassifiesPinned(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	overrideRef := "ghcr.io/org/app@sha256:bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222"

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-img-floating-pinned-override",
		Name:      "app",
		ImageRef:  "nginx:latest",
		Labels: sql.NullString{
			String: `{"runhold.declared-image":"` + overrideRef + `"}`,
			Valid:  true,
		},
	})

	resp := listImages[map[string]any](t, queries)

	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	gotState, _ := resp.Items[0]["updateState"].(string)
	if gotState != checkmodel.StatePinned {
		t.Errorf(
			"updateState: got %q, want %q (floating base with a pinned override must classify as pinned)",
			gotState,
			checkmodel.StatePinned,
		)
	}
}

// TestImagesList_AnonymousFlag verifies a successful check with no matched credential
// surfaces anonymous: true on the Image DTO (images.md §9.10.2).
func TestImagesList_AnonymousFlag(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	ctx := context.Background()

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-img-anon",
		Name:      "app",
		ImageRef:  "nginx:latest",
	})

	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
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

	resp := listImages[map[string]any](t, queries)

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

	queries := dbtest.Queries(t)
	ctx := context.Background()

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-img-last-success",
		Name:      "app",
		ImageRef:  "nginx:latest",
	})

	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:      "nginx:latest",
		Platform:      "linux/amd64",
		RemoteDigest:  sql.NullString{String: "sha256:success1111", Valid: true},
		LastCheckAt:   100,
		LastSuccessAt: sql.NullInt64{Int64: 100, Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}

	resp := listImages[map[string]any](t, queries)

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

	queries := dbtest.Queries(t)
	ctx := context.Background()

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-img-never-success",
		Name:      "app",
		ImageRef:  "nginx:latest",
	})

	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
		ImageRef:     "nginx:latest",
		Platform:     "linux/amd64",
		FailureClass: sql.NullString{String: "auth", Valid: true},
		LastCheckAt:  100,
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}

	resp := listImages[map[string]any](t, queries)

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

	queries := dbtest.Queries(t)
	ctx := context.Background()

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-img-no-cred",
		Name:      "app",
		ImageRef:  "ghcr.io/org/app:latest",
	})

	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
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

	resp := listImages[map[string]any](t, queries)

	if len(resp.Items) == 0 {
		t.Fatal("expected at least one image item")
	}

	gotState, _ := resp.Items[0]["updateState"].(string)
	if gotState != checkmodel.StateNoCredential {
		t.Errorf("updateState: got %q, want %q", gotState, checkmodel.StateNoCredential)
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

	queries := dbtest.Queries(t)
	ctx := context.Background()

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-img-monitor-fail",
		Name:      "app",
		ImageRef:  "ghcr.io/org/app:latest",
		Labels:    sql.NullString{String: `{"runhold.update":"monitor-only"}`, Valid: true},
	})

	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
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

	resp := listImages[map[string]any](t, queries)

	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	gotState, _ := resp.Items[0]["updateState"].(string)
	if gotState != checkmodel.StateNoCredential {
		t.Errorf(
			"updateState: got %q, want %q (monitor-only must not mask a recorded failure)",
			gotState, checkmodel.StateNoCredential,
		)
	}
}

// TestImagesList_DeclaredImageLabelOverride_ReasonNamesOverrideHost mirrors the services-package
// regression: the reported reason must name the registry actually resolved against (the
// runhold.declared-image override), not the host parsed from the base image reference.
func TestImagesList_DeclaredImageLabelOverride_ReasonNamesOverrideHost(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	ctx := context.Background()

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-img-declared-override",
		Name:      "app",
		ImageRef:  "nginx:latest",
		Labels: sql.NullString{
			String: `{"runhold.declared-image":"ghcr.io/org/app:stable"}`,
			Valid:  true,
		},
	})

	// Persisted under the resolved override (imagecheck persist.go persistCheck keys by result.ResolvedRef,
	// not the declared base ref — see imagestate.ResolvedImageRef).
	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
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

	resp := listImages[map[string]any](t, queries)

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

	queries := dbtest.Queries(t)
	ctx := context.Background()

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-img-multi-anon",
		Name:      "app",
		ImageRef:  "nginx:latest",
	})

	// t1: amd64 succeeds anonymously.
	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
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

	resp := listImages[map[string]any](t, queries)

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

	queries := dbtest.Queries(t)
	ctx := context.Background()

	const trackedRef = "ghcr.io/acme/orphaned-service-app:latest"

	// No service declares trackedRef — only a container does.
	apitest.SeedContainer(t, queries, &db.UpsertContainerParams{
		ContainerID: "c1",
		Name:        "orphaned-app",
		ImageRef:    trackedRef,
		Status:      "running",
	})

	err := queries.UpsertImageCheck(ctx, &db.UpsertImageCheckParams{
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

	resp := listImages[map[string]any](t, queries)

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

const (
	rowRef      = "ghcr.io/acme/app:stable"
	platformDig = "sha256:aaaa000000000000000000000000000000000000000000000000000000000000"
	indexDig    = "sha256:bbbb000000000000000000000000000000000000000000000000000000000000"
	staleDig    = "sha256:cccc000000000000000000000000000000000000000000000000000000000000"
)

// seedRowCheck stores one successful check of rowRef, answering both of its digests.
func seedRowCheck(t *testing.T, queries *db.Queries) {
	t.Helper()

	err := queries.UpsertImageCheck(context.Background(), &db.UpsertImageCheckParams{
		ImageRef:      rowRef,
		Platform:      "linux/amd64",
		RemoteDigest:  sql.NullString{String: platformDig, Valid: true},
		IndexDigest:   sql.NullString{String: indexDig, Valid: true},
		LastCheckAt:   100,
		LastSuccessAt: sql.NullInt64{Int64: 100, Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}
}

func seedRowService(t *testing.T, queries *db.Queries, serviceID, imageRef, digest string) {
	t.Helper()

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID:   serviceID,
		Name:        serviceID,
		ImageRef:    imageRef,
		ImageDigest: sql.NullString{String: digest, Valid: digest != ""},
	})
}

// TestImagesList_MixedContributorsFoldToStale: a row's state is folded from each workload's own,
// derived against its own running digest. One stale workload makes the row stale, whichever
// workload happens to be listed first.
func TestImagesList_MixedContributorsFoldToStale(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedRowCheck(t, queries)
	seedRowService(t, queries, "svc-a-current", rowRef, indexDig)
	seedRowService(t, queries, "svc-b-stale", rowRef, staleDig)

	resp := listImages[map[string]any](t, queries)
	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1: %+v", len(resp.Items), resp.Items)
	}

	if got := resp.Items[0]["updateState"]; got != checkmodel.StateUpdateAvailable {
		t.Errorf("updateState = %v, want %q: one of two workloads is behind",
			got, checkmodel.StateUpdateAvailable)
	}
}

// TestImagesList_IndexDigestMatchReadsCurrent: a service runs the index digest Swarm resolved, and
// the check answers the platform digest beside it. Either one is the image the tag names.
func TestImagesList_IndexDigestMatchReadsCurrent(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedRowCheck(t, queries)
	seedRowService(t, queries, "svc-index", rowRef, indexDig)

	resp := listImages[map[string]any](t, queries)
	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	if got := resp.Items[0]["updateState"]; got != checkmodel.StateCurrent {
		t.Errorf("updateState = %v, want %q", got, checkmodel.StateCurrent)
	}

	if got := resp.Items[0]["indexDigest"]; got != indexDig {
		t.Errorf("indexDigest = %v, want the check's %q", got, indexDig)
	}
}

// TestImagesList_RunningDigestIsTheWinners: the row's running digest is the one its state was
// derived from. The current workload listed first runs another digest, and showing it beside an
// update-available verdict would read as a contradiction. A container's repo digest is shown bare.
func TestImagesList_RunningDigestIsTheWinners(t *testing.T) {
	t.Parallel()

	cases := map[string]func(t *testing.T, queries *db.Queries){
		"service": func(t *testing.T, queries *db.Queries) {
			t.Helper()
			seedRowService(t, queries, "svc-b-stale", rowRef, staleDig)
		},
		"container": func(t *testing.T, queries *db.Queries) {
			t.Helper()
			apitest.SeedContainer(t, queries, &db.UpsertContainerParams{
				ContainerID: "ctr-stale",
				Name:        "app",
				ImageRef:    rowRef,
				ImageDigest: sql.NullString{String: "ghcr.io/acme/app@" + staleDig, Valid: true},
				Status:      "running",
			})
		},
	}

	for name, seedStale := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			queries := dbtest.Queries(t)
			seedRowCheck(t, queries)
			seedRowService(t, queries, "svc-a-current", rowRef, indexDig)
			seedStale(t, queries)

			resp := listImages[map[string]any](t, queries)
			if len(resp.Items) != 1 {
				t.Fatalf("items: got %d want 1: %+v", len(resp.Items), resp.Items)
			}

			if got := resp.Items[0]["updateState"]; got != checkmodel.StateUpdateAvailable {
				t.Fatalf("updateState = %v, want %q", got, checkmodel.StateUpdateAvailable)
			}

			if got := resp.Items[0]["runningDigest"]; got != staleDig {
				t.Errorf("runningDigest = %v, want the stale winner's %q", got, staleDig)
			}
		})
	}
}

// TestImagesList_KernelArchNodeSharesTheCheckPlatform: a node reporting x86_64 runs linux/amd64,
// the platform its check row is stored under, so the node entry names that platform and finds the
// size the check measured.
func TestImagesList_KernelArchNodeSharesTheCheckPlatform(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedRowService(t, queries, "svc-kernel", rowRef, indexDig)

	err := queries.UpsertImageCheck(context.Background(), &db.UpsertImageCheckParams{
		ImageRef:      rowRef,
		Platform:      "linux/amd64",
		RemoteDigest:  sql.NullString{String: platformDig, Valid: true},
		IndexDigest:   sql.NullString{String: indexDig, Valid: true},
		SizeBytes:     sql.NullInt64{Int64: 4096, Valid: true},
		LastCheckAt:   100,
		LastSuccessAt: sql.NullInt64{Int64: 100, Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert image check: %v", err)
	}

	err = queries.UpsertNode(context.Background(), &db.UpsertNodeParams{
		NodeID: "node-kernel", Hostname: "node-kernel", Role: "worker", Availability: "active",
		Status: "ready", EngineVersion: "27.0.0", OS: "linux", Arch: "x86_64",
	})
	if err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	err = queries.UpsertTask(context.Background(), &db.UpsertTaskParams{
		TaskID:       "task-kernel",
		ServiceID:    sql.NullString{String: "svc-kernel", Valid: true},
		NodeID:       sql.NullString{String: "node-kernel", Valid: true},
		ImageRef:     rowRef,
		ImageDigest:  sql.NullString{String: indexDig, Valid: true},
		CurrentState: "running",
		DesiredState: "running",
		CollectedAt:  "2026-10-23T12:00:00Z",
	})
	if err != nil {
		t.Fatalf("upsert task: %v", err)
	}

	resp := listImages[map[string]any](t, queries)
	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	nodes, _ := resp.Items[0]["nodes"].([]any)
	if len(nodes) != 1 {
		t.Fatalf("nodes = %v, want one", resp.Items[0]["nodes"])
	}

	node, _ := nodes[0].(map[string]any)
	if node["platform"] != "linux/amd64" {
		t.Errorf("node platform = %v, want linux/amd64", node["platform"])
	}

	if node["sizeBytes"] != float64(4096) {
		t.Errorf(
			"node sizeBytes = %v, want 4096: the platform must match the check row's",
			node["sizeBytes"],
		)
	}
}

// TestImagesList_DigestQualifiedSpellingSharesTheRow: `docker stack deploy` writes tag@digest into
// a service's spec. That service runs the same image as a container on the tag, so the two share
// one row, under the base reference — and a row only digest-qualified services back is still
// listed, under that same identity.
func TestImagesList_DigestQualifiedSpellingSharesTheRow(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedRowCheck(t, queries)
	seedRowService(t, queries, "svc-stack", rowRef+"@"+indexDig, indexDig)
	seedRowService(t, queries, "svc-other-stack", "nginx:1.27@"+indexDig, indexDig)
	apitest.SeedContainer(t, queries, &db.UpsertContainerParams{
		ContainerID: "ctr-tag",
		Name:        "app",
		ImageRef:    rowRef,
		ImageDigest: sql.NullString{String: "ghcr.io/acme/app@" + indexDig, Valid: true},
		Status:      "running",
	})

	resp := listImages[map[string]any](t, queries)

	rows := map[string]map[string]any{}

	for _, item := range resp.Items {
		ref, _ := item["imageRef"].(string)
		rows[ref] = item
	}

	if len(rows) != 2 {
		t.Fatalf("rows = %v, want one per base reference", rows)
	}

	shared, ok := rows[rowRef]
	if !ok {
		t.Fatalf("no row for %q: %v", rowRef, rows)
	}

	services, _ := shared["usedByServices"].([]any)
	containers, _ := shared["usedByContainers"].([]any)

	if len(services) != 1 || len(containers) != 1 {
		t.Errorf(
			"row users = %v / %v, want the stack service and the container",
			services,
			containers,
		)
	}

	if _, ok := rows["docker.io/library/nginx:1.27"]; !ok {
		t.Errorf("a row backed only by a digest-qualified service is missing: %v", rows)
	}
}

// TestImagesList_ContainerOnlyRowGetsAState: a container's image has a state of its own, derived
// the way a service's is. A row nothing but containers back is no longer stateless.
func TestImagesList_ContainerOnlyRowGetsAState(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedRowCheck(t, queries)
	apitest.SeedContainer(t, queries, &db.UpsertContainerParams{
		ContainerID: "ctr-stale",
		Name:        "app",
		ImageRef:    rowRef,
		ImageDigest: sql.NullString{String: "ghcr.io/acme/app@" + staleDig, Valid: true},
		Status:      "running",
	})

	resp := listImages[map[string]any](t, queries)
	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	if got := resp.Items[0]["updateState"]; got != checkmodel.StateUpdateAvailable {
		t.Errorf("updateState = %v, want %q", got, checkmodel.StateUpdateAvailable)
	}
}

// TestImagesList_OneOffOnlyRowStillShowsItsCheck: a row nothing but a `compose run` one-off backs
// has no workload to derive a state for, but the check the engine stored for its image is still
// the row's to show.
func TestImagesList_OneOffOnlyRowStillShowsItsCheck(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedRowCheck(t, queries)
	apitest.SeedContainer(t, queries, &db.UpsertContainerParams{
		ContainerID:    "ctr-run",
		Name:           "app-run-1",
		ImageRef:       rowRef,
		Status:         "exited",
		ComposeProject: sql.NullString{String: "app", Valid: true},
		ComposeService: sql.NullString{String: "app", Valid: true},
		Labels:         sql.NullString{String: `{"com.docker.compose.oneoff":"True"}`, Valid: true},
	})

	resp := listImages[map[string]any](t, queries)
	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	if _, ok := resp.Items[0]["updateState"]; ok {
		t.Errorf(
			"updateState = %v, want none for a row no workload backs",
			resp.Items[0]["updateState"],
		)
	}

	if _, ok := resp.Items[0]["lastCheckAt"]; !ok {
		t.Errorf("lastCheckAt missing: %+v", resp.Items[0])
	}
}

// TestImagesList_ImageIDReferenceAddsNoRow: a container whose reference is its image ID — reported
// by an older agent after its tag moved, or run from an ID — names no image anyone could pull, and
// adds no docker.io/library/sha256 row. A container on the same image under its name still has one.
func TestImagesList_ImageIDReferenceAddsNoRow(t *testing.T) {
	t.Parallel()

	const imageID = "sha256:3333333333333333333333333333333333333333333333333333333333333333"

	queries := dbtest.Queries(t)
	seedRowCheck(t, queries)

	for containerID, ref := range map[string]string{"ctr-full-id": imageID, "ctr-short-id": imageID[len("sha256:"):][:12]} {
		apitest.SeedContainer(t, queries, &db.UpsertContainerParams{
			ContainerID: containerID,
			Name:        "by-id",
			ImageRef:    ref,
			ImageID:     sql.NullString{String: imageID, Valid: true},
			Status:      "running",
		})
	}

	apitest.SeedContainer(t, queries, &db.UpsertContainerParams{
		ContainerID: "ctr-named",
		Name:        "app",
		ImageRef:    rowRef,
		ImageID:     sql.NullString{String: imageID, Valid: true},
		ImageDigest: sql.NullString{String: "ghcr.io/acme/app@" + staleDig, Valid: true},
		Status:      "running",
	})

	resp := listImages[map[string]any](t, queries)
	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d (%v), want only the named row", len(resp.Items), resp.Items)
	}

	if got := resp.Items[0]["usedByContainers"]; !reflect.DeepEqual(got, []any{"ctr-named"}) {
		t.Errorf("usedByContainers = %v, want only the named container", got)
	}
}

// TestImagesList_UsedByNamesEachWorkloadOnce: a Swarm task's container is its service's, so it is
// not listed again beside the service, and the row names its consumers rather than listing IDs. A
// task container whose service is not listed, and a standalone container, stay containers.
func TestImagesList_UsedByNamesEachWorkloadOnce(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	apitest.SeedService(
		t,
		queries,
		&db.UpsertServiceParams{ServiceID: "svc-bash", Name: "rhlab_bash", ImageRef: "bash:5.2"},
	)

	// Only the task container knows the digest: left out of the consumers, it is still where the
	// row's running digest comes from when its service's spec carries none.
	for _, seed := range []struct{ id, name, service, digest string }{
		{id: "ctr-task", name: "rhlab_bash.1.abc", service: "svc-bash", digest: "bash@sha256:aaaa"},
		{id: "ctr-orphan-task", name: "gone.1.def", service: "svc-gone"},
		{id: "ctr-solo", name: "solo-bash"},
	} {
		apitest.SeedContainer(t, queries, &db.UpsertContainerParams{
			ContainerID:    seed.id,
			Name:           seed.name,
			ImageRef:       "bash:5.2",
			Status:         "running",
			SwarmServiceID: sql.NullString{String: seed.service, Valid: seed.service != ""},
			ImageDigest:    sql.NullString{String: seed.digest, Valid: seed.digest != ""},
		})
	}

	type consumer struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Name string `json:"name"`
	}

	resp := listImages[struct {
		UsedByServices   []string   `json:"usedByServices"`
		UsedByContainers []string   `json:"usedByContainers"`
		UsedBy           []consumer `json:"usedBy"`
		RunningDigest    *string    `json:"runningDigest"`
	}](t, queries)
	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d, want 1", len(resp.Items))
	}

	row := resp.Items[0]

	if !reflect.DeepEqual(row.UsedByServices, []string{"svc-bash"}) {
		t.Errorf("usedByServices = %v", row.UsedByServices)
	}

	if !reflect.DeepEqual(row.UsedByContainers, []string{"ctr-orphan-task", "ctr-solo"}) {
		t.Errorf(
			"usedByContainers = %v, want the task of the listed service left out",
			row.UsedByContainers,
		)
	}

	want := []consumer{
		{Type: "service", ID: "svc-bash", Name: "rhlab_bash"},
		{Type: "container", ID: "ctr-orphan-task", Name: "gone.1.def"},
		{Type: "container", ID: "ctr-solo", Name: "solo-bash"},
	}
	if !reflect.DeepEqual(row.UsedBy, want) {
		t.Errorf("usedBy = %+v, want %+v", row.UsedBy, want)
	}

	if row.RunningDigest == nil || *row.RunningDigest != "sha256:aaaa" {
		t.Errorf(
			"runningDigest = %v, want the left-out task container's sha256:aaaa",
			row.RunningDigest,
		)
	}
}
