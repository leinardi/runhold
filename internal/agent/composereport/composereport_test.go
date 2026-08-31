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

package composereport_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/agent/composereport"
	"github.com/leinardi/runhold/internal/composeprobe"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const composeFile = `services:
  web:
    image: nginx:1.29
    env_file: web.env
`

// errNoPlugin is what exec reports when the Compose plugin is not installed.
var errNoPlugin = errors.New(`"compose" is not a docker command`)

// errSocketDenied is what inspecting the agent's own container fails with when the Docker socket is
// mounted read-only for someone else.
var errSocketDenied = errors.New("permission denied on the Docker socket")

func workingProject(t *testing.T) (dir string, projects map[string]config.ComposeProjectConfig) {
	t.Helper()

	dir = t.TempDir()
	write(t, filepath.Join(dir, "compose.yaml"), composeFile)
	write(t, filepath.Join(dir, "web.env"), "TZ=UTC\n")

	return dir, map[string]config.ComposeProjectConfig{
		"media": {
			ProjectName: "media",
			WorkingDir:  dir,
			ConfigFiles: []string{"compose.yaml"},
		},
	}
}

// workingCLI answers as a present Compose plugin does.
func workingCLI(context.Context, string, ...string) ([]byte, error) {
	return []byte("2.40.0\n"), nil
}

func TestBuildReportsAProjectItCanRefresh(t *testing.T) {
	t.Parallel()

	_, projects := workingProject(t)

	report := build(t, &composereport.Options{
		Projects: projects,
		Run:      workingCLI,
		Root:     t.TempDir(), // no container markers: a native agent
	})

	if report.Version != wire.ComposeCapabilityVersion {
		t.Errorf("version = %d, want %d", report.Version, wire.ComposeCapabilityVersion)
	}

	if report.CLIVersion != "2.40.0" {
		t.Errorf("cli version = %q, want 2.40.0", report.CLIVersion)
	}

	if len(report.Projects) != 1 {
		t.Fatalf("projects = %v, want one", report.Projects)
	}

	if !report.Projects[0].RefreshEligible || report.Projects[0].Reason != "" {
		t.Errorf("project = %+v, want eligible with no reason", report.Projects[0])
	}

	if !report.CapabilityComplete || !report.CredentialsComplete {
		t.Error("a report that lost nothing was marked incomplete")
	}
}

func TestBuildReportsWhyAProjectCannotBeRefreshed(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		run     composeprobe.Runner
		files   map[string]string
		root    func(t *testing.T) string
		mounts  composereport.MountLookup
		reason  string
		project string
	}{
		{
			// Reported per project because that is where an operator would look for it: the CLI
			// being absent is exactly what makes this project unrefreshable.
			name: "the Compose plugin is not installed",
			run: func(context.Context, string, ...string) ([]byte, error) {
				return nil, errNoPlugin
			},
			reason: "compose",
		},
		{
			name:   "the project's shape is one Runhold does not follow",
			files:  map[string]string{"compose.yaml": "include:\n  - other.yaml\n" + composeFile},
			reason: "include",
		},
		{
			name:   "a file the project names is not there",
			files:  map[string]string{"compose.yaml": composeFile, "web.env": ""},
			reason: "cannot be resolved",
		},
		{
			// The case the path proof exists for: containerized, identified, and no bind showing
			// that what it reads is what the daemon reads.
			name: "a containerized agent with no identity bind",
			root: containerRoot,
			mounts: func(context.Context, string) ([]composeprobe.Mount, error) {
				return nil, nil
			},
			reason: "not covered by a bind",
		},
		{
			// Identified but unreadable: nothing can be proven, and assuming otherwise is what the
			// proof refuses to do.
			name: "a containerized agent whose own mounts cannot be read",
			root: containerRoot,
			mounts: func(context.Context, string) ([]composeprobe.Mount, error) {
				return nil, errSocketDenied
			},
			reason: "cannot identify its own container",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			dir, projects := workingProject(t)

			for name, content := range testCase.files {
				if content == "" {
					err := os.Remove(filepath.Join(dir, name))
					if err != nil {
						t.Fatalf("remove %s: %v", name, err)
					}

					continue
				}

				write(t, filepath.Join(dir, name), content)
			}

			options := &composereport.Options{
				Projects: projects,
				Run:      workingCLI,
				Root:     t.TempDir(),
				Mounts:   testCase.mounts,
			}

			if testCase.run != nil {
				options.Run = testCase.run
			}

			if testCase.root != nil {
				options.Root = testCase.root(t)
			}

			report := build(t, options)

			if len(report.Projects) != 1 {
				t.Fatalf("projects = %v, want one", report.Projects)
			}

			project := report.Projects[0]
			if project.RefreshEligible {
				t.Fatalf("project %+v was reported eligible", project)
			}

			if !strings.Contains(project.Reason, testCase.reason) {
				t.Errorf("reason %q does not mention %q", project.Reason, testCase.reason)
			}
		})
	}
}

