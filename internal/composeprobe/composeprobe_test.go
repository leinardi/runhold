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

package composeprobe_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/composeprobe"
)

// containerID is a full-length ID, because that is what the kernel's own bookkeeping carries — a
// short one appears nowhere in a mount path or a cgroup line.
const containerID = "3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809"

// errNoComposePlugin stands in for what exec reports when the plugin is not installed at all.
var errNoComposePlugin = errors.New(`"compose" is not a docker command`)

func TestProbeCLIReportsTheVersionOfTheBinaryARefreshWouldRun(t *testing.T) {
	t.Parallel()

	pinned := executableFixture(t, "docker-compose", "#!/bin/sh\n")

	var got []string

	version, err := composeprobe.ProbeCLI(t.Context(),
		func(_ context.Context, name string, args ...string) ([]byte, error) {
			got = append([]string{name}, args...)

			return []byte("2.40.0\n"), nil
		}, pinned)
	if err != nil {
		t.Fatalf("ProbeCLI: %v", err)
	}

	if version != "2.40.0" {
		t.Errorf("version = %q, want 2.40.0", version)
	}

	// The pinned binary by absolute path, and `version --short` and nothing else. Not
	// `docker compose`: plugin resolution consults directories the operator controls, so the probe
	// would be running a binary of someone else\'s choosing on every heartbeat -- and reporting a
	// version for a different binary than the one a refresh invokes.
	want := pinned + " version --short"
	if strings.Join(got, " ") != want {
		t.Errorf("ran %q, want %q", strings.Join(got, " "), want)
	}
}

func TestProbeCLIDoesNotCallATimeoutARefusal(t *testing.T) {
	t.Parallel()

	// A refusal says the answer will not change, and the caller records it as the reason Compose
	// refresh is unavailable. A context that expired says nothing about Compose at all.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := composeprobe.ProbeCLI(ctx,
		func(callCtx context.Context, _ string, _ ...string) ([]byte, error) {
			return nil, callCtx.Err()
		}, executableFixture(t, "docker-compose", "#!/bin/sh\n"))

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ProbeCLI = %v, want the cancellation", err)
	}

	if errors.Is(err, composeprobe.ErrRefused) {
		t.Errorf("a canceled probe was reported as a refusal: %v", err)
	}
}

func TestProbeCLIRefusesWhatIsNotAVersion(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		output string
		err    error
	}{
		{name: "the plugin is not installed", err: errNoComposePlugin},
		{name: "nothing came back", output: ""},
		{name: "a usage message came back instead", output: "Usage:  docker compose [OPTIONS]"},
		{name: "an answer with no minor version", output: "v2"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			_, err := composeprobe.ProbeCLI(t.Context(),
				func(context.Context, string, ...string) ([]byte, error) {
					return []byte(testCase.output), testCase.err
				}, executableFixture(t, "docker-compose", "#!/bin/sh\n"))
			if !errors.Is(err, composeprobe.ErrRefused) {
				t.Fatalf("ProbeCLI = %v, want a refusal", err)
			}
		})
	}
}

// TestExecRunnerWithholdsTheOperatorsDockerConfigFromTheChild covers what actually closes the
// plugin-redirection hazard. DOCKER_CONFIG points at a directory the operator mounts, the Docker
// CLI searches $DOCKER_CONFIG/cli-plugins ahead of the system plugin directory and honors
// cliPluginsExtraDirs from the config file there — so a child that inherited it would run a binary
// of someone else's choosing, as root, with the Docker socket, on every heartbeat.
func TestExecRunnerWithholdsTheOperatorsDockerConfigFromTheChild(t *testing.T) {
	script := executableFixture(
		t,
		"runhold-env-fixture",
		"#!/bin/sh\nprintf 'DOCKER_CONFIG=[%s] HOME=[%s] PATH=[%s]' \"$DOCKER_CONFIG\" \"$HOME\" \"$PATH\"\n",
	)

	t.Setenv("DOCKER_CONFIG", "/mnt/operator/docker")
	t.Setenv("HOME", "/root")

	out, err := composeprobe.ExecRunner(t.Context(), script)
	if err != nil {
		t.Fatalf("ExecRunner: %v", err)
	}

	if !strings.Contains(string(out), "DOCKER_CONFIG=[] HOME=[]") {
		t.Errorf("child environment %q carries the operator's Docker config", out)
	}

	// HOME is withheld for the same reason: it is where the CLI looks when DOCKER_CONFIG is unset.
	if strings.Contains(string(out), "/mnt/operator/docker") ||
		strings.Contains(string(out), "/root") {
		t.Errorf("child environment %q leaked a config location", out)
	}
}

