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

package containerstate_test

import (
	"database/sql"
	"testing"

	"github.com/leinardi/runhold/internal/containerstate"
	"github.com/leinardi/runhold/internal/db"
)

// unknownExit marks a row whose exit code no agent reported.
const unknownExit = -1

// TestClassify is the one case table for the container-state model. The web console's reading
// (web/src/lib/containerStatus.ts) mirrors it row for row, so a container reads the same on every
// surface.
func TestClassify(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		status      string
		exit        int64
		oom         bool
		engineError string
		taskState   string
		taskDesired string
		want        containerstate.Reading
	}{
		{name: "running", status: "running", exit: unknownExit, want: containerstate.Running},
		{name: "restarting", status: "restarting", exit: 1, want: containerstate.Restarting},
		{name: "paused", status: "paused", exit: unknownExit, want: containerstate.Paused},

		{
			name:        "137 no OOM, task failed",
			status:      "exited",
			exit:        137,
			taskState:   "failed",
			taskDesired: "shutdown",
			want:        containerstate.Failed,
		},
		{
			name:        "137 no OOM, task replaced",
			status:      "exited",
			exit:        137,
			taskState:   "shutdown",
			taskDesired: "shutdown",
			want:        containerstate.Replaced,
		},
		{name: "137 no OOM, no task", status: "exited", exit: 137, want: containerstate.Stopped},
		{
			name:        "143 no OOM, task rejected",
			status:      "exited",
			exit:        143,
			taskState:   "rejected",
			taskDesired: "shutdown",
			want:        containerstate.Failed,
		},
		{
			name:   "143 OOM, no task",
			status: "exited",
			exit:   143,
			oom:    true,
			want:   containerstate.Failed,
		},
		{
			name:        "2, task replaced",
			status:      "exited",
			exit:        2,
			taskState:   "shutdown",
			taskDesired: "shutdown",
			want:        containerstate.Replaced,
		},
		{
			name:        "1, task failed",
			status:      "exited",
			exit:        1,
			taskState:   "failed",
			taskDesired: "shutdown",
			want:        containerstate.Failed,
		},
		{
			name:        "0, task complete",
			status:      "exited",
			exit:        0,
			taskState:   "complete",
			taskDesired: "complete",
			want:        containerstate.Complete,
		},
		{name: "3, no task", status: "exited", exit: 3, want: containerstate.Failed},

		{name: "created, no error, 127", status: "created", exit: 127, want: containerstate.Failed},
		{
			name:        "created, error, unknown",
			status:      "created",
			exit:        unknownExit,
			engineError: "exec: not found",
			want:        containerstate.Failed,
		},
		{name: "created, no error, 0", status: "created", exit: 0, want: containerstate.Pending},
		{
			name:   "created, no error, unknown",
			status: "created",
			exit:   unknownExit,
			want:   containerstate.Pending,
		},
		{
			name:        "dead",
			status:      "dead",
			exit:        0,
			engineError: "driver failed",
			taskState:   "complete",
			want:        containerstate.Failed,
		},

		// The supporting rows: what the order above implies at its edges.
		{
			name:        "137 with an Engine error, no task",
			status:      "exited",
			exit:        137,
			engineError: "killed",
			want:        containerstate.Failed,
		},
		{
			name:   "exited, unknown code, no task",
			status: "exited",
			exit:   unknownExit,
			want:   containerstate.Failed,
		},
		{name: "0 OOM", status: "exited", exit: 0, oom: true, want: containerstate.Failed},
		{
			name:        "0, task failed",
			status:      "exited",
			exit:        0,
			taskState:   "failed",
			taskDesired: "shutdown",
			want:        containerstate.Failed,
		},
		{
			name:        "143, desired shutdown, still running",
			status:      "exited",
			exit:        143,
			taskState:   "running",
			taskDesired: "shutdown",
			want:        containerstate.Stopped,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cont := &db.Container{
				Status:    tc.status,
				ExitCode:  sql.NullInt64{Int64: tc.exit, Valid: tc.exit != unknownExit},
				OOMKilled: sql.NullInt64{Int64: boolInt(tc.oom), Valid: true},
				Error:     sql.NullString{String: tc.engineError, Valid: tc.engineError != ""},
			}

			if got := containerstate.Classify(cont, tc.taskState, tc.taskDesired); got != tc.want {
				t.Errorf("Classify = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestUnhealthy: Docker keeps a stopped container's last health verdict, so only a live container
// is unhealthy.
func TestUnhealthy(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status string
		health string
		want   bool
	}{
		{status: "running", health: "unhealthy", want: true},
		{status: "restarting", health: "unhealthy", want: true},
		{status: "exited", health: "unhealthy", want: false},
		{status: "running", health: "healthy", want: false},
		{status: "running", health: "", want: false},
	}

	for _, tc := range cases {
		cont := &db.Container{
			Status:       tc.status,
			HealthStatus: sql.NullString{String: tc.health, Valid: tc.health != ""},
		}

		if got := containerstate.Unhealthy(cont); got != tc.want {
			t.Errorf("%s/%s: Unhealthy = %v, want %v", tc.status, tc.health, got, tc.want)
		}
	}
}

func boolInt(value bool) int64 {
	if value {
		return 1
	}

	return 0
}
