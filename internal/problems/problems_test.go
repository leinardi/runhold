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
	"database/sql"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/imagestate"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/problems"
	"github.com/leinardi/runhold/internal/workloadid"
)

const (
	testImageRef  = "nginx:latest"
	testDigest    = "sha256:aaaa"
	testOldDigest = "sha256:bbbb"
	testServiceID = "svc1"
	testAgentID   = "agent1"
)

var testNow = time.Date(2026, 9, 4, 12, 0, 0, 0, time.UTC)

func testOptions() *problems.Options {
	return &problems.Options{
		Now:                 testNow,
		Defaults:            labels.Defaults{},
		DiskWarnPercent:     85,
		DiskCriticalPercent: 95,
		RestartWindow:       15 * time.Minute,
	}
}

func text(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

func number(value int64) sql.NullInt64 {
	return sql.NullInt64{Int64: value, Valid: true}
}

func rfc3339(at time.Time) sql.NullString {
	return text(at.UTC().Format(time.RFC3339))
}

// service returns a healthy replicated service running imageRef at digest.
func service(digest string) db.Service {
	return db.Service{
		ServiceID:       testServiceID,
		Name:            "api",
		Mode:            "replicated",
		ReplicasDesired: number(2),
		ReplicasRunning: number(2),
		ImageRef:        testImageRef,
		ImageDigest:     text(digest),
	}
}

// declaredImageService is a service whose runhold.declared-image label points the digest check at a
// different registry, so its declared reference and its resolved one are two different strings —
// the divergence the accounted-reference keying has to survive.
func declaredImageService() db.Service {
	svc := service(testOldDigest)
	svc.Labels = text(`{"runhold.declared-image":"registry.example.com/team/nginx:latest"}`)

	return svc
}

// resolvedRef is the reference the engine would have persisted this service's check under, computed
// the same way the projection looks it up so the fixture cannot drift from the lookup.
func resolvedRef(svc *db.Service) string {
	target := checkmodel.TargetFromService(svc)

	return imagestate.ResolvedRefForTarget(&target, labels.Defaults{})
}

func successfulCheck(ref string) db.ImageCheck {
	return db.ImageCheck{
		ImageRef:      ref,
		Platform:      "linux/amd64",
		RemoteDigest:  text(testDigest),
		LastCheckAt:   testNow.Add(-time.Minute).Unix(),
		LastSuccessAt: number(testNow.Add(-time.Minute).Unix()),
	}
}

func failedCheck(ref, class, detail string) db.ImageCheck {
	return db.ImageCheck{
		ImageRef:      ref,
		Platform:      "linux/amd64",
		FailureClass:  text(class),
		FailureDetail: text(detail),
		LastCheckAt:   testNow.Add(-time.Minute).Unix(),
		LastSuccessAt: number(testNow.Add(-time.Hour).Unix()),
	}
}

func failedRefresh(
	targetType, targetID, failureClass string,
	startedAt time.Time,
) db.ImageUpdateHistory {
	return db.ImageUpdateHistory{
		ID:           "run1",
		TargetType:   targetType,
		TargetID:     targetID,
		TargetName:   text("api"),
		ImageRef:     testImageRef,
		Outcome:      "failed",
		FailureClass: text(failureClass),
		Actor:        "scheduler",
		StartedAt:    startedAt.Unix(),
	}
}

func kinds(found []problems.Problem) []problems.Kind {
	out := make([]problems.Kind, 0, len(found))
	for idx := range found {
		out = append(out, found[idx].Kind)
	}

	return out
}

func has(found []problems.Problem, kind problems.Kind) bool {
	for idx := range found {
		if found[idx].Kind == kind {
			return true
		}
	}

	return false
}

func find(t *testing.T, found []problems.Problem, kind problems.Kind) problems.Problem {
	t.Helper()

	for idx := range found {
		if found[idx].Kind == kind {
			return found[idx]
		}
	}

	t.Fatalf("no %s problem in %v", kind, kinds(found))

	return problems.Problem{}
}

// --- refresh-failure resolution ---------------------------------------------------------------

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

// --- registry checks --------------------------------------------------------------------------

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

// --- services ---------------------------------------------------------------------------------

func TestReplicaDeficit(t *testing.T) {
	t.Parallel()

	svc := service(testDigest)
	svc.ReplicasRunning = number(1)

	snap := &problems.Snapshot{
		Services: []db.Service{svc},
		FailedTasks: []db.Task{{
			TaskID:       "t1",
			ServiceID:    text(testServiceID),
			CurrentState: "failed",
			Error:        text("no suitable node"),
			FinishedAt:   rfc3339(testNow.Add(-time.Minute)),
		}},
	}

	prob := find(t, problems.Project(snap, testOptions()), problems.KindReplicaDeficit)
	if prob.Detail != "1/2 replicas running · no suitable node" {
		t.Errorf("detail = %q", prob.Detail)
	}

	if prob.Severity != problems.SeverityDanger {
		t.Errorf("severity = %q, want danger", prob.Severity)
	}
}

// Run-to-completion job modes finish with fewer running tasks than declared by design.
func TestJobModesAreNotDeficits(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{"replicated-job", "global-job"} {
		svc := service(testDigest)
		svc.Mode = mode
		svc.ReplicasRunning = number(0)

		if has(
			problems.Project(&problems.Snapshot{Services: []db.Service{svc}}, testOptions()),
			problems.KindReplicaDeficit,
		) {
			t.Errorf("%s must not be reported as a replica deficit", mode)
		}
	}
}

// A service mid-rollback is short of replicas because it is rolling back. One incident, one row.
func TestActiveRollbackReplacesDeficit(t *testing.T) {
	t.Parallel()

	svc := service(testDigest)
	svc.ReplicasRunning = number(1)
	svc.UpdateState = text("rollback_started")
	svc.UpdateStartedAt = rfc3339(testNow.Add(-10 * time.Minute))

	found := problems.Project(&problems.Snapshot{Services: []db.Service{svc}}, testOptions())

	if has(found, problems.KindReplicaDeficit) {
		t.Errorf("an active rollback must replace the deficit row: %v", kinds(found))
	}

	prob := find(t, found, problems.KindRollbackActive)
	if prob.Detail != "rollback started · 1/2 replicas running" {
		t.Errorf("detail = %q", prob.Detail)
	}

	if prob.Since != testNow.Add(-10*time.Minute).Format(time.RFC3339) {
		t.Errorf("since = %q", prob.Since)
	}
}

// A finished rollback is history, not a current problem.
func TestCompletedRollbackIsNotAProblem(t *testing.T) {
	t.Parallel()

	svc := service(testDigest)
	svc.UpdateState = text("rollback_completed")

	found := problems.Project(&problems.Snapshot{Services: []db.Service{svc}}, testOptions())
	if len(found) != 0 {
		t.Errorf("completed rollback produced %v", kinds(found))
	}
}

// A service at full strength that is still failing tasks is a problem no replica count shows.
func TestTaskFailedOnlyWhenRecentAndAtStrength(t *testing.T) {
	t.Parallel()

	recent := db.Task{
		TaskID:       "t1",
		ServiceID:    text(testServiceID),
		NodeID:       text("node1"),
		CurrentState: "failed",
		Error:        text("OOMKilled"),
		FinishedAt:   rfc3339(testNow.Add(-5 * time.Minute)),
	}

	found := problems.Project(&problems.Snapshot{
		Services:    []db.Service{service(testDigest)},
		FailedTasks: []db.Task{recent},
	}, testOptions())

	prob := find(t, found, problems.KindTaskFailed)
	if prob.Detail != "1 failed task · OOMKilled" {
		t.Errorf("detail = %q", prob.Detail)
	}

	if prob.NodeID != "node1" {
		t.Errorf("nodeId = %q, want node1", prob.NodeID)
	}

	// The same failure an hour later is history: without a window it would pin a recovered
	// service to the dashboard until task retention expired.
	old := recent
	old.FinishedAt = rfc3339(testNow.Add(-2 * time.Hour))

	if has(problems.Project(&problems.Snapshot{
		Services:    []db.Service{service(testDigest)},
		FailedTasks: []db.Task{old},
	}, testOptions()), problems.KindTaskFailed) {
		t.Error("an old failed task must not stay a current problem")
	}

	// A failure with no recorded finish time dates nothing, so it cannot be called recent.
	undated := recent
	undated.FinishedAt = sql.NullString{}

	if has(problems.Project(&problems.Snapshot{
		Services:    []db.Service{service(testDigest)},
		FailedTasks: []db.Task{undated},
	}, testOptions()), problems.KindTaskFailed) {
		t.Error("an undated failed task must not be assumed recent")
	}
}

// A service short of replicas reports the deficit, which already carries the failure reason.
func TestTaskFailedNotReportedAlongsideDeficit(t *testing.T) {
	t.Parallel()

	svc := service(testDigest)
	svc.ReplicasRunning = number(0)

	found := problems.Project(&problems.Snapshot{
		Services: []db.Service{svc},
		FailedTasks: []db.Task{{
			TaskID:       "t1",
			ServiceID:    text(testServiceID),
			CurrentState: "failed",
			FinishedAt:   rfc3339(testNow.Add(-time.Minute)),
		}},
	}, testOptions())

	if has(found, problems.KindTaskFailed) {
		t.Errorf("deficit already accounts for the failures: %v", kinds(found))
	}
}

// --- containers -------------------------------------------------------------------------------

func TestContainerRestartingWindow(t *testing.T) {
	t.Parallel()

	inside := db.Container{
		ContainerID:           "c1",
		Name:                  "web",
		NodeID:                text("node1"),
		Status:                "running",
		RestartCount:          7,
		RestartCountChangedAt: rfc3339(testNow.Add(-5 * time.Minute)),
	}

	prob := find(
		t,
		problems.Project(&problems.Snapshot{Containers: []db.Container{inside}}, testOptions()),
		problems.KindContainerRestarting,
	)
	if prob.Detail != "restarted recently · 7 restarts total" {
		t.Errorf("detail = %q", prob.Detail)
	}

	if prob.NodeID != "node1" {
		t.Errorf("nodeId = %q", prob.NodeID)
	}

	outside := inside
	outside.RestartCountChangedAt = rfc3339(testNow.Add(-time.Hour))

	if has(problems.Project(&problems.Snapshot{Containers: []db.Container{outside}}, testOptions()),
		problems.KindContainerRestarting) {
		t.Error("a restart older than the window must not be a current problem")
	}

	// A running total with no observed increase says nothing about when.
	never := inside
	never.RestartCountChangedAt = sql.NullString{}

	if has(problems.Project(&problems.Snapshot{Containers: []db.Container{never}}, testOptions()),
		problems.KindContainerRestarting) {
		t.Error("a restart count alone must not report a container as restarting")
	}
}

// The engine reporting the status is evidence on its own, whatever the counter says.
func TestContainerStatusRestartingIsEnough(t *testing.T) {
	t.Parallel()

	cont := db.Container{ContainerID: "c1", Name: "web", Status: "restarting"}

	prob := find(
		t,
		problems.Project(&problems.Snapshot{Containers: []db.Container{cont}}, testOptions()),
		problems.KindContainerRestarting,
	)
	if prob.Detail != "container restarting" {
		t.Errorf("detail = %q", prob.Detail)
	}
}

// A container failing its health check and being restarted for it is one incident.
func TestUnhealthyAbsorbsRestarting(t *testing.T) {
	t.Parallel()

	cont := db.Container{
		ContainerID:           "c1",
		Name:                  "web",
		Status:                "running",
		HealthStatus:          text("unhealthy"),
		RestartCountChangedAt: rfc3339(testNow.Add(-time.Minute)),
	}

	found := problems.Project(&problems.Snapshot{Containers: []db.Container{cont}}, testOptions())

	if has(found, problems.KindContainerRestarting) {
		t.Errorf("one container must produce one row: %v", kinds(found))
	}

	prob := find(t, found, problems.KindContainerUnhealthy)
	if prob.Detail != "container unhealthy · restarting" {
		t.Errorf("detail = %q", prob.Detail)
	}

	if prob.Severity != problems.SeverityDanger {
		t.Errorf("severity = %q, want danger", prob.Severity)
	}
}

// A container row is only ever written by its own node's agent, so once that agent is gone the row
// is a frozen last-known state rather than a current fact.
func TestOfflineAgentContainersAreNotReported(t *testing.T) {
	t.Parallel()

	snap := &problems.Snapshot{
		Agents: []db.Agent{{AgentID: testAgentID, Hostname: "worker-1", Status: "offline"}},
		Containers: []db.Container{{
			ContainerID:  "c1",
			AgentID:      text(testAgentID),
			Name:         "web",
			Status:       "running",
			HealthStatus: text("unhealthy"),
		}},
	}

	found := problems.Project(snap, testOptions())

	if has(found, problems.KindContainerUnhealthy) {
		t.Errorf(
			"a stale health reading from an offline agent must not be a danger row: %v",
			kinds(found),
		)
	}

	// The offline agent is itself reported — that is the honest answer.
	if !has(found, problems.KindAgentOffline) {
		t.Error("the offline agent must still be reported")
	}
}

// Docker keeps a container's last health verdict after it stops, and inventory carries stopped
// containers, so an unguarded read would report a container that died unhealthy as a danger row on
// every poll — from a health check that has not run since.
func TestStoppedContainersAreNotReported(t *testing.T) {
	t.Parallel()

	for _, status := range []string{"exited", "dead", "created", "removing", "paused"} {
		snap := &problems.Snapshot{Containers: []db.Container{{
			ContainerID:           "c1",
			Name:                  "web",
			Status:                status,
			HealthStatus:          text("unhealthy"),
			RestartCount:          7,
			RestartCountChangedAt: rfc3339(testNow.Add(-time.Minute)),
		}}}

		found := problems.Project(snap, testOptions())

		if len(found) != 0 {
			t.Errorf("a %q container must report nothing, got: %v", status, kinds(found))
		}
	}
}

// Health states other than unhealthy are not problems — starting is not failing.
func TestOtherHealthStatesAreNotProblems(t *testing.T) {
	t.Parallel()

	for _, health := range []string{"healthy", "starting", "none"} {
		cont := db.Container{
			ContainerID:  "c1",
			Name:         "web",
			Status:       "running",
			HealthStatus: text(health),
		}

		found := problems.Project(
			&problems.Snapshot{Containers: []db.Container{cont}},
			testOptions(),
		)
		if len(found) != 0 {
			t.Errorf("health %q produced %v", health, kinds(found))
		}
	}
}

// --- agents -----------------------------------------------------------------------------------

func TestAgentOffline(t *testing.T) {
	t.Parallel()

	offlineAt := testNow.Add(-20 * time.Minute)
	snap := &problems.Snapshot{Agents: []db.Agent{{
		AgentID:      testAgentID,
		Hostname:     "worker-1",
		DisplayName:  "Kitchen NUC",
		Status:       "offline",
		NodeID:       text("node1"),
		OfflineSince: sql.NullTime{Time: offlineAt, Valid: true},
		LastSeenAt:   sql.NullTime{Time: testNow.Add(-time.Hour), Valid: true},
	}}}

	prob := find(t, problems.Project(snap, testOptions()), problems.KindAgentOffline)
	if prob.Title != "Kitchen NUC" {
		t.Errorf("title = %q, want the operator-facing name", prob.Title)
	}

	if prob.NodeID != "node1" {
		t.Errorf("nodeId = %q", prob.NodeID)
	}

	// OfflineSince is stamped at the disconnect; LastSeenAt can be a whole heartbeat earlier.
	if prob.Since != offlineAt.Format(time.RFC3339) {
		t.Errorf("since = %q, want the disconnect instant", prob.Since)
	}
}

func TestOnlineAgentIsNotAProblem(t *testing.T) {
	t.Parallel()

	snap := &problems.Snapshot{
		Agents: []db.Agent{{AgentID: testAgentID, Hostname: "worker-1", Status: "online"}},
	}
	if len(problems.Project(snap, testOptions())) != 0 {
		t.Error("an online agent is not a problem")
	}
}

// --- prune ------------------------------------------------------------------------------------

func TestPruneFailures(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status   string
		summary  string
		severity problems.Severity
		detail   string
	}{
		{
			"failed",
			`{"scanned":3,"failed":2}`,
			problems.SeverityDanger,
			"prune failed · 2 targets failed",
		},
		{
			"partial",
			`{"scanned":3,"failed":1}`,
			problems.SeverityWarn,
			"prune partial · 1 target failed",
		},
		{"failed", "", problems.SeverityDanger, "prune failed"},
	}

	for _, tc := range cases {
		snap := &problems.Snapshot{JobRuns: []db.OpsHistory{{
			RunID:       "r1",
			JobName:     "prune",
			JobType:     "prune",
			Status:      tc.status,
			StartedAt:   testNow.Add(-time.Hour),
			SummaryJSON: text(tc.summary),
		}}}

		prob := find(t, problems.Project(snap, testOptions()), problems.KindPruneFailed)
		if prob.Detail != tc.detail {
			t.Errorf("%s detail = %q, want %q", tc.status, prob.Detail, tc.detail)
		}

		if prob.Severity != tc.severity {
			t.Errorf("%s severity = %q, want %q", tc.status, prob.Severity, tc.severity)
		}
	}
}

