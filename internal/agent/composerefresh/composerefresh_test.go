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

package composerefresh_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/leinardi/runhold/internal/agent/composerefresh"
	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/composelabels"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestHandleRefusesWhatItWasNotConfiguredFor: the configured entry is the authoritative gate. A
// dispatch naming a project this node was never told about is refused with that reason rather than
// acted on, whatever labels its containers carry — and the refusal is an answer the controller
// records, not an error.
func TestHandleRefusesWhatItWasNotConfiguredFor(t *testing.T) {
	t.Parallel()

	refresher := composerefresh.New(&composerefresh.Options{
		Projects: map[string]config.ComposeProjectConfig{
			"media": {ProjectName: "media", WorkingDir: t.TempDir()},
		},
	})

	result, err := refresher.Handle(t.Context(), &wire.ComposeRefreshRequest{
		Version: wire.ComposeRefreshRequestVersion,
		Project: "shop",
		Service: "web",
		Binding: wire.ComposeRefreshBinding{
			ImageRef:     "nginx:1",
			PlatformOS:   "linux",
			PlatformArch: "amd64",
			RegistryHost: "docker.io",
		},
	})
	if err != nil {
		t.Fatalf("handle: %v", err)
	}

	if result.Determination != string(composecli.DeterminationRefused) {
		t.Errorf("determination = %q, want a refusal", result.Determination)
	}

	if result.Refusal != string(composecli.ReasonProjectNotConfigured) {
		t.Errorf("refusal = %q, want the unconfigured project", result.Refusal)
	}

	// Nothing ran, so nothing is uncertain: a refusal must not leave the target blocked behind an
	// acknowledgement nobody owes.
	if result.Quarantine {
		t.Error("a refusal asked for a quarantine")
	}
}

// TestHandleRefusesABindingItCannotUnderstand: a binding is the set of facts a mutation is
// authorized against, so a schema version this build does not know is refused whole rather than
// read for the fields it recognizes.
func TestHandleRefusesABindingItCannotUnderstand(t *testing.T) {
	t.Parallel()

	refresher := composerefresh.New(&composerefresh.Options{})

	result, err := refresher.Handle(t.Context(), &wire.ComposeRefreshRequest{
		Version: wire.ComposeRefreshRequestVersion + 1,
		Project: "media",
		Service: "web",
	})
	if err != nil {
		t.Fatalf("handle: %v", err)
	}

	if result.Refusal != string(composecli.ReasonBindingMismatch) {
		t.Errorf("refusal = %q, want the binding mismatch", result.Refusal)
	}
}

// TestHandleRefusesAnUndeterminedEnvironment: an agent that cannot read its own /proc/self is not
// assumed native. The refresh detects its environment afresh, and the refusal comes from the
// path-identity proof inside the preflight — not from anything the capability report cached.
func TestHandleRefusesAnUndeterminedEnvironment(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "compose.yaml"), "services:\n  web:\n    image: nginx:1\n")

	plugin := filepath.Join(dir, "docker-compose")
	writeFile(t, plugin, "#!/bin/false\n")

	err := os.Chmod(plugin, 0o700)
	if err != nil {
		t.Fatalf("chmod plugin: %v", err)
	}

	// A directory where /proc/self/mountinfo should be: it exists and cannot be read.
	root := t.TempDir()

	err = os.MkdirAll(filepath.Join(root, "proc", "self", "mountinfo"), 0o750)
	if err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	writeFile(t, filepath.Join(root, "proc", "self", "cgroup"), "0::/user.slice/user-1000.slice\n")

	facts := &composecli.Facts{Containers: []dockerclient.ContainerInfo{{
		ContainerID:  "container-1",
		Name:         "media-web-1",
		ImageRef:     "nginx:1",
		Status:       "running",
		PlatformOS:   "linux",
		PlatformArch: "amd64",
		Labels: map[string]string{
			composelabels.Project:         "media",
			composelabels.Service:         "web",
			composelabels.ContainerNumber: "1",
			composelabels.ConfigHash:      "hash",
		},
	}}}

	refresher := composerefresh.New(&composerefresh.Options{
		Projects: map[string]config.ComposeProjectConfig{
			"media": {ProjectName: "media", WorkingDir: dir, ConfigFiles: []string{"compose.yaml"}},
		},
		Run: func(context.Context, string, ...string) ([]byte, error) {
			return []byte("v2.40.0"), nil
		},
		PluginPath: plugin,
		Root:       root,
		Node: &composecli.Node{
			Observe: func(context.Context) (*composecli.Facts, error) { return facts, nil },
		},
	})

	result, err := refresher.Handle(t.Context(), &wire.ComposeRefreshRequest{
		Version: wire.ComposeRefreshRequestVersion,
		Project: "media",
		Service: "web",
		Binding: wire.ComposeRefreshBinding{
			ImageRef:            "nginx:1",
			PlatformOS:          "linux",
			PlatformArch:        "amd64",
			RegistryHost:        "docker.io",
			AnonymouslyResolved: true,
		},
	})
	if err != nil {
		t.Fatalf("handle: %v", err)
	}

	if result.Refusal != string(composecli.ReasonPathIdentityUnproven) {
		t.Errorf("refusal = %q (%s), want the path-identity refusal", result.Refusal, result.Detail)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	err := os.WriteFile(path, []byte(content), 0o600)
	if err != nil {
		t.Fatalf("write %q: %v", path, err)
	}
}
