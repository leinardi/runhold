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

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests live in the package because the missing-procfs rule is gated by requireProcEvidence,
// which depends on the platform the tests run on. detectEnvironment takes it as a parameter, so
// each case says which platform rule it exercises instead of inheriting the host's.

const (
	internalContainerID = "3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809"
	cleanCgroup         = "0::/user.slice/user-1000.slice\n"
	cleanMountinfo      = "653 652 0:59 / / rw,relatime - ext4 /dev/sda1 rw\n"
	containerMountinfo  = "665 657 254:1 /var/lib/docker/containers/" + internalContainerID +
		"/resolv.conf /etc/resolv.conf rw,relatime - ext4 /dev/sda1 rw\n"
)

var errLookupFailed = errors.New("inspect failed")

// envFixture builds a root from files; a value of "<dir>" puts a directory at that path, which is
// how a file that exists and cannot be read is modeled without depending on who runs the tests.
func envFixture(t *testing.T, files map[string]string) string {
	t.Helper()

	root := t.TempDir()

	for name, content := range files {
		path := filepath.Join(root, name)

		err := os.MkdirAll(filepath.Dir(path), 0o750)
		if err != nil {
			t.Fatalf("mkdir: %v", err)
		}

		if content == "<dir>" {
			err = os.Mkdir(path, 0o750)
		} else {
			err = os.WriteFile(path, []byte(content), 0o600)
		}

		if err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	return root
}

func noMounts(context.Context, string) ([]Mount, error) {
	return nil, nil
}

// TestDetectEnvironmentNativeNeedsPositiveEvidence: unread evidence is not "native" — that is the
// direction that would skip the path-identity proof — so every way the evidence can go unread is
// undetermined, returns an error, and is refused by ProvePathIdentity.
func TestDetectEnvironmentNativeNeedsPositiveEvidence(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		files       map[string]string
		dockerenv   func(t *testing.T, root string)
		requireProc bool
		mentions    string
	}{
		{
			name: "mountinfo exists but cannot be read",
			files: map[string]string{
				"proc/self/mountinfo": "<dir>",
				"proc/self/cgroup":    cleanCgroup,
			},
			requireProc: true,
			mentions:    "mountinfo",
		},
		{
			name: "cgroup exists but cannot be read, even where procfs is optional",
			files: map[string]string{
				"proc/self/mountinfo": cleanMountinfo,
				"proc/self/cgroup":    "<dir>",
			},
			requireProc: false,
			mentions:    "cgroup",
		},
		{
			name:        "no proc at all on Linux",
			files:       map[string]string{},
			requireProc: true,
			mentions:    "mountinfo",
		},
		{
			name: "the /.dockerenv stat fails for a reason other than not existing",
			files: map[string]string{
				"proc/self/mountinfo": cleanMountinfo,
				"proc/self/cgroup":    cleanCgroup,
			},
			dockerenv: func(t *testing.T, root string) {
				t.Helper()

				// A symlink to itself: the stat fails with a loop, not with not-exist, whoever
				// runs the test.
				err := os.Symlink(".dockerenv", filepath.Join(root, ".dockerenv"))
				if err != nil {
					t.Fatalf("symlink: %v", err)
				}
			},
			requireProc: true,
			mentions:    ".dockerenv",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			root := envFixture(t, testCase.files)
			if testCase.dockerenv != nil {
				testCase.dockerenv(t, root)
			}

			env, err := detectEnvironment(t.Context(), root, noMounts, testCase.requireProc)
			if !errors.Is(err, errEnvironmentUndetermined) {
				t.Fatalf("err = %v, want the environment undetermined", err)
			}

			if env.Containerized {
				t.Error("unreadable evidence must not read as containerized either")
			}

			if !strings.Contains(env.Undetermined, testCase.mentions) {
				t.Errorf(
					"Undetermined = %q, want it to name %s",
					env.Undetermined,
					testCase.mentions,
				)
			}

			err = ProvePathIdentity(env, []string{"/srv/compose/compose.yaml"})
			if !errors.Is(err, ErrRefused) {
				t.Errorf("ProvePathIdentity = %v, want an undetermined environment refused", err)
			}
		})
	}
}

