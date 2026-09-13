//go:build integration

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

package integration_test

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/volume"
	rawdocker "github.com/docker/docker/client"
	"github.com/docker/docker/pkg/stdcopy"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/composelabels"
	"github.com/leinardi/runhold/internal/composescan"
	"github.com/leinardi/runhold/internal/testenv"
)

// composeBinImage returns the plugin build Runhold actually pins.
//
// Read from the classification manifest rather than written out here, because a fourth hand-copied
// digest is a fourth place to forget. The manifest is already bound to the Dockerfile's FROM line
// by TestManifestPinsThePluginTheDockerfileInstalls, so deriving from it means a dependabot bump
// moves this harness too — instead of leaving it measuring, and vouching for, a build the agent
// image no longer ships.
func composeBinImage(t *testing.T) string {
	t.Helper()

	manifest, err := composescan.LoadManifest()
	require.NoError(t, err, "load the Compose classification manifest")

	plugin := manifest.Plugin
	require.NotEmpty(t, plugin.Image, "the manifest names no plugin image")
	require.NotEmpty(t, plugin.Version, "the manifest names no plugin version")
	require.NotEmpty(t, plugin.Digest, "the manifest names no plugin digest")

	return plugin.Image + ":" + plugin.Version + "@" + plugin.Digest
}

// composeAppImage is what the fixture projects declare. Alpine rather than nginx: these projects
// are started for real, and the smallest image that stays running is the cheapest one to start.
const composeAppImage = "alpine:3.21"

// composeWait bounds one plugin invocation, including an image pull.
const composeWait = 120 * time.Second

// composeConfigDir is where a fixture's Docker config lands inside the plugin container. It is a
// directory, not a file, because DOCKER_CONFIG names the directory the CLI reads config.json from —
// the same shape the agent hands a refresh.
const composeConfigDir = "/docker-config"

// baseProject is the smallest project these cases build on: one service that stays running.
const baseProject = `services:
  web:
    image: ` + composeAppImage + `
    command: ["sleep", "600"]
`

// opCtx bounds one Docker API call at composeWait, the only bound any caller ever asked for --
// long enough to cover an image pull, which the registry-facing calls need as well.
//
// Derived from context.Background rather than from t.Context(): teardown runs after the test's own
// context is canceled, and a fixture that could not clean up would leave a project's containers,
// networks and volumes behind for every later case to trip over.
func opCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), composeWait)
}

// composeResult is one plugin invocation's outcome.
type composeResult struct {
	stdout   string
	stderr   string
	exitCode int64
}

// combined is for assertions that do not care which stream carried the message.
func (res composeResult) combined() string {
	return res.stdout + res.stderr
}

// composeFixture is one Compose project, run through the pinned plugin against the cluster's own
// daemon.
type composeFixture struct {
	cli *rawdocker.Client
	// plugin is the pinned plugin's image reference, resolved once per fixture.
	plugin  string
	name    string
	files   map[string]string
	dockerd string
	// dockerConfig is the config.json the plugin is given as DOCKER_CONFIG, empty when it gets
	// none. It is copied into the plugin container rather than bound from the host, so a case can
	// hand the plugin a credential without the test needing a writable path on the node.
	dockerConfig string
}

// newComposeFixture prepares a project and guarantees its teardown.
//
// The plugin runs as a container on the same daemon it talks to, with that daemon's socket bound
// in. That is what makes this a test of the pinned artifact rather than of the host's Compose: the
// binary under test is the one from the pinned image, byte for byte.
func newComposeFixture(t *testing.T, files map[string]string) *composeFixture {
	t.Helper()

	cli, err := rawdocker.NewClientWithOpts(
		rawdocker.WithHost(cluster.Manager.DockerHost),
		rawdocker.WithAPIVersionNegotiation(),
	)
	require.NoError(t, err, "create a Docker client for the cluster manager")
	t.Cleanup(func() { _ = cli.Close() })

	plugin := composeBinImage(t)

	pullTestImage(t, cli, plugin)
	pullTestImage(t, cli, composeAppImage)

	fixture := &composeFixture{
		cli:    cli,
		plugin: plugin,
		// Named after the test, so two cases in the same run cannot adopt each other's containers,
		// networks or volumes — Compose keys all of them off the project name.
		name:  testenv.ResourceName(cluster.Spec.EnvID, composeProjectName(t)),
		files: files,
		// The plugin talks to the daemon over the socket the DinD node itself serves; the tcp
		// endpoint the test harness uses is not reachable from inside a container on that node.
		dockerd: "unix:///var/run/docker.sock",
	}

	t.Cleanup(func() { fixture.down(t) })

	return fixture
}