func TestBuildProvesPathIdentityForAContainerizedAgent(t *testing.T) {
	t.Parallel()

	dir, projects := workingProject(t)

	report := build(t, &composereport.Options{
		Projects: projects,
		Run:      workingCLI,
		Root:     containerRoot(t),
		Mounts: func(context.Context, string) ([]composeprobe.Mount, error) {
			// A bind at its own path: only then does a path name one file to both the agent and
			// the daemon.
			resolved, err := filepath.EvalSymlinks(dir)
			if err != nil {
				return nil, fmt.Errorf("resolve %q: %w", dir, err)
			}

			return []composeprobe.Mount{
				{Type: "bind", Source: resolved, Destination: resolved},
			}, nil
		},
	})

	if len(report.Projects) != 1 || !report.Projects[0].RefreshEligible {
		t.Errorf("projects = %+v, want the project reported eligible", report.Projects)
	}
}

func TestBuildDoesNotReportAnInterruptedEvaluationAsADecision(t *testing.T) {
	t.Parallel()

	t.Run("the CLI probe was interrupted", func(t *testing.T) {
		t.Parallel()

		_, projects := workingProject(t)

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		report := composereport.New(&composereport.Options{
			Projects: projects,
			Run: func(callCtx context.Context, _ string, _ ...string) ([]byte, error) {
				return nil, callCtx.Err()
			},
			Root: t.TempDir(),
		}).Build(ctx)

		// A timeout says nothing about any project. Answering "ineligible" would show it as a
		// settled decision, and an operator would go looking for a cause that does not exist.
		if len(report.Projects) != 0 {
			t.Errorf("projects = %+v, want none answered", report.Projects)
		}

		if report.CapabilityComplete || report.CapabilityIncompleteReason == "" {
			t.Errorf("complete = %v reason = %q, want an incomplete report with a reason",
				report.CapabilityComplete, report.CapabilityIncompleteReason)
		}
	})

	t.Run("the CLI probe was interrupted and no projects are configured", func(t *testing.T) {
		t.Parallel()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		report := composereport.New(&composereport.Options{
			Run: func(callCtx context.Context, _ string, _ ...string) ([]byte, error) {
				return nil, callCtx.Err()
			},
			Root: t.TempDir(),
		}).Build(ctx)

		// An empty project list is normally a complete answer — "nothing configured here" — but not
		// when the evaluation was cut short: the report would then read as authoritative about an
		// agent nothing was actually established about.
		if report.CapabilityComplete {
			t.Error("an interrupted evaluation produced a report marked complete")
		}
	})

	t.Run("one project could not be evaluated", func(t *testing.T) {
		t.Parallel()

		_, projects := workingProject(t)

		ctx, cancel := context.WithCancel(t.Context())

		report := composereport.New(&composereport.Options{
			Projects: projects,
			Run: func(context.Context, string, ...string) ([]byte, error) {
				// The CLI answers, then the caller goes away — an agent shutting down mid-report.
				cancel()

				return []byte("2.40.0\n"), nil
			},
			Root: t.TempDir(),
		}).Build(ctx)

		if len(report.Projects) != 0 {
			t.Errorf("projects = %+v, want the unevaluated project omitted", report.Projects)
		}

		if report.CapabilityComplete {
			t.Error("a report missing a project it could not evaluate was marked complete")
		}

		// A project that consistently exceeds the budget is omitted on every heartbeat, so its
		// state reads as transient forever. An operator who is never told which project it is has
		// nothing to act on.
		if !strings.Contains(report.CapabilityIncompleteReason, "media") {
			t.Errorf("reason %q does not name the project that was left out",
				report.CapabilityIncompleteReason)
		}
	})
}

