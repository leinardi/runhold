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

package taskfailure_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/taskfailure"
)

func finishedAt(at time.Time) db.Task {
	return db.Task{
		CurrentState: "failed",
		FinishedAt:   sql.NullString{String: at.UTC().Format(time.RFC3339), Valid: true},
	}
}

// TestRecent_KeepsOnlyTheWindow: a failure inside the window counts, one before it does not, and one
// with no finish time never does — an unknown time is no evidence of a recent failure.
func TestRecent_KeepsOnlyTheWindow(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	tasks := []db.Task{
		finishedAt(now.Add(-time.Minute)),
		finishedAt(now.Add(-taskfailure.Window - time.Minute)),
		{CurrentState: "failed"},
	}

	recent := taskfailure.Recent(tasks, now)
	if len(recent) != 1 || recent[0].FinishedAt != tasks[0].FinishedAt {
		t.Errorf("recent = %+v, want only the failure inside the window", recent)
	}
}

func TestIsFailure(t *testing.T) {
	t.Parallel()

	for state, want := range map[string]bool{
		"failed": true, "rejected": true, "complete": false, "shutdown": false, "running": false,
	} {
		if got := taskfailure.IsFailure(&db.Task{CurrentState: state}); got != want {
			t.Errorf("IsFailure(%q) = %v, want %v", state, got, want)
		}
	}
}
