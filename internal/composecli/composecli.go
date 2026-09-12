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

// Package composecli is the agent-side preflight for a Compose digest refresh: everything that must
// be true before `compose up` may run, checked against what this node can observe right now.
//
// The operation it guards is narrow — re-resolve one service's tag to whatever the registry now
// serves — and every check here exists to keep it that narrow. A refresh that ran against a project
// whose files the daemon reads differently, whose declaration has changed since Runhold looked,
// whose instances are mid-transition, or whose project-level network does not exist yet would not
// be a digest refresh at all: it would be a spec change, a scale change, or a resource-creating
// operation wearing one's clothes.
//
// Three properties shape the design.
//
// **Nothing is assumed from the controller's view of the world.** The dispatch binding says which
// image, platform and registry the controller decided against; the agent compares every one of them
// against what it observes and refuses on any mismatch. The single exception is
// AnonymouslyResolved, which records the outcome of a past controller-side registry check and is
// not an observable runtime fact — the agent consumes it as policy input and never pretends to
// re-derive it.
//
// **Every check is TOCTOU-sensitive, so Preflight is built to be run twice**: once when the
// operation is admitted, and again immediately before `up`. The declared-resource gate is the most
// time-sensitive of them and is additionally exposed on its own (CheckDeclaredResources) for the
// re-check that sits immediately before the command.
//
// **Refusals are a closed vocabulary.** A Reason is a value the rest of Runhold can route on, and
// the detail beside it is built from validated, derived values — never from CLI output, whose text
// is arbitrary and can quote the very environment values that must not escape.
package composecli

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/leinardi/runhold/internal/composeauth"
	"github.com/leinardi/runhold/internal/composeprobe"
	"github.com/leinardi/runhold/internal/composescan"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// Compose stamps these on what it creates. They are how an instance is tied to its service and a
// declared model key to a real object; nothing here matches by name.
const (
	labelProject         = "com.docker.compose.project"
	labelService         = "com.docker.compose.service"
	labelOneOff          = "com.docker.compose.oneoff"
	labelConfigHash      = "com.docker.compose.config-hash"
	labelContainerNumber = "com.docker.compose.container-number"
	labelNetwork         = "com.docker.compose.network"
	labelVolume          = "com.docker.compose.volume"
)

// statusRunning is the only container state a refresh target may be in. Every other state is either
// transitional (created, restarting, removing) or not a running instance at all (paused, exited,
// dead) — and `up` would *start* the ones that are merely stopped, turning a digest refresh into a
// deployment.
const statusRunning = "running"

// ErrRefused is the class of every preflight refusal. Like the probe's, it is a statement about the
// current state of the node and the project, not a transient failure — a retry against the same
// facts gets the same answer.
var ErrRefused = errors.New("compose refresh preflight refused")

// Reason is the closed vocabulary of refusals.
//
// Closed on purpose: these values reach the controller as disabled reasons and reach logs as a
// classification, and both need a set that can be enumerated, translated and reasoned about. A free
// string would put arbitrary CLI text on that path, which is exactly what this package refuses to do.
type Reason string

