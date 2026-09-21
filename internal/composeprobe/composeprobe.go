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
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// ErrRefused is the class of every refusal here. Like a scan refusal it is a decision about the
// environment, not a transient failure: it will not resolve on a retry.
var ErrRefused = errors.New("compose probe refused")

func refuse(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrRefused, fmt.Sprintf(format, args...))
}

// Runner executes a command and returns its stdout. The agent wires this to ExecRunner; tests wire
// it to a stub, so nothing here needs a Compose binary to be exercised.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// probePath is the PATH a probe's child gets, and the first place a command name is looked up.
const probePath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// probeEnv is the entire environment a probe's child process gets.
//
// Constructed rather than inherited, and that is the point. The agent's own environment carries
// DOCKER_CONFIG, pointing at a directory the operator mounts, and the Docker CLI searches
// $DOCKER_CONFIG/cli-plugins ahead of the system plugin directory and additionally honors
// cliPluginsExtraDirs from the config file there. Inheriting it would mean anything able to write
// that directory gets a binary of its choosing executed by this agent — as root, with the Docker
// socket, on every heartbeat. HOME is dropped for the same reason: it is the fallback the CLI uses
// when DOCKER_CONFIG is unset.
//
// A version probe needs no registry credentials, so nothing is lost by withholding them.
var probeEnv = []string{"PATH=" + probePath}

// MaxOutputBytes bounds how much of a command's stdout is retained.
//
// Not a formality: the Compose CLI's output is not Runhold's to size, and reading it with no bound
// means an agent's memory is decided by whatever a project's files make the CLI print.
//
// The number is above what the declared cardinality caps can produce, not below it: a project at
// the maximum — 256 services of 256-byte names, one per line — prints just over 64 KiB, and a
// budget under that would refuse a project the caps explicitly allow and leave it permanently
// unenumerable. 256 KiB clears every list form with room to spare while still being a bound.
const MaxOutputBytes = 256 * 1024

// ExecRunner runs commands for real, in a constructed environment.
//
// Only stdout is returned, and only up to MaxOutputBytes of it. A failing command's stderr is
// folded into the error, so a refusal can say what happened without a successful probe's output
// ever being contaminated by a warning the tool wrote to stderr.
func ExecRunner(ctx context.Context, name string, args ...string) ([]byte, error) {
	// Resolved here rather than by os/exec, so the standard directories are consulted first: the
	// child's PATH governs what the child resolves, not what this process resolves for it.
	resolved, err := lookPath(name)
	if err != nil {
		return nil, err
	}

	var stdout, stderr bytes.Buffer

	cmd := exec.CommandContext(ctx, resolved, args...)
	// One byte past the budget, so an output that exactly fills it can be told apart from one that
	// overran: the writer stops at the limit either way, and the extra byte is what makes the
	// overrun observable rather than silently truncating into a shorter list of names.
	cmd.Stdout = &boundedWriter{into: &stdout, limit: MaxOutputBytes + 1}
	cmd.Stderr = &boundedWriter{into: &stderr, limit: MaxOutputBytes}
	cmd.Env = probeEnv

	err = cmd.Run()
	if err != nil {
		return nil, fmt.Errorf("run %s: %w: %s", name, err, truncate(stderr.String()))
	}

	if stdout.Len() > MaxOutputBytes {
		return nil, refuse("%s produced more than %d bytes of output", name, MaxOutputBytes)
	}

	return stdout.Bytes(), nil
}

// boundedWriter keeps a command's output from being sized by the command.
//
// It reports every write as accepted while discarding what does not fit, because reporting a short
// write would make the child fail with a broken pipe -- a failure about Runhold's buffer rather
// than about the command, and one the caller would then have to explain.
type boundedWriter struct {
	into  *bytes.Buffer
	limit int
}

func (w *boundedWriter) Write(data []byte) (int, error) {
	room := w.limit - w.into.Len()
	if room > 0 {
		if len(data) < room {
			room = len(data)
		}

		w.into.Write(data[:room])
	}

	return len(data), nil
}

