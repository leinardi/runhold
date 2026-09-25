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

package dockerclient

import (
	"slices"
	"testing"
	"time"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// The Docker SDK calls themselves (ContainersPrune, ImagesPrune, etc.) are exercised
// against a real daemon in test/integration (DinD), matching the existing convention
// for every other dockerclient mutation (restart/stop/remove/digest-refresh). These
// tests cover the pure decision logic that has no Docker dependency.

func TestPruneCutoff_ZeroUntil_ReturnsZeroTime(t *testing.T) {
	t.Parallel()

	cutoff := pruneCutoff(0)
	if !cutoff.IsZero() {
		t.Errorf("cutoff: got %v, want zero time", cutoff)
	}
}

func TestPruneCutoff_PositiveUntil_ReturnsPastTime(t *testing.T) {
	t.Parallel()

	before := time.Now().Add(-24 * time.Hour)
	cutoff := pruneCutoff(24 * time.Hour)
	after := time.Now().Add(-24 * time.Hour)

	if cutoff.Before(before) || cutoff.After(after) {
		t.Errorf("cutoff: got %v, want between %v and %v", cutoff, before, after)
	}
}

func TestTooRecent(t *testing.T) {
	t.Parallel()

	cutoff := time.Now().Add(-24 * time.Hour)

	cases := []struct {
		name    string
		created time.Time
		cutoff  time.Time
		want    bool
	}{
		{
			name:    "zero cutoff never keeps anything",
			created: time.Now(),
			cutoff:  time.Time{},
			want:    false,
		},
		{
			name:    "created before cutoff is prune-eligible",
			created: cutoff.Add(-time.Hour),
			cutoff:  cutoff,
			want:    false,
		},
		{
			name:    "created after cutoff is kept",
			created: cutoff.Add(time.Hour),
			cutoff:  cutoff,
			want:    true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := tooRecent(tc.created, tc.cutoff)
			if got != tc.want {
				t.Errorf("tooRecent(%v, %v): got %v, want %v", tc.created, tc.cutoff, got, tc.want)
			}
		})
	}
}

func TestPruneRealFilters_ProtectLabelAlwaysPresent(t *testing.T) {
	t.Parallel()

	args := pruneRealFilters(PrunePolicy{}, true)

	values := filterValues(args, "label!")
	if len(values) != 1 || values[0] != "runhold.prune.protect=true" {
		t.Errorf("label! filter: got %v, want [runhold.prune.protect=true]", values)
	}

	if hasFilter(args, "until") {
		t.Error("until filter should be absent when policy.Until is zero")
	}
}

func TestPruneRealFilters_UntilOmittedWhenNotIncluded(t *testing.T) {
	t.Parallel()

	policy := PrunePolicy{Until: 168 * time.Hour}

	args := pruneRealFilters(policy, false)
	if hasFilter(args, "until") {
		t.Error("until filter should be omitted when includeUntil is false")
	}

	args = pruneRealFilters(policy, true)
	if !hasFilter(args, "until") {
		t.Error("until filter should be present when includeUntil is true and policy.Until > 0")
	}
}

func TestBuildCacheFilters(t *testing.T) {
	t.Parallel()

	args := buildCacheFilters(PrunePolicy{})
	if hasFilter(args, "until") {
		t.Error("until filter should be absent when policy.Until is zero")
	}

	args = buildCacheFilters(PrunePolicy{Until: 24 * time.Hour})

	values := filterValues(args, "until")
	if len(values) != 1 || values[0] != (24*time.Hour).String() {
		t.Errorf("until filter: got %v, want [%s]", values, (24 * time.Hour).String())
	}
}