// TestExecRunnerFindsACLIOutsideTheStandardDirectories records the other half of that trade. A
// native agent's Docker CLI may live in a snap, Homebrew or Nix path; refusing to look there would
// report a permanent "Compose is not available here" on a host that has it, and would defend only
// against whoever already controls the agent's startup environment.
func TestExecRunnerFindsACLIOutsideTheStandardDirectories(t *testing.T) {
	script := executableFixture(t, "runhold-elsewhere-fixture", "#!/bin/sh\nprintf 2.40.0\n")

	t.Setenv("PATH", filepath.Dir(script)+string(os.PathListSeparator)+os.Getenv("PATH"))

	out, err := composeprobe.ExecRunner(t.Context(), filepath.Base(script))
	if err != nil {
		t.Fatalf("ExecRunner: %v", err)
	}

	if string(out) != "2.40.0" {
		t.Errorf("output = %q, want the fixture's answer", out)
	}
}

func TestExecRunnerRefusesACommandNothingCanResolve(t *testing.T) {
	_, err := composeprobe.ExecRunner(t.Context(), "runhold-no-such-command")
	if !errors.Is(err, composeprobe.ErrRefused) {
		t.Fatalf("ExecRunner = %v, want a refusal", err)
	}
}

// executableFixture writes a runnable script and returns its path.
func executableFixture(t *testing.T, name, body string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)

	err := os.WriteFile(path, []byte(body), 0o600)
	if err != nil {
		t.Fatalf("write: %v", err)
	}

	err = os.Chmod(path, 0o700)
	if err != nil {
		t.Fatalf("chmod: %v", err)
	}

	return path
}

func TestProbeReadableFailsBeforeARefreshRatherThanDuringOne(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	present := filepath.Join(dir, "compose.yaml")

	err := os.WriteFile(present, []byte("services: {}\n"), 0o600)
	if err != nil {
		t.Fatalf("write: %v", err)
	}

	// A directory counts as readable: a bind-mount source is one, and the probe's question is
	// whether the agent can reach the path at all.
	err = composeprobe.ProbeReadable([]string{present, dir})
	if err != nil {
		t.Fatalf("ProbeReadable: %v", err)
	}

	absent := filepath.Join(dir, "absent.env")

	err = composeprobe.ProbeReadable([]string{present, absent})
	if !errors.Is(err, composeprobe.ErrRefused) {
		t.Fatalf("ProbeReadable = %v, want a refusal", err)
	}

	if !strings.Contains(err.Error(), absent) {
		t.Errorf("refusal %q does not name the path that could not be read", err)
	}
}

func TestProvePathIdentityAcceptsANativeAgent(t *testing.T) {
	t.Parallel()

	// A native agent and the daemon share one filesystem view, so a path is a path. It has no
	// mounts to show and needs none.
	err := composeprobe.ProvePathIdentity(
		composeprobe.Environment{Containerized: false},
		[]string{"/srv/compose/media/compose.yaml"})
	if err != nil {
		t.Fatalf("ProvePathIdentity: %v", err)
	}
}

