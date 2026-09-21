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

// Package composerefresh is the agent's entry point for a dispatched Compose digest refresh: it
// turns one wire request into the checked, bounded operation composecli runs, and turns that
// operation's terminal state back into a wire result.
//
// It exists as its own package because the two ends it joins must not know about each other.
// composecli knows nothing about the wire and never will — it is the part that has to be
// exhaustively testable without a controller — while the executor knows nothing about Compose
// projects, plugins or Docker configs. This is the only place that holds both.
package composerefresh

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/leinardi/runhold/internal/composeauth"
	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/composeprobe"
	"github.com/leinardi/runhold/internal/composescan"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// Options is everything a refresh needs from the process around it.
//
// It mirrors composereport.Options deliberately: capability reporting and refresh execution ask the
// same questions of the same environment, and an agent that advertised a project as refreshable and
// then refused it — or the reverse — would be reporting on a configuration it does not run.
type Options struct {
	// Projects is the agent's configured Compose projects, keyed as the config keys them. The
	// configured entry is the authoritative gate: a project with none is not refreshable here,
	// whatever labels a container carries.
	Projects map[string]config.ComposeProjectConfig
	// Run executes a command and returns its stdout, bounded.
	Run composeprobe.Runner
	// PluginPath is the pinned Compose plugin. Empty means the agent image's own location.
	PluginPath string
	// Root is the filesystem root containerization is judged from — "/" in production.
	Root string
	// Mounts inspects the agent's own container, for the path-identity proof.
	Mounts composeprobe.MountLookup
	// DockerConfigDir is the operator's DOCKER_CONFIG directory, handed to the child as-is. Its
	// contents are never copied, logged or reported.
	DockerConfigDir string
	// DockerHost is the endpoint the agent's own Docker client resolved. The child is pinned to it
	// so a refresh mutates the engine Runhold inspected and no other.
	DockerHost string
	// Limits bounds the Compose file scan.
	Limits composescan.Limits
	// Node is how the operation observes the engine before and after the command.
	Node *composecli.Node
}

// Refresher runs dispatched Compose refreshes for this agent.
type Refresher struct {
	options Options
	// gate refuses a second refresh of a target that already has one running, rather than letting
	// it queue: waiting would start it at the worst possible instant, right after the first was
	// force-killed and while the daemon may still be finishing it. It is per-agent and lives for
	// the process, which is what makes it a real guard rather than a per-request formality.
	gate *composecli.Gate
}

// New returns a Refresher.
func New(options *Options) *Refresher {
	if options.Root == "" {
		options.Root = "/"
	}

	if options.Limits == (composescan.Limits{}) {
		options.Limits = composescan.DefaultLimits()
	}

	return &Refresher{options: *options, gate: composecli.NewGate()}
}

// Handle runs one dispatched refresh and reports its terminal state.
//
// Two kinds of return, and the split is the same one composecli makes. A result is an answer —
// including a refusal, which is a verdict about the project the controller records and shows. An
// error means the operation could not be carried out at all, and says nothing about the project.
func (ref *Refresher) Handle(
	ctx context.Context,
	request *wire.ComposeRefreshRequest,
) (*wire.ComposeRefreshResult, error) {
	target, binding, err := composecli.Bind(request)
	if err != nil {
		return refusal(err)
	}

	project, found := ref.project(target.Project)
	if !found {
		// Not an error: an unconfigured project is a fact about this node that the controller has
		// to be able to show, and the same refusal the preflight would produce.
		return composecli.Refused(
			composecli.ReasonProjectNotConfigured,
			"no configured Compose project by that name on this node",
		).WireResult(), nil
	}

	// A Docker config that cannot be handed to the CLI is a real state rather than a failure: only
	// an image the controller resolved anonymously can still be refreshed, and the preflight is
	// what decides that.
	dockerConfig, _ := composeauth.Load(ref.options.DockerConfigDir)

	// Detected per refresh and never taken from the capability report's cache: the refusal a bad
	// environment deserves comes from ProvePathIdentity inside the preflight, so the error only says
	// why, for the log.
	environment, envErr := composeprobe.DetectEnvironment(ctx, ref.options.Root, ref.options.Mounts)
	if envErr != nil {
		logger.L().Debug("compose refresh: agent environment not established",
			slog.String("err", envErr.Error()),
		)
	}

	outcome, err := composecli.Refresh(ctx, &composecli.Request{
		Options: &composecli.Options{
			Project:      project,
			Run:          ref.options.Run,
			PluginPath:   ref.options.PluginPath,
			Environment:  environment,
			DockerConfig: dockerConfig,
			Limits:       ref.options.Limits,
		},
		Target:     target,
		Binding:    binding,
		Node:       ref.options.Node,
		Gate:       ref.gate,
		DockerHost: ref.options.DockerHost,
		Quiescence: composecli.DefaultQuiescence(),
	})
	if err != nil {
		return nil, fmt.Errorf("compose refresh: %w", err)
	}

	return outcome.WireResult(), nil
}

// project finds the configured entry for a project name.
//
// Matched on the entry's own ProjectName rather than on the config key: the key is how an operator
// files the entry, the project name is what Compose and the container labels use, and acting on the
// wrong one would run against a project nobody named.
func (ref *Refresher) project(name string) (config.ComposeProjectConfig, bool) {
	for _, project := range ref.options.Projects {
		if project.ProjectName == name && name != "" {
			return project, true
		}
	}

	return config.ComposeProjectConfig{}, false
}

// refusal turns a bind failure into a result, and leaves anything else an error.
func refusal(err error) (*wire.ComposeRefreshResult, error) {
	var refused *composecli.RefusalError
	if !errors.As(err, &refused) {
		return nil, fmt.Errorf("bind the refresh request: %w", err)
	}

	return composecli.Refused(refused.Reason, refused.Detail).WireResult(), nil
}
