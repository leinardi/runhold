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

package collector

import (
	"testing"

	"github.com/leinardi/runhold/internal/dockerclient"
)

// TestContainerInfoToRecord_CarriesTheRunState holds the inspect's run-state record to the wire:
// the two times and the exit fields reach the controller as read, and an inspect that did not
// answer reaches it as nil rather than as a clean exit.
func TestContainerInfoToRecord_CarriesTheRunState(t *testing.T) {
	t.Parallel()

	info := dockerclient.ContainerInfo{
		ContainerID: "c-oom",
		Status:      "exited",
		StateKnown:  true,
		StartedAt:   "2026-01-02T03:04:05Z",
		FinishedAt:  "2026-01-02T04:00:00Z",
		ExitCode:    new(int64(137)),
		OOMKilled:   new(true),
		Error:       new("no space left on device"),
	}

	rec := containerInfoToRecord(&info, "node-a")

	if rec.StartedAt != info.StartedAt || rec.FinishedAt != info.FinishedAt {
		t.Errorf(
			"times = %q, %q; want %q, %q",
			rec.StartedAt,
			rec.FinishedAt,
			info.StartedAt,
			info.FinishedAt,
		)
	}

	if rec.ExitCode == nil || *rec.ExitCode != 137 {
		t.Errorf("exit code = %v, want 137", rec.ExitCode)
	}

	if rec.OOMKilled == nil || !*rec.OOMKilled {
		t.Errorf("oom killed = %v, want true", rec.OOMKilled)
	}

	if rec.Error == nil || *rec.Error != "no space left on device" {
		t.Errorf("error = %v, want the daemon's error", rec.Error)
	}

	unread := containerInfoToRecord(&dockerclient.ContainerInfo{ContainerID: "c-gone"}, "node-a")
	if unread.ExitCode != nil || unread.OOMKilled != nil || unread.Error != nil {
		t.Errorf(
			"unread run state = %v, %v, %v; want all nil",
			unread.ExitCode,
			unread.OOMKilled,
			unread.Error,
		)
	}
}
