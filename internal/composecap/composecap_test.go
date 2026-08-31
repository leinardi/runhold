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

package composecap_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/composecap"
	"github.com/leinardi/runhold/internal/transport/wire"
)

func report(projects ...wire.ComposeProjectCapability) *wire.ComposeCapability {
	return &wire.ComposeCapability{
		Version:             wire.ComposeCapabilityVersion,
		Projects:            projects,
		CapabilityComplete:  true,
		CredentialsComplete: true,
	}
}

func TestSanitizeRefusesAReportItCannotRead(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		report *wire.ComposeCapability
	}{
		{name: "nothing reported"},
		{name: "a version this build predates", report: &wire.ComposeCapability{
			Version: wire.ComposeCapabilityVersion + 1,
		}},
		{name: "no version at all", report: &wire.ComposeCapability{}},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			// Refused rather than partially read: a newer agent's report may mean something
			// different by the same field, and guessing is how that difference goes unnoticed.
			_, ok := composecap.Sanitize(testCase.report)
			if ok {
				t.Error("Sanitize accepted a report it cannot read")
			}
		})
	}
}

func TestSanitizeBoundsWhatAnAgentCanSay(t *testing.T) {
	t.Parallel()

	oversized := report()
	for idx := range composecap.MaxProjects + 5 {
		oversized.Projects = append(oversized.Projects, wire.ComposeProjectCapability{
			ProjectName:     "project-" + strconv.Itoa(idx),
			RefreshEligible: true,
		})
	}

	capability, ok := composecap.Sanitize(oversized)
	if !ok {
		t.Fatal("Sanitize refused a report that only needed bounding")
	}

	// Truncated, not dropped: the projects that did arrive are still true, and the flag is what
	// stops the shorter list being read as the whole answer.
	if len(capability.Projects) != composecap.MaxProjects {
		t.Errorf("kept %d projects, want %d", len(capability.Projects), composecap.MaxProjects)
	}

	if capability.CapabilityComplete {
		t.Error("a truncated project list was still marked complete")
	}

	if capability.CapabilityIncompleteReason == "" {
		t.Error("a truncated project list carries no reason")
	}
}

func TestSanitizeTrimsOperatorControlledStrings(t *testing.T) {
	t.Parallel()

	// Every string here came from an operator's file, through a separate program, and lands in the
	// database and then in an API response.
	long := strings.Repeat("n", composecap.MaxProjectNameBytes*2)
	reason := strings.Repeat("r", composecap.MaxReasonBytes*2)

	capability, ok := composecap.Sanitize(report(wire.ComposeProjectCapability{
		ProjectName: long,
		Reason:      reason,
	}))
	if !ok {
		t.Fatal("Sanitize refused a report that only needed trimming")
	}

	if len(capability.Projects) != 1 {
		t.Fatalf("projects = %v, want one", capability.Projects)
	}

	if len(capability.Projects[0].ProjectName) != composecap.MaxProjectNameBytes {
		t.Errorf("project name kept %d bytes, want %d",
			len(capability.Projects[0].ProjectName), composecap.MaxProjectNameBytes)
	}

	if len(capability.Projects[0].Reason) != composecap.MaxReasonBytes {
		t.Errorf("reason kept %d bytes, want %d",
			len(capability.Projects[0].Reason), composecap.MaxReasonBytes)
	}
}

func TestSanitizeRefusesProjectsItCannotTellApart(t *testing.T) {
	t.Parallel()

	capability, ok := composecap.Sanitize(report(
		wire.ComposeProjectCapability{ProjectName: "media", RefreshEligible: true},
		// The same project twice, with two different answers, and nothing to choose between them.
		wire.ComposeProjectCapability{ProjectName: "media", RefreshEligible: false},
		wire.ComposeProjectCapability{ProjectName: "   ", RefreshEligible: true},
	))
	if !ok {
		t.Fatal("Sanitize refused a report that only needed bounding")
	}

	if len(capability.Projects) != 1 || capability.Projects[0].ProjectName != "media" {
		t.Errorf("projects = %v, want only the first media entry", capability.Projects)
	}

	if capability.CapabilityComplete {
		t.Error("a report with an unusable entry was still marked complete")
	}
}

