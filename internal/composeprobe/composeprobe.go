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

// Package composeprobe answers the three questions that decide whether an agent can run Compose
// against a project at all: is the CLI there, can the agent read the project's files, and — the
// one that is easy to get wrong — is the file the agent reads the same file the daemon reads.
//
// The third is proven, never assumed. An agent in a container reads paths through its own mount
// namespace while the daemon resolves them on the host, so `/srv/compose/media/compose.yaml` can
// name two different files at once. The proof is a bind whose source and destination are the same
// path: only then does a path mean one file to both. An agent that cannot establish that — because
// it is containerized and cannot identify its own container — is refused with that reason, because
// "probably fine" is the assumption this package exists to remove.
package composeprobe

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ErrRefused is the class of every refusal here. Like a scan refusal it is a decision about the
// environment, not a transient failure: it will not resolve on a retry.
var ErrRefused = errors.New("compose probe refused")

func refuse(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrRefused, fmt.Sprintf(format, args...))
}

// Runner executes a command and returns its stdout. The agent wires this to os/exec; tests wire it
// to a stub, so nothing here needs a Compose binary to be exercised.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// versionShape is deliberately loose: it rejects an empty answer, a usage message, or a shell error
// leaking through, without pretending to know how a future plugin numbers itself.
var versionShape = regexp.MustCompile(`^v?\d+\.\d+`)

// ProbeCLI reports the Compose plugin version the agent can actually invoke.
//
// `version --short` rather than `version`: it is the only form whose output is a bare version, so a
// changed banner cannot be misread as a changed version.
func ProbeCLI(ctx context.Context, run Runner) (string, error) {
	out, err := run(ctx, "docker", "compose", "version", "--short")
	if err != nil {
		return "", refuse("`docker compose version --short` failed: %v", err)
	}

	version := strings.TrimSpace(string(out))
	if !versionShape.MatchString(version) {
		return "", refuse("`docker compose version --short` answered %q, which is not a version",
			truncate(version))
	}

	return version, nil
}

// ProbeReadable checks that every path the project depends on can be opened.
//
// Opened, not read: the point is to fail here rather than mid-refresh, and the contents of a
// project's env files are none of Runhold's business.
func ProbeReadable(paths []string) error {
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			return refuse("%s cannot be read: %v", path, err)
		}

		_ = file.Close()
	}

	return nil
}

// Mount is one entry from the agent's own container inspect.
type Mount struct {
	Type        string
	Source      string
	Destination string
}

// Environment is where the agent runs, as far as it can establish.
type Environment struct {
	// Containerized is whether the agent process runs inside a container.
	Containerized bool
	// ContainerID is the agent's own container, empty when it runs containerized but could not
	// identify itself. That case is refused rather than assumed safe.
	ContainerID string
	// Mounts are the agent container's mounts. Meaningless when Containerized is false.
	Mounts []Mount
}

// ProvePathIdentity proves that each path names the same file to the agent and to the daemon.
//
// A native agent satisfies this trivially: it and the daemon share one filesystem view, so a path
// is a path. A containerized agent must show, for each path independently, a bind mount whose
// source and destination are identical and which contains the path — identical because a bind that
// relocates a directory (`/host/x` → `/app/x`) makes the agent's `/app/x/compose.yaml` and the
// daemon's `/app/x/compose.yaml` two different files, and per-path because `working_dir` being
// covered says nothing about an env file that resolved elsewhere beneath it.
func ProvePathIdentity(env Environment, paths []string) error {
	// A native agent has nothing to prove, so this early return is only as safe as
	// DetectContainerized is honest — which is why that function takes three independent signals
	// rather than one, and why every one of them is positive evidence.
	if !env.Containerized {
		return nil
	}

	if env.ContainerID == "" {
		return refuse(
			"the agent runs in a container but cannot identify its own container, so it " +
				"cannot prove the files it reads are the files the daemon reads",
		)
	}

	for _, path := range paths {
		if !filepath.IsAbs(path) {
			return refuse("%s is not absolute, so no mount can be shown to cover it", path)
		}

		if !coveredByIdentityBind(env.Mounts, path) {
			return refuse(
				"%s is not covered by a bind mounted at its own path in container %s; the agent and "+
					"the daemon would resolve it to different files",
				path,
				env.ContainerID,
			)
		}
	}

	return nil
}

func coveredByIdentityBind(mounts []Mount, path string) bool {
	for _, mount := range mounts {
		if mount.Type != "bind" || mount.Source != mount.Destination {
			continue
		}

		if pathWithin(mount.Destination, path) {
			return true
		}
	}

	return false
}

