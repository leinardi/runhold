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
	"log/slog"
	"math"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/protectoverride"
)

const auditActionJobRun = "job.run"

func (rn *Runner) recordRunAudit(
	ctx context.Context,
	runID string,
	job *JobDefinition,
	opts RunOptions,
	started, ended time.Time,
	status string,
	dryRun bool,
	summary RunSummary,
	results []TargetResult,
) {
	if rn.auditor == nil {
		return
	}

	jobName := job.Name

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
		// PrevState keeps the summary for every job, whatever the outcome phrases: sinks export
		// prevState verbatim, and removing it would silently break operator parsing.
		Outcome:   runOutcome(job.Type, summary, results, dryRun),
		StartedAt: started,
		EndedAt:   ended,
	})
	if err != nil {
		logger.L().
			Warn("record job run audit", slog.String("job", jobName), slog.String("err", err.Error()))
	}
}

// runOutcome is the phrase for a job run. A prune job's is a prune's, summed over its targets, so
// its row reads what was reclaimed and removed — or, for a dry run, what would be — as each node's
// own prune event does. Any other job's is what the run covered, which is exactly what RunSummary
// already counts, and so is a prune job's when no target reported a prune at all: every one failed
// or was skipped, and a zero prune would read "nothing removed" for a run that removed nothing
// because it never ran.
func runOutcome(
	jobType JobType,
	summary RunSummary,
	results []TargetResult,
	dryRun bool,
) *audit.Outcome {
	if jobType == JobTypePrune {
		pruned := pruneRunOutcome(results, dryRun)
		if pruned != nil {
			return pruned
		}
	}

	return &audit.Outcome{
		Kind: audit.KindRun,
		Run: &audit.RunOutcome{
			DryRun:  dryRun,
			Scanned: int64(summary.Scanned),
			Updated: int64(summary.Updated),
			Skipped: int64(summary.Skipped),
			Failed:  int64(summary.Failed),
		},
	}
}

// pruneRunOutcome sums each target's prune outcome, read the way pruneOutcomeOf reads one. A target
// that was skipped or failed carries no prune result and adds nothing; nil when none carried one.
func pruneRunOutcome(results []TargetResult, dryRun bool) *audit.Outcome {
	total := &audit.PruneOutcome{DryRun: dryRun}
	reported := false

	for idx := range results {
		if results[idx].Prune == nil {
			continue
		}

		reported = true

		arm := pruneOutcomeOf(results[idx].Prune, dryRun).Prune
		total.Removed += arm.Removed
		total.Containers += arm.Containers
		total.Networks += arm.Networks
		total.Images += arm.Images
		total.BuildCache += arm.BuildCache
		total.Volumes += arm.Volumes
		total.ProtectedSkipped += arm.ProtectedSkipped
		// Saturated rather than wrapped, as pruneOutcomeOf clamps one target's: a negative byte
		// count would fail the outcome's validation and cost the row its phrase.
		if arm.ReclaimedBytes > math.MaxInt64-total.ReclaimedBytes {
			total.ReclaimedBytes = math.MaxInt64
		} else {
			total.ReclaimedBytes += arm.ReclaimedBytes
		}
	}

	if !reported {
		return nil
	}

	return &audit.Outcome{Kind: audit.KindPrune, Prune: total}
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
		Outcome: &audit.Outcome{
			Kind: audit.KindReason,
			Reason: &audit.ReasonOutcome{
				Phase:  audit.PhaseCleared,
				Reason: audit.ReasonProtectOverridden,
			},
		},
		StartedAt: started,
		EndedAt:   ended,
	})
	if err != nil {
		logger.L().Warn("record prune protect override audit",
			slog.String("job", jobName), slog.String("err", err.Error()))
	}
}

// recordSkipAudit records a run that never started.
//
// reason is a closed slug rather than free text: it is what the console renders the row's phrase
// from, and a phrase assembled from a sentence could not be localized. details is the sentence
// itself, which still says which run holds the lock — it lives in error_details, where free text
// already belongs and is redacted.
func (rn *Runner) recordSkipAudit(
	ctx context.Context,
	runID, jobName string,
	opts RunOptions,
	started, ended time.Time,
	reason audit.ReasonSlug,
	details string,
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
		ErrorDetails: details,
		Outcome: &audit.Outcome{
			Kind:   audit.KindReason,
			Reason: &audit.ReasonOutcome{Phase: audit.PhaseBlocked, Reason: reason},
		},
		StartedAt: started,
		EndedAt:   ended,
	})
	if err != nil {
		logger.L().
			Warn("record job skip audit", slog.String("job", jobName), slog.String("err", err.Error()))
	}
}