// lookPath resolves a command name: the standard directories first, then the inherited PATH. A name
// that already carries a separator is taken as given — that is the pinned-plugin case, which names
// its binary outright.
//
// The inherited fallback is deliberate. What closes the plugin-redirection hazard is withholding
// DOCKER_CONFIG and HOME from the child, since that directory is operator-mounted data that the
// Docker CLI reads plugin settings out of. Refusing to look outside the standard directories would
// defend against something else entirely — whoever controls the agent's startup environment, which
// is whoever starts the agent — and would cost a native agent its Compose: a snap, Homebrew or Nix
// install of the Docker CLI lives nowhere in that list, and the agent would report a permanent
// "Compose is not available here" on a host that has it, naming directories the operator cannot
// change.
func lookPath(name string) (string, error) {
	if strings.ContainsRune(name, os.PathSeparator) {
		return name, nil
	}

	for _, dir := range filepath.SplitList(probePath) {
		candidate := filepath.Join(dir, name)
		if executableFile(candidate) {
			return candidate, nil
		}
	}

	found, err := exec.LookPath(name)
	if err != nil {
		return "", refuse("%s was not found in %s, nor on the agent's own PATH", name, probePath)
	}

	return found, nil
}

// versionShape is deliberately loose: it rejects an empty answer, a usage message, or a shell error
// leaking through, without pretending to know how a future plugin numbers itself.
var versionShape = regexp.MustCompile(`^v?\d+\.\d+`)

// DefaultPluginPath is where Runhold's own agent image installs the pinned Compose plugin.
const DefaultPluginPath = "/usr/local/lib/docker/cli-plugins/docker-compose"

// ProbeCLI reports the version of the Compose binary this agent would actually run.
//
// One resolver, shared with RequirePlugin, and that is the point: a probe that answered through
// `docker compose` while a refresh invoked a pinned path would report a version belonging to a
// different binary than the one that runs, and would advertise a capability the refresh then
// refuses. Whatever RequirePlugin will not resolve, this reports as unavailable.
//
// `version --short` rather than `version`: it is the only form whose output is a bare version, so a
// changed banner cannot be misread as a changed version.
//
// A timeout is not a refusal. A refusal says the answer will not change; a context that expired
// says nothing about Compose at all, and reporting it as a refusal would show a slow probe as a
// settled decision.
func ProbeCLI(ctx context.Context, run Runner, pluginPath string) (string, error) {
	return probeCLI(ctx, run, pluginPath, pluginDirs)
}

// probeCLI is ProbeCLI with the search directories given, so a test can establish what the probe
// answers when no Compose is installed anywhere -- unobservable on a machine that has Docker.
func probeCLI(ctx context.Context, run Runner, pluginPath string, dirs []string) (string, error) {
	resolved, err := requirePlugin(pluginPath, dirs)
	if err != nil {
		return "", err
	}

	return ProbeCLIAt(ctx, run, resolved)
}

// ProbeCLIAt reports the version of exactly the binary at resolved, which the caller has already
// resolved with RequirePlugin. It never resolves on its own: a caller that stamps the file it
// resolved and then probes must be probing that same file, and a second resolution in between could
// pick a plugin that appeared meanwhile and report its version under the first one's name.
//
// Same answers as ProbeCLI: a refusal when the binary fails or does not answer with a version, and
// an ordinary error when the context expired, which says nothing about Compose.
func ProbeCLIAt(ctx context.Context, run Runner, resolved string) (string, error) {
	args := []string{"version", "--short"}

	out, err := run(ctx, resolved, args...)
	if err != nil {
		ctxErr := ctx.Err()
		if ctxErr != nil {
			return "", fmt.Errorf("compose CLI probe interrupted: %w", ctxErr)
		}

		return "", refuse("`%s %s` failed: %v", resolved, strings.Join(args, " "), err)
	}

	version := strings.TrimSpace(string(out))
	if !versionShape.MatchString(version) {
		return "", refuse("`%s version --short` answered %q, which is not a version",
			resolved, truncate(version))
	}

	return version, nil
}