// TestDetectEnvironmentNative: both proc files read and name no container, and there is no
// /.dockerenv — that is positive evidence, and a native agent has nothing to prove.
func TestDetectEnvironmentNative(t *testing.T) {
	t.Parallel()

	root := envFixture(t, map[string]string{
		"proc/self/mountinfo": cleanMountinfo,
		"proc/self/cgroup":    cleanCgroup,
	})

	env, err := detectEnvironment(t.Context(), root, nil, true)
	if err != nil {
		t.Fatalf("err = %v, want none for a native agent", err)
	}

	if env.Containerized || env.Undetermined != "" {
		t.Errorf("env = %+v, want native", env)
	}

	err = ProvePathIdentity(env, []string{"/srv/compose/compose.yaml"})
	if err != nil {
		t.Errorf("ProvePathIdentity = %v, want a native agent accepted", err)
	}
}

// TestDetectEnvironmentWithoutProcfsOffLinux: where there is no procfs to read, its absence is not
// evidence of anything, so a developer's native agent keeps working.
func TestDetectEnvironmentWithoutProcfsOffLinux(t *testing.T) {
	t.Parallel()

	env, err := detectEnvironment(t.Context(), envFixture(t, map[string]string{}), nil, false)
	if err != nil {
		t.Fatalf("err = %v, want none where procfs is not required", err)
	}

	if env.Containerized || env.Undetermined != "" {
		t.Errorf("env = %+v, want native", env)
	}
}

// TestDetectEnvironmentContainerSignalWins: a positive container signal holds whatever else could
// not be read — the agent is in a container and must prove every path, as before.
func TestDetectEnvironmentContainerSignalWins(t *testing.T) {
	t.Parallel()

	root := envFixture(t, map[string]string{
		"proc/self/mountinfo": containerMountinfo,
		"proc/self/cgroup":    "<dir>",
	})

	lookups := 0

	env, err := detectEnvironment(
		t.Context(),
		root,
		func(context.Context, string) ([]Mount, error) {
			lookups++

			return []Mount{{Type: "bind", Source: "/srv", Destination: "/srv"}}, nil
		},
		true,
	)
	if err != nil {
		t.Fatalf("err = %v, want none for an identified container", err)
	}

	if !env.Containerized || env.Undetermined != "" || env.ContainerID != internalContainerID {
		t.Errorf("env = %+v, want containerized as %s", env, internalContainerID)
	}

	if lookups != 1 {
		t.Errorf("mount lookups = %d, want 1", lookups)
	}
}

// TestDetectEnvironmentContainerFailures: a containerized agent that cannot identify or inspect
// itself gets today's value — which ProvePathIdentity refuses — plus an error, so no caller keeps it.
func TestDetectEnvironmentContainerFailures(t *testing.T) {
	t.Parallel()

	t.Run("no recoverable container ID", func(t *testing.T) {
		t.Parallel()

		root := envFixture(t, map[string]string{
			".dockerenv":          "",
			"proc/self/mountinfo": cleanMountinfo,
			"proc/self/cgroup":    cleanCgroup,
		})

		env, err := detectEnvironment(t.Context(), root, noMounts, true)
		if !errors.Is(err, errNoContainerID) {
			t.Fatalf("err = %v, want the missing container ID", err)
		}

		if !env.Containerized || env.ContainerID != "" {
			t.Errorf("env = %+v, want containerized with no ID", env)
		}

		if ProvePathIdentity(env, []string{"/srv/x"}) == nil {
			t.Error("a container that cannot identify itself must be refused")
		}
	})

	t.Run("the mount lookup failed", func(t *testing.T) {
		t.Parallel()

		root := envFixture(t, map[string]string{
			"proc/self/mountinfo": containerMountinfo,
			"proc/self/cgroup":    cleanCgroup,
		})

		env, err := detectEnvironment(
			t.Context(),
			root,
			func(context.Context, string) ([]Mount, error) {
				return nil, errLookupFailed
			},
			true,
		)
		if !errors.Is(err, errMountLookup) || !errors.Is(err, errLookupFailed) {
			t.Fatalf("err = %v, want the failed lookup", err)
		}

		if env.ContainerID != "" {
			t.Errorf("ContainerID = %q, want it cleared so the proof refuses", env.ContainerID)
		}

		if ProvePathIdentity(env, []string{"/srv/x"}) == nil {
			t.Error("a container whose mounts could not be read must be refused")
		}
	})

	t.Run("no way to inspect itself", func(t *testing.T) {
		t.Parallel()

		root := envFixture(t, map[string]string{
			"proc/self/mountinfo": containerMountinfo,
			"proc/self/cgroup":    cleanCgroup,
		})

		env, err := detectEnvironment(t.Context(), root, nil, true)
		if !errors.Is(err, errNoMountLookup) {
			t.Fatalf("err = %v, want the missing mount lookup", err)
		}

		if ProvePathIdentity(env, []string{"/srv/x"}) == nil {
			t.Error("a container with no known mounts must be refused")
		}
	})
}