func TestSanitizeNormalizesTheAdvertisedRegistryHosts(t *testing.T) {
	t.Parallel()

	// The set exists to be compared against a workload's own registry host, and these three all
	// name the same registry while comparing unequal as strings.
	advertised := report()
	advertised.CredentialHosts = []string{
		"https://index.docker.io/v1/",
		"docker.io",
		"GHCR.io",
	}

	capability, ok := composecap.Sanitize(advertised)
	if !ok {
		t.Fatal("Sanitize refused a report that only needed normalizing")
	}

	if !slices.Equal(capability.CredentialHosts, []string{"ghcr.io", "index.docker.io"}) {
		t.Errorf("hosts = %v, want the two distinct registries, normalized and sorted",
			capability.CredentialHosts)
	}

	if !capability.CredentialsComplete {
		t.Error("normalizing and deduping made the set incomplete, which loses nothing")
	}
}

func TestSanitizeStopsTrustingAHostSetItHadToDropFrom(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		hosts []string
	}{
		{
			// A blank entry normalizes to Docker Hub, which is right for an image reference naming
			// no registry and wrong for a credential: it would claim one nobody configured.
			name:  "a blank host",
			hosts: []string{"ghcr.io", ""},
		},
		{
			name:  "a host that is not one",
			hosts: []string{"ghcr.io", "https://"},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			advertised := report()
			advertised.CredentialHosts = testCase.hosts

			capability, ok := composecap.Sanitize(advertised)
			if !ok {
				t.Fatal("Sanitize refused the whole report over one host")
			}

			if !slices.Equal(capability.CredentialHosts, []string{"ghcr.io"}) {
				t.Errorf("hosts = %v, want the usable one kept", capability.CredentialHosts)
			}

			// Dropping it silently would understate what the agent has, and an understated set
			// that read as authoritative would deny a refresh nobody could explain.
			if capability.CredentialsComplete {
				t.Error("a set that lost an entry was still marked complete")
			}
		})
	}
}

