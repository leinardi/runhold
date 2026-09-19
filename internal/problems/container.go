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
)

// Container status and health values read here, as the Docker engine reports them.
const (
	containerStatusRunning    = "running"
	containerStatusRestarting = "restarting"
	healthUnhealthy           = "unhealthy"
)

// containerProblems reports unhealthy and restarting containers.
//
// A container that is both is reported once, as unhealthy, with the restart noted in its detail. The
// two are one incident — a container failing its health check and being restarted for it — and two
// rows would double-count it on a surface whose whole job is to be short.
//
// Containers belonging to an offline or degraded agent are skipped entirely. A container row is only
// ever written by its own node's agent, so once that agent stops reporting the row freezes at
// whatever it last said: an unhealthy container whose host went down would otherwise keep emitting a
// danger row forever, from evidence that stopped being current the moment the session dropped. A
// degraded agent is connected but cannot reach its Docker daemon, so its collector has stopped just
// the same (data-model.md: degraded agents count as not-fresh). The agent is itself reported, which
// is the honest answer — Runhold does not know what that host is
// doing. This is the same rule the other kinds already carry as a recency window
// (ui/dashboard.md: problem rows must be backed by current runtime data).
func containerProblems(snap *Snapshot, opts *Options) []Problem {
	unreporting := unreportingAgents(snap.Agents)
	found := make([]Problem, 0, len(snap.Containers))

	for idx := range snap.Containers {
		cont := &snap.Containers[idx]
		if unreporting[cont.AgentID.String] || !containerLive(cont.Status) {
			continue
		}

		unhealthy := cont.HealthStatus.Valid && cont.HealthStatus.String == healthUnhealthy
		restartAt, restarting := restartState(cont, opts)

		switch {
		case unhealthy:
			found = append(found, unhealthyProblem(cont, restarting))
		case restarting:
			found = append(found, restartingProblem(cont, restartAt))
		}
	}

	return found
}

// containerLive reports whether the engine is currently running this container, which is what makes
// its health verdict and its restart counter say something about now.
//
// Docker keeps a stopped container's last health verdict, and inventory carries stopped containers,
// so an unguarded read would report a container that died unhealthy weeks ago as a danger row on
// every poll, from a health check that has not run since. A stopped container is not a problem this
// surface reports: nothing is failing, it is simply not running. The same holds for the restart
// counter — a total that stopped moving when the container did.
func containerLive(status string) bool {
	return status == containerStatusRunning || status == containerStatusRestarting
}

// unreportingAgents is the set of agents that have stopped reporting inventory — offline ones,
// whose session is gone, and degraded ones, whose collector cannot reach Docker — so nothing they
// last reported can be read as a current fact.
//
// A revoked agent belongs here too, and is included by its offline status: no agent problem is
// raised for it (see agentProblem), but its last inventory is every bit as stale as a disconnected
// agent's, and the containers it reported must not go on producing rows of their own.
func unreportingAgents(agents []db.Agent) map[string]bool {
	unreporting := make(map[string]bool)

	for idx := range agents {
		switch agents[idx].Status {
		case agentStatusOffline, agentStatusDegraded:
			unreporting[agents[idx].AgentID] = true
		}
	}

	return unreporting
}

// restartState answers whether this container is restarting now. Two independent pieces of
// evidence: the engine currently reports the status, or the controller observed the restart counter
// increase inside the configured window. The counter alone proves nothing — it is a running total
// that never decreases — so it is only ever read together with when it last moved.
func restartState(cont *db.Container, opts *Options) (changedAt string, restarting bool) {
	if cont.Status == containerStatusRestarting {
		return nullStringTime(cont.RestartCountChangedAt), true
	}

	changed, ok := parseTime(cont.RestartCountChangedAt)
	if !ok || changed.Before(opts.Now.Add(-opts.RestartWindow)) {
		return "", false
	}

	return changed.UTC().Format(time.RFC3339), true
}

func unhealthyProblem(cont *db.Container, alsoRestarting bool) Problem {
	detail := "container unhealthy"
	if alsoRestarting {
		detail += " · restarting"
	}

	return Problem{
		ID: problemID(
			KindContainerUnhealthy,
			string(audit.TargetContainer),
			cont.ContainerID,
		),
		Kind:       KindContainerUnhealthy,
		Severity:   SeverityDanger,
		Title:      cont.Name,
		Detail:     detail,
		TargetType: string(audit.TargetContainer),
		TargetID:   cont.ContainerID,
		NodeID:     cont.NodeID.String,
	}
}

func restartingProblem(cont *db.Container, changedAt string) Problem {
	detail := "container restarting"
	if cont.Status != containerStatusRestarting {
		detail = fmt.Sprintf("restarted recently · %d restarts total", cont.RestartCount)
	}

	return Problem{
		ID: problemID(
			KindContainerRestarting,
			string(audit.TargetContainer),
			cont.ContainerID,
		),
		Kind:       KindContainerRestarting,
		Severity:   SeverityWarn,
		Title:      cont.Name,
		Detail:     detail,
		TargetType: string(audit.TargetContainer),
		TargetID:   cont.ContainerID,
		NodeID:     cont.NodeID.String,
		Since:      changedAt,
	}
}
