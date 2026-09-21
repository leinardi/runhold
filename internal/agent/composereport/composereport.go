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

// Package composereport builds the Compose capability an agent reports about itself.
//
// It answers two separate questions on every heartbeat, and keeps them separate. Per project: can
// this agent run a refresh here at all — is the CLI there, does the project's shape allow it, are
// its files readable, and does every path it depends on mean the same file to the agent and to the
// daemon. Per registry: which hosts does this agent hold a credential for. One project routinely
// mixes public and private images, so a single per-project flag could not carry the second answer
// without being wrong about half the project's services.
//
// It is re-evaluated on every heartbeat because capability decays: a CLI can go missing, a file's
// permissions can change. The Compose plugin is resolved and stamped on every heartbeat but executed
// for its version only when the resolved binary changes, and at least hourly. Two things are fixed
// for the life of the process and are not re-read. The agent's own configuration is loaded once at
// startup, so a project added to the config takes effect on restart. The agent's own container
// environment -- whether it is containerized, which container, and that container's mounts -- is
// established once, the first time it is established completely: a container's mounts are set when
// it is created, so changing them is a recreate, which is a new process.
package composereport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/leinardi/runhold/internal/composeauth"
	"github.com/leinardi/runhold/internal/composeprobe"
	"github.com/leinardi/runhold/internal/composescan"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// maxProjects mirrors the controller's own bound. Truncating here rather than letting the
// controller do it means the agent is the one that knows the report is partial, and can say so.
const maxProjects = 64

// MountLookup returns the mounts of the agent's own container. It is injected rather than called
// directly so this package needs no Docker client, and so a native agent — which has no container
// to inspect — simply has none.
type MountLookup func(ctx context.Context, containerID string) ([]composeprobe.Mount, error)

// Options is everything the builder needs from the process around it.
type Options struct {
	// Projects is the agent's configured Compose projects, keyed as the config keys them.
	Projects map[string]config.ComposeProjectConfig
	// Run executes a command; the CLI probe uses it.
	Run composeprobe.Runner
	// PluginPath is where the pinned Compose plugin is installed. Empty means the agent image's own
	// location; the probe falls back to plugin resolution only when nothing is installed there.
	PluginPath string
	// Root is the filesystem root containerization is judged from — "/" in production.
	Root string
	// Mounts inspects the agent's own container. nil means the agent cannot inspect itself, which
	// is refused rather than assumed safe whenever it is also containerized.
	Mounts MountLookup
	// DockerConfigDir is the operator's DOCKER_CONFIG directory, read only for the registry hosts
	// its inline auths entries name. Its contents are never logged, never reported, never copied.
	DockerConfigDir string
	// DockerHost is the endpoint the agent's own Docker client resolved. A refresh pins its child
	// process to it, so an endpoint no child can be pinned to makes every project on this agent
	// ineligible — reported here rather than discovered after a dispatch that then fails.
	DockerHost string
	// Limits bounds the Compose file scan.
	Limits composescan.Limits
	// Now is the clock cached answers are aged and stamps judged against; nil means time.Now.
	Now func() time.Time
}

// Builder produces one capability report per call.
type Builder struct {
	options Options

	// envMu guards env, the agent's environment once it has been established completely. Never held
	// across detection, which inspects the agent's own container through the daemon.
	envMu sync.Mutex
	env   *composeprobe.Environment
	// cliMu guards cli, the last Compose CLI version and the plugin file it was probed from. Never
	// held across the probe, which forks the plugin.
	cliMu sync.Mutex
	cli   *cliEntry
	// cliFlight makes concurrent reports that miss the cache share one fork of the same plugin.
	cliFlight singleflight.Group

	// declMu guards decl, each project's last successful enumeration keyed by its config key.
	// Never held across the enumeration, which forks the plugin.
	declMu sync.Mutex
	decl   map[string]*declEntry

	// envFlight makes concurrent cold reports -- an old and a new session's heartbeats overlapping
	// -- share one detection, so "once per process" holds without holding envMu across it.
	envFlight singleflight.Group
}

// New returns a Builder. Projects may be empty, in which case the agent reports a capability with
// no projects — which is a real answer ("Compose refresh is not configured here"), not an absence.
func New(options *Options) *Builder {
	if options.Root == "" {
		options.Root = "/"
	}

	if options.Limits == (composescan.Limits{}) {
		options.Limits = composescan.DefaultLimits()
	}

	if options.Now == nil {
		options.Now = time.Now
	}

	return &Builder{options: *options}
}