func TestBuildReportsAMissingCLIWhereAnAgentWithNoProjectsCanCarryIt(t *testing.T) {
	t.Parallel()

	// The default agent image ships no Compose plugin and configures no projects, so a reason that
	// only ever lives in a project entry would have nowhere to go and the whole answer would be an
	// empty version string.
	report := build(t, &composereport.Options{
		Run: func(context.Context, string, ...string) ([]byte, error) {
			return nil, errNoPlugin
		},
		Root: t.TempDir(),
	})

	if report.CLIVersion != "" {
		t.Errorf("cli version = %q, want empty", report.CLIVersion)
	}

	if !strings.Contains(report.CLIReason, "compose") {
		t.Errorf("cli reason = %q, want it to say the plugin is not there", report.CLIReason)
	}

	// A refusal is an answer, so the report stays authoritative: this agent genuinely cannot
	// refresh anything, and that is not a truncation.
	if !report.CapabilityComplete {
		t.Error("a report that answered in full was marked incomplete")
	}
}

func TestBuildAlwaysAnswers(t *testing.T) {
	t.Parallel()

	// An agent with no Compose projects configured has a real answer — "nothing here to refresh" —
	// and reporting nothing at all would be indistinguishable from an agent that cannot report,
	// which is the one conflation this mechanism exists to remove.
	report := build(t, &composereport.Options{Run: workingCLI, Root: t.TempDir()})

	if report == nil {
		t.Fatal("Build returned no report")
	}

	if len(report.Projects) != 0 {
		t.Errorf("projects = %v, want none", report.Projects)
	}

	if !report.CapabilityComplete {
		t.Error("an empty but whole answer was marked incomplete")
	}
}

func TestBuildAdvertisesOnlyRegistryHostsItCanActuallyAuthenticateTo(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	// The helper-backed entry carries no inline material: Runhold does not invoke credential
	// helpers, so advertising that host would promise a pull that cannot happen.
	// Three spellings of Docker Hub, which are one registry: folded before the cap, not after, so
	// they cannot each consume a slot and evict a host that would have fit.
	write(t, path, `{
	  "auths": {
	    "ghcr.io": {"auth": "dGVzdDp0ZXN0"},
	    "registry.example": {"username": "u", "password": "p"},
	    "docker.io": {"auth": "dGVzdDp0ZXN0"},
	    "index.docker.io": {"auth": "dGVzdDp0ZXN0"},
	    "https://index.docker.io/v1/": {"auth": "dGVzdDp0ZXN0"},
	    "helper-only.example": {}
	  },
	  "credsStore": "desktop"
	}`)

	report := build(t, &composereport.Options{
		Run:              workingCLI,
		Root:             t.TempDir(),
		DockerConfigPath: path,
	})

	want := []string{"ghcr.io", "index.docker.io", "registry.example"}
	if !slices.Equal(report.CredentialHosts, want) {
		t.Errorf("hosts = %v, want %v — inline credentials only, normalized and folded",
			report.CredentialHosts, want)
	}

	if !report.CredentialsComplete {
		t.Error("a config that was read in full was reported incomplete")
	}
}

