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
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/leinardi/runhold/internal/composecap"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestRefreshBlockedReason_MajorAvailable: a workload with a newer major is not being refused
// something it could otherwise have. It is already current on its own reference, and the newer
// major is a different reference — one only the deployment that declares the image can move to.
//
// The endpoint answers this string verbatim on a 409, so it has to explain that rather than read
// as a refusal Runhold could reconsider.
func TestRefreshBlockedReason_MajorAvailable(t *testing.T) {
	t.Parallel()

	wkl := &workload{
		Type:        typeSwarm,
		ImageState:  imageUniform,
		UpdateState: checkmodel.StateMajorAvailable,
	}

	reason := refreshBlockedReason(wkl, &lookups{})

	if !strings.Contains(reason, "Already current on its reference") {
		t.Errorf("reason = %q, want it to say the workload is already current", reason)
	}

	if !strings.Contains(reason, "IaC change") {
		t.Errorf("reason = %q, want it to say adopting the major is an IaC change", reason)
	}
}

// TestRefreshBlockedReason_CurrentIsNotBlocked is the control: the overlay adds a reason where
// there was none, so the state it overlays must still have none.
func TestRefreshBlockedReason_CurrentIsNotBlocked(t *testing.T) {
	t.Parallel()

	wkl := &workload{
		Type:        typeSwarm,
		ImageState:  imageUniform,
		UpdateState: checkmodel.StateCurrent,
	}

	reason := refreshBlockedReason(wkl, &lookups{})
	if reason != "" {
		t.Errorf("reason = %q, want none for a current Swarm workload", reason)
	}
}

// TestRefreshBlockedReason_StandaloneBeforePins: a standalone container has nothing declaring it,
// so no pin is the reason it cannot be refreshed, and lifting one would not make a refresh possible
// (QA-98). The type answers first, whatever the policy says.
func TestRefreshBlockedReason_StandaloneBeforePins(t *testing.T) {
	t.Parallel()

	const want = "Unavailable — nothing declares a standalone container"

	for _, state := range []string{
		checkmodel.StatePinned, checkmodel.StateSemverPinned, checkmodel.StateMonitor,
		checkmodel.StateMajorAvailable, checkmodel.StateUpdateAvailable,
	} {
		t.Run(state, func(t *testing.T) {
			t.Parallel()

			wkl := &workload{
				Type:        typeStandalone,
				ImageState:  imageUniform,
				UpdateState: state,
				Stale:       true,
			}

			if got := refreshBlockedReason(wkl, &lookups{}); got != want {
				t.Errorf("reason = %q, want %q", got, want)
			}
		})
	}
}