// pluginDirs are the directories a Docker CLI plugin is installed into. Searched by this package
// itself, which is the difference that matters: what is forbidden is letting the Docker CLI resolve
// the plugin, since it consults $DOCKER_CONFIG/cli-plugins and honors cliPluginsExtraDirs from a
// file the operator mounts — so plugin resolution runs a binary of that file's choosing. Reading
// these directories directly reaches the same binary without asking operator data where to look.
var pluginDirs = []string{
	"/usr/local/lib/docker/cli-plugins",
	"/usr/local/libexec/docker/cli-plugins",
	"/usr/lib/docker/cli-plugins",
	"/usr/libexec/docker/cli-plugins",
}

// pluginName is the plugin binary's name, which is also the name Compose ships standalone.
const pluginName = "docker-compose"

// RequirePlugin resolves the Compose binary a mutating invocation may use, as an absolute path.
//
// A refresh must never go through `docker compose`: the whole point of pinning a plugin is defeated
// if the CLI is left to decide which binary that is, and the version an operator was shown would
// then belong to a different binary than the one that ran. So the answer is always a concrete
// executable file, and a resolution that cannot produce one refuses rather than falling back to
// something the CLI would have picked.
//
// pluginPath empty means the agent image's own pinned location. A native agent that installed
// Compose elsewhere — a distribution package, Homebrew, Nix — is still served, by searching the
// standard plugin directories and then the inherited PATH; what it is not served by is handing the
// choice to a config file. A relative result is refused: a relative PATH entry resolves against
// whatever directory the process happens to be in, which is exactly the ambiguity this removes.
func RequirePlugin(pluginPath string) (string, error) {
	return requirePlugin(pluginPath, pluginDirs)
}

// requirePlugin is RequirePlugin with the search directories given, so a test can establish what
// happens when nothing is installed anywhere — which on a developer's own machine, with Docker and
// its plugins installed, is otherwise unobservable.
func requirePlugin(pluginPath string, dirs []string) (string, error) {
	if pluginPath == "" {
		pluginPath = DefaultPluginPath
	}

	if executableFile(pluginPath) {
		if !filepath.IsAbs(pluginPath) {
			return "", refuse(
				"%s is not an absolute path, so which binary it names depends on the "+
					"working directory",
				pluginPath,
			)
		}

		return pluginPath, nil
	}

	for _, dir := range dirs {
		candidate := filepath.Join(dir, pluginName)
		if executableFile(candidate) {
			return candidate, nil
		}
	}

	found, err := exec.LookPath(pluginName)
	if err != nil || !filepath.IsAbs(found) {
		return "", refuse(
			"no Compose binary was found at %s, in %s, or as an absolute path on the agent's own PATH",
			pluginPath,
			strings.Join(dirs, ", "),
		)
	}

	return found, nil
}

