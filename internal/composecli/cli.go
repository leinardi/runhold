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

package composecli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/leinardi/runhold/internal/composedecl"
	"github.com/leinardi/runhold/internal/config"
)

// The only Compose subcommands the preflight runs. All three emit bare name lists, measured against
// the pinned plugin; full `config` and `config --format json` render the project, resolving every
// environment value and file-backed secret it references, and none of that is Runhold's to read.
const (
	subcommandServices = "--services"
	subcommandNetworks = "--networks"
	subcommandVolumes  = "--volumes"
)

// nameLimit is how many entries one subcommand may list. The bounds are the declaration contract's
// own, per kind, because these are the same lists the declaration publisher transports: a preflight
// that accepted a project the publisher refuses would offer a refresh for a project the rest of
// Runhold cannot describe.
func nameLimit(subcommand string) int {
	switch subcommand {
	case subcommandServices:
		return composedecl.MaxServices
	case subcommandVolumes:
		return composedecl.MaxVolumeKeys
	default:
		return composedecl.MaxNetworkKeys
	}
}

// configHashPattern is what a Compose service hash looks like: a bare sha256 in hex.
//
// Validated rather than trusted, because this value crosses out of the CLI's output and into
// comparisons, logs and, eventually, an audit record. Anything that is not a hash is treated as no
// answer at all rather than compared against a container label and quietly reported as drift.
var configHashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// projectArgs is the argv prefix every preflight invocation shares.
//
// **Every file path is made absolute.** The configuration stores them relative to `working_dir`,
// but Compose resolves `--file` and `--env-file` against the *process* working directory —
// `--project-directory` only rebases the relative paths inside the model — and the agent's own
// working directory is not the project's (it is `/` in the documented container deployment). A
// relative `--file compose.yaml` therefore reads `/compose.yaml`, which does not exist, and every
// invocation would fail on a perfectly good project.
//
// The *configured* profiles are used here, unlike the declaration publisher's all-profiles
// enumeration, and the difference is not an inconsistency. That publisher answers "what could this
// project possibly declare", where under-reporting would call a live resource unused. This answers
// "what will `up` see when it runs", and `up` runs with exactly these profiles — so a hash, a
// service list or a resource list rendered under any other set would describe a project that is not
// the one about to be touched. That difference is also why this argv is built here rather than
// shared with the publisher's: the two answer different questions and must be free to keep doing so.
func projectArgs(project *config.ComposeProjectConfig, args ...string) []string {
	argv := []string{
		"--project-name", project.ProjectName,
		"--project-directory", project.WorkingDir,
	}

	for _, file := range project.ConfigFiles {
		argv = append(argv, "--file", filepath.Join(project.WorkingDir, file))
	}

	for _, envFile := range project.EnvFiles {
		argv = append(argv, "--env-file", filepath.Join(project.WorkingDir, envFile))
	}

	for _, profile := range project.Profiles {
		argv = append(argv, "--profile", profile)
	}

	return append(argv, args...)
}

// interrupted reports whether a failed invocation says something about the caller rather than about
// Compose.
//
// A Reason is documented as permanent — it becomes the workload's disabled reason and reaches the
// audit record — so an agent shutting down, or an operation whose deadline expired, must not be
// recorded as a verdict on the project. The context is consulted as well as the error, because a
// child killed by cancellation reports an exit status rather than a context error of its own.
func interrupted(ctx context.Context, err error) bool {
	return ctx.Err() != nil ||
		errors.Is(err, context.Canceled) ||
		errors.Is(err, context.DeadlineExceeded)
}

// listNames runs one name-list subcommand and returns what it listed.
//
// A failure is never an empty list. An empty list is a real answer ("this project declares no
// volumes") and standing in for "the invocation did not answer" would turn a lost process into a
// gate that passes because it found nothing to check.
func listNames(
	ctx context.Context,
	opts *Options,
	plugin, subcommand string,
) ([]string, error) {
	out, err := opts.Run(ctx, plugin, projectArgs(&opts.Project, "config", subcommand)...)
	if err != nil {
		if interrupted(ctx, err) {
			return nil, fmt.Errorf("compose config %s: %w", subcommand, err)
		}

		return nil, refuse(ReasonCLIFailed,
			"`compose config %s` did not answer for project %q",
			subcommand, safeName(opts.Project.ProjectName))
	}

	limit := nameLimit(subcommand)

	var names []string

	for line := range strings.SplitSeq(string(out), "\n") {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}

		if len(name) > composedecl.MaxNameBytes {
			return nil, refuse(ReasonCLIFailed,
				"`compose config %s` listed a name past the length this contract allows",
				subcommand)
		}

		names = append(names, name)

		if len(names) > limit {
			return nil, refuse(ReasonCLIFailed,
				"`compose config %s` listed more than %d entries", subcommand, limit)
		}
	}

	return sortedUnique(names), nil
}

// configHash runs `config --hash <service>` and returns the hash it reported.
//
// The output is "<service> <hash>", one line per service, and the service is named explicitly so
// there is exactly one. Anything else — no line, several, a name that is not the service asked
// about, a value that is not a hash — is no answer, not a mismatch: reporting it as drift would
// blame the operator's file for the CLI's behavior.
func configHash(
	ctx context.Context,
	opts *Options,
	plugin, service string,
) (string, error) {
	out, err := opts.Run(ctx, plugin, projectArgs(&opts.Project, "config", "--hash", service)...)
	if err != nil {
		if interrupted(ctx, err) {
			return "", fmt.Errorf("compose config --hash: %w", err)
		}

		return "", refuse(ReasonCLIFailed,
			"`compose config --hash` did not answer for service %q", safeName(service))
	}

	var lines []string

	for line := range strings.SplitSeq(string(out), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			lines = append(lines, trimmed)
		}
	}

	if len(lines) != 1 {
		return "", refuse(ReasonCLIFailed,
			"`compose config --hash` did not report exactly one hash for service %q",
			safeName(service))
	}

	fields := strings.Fields(lines[0])

	const hashFields = 2

	if len(fields) != hashFields || fields[0] != service {
		return "", refuse(ReasonCLIFailed,
			"`compose config --hash` did not report a hash for service %q", safeName(service))
	}

	if !configHashPattern.MatchString(fields[1]) {
		return "", refuse(ReasonCLIFailed,
			"`compose config --hash` reported a value for %q that is not a config hash",
			safeName(service))
	}

	return fields[1], nil
}
