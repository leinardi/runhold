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

package dockerclient

import (
	"testing"
	"time"

	"github.com/moby/moby/api/types/swarm"
)

// The Docker SDK calls themselves (ServiceList) are exercised against a real daemon in
// test/integration (DinD). These tests cover the pure shaping logic — no Docker dependency.

func TestServiceInfoFromSwarm_NoUpdateInProgress(t *testing.T) {
	t.Parallel()

	svc := &swarm.Service{
		ID:   "svc1",
		Spec: swarm.ServiceSpec{Annotations: swarm.Annotations{Name: "web"}},
	}

	info := serviceInfoFromSwarm(svc, nil, "2026-01-02T15:04:05Z")

	if info.UpdateState != "" {
		t.Errorf("UpdateState: got %q, want empty", info.UpdateState)
	}

	if info.UpdateMessage != "" {
		t.Errorf("UpdateMessage: got %q, want empty", info.UpdateMessage)
	}

	if info.UpdateStartedAt != "" {
		t.Errorf("UpdateStartedAt: got %q, want empty", info.UpdateStartedAt)
	}

	if info.UpdateCompletedAt != "" {
		t.Errorf("UpdateCompletedAt: got %q, want empty", info.UpdateCompletedAt)
	}

	if info.PreviousImageRef != "" {
		t.Errorf("PreviousImageRef: got %q, want empty", info.PreviousImageRef)
	}
}

// TestServiceInfoFromSwarm_CreatedAt checks the creation time comes from Swarm's own Meta.CreatedAt,
// normalized to RFC 3339 UTC, and is never the collection time.
func TestServiceInfoFromSwarm_CreatedAt(t *testing.T) {
	t.Parallel()

	created := time.Date(2026, 4, 2, 11, 30, 0, 0, time.FixedZone("CEST", 2*60*60))
	svc := &swarm.Service{
		ID:   "svc1",
		Meta: swarm.Meta{CreatedAt: created},
		Spec: swarm.ServiceSpec{Annotations: swarm.Annotations{Name: "web"}},
	}

	info := serviceInfoFromSwarm(svc, nil, "2026-05-01T00:00:00Z")

	if info.CreatedAt != "2026-04-02T09:30:00Z" {
		t.Errorf("CreatedAt: got %q, want %q", info.CreatedAt, "2026-04-02T09:30:00Z")
	}
}

// TestServiceInfoFromSwarm_ZeroCreatedAtIsUnknown checks a zero Meta.CreatedAt reports "" rather
// than year 1 or the collection time.
func TestServiceInfoFromSwarm_ZeroCreatedAtIsUnknown(t *testing.T) {
	t.Parallel()

	svc := &swarm.Service{
		ID:   "svc1",
		Spec: swarm.ServiceSpec{Annotations: swarm.Annotations{Name: "web"}},
	}

	info := serviceInfoFromSwarm(svc, nil, "2026-05-01T00:00:00Z")

	if info.CreatedAt != "" {
		t.Errorf("CreatedAt: got %q, want empty", info.CreatedAt)
	}
}

func TestServiceInfoFromSwarm_RollbackInProgress(t *testing.T) {
	t.Parallel()

	startedAt := time.Date(2026, 1, 2, 15, 4, 5, 0, time.UTC)
	svc := &swarm.Service{
		ID:   "svc1",
		Spec: swarm.ServiceSpec{Annotations: swarm.Annotations{Name: "web"}},
		PreviousSpec: &swarm.ServiceSpec{
			TaskTemplate: swarm.TaskSpec{
				ContainerSpec: &swarm.ContainerSpec{Image: "nginx:1.26"},
			},
		},
		UpdateStatus: &swarm.UpdateStatus{
			State:     swarm.UpdateStateRollbackStarted,
			Message:   "update failed: task rejected",
			StartedAt: &startedAt,
		},
	}

	info := serviceInfoFromSwarm(svc, nil, "2026-01-02T15:05:00Z")

	if info.UpdateState != string(swarm.UpdateStateRollbackStarted) {
		t.Errorf("UpdateState: got %q, want %q", info.UpdateState, swarm.UpdateStateRollbackStarted)
	}

	if info.UpdateMessage != "update failed: task rejected" {
		t.Errorf("UpdateMessage: got %q", info.UpdateMessage)
	}

	if info.UpdateStartedAt != "2026-01-02T15:04:05Z" {
		t.Errorf("UpdateStartedAt: got %q", info.UpdateStartedAt)
	}

	if info.UpdateCompletedAt != "" {
		t.Errorf(
			"UpdateCompletedAt: got %q, want empty (rollback still in progress)",
			info.UpdateCompletedAt,
		)
	}

	if info.PreviousImageRef != "nginx:1.26" {
		t.Errorf("PreviousImageRef: got %q, want %q", info.PreviousImageRef, "nginx:1.26")
	}
}

// TestServiceInfoFromSwarm_DesiredCount: a replicated service's desired count is its spec's, and a
// global one's — which declares none — is the daemon's DesiredTasks. Without a ServiceStatus there
// is nothing to read, and a global service keeps no count rather than an invented one.
func TestServiceInfoFromSwarm_DesiredCount(t *testing.T) {
	t.Parallel()

	replicas := uint64(2)

	cases := []struct {
		name   string
		mode   swarm.ServiceMode
		status *swarm.ServiceStatus
		want   int64
	}{
		{
			"replicated reads its spec",
			swarm.ServiceMode{Replicated: &swarm.ReplicatedService{Replicas: &replicas}},
			&swarm.ServiceStatus{RunningTasks: 2, DesiredTasks: 2},
			2,
		},
		{
			"global reads the daemon",
			swarm.ServiceMode{Global: &swarm.GlobalService{}},
			&swarm.ServiceStatus{RunningTasks: 1, DesiredTasks: 3},
			3,
		},
		{
			"global job reads the daemon",
			swarm.ServiceMode{GlobalJob: &swarm.GlobalJob{}},
			&swarm.ServiceStatus{DesiredTasks: 0, CompletedTasks: 3},
			0,
		},
		{"global without a status", swarm.ServiceMode{Global: &swarm.GlobalService{}}, nil, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			info := serviceInfoFromSwarm(&swarm.Service{
				Spec:          swarm.ServiceSpec{Mode: tc.mode},
				ServiceStatus: tc.status,
			}, nil, "")
			if info.ReplicasDesired != tc.want {
				t.Errorf("ReplicasDesired = %d, want %d", info.ReplicasDesired, tc.want)
			}
		})
	}
}

// The mode is stored and served verbatim, so it has to be the API's spelling: every reader compares
// against "replicated-job", and any other form reads as a long-running service.
func TestResolveServiceMode_JobModesUseTheAPISpelling(t *testing.T) {
	t.Parallel()

	completions := uint64(3)

	cases := []struct {
		name        string
		mode        swarm.ServiceMode
		wantMode    string
		wantDesired int64
	}{
		{
			"replicated job",
			swarm.ServiceMode{ReplicatedJob: &swarm.ReplicatedJob{TotalCompletions: &completions}},
			"replicated-job",
			3,
		},
		{"global job", swarm.ServiceMode{GlobalJob: &swarm.GlobalJob{}}, "global-job", 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mode, desired := resolveServiceMode(
				&swarm.Service{Spec: swarm.ServiceSpec{Mode: tc.mode}},
			)
			if mode != tc.wantMode || desired != tc.wantDesired {
				t.Fatalf(
					"resolveServiceMode = (%q, %d), want (%q, %d)",
					mode,
					desired,
					tc.wantMode,
					tc.wantDesired,
				)
			}
		})
	}
}