// executableFile reports whether path is a regular file with an execute bit. A directory or a
// non-executable placeholder at the pinned location is not a Compose plugin, and treating it as one
// would report a refusal only once the invocation failed.
func executableFile(path string) bool {
	info, err := os.Stat(path)

	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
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

// unixScheme is the only Docker endpoint form a Compose refresh supports.
const unixScheme = "unix://"

// ProbeDaemonEndpoint reports whether a Compose child process can be pinned to the daemon this
// agent is talking to.
//
// It has to be pinned rather than left to its defaults, because the agent's own client is built
// from the environment and may be on a non-default socket: a child that fell back to the standard
// one would mutate a different engine than the one Runhold inspected. Comparing daemon identities
// afterwards is not an option either — none of the allowlisted Compose subcommands reports one, and
// widening the allowlist to `docker info` reintroduces exactly the surface the allowlist removes.
// So the two are made the same daemon by construction, and an endpoint that cannot be reproduced
// for a child is refused here rather than silently swapped for the default socket.
//
// Only `unix://` in v0.6. Reconstructing a TCP or TLS endpoint and its material for a child process
// is later work.
//
// Probed where capability is decided, not only where the child is built: an agent on a TCP endpoint
// must report its projects ineligible with this reason, rather than advertising a refresh that
// fails after it is dispatched.
func ProbeDaemonEndpoint(host string) error {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" {
		return refuse("the agent's Docker endpoint is not known, so a child cannot be pinned to it")
	}

	if !strings.HasPrefix(trimmed, unixScheme) || trimmed == unixScheme {
		return refuse("Compose refresh supports a unix:// Docker endpoint only, not %s",
			truncate(trimmed))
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
	// Undetermined says why the agent could not establish whether it runs in a container, empty
	// when it could. "Native" needs positive evidence -- no /.dockerenv, and both proc files read
	// and naming no container -- so evidence that could not be read is recorded here rather than
	// read as native, which is the dangerous direction: it would skip the proof.
	Undetermined string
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
	// First, because the native early return below is only as safe as detection is honest: an
	// agent that could not read the evidence is not known to be native.
	if env.Undetermined != "" {
		return refuse(
			"the agent could not establish whether it runs in a container: %s", env.Undetermined)
	}

	// A native agent has nothing to prove, so this early return is only as safe as
	// DetectContainerized is honest — which is why that function takes three independent signals
	// rather than one, why every one of them is positive evidence, and why "native" itself needs
	// positive evidence too.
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

// MountLookup reads the mounts of the agent's own container.
//
// A function rather than a Docker client because this package must not depend on one: the mounts
// come from an inspect the caller already has a client for, and a native agent -- which has no
// container to inspect -- simply passes nil.
type MountLookup func(ctx context.Context, containerID string) ([]Mount, error)

// requireProcEvidence makes a missing /proc/self file undetermined rather than "no evidence of a
// container". A Linux container can run with /proc unmounted and no /.dockerenv, and that must not
// read as native. Elsewhere there is no procfs to read, and an agent there cannot be a Linux
// container, so a developer's native macOS agent keeps working.
var requireProcEvidence = runtime.GOOS == "linux"

// Why DetectEnvironment could not give a value every caller can trust. The value is still
// returned, and ProvePathIdentity refuses it; the error is what tells a caller not to keep it.
var (
	errEnvironmentUndetermined = errors.New(
		"could not establish whether the agent runs in a container",
	)
	errNoContainerID = errors.New("the agent runs in a container but cannot identify it")
	errNoMountLookup = errors.New("the agent runs in a container but cannot inspect it")
	errMountLookup   = errors.New("the agent's own container mounts could not be read")
)

// DetectEnvironment establishes where this agent runs.
//
// One implementation, called by everything that needs the answer: capability reporting and the
// refresh that acts on it must judge path identity against the same environment, and two copies of
// this would eventually disagree about whether a proof is even possible.
//
// The error is non-nil whenever the value is not one a caller could keep: the evidence could not be
// read (Undetermined is set), the agent is containerized and cannot recover its own container ID,
// it is containerized and has no way to inspect itself, or that inspection failed. Each of those
// values is refused by ProvePathIdentity; the error is what tells a caller to try again next time
// rather than remember it.
//
// A failed self-inspection leaves ContainerID empty on purpose. ProvePathIdentity refuses a
// containerized agent that cannot identify itself, which is the honest answer; substituting "assume
// native" here would silently skip the proof for exactly the case it exists for.
func DetectEnvironment(ctx context.Context, root string, mounts MountLookup) (Environment, error) {
	return detectEnvironment(ctx, root, mounts, requireProcEvidence)
}

func detectEnvironment(
	ctx context.Context,
	root string,
	mounts MountLookup,
	requireProc bool,
) (Environment, error) {
	evidence := readEvidence(root, requireProc)

	environment := Environment{
		Containerized: evidence.containerized(),
		Undetermined:  evidence.undetermined(),
	}

	// A positive container signal wins over unreadable evidence: whatever could not be read, the
	// agent is in a container and must prove every path. Only "native" needs complete evidence.
	if environment.Containerized {
		environment.Undetermined = ""
	}

	if environment.Undetermined != "" {
		return environment, fmt.Errorf(
			"%w: %s",
			errEnvironmentUndetermined,
			environment.Undetermined,
		)
	}

	if !environment.Containerized {
		return environment, nil
	}

	environment.ContainerID = evidence.containerID()
	if environment.ContainerID == "" {
		return environment, errNoContainerID
	}

	if mounts == nil {
		return environment, errNoMountLookup
	}

	found, err := mounts(ctx, environment.ContainerID)
	if err != nil {
		// The container is identified but its mounts could not be read, so nothing can be proven
		// about any path. Clearing the ID routes this into the same refusal, with the same reason:
		// the agent cannot show that what it reads is what the daemon reads.
		environment.ContainerID = ""

		return environment, fmt.Errorf("%w: %w", errMountLookup, err)
	}

	environment.Mounts = found

	return environment, nil
}

// DetectContainerized reports whether the agent runs inside a container, judged from root (`/` in
// production; a fixture directory in tests).
//
// Three independent signals, because no single one is universal and reading a containerized agent
// as native is the dangerous direction: it would skip the path-identity proof entirely for the
// case the proof exists for. `/.dockerenv` covers Docker; a container-injected `/etc/resolv.conf`
// covers Docker and podman; a container cgroup path covers containerd, CRI-O and Kubernetes.
//
// False here is "no positive signal", not "native": DetectEnvironment is what also asks whether the
// evidence could be read at all.
func DetectContainerized(root string) bool {
	found := readEvidence(root, requireProcEvidence)

	return found.containerized()
}

// DetectContainerID recovers the agent's own container ID from the kernel's own bookkeeping.
//
// Two sources, because neither is universal: the mount table names the container directory for the
// files the runtime injects, and the cgroup path names it under most runtimes. An empty answer is
// honest — the caller refuses on it rather than guessing.
func DetectContainerID(root string) string {
	found := readEvidence(root, requireProcEvidence)

	return found.containerID()
}

// evidence is everything containerization is judged from, read once so every answer about one
// environment comes from the same reads.
type evidence struct {
	dockerenv   bool
	mountinfo   []byte
	cgroup      []byte
	unreadables []string
}

// readEvidence reads the three signals under root. A signal that could not be read is recorded as
// unreadable -- a /.dockerenv stat that failed for any reason other than not existing, a proc file
// that exists and cannot be read, or (when requireProc) a proc file that is missing.
func readEvidence(root string, requireProc bool) evidence {
	var found evidence

	_, err := os.Stat(filepath.Join(root, ".dockerenv"))

	switch {
	case err == nil:
		found.dockerenv = true
	case !errors.Is(err, fs.ErrNotExist):
		found.unreadables = append(found.unreadables, "cannot stat /.dockerenv: "+err.Error())
	}

	found.mountinfo = found.readProc(root, "mountinfo", requireProc)
	found.cgroup = found.readProc(root, "cgroup", requireProc)

	return found
}

func (ev *evidence) readProc(root, name string, requireProc bool) []byte {
	data, err := readProc(root, name)
	if err == nil {
		return data
	}

	if errors.Is(err, fs.ErrNotExist) && !requireProc {
		return nil
	}

	ev.unreadables = append(ev.unreadables, err.Error())

	return nil
}

func (ev *evidence) containerized() bool {
	if ev.dockerenv || containerFromMountinfo(ev.mountinfo) != "" {
		return true
	}

	return cgroupContainerID.Match(ev.cgroup) || cgroupContainerSlice.Match(ev.cgroup)
}

func (ev *evidence) containerID() string {
	id := containerFromMountinfo(ev.mountinfo)
	if id != "" {
		return id
	}

	return containerFromCgroup(ev.cgroup)
}

func (ev *evidence) undetermined() string {
	return strings.Join(ev.unreadables, "; ")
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

func readProc(root, name string) ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(root, "proc", "self", name))
	if err != nil {
		return nil, fmt.Errorf("read /proc/self/%s: %w", name, err)
	}

	return data, nil
}

// truncate keeps an unexpected command answer from being quoted at length into a log line.
func truncate(value string) string {
	const limit = 64

	if len(value) <= limit {
		return value
	}

	return value[:limit] + "…"
}
