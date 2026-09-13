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
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/imagestate"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/rollout"
	"github.com/leinardi/runhold/internal/workloadid"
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

// Maintenance run statuses that make the run itself a problem. Mirrors internal/maintenance's own
// vocabulary as it reaches ops_history.status.
const (
	runStatusFailed  = "failed"
	runStatusPartial = "partial"
)

// Container status and health values read here, as the Docker engine reports them.
const (
	containerStatusRunning    = "running"
	containerStatusRestarting = "restarting"
	healthUnhealthy           = "unhealthy"
)

// agentStatusOffline is the agents.status value the hub writes when a session is gone.
const agentStatusOffline = "offline"

// taskFailureWindow bounds how long a service's failed tasks keep it on the dashboard.
//
// It is a constant rather than a setting because it is not a policy an operator would tune: it
// answers "is this service failing tasks right now", and the alternative — no window at all — would
// pin a service that recovered last week to the dashboard until task retention expired, since
// tasks.current_state is never rewritten once terminal. A service that is *still* short of its
// replicas is reported as a replica deficit instead, which has no window and no such problem.
const taskFailureWindow = 30 * time.Minute

// percentScale converts a used/total ratio to the percentage the disk thresholds are expressed in.
const percentScale = 100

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

// kindRank orders the kinds within a severity band, so a response is stable rather than ordered by
// whichever projection happened to run first.
var kindRank = map[Kind]int{ //nolint:gochecknoglobals // package-level lookup table, never mutated
	KindReplicaDeficit:      0,
	KindRollbackActive:      1,
	KindTaskFailed:          2,
	KindContainerUnhealthy:  3,
	KindContainerRestarting: 4,
	KindNodeDiskPressure:    5,
	KindAgentOffline:        6,
	KindImageRefreshFailed:  7,
	KindRegistryAuthFailed:  8,
	KindRegistryCheckFailed: 9,
	KindPruneFailed:         10,
}

