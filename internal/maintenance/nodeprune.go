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
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/logger"
)

// ErrAgentOffline reports a node-scoped prune asked for on a node whose agent is not reporting.
// Nothing is recorded for it: unlike a sweep, which must account for every node it set out to
// visit, a request naming one node is answered rather than logged as that node's failure.
var ErrAgentOffline = errors.New("the node's agent is offline")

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

	rn.recordRunAudit(
		ctx, runID, job, opts, started, ended, status, effectiveDryRun, summary,
		[]TargetResult{target},
	)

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