func TestNonPruneJobFailureIsNotAPruneProblem(t *testing.T) {
	t.Parallel()

	snap := &problems.Snapshot{JobRuns: []db.OpsHistory{{
		RunID:     "r1",
		JobName:   "digest_refresh",
		JobType:   "digest_refresh",
		Status:    "failed",
		StartedAt: testNow,
	}}}

	if len(problems.Project(snap, testOptions())) != 0 {
		t.Error("only prune runs feed the prune-failure row")
	}
}

// --- disk -------------------------------------------------------------------------------------

func reading(available bool, total, used int64) *db.AgentTelemetry {
	sample := &db.AgentTelemetry{
		AgentID:       testAgentID,
		DiskAvailable: available,
		DockerRootDir: "/var/lib/docker",
		CollectedAt:   testNow.Format(time.RFC3339),
	}

	if available {
		sample.DiskTotalBytes = number(total)
		sample.DiskUsedBytes = number(used)
	}

	return sample
}

func diskSnapshot(reading *db.AgentTelemetry) *problems.Snapshot {
	return &problems.Snapshot{
		Agents:    []db.Agent{{AgentID: testAgentID, Hostname: "worker-1", Status: "online"}},
		Nodes:     []db.Node{{NodeID: "node1", AgentID: text(testAgentID), Hostname: "worker-1"}},
		Telemetry: []db.AgentTelemetry{*reading},
	}
}