// Every reason one preflight can produce.
const (
	// ReasonBindingMismatch means the facts the controller decided against are not the facts the
	// agent observes now.
	ReasonBindingMismatch Reason = "binding-mismatch"
	// ReasonCLIUnavailable means the pinned Compose plugin is missing or unusable.
	ReasonCLIUnavailable Reason = "compose-cli-unavailable"
	// ReasonNoCredential means no usable credential exists for the registry the target image comes
	// from, and the controller did not resolve it anonymously.
	ReasonNoCredential Reason = "no-registry-credential"
	// ReasonProjectUnsupported means the project's own files are a shape this refresh cannot
	// account for — see composescan.
	ReasonProjectUnsupported Reason = "project-shape-unsupported"
	// ReasonFilesUnreadable means a configured project file cannot be read.
	ReasonFilesUnreadable Reason = "project-files-unreadable"
	// ReasonPathIdentityUnproven means the agent cannot show that a path names the same file to it
	// and to the daemon.
	ReasonPathIdentityUnproven Reason = "path-identity-unproven"
	// ReasonNoInstances means nothing on this node is running the target service.
	ReasonNoInstances Reason = "no-instances"
	// ReasonProjectNotConfigured means this node has no compose_projects entry for the project the
	// operation names. Distinct from a label mismatch: an unconfigured project is one Runhold was
	// never told about, and the answer is to configure it, not to look at the containers.
	ReasonProjectNotConfigured Reason = "project-not-configured"
	// ReasonNoTargetService means the operation names no Compose service to act on.
	ReasonNoTargetService Reason = "no-target-service"
	// ReasonOneOff means the target is a `compose run` invocation rather than a service instance.
	ReasonOneOff Reason = "one-off-container"
	// ReasonAmbiguousInstances means the instances cannot be told apart by container number.
	ReasonAmbiguousInstances Reason = "ambiguous-container-numbering"
	// ReasonNotAllRunning means at least one instance is stopped or mid-transition.
	ReasonNotAllRunning Reason = "instances-not-all-running"
	// ReasonDigestUnreadable means an instance's current image digest cannot be read, so there is
	// nothing to compare the digest after the refresh against. Refused before the command rather
	// than discovered after it: the same fact found afterwards would be an unknown outcome and a
	// quarantine, and a successful refresh does not deserve either because an image inspect lost a
	// race with a prune.
	ReasonDigestUnreadable Reason = "image-digest-unreadable"
	// ReasonResourceIdentityUnprovable means a project resource exists but nothing about it would
	// distinguish it from a replacement wearing its name, so the postcondition could not tell one
	// from the other.
	ReasonResourceIdentityUnprovable Reason = "resource-identity-unprovable"
	// ReasonInstancesChanged means the instances backing the service are no longer the ones the
	// preflight froze. Every check is TOCTOU-sensitive, and this is the one that invalidates all of
	// them at once: `--scale` would be pinned to a count that is no longer deployed, and the
	// postcondition would be compared against containers that are gone.
	ReasonInstancesChanged Reason = "instances-changed"
	// ReasonMixedImages means the instances do not all run the same image.
	ReasonMixedImages Reason = "instances-run-different-images"
	// ReasonImageMismatch means the running image is not the repository and tag Runhold checked.
	ReasonImageMismatch Reason = "image-reference-mismatch"
	// ReasonServiceNotDeclared means the project no longer declares the target service.
	ReasonServiceNotDeclared Reason = "service-not-declared"
	// ReasonConfigHashDrift means the declaration changed since the instances were created.
	ReasonConfigHashDrift Reason = "config-hash-drift"
	// ReasonDeclaredResourceMissing means a project-level network or volume the project declares
	// does not exist, or exists but cannot be proven to be this project's.
	ReasonDeclaredResourceMissing Reason = "declared-resource-missing"
	// ReasonCLIFailed means an allowlisted Compose invocation did not produce a usable answer.
	ReasonCLIFailed Reason = "compose-cli-failed"
	// ReasonRefreshInFlight means this node is already running a refresh for the same service. The
	// duplicate is refused rather than queued: waiting behind the first would start it at the worst
	// possible instant, right after the first was force-killed and while the daemon may still be
	// finishing it.
	ReasonRefreshInFlight Reason = "refresh-in-flight"
	// ReasonDaemonEndpointUnsupported means the agent's Docker endpoint is not one a child process
	// can be pinned to. v0.6 supports a unix socket only; reconstructing a TCP or TLS endpoint and
	// its material for a child is later work, and falling back to the default socket would mutate a
	// different engine than the one Runhold inspected.
	ReasonDaemonEndpointUnsupported Reason = "daemon-endpoint-unsupported"
)

// RefusalError is one refusal: why, and a detail built only from validated derived values.
type RefusalError struct {
	Reason Reason
	Detail string
}

func (r *RefusalError) Error() string {
	return fmt.Sprintf("%s: %s: %s", ErrRefused, r.Reason, r.Detail)
}

func (*RefusalError) Unwrap() error { return ErrRefused }

func refuse(reason Reason, format string, args ...any) error {
	return &RefusalError{Reason: reason, Detail: fmt.Sprintf(format, args...)}
}

// ReasonOf reports the refusal reason carried by err, and whether it carried one.
func ReasonOf(err error) (Reason, bool) {
	if refusal, ok := errors.AsType[*RefusalError](err); ok {
		return refusal.Reason, true
	}

	return "", false
}

// Binding is what the controller decided this operation is about.
//
// It is a typed value rather than generic string parameters because every field is compared against
// something specific, and three of the four are re-verified against what the agent observes. The
// fourth is not, and the comment on it says why.
type Binding struct {
	// ImageRef is the reference the controller resolved and checked. Compared against what the
	// instances actually run.
	ImageRef string
	// PlatformOS and PlatformArch are the platform the controller checked the image for. A node can
	// run containers of another platform under emulation, so this is compared against the
	// container's own platform, never the node's.
	PlatformOS   string
	PlatformArch string
	// RegistryHost is the normalized registry the image comes from, used to decide which credential
	// the pull needs. Compared against the registry of the observed image reference.
	RegistryHost string
	// AnonymouslyResolved records that a past controller-side registry check succeeded with no
	// credential matched (image_checks.anonymous). It is trusted controller evidence, not an
	// observable runtime fact: nothing the agent can see now would establish it, so the agent
	// consumes it as policy input and never re-derives it.
	AnonymouslyResolved bool
}