// TestRefreshBlockedReason_SentenceCase: the API shows the reason as a sentence of its own (QA-131),
// whichever source wrote it: a literal here, a reason composecap generates, or one an agent
// reports about its own project.
func TestRefreshBlockedReason_SentenceCase(t *testing.T) {
	t.Parallel()

	const agentID, project = "agent-1", "media"

	// composeLookups answers for one Compose agent on a live session.
	composeLookups := func(protocol int, capability *composecap.Capability) *lookups {
		return &lookups{
			agentProtocol:        map[string]int{agentID: protocol},
			composeCapability:    map[string]*composecap.Capability{agentID: capability},
			composeReportSession: map[string]string{agentID: "session-1"},
			composeSession:       map[string]string{agentID: "session-1"},
		}
	}
	compose := func() *workload {
		return &workload{
			Type:         typeCompose,
			ImageState:   imageUniform,
			UpdateState:  checkmodel.StateUpdateAvailable,
			AgentIDs:     []string{agentID},
			Project:      project,
			registryHost: "ghcr.io",
		}
	}
	reported := func(projects ...composecap.Project) *composecap.Capability {
		return &composecap.Capability{
			CapabilityComplete:  true,
			CredentialsComplete: true,
			Projects:            projects,
		}
	}

	cases := []struct {
		name string
		wkl  *workload
		lkp  *lookups
		want string
	}{
		{
			name: "mixed images",
			wkl:  &workload{Type: typeSwarm, ImageState: imageMixed},
			lkp:  &lookups{},
			want: "The backing instances run different images",
		},
		{
			name: "offline agent",
			wkl:  &workload{Type: typeSwarm, ImageState: imageUniform, Stale: true},
			lkp:  &lookups{},
			want: "An agent backing this workload is offline",
		},
		{
			name: "digest-pinned",
			wkl: &workload{
				Type:        typeSwarm,
				ImageState:  imageUniform,
				UpdateState: checkmodel.StatePinned,
			},
			lkp:  &lookups{},
			want: "The image is digest-pinned",
		},
		{
			name: "semver-pinned",
			wkl: &workload{
				Type:        typeSwarm,
				ImageState:  imageUniform,
				UpdateState: checkmodel.StateSemverPinned,
			},
			lkp:  &lookups{},
			want: "The image is semver-pinned",
		},
		{
			name: "monitor-only",
			wkl: &workload{
				Type:        typeSwarm,
				ImageState:  imageUniform,
				UpdateState: checkmodel.StateMonitor,
			},
			lkp:  &lookups{},
			want: "This workload is monitor-only",
		},
		{
			name: "newer major",
			wkl: &workload{
				Type:        typeSwarm,
				ImageState:  imageUniform,
				UpdateState: checkmodel.StateMajorAvailable,
			},
			lkp:  &lookups{},
			want: "Already current on its reference",
		},
		{
			name: "standalone",
			wkl:  &workload{Type: typeStandalone, ImageState: imageUniform},
			lkp:  &lookups{},
			want: "Unavailable — nothing declares a standalone container",
		},
		{
			name: "compose on more than one node",
			wkl: &workload{
				Type: typeCompose, ImageState: imageUniform, AgentIDs: []string{"a", "b"},
			},
			lkp:  &lookups{},
			want: "This workload's instances are not all on one node",
		},
		{
			name: "compose image with no registry",
			wkl: &workload{
				Type:       typeCompose,
				ImageState: imageUniform,
				AgentIDs:   []string{agentID},
			},
			lkp:  &lookups{},
			want: "This workload's image reference names no usable registry",
		},
		{
			// composecap's own generated sentence, lower-case at its source.
			name: "compose: no registry credential",
			wkl:  compose(),
			lkp: composeLookups(
				wire.ProtocolVersionComposeCapability,
				reported(composecap.Project{ProjectName: project, RefreshEligible: true}),
			),
			want: "The agent holds no registry credential for ghcr.io",
		},
		{
			name: "compose: no configuration for the project",
			wkl:  compose(),
			lkp:  composeLookups(wire.ProtocolVersionComposeCapability, reported()),
			want: "The agent has no Compose configuration for this project",
		},
		{
			// The agent's own words about its project, lower-case as it sent them.
			name: "compose: agent-supplied reason",
			wkl:  compose(),
			lkp: composeLookups(
				wire.ProtocolVersionComposeCapability,
				reported(
					composecap.Project{
						ProjectName: project,
						Reason:      "the pinned plugin is not usable",
					},
				),
			),
			want: "The pinned plugin is not usable",
		},
		{
			name: "compose: agent predates refresh",
			wkl:  compose(),
			lkp:  composeLookups(0, nil),
			want: "This node's agent predates Compose refresh",
		},
		{
			name: "compose: not reported",
			wkl:  compose(),
			lkp:  composeLookups(wire.ProtocolVersionComposeCapability, nil),
			want: "This node's agent has not reported its Compose capability yet",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := refreshBlockedReason(testCase.wkl, testCase.lkp)

			if !strings.HasPrefix(got, testCase.want) {
				t.Errorf("reason = %q, want it to start %q", got, testCase.want)
			}

			if first, _ := utf8.DecodeRuneInString(got); !unicode.IsUpper(first) {
				t.Errorf("reason = %q, want it to start upper-case", got)
			}
		})
	}
}

// TestSentenceCase upper-cases the first letter only, so a host or name later keeps its own case.
func TestSentenceCase(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"": "",
		"the agent holds no credential for ghcr.io": "The agent holds no credential for ghcr.io",
		"Already a sentence":                        "Already a sentence",
		"élan vital":                                "Élan vital",
	}

	for input, want := range cases {
		if got := sentenceCase(input); got != want {
			t.Errorf("sentenceCase(%q) = %q, want %q", input, got, want)
		}
	}
}