func TestDiskPressureThresholds(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		used     int64
		reported bool
		severity problems.Severity
	}{
		{"below warn", 80, false, ""},
		{"at warn", 85, true, problems.SeverityWarn},
		{"between", 90, true, problems.SeverityWarn},
		{"at critical", 95, true, problems.SeverityDanger},
	}

	for _, tc := range cases {
		found := problems.Project(diskSnapshot(reading(true, 100, tc.used)), testOptions())

		if !tc.reported {
			if has(found, problems.KindNodeDiskPressure) {
				t.Errorf("%s: must not be reported", tc.name)
			}

			continue
		}

		prob := find(t, found, problems.KindNodeDiskPressure)
		if prob.Severity != tc.severity {
			t.Errorf("%s: severity = %q, want %q", tc.name, prob.Severity, tc.severity)
		}

		if prob.TargetType != "node" || prob.TargetID != "node1" {
			t.Errorf("%s: target = %s/%s, want node/node1", tc.name, prob.TargetType, prob.TargetID)
		}

		if prob.NodeID != "node1" {
			t.Errorf("%s: nodeId = %q", tc.name, prob.NodeID)
		}
	}
}

// A reading the agent could not take is not a full disk.
func TestDiskUnavailableIsNotPressure(t *testing.T) {
	t.Parallel()

	if has(
		problems.Project(diskSnapshot(reading(false, 0, 0)), testOptions()),
		problems.KindNodeDiskPressure,
	) {
		t.Error("an unavailable reading must not be read as a full disk")
	}

	if has(
		problems.Project(diskSnapshot(reading(true, 0, 0)), testOptions()),
		problems.KindNodeDiskPressure,
	) {
		t.Error("a zero total is a division, not a full disk")
	}
}

