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

package workloads

import (
	"cmp"
	"slices"
	"strings"

	"github.com/leinardi/runhold/internal/containerstate"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/rollout"
)

// Sort keys accepted by GET /api/workloads.
const (
	sortAttention  = "attention"
	sortName       = "name"
	sortProject    = "project"
	sortLastAction = "lastAction"
)

const (
	dirAsc  = "asc"
	dirDesc = "desc"
)

// rolloutPaused and rolloutUpdating are Docker's own swarm.UpdateState values for a forward
// update, as RolloutState carries them verbatim; rolloutRollbackPaused is the paused rollback.
const (
	rolloutPaused         = "paused"
	rolloutUpdating       = "updating"
	rolloutRollbackPaused = "rollback_paused"
)

// Attention tiers — coarse buckets, not a ranking (ui_kits/console/Workloads.jsx WL_TIER). A card
// only moves when it crosses a tier, which is exactly when a jump is informative; a fine ranking
// would reshuffle the grid under the operator on every poll. Name breaks ties inside a tier.
//
// The kit's fixture vocabulary maps onto the projection as:
//   - status "failed"          -> Status == failed
//   - hasActiveRollback        -> rollout.IsActive(RolloutState)
//   - status "update-paused"   -> RolloutState == "paused"
//   - update "registry-auth"   -> UpdateState in {auth-failed, forbidden, no-credential}
//   - status "updating"        -> RolloutState == "updating"
const (
	tierFailed = iota
	tierRollingBack
	tierWaitingOnHuman
	tierStandingCondition
	tierInFlight
	tierSteady
)

// attentionTier places a workload in its bucket. The rule it has to satisfy: a card's position
// agrees with the badges the card shows. Any flag renders as a warn-colored badge, so a flagged
// workload never sorts as steady; standing conditions rank above in-flight work because an update
// is transient and self-resolving while they persist until someone looks.
func attentionTier(wkl *workload) int {
	switch {
	case wkl.Status == statusFailed:
		return tierFailed
	case rollout.IsActive(wkl.RolloutState):
		return tierRollingBack
	case wkl.RolloutState == rolloutPaused || isRegistryAuthState(wkl.UpdateState):
		// Runhold cannot clear these by itself — they wait on a human.
		return tierWaitingOnHuman
	case len(wkl.Flags) > 0 || wkl.Stale || wkl.Health == containerstate.HealthUnhealthy:
		// An unhealthy instance is a standing condition too: its check keeps failing until someone
		// looks.
		return tierStandingCondition
	case wkl.RolloutState == rolloutUpdating:
		return tierInFlight
	default:
		return tierSteady
	}
}

// isRegistryAuthState is the kit's "registry-auth" family: the check could not authenticate, so
// only a credential an operator supplies can resolve it.
func isRegistryAuthState(state string) bool {
	switch state {
	case checkmodel.StateAuthFailed, checkmodel.StateForbidden, checkmodel.StateNoCredential:
		return true
	default:
		return false
	}
}

// sortWorkloads orders the result by key, with name as the final tie-break so the order is total —
// an unstable list reshuffles under the operator between polls. An unknown or empty key is
// attention first, the default. dir overrides a key's natural direction; empty values (no project,
// no recorded action) sort last whichever way the key runs.
func sortWorkloads(all []workload, key, dir string) {
	byKey := keyCompare(key)
	if byKey == nil {
		// Name A-Z: dir reverses the name order itself.
		slices.SortStableFunc(all, func(left, right workload) int {
			return directed(dir, dirAsc, compareNames(&left, &right))
		})

		return
	}

	slices.SortStableFunc(all, func(left, right workload) int {
		if order := byKey(&left, &right, dir); order != 0 {
			return order
		}

		return compareNames(&left, &right)
	})
}

// keyCompare returns the comparison for a sort key, or nil for the name sort.
func keyCompare(key string) func(left, right *workload, dir string) int {
	switch key {
	case sortName:
		return nil
	case sortProject:
		return func(left, right *workload, dir string) int {
			return compareEmptyLast(left.Project, right.Project, directedString(dir, dirAsc))
		}
	case sortLastAction:
		// Most recent first by default: "what did we touch last" is the question the key answers.
		return func(left, right *workload, dir string) int {
			return compareEmptyLast(
				left.LastActionAt,
				right.LastActionAt,
				directedString(dir, dirDesc),
			)
		}
	default:
		return func(left, right *workload, dir string) int {
			return directed(dir, dirAsc, cmp.Compare(attentionTier(left), attentionTier(right)))
		}
	}
}

// compareEmptyLast orders non-empty values in the given direction and every empty value after them.
func compareEmptyLast(left, right, dir string) int {
	switch {
	case left == right:
		return 0
	case left == "":
		return 1
	case right == "":
		return -1
	}

	return directed(dir, dirAsc, strings.Compare(left, right))
}

// compareNames is the stable tie-break, case-insensitive so "api" and "Api" sit together.
func compareNames(left, right *workload) int {
	if order := strings.Compare(
		strings.ToLower(left.Name),
		strings.ToLower(right.Name),
	); order != 0 {
		return order
	}

	return strings.Compare(left.Name, right.Name)
}

// directedString resolves the effective direction: an explicit asc or desc, else the key's own.
func directedString(dir, natural string) string {
	if dir == dirAsc || dir == dirDesc {
		return dir
	}

	return natural
}

// directed applies the effective direction to an ascending comparison.
func directed(dir, natural string, order int) int {
	if directedString(dir, natural) == dirDesc {
		return -order
	}

	return order
}
