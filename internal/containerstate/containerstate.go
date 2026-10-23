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

// Package containerstate is the one reading of a container's state that the workloads list, the
// containers list and the problems feed share. Docker reports a container's raw state, and the same
// raw "exited" means a clean finish, a deliberate stop, a task Swarm replaced or a crash; reading it
// in each surface separately is how a card and its detail page came to disagree.
package containerstate

import "github.com/leinardi/runhold/internal/db"

// Reading is what a container's state means.
type Reading string

// The readings, in the vocabulary the UI's status badge renders.
const (
	Running    Reading = "running"
	Restarting Reading = "restarting"
	Paused     Reading = "paused"
	Pending    Reading = "pending"
	Complete   Reading = "complete"
	Stopped    Reading = "stopped"
	Replaced   Reading = "replaced"
	Failed     Reading = "failed"
)

// Docker's container states and health verdict, as the engine reports them.
const (
	statusRunning    = "running"
	statusRestarting = "restarting"
	statusPaused     = "paused"
	statusCreated    = "created"
	statusDead       = "dead"
)

// The health verdicts Docker reports for a container with a health check.
const (
	HealthHealthy   = "healthy"
	HealthStarting  = "starting"
	HealthUnhealthy = "unhealthy"
)

// Swarm task states read here.
const (
	taskFailed   = "failed"
	taskRejected = "rejected"
	taskShutdown = "shutdown"
)

// The exit codes of a process ended by SIGKILL and SIGTERM, which is how docker stop ends one.
const (
	exitSIGKILL = 137
	exitSIGTERM = 143
)

// Classify reads a container's state, together with its Swarm task's current and desired state
// when it has one (empty otherwise).
//
// The order is fixed, and a failure outranks every neutral reading: an OOM kill or a failed task is
// failed whatever the exit code says, because Swarm's own replacement of a failed task also ends in
// shutdown and a SIGKILL. Only then is a clean exit complete, a task Swarm shut down to replace it
// replaced, and a SIGKILL or SIGTERM with nothing else to explain it a deliberate stop. Any other
// code, or none, is failed: unknown is not success.
func Classify(cont *db.Container, taskState, taskDesired string) Reading {
	switch cont.Status {
	case statusRunning:
		return Running
	case statusRestarting:
		return Restarting
	case statusPaused:
		return Paused
	case statusCreated:
		if !StartFailed(cont) {
			return Pending
		}
	}

	return classifyEnded(cont, taskState, taskDesired)
}

func classifyEnded(cont *db.Container, taskState, taskDesired string) Reading {
	switch {
	case cont.Status == statusDead, StartFailed(cont):
		return Failed
	case cont.OOMKilled.Valid && cont.OOMKilled.Int64 != 0:
		return Failed
	case taskState == taskFailed, taskState == taskRejected:
		return Failed
	case cont.ExitCode.Valid && cont.ExitCode.Int64 == 0:
		return Complete
	case taskDesired == taskShutdown && taskState == taskShutdown:
		return Replaced
	case deliberateStop(cont):
		return Stopped
	default:
		return Failed
	}
}

// deliberateStop reports whether the container ended the way docker stop ends one, with no Engine
// error to say something else killed it. An OOM kill has already been read as failed by then.
func deliberateStop(cont *db.Container) bool {
	if !cont.ExitCode.Valid || (cont.Error.Valid && cont.Error.String != "") {
		return false
	}

	return cont.ExitCode.Int64 == exitSIGKILL || cont.ExitCode.Int64 == exitSIGTERM
}

// StartFailed reports whether a container is created-but-never-ran because its start failed, rather
// than because nobody has started it yet. Docker leaves such a container in "created" with the
// reason in its error, and a non-zero exit code when the runtime got as far as the process; an
// unknown exit code or error says nothing either way, so it is not a failure.
func StartFailed(cont *db.Container) bool {
	if cont.Status != statusCreated {
		return false
	}

	return (cont.Error.Valid && cont.Error.String != "") ||
		(cont.ExitCode.Valid && cont.ExitCode.Int64 != 0)
}

// Live reports whether the engine is currently running this container, which is what makes its
// health verdict and its restart counter say something about now.
//
// Docker keeps a stopped container's last health verdict, and inventory carries stopped containers,
// so an unguarded read would report a container that died unhealthy weeks ago as a problem on every
// poll, from a health check that has not run since. The same holds for the restart counter — a total
// that stopped moving when the container did.
func Live(status string) bool {
	return status == statusRunning || status == statusRestarting
}

// Unhealthy reports whether a live container's health check is failing. Docker keeps a stopped
// container's last verdict, which says nothing about now, so a container that is not live is never
// unhealthy.
func Unhealthy(cont *db.Container) bool {
	return Live(cont.Status) && cont.HealthStatus.Valid &&
		cont.HealthStatus.String == HealthUnhealthy
}

// LiveHealth is a live container's health verdict: unhealthy, starting or healthy, and empty when it
// has no health check or is not live. A stopped container's last verdict is history.
func LiveHealth(cont *db.Container) string {
	if !Live(cont.Status) || !cont.HealthStatus.Valid {
		return ""
	}

	switch cont.HealthStatus.String {
	case HealthUnhealthy, HealthStarting, HealthHealthy:
		return cont.HealthStatus.String
	default:
		return ""
	}
}

// WorseHealth is the worse of two verdicts — unhealthy, then starting, then healthy, then none — so
// a workload's health is that of its least healthy live instance.
func WorseHealth(current, next string) string {
	if healthRank(next) > healthRank(current) {
		return next
	}

	return current
}

func healthRank(health string) int {
	switch health {
	case HealthUnhealthy:
		return 3
	case HealthStarting:
		return 2
	case HealthHealthy:
		return 1
	default:
		return 0
	}
}