func TestProjectAvailabilityNeverReadsAbsenceAsEligible(t *testing.T) {
	t.Parallel()

	complete := &composecap.Capability{
		CapabilityComplete: true,
		Projects: []composecap.Project{
			{ProjectName: "media", RefreshEligible: true},
			{ProjectName: "blog", Reason: "the Compose CLI is not installed"},
		},
	}

	partial := &composecap.Capability{
		CapabilityComplete: false,
		Projects:           []composecap.Project{{ProjectName: "media", RefreshEligible: true}},
	}

	const live = "session-live"

	cases := []struct {
		name       string
		protocol   int
		capability *composecap.Capability
		reported   string
		current    string
		project    string
		want       composecap.Availability
		wantReason string
	}{
		{
			// The stored protocol version is a claim made in Hello, so it is only a claim once the
			// agent has connected. An enrolled agent that has never dialed in carries the default
			// 0, which is the absence of a claim — reading it as unsupported would tell an operator
			// to upgrade an agent that may be perfectly current.
			name:     "an agent that has never connected",
			protocol: 0,
			project:  "media",
			want:     composecap.AvailabilityNotReported,
		},
		{
			// Permanent and actionable, and knowable only because the agent says which protocol it
			// speaks — an omitted capability object cannot be told from one that has not arrived.
			name:       "an agent that predates capability reporting",
			protocol:   0,
			capability: complete,
			reported:   live,
			current:    live,
			project:    "media",
			want:       composecap.AvailabilityUnsupported,
		},
		{
			// Transient: the hub cleared it on connect and the next heartbeat restores it.
			name:     "a supporting agent that has not reported yet",
			protocol: wire.ProtocolVersionComposeCapability,
			current:  live,
			project:  "media",
			want:     composecap.AvailabilityNotReported,
		},
		{
			name:       "a project the agent can refresh",
			protocol:   wire.ProtocolVersionComposeCapability,
			capability: complete,
			reported:   live,
			current:    live,
			project:    "media",
			want:       composecap.AvailabilityEligible,
		},
		{
			// The fence, in the one place it cannot be forgotten. A report describes one
			// connection; an agent that has since reconnected -- or gone away entirely -- has facts
			// from a session that no longer exists, and offering a refresh on them is offering it
			// on an agent that may have restarted precisely because its Compose tooling changed.
			name:       "a report from a session that has been replaced",
			protocol:   wire.ProtocolVersionComposeCapability,
			capability: complete,
			reported:   "session-old",
			current:    live,
			project:    "media",
			want:       composecap.AvailabilityNotReported,
		},
		{
			// Not connected at all: the clear on disconnect should have emptied this, and if it did
			// not, this is what stops a dead session answering.
			name:       "a report on an agent with no live session",
			protocol:   wire.ProtocolVersionComposeCapability,
			capability: complete,
			reported:   live,
			project:    "media",
			want:       composecap.AvailabilityNotReported,
		},
		{
			name:       "a project the agent cannot refresh",
			protocol:   wire.ProtocolVersionComposeCapability,
			capability: complete,
			reported:   live,
			current:    live,
			project:    "blog",
			want:       composecap.AvailabilityIneligible,
			wantReason: "the Compose CLI is not installed",
		},
		{
			name:       "a project a complete report does not mention",
			protocol:   wire.ProtocolVersionComposeCapability,
			capability: complete,
			reported:   live,
			current:    live,
			project:    "absent",
			want:       composecap.AvailabilityIneligible,
			wantReason: "the agent has no Compose configuration for this project",
		},
		{
			// The difference the completeness flag exists for: in a truncated report an absence is
			// not an answer, and presenting it as one would show a truncation as a decision.
			name:       "a project a truncated report does not mention",
			protocol:   wire.ProtocolVersionComposeCapability,
			capability: partial,
			reported:   live,
			current:    live,
			project:    "absent",
			want:       composecap.AvailabilityNotReported,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got, reason := composecap.ProjectAvailability(composecap.Query{
				ProtocolVersion: testCase.protocol,
				Capability:      testCase.capability,
				ReportSession:   testCase.reported,
				CurrentSession:  testCase.current,
				ProjectName:     testCase.project,
			})
			if got != testCase.want {
				t.Errorf("availability = %q, want %q", got, testCase.want)
			}

			if reason != testCase.wantReason {
				t.Errorf("reason = %q, want %q", reason, testCase.wantReason)
			}
		})
	}
}

func TestHoldsCredentialForSeparatesNotKnownToHaveFromKnownNotToHave(t *testing.T) {
	t.Parallel()

	complete := &composecap.Capability{
		CredentialHosts:     []string{"ghcr.io"},
		CredentialsComplete: true,
	}

	partial := &composecap.Capability{
		CredentialHosts:     []string{"ghcr.io"},
		CredentialsComplete: false,
	}

	cases := []struct {
		name              string
		capability        *composecap.Capability
		host              string
		want              bool
		wantAuthoritative bool
	}{
		{
			name: "nothing reported yet", host: "ghcr.io",
		},
		{
			name: "a host the agent advertised", capability: complete, host: "GHCR.io",
			want: true, wantAuthoritative: true,
		},
		{
			// A match survives incompleteness: truncation can only omit hosts, never invent one.
			name: "a host advertised in a set that was truncated", capability: partial,
			host: "ghcr.io", want: true, wantAuthoritative: true,
		},
		{
			name: "a host missing from a complete set", capability: complete,
			host: "registry.example", wantAuthoritative: true,
		},
		{
			// The distinction the caller acts on: this is "not known to have one", so refresh
			// reports capability-not-yet-reported instead of concluding a credential is missing.
			name: "a host missing from a truncated set", capability: partial,
			host: "registry.example",
		},
		{
			name: "a host that cannot be normalized", capability: complete, host: "https://",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			held, authoritative := composecap.HoldsCredentialFor(testCase.capability, testCase.host)
			if held != testCase.want || authoritative != testCase.wantAuthoritative {
				t.Errorf("HoldsCredentialFor = (%v, %v), want (%v, %v)",
					held, authoritative, testCase.want, testCase.wantAuthoritative)
			}
		})
	}
}

