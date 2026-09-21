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

// Package problems projects the controller's current state into the list of things an operator
// should be looking at now (ui/dashboard.md "Current Problems").
//
// It is a projection and nothing else: it reads a snapshot, it decides nothing about what to do
// with what it finds, and it never touches the database or the clock on its own. That is what makes
// the resolution rules testable — every one of them is a pure function of the snapshot plus the
// instant it is evaluated at.
//
// It lives on the controller rather than in the browser because the two hardest rules here cannot
// be answered from the list endpoints a page can reach. Whether a recorded refresh failure is still
// a problem depends on refresh history the images list does not carry, and whether a container is
// restarting *now* depends on when its restart counter last moved, which only the controller
// observes across inventory cycles. The web UI inferred what it could from what it had, and the
// gap that left is exactly what ui/dashboard.md records as an implementation gap.
package problems

import (
	"database/sql"
	"sort"
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/labels"
)

// Kind names what is wrong. It is the projection's stable vocabulary: a client routes and groups on
// it, so a kind is added rather than repurposed.
type Kind string

// The problem kinds, in the order ui/dashboard.md lists them.
const (
	KindReplicaDeficit      Kind = "replica_deficit"
	KindTaskFailed          Kind = "task_failed"
	KindRollbackActive      Kind = "rollback_active"
	KindContainerUnhealthy  Kind = "container_unhealthy"
	KindContainerRestarting Kind = "container_restarting"
	KindAgentOffline        Kind = "agent_offline"
	KindAgentDegraded       Kind = "agent_degraded"
	KindImageRefreshFailed  Kind = "image_refresh_failed"
	KindRegistryAuthFailed  Kind = "registry_auth_failed"
	KindRegistryCheckFailed Kind = "registry_check_failed"
	KindPruneFailed         Kind = "prune_failed"
	KindNodeDiskPressure    Kind = "node_disk_pressure"
)

// Severity is how loudly a problem is drawn. Two levels only, because a dashboard row is either
// something an operator should look at now or something they should know about — a third level
// would be a judgement Runhold has no evidence to make.
type Severity string

// The two severities.
const (
	SeverityDanger Severity = "danger"
	SeverityWarn   Severity = "warn"
)

// TargetTypeImage is the target type for a problem about an image reference rather than about a
// workload running it. It has no audit.TargetType counterpart because an image reference is never
// the subject of a mutation — the workloads using it are.
const TargetTypeImage = "image"

// The agents.status values the projection reads.
const (
	// agentStatusOffline is what the hub writes when a session is gone.
	agentStatusOffline = "offline"
	// agentStatusDegraded is what the hub writes when a connected agent reports that it cannot
	// reach its local Docker daemon. internal/transport/hub's updateDockerHealth is its sole writer.
	agentStatusDegraded = "degraded"
)

// Problem is one row of the current-problems feed.
type Problem struct {
	// ID is stable across polls for as long as the problem is the same problem, so a client can
	// diff two responses rather than re-rendering the whole feed.
	ID       string
	Kind     Kind
	Severity Severity
	// Title names the object — a service, container, node, image reference or job name.
	Title string
	// Detail is one line of evidence for why this is a problem. It never carries a formatted
	// timestamp: Since does, and only the client knows the reader's locale.
	Detail string
	// TargetType and TargetID identify what the problem is about, using the same vocabulary the
	// audit log names its subjects with (plus TargetTypeImage).
	TargetType string
	TargetID   string
	// NodeID is the node the problem is on, when it is on one.
	NodeID string
	// Since is when the problem began, as an RFC 3339 UTC timestamp, empty when nothing in the
	// snapshot dates it. It is never approximated from the evaluation time: an unknown start is
	// reported as unknown rather than as "now", which would make every poll look like a new event.
	Since string
}

// Snapshot is the controller state the projection reads. Every field is what the caller loaded, in
// whatever order the query returned it — the projection does its own indexing and sorting so two
// callers cannot get different answers by loading in a different order.
type Snapshot struct {
	Services []db.Service
	// FailedTasks are tasks in a failed or rejected state (db.Queries.ListFailedTasks).
	FailedTasks []db.Task
	Containers  []db.Container
	Agents      []db.Agent
	Nodes       []db.Node
	// ImageChecks is every cached registry check row, one per (reference, platform).
	ImageChecks []db.ImageCheck
	// RefreshFailures are recent refresh runs whose outcome needs looking at — failed, partial or
	// timed out (db.Queries.ListRecentFailedImageUpdateRuns).
	RefreshFailures []db.ImageUpdateHistory
	// LastApplied is when each refresh target last had a refresh land, which is what resolves an
	// entry in RefreshFailures.
	LastApplied []db.LastAppliedRefresh
	// JobRuns is the latest run of each maintenance job (db.Queries.LatestOpsRunPerJob).
	JobRuns []db.OpsHistory
	// Telemetry is each agent's most recent host reading.
	Telemetry []db.AgentTelemetry
}

