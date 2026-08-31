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

package composeprobe

// Resolution is tested from inside the package because the interesting cases are about what is
// installed on the machine running the test: a developer's own host has Docker and its plugins, so
// "nothing is installed anywhere" is unobservable through the exported entry point.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRequirePluginPrefersThePinnedPathOverEveryFallback(t *testing.T) {
	installed := plugin(t, filepath.Join(t.TempDir(), "cli-plugins"))
	pinned := plugin(t, t.TempDir())

	// The pinned path is the one the image installs and the one whose version was reported, so a
	// plugin installed elsewhere must not win over it.
	got, err := requirePlugin(pinned, []string{filepath.Dir(installed)})
	if err != nil {
		t.Fatalf("requirePlugin: %v", err)
	}

	if got != pinned {
		t.Errorf("resolved %q, want %q", got, pinned)
	}
}

func TestRequirePluginServesAnAgentThatInstalledComposeElsewhere(t *testing.T) {
	installed := plugin(t, filepath.Join(t.TempDir(), "cli-plugins"))

	// A native agent that got Compose from a distribution package, Homebrew or Nix is still served
	// — by this package reading the standard directories itself, which is the difference from
	// letting the Docker CLI resolve a plugin out of operator-controlled config.
	got, err := requirePlugin(filepath.Join(t.TempDir(), "docker-compose"),
		[]string{t.TempDir(), filepath.Dir(installed)})
	if err != nil {
		t.Fatalf("requirePlugin: %v", err)
	}

	if got != installed {
		t.Errorf("resolved %q, want %q", got, installed)
	}
}

func TestRequirePluginRefusesRatherThanFallingBackToPluginResolution(t *testing.T) {
	// An empty PATH so the last fallback finds nothing either. t.Setenv rules this test out of
	// parallel execution, which is what it costs to establish the "nothing installed" case at all.
	t.Setenv("PATH", t.TempDir())

	nonExecutable := filepath.Join(t.TempDir(), "docker-compose")

	err := os.WriteFile(nonExecutable, []byte("not a binary\n"), 0o600)
	if err != nil {
		t.Fatalf("write: %v", err)
	}

	cases := map[string]string{
		"nothing installed there":     filepath.Join(t.TempDir(), "docker-compose"),
		"a directory at the location": t.TempDir(),
		"a file with no execute bit":  nonExecutable,
	}

	for name, pluginPath := range cases {
		t.Run(name, func(t *testing.T) {
			// A refusal, never `docker compose`: a refresh that fell back to plugin resolution
			// would run whatever $DOCKER_CONFIG/cli-plugins and cliPluginsExtraDirs point at, and
			// would run a different binary than the version the operator was shown.
			got, err := requirePlugin(pluginPath, []string{t.TempDir()})
			if !errors.Is(err, ErrRefused) {
				t.Fatalf("requirePlugin = %q, %v; want a refusal", got, err)
			}
		})
	}
}

func TestRequirePluginRefusesAPathWhoseMeaningDependsOnTheWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	plugin(t, dir)

	// Chdir so the relative name does resolve to a real executable — which is the whole hazard: it
	// resolves to a different binary from a different directory, and the agent's working directory
	// is not something a refresh should depend on.
	t.Chdir(dir)

	got, err := requirePlugin(pluginName, nil)
	if !errors.Is(err, ErrRefused) {
		t.Fatalf("requirePlugin = %q, %v; want a refusal", got, err)
	}
}

// plugin writes an executable file named as the plugin is named, in dir, and returns its path.
func plugin(t *testing.T, dir string) string {
	t.Helper()

	err := os.MkdirAll(dir, 0o750)
	if err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	path := filepath.Join(dir, pluginName)

	err = os.WriteFile(path, []byte("#!/bin/sh\n"), 0o700) //nolint:gosec // a fixture, not run
	if err != nil {
		t.Fatalf("write: %v", err)
	}

	return path
}

func TestProbeCLIAnswersForTheSameBinaryARefreshWouldRun(t *testing.T) {
	// One resolver for both, or the version an operator was shown belongs to a different binary
	// than the one that runs — and a project reads eligible against a binary the refresh refuses.
	t.Setenv("PATH", t.TempDir())

	called := false

	_, err := probeCLI(t.Context(),
		func(context.Context, string, ...string) ([]byte, error) {
			called = true

			return []byte("2.40.0\n"), nil
		}, filepath.Join(t.TempDir(), "docker-compose"), []string{t.TempDir()})

	if !errors.Is(err, ErrRefused) {
		t.Fatalf("probeCLI = %v, want the same refusal RequirePlugin gives", err)
	}

	// Nothing is run at all: there is no binary this agent is willing to invoke, so there is no
	// version to report and no fallback to a command name the Docker CLI would resolve.
	if called {
		t.Error("the probe ran a command after resolution refused")
	}
}