func sortProblems(found []Problem) {
	sort.SliceStable(found, func(lhs, rhs int) bool {
		left, right := &found[lhs], &found[rhs]

		if (left.Severity == SeverityDanger) != (right.Severity == SeverityDanger) {
			return left.Severity == SeverityDanger
		}

		if kindRank[left.Kind] != kindRank[right.Kind] {
			return kindRank[left.Kind] < kindRank[right.Kind]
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

// --- services -------------------------------------------------------------------------------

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

// --- containers -----------------------------------------------------------------------------

// containerProblems reports unhealthy and restarting containers.
//
// A container that is both is reported once, as unhealthy, with the restart noted in its detail. The
// two are one incident — a container failing its health check and being restarted for it — and two
// rows would double-count it on a surface whose whole job is to be short.
//
// Containers belonging to an offline agent are skipped entirely. A container row is only ever
// written by its own node's agent, so once that agent stops reporting the row freezes at whatever
// it last said: an unhealthy container whose host went down would otherwise keep emitting a danger
// row forever, from evidence that stopped being current the moment the session dropped. The offline
// agent is itself reported, which is the honest answer — Runhold does not know what that host is
// doing. This is the same rule the other kinds already carry as a recency window
// (ui/dashboard.md: problem rows must be backed by current runtime data).
func containerProblems(snap *Snapshot, opts *Options) []Problem {
	offline := offlineAgents(snap.Agents)
	found := make([]Problem, 0, len(snap.Containers))

	for idx := range snap.Containers {
		cont := &snap.Containers[idx]
		if offline[cont.AgentID.String] || !containerLive(cont.Status) {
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

// offlineAgents is the set of agents whose session is gone, so nothing they last reported can be
// read as a current fact.
func offlineAgents(agents []db.Agent) map[string]bool {
	offline := make(map[string]bool)

	for idx := range agents {
		if agents[idx].Status == agentStatusOffline {
			offline[agents[idx].AgentID] = true
		}
	}

	return offline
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

// --- agents ---------------------------------------------------------------------------------

// agentProblems reports agents whose session is gone. The row carries the node so a client can link
// straight to it — node-local actions stay disabled until the heartbeat resumes, and the node page
// is where that is visible (ui/dashboard.md, ui/nodes.md).
func agentProblems(snap *Snapshot) []Problem {
	found := make([]Problem, 0, len(snap.Agents))

	for idx := range snap.Agents {
		agent := &snap.Agents[idx]
		if agent.Status != agentStatusOffline {
			continue
		}

		title := agent.DisplayName
		if title == "" {
			title = agent.Hostname
		}

		found = append(found, Problem{
			ID:         problemID(KindAgentOffline, string(audit.TargetAgent), agent.AgentID),
			Kind:       KindAgentOffline,
			Severity:   SeverityWarn,
			Title:      title,
			Detail:     "agent offline",
			TargetType: string(audit.TargetAgent),
			TargetID:   agent.AgentID,
			NodeID:     agent.NodeID.String,
			Since:      offlineSince(agent),
		})
	}

	return found
}

// offlineSince prefers the disconnect instant over the last heartbeat: OfflineSince is stamped the
// moment the session drops, while LastSeenAt is the last heartbeat before it, which can be a whole
// heartbeat interval earlier.
func offlineSince(agent *db.Agent) string {
	if agent.OfflineSince.Valid {
		return agent.OfflineSince.Time.UTC().Format(time.RFC3339)
	}

	if agent.LastSeenAt.Valid {
		return agent.LastSeenAt.Time.UTC().Format(time.RFC3339)
	}

	return ""
}

// --- image refresh --------------------------------------------------------------------------

// Refresh-run outcomes that are not a plain failure and must not be announced as one.
const (
	refreshOutcomePartial = "partial"
	refreshOutcomeTimeout = "timeout"
)

// refreshProblems reports recorded refresh attempts that are still unresolved, and returns the
// update states those attempts account for, keyed by *resolved* image reference.
//
// The second return value is what stops the same registry problem being reported twice. A refresh
// that failed on a 401 leaves both a history row and a failing image_checks row; they are one
// problem seen from two sides, and the history row is the more specific of the two because it names
// the workload the attempt was for.
//
// The key is the resolved reference rather than the run's own image_ref, because the two are not
// the same string and the whole suppression turns on them matching. image_update_history.image_ref
// is the target's declared reference (maintenance/refresh.go writes svc.ImageRef), while
// image_checks.image_ref is what DetermineResolveRefForTarget resolved — the runhold.declared-image
// label, else the spec-level declared ref, else the declared reference. Any target carrying that
// label, and any Swarm service whose spec image carries a digest, has two different strings for one
// image; keying on the run's would miss every one of them and emit both rows for one incident.
func refreshProblems(
	snap *Snapshot,
	opts *Options,
) (found []Problem, accounted map[string]map[string]bool) {
	index := newTargetIndex(snap, opts.Defaults)
	applied := lastAppliedByTarget(snap.LastApplied)

	found = make([]Problem, 0, len(snap.RefreshFailures))
	accounted = make(map[string]map[string]bool)
	seen := make(map[string]bool, len(snap.RefreshFailures))

	for idx := range snap.RefreshFailures {
		run := &snap.RefreshFailures[idx]

		// Deduplicated by target, not by image reference: the rows arrive newest first, so the
		// first row for a target is its current outcome and older ones are that target's history.
		key := run.TargetType + "\x00" + run.TargetID
		if seen[key] {
			continue
		}

		seen[key] = true

		res := index.resolve(run.TargetType, run.TargetID)
		if refreshResolved(run, applied[key], &res) {
			continue
		}

		// A target the index could not resolve contributes its declared reference: it is the only
		// name available, and suppressing nothing is better than suppressing the wrong row.
		accountedRef := res.ResolvedRef
		if accountedRef == "" {
			accountedRef = run.ImageRef
		}

		// Only a class the registry check itself assigns can account for a registry problem. The
		// same column also records the refresh layer's own outcomes — `refresh_error` in the
		// ordinary case, since a refresh only dispatches once a digest resolved — and reading one
		// of those as a registry state would let a dispatch failure suppress a genuine, unrelated
		// registry failure on the same reference.
		if state, mapped := checkmodel.FailureStateOK(run.FailureClass.String); mapped {
			states, ok := accounted[accountedRef]
			if !ok {
				states = make(map[string]bool)
				accounted[accountedRef] = states
			}

			states[state] = true
		}

		found = append(found, refreshProblem(run))
	}

	return found, accounted
}

// refreshResolved applies the three ways a recorded failure stops being a current problem.
//
// All three say the same thing in different words: the state the failure described is no longer the
// target's state. A later applied run means a refresh has since landed; a current check of `current`
// means the target is on the digest it should be on, however it got there; and a target that is
// gone has no state left to be wrong.
func refreshResolved(run *db.ImageUpdateHistory, lastApplied int64, res *resolution) bool {
	if lastApplied > run.StartedAt {
		return true
	}

	if !res.Exists {
		return true
	}

	return res.State == checkmodel.StateCurrent
}

func lastAppliedByTarget(rows []db.LastAppliedRefresh) map[string]int64 {
	applied := make(map[string]int64, len(rows))
	for idx := range rows {
		applied[rows[idx].TargetType+"\x00"+rows[idx].TargetID] = rows[idx].LastAppliedAt
	}

	return applied
}

func refreshProblem(run *db.ImageUpdateHistory) Problem {
	return Problem{
		ID:         problemID(KindImageRefreshFailed, run.TargetType, run.TargetID),
		Kind:       KindImageRefreshFailed,
		Severity:   SeverityWarn,
		Title:      run.ImageRef,
		Detail:     refreshDetail(run),
		TargetType: run.TargetType,
		TargetID:   run.TargetID,
		Since:      time.Unix(run.StartedAt, 0).UTC().Format(time.RFC3339),
	}
}

// refreshDetail says what actually happened, which for two of the three outcomes is not "it
// failed". A timeout is precisely the case Runhold cannot account for — the refresh may well have
// taken effect — and its recorded detail is the mechanical text that produced it, which is the one
// thing that does not tell an operator that. A partial half-landed.
func refreshDetail(run *db.ImageUpdateHistory) string {
	switch run.Outcome {
	case refreshOutcomeTimeout:
		return "refresh outcome unknown — it may or may not have taken effect"
	case refreshOutcomePartial:
		if run.FailureDetail.Valid && run.FailureDetail.String != "" {
			return "refresh partially applied · " + run.FailureDetail.String
		}

		return "refresh partially applied — some instances refreshed and some did not"
	default:
		if run.FailureDetail.Valid && run.FailureDetail.String != "" {
			return run.FailureDetail.String
		}

		return "digest refresh failed (" + orUnknown(run.FailureClass) + ")"
	}
}

func orUnknown(value sql.NullString) string {
	if value.Valid && value.String != "" {
		return value.String
	}

	return "unknown"
}

// targetIndex resolves a refresh run's target back to the object it names and to that object's
// current image state.
type targetIndex struct {
	services   map[string]*db.Service
	containers []db.Container
	checks     map[string][]db.ImageCheck
	defaults   labels.Defaults
}

func newTargetIndex(snap *Snapshot, defaults labels.Defaults) *targetIndex {
	index := &targetIndex{
		services:   make(map[string]*db.Service, len(snap.Services)),
		containers: snap.Containers,
		checks:     make(map[string][]db.ImageCheck),
		defaults:   defaults,
	}

	for idx := range snap.Services {
		index.services[snap.Services[idx].ServiceID] = &snap.Services[idx]
	}

	for idx := range snap.ImageChecks {
		ref := snap.ImageChecks[idx].ImageRef
		index.checks[ref] = append(index.checks[ref], snap.ImageChecks[idx])
	}

	return index
}

// resolution is everything the index could say about a refresh run's target.
type resolution struct {
	// ResolvedRef is the reference the engine would have persisted this target's check under —
	// the key image_checks rows are stored by. Empty when the target could not be resolved.
	ResolvedRef string
	// State is the target's current digest-side update state, empty when unknown.
	State string
	// Exists is false only when the target is positively gone; an unresolvable target type is
	// reported as existing, because silence about a target is not evidence its problem is over.
	Exists bool
}

// resolve reports the target's resolved reference, its current update state, and whether it still
// exists.
//
// A target type this package does not know how to resolve is reported as existing with no state and
// no reference: the conservative answer keeps the failure on the dashboard where a person can judge
// it.
func (idx *targetIndex) resolve(targetType, targetID string) resolution {
	switch targetType {
	case string(audit.TargetService):
		svc, ok := idx.services[targetID]
		if !ok {
			return resolution{}
		}

		target := checkmodel.TargetFromService(svc)

		return idx.derive(&target)
	case string(audit.TargetComposeService):
		return idx.composeResolution(targetID)
	default:
		return resolution{Exists: true}
	}
}

// composeResolution resolves a Compose workload id back to one of its running containers.
//
// Any one of them answers for the whole workload: the replicas of one Compose service are created
// from one service definition and therefore share a declared image reference, so they resolve to
// the same check row and the same state.
func (idx *targetIndex) composeResolution(targetID string) resolution {
	parsed, err := workloadid.Parse(targetID)
	if err != nil || parsed.Kind != workloadid.KindCompose {
		return resolution{Exists: true}
	}

	for cidx := range idx.containers {
		cont := &idx.containers[cidx]
		if cont.AgentID.String != parsed.AgentID ||
			cont.ComposeProject.String != parsed.Project ||
			cont.ComposeService.String != parsed.Service {
			continue
		}

		target := checkmodel.TargetFromContainer(cont)

		return idx.derive(&target)
	}

	return resolution{}
}

// derive answers with the digest-side state only: the release row is deliberately not consulted, so
// a target that is current on its own reference reads as current even when a newer major exists.
// A newer major is informational and cannot resolve — or sustain — a refresh failure.
func (idx *targetIndex) derive(target *checkmodel.CheckTarget) resolution {
	resolved := imagestate.ResolvedRefForTarget(target, idx.defaults)
	check := imagestate.WorstCheck(idx.checks[resolved])
	state, _, _ := imagestate.DeriveForTarget(target, check, nil, idx.defaults)

	return resolution{ResolvedRef: resolved, State: state, Exists: true}
}

// --- registry checks ------------------------------------------------------------------------

// registryProblems reports image references whose last registry check failed.
//
// accounted holds, per resolved reference — the same key image_checks rows carry — the update
// states already reported as refresh failures. A current
// check equivalent to one of those is the same problem seen from the image side and is dropped; a
// check failing differently is its own problem and is kept, because a reference can be failing now
// for a reason no refresh attempt ever hit.
func registryProblems(snap *Snapshot, accounted map[string]map[string]bool) []Problem {
	byRef := make(map[string][]db.ImageCheck)
	order := make([]string, 0, len(snap.ImageChecks))

	for idx := range snap.ImageChecks {
		ref := snap.ImageChecks[idx].ImageRef
		if _, seen := byRef[ref]; !seen {
			order = append(order, ref)
		}

		byRef[ref] = append(byRef[ref], snap.ImageChecks[idx])
	}

	found := make([]Problem, 0, len(order))

	for _, ref := range order {
		worst := imagestate.WorstCheck(byRef[ref])
		if worst == nil || !worst.FailureClass.Valid || worst.FailureClass.String == "" {
			continue
		}

		// Only a class the registry check itself assigns describes a registry failure. The column
		// also carries digest_only_pinned, which CheckImageForce writes for an image that has no
		// mutable tag to resolve — a description of the reference, not a failure to reach the
		// registry, and reporting it as one would put every digest-pinned image, the practice this
		// product recommends, on the dashboard.
		state, mapped := checkmodel.FailureStateOK(worst.FailureClass.String)
		if !mapped || accounted[ref][state] {
			continue
		}

		found = append(found, registryProblem(ref, worst, state))
	}

	return found
}

func registryProblem(ref string, check *db.ImageCheck, state string) Problem {
	kind := KindRegistryCheckFailed
	detail := "registry check failed (" + state + ")"

	// A missing credential is an authentication failure, not a generic registry error: it is the
	// archetypal "this registry needs auth and has none", and ui/dashboard.md makes registry auth
	// failures the category an operator navigates by.
	if state == checkmodel.StateAuthFailed || state == checkmodel.StateNoCredential {
		kind = KindRegistryAuthFailed
		detail = "registry auth failed"

		if state == checkmodel.StateNoCredential {
			detail = "no registry credential configured"
		}
	}

	if check.FailureDetail.Valid && check.FailureDetail.String != "" {
		detail = check.FailureDetail.String
	}

	return Problem{
		ID:         problemID(kind, TargetTypeImage, ref),
		Kind:       kind,
		Severity:   SeverityWarn,
		Title:      ref,
		Detail:     detail,
		TargetType: TargetTypeImage,
		TargetID:   ref,
		Since:      registrySince(check),
	}
}

// registrySince dates the problem from the last check that worked, which is when it started, and
// falls back to the failing attempt itself when the reference has never once succeeded.
func registrySince(check *db.ImageCheck) string {
	if check.LastSuccessAt.Valid {
		return time.Unix(check.LastSuccessAt.Int64, 0).UTC().Format(time.RFC3339)
	}

	return time.Unix(check.LastCheckAt, 0).UTC().Format(time.RFC3339)
}

// --- prune ----------------------------------------------------------------------------------

// pruneSummary is the part of a persisted run summary this projection reads.
type pruneSummary struct {
	Failed int `json:"failed"`
}

// pruneProblems reports the latest prune run of each job when it did not come out clean.
//
// A disabled job still qualifies: `enabled` controls scheduling, and a disabled job can still be run
// by hand, so its last run's failure is as actionable as any other (ui/dashboard.md).
func pruneProblems(snap *Snapshot) []Problem {
	found := make([]Problem, 0, len(snap.JobRuns))

	for idx := range snap.JobRuns {
		run := &snap.JobRuns[idx]
		if run.JobType != string(maintenance.JobTypePrune) {
			continue
		}

		if run.Status != runStatusFailed && run.Status != runStatusPartial {
			continue
		}

		severity := SeverityDanger
		if run.Status == runStatusPartial {
			severity = SeverityWarn
		}

		found = append(found, Problem{
			ID:         problemID(KindPruneFailed, string(audit.TargetJob), run.JobName),
			Kind:       KindPruneFailed,
			Severity:   severity,
			Title:      run.JobName,
			Detail:     pruneDetail(run),
			TargetType: string(audit.TargetJob),
			TargetID:   run.JobName,
			Since:      run.StartedAt.UTC().Format(time.RFC3339),
		})
	}

	return found
}

func pruneDetail(run *db.OpsHistory) string {
	detail := "prune " + run.Status

	if !run.SummaryJSON.Valid || run.SummaryJSON.String == "" {
		return detail
	}

	var summary pruneSummary

	decErr := json.Unmarshal([]byte(run.SummaryJSON.String), &summary)
	if decErr != nil || summary.Failed == 0 {
		return detail
	}

	targets := "targets"
	if summary.Failed == 1 {
		targets = "target"
	}

	return fmt.Sprintf("%s · %d %s failed", detail, summary.Failed, targets)
}

// --- disk -----------------------------------------------------------------------------------

// diskProblems reports hosts whose Docker data root has crossed a configured threshold.
//
// A reading is used only when the agent could actually take one. An agent typically runs in a
// container without Docker's data root mounted into it, and that case reports disk_available = 0
// with no bytes at all — reading those NULLs as zero would render as a disk that is either entirely
// full or entirely empty, neither of which anybody measured.
//
// A reading from an offline agent is skipped for the same reason the containers of one are: the row
// stops moving the moment the session drops, and what it last said is a frozen fact, not a current
// one. The offline agent is itself reported, which is the honest answer — Runhold does not know
// what that host's disk is doing now, and node-local actions are disabled until it comes back.
func diskProblems(snap *Snapshot, opts *Options) []Problem {
	nodesByAgent, hostnamesByAgent := agentHostIndex(snap)
	offline := offlineAgents(snap.Agents)
	found := make([]Problem, 0, len(snap.Telemetry))

	for idx := range snap.Telemetry {
		reading := &snap.Telemetry[idx]
		if offline[reading.AgentID] {
			continue
		}

		percent, ok := usedPercent(reading)
		if !ok {
			continue
		}

		severity, over := diskSeverity(percent, opts)
		if !over {
			continue
		}

		nodeID := nodesByAgent[reading.AgentID]
		targetType, targetID := string(audit.TargetNode), nodeID

		// A host running no Swarm has no node record to point at, so the row names the agent
		// instead. Reporting it under an empty node id would produce a link to nothing.
		if nodeID == "" {
			targetType, targetID = string(audit.TargetAgent), reading.AgentID
		}

		found = append(found, Problem{
			ID:         problemID(KindNodeDiskPressure, targetType, targetID),
			Kind:       KindNodeDiskPressure,
			Severity:   severity,
			Title:      hostnamesByAgent[reading.AgentID],
			Detail:     diskDetail(percent, reading.DockerRootDir),
			TargetType: targetType,
			TargetID:   targetID,
			NodeID:     nodeID,
			// Deliberately undated. Nothing records when the disk crossed the threshold — only
			// the latest reading is kept (migration 038 stores no series) — and reporting the
			// sample time would move `since` forward on every telemetry upsert, making a problem
			// that has persisted for days look like it started minutes ago.
		})
	}

	return found
}

func diskDetail(percent float64, root string) string {
	detail := fmt.Sprintf("disk %.0f%% used", percent)
	if root != "" {
		detail += " on " + root
	}

	return detail
}

// diskSeverity places a reading on the configured ladder. A non-positive threshold is not a
// threshold — 0% used is true of every disk that reports at all — so an unconfigured ladder reports
// nothing rather than reporting every host. Controller configuration rejects such values outright
// (config.validateTelemetryThresholds); this is what keeps a caller that supplies none from
// manufacturing a cluster-wide alarm.
func diskSeverity(percent float64, opts *Options) (severity Severity, over bool) {
	if opts.DiskCriticalPercent > 0 && percent >= float64(opts.DiskCriticalPercent) {
		return SeverityDanger, true
	}

	if opts.DiskWarnPercent > 0 && percent >= float64(opts.DiskWarnPercent) {
		return SeverityWarn, true
	}

	return "", false
}

func usedPercent(reading *db.AgentTelemetry) (percent float64, ok bool) {
	if !reading.DiskAvailable || !reading.DiskTotalBytes.Valid || !reading.DiskUsedBytes.Valid {
		return 0, false
	}

	if reading.DiskTotalBytes.Int64 <= 0 {
		return 0, false
	}

	return float64(
		reading.DiskUsedBytes.Int64,
	) / float64(
		reading.DiskTotalBytes.Int64,
	) * percentScale, true
}

// agentHostIndex maps each agent to the node it is bound to, if any, and to the name a person would
// call that host.
//
// The agent's own name wins: agents.display_name is what an operator called this host (migration
// 037) and it survives a rename of the machine, so it outranks both the agent's self-reported
// hostname and the node record's. The node's hostname is the fallback for an agent that supplied
// neither, which is the only case where it is the better of the two answers.
func agentHostIndex(snap *Snapshot) (nodes, hostnames map[string]string) {
	nodes = make(map[string]string, len(snap.Nodes))
	hostnames = make(map[string]string, len(snap.Agents))

	for idx := range snap.Agents {
		agent := &snap.Agents[idx]

		name := agent.DisplayName
		if name == "" {
			name = agent.Hostname
		}

		hostnames[agent.AgentID] = name
	}

	for idx := range snap.Nodes {
		node := &snap.Nodes[idx]
		if !node.AgentID.Valid || node.AgentID.String == "" {
			continue
		}

		nodes[node.AgentID.String] = node.NodeID

		if _, named := hostnames[node.AgentID.String]; !named {
			hostnames[node.AgentID.String] = node.Hostname
		}
	}

	return nodes, hostnames
}

// --- shared helpers -------------------------------------------------------------------------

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
