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

// Package taskfailure decides whether a long-running Swarm service's failed tasks mean it is
// failing now. The problems feed and the workloads list both ask, and must answer alike: a service
// the dashboard lists as failing tasks must not read as merely pending on its own row.
//
// The window is for crash loops in services that are meant to stay up, and nothing else. A
// run-to-completion job's outcome is terminal: its newest attempt's failure is the answer for as
// long as Swarm retains the task, however old it is. Reading a job through this window would make a
// failed job read as fine half an hour later, so the two questions stay separate — do not fold the
// job rule into this package or this window into the job rule.
package taskfailure

import (
	"database/sql"
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/db"
)

// Window bounds how long a long-running service's failed tasks count as it failing now.
//
// It is a constant rather than a setting because it is not a policy an operator would tune: it
// answers "is this service failing tasks right now", and the alternative — no window at all — would
// pin a service that recovered last week to the dashboard until task retention expired, since
// tasks.current_state is never rewritten once terminal.
const Window = 30 * time.Minute

// Task states that mean an attempt failed.
const (
	stateFailed   = "failed"
	stateRejected = "rejected"
)

// IsFailure reports whether a task's attempt ended failed, or was rejected before it could start.
func IsFailure(task *db.Task) bool {
	return task.CurrentState == stateFailed || task.CurrentState == stateRejected
}

// FinishedRecently reports whether a task finished inside Window before now. A task with no finish
// time recorded does not: without one there is no evidence it failed recently, and treating an
// unknown time as recent is how a long-dead task becomes a permanent failure.
func FinishedRecently(task *db.Task, now time.Time) bool {
	finished, ok := parseTime(task.FinishedAt)
	if !ok {
		return false
	}

	return !finished.Before(now.Add(-Window))
}

// Recent keeps the tasks that finished inside Window before now.
func Recent(tasks []db.Task, now time.Time) []db.Task {
	recent := make([]db.Task, 0, len(tasks))

	for idx := range tasks {
		if FinishedRecently(&tasks[idx], now) {
			recent = append(recent, tasks[idx])
		}
	}

	return recent
}

func parseTime(value sql.NullString) (time.Time, bool) {
	if !value.Valid || strings.TrimSpace(value.String) == "" {
		return time.Time{}, false
	}

	parsed, err := time.Parse(time.RFC3339, value.String)
	if err != nil {
		return time.Time{}, false
	}

	return parsed, true
}