// Attachment (Containers != empty) is deliberately not covered here: it is
// checked via a live NetworkInspect call (networkIsAttached), not from
// list-derived fields — see pruneNetworks' doc comment on why NetworkList's
// Containers field cannot be trusted on a modern negotiated API connection.
// That check is exercised by the DinD integration suite instead.
func TestNetworkPassesStaticFilters(t *testing.T) {
	t.Parallel()

	base := func() network.Summary {
		return network.Summary{Network: network.Network{
			Name:  "my-net",
			Scope: dockerLocalScope,
		}}
	}

	cases := []struct {
		name   string
		modify func(*network.Summary)
		want   bool
	}{
		{
			name:   "plain local network passes",
			modify: func(*network.Summary) {},
			want:   true,
		},
		{
			name:   "config-only network excluded",
			modify: func(net *network.Summary) { net.ConfigOnly = true },
			want:   false,
		},
		{
			name:   "builtin bridge network excluded",
			modify: func(net *network.Summary) { net.Name = "bridge" },
			want:   false,
		},
		{
			name:   "builtin host network excluded",
			modify: func(net *network.Summary) { net.Name = "host" },
			want:   false,
		},
		{
			name:   "builtin none network excluded",
			modify: func(net *network.Summary) { net.Name = networkNameNone },
			want:   false,
		},
		{
			name:   "swarm-scope network excluded",
			modify: func(net *network.Summary) { net.Scope = "swarm" },
			want:   false,
		},
		{
			name:   "global-scope network excluded",
			modify: func(net *network.Summary) { net.Scope = "global" },
			want:   false,
		},
		{
			name: "protect-labeled network excluded",
			modify: func(net *network.Summary) {
				net.Labels = map[string]string{"runhold.prune.protect": "true"}
			},
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			net := base()
			tc.modify(&net)

			got := networkPassesStaticFilters(&net, time.Time{}, false)
			if got != tc.want {
				t.Errorf("networkPassesStaticFilters(%+v): got %v, want %v", net, got, tc.want)
			}
		})
	}
}

func TestNetworkPassesStaticFilters_TooRecentExcluded(t *testing.T) {
	t.Parallel()

	cutoff := time.Now().Add(-24 * time.Hour)
	net := network.Summary{Network: network.Network{
		Name:    "my-net",
		Scope:   dockerLocalScope,
		Created: time.Now(),
	}}

	if networkPassesStaticFilters(&net, cutoff, false) {
		t.Error("network created after cutoff should not pass")
	}
}

func TestNetworkPassesStaticFilters_ProtectOverrideAllowsProtectedNetwork(t *testing.T) {
	t.Parallel()

	net := network.Summary{Network: network.Network{
		Name:   "my-net",
		Scope:  dockerLocalScope,
		Labels: map[string]string{"runhold.prune.protect": "true"},
	}}

	if !networkPassesStaticFilters(&net, time.Time{}, true) {
		t.Error("protect-labeled network should pass when protectOverride is true")
	}
}

func TestPruneRealFilters_OverrideDropsProtectFilter(t *testing.T) {
	t.Parallel()

	args := pruneRealFilters(PrunePolicy{ProtectOverride: true}, true)

	if hasFilter(args, "label!") {
		t.Error("label! filter should be absent when ProtectOverride is true")
	}
}

// TestPruneFilters_AreAddable: client.Filters is a map, and Add on its nil zero value panics. A
// filter set that came back empty -- override on, no until -- is still added to by the image and
// volume passes, so it has to be a made map, never the zero value.
func TestPruneFilters_AreAddable(t *testing.T) {
	t.Parallel()

	emptySets := map[string]client.Filters{
		"prune filters with nothing in them": pruneRealFilters(
			PrunePolicy{ProtectOverride: true},
			false,
		),
		"build cache filters with nothing in them": buildCacheFilters(PrunePolicy{}),
	}

	for name, args := range emptySets {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if args == nil {
				t.Fatal("filters are the nil map; Add would panic")
			}

			args.Add("dangling", "true")

			if !hasFilter(args, "dangling") {
				t.Error("Add did not record the filter")
			}
		})
	}
}

// filterValues returns the values set for key, sorted.
func filterValues(args client.Filters, key string) []string {
	values := make([]string, 0, len(args[key]))

	for value := range args[key] {
		values = append(values, value)
	}

	slices.Sort(values)

	return values
}

func hasFilter(args client.Filters, key string) bool {
	_, ok := args[key]

	return ok
}
