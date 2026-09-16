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

// A degraded agent cannot reach Docker, so its collector has stopped and its container rows are just
// as frozen as an offline agent's (data-model.md: degraded agents count as not-fresh).
func TestDegradedAgentContainersAreNotReported(t *testing.T) {
	t.Parallel()

	snap := &problems.Snapshot{
		Agents: []db.Agent{{AgentID: testAgentID, Hostname: "worker-1", Status: "degraded"}},
		Containers: []db.Container{{
			ContainerID:  "c1",
			AgentID:      text(testAgentID),
			Name:         "web",
			Status:       "restarting",
			HealthStatus: text("unhealthy"),
		}},
	}

	found := problems.Project(snap, testOptions())

	if has(found, problems.KindContainerUnhealthy) || has(found, problems.KindContainerRestarting) {
		t.Errorf(
			"a frozen container row from a degraded agent must not be reported: %v",
			kinds(found),
		)
	}

	if !has(found, problems.KindAgentDegraded) {
		t.Error("the degraded agent must still be reported")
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