func TestProvePathIdentityRefusesAnAgentThatCannotIdentifyItself(t *testing.T) {
	t.Parallel()

	// The case the whole probe exists for: containerized, so its paths resolve through its own
	// mount namespace, and unable to enumerate the mounts that would prove they agree with the
	// daemon's. "Probably fine" is not an answer.
	err := composeprobe.ProvePathIdentity(
		composeprobe.Environment{Containerized: true},
		[]string{"/srv/compose/media/compose.yaml"})
	if !errors.Is(err, composeprobe.ErrRefused) {
		t.Fatalf("ProvePathIdentity = %v, want a refusal", err)
	}

	if !strings.Contains(err.Error(), "identify") {
		t.Errorf("refusal %q does not say self-identification was the problem", err)
	}
}

func TestProvePathIdentityRequiresABindMountedAtItsOwnPath(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		mounts  []composeprobe.Mount
		paths   []string
		refused bool
	}{
		{
			name:   "a bind whose source and destination match",
			mounts: []composeprobe.Mount{bind("/srv/compose", "/srv/compose")},
			paths:  []string{"/srv/compose/media/compose.yaml", "/srv/compose"},
		},
		{
			// The failure this proof is built around: both sides say `/app/compose.yaml` and mean
			// different files.
			name:    "a bind that relocates the directory",
			mounts:  []composeprobe.Mount{bind("/srv/compose", "/app")},
			paths:   []string{"/app/compose.yaml"},
			refused: true,
		},
		{
			name: "a named volume rather than a bind",
			mounts: []composeprobe.Mount{
				{Type: "volume", Source: "/srv/compose", Destination: "/srv/compose"},
			},
			paths:   []string{"/srv/compose/compose.yaml"},
			refused: true,
		},
		{
			name:    "a bind on a sibling with a shared prefix",
			mounts:  []composeprobe.Mount{bind("/srv/compose-other", "/srv/compose-other")},
			paths:   []string{"/srv/compose/compose.yaml"},
			refused: true,
		},
		{
			// Containment is by path component, not by string: `/srv/compose/compose.yaml` starts
			// with `/srv/comp`, and a mount of `/srv/comp` covers nothing in it.
			name:    "a bind whose path is a string prefix of the directory",
			mounts:  []composeprobe.Mount{bind("/srv/comp", "/srv/comp")},
			paths:   []string{"/srv/compose/compose.yaml"},
			refused: true,
		},
		{
			// The reason the proof is per path rather than per project: working_dir being covered
			// says nothing about an env file that resolved through a symlink into a sibling tree.
			name:    "working_dir covered but a discovered path outside it",
			mounts:  []composeprobe.Mount{bind("/srv/compose", "/srv/compose")},
			paths:   []string{"/srv/compose/compose.yaml", "/srv/shared/db.env"},
			refused: true,
		},
		{
			name: "each path covered by its own identity bind",
			mounts: []composeprobe.Mount{
				bind("/srv/compose", "/srv/compose"),
				bind("/srv/shared", "/srv/shared"),
			},
			paths: []string{"/srv/compose/compose.yaml", "/srv/shared/db.env"},
		},
		{
			name:    "a relative path no mount can be shown to cover",
			mounts:  []composeprobe.Mount{bind("/srv/compose", "/srv/compose")},
			paths:   []string{"compose.yaml"},
			refused: true,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			err := composeprobe.ProvePathIdentity(composeprobe.Environment{
				Containerized: true,
				ContainerID:   containerID,
				Mounts:        testCase.mounts,
			}, testCase.paths)

			if testCase.refused && !errors.Is(err, composeprobe.ErrRefused) {
				t.Fatalf("ProvePathIdentity = %v, want a refusal", err)
			}

			if !testCase.refused && err != nil {
				t.Fatalf("ProvePathIdentity: %v", err)
			}
		})
	}
}

