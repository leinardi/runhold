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

package problems_test

import (
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/problems"
)

func TestPruneFailures(t *testing.T) {
	t.Parallel()

	cases := []struct {
		status   string
		summary  string
		severity problems.Severity
		detail   string
	}{
		{
			"failed",
			`{"scanned":3,"failed":2}`,
			problems.SeverityDanger,
			"prune failed · 2 targets failed",
		},
		{
			"partial",
			`{"scanned":3,"failed":1}`,
			problems.SeverityWarn,
			"prune partial · 1 target failed",
		},
		{"failed", "", problems.SeverityDanger, "prune failed"},
	}

	for _, tc := range cases {
		snap := &problems.Snapshot{JobRuns: []db.OpsHistory{{
			RunID:       "r1",
			JobName:     "prune",
			JobType:     "prune",
			Status:      tc.status,
			StartedAt:   testNow.Add(-time.Hour),
			SummaryJSON: text(tc.summary),
		}}}

		prob := find(t, problems.Project(snap, testOptions()), problems.KindPruneFailed)
		if prob.Detail != tc.detail {
			t.Errorf("%s detail = %q, want %q", tc.status, prob.Detail, tc.detail)
		}

		if prob.Severity != tc.severity {
			t.Errorf("%s severity = %q, want %q", tc.status, prob.Severity, tc.severity)
		}
	}
}

func TestNonPruneJobFailureIsNotAPruneProblem(t *testing.T) {
	t.Parallel()

	snap := &problems.Snapshot{JobRuns: []db.OpsHistory{{
		RunID:     "r1",
		JobName:   "digest_refresh",
		JobType:   "digest_refresh",
		Status:    "failed",
		StartedAt: testNow,
	}}}

	if len(problems.Project(snap, testOptions())) != 0 {
		t.Error("only prune runs feed the prune-failure row")
	}
}