// composeProjectName derives a Compose-legal project name from the test's own name.
func composeProjectName(t *testing.T) string {
	t.Helper()

	name := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		default:
			return '-'
		}
	}, t.Name())

	// Compose caps nothing here, but a name built from a long subtest path makes every resource
	// name unreadable in a failure message.
	const maxName = 40

	if len(name) > maxName {
		name = name[len(name)-maxName:]
	}

	return strings.Trim(name, "-")
}

// write replaces one of the project's files, which is how a fixture edits its own declaration
// between two invocations.
func (fix *composeFixture) write(name, content string) {
	fix.files[name] = content
}

// run invokes the pinned plugin with the project's own files and returns what it said. A failure to
// invoke it at all is fatal: every case here is about what the plugin answered.
func (fix *composeFixture) run(t *testing.T, args ...string) composeResult {
	t.Helper()

	res, err := fix.tryRun(t, args...)
	require.NoError(t, err, "invoke the pinned Compose plugin")

	return res
}

// tryRun is run without the fatal assertions, for the teardown path. A require.* failure inside
// t.Cleanup calls runtime.Goexit and skips every cleanup still queued — in a teardown whose whole
// job is to not leave containers, networks and volumes behind, that is the opposite of robust.
func (fix *composeFixture) tryRun(t *testing.T, args ...string) (composeResult, error) {
	t.Helper()

	argv := append([]string{"--project-name", fix.name, "--project-directory", "/project"}, args...)

	createCtx, cancelCreate := opCtx()
	defer cancelCreate()

	created, createErr := fix.cli.ContainerCreate(createCtx, &container.Config{
		Image:      fix.plugin,
		Entrypoint: []string{"/docker-compose"},
		Cmd:        argv,
		WorkingDir: "/project",
		Env:        fix.env(),
		Labels:     map[string]string{testenv.LabelEnvID: cluster.Spec.EnvID},
	}, &container.HostConfig{
		Binds: []string{"/var/run/docker.sock:/var/run/docker.sock"},
	}, nil, nil, "")
	if createErr != nil {
		return composeResult{}, fmt.Errorf("create the compose plugin container: %w", createErr)
	}

	t.Cleanup(func() {
		removeCtx, cancelRemove := opCtx()
		defer cancelRemove()

		_ = fix.cli.ContainerRemove(removeCtx, created.ID, container.RemoveOptions{Force: true})
	})

	err := fix.copyProject(t, created.ID)
	if err != nil {
		return composeResult{}, err
	}

	startCtx, cancelStart := opCtx()
	defer cancelStart()

	err = fix.cli.ContainerStart(startCtx, created.ID, container.StartOptions{})
	if err != nil {
		return composeResult{}, fmt.Errorf("start the compose plugin container: %w", err)
	}

	ctx, cancel := opCtx()
	defer cancel()

	statusCh, errCh := fix.cli.ContainerWait(ctx, created.ID, container.WaitConditionNotRunning)

	var code int64

	select {
	case waitErr := <-errCh:
		return composeResult{}, fmt.Errorf("wait for the compose plugin container: %w", waitErr)
	case status := <-statusCh:
		code = status.StatusCode
	}

	stdout, stderr, err := containerOutput(fix.cli, created.ID)
	if err != nil {
		return composeResult{}, err
	}

	return composeResult{stdout: stdout, stderr: stderr, exitCode: code}, nil
}

// mustRun is run for the invocations whose failure would make the rest of a case meaningless.
func (fix *composeFixture) mustRun(t *testing.T, args ...string) composeResult {
	t.Helper()

	res := fix.run(t, args...)
	require.Zerof(t, res.exitCode, "compose %v failed: %s", args, res.combined())

	return res
}

// env is the environment the plugin container runs with. DOCKER_CONFIG is set only when a case
// gave the fixture one, which is what makes "no credential configured" and "this credential
// configured" two different invocations of the same argv.
func (fix *composeFixture) env() []string {
	env := []string{"DOCKER_HOST=" + fix.dockerd}
	if fix.dockerConfig != "" {
		env = append(env, "DOCKER_CONFIG="+composeConfigDir)
	}

	return env
}

