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
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/imagestate"
)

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
