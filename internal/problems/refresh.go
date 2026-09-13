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
	"database/sql"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
)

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