// Build evaluates capability now.
//
// It never returns nil: an agent that supports capability reporting always has an answer, and
// reporting nothing would be indistinguishable from an agent that cannot report at all — the one
// conflation this whole mechanism exists to remove.
func (b *Builder) Build(ctx context.Context) *wire.ComposeCapability {
	report := &wire.ComposeCapability{
		Version:             wire.ComposeCapabilityVersion,
		CapabilityComplete:  true,
		CredentialsComplete: true,
	}

	// Resolved once per report and used for everything that names the plugin: the version cache's
	// key, the probe, and every project's invocation. Resolving again for any of them could pick a
	// plugin that appeared in between and report one binary's version under another's path.
	plugin, pluginErr := composeprobe.RequirePlugin(b.pluginPath())

	cliVersion, cliErr := b.cliVersion(ctx, plugin, pluginErr)
	report.CLIVersion = cliVersion

	// Validated once per report, and the refusal it can produce is project-scoped even though the
	// file is registry-scoped: a config Runhold will not hand to the CLI is a config no invocation
	// on this agent can use, so every project is genuinely unrefreshable until it is fixed.
	dockerConfig, configErr := composeauth.Load(b.options.DockerConfigDir)

	// Every reason a report is partial is collected and joined once, rather than each writing the
	// single reason field: a config that both exceeds the project cap and times out on some of what
	// it did evaluate has two things wrong with it, and whichever wrote last would be the only one
	// the operator ever saw.
	var incomplete []string

	// Three agent-scoped refusals, each of which makes every project unrefreshable on its own, so
	// they are joined once and every project carries whichever of them holds.
	endpointErr := composeprobe.ProbeDaemonEndpoint(b.options.DockerHost)

	agentErr := errors.Join(cliErr, configErr, endpointErr)

	// A CLI probe that was interrupted rather than refused says nothing about Compose, so it cannot
	// answer a project on its own -- but a refused Docker config still can, and it is permanent. A
	// probe that timed out alongside it must not swallow it: the operator would be shown
	// capability-not-yet-reported, which reads as transient, for something that will never resolve.
	if cliErr != nil && !isRefusal(cliErr) {
		report.CapabilityComplete = false

		incomplete = append(incomplete, "the Compose CLI could not be probed in time")

		// Every *permanent* refusal has to survive this branch. Bailing out while one is standing
		// would report it as capability-not-yet-reported — transient, resolves on its own — for a
		// condition that resolves only when an operator changes something and restarts the agent.
		if configErr == nil && endpointErr == nil {
			report.CapabilityIncompleteReason = strings.Join(incomplete, "; ")

			reportCredentials(report, dockerConfig, configErr)

			return report
		}

		// The CLI answer is unknown, so only the permanent refusals are what each project carries.
		agentErr = errors.Join(configErr, endpointErr)
	} else if cliErr != nil {
		report.CLIReason = cliErr.Error()
	}

	// Probed only when there is something left to prove: an agent-scoped refusal answers every
	// project without inspecting a single path, and inspecting the agent's own container costs a
	// call to the daemon.
	var environment composeprobe.Environment

	if agentErr == nil {
		environment = b.environment(ctx)
	}

	// Named, not counted. A project that consistently exceeds the evaluation budget is omitted on
	// every heartbeat, so its state reads as transient forever; an operator who is never told which
	// project it is has nothing to act on.
	var unevaluated []string

	for _, key := range sortedKeys(b.options.Projects) {
		if len(report.Projects) >= maxProjects {
			report.CapabilityComplete = false

			incomplete = append(incomplete, fmt.Sprintf(
				"more than %d Compose projects are configured; the rest are not reported",
				maxProjects))

			break
		}

		project := b.options.Projects[key]

		// Evaluated once, not once per field: the checks read files and shell out, and a report
		// whose flag and reason came from two separate evaluations could disagree with itself.
		err := b.projectError(ctx, &project, environment, agentErr)

		// Only a refusal is an answer. Anything else -- a deadline, a canceled agent shutting down
		// -- is this evaluation failing, not the project being unrefreshable, and reporting it as
		// ineligible would show a timeout as a settled decision that an operator would then go
		// looking for a cause of. Omitted and flagged instead, which reads as
		// capability-not-yet-reported: transient, offers nothing, resolves on the next heartbeat.
		if err != nil && !isRefusal(err) {
			report.CapabilityComplete = false

			unevaluated = append(unevaluated, project.ProjectName)

			continue
		}

		reason := ""
		if err != nil {
			reason = singleLine(err.Error())
		}

		report.Projects = append(report.Projects, wire.ComposeProjectCapability{
			ProjectName:     project.ProjectName,
			RefreshEligible: reason == "",
			Reason:          reason,
			Invocation:      invocation(&project, plugin, pluginErr),
		})
	}

	if len(unevaluated) > 0 {
		incomplete = append(incomplete, "these projects could not be evaluated in time: "+
			strings.Join(boundedNames(unevaluated), ", "))
	}

	report.CapabilityIncompleteReason = strings.Join(incomplete, "; ")

	reportCredentials(report, dockerConfig, configErr)

	return report
}