func TestBuildDistinguishesNoCredentialsFromUnreadableOnes(t *testing.T) {
	t.Parallel()

	t.Run("no config at all", func(t *testing.T) {
		t.Parallel()

		// A complete answer: the agent holds no credentials.
		report := build(t, &composereport.Options{
			Run:              workingCLI,
			Root:             t.TempDir(),
			DockerConfigPath: filepath.Join(t.TempDir(), "config.json"),
		})

		if len(report.CredentialHosts) != 0 || !report.CredentialsComplete {
			t.Errorf("hosts = %v complete = %v, want an empty complete set",
				report.CredentialHosts, report.CredentialsComplete)
		}
	})

	t.Run("a config that cannot be parsed", func(t *testing.T) {
		t.Parallel()

		path := filepath.Join(t.TempDir(), "config.json")
		write(t, path, `{"auths": {"ghcr.io": {"auth": "c3VwZXItc2VjcmV0"}`)

		report := build(t, &composereport.Options{
			Run:              workingCLI,
			Root:             t.TempDir(),
			DockerConfigPath: path,
		})

		// Not a complete answer: the set would understate what the agent has, and an understated
		// set read as authoritative denies a refresh for a registry the agent can reach.
		if report.CredentialsComplete {
			t.Error("an unparseable config produced a set marked complete")
		}

		// The file holds credentials, so its contents must not travel in the reason.
		if strings.Contains(report.CredentialsIncompleteReason, "c3VwZXItc2VjcmV0") {
			t.Errorf("the reason quotes the config's contents: %q",
				report.CredentialsIncompleteReason)
		}
	})
}

func TestBuildBoundsWhatItReports(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	write(t, filepath.Join(dir, "compose.yaml"), composeFile)
	write(t, filepath.Join(dir, "web.env"), "TZ=UTC\n")

	projects := map[string]config.ComposeProjectConfig{}

	for idx := range 200 {
		key := "project-" + strconv.Itoa(idx)
		projects[key] = config.ComposeProjectConfig{
			ProjectName: key,
			WorkingDir:  dir,
			ConfigFiles: []string{"compose.yaml"},
		}
	}

	report := build(t, &composereport.Options{
		Projects: projects,
		Run:      workingCLI,
		Root:     t.TempDir(),
	})

	if len(report.Projects) >= len(projects) {
		t.Errorf("reported %d projects unbounded", len(report.Projects))
	}

	// The agent is the one that knows the report is partial, so it is the one that says so.
	if !strings.Contains(report.CapabilityIncompleteReason, "more than") {
		t.Errorf("reason %q does not say the project list was truncated",
			report.CapabilityIncompleteReason)
	}

	if report.CapabilityComplete || report.CapabilityIncompleteReason == "" {
		t.Errorf("a truncated report was marked complete = %v with reason %q",
			report.CapabilityComplete, report.CapabilityIncompleteReason)
	}
}

func build(t *testing.T, options *composereport.Options) *wire.ComposeCapability {
	t.Helper()

	return composereport.New(options).Build(t.Context())
}

// containerRoot is a filesystem root that reads as a container: the marker file Docker leaves, and
// a mount table naming the container's own directory.
func containerRoot(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	write(t, filepath.Join(root, ".dockerenv"), "")

	const id = "3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809"

	err := os.MkdirAll(filepath.Join(root, "proc", "self"), 0o750)
	if err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	write(t, filepath.Join(root, "proc", "self", "mountinfo"),
		"665 657 254:1 /var/lib/docker/containers/"+id+
			"/resolv.conf /etc/resolv.conf rw,relatime - ext4 /dev/sda1 rw\n")

	return root
}

func write(t *testing.T, path, content string) {
	t.Helper()

	err := os.WriteFile(path, []byte(content), 0o600)
	if err != nil {
		t.Fatalf("write %q: %v", path, err)
	}
}
