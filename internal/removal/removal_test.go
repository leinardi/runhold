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

package removal_test

import (
	"testing"

	"github.com/leinardi/runhold/internal/removal"
)

func TestNetwork(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		networkName  string
		driver       string
		scope        string
		ingress      bool
		wantEligible bool
	}{
		{
			name:         "user overlay network",
			networkName:  "app_backend",
			driver:       "overlay",
			scope:        "swarm",
			wantEligible: true,
		},
		{
			name:         "user bridge network",
			networkName:  "app_default",
			driver:       "bridge",
			scope:        "local",
			wantEligible: true,
		},
		{
			name:         "macvlan",
			networkName:  "lan0",
			driver:       "macvlan",
			scope:        "local",
			wantEligible: true,
		},
		{name: "ipvlan", networkName: "lan1", driver: "ipvlan", scope: "local", wantEligible: true},
		{
			// The allowlist is the point: an unrecognized driver is one whose removal semantics
			// Runhold has not reasoned about, so it is refused rather than attempted.
			name:        "plugin driver",
			networkName: "weave0",
			driver:      "weaveworks/net-plugin",
			scope:       "local",
		},
		{
			name:        "predefined bridge",
			networkName: "bridge",
			driver:      "bridge",
			scope:       "local",
		},
		{name: "predefined host", networkName: "host", driver: "host", scope: "local"},
		{name: "predefined none", networkName: "none", driver: "null", scope: "local"},
		{
			name:        "ingress",
			networkName: "ingress",
			driver:      "overlay",
			scope:       "swarm",
			ingress:     true,
		},
		{
			// A plain local bridge by driver and scope; only its name says Swarm owns it.
			name:        "swarm gateway bridge",
			networkName: "docker_gwbridge",
			driver:      "bridge",
			scope:       "local",
		},
		{
			name:        "global scope",
			networkName: "spanning",
			driver:      "overlay",
			scope:       "global",
		},
		{
			name:        "unknown scope",
			networkName: "odd",
			driver:      "bridge",
			scope:       "somethingelse",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := removal.Network(tc.networkName, tc.driver, tc.scope, tc.ingress)

			if got.Eligible != tc.wantEligible {
				t.Errorf("eligible: got %v, want %v (reason %q)",
					got.Eligible, tc.wantEligible, got.BlockedReason)
			}

			assertReasonMatchesEligibility(t, got)
		})
	}
}

func TestVolume(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		driver       string
		scope        string
		wantEligible bool
	}{
		{name: "local driver, local scope", driver: "local", scope: "local", wantEligible: true},
		{
			// A plugin-driver volume may live in storage Runhold knows nothing about, whose
			// lifecycle the plugin owns.
			name:   "plugin driver",
			driver: "rexray/ebs",
			scope:  "local",
		},
		{name: "global scope", driver: "local", scope: "global"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := removal.Volume(tc.driver, tc.scope)

			if got.Eligible != tc.wantEligible {
				t.Errorf("eligible: got %v, want %v (reason %q)",
					got.Eligible, tc.wantEligible, got.BlockedReason)
			}

			assertReasonMatchesEligibility(t, got)
		})
	}
}

func TestSwarmObject(t *testing.T) {
	t.Parallel()

	got := removal.SwarmObject()

	if !got.Eligible {
		t.Errorf("configs and secrets are Swarm-scoped and removable: got %+v", got)
	}

	assertReasonMatchesEligibility(t, got)
}

// assertReasonMatchesEligibility enforces the contract the API depends on: a blocked reason exists
// exactly when removal is blocked. A reason on an eligible verdict would be rendered by a UI that
// is told never to re-derive the policy, and a blocked verdict with no reason would leave an
// operator with a disabled button and no explanation.
func assertReasonMatchesEligibility(t *testing.T, verdict removal.Verdict) {
	t.Helper()

	if verdict.Eligible && verdict.BlockedReason != "" {
		t.Errorf("eligible verdict must carry no reason, got %q", verdict.BlockedReason)
	}

	if !verdict.Eligible && verdict.BlockedReason == "" {
		t.Error("a blocked verdict must explain why")
	}
}
