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

// TestTaskInfoFromSwarm_ExitCodeOnlyOnceTheTaskEnded: Swarm reports a zero ExitCode alongside the
// container of a task that is still running, which would read as "exit 0" on a live instance. Only
// a task in a terminal state has an exit code.
func TestTaskInfoFromSwarm_ExitCodeOnlyOnceTheTaskEnded(t *testing.T) {
	t.Parallel()

	cases := []struct {
		state    swarm.TaskState
		exitCode int
		wantCode *int64
	}{
		{state: swarm.TaskStateRunning, exitCode: 0, wantCode: nil},
		{state: swarm.TaskStateStarting, exitCode: 0, wantCode: nil},
		{state: swarm.TaskStatePreparing, exitCode: 0, wantCode: nil},
		{state: swarm.TaskStateComplete, exitCode: 0, wantCode: new(int64(0))},
		{state: swarm.TaskStateFailed, exitCode: 3, wantCode: new(int64(3))},
		{state: swarm.TaskStateShutdown, exitCode: 137, wantCode: new(int64(137))},
		{state: swarm.TaskStateRejected, exitCode: 0, wantCode: new(int64(0))},
	}

	for _, tc := range cases {
		t.Run(string(tc.state), func(t *testing.T) {
			t.Parallel()

			task := swarm.Task{
				ID: "task-1",
				Status: swarm.TaskStatus{
					State:     tc.state,
					Timestamp: time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC),
					ContainerStatus: &swarm.ContainerStatus{
						ContainerID: "ctr-1",
						ExitCode:    tc.exitCode,
					},
				},
			}

			info := taskInfoFromSwarm(&task, "2026-10-23T12:00:00Z")

			if info.ContainerID != "ctr-1" {
				t.Errorf("ContainerID = %q, want ctr-1 in every state", info.ContainerID)
			}

			switch {
			case tc.wantCode == nil && info.ExitCode != nil:
				t.Errorf("ExitCode = %d, want none for a %s task", *info.ExitCode, tc.state)
			case tc.wantCode != nil && info.ExitCode == nil:
				t.Errorf("ExitCode = nil, want %d", *tc.wantCode)
			case tc.wantCode != nil && *info.ExitCode != *tc.wantCode:
				t.Errorf("ExitCode = %d, want %d", *info.ExitCode, *tc.wantCode)
			}

			if wantFinished := tc.wantCode != nil; (info.FinishedAt != "") != wantFinished {
				t.Errorf("FinishedAt = %q, want set: %v", info.FinishedAt, wantFinished)
			}
		})
	}
}

// TestTaskInfoFromSwarm_StartOnlyWhileRunningAsAsked: Status.Timestamp is when the task entered
// its current state, so it is a start time only on a snapshot taken while the task ran as Swarm
// wanted. A running task Swarm has told to shut down carries the time of that order instead.
func TestTaskInfoFromSwarm_StartOnlyWhileRunningAsAsked(t *testing.T) {
	t.Parallel()

	stamp := time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		name      string
		state     swarm.TaskState
		desired   swarm.TaskState
		slot      int // a replicated task has a slot; a global one is placed by node instead
		wantStart bool
	}{
		{
			name:      "service task running as desired",
			state:     swarm.TaskStateRunning,
			desired:   swarm.TaskStateRunning,
			slot:      1,
			wantStart: true,
		},
		{
			name:      "replicated-job task running to completion",
			state:     swarm.TaskStateRunning,
			desired:   swarm.TaskStateComplete,
			slot:      1,
			wantStart: true,
		},
		{
			name:      "global-job task running to completion",
			state:     swarm.TaskStateRunning,
			desired:   swarm.TaskStateComplete,
			wantStart: true,
		},
		{
			name:      "running task told to shut down",
			state:     swarm.TaskStateRunning,
			desired:   swarm.TaskStateShutdown,
			wantStart: false,
		},
		{
			name:      "running task with desired remove",
			state:     swarm.TaskStateRunning,
			desired:   swarm.TaskStateRemove,
			wantStart: false,
		},
		{
			name:      "task still preparing",
			state:     swarm.TaskStatePreparing,
			desired:   swarm.TaskStateRunning,
			wantStart: false,
		},
		{
			name:      "rejected task",
			state:     swarm.TaskStateRejected,
			desired:   swarm.TaskStateShutdown,
			wantStart: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			task := swarm.Task{
				ID:           "task-1",
				Slot:         tc.slot,
				NodeID:       "node-1",
				DesiredState: tc.desired,
				Status:       swarm.TaskStatus{State: tc.state, Timestamp: stamp},
			}

			info := taskInfoFromSwarm(&task, "2026-10-23T12:00:00Z")

			if got := info.StartedAt != ""; got != tc.wantStart {
				t.Errorf("StartedAt = %q, want recorded: %v", info.StartedAt, tc.wantStart)
			}
		})
	}
}
