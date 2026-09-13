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
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/imagestate"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/problems"
	"github.com/leinardi/runhold/internal/workloadid"
)

// A refresh failure whose target is still on the old digest is unresolved: nothing has since fixed
// it, and the target still exists.
func TestRefreshFailureUnresolvedIsReported(t *testing.T) {
	t.Parallel()

	svc := service(testOldDigest)
	snap := &problems.Snapshot{
		Services:    []db.Service{svc},
		ImageChecks: []db.ImageCheck{successfulCheck(resolvedRef(&svc))},
		RefreshFailures: []db.ImageUpdateHistory{
			failedRefresh("service", testServiceID, "transport", testNow.Add(-time.Hour)),
		},
	}

	found := problems.Project(snap, testOptions())

	prob := find(t, found, problems.KindImageRefreshFailed)
	if prob.TargetID != testServiceID || prob.TargetType != "service" {
		t.Errorf("target = %s/%s, want service/%s", prob.TargetType, prob.TargetID, testServiceID)
	}

	if prob.Since != testNow.Add(-time.Hour).Format(time.RFC3339) {
		t.Errorf("since = %q, want the run's start", prob.Since)
	}
}

// A later applied run for the same target means a refresh has since landed.
func TestRefreshFailureResolvedByLaterAppliedRun(t *testing.T) {
	t.Parallel()

	svc := service(testOldDigest)
	snap := &problems.Snapshot{
		Services:    []db.Service{svc},
		ImageChecks: []db.ImageCheck{successfulCheck(resolvedRef(&svc))},
		RefreshFailures: []db.ImageUpdateHistory{
			failedRefresh("service", testServiceID, "transport", testNow.Add(-time.Hour)),
		},
		LastApplied: []db.LastAppliedRefresh{{
			TargetType:    "service",
			TargetID:      testServiceID,
			LastAppliedAt: testNow.Add(-time.Minute).Unix(),
		}},
	}

	if has(problems.Project(snap, testOptions()), problems.KindImageRefreshFailed) {
		t.Error("a later applied run must resolve the recorded failure")
	}
}

// An *earlier* applied run resolves nothing: the failure happened after it.
func TestRefreshFailureNotResolvedByEarlierAppliedRun(t *testing.T) {
	t.Parallel()

	svc := service(testOldDigest)
	snap := &problems.Snapshot{
		Services:    []db.Service{svc},
		ImageChecks: []db.ImageCheck{successfulCheck(resolvedRef(&svc))},
		RefreshFailures: []db.ImageUpdateHistory{
			failedRefresh("service", testServiceID, "transport", testNow.Add(-time.Hour)),
		},
		LastApplied: []db.LastAppliedRefresh{{
			TargetType:    "service",
			TargetID:      testServiceID,
			LastAppliedAt: testNow.Add(-2 * time.Hour).Unix(),
		}},
	}

	if !has(problems.Project(snap, testOptions()), problems.KindImageRefreshFailed) {
		t.Error("an applied run older than the failure must not resolve it")
	}
}

// An applied run recorded against a different target type must not resolve this target's failure.
func TestRefreshFailureNotResolvedByOtherTargetType(t *testing.T) {
	t.Parallel()

	svc := service(testOldDigest)
	snap := &problems.Snapshot{
		Services:    []db.Service{svc},
		ImageChecks: []db.ImageCheck{successfulCheck(resolvedRef(&svc))},
		RefreshFailures: []db.ImageUpdateHistory{
			failedRefresh("service", testServiceID, "transport", testNow.Add(-time.Hour)),
		},
		LastApplied: []db.LastAppliedRefresh{{
			TargetType:    "compose_service",
			TargetID:      testServiceID,
			LastAppliedAt: testNow.Unix(),
		}},
	}

	if !has(problems.Project(snap, testOptions()), problems.KindImageRefreshFailed) {
		t.Error("a Compose target's applied run must not resolve a Swarm service's failure")
	}
}

// The target's current check reading `current` resolves the failure however it got there — a hand
// rolled deploy is as good an answer as a Runhold refresh.
func TestRefreshFailureResolvedWhenCheckIsCurrent(t *testing.T) {
	t.Parallel()

	svc := service(testDigest)
	snap := &problems.Snapshot{
		Services:    []db.Service{svc},
		ImageChecks: []db.ImageCheck{successfulCheck(resolvedRef(&svc))},
		RefreshFailures: []db.ImageUpdateHistory{
			failedRefresh("service", testServiceID, "transport", testNow.Add(-time.Hour)),
		},
	}

	if has(problems.Project(snap, testOptions()), problems.KindImageRefreshFailed) {
		t.Error("a target whose check reads current must resolve the recorded failure")
	}
}