func TestHoldsCredentialForRefusesToAnswerAboutARegistryNobodyNamed(t *testing.T) {
	t.Parallel()

	hub := &composecap.Capability{
		CredentialHosts:     []string{"index.docker.io"},
		CredentialsComplete: true,
	}

	// A blank host normalizes to Docker Hub, which is right for an image reference naming no
	// registry and wrong here: a caller that never determined the registry would be told yes purely
	// because the agent happens to hold a Hub credential.
	for _, host := range []string{"", "   "} {
		held, authoritative := composecap.HoldsCredentialFor(hub, host)
		if held || authoritative {
			t.Errorf("HoldsCredentialFor(%q) = (%v, %v), want no answer", host, held, authoritative)
		}
	}
}

func TestTargetAvailabilityKeepsACredentialFactOffAProjectsCapability(t *testing.T) {
	t.Parallel()

	const live = "session-live"

	eligible := func(hosts []string, complete bool) *composecap.Capability {
		return &composecap.Capability{
			Projects: []composecap.Project{
				{ProjectName: "media", RefreshEligible: true},
			},
			CapabilityComplete:  true,
			CredentialHosts:     hosts,
			CredentialsComplete: complete,
		}
	}

	ineligible := &composecap.Capability{
		Projects: []composecap.Project{{
			ProjectName: "media",
			Reason:      "the Compose CLI is not installed on this agent",
		}},
		CapabilityComplete:  true,
		CredentialsComplete: true,
	}

	cases := []struct {
		name       string
		capability *composecap.Capability
		target     composecap.Target
		want       composecap.Availability
		wantReason string
	}{
		{
			// The common case: a public image needs no credential on the agent, and requiring one
			// would deny Compose refresh to most of what people run.
			name:       "an image the controller resolved anonymously",
			capability: eligible(nil, true),
			target:     composecap.Target{RegistryHost: "docker.io", AnonymouslyResolved: true},
			want:       composecap.AvailabilityEligible,
		},
		{
			name:       "a private image on a registry the agent holds a credential for",
			capability: eligible([]string{"ghcr.io"}, true),
			target:     composecap.Target{RegistryHost: "ghcr.io"},
			want:       composecap.AvailabilityEligible,
		},
		{
			// Attached to the workload and naming the host, because capability is project-scoped
			// and one project routinely mixes public and private images.
			name:       "a private image on a registry the agent holds nothing for",
			capability: eligible([]string{"ghcr.io"}, true),
			target:     composecap.Target{RegistryHost: "https://registry.example/"},
			want:       composecap.AvailabilityIneligible,
			wantReason: "the agent holds no registry credential for registry.example",
		},
		{
			// An incomplete host set can only understate what the agent holds, so concluding a
			// credential is missing would tell an operator to configure what is already there.
			name:       "a registry missing from a set that is not authoritative",
			capability: eligible([]string{"ghcr.io"}, false),
			target:     composecap.Target{RegistryHost: "registry.example"},
			want:       composecap.AvailabilityNotReported,
		},
		{
			// The separation this function exists for: a project that cannot be refreshed at all is
			// answered by the project's own reason, which never mentions a registry.
			name:       "a project that is ineligible in its own right",
			capability: ineligible,
			target:     composecap.Target{RegistryHost: "registry.example"},
			want:       composecap.AvailabilityIneligible,
			wantReason: "the Compose CLI is not installed on this agent",
		},
		{
			name:       "a target whose registry was never determined",
			capability: eligible([]string{"index.docker.io"}, true),
			target:     composecap.Target{},
			want:       composecap.AvailabilityNotReported,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got, reason := composecap.TargetAvailability(composecap.Query{
				ProtocolVersion: wire.ProtocolVersionComposeCapability,
				Capability:      testCase.capability,
				ReportSession:   live,
				CurrentSession:  live,
				ProjectName:     "media",
			}, testCase.target)

			if got != testCase.want {
				t.Errorf("availability = %q, want %q", got, testCase.want)
			}

			if reason != testCase.wantReason {
				t.Errorf("reason = %q, want %q", reason, testCase.wantReason)
			}
		})
	}
}
