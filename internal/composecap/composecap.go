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

// Package composecap is the contract between an agent's Compose capability report and the
// controller's decision about whether to offer a refresh.
//
// Two states this package exists to keep apart. An agent that predates capability reporting will
// never send one, and the answer is to upgrade it. An agent that supports it but has not reported
// yet resolves on its own within a heartbeat. Both look identical if you only check whether a
// report is present, which is why the agent's advertised protocol version — what it says, not what
// it omits — is what tells them apart, and why neither ever reads as eligible in the meantime.
package composecap

import (
	"errors"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/leinardi/runhold/internal/registry/hostnorm"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// Bounds cap what one report may carry. A report that exceeds them is not rejected outright — that
// would lose the projects it did carry — it is marked incomplete, which is the state the caller
// already refuses to treat as authoritative.
const (
	// MaxProjects is the number of Compose projects one agent may report on.
	MaxProjects = 64
	// MaxCredentialHosts is the number of registry hosts one agent may report credentials for.
	MaxCredentialHosts = 64
	// MaxReasonBytes bounds every human-readable reason. Reasons quote paths and CLI output, both
	// operator-controlled, and an unbounded one would travel into the database and out to the API.
	MaxReasonBytes = 512
	// MaxProjectNameBytes bounds a project name, which is likewise operator-controlled.
	MaxProjectNameBytes = 255
	// MaxCommandArgs and MaxCommandArgBytes bound the reported command. The argv is built from
	// operator-configured paths, so both its length and each element are that operator's to choose
	// and neither is this controller's to store unbounded. A command past either bound is dropped
	// rather than truncated: half a command shown in a confirmation dialog would describe an
	// operation nobody is about to run.
	MaxCommandArgs     = 64
	MaxCommandArgBytes = 512
	// MaxInvocationBytes bounds one project's whole invocation, so the per-element limits cannot
	// multiply into a report no connection can carry.
	MaxInvocationBytes = 8 * 1024
)

// errBlankHost marks an advertised credential with no host. It is never returned to a caller — it
// only routes a blank entry into the same "the set is no longer authoritative" path as a malformed
// one.
var errBlankHost = errors.New("registry host is blank")

// Availability is the controller's answer about whether Compose refresh can be offered.
type Availability string

const (
	// AvailabilityEligible means this agent reported, this session, that it can refresh the project.
	AvailabilityEligible Availability = "eligible"
	// AvailabilityIneligible means the agent reported and said no, with a reason.
	AvailabilityIneligible Availability = "ineligible"
	// AvailabilityNotReported means a supporting agent has not sent its report yet. Transient: it
	// resolves on its own, so it is never presented as something to fix.
	AvailabilityNotReported Availability = "capability-not-yet-reported"
	// AvailabilityUnsupported means the agent's own advertised protocol version predates capability
	// reporting. Permanent and actionable: upgrade the agent.
	AvailabilityUnsupported Availability = "agent-version-unsupported"
)

// Capability is a sanitized capability report, as persisted and as read back.
type Capability struct {
	CLIVersion                  string    `json:"cliVersion,omitempty"`
	CLIReason                   string    `json:"cliReason,omitempty"`
	Projects                    []Project `json:"projects,omitempty"`
	CapabilityComplete          bool      `json:"capabilityComplete"`
	CapabilityIncompleteReason  string    `json:"capabilityIncompleteReason,omitempty"`
	CredentialHosts             []string  `json:"credentialHosts,omitempty"`
	CredentialsComplete         bool      `json:"credentialsComplete"`
	CredentialsIncompleteReason string    `json:"credentialsIncompleteReason,omitempty"`
}

// Project is one project's sanitized capability.
type Project struct {
	ProjectName     string `json:"projectName"`
	RefreshEligible bool   `json:"refreshEligible"`
	Reason          string `json:"reason,omitempty"`
	// Invocation is what the agent would run this project with, absent only the service and its
	// instance count. It is what a confirmation dialog's command is rendered from — through the
	// same argv builder the child process is started with, so the two cannot describe different
	// commands.
	Invocation *Invocation `json:"invocation,omitempty"`
}

// Invocation is the project half of a refresh command, as the agent reported it.
type Invocation struct {
	Plugin      string   `json:"plugin"`
	WorkingDir  string   `json:"workingDir"`
	ConfigFiles []string `json:"configFiles,omitempty"`
	EnvFiles    []string `json:"envFiles,omitempty"`
	Profiles    []string `json:"profiles,omitempty"`
}

// Sanitize turns what an agent sent into what the controller is willing to store.
//
// Everything here is a bound applied to a remote party's input, not a formality: an agent is
// authenticated, but it is still a separate program reporting operator-controlled strings, and the
// values land in the database and then in an API response. Over-long lists are truncated and the
// report marked incomplete rather than dropped, since the projects that did arrive are still true;
// over-long strings are trimmed; a report whose schema version this build does not understand is
// refused entirely, because guessing at an unknown shape is how a newer agent's meaning gets
// silently reinterpreted.
func Sanitize(report *wire.ComposeCapability) (*Capability, bool) {
	if report == nil || report.Version <= 0 || report.Version > wire.ComposeCapabilityVersion {
		return nil, false
	}

	capability := &Capability{
		CLIVersion:                  truncate(report.CLIVersion, MaxReasonBytes),
		CLIReason:                   truncate(report.CLIReason, MaxReasonBytes),
		CapabilityComplete:          report.CapabilityComplete,
		CapabilityIncompleteReason:  truncate(report.CapabilityIncompleteReason, MaxReasonBytes),
		CredentialsComplete:         report.CredentialsComplete,
		CredentialsIncompleteReason: truncate(report.CredentialsIncompleteReason, MaxReasonBytes),
	}

	projects := report.Projects
	if len(projects) > MaxProjects {
		projects = projects[:MaxProjects]
		capability.CapabilityComplete = false
		capability.CapabilityIncompleteReason = incompleteReason(
			capability.CapabilityIncompleteReason,
			"the agent reported more than the maximum number of projects")
	}

	seen := make(map[string]bool, len(projects))

	for _, project := range projects {
		name := truncate(strings.TrimSpace(project.ProjectName), MaxProjectNameBytes)

		// A nameless project cannot be matched to a workload, and a repeated one would leave two
		// answers for the same question with nothing to choose between them.
		if name == "" || seen[name] {
			capability.CapabilityComplete = false
			capability.CapabilityIncompleteReason = incompleteReason(
				capability.CapabilityIncompleteReason,
				"the agent reported a project with no name, or the same project twice")

			continue
		}

		seen[name] = true

		capability.Projects = append(capability.Projects, Project{
			ProjectName:     name,
			RefreshEligible: project.RefreshEligible,
			Reason:          truncate(project.Reason, MaxReasonBytes),
			Invocation:      sanitizeInvocation(project.Invocation),
		})
	}

	sanitizeCredentials(capability, report.CredentialHosts)

	return capability, true
}

// sanitizeInvocation bounds the reported invocation, or drops it whole.
//
// Dropped rather than trimmed, and that is the difference that matters: this is rendered to an
// operator as "here is what will run", and an invocation missing one of its config files would
// describe a different command than the one being authorized. An absent one costs the dialog a
// detail; a wrong one costs it its only purpose.
func sanitizeInvocation(reported *wire.ComposeProjectInvocation) *Invocation {
	if reported == nil {
		return nil
	}

	total := 0

	for _, list := range [][]string{
		{reported.Plugin, reported.WorkingDir},
		reported.ConfigFiles,
		reported.EnvFiles,
		reported.Profiles,
	} {
		if len(list) > MaxCommandArgs {
			return nil
		}

		for _, value := range list {
			if value == "" || utf8.RuneCountInString(value) > MaxCommandArgBytes {
				return nil
			}

			total += len(value)
		}
	}

	// A whole-invocation bound on top of the per-element one. Sixty-four projects each at the
	// element limits would be a report far past what one message may carry, and a report that large
	// does not get refused politely — it drops the connection.
	if total > MaxInvocationBytes {
		return nil
	}

	return &Invocation{
		Plugin:      reported.Plugin,
		WorkingDir:  reported.WorkingDir,
		ConfigFiles: slices.Clone(reported.ConfigFiles),
		EnvFiles:    slices.Clone(reported.EnvFiles),
		Profiles:    slices.Clone(reported.Profiles),
	}
}

// sanitizeCredentials normalizes the advertised registry hosts and drops what cannot be one.
//
// Normalization is what makes the set comparable at all: the controller matches it against a
// workload's own registry host, and "index.docker.io", "docker.io" and "https://index.docker.io/v1/"
// all name the same registry while comparing unequal as strings.
func sanitizeCredentials(capability *Capability, hosts []string) {
	if len(hosts) > MaxCredentialHosts {
		hosts = hosts[:MaxCredentialHosts]
		capability.CredentialsComplete = false
		capability.CredentialsIncompleteReason = incompleteReason(
			capability.CredentialsIncompleteReason,
			"the agent reported more than the maximum number of registry hosts")
	}

	seen := make(map[string]bool, len(hosts))

	for _, host := range hosts {
		// A blank host normalizes to Docker Hub, which is right for an image reference that names
		// no registry and wrong for an advertised credential: an empty entry in the agent's config
		// would silently claim a Docker Hub credential nobody configured.
		normalized, err := hostnorm.Normalize(host)
		if strings.TrimSpace(host) == "" {
			err = errBlankHost
		}

		if err != nil {
			// Dropping it silently would understate what the agent has, so the set stops being
			// authoritative — the caller then refuses to conclude a credential is missing.
			capability.CredentialsComplete = false
			capability.CredentialsIncompleteReason = incompleteReason(
				capability.CredentialsIncompleteReason,
				"the agent reported a registry host that could not be normalized")

			continue
		}

		if seen[normalized] {
			continue
		}

		seen[normalized] = true

		capability.CredentialHosts = append(capability.CredentialHosts, normalized)
	}

	sort.Strings(capability.CredentialHosts)
}

// Query is everything the controller knows when it asks whether refresh may be offered.
//
// The two session fields are not optional context: capability is a fact about one connection, and
// the hub clears the stored report on connect and on disconnect precisely so a report can never
// outlive its session. Carrying both here means the check cannot be forgotten by a caller that
// loads the row and asks the question -- a clear that failed and was logged, or a row read
// concurrently with a reconnect, still cannot produce an eligible answer.
type Query struct {
	// ProtocolVersion is what the agent advertised about itself in Hello.
	ProtocolVersion int
	// Capability is the stored report, nil when none is stored.
	Capability *Capability
	// ReportSession is the hub session that reported Capability.
	ReportSession string
	// CurrentSession is the agent's live session, empty when the agent is not connected.
	CurrentSession string
	// ProjectName is the Compose project being asked about.
	ProjectName string
}

// ProjectAvailability answers whether refresh may be offered for one project on one agent.
func ProjectAvailability(query Query) (availability Availability, reason string) {
	// Liveness first, and the order matters. The stored protocol version is a claim the agent makes
	// in Hello, so it is only a claim once the agent has connected: an enrolled agent that has
	// never dialed in, or one whose Hello write was lost, carries the default 0 -- which is the
	// absence of a claim, not the claim "I speak nothing". Reading it as unsupported would tell an
	// operator to upgrade a current agent, which is the exact conflation the protocol version was
	// introduced to remove.
	if query.CurrentSession == "" {
		return AvailabilityNotReported, ""
	}

	// Past that point the agent has completed Hello, so what it said about itself is trustworthy,
	// and a connected pre-v0.6 agent correctly reads as permanently unsupported.
	if query.ProtocolVersion < wire.ProtocolVersionComposeCapability {
		return AvailabilityUnsupported, ""
	}

	capability := query.Capability
	if capability == nil {
		return AvailabilityNotReported, ""
	}

	// A report from a session that has been replaced describes a connection that no longer exists.
	// Reported as not-yet-reported rather than ineligible, because nothing here is a decision about
	// the project.
	if query.ReportSession != query.CurrentSession {
		return AvailabilityNotReported, ""
	}

	for _, project := range capability.Projects {
		if project.ProjectName != query.ProjectName {
			continue
		}

		if project.RefreshEligible {
			return AvailabilityEligible, ""
		}

		return AvailabilityIneligible, project.Reason
	}

	// The project is not in the report. If the report is complete that is an answer — this agent
	// has no such project configured, so it cannot refresh it. If it is incomplete the absence
	// means nothing at all, and saying "ineligible" would present a truncation as a decision.
	if !capability.CapabilityComplete {
		return AvailabilityNotReported, ""
	}

	return AvailabilityIneligible, "the agent has no Compose configuration for this project"
}

// Target is one workload's registry facts, as the controller decided them: the image's normalized
// registry host, and whether a past controller-side check resolved that image without credentials.
//
// AnonymouslyResolved is evidence, not an observation — it comes from image_checks.anonymous, which
// records the outcome of a registry check the controller performed. Nothing about a running
// container reveals it, which is why it travels with the decision rather than being re-derived.
type Target struct {
	RegistryHost        string
	AnonymouslyResolved bool
}

// TargetAvailability answers whether refresh may be offered for one workload on one agent.
//
// Two facts of different scope, resolved in the order that keeps them from contaminating each
// other. Project capability comes first and is answered alone: a project that cannot be refreshed
// at all is not additionally a credential problem, and a project's reason must never say anything
// about a registry, since one project routinely mixes public and private images and a
// project-scoped answer cannot be true of both.
//
// Only once the project is eligible does the workload's own registry decide, and a missing
// credential surfaces here — attached to the workload, naming the host an operator has to configure.
func TargetAvailability(query Query, target Target) (availability Availability, reason string) {
	availability, reason = ProjectAvailability(query)
	if availability != AvailabilityEligible {
		return availability, reason
	}

	// A public image needs no credential on the agent, and requiring one would deny refresh to the
	// common case.
	if target.AnonymouslyResolved {
		return AvailabilityEligible, ""
	}

	// Normalized once, here, so the reason names one registry however the image spelled it -- and
	// so a host that is not a host is answered before it can be presented as a missing credential.
	normalized, ok := normalizeHost(target.RegistryHost)
	if !ok {
		return AvailabilityNotReported, ""
	}

	held, authoritative := HoldsCredentialFor(query.Capability, normalized)
	if held {
		return AvailabilityEligible, ""
	}

	// Not known to hold one is not the same as known not to: an incomplete host set can only
	// understate what the agent has, and presenting that as a missing credential would tell an
	// operator to configure something that is already there.
	if !authoritative {
		return AvailabilityNotReported, ""
	}

	return AvailabilityIneligible,
		"the agent holds no registry credential for " + normalized
}

// HoldsCredentialFor answers whether the agent advertised a credential for a registry.
//
// The second return is what keeps an incomplete set from being read as authoritative: false with
// authoritative=false means "not known to have one", never "known not to have one", and the caller
// must report capability-not-yet-reported rather than concluding a credential is missing.
func HoldsCredentialFor(capability *Capability, registryHost string) (held, authoritative bool) {
	if capability == nil {
		return false, false
	}

	normalized, ok := normalizeHost(registryHost)
	if !ok {
		return false, false
	}

	if slices.Contains(capability.CredentialHosts, normalized) {
		// A match is a match whether or not the set is complete: truncation can only omit
		// hosts, never invent one.
		return true, true
	}

	return false, capability.CredentialsComplete
}

// normalizeHost canonicalizes a registry host, and refuses a blank one rather than folding it.
//
// A blank host normalizes to Docker Hub, which is right for an image reference naming no registry
// and wrong for a lookup: a caller that never determined the registry would be answered about one
// it did not ask about, and answered yes whenever the agent holds a Hub credential.
func normalizeHost(registryHost string) (normalized string, ok bool) {
	if strings.TrimSpace(registryHost) == "" {
		return "", false
	}

	normalized, err := hostnorm.Normalize(registryHost)
	if err != nil {
		return "", false
	}

	return normalized, true
}

// incompleteReason keeps the first reason and notes that others followed, rather than growing one
// string per problem.
func incompleteReason(existing, reason string) string {
	if existing == "" {
		return reason
	}

	if strings.HasSuffix(existing, " (and more)") {
		return existing
	}

	return existing + " (and more)"
}

// truncate cuts to a byte budget without splitting a rune, since a half rune would come back out
// of JSON as a replacement character in an operator-facing name.
func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}

	cut := limit
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}

	return value[:cut]
}
