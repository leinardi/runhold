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
	"slices"
	"testing"
)

func names(all []workload) []string {
	result := make([]string, 0, len(all))
	for idx := range all {
		result = append(result, all[idx].Name)
	}

	return result
}

func TestAttentionTier(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		wkl  workload
		want int
	}{
		{"failed", workload{Status: statusFailed, RolloutState: "rollback_started"}, tierFailed},
		// A service scaled to zero is a state an operator chose: steady, not attention (QA-132).
		{"scaled down", workload{Status: statusScaledDown}, tierSteady},
		{
			"rolling back",
			workload{Status: statusRunning, RolloutState: "rollback_started"},
			tierRollingBack,
		},
		{
			"rollback paused",
			workload{Status: statusRunning, RolloutState: "rollback_paused"},
			tierRollingBack,
		},
		{
			"update paused",
			workload{Status: statusRunning, RolloutState: "paused"},
			tierWaitingOnHuman,
		},
		{
			// The status a paused rollout now reads: the tier still comes from the rollout state.
			"update-paused status, forward",
			workload{Status: statusUpdatePaused, RolloutState: "paused"},
			tierWaitingOnHuman,
		},
		{
			"update-paused status, rollback",
			workload{Status: statusUpdatePaused, RolloutState: "rollback_paused"},
			tierRollingBack,
		},
		{
			"auth failed",
			workload{Status: statusRunning, UpdateState: "auth-failed"},
			tierWaitingOnHuman,
		},
		{
			"forbidden",
			workload{Status: statusRunning, UpdateState: "forbidden"},
			tierWaitingOnHuman,
		},
		{
			"no credential",
			workload{Status: statusRunning, UpdateState: "no-credential"},
			tierWaitingOnHuman,
		},
		{
			"flagged",
			workload{Status: statusRunning, Flags: []string{"image-digest-drift"}},
			tierStandingCondition,
		},
		{"stale", workload{Status: statusRunning, Stale: true}, tierStandingCondition},
		{"unhealthy", workload{Status: statusRunning, Health: "unhealthy"}, tierStandingCondition},
		{
			"starting health is steady",
			workload{Status: statusRunning, Health: "starting"},
			tierSteady,
		},
		{"updating", workload{Status: statusRunning, RolloutState: "updating"}, tierInFlight},
		{
			"flagged beats updating",
			workload{RolloutState: "updating", Flags: []string{"x"}},
			tierStandingCondition,
		},
		{"steady", workload{Status: statusRunning}, tierSteady},
		{
			"finished rollback is history",
			workload{Status: statusRunning, RolloutState: "rollback_completed"},
			tierSteady,
		},
	}

	for _, tc := range cases {
		if got := attentionTier(&tc.wkl); got != tc.want {
			t.Errorf("%s: tier = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestSortWorkloads_AttentionIsTheDefaultWithNameTiebreak(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"", "attention", "bogus"} {
		all := []workload{
			{Name: "zeta", Status: statusRunning},
			{Name: "beta", Status: statusRunning, Stale: true},
			{Name: "Alpha", Status: statusRunning},
			{Name: "omega", Status: statusFailed},
			{Name: "alpha-2", Status: statusRunning, Stale: true},
		}

		sortWorkloads(all, key, "")

		want := []string{"omega", "alpha-2", "beta", "Alpha", "zeta"}
		if got := names(all); !slices.Equal(got, want) {
			t.Errorf("sort=%q: got %v, want %v", key, got, want)
		}
	}
}

func TestSortWorkloads_Name(t *testing.T) {
	t.Parallel()

	all := []workload{{Name: "web"}, {Name: "API"}, {Name: "db"}}

	sortWorkloads(all, "name", "")

	if got := names(all); !slices.Equal(got, []string{"API", "db", "web"}) {
		t.Errorf("asc: got %v", got)
	}

	sortWorkloads(all, "name", "desc")

	if got := names(all); !slices.Equal(got, []string{"web", "db", "API"}) {
		t.Errorf("desc: got %v", got)
	}
}

// A Compose project and a Swarm stack are the same kind of grouping to an operator, so they
// interleave by name; a standalone workload has neither and sorts last in either direction.
func TestSortWorkloads_ProjectMixesStacksAndProjectsStandaloneLast(t *testing.T) {
	t.Parallel()

	all := []workload{
		{Name: "solo", Type: typeStandalone},
		{Name: "web", Type: typeCompose, Project: "media"},
		{Name: "api", Type: typeSwarm, Project: "edge"},
		{Name: "db", Type: typeSwarm, Project: "media"},
	}

	sortWorkloads(all, "project", "")

	if got := names(all); !slices.Equal(got, []string{"api", "db", "web", "solo"}) {
		t.Errorf("asc: got %v", got)
	}

	sortWorkloads(all, "project", "desc")

	if got := names(all); !slices.Equal(got, []string{"db", "web", "api", "solo"}) {
		t.Errorf("desc: got %v", got)
	}
}

func TestSortWorkloads_LastActionNewestFirstNeverActedLast(t *testing.T) {
	t.Parallel()

	all := []workload{
		{Name: "never"},
		{Name: "old", LastActionAt: "2026-01-01T00:00:00Z"},
		{Name: "new", LastActionAt: "2026-03-01T00:00:00Z"},
		{Name: "also-never"},
	}

	sortWorkloads(all, "lastAction", "")

	if got := names(all); !slices.Equal(got, []string{"new", "old", "also-never", "never"}) {
		t.Errorf("default: got %v", got)
	}

	sortWorkloads(all, "lastAction", "asc")

	if got := names(all); !slices.Equal(got, []string{"old", "new", "also-never", "never"}) {
		t.Errorf("asc: got %v", got)
	}
}