// singleLine keeps a reason to one line. Two refusals can hold at once — a missing CLI and a Docker
// config that will not be handed to it — and joining them yields a multi-line error, which reads as
// a truncated sentence everywhere a reason is rendered: a log line, a table cell, an API field.
func singleLine(reason string) string {
	return strings.ReplaceAll(reason, "\n", "; ")
}

// boundedNames keeps a reason readable when many projects time out at once.
func boundedNames(names []string) []string {
	const maxNamed = 8

	if len(names) <= maxNamed {
		return names
	}

	return append(names[:maxNamed:maxNamed], fmt.Sprintf("and %d more", len(names)-maxNamed))
}

// isRefusal reports whether an error is a decision about the project rather than a failure of this
// evaluation. Scan, probe and Docker-config refusals are all permanent by construction: they will
// say the same thing on the next heartbeat, and the project is genuinely unrefreshable until
// something changes.
func isRefusal(err error) bool {
	return errors.Is(err, composescan.ErrRefused) ||
		errors.Is(err, composeprobe.ErrRefused) ||
		errors.Is(err, composeauth.ErrRefused)
}

// pluginPath is where this agent expects the pinned Compose plugin. Empty in Options means the
// image's own location, so a caller has to opt out rather than remember to opt in.
func (b *Builder) pluginPath() string {
	if b.options.PluginPath != "" {
		return b.options.PluginPath
	}

	return composeprobe.DefaultPluginPath
}

// projectError runs the three project-scoped checks in the order that gives the most useful answer:
// the project's shape first, since a project Runhold cannot read at all makes the rest moot, then
// whether its files can be read, then whether they mean the same file to the daemon.
//
// An agent-scoped refusal — the CLI is missing, or the Docker config will not be handed to it —
// short-circuits all three and is returned per project, because it is what makes that project
// unrefreshable and there is nowhere else an operator would see it.
func (b *Builder) projectError(
	ctx context.Context,
	project *config.ComposeProjectConfig,
	environment composeprobe.Environment,
	agentErr error,
) error {
	if agentErr != nil {
		return agentErr
	}

	scan, err := composescan.Scan(ctx, composescan.Project{
		WorkingDir:  project.WorkingDir,
		ConfigFiles: project.ConfigFiles,
		EnvFiles:    project.EnvFiles,
	}, b.options.Limits)
	if err != nil {
		return fmt.Errorf("scan project: %w", err)
	}

	err = composeprobe.ProbeReadable(scan.Paths)
	if err != nil {
		return fmt.Errorf("read project files: %w", err)
	}

	err = composeprobe.ProvePathIdentity(environment, scan.Paths)
	if err != nil {
		return fmt.Errorf("prove path identity: %w", err)
	}

	return nil
}

// invocation is what this agent would run the project with, reported so an operator is shown the
// real command rather than a controller-side approximation of it.
//
// Paths rather than a rendered command: the controller renders through composecli's own argv
// builder, the same code the child process is started with, so a preflight cannot describe a
// command other than the one that runs.
//
// The plugin is reported at the path the agent would actually execute: the one this report
// resolved. A project whose plugin cannot be resolved reports none, which is the honest answer for a
// project no invocation could be built for.
func invocation(
	project *config.ComposeProjectConfig,
	plugin string,
	pluginErr error,
) *wire.ComposeProjectInvocation {
	if pluginErr != nil {
		return nil
	}

	return &wire.ComposeProjectInvocation{
		Plugin:      plugin,
		WorkingDir:  project.WorkingDir,
		ConfigFiles: project.ConfigFiles,
		EnvFiles:    project.EnvFiles,
		Profiles:    project.Profiles,
	}
}

// cliVersionCeiling is how long a probed version is reused even while the plugin's stamp holds. A
// stamp is metadata, and metadata can in principle be forged by whoever can write the file; an
// hourly fork bounds how long such a forgery could keep a stale version reported.
const cliVersionCeiling = time.Hour

// cliEntry is a Compose CLI version and the exact plugin file it was probed from.
type cliEntry struct {
	plugin   string
	stamp    fileStamp
	version  string
	probedAt time.Time
}

// cliResult carries one probe's answer through the shared flight.
type cliResult struct {
	version string
	err     error
}

