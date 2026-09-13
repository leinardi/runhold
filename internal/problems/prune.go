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
	"encoding/json"
	"fmt"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/maintenance"
)

// Maintenance run statuses that make the run itself a problem. Mirrors internal/maintenance's own
// vocabulary as it reaches ops_history.status.
const (
	runStatusFailed  = "failed"
	runStatusPartial = "partial"
)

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