// A telemetry row is only ever written by its own agent, so once that agent's session is gone the
// reading freezes at whatever it last said — the same rule the container rows carry. The offline
// agent is reported instead, which is the honest answer about a host nobody can currently see.
func TestOfflineAgentDiskReadingIsNotReported(t *testing.T) {
	t.Parallel()

	snap := diskSnapshot(reading(true, 100, 99))
	snap.Agents[0].Status = "offline"

	found := problems.Project(snap, testOptions())

	if has(found, problems.KindNodeDiskPressure) {
		t.Errorf("a frozen reading must not be reported as current pressure: %v", kinds(found))
	}

	if !has(found, problems.KindAgentOffline) {
		t.Error("the offline agent must still be reported")
	}
}

// An unconfigured ladder must not manufacture a cluster-wide alarm.
func TestDiskThresholdsUnconfigured(t *testing.T) {
	t.Parallel()

	opts := testOptions()
	opts.DiskWarnPercent = 0
	opts.DiskCriticalPercent = 0

	if has(
		problems.Project(diskSnapshot(reading(true, 100, 99)), opts),
		problems.KindNodeDiskPressure,
	) {
		t.Error("zero thresholds are not thresholds")
	}
}

// A host running no Swarm has no node record to point at.
func TestDiskPressureWithoutNodeRecord(t *testing.T) {
	t.Parallel()

	snap := &problems.Snapshot{
		Agents:    []db.Agent{{AgentID: testAgentID, Hostname: "standalone", Status: "online"}},
		Telemetry: []db.AgentTelemetry{*reading(true, 100, 99)},
	}

	prob := find(t, problems.Project(snap, testOptions()), problems.KindNodeDiskPressure)
	if prob.TargetType != "agent" || prob.TargetID != testAgentID {
		t.Errorf("target = %s/%s, want agent/%s", prob.TargetType, prob.TargetID, testAgentID)
	}

	if prob.NodeID != "" {
		t.Errorf("nodeId = %q, want empty", prob.NodeID)
	}

	if prob.Detail != "disk 99% used on /var/lib/docker" {
		t.Errorf("detail = %q", prob.Detail)
	}

	// Nothing records when the disk crossed the threshold, and the sample time would move forward
	// on every upsert — so the row is deliberately undated.
	if prob.Since != "" {
		t.Errorf("since = %q, want empty", prob.Since)
	}
}