// A target that no longer exists has no state left to be wrong.
func TestRefreshFailureResolvedWhenTargetGone(t *testing.T) {
	t.Parallel()

	snap := &problems.Snapshot{
		RefreshFailures: []db.ImageUpdateHistory{
			failedRefresh("service", "removed", "transport", testNow.Add(-time.Hour)),
		},
	}

	if has(problems.Project(snap, testOptions()), problems.KindImageRefreshFailed) {
		t.Error("a removed target must resolve its recorded failure")
	}
}

// A target type this package cannot resolve keeps its failure: silence is not evidence.
func TestRefreshFailureUnknownTargetTypeIsKept(t *testing.T) {
	t.Parallel()

	snap := &problems.Snapshot{
		RefreshFailures: []db.ImageUpdateHistory{
			failedRefresh("something_else", "x", "transport", testNow.Add(-time.Hour)),
		},
	}

	if !has(problems.Project(snap, testOptions()), problems.KindImageRefreshFailed) {
		t.Error(
			"an unresolvable target type must keep its failure rather than silently clearing it",
		)
	}
}

// Compose targets resolve through their workload id back to one of their containers.
func TestComposeRefreshFailureResolvesThroughContainers(t *testing.T) {
	t.Parallel()

	targetID := workloadid.Compose(testAgentID, "media", "web")
	cont := db.Container{
		ContainerID:    "c1",
		AgentID:        text(testAgentID),
		Name:           "media-web-1",
		ImageRef:       testImageRef,
		ImageDigest:    text(testDigest),
		Status:         "running",
		ComposeProject: text("media"),
		ComposeService: text("web"),
	}
	target := checkmodel.TargetFromContainer(&cont)
	ref := imagestate.ResolvedRefForTarget(&target, labels.Defaults{})

	snap := &problems.Snapshot{
		Containers:  []db.Container{cont},
		ImageChecks: []db.ImageCheck{successfulCheck(ref)},
		RefreshFailures: []db.ImageUpdateHistory{
			failedRefresh("compose_service", targetID, "transport", testNow.Add(-time.Hour)),
		},
	}

	if has(problems.Project(snap, testOptions()), problems.KindImageRefreshFailed) {
		t.Error("a Compose target running the current digest must resolve its failure")
	}

	// With no container left for that project/service, the workload is gone.
	snap.Containers = nil
	snap.ImageChecks = nil

	if has(problems.Project(snap, testOptions()), problems.KindImageRefreshFailed) {
		t.Error("a Compose workload with no containers left is gone, so its failure resolves")
	}
}

// Only the newest run per target is reported; the same target's older failures are its history.
func TestRefreshFailuresDedupedByTarget(t *testing.T) {
	t.Parallel()

	svc := service(testOldDigest)
	newer := failedRefresh("service", testServiceID, "transport", testNow.Add(-time.Hour))
	older := failedRefresh("service", testServiceID, "tls", testNow.Add(-2*time.Hour))
	older.ID = "run0"

	snap := &problems.Snapshot{
		Services:        []db.Service{svc},
		ImageChecks:     []db.ImageCheck{successfulCheck(resolvedRef(&svc))},
		RefreshFailures: []db.ImageUpdateHistory{newer, older},
	}

	found := problems.Project(snap, testOptions())

	count := 0

	for idx := range found {
		if found[idx].Kind == problems.KindImageRefreshFailed {
			count++
		}
	}

	if count != 1 {
		t.Errorf("refresh failures reported = %d, want 1", count)
	}
}

// Outcomes that are not failures must not be announced as failures.
func TestRefreshOutcomeWording(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"timeout": "refresh outcome unknown — it may or may not have taken effect",
		"partial": "refresh partially applied — some instances refreshed and some did not",
	}

	for outcome, want := range cases {
		svc := service(testOldDigest)
		run := failedRefresh("service", testServiceID, "", testNow.Add(-time.Hour))
		run.Outcome = outcome

		snap := &problems.Snapshot{
			Services:        []db.Service{svc},
			ImageChecks:     []db.ImageCheck{successfulCheck(resolvedRef(&svc))},
			RefreshFailures: []db.ImageUpdateHistory{run},
		}

		prob := find(t, problems.Project(snap, testOptions()), problems.KindImageRefreshFailed)
		if prob.Detail != want {
			t.Errorf("%s detail = %q, want %q", outcome, prob.Detail, want)
		}
	}
}