// cliVersion is the version of the plugin this report resolved.
//
// Forking the plugin every heartbeat is almost all the cost of a capability report, and the answer
// only changes when the binary does. So the version is reused while the resolved path and its stamp
// match the ones it was probed at, and for at most cliVersionCeiling. Resolution itself still runs
// on every report, so a higher-precedence plugin appearing is noticed at once: it resolves to a
// different path, which misses the cache.
func (b *Builder) cliVersion(ctx context.Context, plugin string, pluginErr error) (string, error) {
	if pluginErr != nil {
		return "", pluginErr
	}

	stamp, stamped := stampOf(plugin)
	if stamped {
		version, hit := b.cachedCLI(plugin, &stamp)
		if hit {
			return version, nil
		}
	}

	shared, _, _ := b.cliFlight.Do(plugin, func() (any, error) {
		return b.probeCLI(ctx, plugin), nil
	})

	result, _ := shared.(cliResult)

	return result.version, result.err
}

// cachedCLI returns the cached version when it was probed from this same file, unchanged, within the
// ceiling.
func (b *Builder) cachedCLI(plugin string, stamp *fileStamp) (string, bool) {
	b.cliMu.Lock()
	defer b.cliMu.Unlock()

	entry := b.cli
	if entry == nil || entry.plugin != plugin || !entry.stamp.same(stamp) {
		return "", false
	}

	if b.options.Now().Sub(entry.probedAt) >= cliVersionCeiling {
		return "", false
	}

	return entry.version, true
}

// probeCLI forks the plugin at exactly this path, and keeps the answer only when it can be trusted
// to describe the file as it still is: the probe succeeded, the file's stamp before and after the
// fork agree, and neither stamp is racy. A failure is never kept -- the next report probes again.
func (b *Builder) probeCLI(ctx context.Context, plugin string) cliResult {
	before, beforeOK := stampOf(plugin)
	beforeAt := b.options.Now()

	version, err := composeprobe.ProbeCLIAt(ctx, b.options.Run, plugin)

	after, afterOK := stampOf(plugin)
	afterAt := b.options.Now()

	if err != nil || !beforeOK || !afterOK || !before.same(&after) ||
		racy(&before, beforeAt) || racy(&after, afterAt) {
		return cliResult{version: version, err: err}
	}

	b.cliMu.Lock()
	b.cli = &cliEntry{plugin: plugin, stamp: after, version: version, probedAt: afterAt}
	b.cliMu.Unlock()

	return cliResult{version: version}
}

// environment is where this agent runs. See DetectEnvironment: the refresh that acts on a
// capability judges path identity against the same detection.
//
// Kept for the life of the process only when detection succeeded completely. A value that came with
// an error -- evidence that could not be read, a container that could not identify or inspect itself
// -- is used for this report, where ProvePathIdentity refuses it by construction, and detection is
// retried on the next heartbeat. Caching it would make a transient failure permanent.
func (b *Builder) environment(ctx context.Context) composeprobe.Environment {
	b.envMu.Lock()
	cached := b.env
	b.envMu.Unlock()

	if cached != nil {
		return *cached
	}

	shared, _, _ := b.envFlight.Do("environment", func() (any, error) {
		environment, err := composeprobe.DetectEnvironment(
			ctx, b.options.Root, composeprobe.MountLookup(b.options.Mounts))
		if err != nil {
			logger.L().
				Debug("compose capability: agent environment not established; retrying next report",
					slog.String("err", err.Error()),
				)

			return environment, nil
		}

		b.envMu.Lock()
		b.env = &environment
		b.envMu.Unlock()

		return environment, nil
	})

	environment, _ := shared.(composeprobe.Environment)

	return environment
}

// reportCredentials advertises the registry hosts this agent holds an inline credential for.
//
// Absence of the file is a complete answer — the agent holds no credentials — while a config that
// was refused is not: the set would understate what the agent has, and a set that understated
// itself while reading as authoritative would deny a refresh for a registry the agent can in fact
// reach. The refusal is not lost by being kept out of here; it is carried by every project instead,
// which is where an operator can act on it, since the same file would be handed to every Compose
// invocation this agent makes.
func reportCredentials(
	report *wire.ComposeCapability,
	dockerConfig *composeauth.Config,
	configErr error,
) {
	if configErr != nil {
		report.CredentialsComplete = false
		report.CredentialsIncompleteReason = "the agent's Docker config was refused, so what it " +
			"holds credentials for could not be established"

		return
	}

	report.CredentialHosts = dockerConfig.Hosts

	if !dockerConfig.Complete {
		report.CredentialsComplete = false
		report.CredentialsIncompleteReason = dockerConfig.IncompleteReason
	}
}

func sortedKeys(projects map[string]config.ComposeProjectConfig) []string {
	keys := make([]string, 0, len(projects))
	for key := range projects {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	return keys
}