// copyProject writes the project's files into the plugin container before it starts.
func (fix *composeFixture) copyProject(t *testing.T, containerID string) error {
	t.Helper()

	var buf bytes.Buffer

	writer := tar.NewWriter(&buf)

	for name, content := range fix.files {
		err := writer.WriteHeader(&tar.Header{
			Name: "project/" + name,
			Mode: 0o600,
			Size: int64(len(content)),
		})
		if err != nil {
			return fmt.Errorf("write tar header for %q: %w", name, err)
		}

		_, err = writer.Write([]byte(content))
		if err != nil {
			return fmt.Errorf("write %q into the project archive: %w", name, err)
		}
	}

	if fix.dockerConfig != "" {
		err := writer.WriteHeader(&tar.Header{
			Name: strings.TrimPrefix(composeConfigDir, "/") + "/config.json",
			Mode: 0o600,
			Size: int64(len(fix.dockerConfig)),
		})
		if err != nil {
			return fmt.Errorf("write tar header for the Docker config: %w", err)
		}

		_, err = writer.Write([]byte(fix.dockerConfig))
		if err != nil {
			return fmt.Errorf("write the Docker config into the archive: %w", err)
		}
	}

	err := writer.Close()
	if err != nil {
		return fmt.Errorf("close the project archive: %w", err)
	}

	ctx, cancel := opCtx()
	defer cancel()

	err = fix.cli.CopyToContainer(ctx, containerID, "/", &buf,
		container.CopyToContainerOptions{})
	if err != nil {
		return fmt.Errorf("copy the project into the plugin container: %w", err)
	}

	return nil
}

// down removes everything the project created, including resources `up` may have made on its own —
// which is the very question one of these cases exists to answer.
func (fix *composeFixture) down(t *testing.T) {
	t.Helper()

	res, err := fix.tryRun(t, "down", "--volumes", "--remove-orphans", "--timeout", "1")
	if err != nil {
		t.Logf("compose down for %s could not run: %v", fix.name, err)

		return
	}

	if res.exitCode != 0 {
		t.Logf("compose down for %s exited %d: %s", fix.name, res.exitCode, res.combined())
	}
}

// containers lists the project's own containers, by the label Compose stamps on them.
func (fix *composeFixture) containers(t *testing.T) []container.Summary {
	t.Helper()

	ctx, cancel := opCtx()
	defer cancel()

	found, err := fix.cli.ContainerList(ctx, container.ListOptions{
		All: true,
		Filters: filters.NewArgs(
			filters.Arg("label", composelabels.Project+"="+fix.name)),
	})
	require.NoError(t, err, "list the project's containers")

	return found
}

// serviceContainers is containers narrowed to one service.
func (fix *composeFixture) serviceContainers(t *testing.T, service string) []container.Summary {
	t.Helper()

	var matched []container.Summary

	all := fix.containers(t)
	for idx := range all {
		if all[idx].Labels[composelabels.Service] == service {
			matched = append(matched, all[idx])
		}
	}

	return matched
}

// volumeCreatedAt reports the daemon's creation time for one of the project's volumes.
func (fix *composeFixture) volumeCreatedAt(t *testing.T, name string) string {
	t.Helper()

	ctx, cancel := opCtx()
	defer cancel()

	found, err := fix.cli.VolumeList(ctx, volume.ListOptions{
		Filters: filters.NewArgs(filters.Arg("name", fix.name+"_"+name)),
	})
	require.NoError(t, err, "list volumes")

	for _, candidate := range found.Volumes {
		if candidate != nil && candidate.Name == fix.name+"_"+name {
			return candidate.CreatedAt
		}
	}

	t.Fatalf("volume %q is not on the daemon", name)

	return ""
}

// precreate creates one of the project's declared resources ahead of `up`, labeled the way Compose
// labels its own, so the plugin adopts it instead of treating it as a stranger.
func (fix *composeFixture) precreate(t *testing.T, name string) {
	t.Helper()

	ctx, cancel := opCtx()
	defer cancel()

	labels := map[string]string{
		composelabels.Project: fix.name,
		testenv.LabelEnvID:    cluster.Spec.EnvID,
	}

	switch name {
	case "used", "unused":
		_, err := fix.cli.NetworkCreate(ctx, fix.name+"_"+name, network.CreateOptions{
			Labels: map[string]string{
				composelabels.Project: fix.name,
				composelabels.Network: name,
				testenv.LabelEnvID:    cluster.Spec.EnvID,
			},
		})
		require.NoError(t, err, "pre-create network %q", name)
	default:
		labels[composelabels.Volume] = name

		_, err := fix.cli.VolumeCreate(ctx, volume.CreateOptions{
			Name:   fix.name + "_" + name,
			Labels: labels,
		})
		require.NoError(t, err, "pre-create volume %q", name)
	}
}