// Target is the Compose service this operation is for.
type Target struct {
	Project string
	Service string
}

// Bind turns a dispatched request into the target and binding the preflight checks against.
//
// A version this build does not understand refuses outright rather than being read for the fields
// it recognizes. A binding is the set of facts a mutation is authorized against, and acting on the
// understood half of one means running against facts nobody checked — which is the failure the
// binding exists to prevent, arriving through the schema instead of through the world.
func Bind(request *wire.ComposeRefreshRequest) (Target, Binding, error) {
	if request == nil {
		return Target{}, Binding{}, refuse(ReasonBindingMismatch,
			"the dispatched action carries no Compose refresh binding")
	}

	if request.Version <= 0 || request.Version > wire.ComposeRefreshRequestVersion {
		return Target{}, Binding{}, refuse(
			ReasonBindingMismatch,
			"the Compose refresh binding is schema version %d, which this agent does not understand",
			request.Version,
		)
	}

	target := Target{Project: request.Project, Service: request.Service}

	binding := Binding{
		ImageRef:            request.Binding.ImageRef,
		PlatformOS:          request.Binding.PlatformOS,
		PlatformArch:        request.Binding.PlatformArch,
		RegistryHost:        request.Binding.RegistryHost,
		AnonymouslyResolved: request.Binding.AnonymouslyResolved,
	}

	return target, binding, nil
}

// Options is everything the preflight needs from the process around it. It mirrors
// composereport.Options deliberately: capability reporting and preflight ask the same questions of
// the same environment, and two different answers to "can this agent read this project" would be a
// bug wearing a design.
type Options struct {
	// Project is the configured entry for Target.Project. Its presence is the authoritative gate:
	// without a configured entry there is no refresh, whatever the labels say.
	Project config.ComposeProjectConfig
	// Run executes a command and returns its stdout, bounded.
	Run composeprobe.Runner
	// PluginPath is the pinned Compose plugin. Empty falls back to the agent image's own location.
	PluginPath string
	// Environment is where the agent runs, for the path-identity proof.
	Environment composeprobe.Environment
	// DockerConfig is the validated operator Docker config, or nil when none could be loaded — in
	// which case only an anonymously-resolved image may be refreshed.
	DockerConfig *composeauth.Config
	// Limits bounds the Compose file scan.
	Limits composescan.Limits
}

// Facts is what the agent observes on this node right now. Passed in rather than fetched here so
// that one collection serves the whole preflight: two checks reading the world at two moments is
// the failure this operation is most exposed to.
type Facts struct {
	// Containers is every container on this engine, not only the target's — the target set is
	// derived here, because which containers back a service is itself one of the answers.
	Containers []dockerclient.ContainerInfo
	Networks   []dockerclient.NetworkInfo
	Volumes    []dockerclient.VolumeInfo
}

// Result is what a passing preflight establishes, including the values the execution step must
// carry forward rather than recompute.
type Result struct {
	// ContainerIDs are the instances backing the service, sorted. The frozen target set.
	ContainerIDs []string
	// Scale is the observed running count, frozen here. `up` is invoked with it pinned, because
	// Compose's own ServiceHash excludes scale — a file edit taking replicas 1→2 leaves the hash
	// equal, and an unpinned `up` would quietly add a container.
	Scale int
	// ConfigHash is the parity value both sides agreed on.
	ConfigHash string
	// ImageRef is the reference every instance runs.
	ImageRef string
	// DeclaredNetworks and DeclaredVolumes are the project's declared model keys, each proven to
	// exist with Compose identity.
	DeclaredNetworks []string
	DeclaredVolumes  []string
	// Resources is the identity of every one of those objects at the moment the check ran. It is
	// what the postcondition compares against: container inspection cannot see a network or volume
	// that was created, deleted or replaced while `up` ran, so without a before-image the operation
	// would report success over a mutation it never reported at all.
	Resources ResourceSnapshot
	// Plugin is the absolute path of the pinned Compose plugin this preflight resolved, carried so
	// the execution step runs the binary the checks were made against rather than resolving one of
	// its own.
	Plugin string
}

