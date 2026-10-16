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
	"github.com/leinardi/runhold/internal/problems"
)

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

// A global service's desired count is the daemon's, one task per eligible node, so a node missing
// its task is a deficit like any replicated service's; one at strength is not.
func TestGlobalServiceDeficit(t *testing.T) {
	t.Parallel()

	short := service(testDigest)
	short.Mode = "global"
	short.ReplicasDesired = number(3)
	short.ReplicasRunning = number(2)

	prob := find(
		t,
		problems.Project(&problems.Snapshot{Services: []db.Service{short}}, testOptions()),
		problems.KindReplicaDeficit,
	)
	if prob.Detail != "2/3 replicas running" {
		t.Errorf("detail = %q", prob.Detail)
	}

	full := short
	full.ReplicasRunning = number(3)

	if has(
		problems.Project(&problems.Snapshot{Services: []db.Service{full}}, testOptions()),
		problems.KindReplicaDeficit,
	) {
		t.Error("a global service running on every eligible node is not a deficit")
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