// overlayLine is the mount a container's own table carries first. Its options name a storage layer
// by a full-length hex ID, which is the trap: an ID-shaped match anywhere in this file finds the
// layer, not the container.
const overlayLine = "653 652 0:59 / /var/log rw,relatime - overlay ovl " +
	"rw,upperdir=/var/lib/docker/overlay2/" +
	"9f8e7d6c5b4a39281706f5e4d3c2b1a09f8e7d6c5b4a39281706f5e4d3c2b1a0/diff\n"

// resolvLine is the mount that does name the container: the runtime binds its generated
// resolv.conf out of the container's own directory.
var resolvLine = "665 657 254:1 /var/lib/docker/containers/" + containerID +
	"/resolv.conf /etc/resolv.conf rw,relatime - ext4 /dev/sda1 rw\n"

// foreignContainerLine is another container's directory bind-mounted in — the log-collector
// pattern. Its source names a container, and it is not this one.
var foreignContainerLine = "712 657 254:1 /var/lib/docker/containers/" +
	"1122334455667788990011223344556677889900112233445566778899001122" +
	"/ /var/log/pods ro,relatime - ext4 /dev/sda1 ro\n"

// sandboxResolvLine is how containerd injects resolv.conf: out of the pod *sandbox* directory,
// whose ID belongs to the pause container rather than to this one.
var sandboxResolvLine = "665 657 254:1 /var/lib/containerd/io.containerd.grpc.v1.cri/sandboxes/" +
	"aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899" +
	"/resolv.conf /etc/resolv.conf rw,relatime - ext4 /dev/sda1 rw\n"

func TestDetectContainerizedTakesPositiveEvidenceFromAnyRuntime(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		files map[string]string
		want  bool
	}{
		{
			name: "a host with nothing to suggest otherwise",
			files: map[string]string{
				"proc/self/mountinfo": overlayLine,
				"proc/self/cgroup":    "0::/user.slice/user-1000.slice\n",
			},
			want: false,
		},
		{
			// The trap this check must not fall into: a Docker host's own mount table carries the
			// same container directories, mounted at their own paths rather than at /etc/resolv.conf.
			name: "a Docker host, whose mount table names containers too",
			files: map[string]string{
				"proc/self/mountinfo": "812 24 0:70 / /var/lib/docker/containers/" + containerID +
					"/mounts/shm rw,nosuid - tmpfs shm rw,size=65536k\n",
				"proc/self/cgroup": "0::/user.slice/user-1000.slice\n",
			},
			want: false,
		},
		{name: "the Docker marker file", files: map[string]string{".dockerenv": ""}, want: true},
		{
			// No .dockerenv under podman, and its container directory is spelled differently.
			name: "a podman container, by its injected resolv.conf",
			files: map[string]string{
				"proc/self/mountinfo": "690 689 0:44 /var/lib/containers/storage/overlay-containers/" +
					containerID + "/userdata/resolv.conf /etc/resolv.conf rw - tmpfs ",
			},
			want: true,
		},
		{
			name: "a Kubernetes pod, by its cgroup",
			files: map[string]string{
				"proc/self/cgroup": "0::/kubepods/besteffort/pod3a4b/" + containerID + "\n",
			},
			want: true,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			root := writeProcFixture(t, testCase.files)

			if got := composeprobe.DetectContainerized(root); got != testCase.want {
				t.Errorf("DetectContainerized = %v, want %v — reading a containerized agent as "+
					"native skips the proof entirely", got, testCase.want)
			}
		})
	}
}

