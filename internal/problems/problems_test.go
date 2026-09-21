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
		DiskStaleAfter:      30 * time.Minute,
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
