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

package problems_test

import (
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/problems"
)

// A registry failure already accounted for by a refresh failure on the same reference is one
// problem, not two.
func TestRegistryFailureSuppressedByEquivalentRefreshFailure(t *testing.T) {
	t.Parallel()

	// The two sides of the suppression are keyed differently in production:
	// image_update_history.image_ref is the target's declared reference, image_checks.image_ref is
	// what the engine resolved. runhold.declared-image is exactly what makes them diverge, so the
	// fixture carries it rather than forcing the two strings equal by hand.
	svc := declaredImageService()
	ref := resolvedRef(&svc)

	if ref == svc.ImageRef {
		t.Fatalf("fixture must diverge: resolved %q equals declared %q", ref, svc.ImageRef)
	}

	snap := &problems.Snapshot{
		Services:    []db.Service{svc},
		ImageChecks: []db.ImageCheck{failedCheck(ref, "auth", "unauthorized")},
		RefreshFailures: []db.ImageUpdateHistory{
			failedRefresh("service", testServiceID, "auth", testNow.Add(-time.Hour)),
		},
	}

	found := problems.Project(snap, testOptions())

	if has(found, problems.KindRegistryAuthFailed) {
		t.Errorf(
			"registry auth failure must be suppressed by the equivalent refresh failure: %v",
			kinds(found),
		)
	}

	if !has(found, problems.KindImageRefreshFailed) {
		t.Error("the refresh failure itself must still be reported")
	}
}

// A reference failing now for a different reason than any refresh attempt hit is its own problem.
func TestRegistryFailureKeptWhenDifferentFromRefreshFailure(t *testing.T) {
	t.Parallel()

	svc := declaredImageService()
	ref := resolvedRef(&svc)

	snap := &problems.Snapshot{
		Services:    []db.Service{svc},
		ImageChecks: []db.ImageCheck{failedCheck(ref, "auth", "unauthorized")},
		RefreshFailures: []db.ImageUpdateHistory{
			failedRefresh("service", testServiceID, "tls", testNow.Add(-time.Hour)),
		},
	}

	found := problems.Project(snap, testOptions())
	if !has(found, problems.KindRegistryAuthFailed) {
		t.Errorf("a different current failure must still be reported: %v", kinds(found))
	}
}

// A refresh that failed for a reason of its own accounts for no registry state at all.
//
// image_update_history.failure_class records the refresh layer's own outcomes as well as the
// registry check's classes, and "refresh_error" is the ordinary case: a refresh only dispatches
// once a digest already resolved, so the failure is on the dispatch, not the registry. Reading it
// as a registry error would drop a genuine registry problem on a reference that other workloads
// share.
func TestRegistryFailureKeptWhenRefreshFailedForItsOwnReason(t *testing.T) {
	t.Parallel()

	svc := declaredImageService()
	ref := resolvedRef(&svc)

	snap := &problems.Snapshot{
		Services:    []db.Service{svc},
		ImageChecks: []db.ImageCheck{failedCheck(ref, "tls", "certificate expired")},
		RefreshFailures: []db.ImageUpdateHistory{
			failedRefresh("service", testServiceID, "refresh_error", testNow.Add(-time.Hour)),
		},
	}

	found := problems.Project(snap, testOptions())

	if !has(found, problems.KindRegistryCheckFailed) {
		t.Errorf(
			"a dispatch failure must not suppress the registry failure: %v",
			kinds(found),
		)
	}

	if !has(found, problems.KindImageRefreshFailed) {
		t.Error("the refresh failure itself must still be reported")
	}
}

// image_checks.failure_class also records a class that is not a failure to reach the registry at
// all: digest_only_pinned describes a reference with no mutable tag to resolve. Reporting it as a
// registry failure would put every digest-pinned image on the dashboard.
func TestDigestOnlyPinnedIsNotARegistryFailure(t *testing.T) {
	t.Parallel()

	svc := declaredImageService()
	ref := resolvedRef(&svc)

	snap := &problems.Snapshot{
		Services:    []db.Service{svc},
		ImageChecks: []db.ImageCheck{failedCheck(ref, "digest_only_pinned", "")},
	}

	found := problems.Project(snap, testOptions())

	if has(found, problems.KindRegistryCheckFailed) || has(found, problems.KindRegistryAuthFailed) {
		t.Errorf("a digest-only pin is not a registry failure: %v", kinds(found))
	}
}

// A missing credential is an authentication failure, not a generic registry error.
func TestNoCredentialIsAnAuthFailure(t *testing.T) {
	t.Parallel()

	snap := &problems.Snapshot{
		ImageChecks: []db.ImageCheck{failedCheck(testImageRef, "no_credential", "")},
	}

	prob := find(t, problems.Project(snap, testOptions()), problems.KindRegistryAuthFailed)
	if prob.Detail != "no registry credential configured" {
		t.Errorf("detail = %q", prob.Detail)
	}
}

// Non-auth registry failures land on the generic kind, and date from the last time the check worked.
func TestRegistryCheckFailedKindAndSince(t *testing.T) {
	t.Parallel()

	snap := &problems.Snapshot{
		ImageChecks: []db.ImageCheck{failedCheck("nginx:latest", "rate_limited", "")},
	}

	prob := find(t, problems.Project(snap, testOptions()), problems.KindRegistryCheckFailed)
	if prob.Detail != "registry check failed (registry-error)" {
		t.Errorf("detail = %q", prob.Detail)
	}

	if prob.Since != testNow.Add(-time.Hour).Format(time.RFC3339) {
		t.Errorf("since = %q, want the last successful check", prob.Since)
	}
}