func TestDetectContainerIDReadsTheKernelsOwnBookkeeping(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		files map[string]string
		want  string
	}{
		{
			// The overlay line comes first and carries a 64-hex storage layer ID. Anything that
			// searched the file for an ID shape would return that layer, and an inspect on it fails
			// with an error about a container nobody asked for.
			// Two decoys precede the real line: a storage layer, whose 64 hex characters are not
			// a container at all, and another container's directory bind-mounted in the way a log
			// collector mounts one — a source that does name a container, just not this one.
			name: "from the mount table, past the decoys that precede it",
			files: map[string]string{
				"proc/self/mountinfo": overlayLine + foreignContainerLine + resolvLine,
			},
			want: containerID,
		},
		{
			// containerd injects resolv.conf from the pod sandbox, so the ID in that path is the
			// pause container's. Taking it would inspect a container this agent does not run in;
			// declining to read it falls through to the cgroup, which names the right one.
			name: "not from a pod sandbox path, which names a different container",
			files: map[string]string{
				"proc/self/mountinfo": sandboxResolvLine,
				"proc/self/cgroup":    "0::/kubepods/besteffort/pod3a4b/" + containerID + "\n",
			},
			want: containerID,
		},
		{
			name: "from the cgroup scope when the mount table says nothing",
			files: map[string]string{
				"proc/self/mountinfo": overlayLine,
				"proc/self/cgroup":    "0::/system.slice/docker-" + containerID + ".scope\n",
			},
			want: containerID,
		},
		{
			name: "from a cgroup v1 path that ends at the ID",
			files: map[string]string{
				"proc/self/cgroup": "1:name=systemd:/docker/" + containerID + "\n",
			},
			want: containerID,
		},
		{
			// An honest empty answer: the caller refuses on it rather than guessing, which is the
			// whole reason this returns a string and not a bool.
			name: "neither source names a container",
			files: map[string]string{
				"proc/self/mountinfo": overlayLine,
				"proc/self/cgroup":    "0::/user.slice/user-1000.slice\n",
			},
			want: "",
		},
		{
			name:  "nothing to read at all",
			files: map[string]string{},
			want:  "",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			root := writeProcFixture(t, testCase.files)

			if got := composeprobe.DetectContainerID(root); got != testCase.want {
				t.Errorf("DetectContainerID = %q, want %q", got, testCase.want)
			}
		})
	}
}

func writeProcFixture(t *testing.T, files map[string]string) string {
	t.Helper()

	root := t.TempDir()

	for name, content := range files {
		path := filepath.Join(root, name)

		err := os.MkdirAll(filepath.Dir(path), 0o750)
		if err != nil {
			t.Fatalf("mkdir: %v", err)
		}

		err = os.WriteFile(path, []byte(content), 0o600)
		if err != nil {
			t.Fatalf("write: %v", err)
		}
	}

	return root
}

func bind(source, destination string) composeprobe.Mount {
	return composeprobe.Mount{Type: "bind", Source: source, Destination: destination}
}

func TestRequirePluginInvokesThePinnedBinaryRatherThanLettingTheCLIChoose(t *testing.T) {
	t.Parallel()

	pinned := executableFixture(t, "docker-compose", "#!/bin/sh\n")

	got, err := composeprobe.RequirePlugin(pinned)
	if err != nil {
		t.Fatalf("RequirePlugin: %v", err)
	}

	// A concrete file, never a command name: `docker compose` would hand the choice of binary to
	// plugin resolution, which reads a directory the operator mounts.
	if got != pinned {
		t.Errorf("resolved %q, want the pinned %q", got, pinned)
	}
}

// TestProbeCLIAtNeverResolves: the caller resolved and stamped a binary, so the probe must execute
// exactly that path — even one resolution would not accept — rather than resolving again and
// possibly probing a plugin that appeared in between.
func TestProbeCLIAtNeverResolves(t *testing.T) {
	t.Parallel()

	// Not executable and not absolute: RequirePlugin would refuse it outright.
	const given = "relative/not-a-plugin"

	var ran string

	version, err := composeprobe.ProbeCLIAt(t.Context(),
		func(_ context.Context, name string, _ ...string) ([]byte, error) {
			ran = name

			return []byte("v2.40.0\n"), nil
		}, given)
	if err != nil {
		t.Fatalf("ProbeCLIAt: %v", err)
	}

	if ran != given {
		t.Errorf("executed %q, want exactly the given %q", ran, given)
	}

	if version != "v2.40.0" {
		t.Errorf("version = %q, want v2.40.0", version)
	}
}
