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

package maintenance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/protectoverride"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// defaultConcurrency bounds per-target concurrency for jobs that do not configure their own
// (e.g. image_scan, which has no concurrency setting — see maintenance.md §10.4).
const defaultConcurrency = 4

// Run outcomes recorded per target in a run report's detail (maintenance.md §10.7).
const (
	resultUpdated      = "updated"
	resultWouldRefresh = "would_refresh"
	resultSkipped      = "skipped"
	resultFailed       = "failed"
)

// agentStatusOnline is the agents.status value required for a node to be prune-eligible; a
// "degraded" (Docker daemon unreachable) or "offline" agent cannot execute a prune
// (edge-cases.md §15.12).
const agentStatusOnline = "online"

// Run-level statuses persisted to ops_history.status and reported in RunReport.Status
// (maintenance.md §10.11).
const (
	statusRunning   = "running"
	statusCompleted = "completed"
	statusFailed    = "failed"
	statusPartial   = "partial"
	statusSkipped   = "skipped"
)

// Eventbus payload keys for the job.run_started event (job.run_completed/job.run_skipped carry a
// full *RunReport instead — see RunReport's doc comment).
const (
	payloadJobName = "jobName"
	payloadJobType = "jobType"
	payloadRunID   = "runId"
	payloadTrigger = "trigger"
)

const auditActionJobRun = "job.run"

// ErrUnknownJob is returned when Run is called with a name that is not a configured job.
// Only configured jobs can be triggered (maintenance.md §10.9).
var ErrUnknownJob = errors.New("unknown maintenance job")

// ErrJobLocked is returned when Run could not acquire the job-type lock because another run of a
// conflicting type is already active. The blocked run is still recorded — skipped, never queued
// (maintenance.md §10.11).
var ErrJobLocked = errors.New("maintenance job is locked by another run")

// ErrAgentOffline reports a node-scoped prune asked for on a node whose agent is not reporting.
// Nothing is recorded for it: unlike a sweep, which must account for every node it set out to
// visit, a request naming one node is answered rather than logged as that node's failure.
var ErrAgentOffline = errors.New("the node's agent is offline")

// RunOptions configures a single job run.
type RunOptions struct {
	Trigger audit.Trigger
	Actor   string
	// DryRun previews the run without mutating anything. Scan-type jobs and a job's own
	// config dry_run:true always behave as dry runs regardless of this flag.
	DryRun bool
	// Persist controls whether the run is recorded in ops_history. Scheduled and manual-job runs
	// always persist; the manual HTTP dry-run preview (POST /api/jobs/{name}/run {"dryRun":true})
	// returns its report synchronously without persisting one.
	Persist bool
	// Override drops runhold.prune.protect enforcement for a prune job run. Only takes effect for
	// JobTypePrune combined with Trigger == audit.TriggerManual — scheduled prune never overrides
	// (labels.md), and non-prune jobs ignore it. Setting it records a prune.protect_override audit
	// event alongside the run's own job.run/job.dry_run event.
	Override bool
}

// TargetResult is the outcome for a single target within a run (maintenance.md §10.7).
type TargetResult struct {
	// TargetType, TargetID and TargetName identify what this line is about, the same way the audit
	// log identifies its subject. They exist because not every refresh target is a Swarm service.
	//
	// Omitted, not empty, on the one line that has no target at all: a run refused by a lock
	// conflict is reported as a single skipped line for the *run*, before any target was resolved.
	// Emitting an empty type there would put a value outside the vocabulary on the wire.
	TargetType string `json:"targetType,omitempty"`
	TargetID   string `json:"targetId,omitempty"`
	TargetName string `json:"targetName,omitempty"`
	// ServiceID and Service are the Swarm spelling of the same identity, kept because every
	// existing consumer of a run report reads them. They are empty for a target that is not a
	// Swarm service, which is the honest answer: a Compose workload has no service ID.
	ServiceID  string `json:"serviceId,omitempty"`
	Service    string `json:"service,omitempty"`
	Node       string `json:"node,omitempty"`
	Image      string `json:"image"`
	OldDigest  string `json:"oldDigest,omitempty"`
	NewDigest  string `json:"newDigest,omitempty"`
	Result     string `json:"result"`
	Detail     string `json:"detail,omitempty"`
	DurationMS int64  `json:"durationMs"`
	// Prune is the structured per-category prune outcome (nil for non-prune job targets; see
	// Detail for the human-readable equivalent, shared by both). For a real (non-dry-run) prune
	// dispatch this is the actual outcome; for a dry-run/preview dispatch it is the estimate.
	Prune *dockerclient.PruneResult `json:"prune,omitempty"`
	// PrunePlan is the preview computed immediately before execution, populated only for real
	// (non-dry-run) prune dispatches (maintenance.md §10.6: "A real prune run should reference the
	// preview or regenerate one immediately before execution"). Nil for dry-run dispatches, since
	// Prune already *is* the preview in that case.
	PrunePlan *dockerclient.PruneResult `json:"prunePlan,omitempty"`
}