// --- ordering ---------------------------------------------------------------------------------

// Danger rows come first, and the order within a band is the projection's, not the query's.
func TestOrderingIsDeterministic(t *testing.T) {
	t.Parallel()

	svc := service(testDigest)
	svc.ReplicasRunning = number(0)

	// Two agents, because the disk reading has to come from one that is still reporting: an
	// offline agent's telemetry is frozen and deliberately not projected.
	full := *reading(true, 100, 99)
	full.AgentID = "agent2"

	snap := &problems.Snapshot{
		Services: []db.Service{svc},
		Agents: []db.Agent{
			{AgentID: testAgentID, Hostname: "worker-1", Status: "offline"},
			{AgentID: "agent2", Hostname: "worker-2", Status: "online"},
		},
		Nodes: []db.Node{
			{NodeID: "node1", AgentID: text(testAgentID), Hostname: "worker-1"},
			{NodeID: "node2", AgentID: text("agent2"), Hostname: "worker-2"},
		},
		Telemetry: []db.AgentTelemetry{full},
		Containers: []db.Container{{
			ContainerID: "c1", Name: "web", Status: "running", HealthStatus: text("unhealthy"),
		}},
	}

	got := kinds(problems.Project(snap, testOptions()))
	want := []problems.Kind{
		problems.KindReplicaDeficit,
		problems.KindContainerUnhealthy,
		problems.KindNodeDiskPressure,
		problems.KindAgentOffline,
	}

	if len(got) != len(want) {
		t.Fatalf("kinds = %v, want %v", got, want)
	}

	for idx := range want {
		if got[idx] != want[idx] {
			t.Fatalf("kinds = %v, want %v", got, want)
		}
	}
}

func TestEmptySnapshot(t *testing.T) {
	t.Parallel()

	found := problems.Project(&problems.Snapshot{}, testOptions())
	if len(found) != 0 {
		t.Errorf("empty snapshot produced %v", kinds(found))
	}
}
