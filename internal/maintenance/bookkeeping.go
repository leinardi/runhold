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
	"fmt"
	"log/slog"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/logger"
)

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
			// The run itself failed, so there are no counts to report: nothing was evaluated.
			Outcome: &audit.Outcome{
				Kind:  audit.KindError,
				Error: &audit.ErrorOutcome{Code: audit.ErrRunFailed},
			},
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

	rn.recordSkipAudit(ctx, runID, job.Name, opts, started, ended, audit.ReasonJobLocked, reason)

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