// Preflight verifies everything that must hold before a Compose digest refresh may run, and returns
// what a passing run establishes.
//
// The order is deliberate: the cheapest disqualifying facts first, then the ones that cost a
// process, so a project that can never be refreshed does not pay for a CLI invocation to find out.
//
// **Two kinds of failure, and callers must tell them apart.** A refusal carries a Reason
// (ReasonOf reports it) and is a verdict: it becomes the workload's disabled reason, and a retry
// against the same facts gets the same answer. Anything else — an agent shutting down, an operation
// whose deadline expired — is an ordinary error with no Reason, says nothing about the project, and
// must not be recorded as one.
func Preflight(
	ctx context.Context,
	opts *Options,
	target Target,
	binding Binding,
	facts *Facts,
) (*Result, error) {
	err := checkConfiguredProject(opts, target)
	if err != nil {
		return nil, err
	}

	instances, err := collectInstances(facts, opts.Project.ProjectName, target.Service)
	if err != nil {
		return nil, err
	}

	// 0, 5, 6: the observed facts, checked before anything is executed.
	observed, err := checkInstances(instances)
	if err != nil {
		return nil, err
	}

	err = checkBinding(binding, observed)
	if err != nil {
		return nil, err
	}

	// 1: the CLI and the credential the pull will need.
	plugin, err := requireCLI(ctx, opts, binding)
	if err != nil {
		return nil, err
	}

	// 2, 3, 6a: the project's own files — shape, readability, and whether they mean the same file
	// to the daemon.
	scan, err := checkProjectFiles(ctx, opts, target)
	if err != nil {
		return nil, err
	}

	// 6 (membership) and 7: what the project says about this service right now.
	hash, err := checkDeclaration(ctx, opts, plugin, target, observed)
	if err != nil {
		return nil, err
	}

	// 8: every declared project resource already exists, with proven Compose identity.
	declared, err := checkDeclaredResources(ctx, opts, plugin, target, facts, scan)
	if err != nil {
		return nil, err
	}

	return &Result{
		ContainerIDs:     observed.ids,
		Scale:            len(observed.ids),
		ConfigHash:       hash,
		ImageRef:         observed.imageRef.value,
		DeclaredNetworks: declared.networks,
		DeclaredVolumes:  declared.volumes,
		Resources:        declared.snapshot,
		Plugin:           plugin,
	}, nil
}

// CheckDeclaredResources re-runs check 8 on its own.
//
// It exists for the moment immediately before `up`: the whole gate is TOCTOU-sensitive, and this is
// the check whose subject can change without anything about the project or its containers changing
// — an operator or a prune removing a project network between admission and execution is exactly
// how a digest refresh becomes a resource-creating operation.
//
// It returns the same two kinds of failure Preflight does: a Reason-carrying refusal, or an
// ordinary error that says nothing about the project. On success it returns the identity snapshot
// taken at that instant, which is the before-image the postcondition is judged against.
func CheckDeclaredResources(
	ctx context.Context,
	opts *Options,
	target Target,
	facts *Facts,
) (ResourceSnapshot, error) {
	err := checkConfiguredProject(opts, target)
	if err != nil {
		return ResourceSnapshot{}, err
	}

	plugin, err := composeprobe.RequirePlugin(opts.PluginPath)
	if err != nil {
		return ResourceSnapshot{}, refuse(ReasonCLIUnavailable,
			"the pinned Compose plugin is not usable")
	}

	// The project's files are read again rather than carried over from the admitting preflight:
	// which resources are external is a property of the file, and the file is one of the things
	// that can have changed since.
	scan, err := scanProject(ctx, opts)
	if err != nil {
		return ResourceSnapshot{}, err
	}

	declared, err := checkDeclaredResources(ctx, opts, plugin, target, facts, scan)
	if err != nil {
		return ResourceSnapshot{}, err
	}

	return declared.snapshot, nil
}

// checkConfiguredProject is the gate every other check stands behind: an explicit operator
// configuration entry, matching the project the operation names.
//
// Labels corroborate identity later; they never establish it. A container can carry any project
// label anything cared to set, and acting on one Runhold was never configured for would be acting
// on a deployment nobody told it about.
func checkConfiguredProject(opts *Options, target Target) error {
	if opts.Project.ProjectName == "" || opts.Project.ProjectName != target.Project {
		return refuse(ReasonProjectNotConfigured,
			"no configured Compose project named %q on this node", safeName(target.Project))
	}

	if target.Service == "" {
		return refuse(ReasonNoTargetService, "the operation names no Compose service")
	}

	return nil
}

// sortedUnique is the shape every derived name list leaves in: deterministic, and with the
// duplicates a caller would otherwise have to reason about already gone.
func sortedUnique(values []string) []string {
	seen := make(map[string]bool, len(values))
	result := make([]string, 0, len(values))

	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" || seen[trimmed] {
			continue
		}

		seen[trimmed] = true

		result = append(result, trimmed)
	}

	sort.Strings(result)

	return result
}