// Options is the judgement the projection applies to the snapshot: the instant it is evaluated at,
// and the thresholds beyond which a measurement becomes a problem.
type Options struct {
	// Now is the evaluation instant. Supplied rather than read so the resolution rules are
	// testable without waiting for real time to pass.
	Now time.Time
	// Defaults are the controller-wide image policy defaults, needed to derive a refresh target's
	// current update state the same way the workload surfaces derive it.
	Defaults labels.Defaults
	// DiskWarnPercent and DiskCriticalPercent are telemetry.disk's two thresholds.
	DiskWarnPercent     int
	DiskCriticalPercent int
	// DiskStaleAfter is telemetry.disk.stale_after: a reading older than this raises nothing.
	DiskStaleAfter time.Duration
	// RestartWindow is telemetry.container.restart_recent_window.
	RestartWindow time.Duration
}

// Project returns the current problems, most severe first.
func Project(snap *Snapshot, opts *Options) []Problem {
	refreshFailures, suppressedStates := refreshProblems(snap, opts)

	found := make([]Problem, 0, len(snap.Services)+len(snap.Agents))
	found = append(found, serviceProblems(snap, opts)...)
	found = append(found, containerProblems(snap, opts)...)
	found = append(found, agentProblems(snap)...)
	found = append(found, refreshFailures...)
	found = append(found, registryProblems(snap, suppressedStates)...)
	found = append(found, pruneProblems(snap)...)
	found = append(found, diskProblems(snap, opts)...)

	sortProblems(found)

	return found
}

// The rank of each kind within a severity band, lowest first.
const (
	rankReplicaDeficit = iota
	rankRollbackActive
	rankTaskFailed
	rankContainerUnhealthy
	rankContainerRestarting
	rankNodeDiskPressure
	rankAgentOffline
	rankAgentDegraded
	rankImageRefreshFailed
	rankRegistryAuthFailed
	rankRegistryCheckFailed
	rankPruneFailed
	rankUnknown
)

// AllKinds returns every kind the projection can emit, in rank order. It is the Go side of the
// Problem.kind enum in api/openapi.yaml, and a test holds the two equal in both directions so a kind
// cannot be added or removed on one side only.
func AllKinds() []Kind {
	return []Kind{
		KindReplicaDeficit,
		KindRollbackActive,
		KindTaskFailed,
		KindContainerUnhealthy,
		KindContainerRestarting,
		KindNodeDiskPressure,
		KindAgentOffline,
		KindAgentDegraded,
		KindImageRefreshFailed,
		KindRegistryAuthFailed,
		KindRegistryCheckFailed,
		KindPruneFailed,
	}
}

// kindRank orders the kinds within a severity band, so a response is stable rather than ordered by
// whichever projection happened to run first. It is a switch rather than a lookup table so that the
// exhaustive linter fails a kind added without a rank. An offline agent ranks above a degraded one:
// offline means no transport at all.
func kindRank(kind Kind) int {
	switch kind {
	case KindReplicaDeficit:
		return rankReplicaDeficit
	case KindRollbackActive:
		return rankRollbackActive
	case KindTaskFailed:
		return rankTaskFailed
	case KindContainerUnhealthy:
		return rankContainerUnhealthy
	case KindContainerRestarting:
		return rankContainerRestarting
	case KindNodeDiskPressure:
		return rankNodeDiskPressure
	case KindAgentOffline:
		return rankAgentOffline
	case KindAgentDegraded:
		return rankAgentDegraded
	case KindImageRefreshFailed:
		return rankImageRefreshFailed
	case KindRegistryAuthFailed:
		return rankRegistryAuthFailed
	case KindRegistryCheckFailed:
		return rankRegistryCheckFailed
	case KindPruneFailed:
		return rankPruneFailed
	}

	return rankUnknown
}

func sortProblems(found []Problem) {
	sort.SliceStable(found, func(lhs, rhs int) bool {
		left, right := &found[lhs], &found[rhs]

		if (left.Severity == SeverityDanger) != (right.Severity == SeverityDanger) {
			return left.Severity == SeverityDanger
		}

		leftRank, rightRank := kindRank(left.Kind), kindRank(right.Kind)
		if leftRank != rightRank {
			return leftRank < rightRank
		}

		if left.Title != right.Title {
			return left.Title < right.Title
		}

		return left.ID < right.ID
	})
}

func problemID(kind Kind, targetType, targetID string) string {
	return string(kind) + ":" + targetType + ":" + targetID
}

// parseTime reads one of the RFC 3339 timestamps the inventory tables store as text. An absent or
// unparseable value is reported as absent rather than as the zero time, which would otherwise
// compare as older than every window and silently pass or fail a recency test by accident.
func parseTime(value sql.NullString) (parsed time.Time, ok bool) {
	if !value.Valid || strings.TrimSpace(value.String) == "" {
		return time.Time{}, false
	}

	parsed, err := time.Parse(time.RFC3339, value.String)
	if err != nil {
		return time.Time{}, false
	}

	return parsed, true
}

func nullStringTime(value sql.NullString) string {
	parsed, ok := parseTime(value)
	if !ok {
		return ""
	}

	return parsed.UTC().Format(time.RFC3339)
}