func (fix *composeFixture) hasNetwork(t *testing.T, name string) bool {
	t.Helper()

	ctx, cancel := opCtx()
	defer cancel()

	found, err := fix.cli.NetworkList(ctx, network.ListOptions{
		Filters: filters.NewArgs(filters.Arg("name", fix.name+"_"+name)),
	})
	require.NoError(t, err, "list networks")

	for idx := range found {
		if found[idx].Name == fix.name+"_"+name {
			return true
		}
	}

	return false
}

func (fix *composeFixture) hasVolume(t *testing.T, name string) bool {
	t.Helper()

	ctx, cancel := opCtx()
	defer cancel()

	found, err := fix.cli.VolumeList(ctx, volume.ListOptions{
		Filters: filters.NewArgs(filters.Arg("name", fix.name+"_"+name)),
	})
	require.NoError(t, err, "list volumes")

	for _, candidate := range found.Volumes {
		if candidate.Name == fix.name+"_"+name {
			return true
		}
	}

	return false
}

// hash returns `config --hash web`'s answer, which the plugin prints as "web <hash>". Every case
// hashes the "web" service, so the name is fixed here rather than passed in. extra carries any
// invocation-wide flags the case needs, such as an enabled profile.
func (fix *composeFixture) hash(t *testing.T, extra ...string) string {
	t.Helper()

	const service = "web"

	res := fix.mustRun(t, append(append([]string{}, extra...), "config", "--hash", service)...)

	lines := nonEmptyLines(res.stdout)
	require.Lenf(t, lines, 1, "config --hash %s printed %v", service, lines)

	fields := strings.Fields(lines[0])
	require.Lenf(t, fields, 2, "config --hash %s printed %q", service, lines[0])
	require.Equal(t, service, fields[0], "config --hash named a different service")

	return fields[1]
}

// refreshArgv is the exact argv the milestone pins for a Compose digest refresh. Every assertion in
// TestComposeCLI_ArgvNeutralizesExcludedHashFields is made against this and nothing else: the
// point is not that Compose can be made to behave, but that *these* flags make it behave.
// The service is always "web" and the replica count it freezes is always 1, so both are fixed here
// rather than passed in.
func refreshArgv() []string {
	const (
		service     = "web"
		frozenCount = 1
	)

	return []string{
		"up", "--detach", "--pull", "always", "--no-deps", "--no-build",
		"--scale", fmt.Sprintf("%s=%d", service, frozenCount),
		service,
	}
}

// requireImageAbsent fails the test unless the image is genuinely gone.
//
// ImageRemove reports an error when something still holds the image, and removeImageIfPresent only
// logs — so without this check the before-and-after comparison could be made twice with the image
// present, and would pass while proving nothing.
func requireImageAbsent(t *testing.T, cli *rawdocker.Client, ref string) {
	t.Helper()

	ctx, cancel := opCtx()
	defer cancel()

	_, err := cli.ImageInspect(ctx, ref)
	require.Truef(t, errdefs.IsNotFound(err),
		"image %q is still present (inspect returned %v), so this case would compare two "+
			"post-pull answers and prove nothing", ref, err)
}

// removeImageIfPresent drops an image so a later invocation has to resolve it from scratch.
func removeImageIfPresent(t *testing.T, cli *rawdocker.Client, ref string) {
	t.Helper()

	_, err := cli.ImageRemove(t.Context(), ref, image.RemoveOptions{Force: true})
	if err != nil && !errdefs.IsNotFound(err) {
		t.Logf("remove image %q: %v", ref, err)
	}
}

// containerOutput reads a finished container's streams, demultiplexed.
func containerOutput(
	cli *rawdocker.Client,
	containerID string,
) (stdout, stderr string, err error) {
	ctx, cancel := opCtx()
	defer cancel()

	logs, err := cli.ContainerLogs(ctx, containerID, container.LogsOptions{
		ShowStdout: true,
		ShowStderr: true,
	})
	if err != nil {
		return "", "", fmt.Errorf("read the plugin container's output: %w", err)
	}

	defer func() { _ = logs.Close() }()

	var outBuf, errBuf bytes.Buffer

	_, err = stdcopy.StdCopy(&outBuf, &errBuf, logs)
	if err != nil {
		return "", "", fmt.Errorf("demultiplex the plugin container's output: %w", err)
	}

	return outBuf.String(), errBuf.String(), nil
}

func nonEmptyLines(out string) []string {
	var lines []string

	for line := range strings.SplitSeq(out, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}

	return lines
}
