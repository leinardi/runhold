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

package notify

import (
	"fmt"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/maintenance"
)

// resourceTypeJob identifies a maintenance job as a notification's resource (routing's
// `match.resource_type`); agent/node events use resourceTypeAgent/resourceTypeNode instead.
const resourceTypeJob = "job"

// classifyRunReport maps a completed job's RunReport to a single canonical notification event,
// honoring the job's own notify: policy (maintenance.md §10.3/§10.5). ok is false when the
// policy suppresses this outcome (e.g. notify.on_success: false and nothing changed or failed).
//
// Batching (notifications.md "Throttling and Deduplication"): exactly one notification decision
// per job execution, derived from the run's aggregate Summary — never one per target.
func classifyRunReport(report *maintenance.RunReport) (event EventName, summary string, ok bool) {
	switch report.JobType {
	case maintenance.JobTypeDigestRefresh:
		return classifyDigestRefresh(report)
	case maintenance.JobTypeScan:
		return classifyScan(report)
	case maintenance.JobTypePrune:
		return classifyPrune(report)
	default:
		return "", "", false
	}
}

func classifyDigestRefresh(report *maintenance.RunReport) (EventName, string, bool) {
	switch {
	case report.Summary.Failed > 0:
		if !report.Notify.OnFailure {
			return "", "", false
		}

		return EventDigestRefreshFailed,
			fmt.Sprintf(
				"%d of %d targets failed",
				report.Summary.Failed,
				report.Summary.Scanned,
			), true
	case report.Summary.Updated > 0:
		if !report.Notify.OnChange {
			return "", "", false
		}

		return EventDigestRefreshApplied,
			fmt.Sprintf(
				"%d of %d targets refreshed",
				report.Summary.Updated,
				report.Summary.Scanned,
			), true
	default:
		if !report.Notify.OnSuccess {
			return "", "", false
		}

		return EventDigestRefreshSkipped,
			fmt.Sprintf("no changes across %d targets", report.Summary.Scanned), true
	}
}

// classifyScan classifies a completed monitor-only scan run. image_scan.failed follows
// notify.on_failure and is never suppressed by notify.on_success — a run with failed checks is
// not a successful run (notifications.md: "must not be suppressible by the same notify.on_success
// policy that silences a clean scan"), matching digest_refresh.failed's independence from
// notify.on_success.
func classifyScan(report *maintenance.RunReport) (EventName, string, bool) {
	if report.Summary.Failed > 0 {
		if !report.Notify.OnFailure {
			return "", "", false
		}

		return EventImageScanFailed, scanSummary(report), true
	}

	if !report.Notify.OnSuccess {
		return "", "", false
	}

	return EventImageScanCompleted, scanSummary(report), true
}

func scanSummary(report *maintenance.RunReport) string {
	if report.Summary.Failed > 0 {
		return fmt.Sprintf(
			"scanned %d targets, %d failed",
			report.Summary.Scanned,
			report.Summary.Failed,
		)
	}

	return fmt.Sprintf("scanned %d targets", report.Summary.Scanned)
}

func classifyPrune(report *maintenance.RunReport) (EventName, string, bool) {
	reclaimed := sumReclaimed(report.Targets)

	switch {
	case report.Summary.Failed > 0:
		if !report.Notify.OnFailure {
			return "", "", false
		}

		return EventPruneFailed,
			fmt.Sprintf(
				"%d of %d nodes failed",
				report.Summary.Failed,
				report.Summary.Scanned,
			), true
	case thresholdExceeded(reclaimed, report.Notify.OnReclaimedSpaceOver):
		return EventPruneThresholdExceeded,
			fmt.Sprintf(
				"reclaimed %s across %d nodes",
				formatBytes(reclaimed),
				report.Summary.Scanned,
			), true
	default:
		if !report.Notify.OnSuccess {
			return "", "", false
		}

		return EventPruneCompleted,
			fmt.Sprintf(
				"reclaimed %s across %d nodes",
				formatBytes(reclaimed),
				report.Summary.Scanned,
			), true
	}
}

// sumReclaimed totals SpaceReclaimed across every prune category of every target in the run.
func sumReclaimed(targets []maintenance.TargetResult) uint64 {
	var total uint64

	for idx := range targets {
		prune := targets[idx].Prune
		if prune == nil {
			continue
		}

		categories := []*dockerclient.PruneCategoryResult{
			prune.Containers, prune.Networks, prune.Images, prune.BuildCache, prune.Volumes,
		}

		for _, category := range categories {
			if category != nil {
				total += category.SpaceReclaimed
			}
		}
	}

	return total
}

// thresholdExceeded reports whether reclaimed meets or exceeds thresholdStr (maintenance.prune
// .notify.on_reclaimed_space_over). An empty or unparsable threshold never triggers — the config
// loader already rejects unparsable strings at startup (config.validatePrune), so an error here
// only happens for a threshold left unset.
func thresholdExceeded(reclaimed uint64, thresholdStr string) bool {
	if thresholdStr == "" {
		return false
	}

	threshold, err := config.ParseByteSize(thresholdStr)
	if err != nil {
		return false
	}

	return reclaimed >= threshold
}

// byteUnits mirrors internal/maintenance's decimal (1000-based) byte formatting so notification
// summaries read the same as run-report details (e.g. "4.7 GB").
var byteUnits = []string{"B", "KB", "MB", "GB", "TB", "PB"}

const byteUnitDivisor = 1000

// formatBytes renders a byte count as a decimal-unit human string (e.g. "4.7 GB").
func formatBytes(bytesCount uint64) string {
	if bytesCount < byteUnitDivisor {
		return fmt.Sprintf("%d B", bytesCount)
	}

	value := float64(bytesCount)

	unitIdx := 0
	for value >= byteUnitDivisor && unitIdx < len(byteUnits)-1 {
		value /= byteUnitDivisor
		unitIdx++
	}

	return fmt.Sprintf("%.1f %s", value, byteUnits[unitIdx])
}
