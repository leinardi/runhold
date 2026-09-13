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

package problems

import (
	"fmt"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/rollout"
)

// taskFailureWindow bounds how long a service's failed tasks keep it on the dashboard.
//
// It is a constant rather than a setting because it is not a policy an operator would tune: it
// answers "is this service failing tasks right now", and the alternative — no window at all — would
// pin a service that recovered last week to the dashboard until task retention expired, since
// tasks.current_state is never rewritten once terminal. A service that is *still* short of its
// replicas is reported as a replica deficit instead, which has no window and no such problem.
const taskFailureWindow = 30 * time.Minute

// serviceProblems reports what is wrong with the Swarm services themselves: a replica shortfall, a
// rollback still in progress, or tasks failing under a service that is otherwise at strength.
//
// The three are mutually exclusive per service, deliberately. A service mid-rollback is short of
// replicas because it is rolling back, and reporting both would put the same incident on the
// dashboard twice under two names — the rollback is the one that says what is happening.
func serviceProblems(snap *Snapshot, opts *Options) []Problem {
	failuresByService := groupFailedTasks(snap.FailedTasks)
	found := make([]Problem, 0, len(snap.Services))

	for idx := range snap.Services {
		svc := &snap.Services[idx]

		running, desired, deficit := replicaCounts(svc)

		phase, rollingBack := rollout.Phase(svc)
		if rollingBack && rollout.IsActive(svc.UpdateState.String) {
			found = append(found, rollbackProblem(svc, phase, running, desired, deficit))

			continue
		}

		if deficit {
			found = append(
				found,
				deficitProblem(svc, running, desired, failuresByService[svc.ServiceID]),
			)

			continue
		}

		recent := recentFailures(failuresByService[svc.ServiceID], opts.Now)
		if len(recent) > 0 {
			found = append(found, taskFailedProblem(svc, recent))
		}
	}

	return found
}

// replicaCounts reports the service's replica position. Run-to-completion job modes are excluded
// from the deficit rule: a finished job has fewer running tasks than its declared count by design,
// and calling that a deficit would report every completed job as broken (ui/dashboard.md).
func replicaCounts(svc *db.Service) (running, desired int64, deficit bool) {
	running = svc.ReplicasRunning.Int64
	desired = svc.ReplicasDesired.Int64

	if svc.Mode == "replicated-job" || svc.Mode == "global-job" {
		return running, desired, false
	}

	return running, desired, desired > 0 && running < desired
}

func replicaText(running, desired int64) string {
	return fmt.Sprintf("%d/%d replicas running", running, desired)
}

func rollbackProblem(svc *db.Service, phase string, running, desired int64, deficit bool) Problem {
	detail := "rollback " + phase
	if deficit {
		detail += " · " + replicaText(running, desired)
	}

	return Problem{
		ID:         problemID(KindRollbackActive, string(audit.TargetService), svc.ServiceID),
		Kind:       KindRollbackActive,
		Severity:   SeverityDanger,
		Title:      svc.Name,
		Detail:     detail,
		TargetType: string(audit.TargetService),
		TargetID:   svc.ServiceID,
		Since:      nullStringTime(svc.UpdateStartedAt),
	}
}

func deficitProblem(svc *db.Service, running, desired int64, failures []db.Task) Problem {
	detail := replicaText(running, desired)

	reason := firstFailureReason(failures)
	if reason != "" {
		detail += " · " + reason
	}

	return Problem{
		ID:         problemID(KindReplicaDeficit, string(audit.TargetService), svc.ServiceID),
		Kind:       KindReplicaDeficit,
		Severity:   SeverityDanger,
		Title:      svc.Name,
		Detail:     detail,
		TargetType: string(audit.TargetService),
		TargetID:   svc.ServiceID,
	}
}

// taskFailedProblem reports a service that is at its declared strength and still failing tasks —
// Swarm is replacing them as fast as they die, which is a real problem that no replica count shows.
func taskFailedProblem(svc *db.Service, recent []db.Task) Problem {
	detail := fmt.Sprintf("%d failed task", len(recent))
	if len(recent) != 1 {
		detail += "s"
	}

	reason := firstFailureReason(recent)
	if reason != "" {
		detail += " · " + reason
	}

	newest, nodeID := newestFailure(recent)

	return Problem{
		ID:         problemID(KindTaskFailed, string(audit.TargetService), svc.ServiceID),
		Kind:       KindTaskFailed,
		Severity:   SeverityWarn,
		Title:      svc.Name,
		Detail:     detail,
		TargetType: string(audit.TargetService),
		TargetID:   svc.ServiceID,
		NodeID:     nodeID,
		Since:      newest,
	}
}

func groupFailedTasks(tasks []db.Task) map[string][]db.Task {
	byService := make(map[string][]db.Task)

	for idx := range tasks {
		task := tasks[idx]
		if !task.ServiceID.Valid || task.ServiceID.String == "" {
			continue
		}

		byService[task.ServiceID.String] = append(byService[task.ServiceID.String], task)
	}

	return byService
}

// recentFailures keeps the failures that finished inside taskFailureWindow. A task with no finish
// time recorded is not counted: without one there is no evidence it failed recently, and treating
// an unknown time as recent is how a long-dead task becomes a permanent dashboard row.
func recentFailures(tasks []db.Task, now time.Time) []db.Task {
	cutoff := now.Add(-taskFailureWindow)
	recent := make([]db.Task, 0, len(tasks))

	for idx := range tasks {
		finished, ok := parseTime(tasks[idx].FinishedAt)
		if !ok || finished.Before(cutoff) {
			continue
		}

		recent = append(recent, tasks[idx])
	}

	return recent
}

func firstFailureReason(tasks []db.Task) string {
	for idx := range tasks {
		if tasks[idx].Error.Valid && tasks[idx].Error.String != "" {
			return tasks[idx].Error.String
		}
	}

	return ""
}

// newestFailure returns the most recent failure time in the set and the node that failure was on,
// so the row dates itself by the latest evidence rather than by whichever row the query returned
// first.
func newestFailure(tasks []db.Task) (since, nodeID string) {
	var newest time.Time

	for idx := range tasks {
		finished, ok := parseTime(tasks[idx].FinishedAt)
		if !ok || !finished.After(newest) {
			continue
		}

		newest = finished
		since = finished.UTC().Format(time.RFC3339)
		nodeID = tasks[idx].NodeID.String
	}

	return since, nodeID
}