// pathWithin reports whether path is dir itself or lies beneath it. Both are cleaned first so that
// a trailing separator or an uncleaned `.` cannot decide the answer.
func pathWithin(dir, path string) bool {
	dir = filepath.Clean(dir)
	path = filepath.Clean(path)

	if dir == path {
		return true
	}

	if dir == string(filepath.Separator) {
		return strings.HasPrefix(path, dir)
	}

	return strings.HasPrefix(path, dir+string(filepath.Separator))
}

// mountedFromContainerDir matches the container directory a runtime binds its generated files out
// of: `…/containers/<id>/resolv.conf` under Docker, `…/overlay-containers/<id>/userdata/…` under
// podman. Anchored on that directory rather than on "64 hex characters anywhere", because a
// container's own mount table also carries `upperdir=/var/lib/docker/overlay2/<64 hex>/diff` —
// which appears first, and is a storage layer, not a container.
var mountedFromContainerDir = regexp.MustCompile(`containers/([0-9a-f]{64})/`)

// injectedFiles are the destinations a container runtime binds those generated files onto. The
// destination is what tells the two sides apart: inside the container the mount lands on
// `/etc/resolv.conf`, while on the host the same container directory shows up mounted at
// `/var/lib/docker/containers/<id>/mounts/shm` — so matching the source alone would read every
// Docker host as a container.
var injectedFiles = map[string]bool{
	"/etc/resolv.conf": true,
	"/etc/hostname":    true,
	"/etc/hosts":       true,
}

// cgroupContainerID matches a full-length container ID in a cgroup path — a bare Docker or
// containerd path, or a systemd scope (`docker-<id>.scope`, `crio-<id>.scope`, `libpod-<id>.scope`).
var cgroupContainerID = regexp.MustCompile(`(?:^|[/-])([0-9a-f]{64})(?:[/.]|\s|$)`)

// cgroupContainerSlice matches the paths that say "in a container" without naming which one. They
// are evidence of containerization and no help in identifying the container, which is exactly the
// case the caller refuses rather than guesses at.
var cgroupContainerSlice = regexp.MustCompile(`/(?:kubepods|libpod|lxc)`)

// DetectContainerized reports whether the agent runs inside a container, judged from root (`/` in
// production; a fixture directory in tests).
//
// Three independent signals, because no single one is universal and reading a containerized agent
// as native is the dangerous direction: it would skip the path-identity proof entirely for the
// case the proof exists for. `/.dockerenv` covers Docker; a container-injected `/etc/resolv.conf`
// covers Docker and podman; a container cgroup path covers containerd, CRI-O and Kubernetes.
func DetectContainerized(root string) bool {
	_, err := os.Stat(filepath.Join(root, ".dockerenv"))
	if err == nil {
		return true
	}

	if containerFromMountinfo(readProc(root, "mountinfo")) != "" {
		return true
	}

	cgroup := readProc(root, "cgroup")

	return cgroupContainerID.Match(cgroup) || cgroupContainerSlice.Match(cgroup)
}

// DetectContainerID recovers the agent's own container ID from the kernel's own bookkeeping.
//
// Two sources, because neither is universal: the mount table names the container directory for the
// files the runtime injects, and the cgroup path names it under most runtimes. An empty answer is
// honest — the caller refuses on it rather than guessing.
func DetectContainerID(root string) string {
	id := containerFromMountinfo(readProc(root, "mountinfo"))
	if id != "" {
		return id
	}

	return containerFromCgroup(readProc(root, "cgroup"))
}

// containerFromMountinfo reads the ID out of a mount whose source is a container directory and
// whose destination is one of the files a runtime injects.
//
// Fields, per the kernel's own documentation: id, parent, major:minor, root, mount point, options,
// then optional fields, a `-` separator, and the filesystem details. Only the root and the mount
// point are needed here.
func containerFromMountinfo(data []byte) string {
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || !injectedFiles[fields[4]] {
			continue
		}

		match := mountedFromContainerDir.FindStringSubmatch(fields[3])
		if match != nil {
			return match[1]
		}
	}

	return ""
}

func containerFromCgroup(data []byte) string {
	match := cgroupContainerID.FindSubmatch(data)
	if match != nil {
		return string(match[1])
	}

	return ""
}

func readProc(root, name string) []byte {
	data, err := os.ReadFile(filepath.Join(root, "proc", "self", name))
	if err != nil {
		return nil
	}

	return data
}

// truncate keeps an unexpected command answer from being quoted at length into a log line.
func truncate(value string) string {
	const limit = 64

	if len(value) <= limit {
		return value
	}

	return value[:limit] + "…"
}
