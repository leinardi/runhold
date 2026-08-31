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
// It is re-evaluated on every heartbeat because capability decays: a CLI can go missing, a mount
// can be removed, a file's permissions can change. What it cannot re-read is the agent's own
// configuration, which is loaded once at startup — so a project added to the config takes effect on
// restart, and this reports on the configuration the process is actually running with rather than
// on a file it has not read.
package composereport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/leinardi/runhold/internal/composeprobe"
	"github.com/leinardi/runhold/internal/composescan"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/registry/hostnorm"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// maxProjects and maxCredentialHosts mirror the controller's own bounds. Truncating here rather
// than letting the controller do it means the agent is the one that knows the report is partial,
// and can say so.
const (
	maxProjects        = 64
	maxCredentialHosts = 64
)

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
	// DockerConfigPath is the operator's Docker config, read only for the registry hosts its inline
	// auths entries name. Its contents are never logged, never reported, and never copied.
	DockerConfigPath string
	// Limits bounds the Compose file scan.
	Limits composescan.Limits
}

// Builder produces one capability report per call.
type Builder struct {
	options Options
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

	cliVersion, cliErr := composeprobe.ProbeCLI(ctx, b.options.Run, b.pluginPath())
	report.CLIVersion = cliVersion

	// A CLI probe that was interrupted rather than refused says nothing about any project, so no
	// project is answered at all and the whole report stops being authoritative.
	if cliErr != nil && !isRefusal(cliErr) {
		report.CapabilityComplete = false
		report.CapabilityIncompleteReason = "the Compose CLI could not be probed in time"

		b.reportCredentials(report)

		return report
	}

	if cliErr != nil {
		report.CLIReason = cliErr.Error()
	}

	environment := b.environment(ctx)

	// Every reason a report is partial is collected and joined once, rather than each writing the
	// single reason field: a config that both exceeds the project cap and times out on some of what
	// it did evaluate has two things wrong with it, and whichever wrote last would be the only one
	// the operator ever saw.
	var incomplete []string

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
		err := b.projectError(ctx, &project, environment, cliErr)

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
			reason = err.Error()
		}

		report.Projects = append(report.Projects, wire.ComposeProjectCapability{
			ProjectName:     project.ProjectName,
			RefreshEligible: reason == "",
			Reason:          reason,
		})
	}

	if len(unevaluated) > 0 {
		incomplete = append(incomplete, "these projects could not be evaluated in time: "+
			strings.Join(boundedNames(unevaluated), ", "))
	}

	report.CapabilityIncompleteReason = strings.Join(incomplete, "; ")

	b.reportCredentials(report)

	return report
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
// evaluation. Both scan and probe refusals are permanent by construction: they will say the same
// thing on the next heartbeat, and the project is genuinely unrefreshable until something changes.
func isRefusal(err error) bool {
	return errors.Is(err, composescan.ErrRefused) || errors.Is(err, composeprobe.ErrRefused)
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
// A CLI refusal short-circuits all three and is returned per project, because it is what makes that
// project unrefreshable and there is nowhere else an operator would see it.
func (b *Builder) projectError(
	ctx context.Context,
	project *config.ComposeProjectConfig,
	environment composeprobe.Environment,
	cliErr error,
) error {
	if cliErr != nil {
		return cliErr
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

// environment establishes once per report where this agent runs.
//
// A failed self-inspection leaves ContainerID empty on purpose: ProvePathIdentity refuses a
// containerized agent that cannot identify itself, which is the honest answer. Substituting "assume
// native" here would silently skip the proof for exactly the case it exists for.
func (b *Builder) environment(ctx context.Context) composeprobe.Environment {
	environment := composeprobe.Environment{
		Containerized: composeprobe.DetectContainerized(b.options.Root),
	}

	if !environment.Containerized {
		return environment
	}

	environment.ContainerID = composeprobe.DetectContainerID(b.options.Root)
	if environment.ContainerID == "" || b.options.Mounts == nil {
		return environment
	}

	mounts, err := b.options.Mounts(ctx, environment.ContainerID)
	if err != nil {
		// The container is identified but its mounts could not be read, so nothing can be proven
		// about any path. Clearing the ID routes this into the same refusal, with the same reason:
		// the agent cannot show that what it reads is what the daemon reads.
		environment.ContainerID = ""

		return environment
	}

	environment.Mounts = mounts

	return environment
}

// dockerConfig is the operator's Docker config, read for one thing only.
//
// Only `auths` is read, and only its keys. No secret material, no usernames, and nothing else in
// the file is honored here — credential helpers included, since Runhold does not invoke them and
// advertising a host it cannot actually authenticate to would offer a refresh that then fails.
type dockerConfig struct {
	Auths map[string]struct {
		Auth          string `json:"auth"`
		Username      string `json:"username"`
		Password      string `json:"password"`
		IdentityToken string `json:"identitytoken"`
	} `json:"auths"`
}

// reportCredentials advertises the registry hosts this agent holds an inline credential for.
//
// Absence of the file is a complete answer — the agent holds no credentials — while a file that
// exists and cannot be read is not: the set would understate what the agent has, and a set that
// understated itself while reading as authoritative would deny a refresh for a registry the agent
// can in fact reach.
func (b *Builder) reportCredentials(report *wire.ComposeCapability) {
	if b.options.DockerConfigPath == "" {
		return
	}

	data, err := os.ReadFile(b.options.DockerConfigPath)
	if errors.Is(err, os.ErrNotExist) {
		return
	}

	if err != nil {
		report.CredentialsComplete = false
		report.CredentialsIncompleteReason = "the agent's Docker config could not be read"

		return
	}

	var parsed dockerConfig

	err = json.Unmarshal(data, &parsed)
	if err != nil {
		// Deliberately not quoting the parse error: it can echo the file's contents, and the file
		// holds credentials.
		report.CredentialsComplete = false
		report.CredentialsIncompleteReason = "the agent's Docker config is not valid JSON"

		return
	}

	hosts := make([]string, 0, len(parsed.Auths))
	seen := make(map[string]bool, len(parsed.Auths))
	normalizable := true

	for host, entry := range parsed.Auths {
		// An entry with no inline material is a placeholder — usually a host whose credential lives
		// in a helper, which Runhold does not invoke. Advertising it would promise a pull that
		// cannot happen.
		if entry.Auth == "" && entry.Username == "" && entry.Password == "" &&
			entry.IdentityToken == "" {
			continue
		}

		// Normalized and deduped before the cap, not after: `docker.io`, `index.docker.io` and
		// `https://index.docker.io/v1/` are one registry, and letting each spelling consume a slot
		// would evict real hosts from a set that fits comfortably once folded.
		normalized, err := hostnorm.Normalize(host)
		if err != nil || strings.TrimSpace(host) == "" {
			normalizable = false

			continue
		}

		if seen[normalized] {
			continue
		}

		seen[normalized] = true

		hosts = append(hosts, normalized)
	}

	if !normalizable {
		report.CredentialsComplete = false
		report.CredentialsIncompleteReason = "the agent's Docker config names a registry that is not a host"
	}

	sort.Strings(hosts)

	if len(hosts) > maxCredentialHosts {
		hosts = hosts[:maxCredentialHosts]
		report.CredentialsComplete = false
		report.CredentialsIncompleteReason = fmt.Sprintf(
			"the agent holds credentials for more than %d registries", maxCredentialHosts)
	}

	report.CredentialHosts = hosts
}

func sortedKeys(projects map[string]config.ComposeProjectConfig) []string {
	keys := make([]string, 0, len(projects))
	for key := range projects {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	return keys
}