// RunSummary aggregates per-target outcomes for a run.
type RunSummary struct {
	Scanned int `json:"scanned"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
	Failed  int `json:"failed"`
}

// RunReport is the full result of a single job run. It is also the payload carried by the
// job.run_completed/job.run_skipped eventbus events (runner.go's publish sites below) so
// internal/notify can classify a run without a second query back into the runner or DB.
type RunReport struct {
	RunID      string         `json:"runId"`
	JobName    string         `json:"jobName"`
	JobType    JobType        `json:"jobType"`
	Trigger    audit.Trigger  `json:"trigger"`
	Actor      string         `json:"actor,omitempty"`
	Status     string         `json:"status"` // running / completed / failed / partial / skipped
	DryRun     bool           `json:"dryRun"`
	Started    time.Time      `json:"started"`
	Ended      time.Time      `json:"ended"`
	Summary    RunSummary     `json:"summary"`
	Targets    []TargetResult `json:"targets,omitempty"`
	SkipReason string         `json:"skipReason,omitempty"`
	// PrunePolicy echoes the policy applied by this run — only set for JobTypePrune (maintenance.md
	// §10.6: label/age filters must be visible in the preview). Not persisted to ops_history (no
	// migration expected for v0.4b), so this is only populated on the live synchronous report
	// returned by a manual dry-run trigger, not on GetRun/ListRuns' historical rows.
	PrunePolicy *PrunePolicySummary `json:"prunePolicy,omitempty"`
	// Notify echoes the job's notify: config so internal/notify can decide whether/how to notify
	// for this run without holding its own copy of maintenance config.
	Notify NotifyPolicy `json:"notify"`
}

// Runner executes maintenance jobs — the shared engine behind the scheduler and manual triggers
// (maintenance.md §10.12: "manual and scheduled runs share the same operation engine").
type Runner struct {
	queries   *db.Queries
	refresher *Refresher
	pruner    *Pruner
	auditor   audit.Auditor
	bus       *eventbus.Bus
	locks     *LockManager
	jobs      map[string]JobDefinition
	// registryHosts is the configured registries[].host list, set via SetRegistryHosts. Nil by
	// default (in particular in every existing test constructing a Runner directly), which simply
	// disables the unmatched-host warning below rather than requiring every caller to supply it.
	registryHosts []string
	// releaseChecker is the release pass a scan run performs, set via SetReleaseChecker. Nil by
	// default, which skips it — a scan run without one still checks every digest.
	releaseChecker ReleaseChecker
	// defaults and sessions are what the Compose half of a digest-refresh job needs beyond this
	// runner's own tables: the label policy defaults an image state is read with, and which agents
	// are connected right now. Both nil by default, which makes every Compose target read as
	// capability-not-yet-reported — the honest answer for a controller that cannot tell.
	defaults DefaultsSource
	sessions SessionSource
}

// DefaultsSource supplies the configured label-policy defaults, so a workload's image state is read
// here exactly as the check engine read it when it wrote the check row. Satisfied by
// *imagecheck.Engine.
type DefaultsSource interface {
	Defaults() labels.Defaults
}

// SessionSource reports an agent's live hub session, which is what makes a stored capability report
// current rather than merely present. Satisfied by *hub.Hub.
type SessionSource interface {
	CurrentSessionID(agentID string) (string, bool)
}

// NewRunner returns a Runner for the given normalized job set.
func NewRunner(
	queries *db.Queries,
	refresher *Refresher,
	pruner *Pruner,
	auditor audit.Auditor,
	bus *eventbus.Bus,
	locks *LockManager,
	jobs []JobDefinition,
) *Runner {
	jobMap := make(map[string]JobDefinition, len(jobs))
	for idx := range jobs {
		jobMap[jobs[idx].Name] = jobs[idx]
	}

	return &Runner{
		queries:   queries,
		refresher: refresher,
		pruner:    pruner,
		auditor:   auditor,
		bus:       bus,
		locks:     locks,
		jobs:      jobMap,
	}
}

// SetComposeInputs wires what scheduled Compose refresh needs beyond this runner's tables.
//
// Separate from NewRunner because every caller that only runs Swarm refreshes, scans or prunes
// needs neither, and a constructor that demanded both would make those callers supply values they
// have no use for.
func (rn *Runner) SetComposeInputs(defaults DefaultsSource, sessions SessionSource) {
	rn.defaults = defaults
	rn.sessions = sessions
}

// ReleaseChecker is the release pass a scan run performs.
//
// It is deliberately its own interface rather than a method on Checker: Checker is what
// Refresher.Evaluate calls immediately before applying a mutation, and a tag list that hangs or
// fails must never be able to delay or alter that answer. Keeping the two apart means the coupling
// cannot be introduced later by accident — a refresh path cannot call what its interface does not
// have.
type ReleaseChecker interface {
	CheckReleases(ctx context.Context) (imagecheck.ReleaseSummary, error)
}

// SetReleaseChecker wires the release pass a scan-type job runs at the end of its run. Optional: a
// Runner without one still runs every scan, which is the part image status depends on.
func (rn *Runner) SetReleaseChecker(checker ReleaseChecker) {
	rn.releaseChecker = checker
}

// SetRegistryHosts supplies the configured registries[].host list used by the unmatched-host
// warning logged after each scan-type job run (images.md §9.10.1). Optional: a Runner with no
// hosts set simply skips the check.
func (rn *Runner) SetRegistryHosts(hosts []string) {
	rn.registryHosts = hosts
}

// Jobs returns the configured jobs, sorted by name.
func (rn *Runner) Jobs() []JobDefinition {
	result := make([]JobDefinition, 0, len(rn.jobs))
	for name := range rn.jobs {
		result = append(result, rn.jobs[name])
	}

	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })

	return result
}

// Job returns a single configured job definition.
func (rn *Runner) Job(name string) (JobDefinition, bool) {
	job, ok := rn.jobs[name]

	return job, ok
}

// RecoverOrphans marks any run left in "running" status (e.g. after a controller crash) as
// failed. Call once at startup, before the scheduler starts dispatching.
func (rn *Runner) RecoverOrphans(ctx context.Context) error {
	err := rn.queries.MarkOrphanedOpsRuns(ctx, time.Now().UTC())
	if err != nil {
		return fmt.Errorf("recover orphaned ops runs: %w", err)
	}

	return nil
}

// Run executes jobName once. It never queues: if a conflicting job type is already running, the
// attempt is recorded as a skipped run and ErrJobLocked is returned.
func (rn *Runner) Run(ctx context.Context, jobName string, opts RunOptions) (RunReport, error) {
	job, ok := rn.jobs[jobName]
	if !ok {
		return RunReport{}, fmt.Errorf("%w: %q", ErrUnknownJob, jobName)
	}

	runID := uuid.New().String()
	started := time.Now().UTC()

	release, holder, acquired := rn.locks.TryAcquire(job.Type, HolderInfo{
		RunID: runID, JobName: jobName, Trigger: string(opts.Trigger), Since: started,
	})
	if !acquired {
		return rn.recordSkippedRun(ctx, runID, &job, opts, started, holder)
	}

	defer release()

	effectiveDryRun := opts.DryRun || job.DryRun || job.Type == JobTypeScan

	if opts.Persist {
		err := rn.queries.InsertOpsRun(ctx, &db.InsertOpsRunParams{
			RunID: runID, JobName: jobName, JobType: string(job.Type),
			Trigger: string(opts.Trigger), Actor: opts.Actor,
			Status: statusRunning, DryRun: effectiveDryRun, StartedAt: started,
		})
		if err != nil {
			return RunReport{}, fmt.Errorf("insert ops run: %w", err)
		}
	}

	if rn.bus != nil {
		rn.bus.Publish(eventbus.Event{
			Type: eventbus.EventJobRunStarted,
			Payload: map[string]string{
				payloadJobName: jobName, payloadJobType: string(job.Type), payloadRunID: runID,
				payloadTrigger: string(opts.Trigger),
			},
		})
	}

	return rn.runTargets(ctx, runID, &job, opts, started, effectiveDryRun)
}

// RunAsync mirrors Run through job lookup, locking, and run-start bookkeeping (all synchronous
// and fast), but evaluates and applies targets in a background goroutine instead of blocking the
// caller. It exists for the HTTP trigger endpoint: a real (non-dry-run) request can respond with
// 202 Accepted immediately, and callers poll the persisted run report (opts.Persist must be true
// — an async run that isn't persisted would be unobservable once this call returns) for the final
// status. ctx is detached from the caller's cancellation (via context.WithoutCancel) before the
// goroutine starts so the run survives the HTTP request completing, while still carrying the
// caller's identity for per-target audit trigger/actor attribution.
func (rn *Runner) RunAsync(
	ctx context.Context,
	jobName string,
	opts RunOptions,
) (RunReport, error) {
	job, ok := rn.jobs[jobName]
	if !ok {
		return RunReport{}, fmt.Errorf("%w: %q", ErrUnknownJob, jobName)
	}

	runID := uuid.New().String()
	started := time.Now().UTC()

	release, holder, acquired := rn.locks.TryAcquire(job.Type, HolderInfo{
		RunID: runID, JobName: jobName, Trigger: string(opts.Trigger), Since: started,
	})
	if !acquired {
		return rn.recordSkippedRun(ctx, runID, &job, opts, started, holder)
	}

	effectiveDryRun := opts.DryRun || job.DryRun || job.Type == JobTypeScan

	if opts.Persist {
		err := rn.queries.InsertOpsRun(ctx, &db.InsertOpsRunParams{
			RunID: runID, JobName: jobName, JobType: string(job.Type),
			Trigger: string(opts.Trigger), Actor: opts.Actor,
			Status: statusRunning, DryRun: effectiveDryRun, StartedAt: started,
		})
		if err != nil {
			release()

			return RunReport{}, fmt.Errorf("insert ops run: %w", err)
		}
	}

	if rn.bus != nil {
		rn.bus.Publish(eventbus.Event{
			Type: eventbus.EventJobRunStarted,
			Payload: map[string]string{
				payloadJobName: jobName, payloadJobType: string(job.Type), payloadRunID: runID,
				payloadTrigger: string(opts.Trigger),
			},
		})
	}

	backgroundCtx := context.WithoutCancel(ctx)

	go func() {
		defer release()

		_, runErr := rn.runTargets(backgroundCtx, runID, &job, opts, started, effectiveDryRun)
		if runErr != nil {
			logger.L().Error("async maintenance job run failed",
				slog.String("job", jobName),
				slog.String("run_id", runID), slog.String("err", runErr.Error()))
		}
	}()

	return RunReport{
		RunID: runID, JobName: jobName, JobType: job.Type, Trigger: opts.Trigger, Actor: opts.Actor,
		Status: statusRunning, DryRun: effectiveDryRun, Started: started,
	}, nil
}

// PlanNodePrune previews a single node's prune outcome using the configured prune job's policy —
// the node-scoped sibling of the prune job's own dry run (maintenance.md §10.6; ui/maintenance.md
// "Node detail's Prune preview"). It never mutates and never accepts a protect override; it always
// runs even if the prune job is disabled, since enablement only gates scheduling. Returns
// ErrUnknownJob if no prune job is configured at all (JobsFromConfig always creates one today, but
// tests may construct a Runner without it).
func (rn *Runner) PlanNodePrune(ctx context.Context, nodeID string) (NodePrunePlan, error) {
	job, ok := rn.jobs[JobNamePrune]
	if !ok {
		return NodePrunePlan{}, fmt.Errorf("%w: %q", ErrUnknownJob, JobNamePrune)
	}

	node, err := rn.queries.GetNodeByID(ctx, nodeID)
	if err != nil {
		return NodePrunePlan{}, fmt.Errorf("get node %q: %w", nodeID, err)
	}

	agentStatus := rn.agentStatusByNodeAgentID(ctx)

	target := rn.evaluatePruneTarget(ctx, node, agentStatus, job.PrunePolicy, true, false)

	return NodePrunePlan{
		TargetResult: target,
		PrunePolicy:  NewPrunePolicySummary(job.PrunePolicy),
	}, nil
}

// RunNodePrune prunes one node now, on an operator's explicit request (ui/nodes.md "Run prune").
//
// It is the prune job's policy applied to a single target rather than a second kind of prune: the
// same evaluatePruneTarget the scheduled run uses, the same protect-label rules, the same
// TargetResult, and a row in the same ops_history under job_name `prune` with trigger `manual`. An
// operator looking at prune history sees one story, not two.
//
// It takes the prune job-type lock, so it excludes the scheduled prune job and is excluded by it —
// deliberately cluster-wide rather than per node. Two prunes on different nodes would not conflict
// on the daemon, but the lock is what stops a manual run and a scheduled one reporting overlapping
// outcomes for the same node; a per-node key is a possible follow-up. A conflict records a skipped
// run and returns ErrJobLocked, exactly as a job run does.
//
// An unreachable agent is refused before any of that: ErrAgentOffline, with no run recorded. A
// scheduled run reports the same node as a failed target because it is sweeping a set and must
// account for every member; a request naming one node has an operator waiting for an answer about
// that node, and "the agent is not there" is that answer, not a failure to record.
func (rn *Runner) RunNodePrune(
	ctx context.Context,
	nodeID string,
	opts RunOptions,
) (RunReport, error) {
	job, ok := rn.jobs[JobNamePrune]
	if !ok {
		return RunReport{}, fmt.Errorf("%w: %q", ErrUnknownJob, JobNamePrune)
	}

	node, err := rn.queries.GetNodeByID(ctx, nodeID)
	if err != nil {
		return RunReport{}, fmt.Errorf("get node %q: %w", nodeID, err)
	}

	// Read with its error, unlike the sweep: a sweep that cannot read agent status degrades to
	// reporting its targets as failed, while here the answer would be a definite "the agent is
	// offline" about a node nobody actually checked.
	agentStatus, err := rn.agentStatuses(ctx)
	if err != nil {
		return RunReport{}, err
	}

	if !node.AgentID.Valid || agentStatus[node.AgentID.String] != agentStatusOnline {
		return RunReport{}, ErrAgentOffline
	}

	effectiveDryRun := opts.DryRun || job.DryRun

	runID := uuid.New().String()
	started := time.Now().UTC()

	release, holder, acquired := rn.locks.TryAcquire(job.Type, HolderInfo{
		RunID: runID, JobName: job.Name, Trigger: string(opts.Trigger), Since: started,
	})
	if !acquired {
		return rn.recordSkippedRun(ctx, runID, &job, opts, started, holder)
	}

	err = rn.queries.InsertOpsRun(ctx, &db.InsertOpsRunParams{
		RunID: runID, JobName: job.Name, JobType: string(job.Type),
		Trigger: string(opts.Trigger), Actor: opts.Actor,
		Status: statusRunning, DryRun: effectiveDryRun, StartedAt: started,
	})
	if err != nil {
		release()

		return RunReport{}, fmt.Errorf("insert ops run: %w", err)
	}

	if rn.bus != nil {
		rn.bus.Publish(eventbus.Event{
			Type: eventbus.EventJobRunStarted,
			Payload: map[string]string{
				payloadJobName: job.Name, payloadJobType: string(job.Type), payloadRunID: runID,
				payloadTrigger: string(opts.Trigger),
			},
		})
	}

	// Detached from the caller's cancellation for the same reason RunAsync detaches: the prune is
	// dispatched and the run row is open, and a client that closes its connection must not leave
	// either half-done. The identity travels with it, so the per-target audit event still names who
	// asked.
	backgroundCtx := context.WithoutCancel(ctx)

	go func() {
		defer release()

		rn.runNodePruneTarget(
			backgroundCtx, runID, &job, node, agentStatus, opts, started, effectiveDryRun,
		)
	}()

	return RunReport{
		RunID:   runID,
		JobName: job.Name,
		JobType: job.Type,
		Trigger: opts.Trigger,
		Actor:   opts.Actor,
		Status:  statusRunning,
		DryRun:  effectiveDryRun,
		Started: started,
	}, nil
}

// runNodePruneTarget is the body of a node prune once the lock is held and the run row is open. It
// mirrors runTargets' terminal bookkeeping — finish the row, audit the run, record an override if
// one was used, publish the completion — over a target set of exactly one.
func (rn *Runner) runNodePruneTarget(
	ctx context.Context,
	runID string,
	job *JobDefinition,
	node *db.Node,
	agentStatus map[string]string,
	opts RunOptions,
	started time.Time,
	effectiveDryRun bool,
) {
	// The prune dispatch reads the run id back out of ctx in dispatcher.Run, so its audit event
	// links to this run — the same way an in-run dispatch does.
	ctx = audit.ContextWithRunID(ctx, runID)

	// Only a manual trigger may drop runhold.prune.protect, the same gate runTargets applies.
	override := opts.Override && opts.Trigger == audit.TriggerManual

	target := rn.evaluatePruneTarget(
		ctx, node, agentStatus, job.PrunePolicy, effectiveDryRun, override,
	)

	summary := RunSummary{Scanned: 1}

	switch target.Result {
	case pruneResultPruned, pruneResultWouldPrune:
		summary.Updated++
	case resultSkipped:
		summary.Skipped++
	case resultFailed:
		summary.Failed++
	}

	status := runStatus(summary)
	ended := time.Now().UTC()

	finishErr := rn.finishRun(ctx, runID, status, ended, summary, []TargetResult{target})
	if finishErr != nil {
		logger.L().Error("finish node prune run",
			slog.String("run_id", runID), slog.String("err", finishErr.Error()))
	}

	rn.recordRunAudit(ctx, runID, job.Name, opts, started, ended, status, effectiveDryRun, summary)

	if override {
		rn.recordProtectOverrideAudit(ctx, runID, job.Name, opts, started, ended)
	}

	if rn.bus != nil {
		policy := NewPrunePolicySummary(job.PrunePolicy)
		rn.bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: &RunReport{
			RunID: runID, JobName: job.Name, JobType: job.Type, Trigger: opts.Trigger,
			Actor: opts.Actor, Status: status, DryRun: effectiveDryRun,
			Started: started, Ended: ended,
			Summary: summary, Targets: []TargetResult{target}, Notify: job.Notify,
			PrunePolicy: &policy,
		}})
	}
}

// runTargets discovers and evaluates a job's targets, persists and audits the terminal outcome,
// and publishes the completion event. Shared by Run (called inline) and RunAsync (called from a
// background goroutine) once the lock is held and the running row is started.
func (rn *Runner) runTargets(
	ctx context.Context,
	runID string,
	job *JobDefinition,
	opts RunOptions,
	started time.Time,
	effectiveDryRun bool,
) (RunReport, error) {
	var (
		results []TargetResult
		summary RunSummary
	)

	// Dispatches triggered by this run (per-node prune, in-run digest-refresh) read the run id
	// back out of ctx in dispatcher.Run so their audit events link to this run without threading
	// runID through every discover/evaluate call.
	ctx = audit.ContextWithRunID(ctx, runID)

	// Deferred (closure, not a bound call) so they fire last — after every statement below,
	// including the persist/audit/publish bookkeeping further down — and read ctx's value at
	// that point rather than its value here, since ctx was just reassigned above.
	defer func() { rn.warnUnmatchedIfScan(ctx, job) }()
	defer func() { rn.publishStaleImageChecksIfScan(ctx, job) }()
	defer func() { rn.checkReleasesIfScan(ctx, job) }()

	// Scheduled prune never overrides runhold.prune.protect (labels.md); only a manual trigger of
	// the prune job itself may request it.
	effectiveOverride := opts.Override && job.Type == JobTypePrune &&
		opts.Trigger == audit.TriggerManual

	if job.Type == JobTypePrune {
		nodes, err := rn.discoverPruneTargets(ctx, job)
		if err != nil {
			return rn.failRun(ctx, runID, job, opts, started,
				fmt.Errorf("discover targets for job %q: %w", job.Name, err))
		}

		results, summary = rn.evaluatePruneTargets(
			ctx,
			job,
			nodes,
			effectiveDryRun,
			effectiveOverride,
		)
	} else {
		var err error

		results, summary, err = rn.evaluateRefreshTargets(ctx, job, effectiveDryRun, opts.Actor)
		if err != nil {
			return rn.failRun(ctx, runID, job, opts, started,
				fmt.Errorf("discover targets for job %q: %w", job.Name, err))
		}
	}

	status := runStatus(summary)
	ended := time.Now().UTC()

	var finishErr error

	if opts.Persist {
		finishErr = rn.finishRun(ctx, runID, status, ended, summary, results)
		if finishErr != nil {
			logger.L().
				Error("finish ops run", slog.String("run_id", runID), slog.String("err", finishErr.Error()))
		}
	}

	rn.recordRunAudit(ctx, runID, job.Name, opts, started, ended, status, effectiveDryRun, summary)

	if effectiveOverride {
		rn.recordProtectOverrideAudit(ctx, runID, job.Name, opts, started, ended)
	}

	report := RunReport{
		RunID:   runID,
		JobName: job.Name,
		JobType: job.Type,
		Trigger: opts.Trigger,
		Actor:   opts.Actor,
		Status:  status,
		DryRun:  effectiveDryRun,
		Started: started,
		Ended:   ended,
		Summary: summary,
		Targets: results,
		Notify:  job.Notify,
	}

	if job.Type == JobTypePrune {
		policy := NewPrunePolicySummary(job.PrunePolicy)
		report.PrunePolicy = &policy
	}

	if rn.bus != nil {
		rn.bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: &report})
	}

	if finishErr != nil {
		return report, fmt.Errorf(
			"job %q completed with status %s but the durable run report was not persisted: %w",
			job.Name,
			status,
			finishErr,
		)
	}

	return report, nil
}

// warnUnmatchedIfScan runs the unmatched-registry-host check (images.md §9.10.1) at the terminal
// point of every scan-type run attempt. Both call sites — a deferred call in runTargets and
// another in recordSkippedRun — fire only after that function's own terminal bookkeeping
// (finishRun, audit, job.run_completed) has already run, never before it. runTargets' defer
// covers both the success path and target-discovery failure (failRun, its only caller, does not
// call this itself — runTargets' defer already covers everything failRun returns through);
// recordSkippedRun covers a run blocked entirely by job-type lock contention. Together every
// terminal outcome of a scan-type run attempt is covered exactly once, and each fires after
// whatever that attempt actually did (or didn't) do, on inventory no older than that outcome.
//
// The check runs on a context detached from the caller's cancellation (context.WithoutCancel):
// for the manual HTTP trigger, ctx is the request context, and a client disconnect must not also
// cancel this diagnostic check, which reads its own local, unrelated inventory rather than
// anything the caller's request is waiting on.
func (rn *Runner) warnUnmatchedIfScan(ctx context.Context, job *JobDefinition) {
	if job.Type != JobTypeScan {
		return
	}

	imagecheck.WarnUnmatchedRegistryHosts(context.WithoutCancel(ctx), rn.queries, rn.registryHosts)
}

// checkReleasesIfScan runs the release pass once per scan run, after the run's own digest work.
//
// Once per run, not once per target: the tag list a release check reads is per repository, and
// running it per target would ask the same registry the same question once for every workload that
// happens to share an image. The context is detached (context.WithoutCancel) for the same reason
// as warnUnmatchedIfScan — a disconnecting HTTP client must not cancel work the run already
// committed to.
//
// A failure is logged and nothing more. Release detection is informational: a scan run that
// checked every digest did its job, and reporting it as failed because a registry would not list
// tags would misdescribe what happened.
func (rn *Runner) checkReleasesIfScan(ctx context.Context, job *JobDefinition) {
	if job.Type != JobTypeScan || rn.releaseChecker == nil {
		return
	}

	summary, err := rn.releaseChecker.CheckReleases(context.WithoutCancel(ctx))
	if err != nil {
		logger.L().Warn("release check for scan run failed",
			slog.String("job", job.Name),
			slog.String("err", err.Error()))

		return
	}

	logger.L().Info("release check complete",
		slog.String("job", job.Name),
		slog.Int("checked", summary.Checked),
		slog.Int("majorAvailable", summary.MajorAvailable))
}

// publishStaleImageChecksIfScan publishes image_check.stale (images.md §9.10.4) once a scan-type
// run has actually been attempted — called only from runTargets, unlike warnUnmatchedIfScan, and
// deliberately not from recordSkippedRun: staleness reflects image_checks state a lock-skipped
// attempt never touched, and evaluating it there risks reporting staleness a moment before a scan
// genuinely in flight resolves it. The context is detached (context.WithoutCancel) for the same
// reason as warnUnmatchedIfScan — see that method's doc comment.
// job.StaleAfter <= 0 (maintenance.image_scan.stale_after: 0) disables the check.
func (rn *Runner) publishStaleImageChecksIfScan(ctx context.Context, job *JobDefinition) {
	if job.Type != JobTypeScan {
		return
	}

	imagecheck.PublishStaleImageChecks(
		context.WithoutCancel(ctx), rn.queries, rn.bus, job.StaleAfter,
	)
}

// failRun handles a run that could not proceed past target discovery: the persisted row (if any)
// is finished as failed, a failure audit event is recorded, and job.run_completed is published
// with status=failed, so a discovery error never leaves a durable row stuck at status=running.
func (rn *Runner) failRun(
	ctx context.Context,
	runID string,
	job *JobDefinition,
	opts RunOptions,
	started time.Time,
	runErr error,
) (RunReport, error) {
	// No warnUnmatchedIfScan/publishStaleImageChecksIfScan calls here: failRun's only caller is
	// runTargets, whose own deferred calls already fire after this function returns — calling
	// them here too would just repeat the same inventory reads and events for no benefit.
	ended := time.Now().UTC()

	if opts.Persist {
		finErr := rn.finishRun(ctx, runID, statusFailed, ended, RunSummary{}, nil)
		if finErr != nil {
			logger.L().
				Error("finish failed ops run", slog.String("run_id", runID), slog.String("err", finErr.Error()))
		}
	}

	if rn.auditor != nil {
		auditErr := rn.auditor.Record(ctx, &audit.Event{
			RunID: runID, Trigger: opts.Trigger, Actor: opts.Actor, TargetType: audit.TargetJob,
			TargetID: job.Name, TargetName: job.Name, Action: auditActionJobRun,
			Result: audit.ResultFailure, ErrorDetails: runErr.Error(),
			StartedAt: started, EndedAt: ended,
		})
		if auditErr != nil {
			logger.L().
				Warn("record job run failure audit", slog.String("job", job.Name), slog.String("err", auditErr.Error()))
		}
	}

	report := RunReport{
		RunID:   runID,
		JobName: job.Name,
		JobType: job.Type,
		Trigger: opts.Trigger,
		Actor:   opts.Actor,
		Status:  statusFailed,
		Started: started,
		Ended:   ended,
		// Discovery failed before any target was evaluated, so Summary has no per-target failure to
		// report; Failed: 1 signals "the run itself failed" to internal/notify's classifier, which
		// keys off Summary.Failed rather than a separately exported Status constant.
		Summary: RunSummary{Failed: 1},
		Notify:  job.Notify,
	}

	if rn.bus != nil {
		rn.bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: &report})
	}

	return report, runErr
}

func runStatus(summary RunSummary) string {
	switch {
	case summary.Failed > 0 && summary.Updated == 0 && summary.Skipped == 0:
		return statusFailed
	case summary.Failed > 0:
		return statusPartial
	default:
		return statusCompleted
	}
}

func (rn *Runner) finishRun(
	ctx context.Context,
	runID, status string,
	ended time.Time,
	summary RunSummary,
	results []TargetResult,
) error {
	summaryJSON, err := json.Marshal(summary)
	if err != nil {
		logger.L().
			Warn("marshal run summary", slog.String("run_id", runID), slog.String("err", err.Error()))
	}

	detailJSON, err := json.Marshal(results)
	if err != nil {
		logger.L().
			Warn("marshal run detail", slog.String("run_id", runID), slog.String("err", err.Error()))
	}

	finErr := rn.queries.FinishOpsRun(ctx, &db.FinishOpsRunParams{
		RunID: runID, Status: status, EndedAt: ended,
		SummaryJSON: string(summaryJSON), DetailJSON: string(detailJSON),
	})
	if finErr != nil {
		return fmt.Errorf("finish ops run %s: %w", runID, finErr)
	}

	return nil
}

func (rn *Runner) recordSkippedRun(
	ctx context.Context,
	runID string,
	job *JobDefinition,
	opts RunOptions,
	started time.Time,
	holder HolderInfo,
) (RunReport, error) {
	// Deferred so it fires last, after this function's own terminal bookkeeping (finishRun,
	// recordSkipAudit) below rather than before it. publishStaleImageChecksIfScan is deliberately
	// not called here: unlike the unmatched-host warning, staleness reflects image_checks state
	// that this skipped attempt never touched — and worse, another scan may be actively updating
	// that state concurrently, so evaluating it here could report staleness a moment before the
	// real scan in flight resolves it. Staleness is evaluated only after an attempt actually runs.
	defer func() { rn.warnUnmatchedIfScan(ctx, job) }()

	reason := fmt.Sprintf(
		"skipped: a %s job run (%s, trigger=%s) is already active",
		job.Type, holder.RunID, holder.Trigger,
	)
	ended := time.Now().UTC()
	effectiveDryRun := opts.DryRun || job.DryRun || job.Type == JobTypeScan

	if opts.Persist {
		err := rn.queries.InsertOpsRun(ctx, &db.InsertOpsRunParams{
			RunID: runID, JobName: job.Name, JobType: string(job.Type),
			Trigger: string(opts.Trigger), Actor: opts.Actor,
			Status: statusSkipped, DryRun: effectiveDryRun, StartedAt: started,
		})
		if err != nil {
			logger.L().
				Warn("insert skipped ops run", slog.String("run_id", runID), slog.String("err", err.Error()))
		} else {
			// Skipped runs never evaluate targets, so the reason has nowhere else to live in the
			// persisted row; record it as a single synthetic detail entry (data-model.md §10.11).
			detail := []TargetResult{{Result: resultSkipped, Detail: reason}}

			finErr := rn.finishRun(ctx, runID, statusSkipped, ended, RunSummary{}, detail)
			if finErr != nil {
				logger.L().
					Warn("finish skipped ops run", slog.String("run_id", runID), slog.String("err", finErr.Error()))
			}
		}
	}

	rn.recordSkipAudit(ctx, runID, job.Name, opts, started, ended, reason)

	report := RunReport{
		RunID:      runID,
		JobName:    job.Name,
		JobType:    job.Type,
		Trigger:    opts.Trigger,
		Actor:      opts.Actor,
		Status:     statusSkipped,
		DryRun:     effectiveDryRun,
		Started:    started,
		Ended:      ended,
		SkipReason: reason,
		Notify:     job.Notify,
	}

	if rn.bus != nil {
		rn.bus.Publish(eventbus.Event{Type: eventbus.EventJobRunSkipped, Payload: &report})
	}

	return report, ErrJobLocked
}

func (rn *Runner) recordRunAudit(
	ctx context.Context,
	runID, jobName string,
	opts RunOptions,
	started, ended time.Time,
	status string,
	dryRun bool,
	summary RunSummary,
) {
	if rn.auditor == nil {
		return
	}

	action := auditActionJobRun
	if dryRun {
		action = "job.dry_run"
	}

	result := audit.ResultSuccess

	switch status {
	case statusFailed:
		result = audit.ResultFailure
	case statusPartial:
		result = audit.ResultPartial
	}

	summaryJSON, marshalErr := json.Marshal(summary)
	if marshalErr != nil {
		logger.L().Warn("marshal run summary for audit",
			slog.String("job", jobName), slog.String("err", marshalErr.Error()))
	}

	err := rn.auditor.Record(ctx, &audit.Event{
		RunID:      runID,
		Trigger:    opts.Trigger,
		Actor:      opts.Actor,
		TargetType: audit.TargetJob,
		TargetID:   jobName,
		TargetName: jobName,
		Action:     action,
		PrevState:  string(summaryJSON),
		Result:     result,
		StartedAt:  started,
		EndedAt:    ended,
	})
	if err != nil {
		logger.L().
			Warn("record job run audit", slog.String("job", jobName), slog.String("err", err.Error()))
	}
}

// recordProtectOverrideAudit records the prune.protect_override event required whenever a manual
// prune run drops runhold.prune.protect enforcement (labels.md), alongside the run's own
// job.run/job.dry_run event from recordRunAudit.
func (rn *Runner) recordProtectOverrideAudit(
	ctx context.Context,
	runID, jobName string,
	opts RunOptions,
	started, ended time.Time,
) {
	if rn.auditor == nil {
		return
	}

	err := rn.auditor.Record(ctx, &audit.Event{
		RunID:      runID,
		Trigger:    opts.Trigger,
		Actor:      opts.Actor,
		TargetType: audit.TargetJob,
		TargetID:   jobName,
		TargetName: jobName,
		Action:     protectoverride.Action,
		Result:     audit.ResultSuccess,
		StartedAt:  started,
		EndedAt:    ended,
	})
	if err != nil {
		logger.L().Warn("record prune protect override audit",
			slog.String("job", jobName), slog.String("err", err.Error()))
	}
}

func (rn *Runner) recordSkipAudit(
	ctx context.Context,
	runID, jobName string,
	opts RunOptions,
	started, ended time.Time,
	reason string,
) {
	if rn.auditor == nil {
		return
	}

	err := rn.auditor.Record(ctx, &audit.Event{
		RunID:        runID,
		Trigger:      opts.Trigger,
		Actor:        opts.Actor,
		TargetType:   audit.TargetJob,
		TargetID:     jobName,
		TargetName:   jobName,
		Action:       "job.skip",
		Result:       audit.ResultSuccess,
		ErrorDetails: reason,
		StartedAt:    started,
		EndedAt:      ended,
	})
	if err != nil {
		logger.L().
			Warn("record job skip audit", slog.String("job", jobName), slog.String("err", err.Error()))
	}
}

// discoverTargets lists the services a job should evaluate. Scan jobs have no target selector and
// check every service; digest-refresh jobs apply the configured include/exclude label filters
// (empty filters match every service — scheduled digest refresh is opt-out, not opt-in, by
// default; see the eligibility-default decision recorded in docs/features/open-questions.md).
func (rn *Runner) discoverTargets(ctx context.Context, job *JobDefinition) ([]db.Service, error) {
	all, err := rn.queries.ListServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}

	return filterDigestRefreshTargets(all, job), nil
}

// filterDigestRefreshTargets is discoverTargets' filtering step, factored out so
// ResolveJobTargets (targets.go) can reuse it against a services snapshot it already fetched
// once for every job, instead of each job re-querying ListServices.
func filterDigestRefreshTargets(all []db.Service, job *JobDefinition) []db.Service {
	if job.Type != JobTypeDigestRefresh {
		return all
	}

	sel := job.Targets.SwarmServices
	if len(sel.IncludeLabels) == 0 && len(sel.ExcludeLabels) == 0 {
		return all
	}

	filtered := make([]db.Service, 0, len(all))

	for idx := range all {
		if matchesLabels(parseServiceLabels(&all[idx]), sel.IncludeLabels, sel.ExcludeLabels) {
			filtered = append(filtered, all[idx])
		}
	}

	return filtered
}

// discoverPruneTargets lists the nodes a prune job should evaluate: every node when
// job.PruneTargets resolves to "all" (the default), otherwise only the explicitly configured node
// IDs (maintenance.md §10.5). The resolved set is further narrowed by IncludeLabels/ExcludeLabels
// node-label matching (maintenance.md §10.8) so different node classes can be targeted
// independently of the explicit ID list.
func (rn *Runner) discoverPruneTargets(ctx context.Context, job *JobDefinition) ([]db.Node, error) {
	all, err := rn.queries.ListNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}

	return filterPruneTargets(all, job), nil
}

// filterPruneTargets is discoverPruneTargets' filtering step, factored out so ResolveJobTargets
// (targets.go) can reuse it against a nodes snapshot it already fetched once for every job.
func filterPruneTargets(all []db.Node, job *JobDefinition) []db.Node {
	byID := all

	if !job.PruneTargets.IsAll() {
		selected := make(map[string]bool, len(job.PruneTargets.Nodes))
		for _, nodeID := range job.PruneTargets.Nodes {
			selected[nodeID] = true
		}

		byID = make([]db.Node, 0, len(all))

		for idx := range all {
			if selected[all[idx].NodeID] {
				byID = append(byID, all[idx])
			}
		}
	}

	include := job.PruneTargets.IncludeLabels

	exclude := job.PruneTargets.ExcludeLabels
	if len(include) == 0 && len(exclude) == 0 {
		return byID
	}

	filtered := make([]db.Node, 0, len(byID))

	for idx := range byID {
		if matchesLabels(parseNodeLabels(&byID[idx]), include, exclude) {
			filtered = append(filtered, byID[idx])
		}
	}

	return filtered
}

// agentStatusByNodeAgentID returns a map of agentID → status, used to skip prune targets whose
// agent cannot currently reach its local Docker daemon (edge-cases.md §15.12).
func (rn *Runner) agentStatusByNodeAgentID(ctx context.Context) map[string]string {
	statusMap, err := rn.agentStatuses(ctx)
	if err != nil {
		logger.L().Warn("list agents for prune target evaluation", slog.String("err", err.Error()))

		return nil
	}

	return statusMap
}

// agentStatuses is agentStatusByNodeAgentID for a caller that must not read a failed lookup as an
// answer. A sweep degrades to reporting its targets as failed, which is honest for a set it was
// asked to visit; a single-node request would instead have to state that this node's agent is
// offline, which is a claim about the node rather than about the lookup.
func (rn *Runner) agentStatuses(ctx context.Context) (map[string]string, error) {
	agents, err := rn.queries.ListAgents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}

	statusMap := make(map[string]string, len(agents))

	for idx := range agents {
		statusMap[agents[idx].AgentID] = agents[idx].Status
	}

	return statusMap, nil
}

func (rn *Runner) evaluatePruneTargets(
	ctx context.Context,
	job *JobDefinition,
	nodes []db.Node,
	dryRun, override bool,
) ([]TargetResult, RunSummary) {
	limit := job.Concurrency
	if limit < 1 {
		limit = defaultConcurrency
	}

	agentStatus := rn.agentStatusByNodeAgentID(ctx)

	var (
		resultsMu sync.Mutex
		results   = make([]TargetResult, 0, len(nodes))
		summary   RunSummary
	)

	grp, gctx := errgroup.WithContext(ctx)
	grp.SetLimit(limit)

	for idx := range nodes {
		node := &nodes[idx]

		grp.Go(func() error {
			target := rn.evaluatePruneTarget(
				gctx,
				node,
				agentStatus,
				job.PrunePolicy,
				dryRun,
				override,
			)

			resultsMu.Lock()
			defer resultsMu.Unlock()

			results = append(results, target)
			summary.Scanned++

			switch target.Result {
			case pruneResultPruned, pruneResultWouldPrune:
				summary.Updated++
			case resultSkipped:
				summary.Skipped++
			case resultFailed:
				summary.Failed++
			}

			return nil
		})
	}

	_ = grp.Wait()

	sort.Slice(results, func(i, j int) bool { return results[i].Service < results[j].Service })

	return results, summary
}

func (rn *Runner) evaluatePruneTarget(
	ctx context.Context,
	node *db.Node,
	agentStatus map[string]string,
	policy config.PrunePolicyConfig,
	dryRun, override bool,
) TargetResult {
	start := time.Now()

	// A node whose agent cannot be reached never "succeeds" at pruning — it must be reported as
	// failed, not silently skipped, so a run is never marked completed while nodes went unpruned
	// for connectivity reasons (edge-cases.md §15.12: never pretend an action succeeded when the
	// agent is unreachable).
	if !node.AgentID.Valid {
		return pruneTargetResult(node, resultFailed, "no agent enrolled for node", start)
	}

	if agentStatus[node.AgentID.String] != agentStatusOnline {
		return pruneTargetResult(node, resultFailed, "agent offline", start)
	}

	// Same guard as digest refresh: a node whose last prune outcome was never resolved is passed
	// over with the reason, rather than dispatched a second prune and reported as a failure. A dry
	// run is exempt — it removes nothing, and a preview of what a prune would do is what an
	// operator needs in order to decide whether to acknowledge the block.
	reason, blocked := "", false
	if !dryRun {
		reason, blocked = rn.quarantineReason(ctx, string(audit.TargetNode), node.NodeID)
	}

	if blocked {
		return pruneTargetResult(node, resultSkipped, quarantineSkipDetail(reason), start)
	}

	return rn.pruner.Prune(ctx, node, policy, dryRun, override)
}

// pruneTargetResult is a prune line that never reached the node.
func pruneTargetResult(node *db.Node, result, detail string, start time.Time) TargetResult {
	line := newTargetResult(NodeTarget(node), "")
	line.Node = node.NodeID
	line.Result = result
	line.Detail = detail
	line.DurationMS = time.Since(start).Milliseconds()

	return line
}

func parseServiceLabels(svc *db.Service) map[string]string {
	if !svc.Labels.Valid || svc.Labels.String == "" {
		return nil
	}

	var lbls map[string]string

	_ = json.Unmarshal([]byte(svc.Labels.String), &lbls)

	return lbls
}

func parseNodeLabels(node *db.Node) map[string]string {
	if !node.Labels.Valid || node.Labels.String == "" {
		return nil
	}

	var lbls map[string]string

	_ = json.Unmarshal([]byte(node.Labels.String), &lbls)

	return lbls
}

// evaluateRefreshTargets runs both halves of a digest-refresh job and merges what they report.
//
// Which halves run is the job's own configuration: a Compose-only deployment enables one, a Swarm
// one the other, and a mixed fleet both. A scan job has no target selectors at all and evaluates
// every service, which is why it is not gated here.
func (rn *Runner) evaluateRefreshTargets(
	ctx context.Context,
	job *JobDefinition,
	dryRun bool,
	actor string,
) ([]TargetResult, RunSummary, error) {
	var (
		results []TargetResult
		summary RunSummary
	)

	if job.Type != JobTypeDigestRefresh || job.Targets.SwarmServices.Enabled {
		services, err := rn.discoverTargets(ctx, job)
		if err != nil {
			return nil, RunSummary{}, err
		}

		results, summary = rn.evaluateTargets(ctx, job, services, dryRun, actor)
	}

	if job.Type != JobTypeDigestRefresh || !job.Targets.ComposeContainers.Enabled {
		return results, summary, nil
	}

	composeResults, composeSummary, err := rn.evaluateComposeTargets(ctx, job, dryRun, actor)
	if err != nil {
		return nil, RunSummary{}, err
	}

	merged := make([]TargetResult, 0, len(results)+len(composeResults))
	merged = append(merged, results...)
	merged = append(merged, composeResults...)
	results = merged

	summary.Scanned += composeSummary.Scanned
	summary.Updated += composeSummary.Updated
	summary.Skipped += composeSummary.Skipped
	summary.Failed += composeSummary.Failed

	return results, summary, nil
}

func (rn *Runner) evaluateTargets(
	ctx context.Context,
	job *JobDefinition,
	targets []db.Service,
	dryRun bool,
	actor string,
) ([]TargetResult, RunSummary) {
	limit := job.Concurrency
	if limit < 1 {
		limit = defaultConcurrency
	}

	var (
		resultsMu sync.Mutex
		results   = make([]TargetResult, 0, len(targets))
		summary   RunSummary
	)

	grp, gctx := errgroup.WithContext(ctx)
	grp.SetLimit(limit)

	for idx := range targets {
		svc := &targets[idx]

		grp.Go(func() error {
			target := rn.evaluateTarget(gctx, svc, dryRun, actor)

			resultsMu.Lock()
			defer resultsMu.Unlock()

			results = append(results, target)
			summary.Scanned++

			switch target.Result {
			case resultUpdated, resultWouldRefresh:
				summary.Updated++
			case resultSkipped:
				summary.Skipped++
			case resultFailed:
				summary.Failed++
			}

			return nil
		})
	}

	_ = grp.Wait()

	sort.Slice(results, func(i, j int) bool { return results[i].Service < results[j].Service })

	return results, summary
}

// newTargetResult opens a report line for one target, in both spellings of its identity.
//
// The legacy pair keeps exactly what it holds today for the two kinds that already appear in run
// reports: a service line carries its service ID and name, and a prune line has always carried the
// node's ID and hostname in the same two fields. Only a Compose target leaves them empty, because
// it has neither -- and a client that resolved a project ID as a Swarm service would be acting on
// something Runhold made up.
func newTargetResult(target TargetRef, imageRef string) TargetResult {
	result := TargetResult{
		TargetType: string(target.Type),
		TargetID:   target.ID,
		TargetName: target.Name,
		Image:      imageRef,
	}

	if target.Type != audit.TargetComposeService {
		result.ServiceID = target.ID
		result.Service = target.Name
	}

	return result
}

func (rn *Runner) evaluateTarget(
	ctx context.Context,
	svc *db.Service,
	dryRun bool,
	actor string,
) TargetResult {
	start := time.Now()

	target := newTargetResult(ServiceTarget(svc), svc.ImageRef)
	if svc.AgentID.Valid {
		target.Node = svc.AgentID.String
	}

	if svc.ImageDigest.Valid {
		target.OldDigest = svc.ImageDigest.String
	}

	if !svc.AgentID.Valid {
		target.Result = resultSkipped
		target.Detail = "agent offline"
		target.DurationMS = time.Since(start).Milliseconds()

		return target
	}

	// A quarantined target's last mutation may still be running on the node, so the next cron tick
	// must not fire a second one alongside it. Consulted here, during target resolution, rather
	// than left to the dispatcher's lease: a scheduled run reports the target as skipped with the
	// reason, which is what an operator needs to see in the run report.
	if reason, blocked := rn.quarantineReason(
		ctx,
		string(audit.TargetService),
		svc.ServiceID,
	); blocked {
		target.Result = resultSkipped
		target.Detail = quarantineSkipDetail(reason)
		target.DurationMS = time.Since(start).Milliseconds()

		return target
	}

	eval, err := rn.refresher.Evaluate(ctx, svc, false)
	if err != nil {
		target.Result = resultFailed
		target.Detail = err.Error()
		target.DurationMS = time.Since(start).Milliseconds()

		return target
	}

	switch eval.Class {
	case ClassEligible:
		target.NewDigest = eval.Check.RemoteDigest

		if dryRun {
			target.Result = resultWouldRefresh
			target.Detail = "would refresh to new digest"
		} else {
			rn.applyEligibleTarget(ctx, svc, &eval, actor, &target)
		}
	case ClassNoRemoteDigest:
		target.Result = resultFailed
		target.Detail = "registry unreachable; cannot resolve remote digest"
	case ClassRegistryFailure:
		target.Result = resultFailed
		target.Detail = registryFailureDetail(eval.Check.UpdateState, eval.Check.Reason)
	case ClassPolicyBlocked:
		target.Result = resultSkipped
		target.Detail = "skipped: " + policyBlockedDetail(eval.Check.UpdateState)
	case ClassDigestOnlyPinned:
		target.Result = resultSkipped
		target.Detail = "skipped: pinned digest"
	case ClassNotEligible:
		target.Result = resultSkipped
		target.Detail = "up to date"
	}

	target.DurationMS = time.Since(start).Milliseconds()

	return target
}

// applyEligibleTarget dispatches the digest refresh for a ClassEligible, non-dry-run target and
// fills in the outcome. Split out of evaluateTarget to keep that function's classification switch
// flat (the apply path has its own dispatch-error / action-failure / success branching).
func (rn *Runner) applyEligibleTarget(
	ctx context.Context,
	svc *db.Service,
	eval *Evaluation,
	actor string,
	target *TargetResult,
) {
	applyResult, applyErr := rn.refresher.Apply(ctx, svc, eval, actor)

	switch {
	case errors.Is(applyErr, dispatcher.ErrTargetBusy),
		errors.Is(applyErr, dispatcher.ErrTargetQuarantined):
		// The target became blocked between resolution and dispatch (a manual action won the lease,
		// or an outcome settled as indeterminate in between). Nothing was dispatched, so this is a
		// skip, not a failure — reporting it as failed would page someone over a working guard.
		target.Result = resultSkipped
		target.Detail = "skipped: " + applyErr.Error()
	case NeedsAttention(applyResult.Outcome):
		// A partial or timed-out refresh counts as failed here, and deliberately so: the summary's
		// buckets answer "did this run need someone", and both of those do. The outcome itself is
		// on the history row, where the difference between a mixed result and an unknown one is
		// preserved.
		//
		// Ahead of the generic error branch, because an agent timeout arrives as both — an error
		// and an unresolved outcome — and the error's own text ("agent action timed out") is the
		// one thing that does not say what an operator needs to know about it.
		target.Result = resultFailed
		target.Detail = attentionDetail(&applyResult, applyErr)
	case applyResult.Outcome == OutcomeSkipped:
		// Nothing to do, for one of two very different reasons — and the report has to say which.
		// "Already current" and "the agent refused to run it" are both skips, but only the first
		// means the deployed digest is what the tag resolves to; saying that of a refusal would
		// describe a workload that may be arbitrarily stale as up to date.
		target.Result = resultSkipped
		target.Detail = skipDetail(&applyResult)
	case applyErr != nil:
		// Unreachable today: every error Apply returns maps to an outcome the branches above
		// classify. Kept so that a future mapping which leaves an error unclassified cannot have
		// it fall through to the success branch below.
		target.Result = resultFailed
		target.Detail = applyErr.Error()
	default:
		target.Result = resultUpdated
		target.NewDigest = applyResult.NewDigest
		target.Detail = "refreshed to new digest"
	}
}

// skipDetail says why a dispatched refresh did nothing.
//
// A refusal carries its own reason from the agent — a closed vocabulary value plus a sentence
// built from validated facts — and that reason is the whole content of the report line: an
// operator reading "skipped" needs to know whether the workload is current or whether Runhold
// declined to touch it.
func skipDetail(result *ApplyResult) string {
	return composeSkipDetail(result.Result.ComposeRefresh)
}

// composeSkipDetail says why a dispatched Compose refresh did nothing, from the agent's own closed
// vocabulary.
//
// One implementation for both the manual endpoint and the scheduler, because the two report the same
// operation: "already current" and "the agent refused to run it" are both skips, and only the first
// means the deployed digest is what the tag resolves to. Saying that of a refusal would describe a
// workload that may be arbitrarily stale as up to date.
func composeSkipDetail(compose *wire.ComposeRefreshResult) string {
	if compose != nil && compose.Refusal != "" {
		if compose.Detail != "" {
			return "skipped: " + compose.Refusal + ": " + compose.Detail
		}

		return "skipped: " + compose.Refusal
	}

	return "no change: the deployed digest is already what the tag resolves to"
}

// attentionDetail is the sentence a target that needs looking at carries into the run report.
//
// An unresolved outcome is stated in words before anything else, because the mechanical text that
// produced it — "agent action timed out" — is the one thing that does not say what an operator
// needs to know: that the refresh may have taken effect anyway. Everything else prefers the
// specific message over a generic sentence, since a real failure usually explains itself.
func attentionDetail(result *ApplyResult, applyErr error) string {
	if result.Outcome == OutcomeTimeout {
		return "outcome unknown: the refresh may or may not have taken effect"
	}

	if result.Result.Error != nil && result.Result.Error.Message != "" {
		return result.Result.Error.Message
	}

	if applyErr != nil {
		return applyErr.Error()
	}

	if result.Outcome == OutcomePartial {
		return "partially applied: some instances refreshed and some did not"
	}

	return "the refresh did not happen"
}

// quarantineReason reports whether a service is blocked from dispatch, and why.
//
// A lookup failure is deliberately not treated as "blocked": the scheduled path already fails
// closed at dispatch, where the intent lease and the dispatcher's own quarantine check run inside
// the same transaction as the mutation. Blocking here on a transient read error would turn a
// database hiccup into a silently skipped maintenance window.
func (rn *Runner) quarantineReason(
	ctx context.Context,
	targetType, targetID string,
) (string, bool) {
	quarantine, err := rn.queries.GetActionQuarantine(ctx, targetType, targetID)
	if err != nil {
		if !errors.Is(err, db.ErrNoQuarantine) {
			logger.L().Warn("check action quarantine",
				slog.String("target_type", targetType),
				slog.String("target_id", targetID),
				slog.String("err", err.Error()))
		}

		return "", false
	}

	return quarantine.Reason, true
}

// quarantineSkipDetail is the run-report text for a target passed over because it is quarantined.
func quarantineSkipDetail(reason string) string {
	return "skipped: quarantined after an unresolved outcome (" + reason +
		"); acknowledge it to unblock"
}

// registryFailureDetail returns the run-report detail text for a ClassRegistryFailure target.
// no-credential uses reason verbatim — the engine's FailureReason already names the host
// (images.md §9.10.2), and a generic "no credential configured" would drop exactly the
// information an operator needs to act. Other states keep their fixed, shorter text.
func registryFailureDetail(state, reason string) string {
	switch state {
	case imagecheck.StateAuthFailed:
		return "registry auth failed"
	case imagecheck.StateForbidden:
		return "registry access forbidden"
	case imagecheck.StateManifestMismatch:
		return "manifest mismatch"
	case imagecheck.StateNoCredential:
		return reason
	default:
		return "registry error"
	}
}

func policyBlockedDetail(state string) string {
	switch state {
	case imagecheck.StateSemverPinned:
		return "semver-pinned"
	case imagecheck.StateMonitor:
		return "monitor-only"
	default:
		return "policy blocked"
	}
}

// imageDefaults is the configured label policy, or the zero value when none was wired.
func (rn *Runner) imageDefaults() labels.Defaults {
	if rn.defaults == nil {
		return labels.Defaults{}
	}

	return rn.defaults.Defaults()
}

// currentSession is the agent's live session, empty when it is not connected — or when this runner
// cannot tell, which reads the same way: a capability report that cannot be tied to a connection is
// not evidence about now.
func (rn *Runner) currentSession(agentID string) string {
	if rn.sessions == nil {
		return ""
	}

	session, connected := rn.sessions.CurrentSessionID(agentID)
	if !connected {
		return ""
	}

	return session
}
