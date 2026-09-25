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
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	rawdocker "github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/composeauth"
	"github.com/leinardi/runhold/internal/composeprobe"
	"github.com/leinardi/runhold/internal/testenv"
)

// This file establishes, against a real daemon and a real authenticated registry, the two facts the
// agent-side credential policy asserts but cannot prove on its own:
//
//   - `up --pull always` on a private image fails without a credential and succeeds with an inline
//     `auths` entry supplied through DOCKER_CONFIG. That is the entire mechanism Runhold ships:
//     the operator's config directory is handed to the invocation as it stands, and nothing is
//     copied. If Compose ignored it, the agent would advertise credentials it cannot use.
//   - The pinned Docker CLI and the pinned Compose plugin both negotiate with the daemon the
//     cluster actually runs, and the plugin's `version --short` is a version the agent's own probe
//     accepts. A tool that could not talk to the daemon, or whose version banner the probe rejects,
//     would leave a correctly deployed agent reporting Compose unavailable.

// pinnedDockerCLIImage reads the Docker CLI reference the agent-compose image pins.
//
// Read from the Dockerfile rather than written out here, for the same reason the plugin's build is
// read from the classification manifest: a second copy of a digest is a second place to forget.
func pinnedDockerCLIImage(t *testing.T) string {
	t.Helper()

	data, err := os.ReadFile("../../deployments/docker/agent-compose.Dockerfile")
	require.NoError(t, err, "read the agent-compose Dockerfile")

	pattern := regexp.MustCompile(`(?m)^FROM\s+(?:--platform=\S+\s+)?(\S*docker:\S+)`)

	match := pattern.FindStringSubmatch(string(data))
	require.NotNilf(t, match, "no Docker CLI FROM line found; this test no longer measures the pin")

	return match[1]
}

// runTool runs one short-lived tool container against the cluster's own daemon and returns what it
// said.
func runTool(
	t *testing.T,
	cli *rawdocker.Client,
	ref string,
	entrypoint []string,
	cmd []string,
) (stdout, stderr string, exitCode int64) {
	t.Helper()

	ctx, cancel := opCtx()
	defer cancel()

	created, err := cli.ContainerCreate(ctx, rawdocker.ContainerCreateOptions{
		Config: &container.Config{
			Image:      ref,
			Entrypoint: entrypoint,
			Cmd:        cmd,
			Env:        []string{"DOCKER_HOST=unix:///var/run/docker.sock"},
			Labels:     map[string]string{testenv.LabelEnvID: cluster.Spec.EnvID},
		},
		HostConfig: &container.HostConfig{
			Binds: []string{"/var/run/docker.sock:/var/run/docker.sock"},
		},
	})
	require.NoError(t, err, "create the tool container")

	t.Cleanup(func() {
		removeCtx, cancelRemove := opCtx()
		defer cancelRemove()

		_, _ = cli.ContainerRemove(
			removeCtx,
			created.ID,
			rawdocker.ContainerRemoveOptions{Force: true},
		)
	})

	_, err = cli.ContainerStart(ctx, created.ID, rawdocker.ContainerStartOptions{})
	require.NoError(t, err, "start the tool container")

	waited := cli.ContainerWait(ctx, created.ID, rawdocker.ContainerWaitOptions{
		Condition: container.WaitConditionNotRunning,
	})

	select {
	case waitErr := <-waited.Error:
		require.NoError(t, waitErr, "wait for the tool container")
	case status := <-waited.Result:
		exitCode = status.StatusCode
	}

	stdout, stderr, err = containerOutput(cli, created.ID)
	require.NoError(t, err, "read the tool container's output")

	return stdout, stderr, exitCode
}

// copyInto writes files into a created container before it starts.
func copyInto(t *testing.T, cli *rawdocker.Client, containerID string, files map[string]string) {
	t.Helper()

	var buf bytes.Buffer

	writer := tar.NewWriter(&buf)

	for name, content := range files {
		err := writer.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(content))})
		require.NoErrorf(t, err, "write the tar header for %q", name)

		_, err = writer.Write([]byte(content))
		require.NoErrorf(t, err, "write %q into the archive", name)
	}

	require.NoError(t, writer.Close(), "close the archive")

	ctx, cancel := opCtx()
	defer cancel()

	_, err := cli.CopyToContainer(ctx, containerID, rawdocker.CopyToContainerOptions{
		DestinationPath: "/",
		Content:         &buf,
	})
	require.NoError(t, err, "copy files into the container")
}

// localPluginStub is a file that exists only so the probe's own resolution step succeeds. The
// runner it is paired with ignores the resolved path and invokes the pinned plugin in a container:
// what is under test here is the probe's parsing against the real plugin's output, on a host that
// is not required to have Compose installed at all.
func localPluginStub(t *testing.T) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "docker-compose")

	//nolint:gosec // G306: the stub is a script the probe has to be able to execute, so 0o600
	// would defeat the point; it lives in the test's own temp directory.
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"), 0o700), "write the probe stub")

	return path
}

func TestComposeCLI_PullNeedsInlineCredential(t *testing.T) {
	cli := clusterClient(t)

	reference := privateImage(t, cli)

	project := fmt.Sprintf(`services:
  web:
    image: %s
    command: ["sleep", "600"]
`, reference)

	t.Run("with no credential the pull is refused", func(t *testing.T) {
		fix := newComposeFixture(t, map[string]string{"compose.yaml": project})

		res := fix.run(t, refreshArgv()...)

		// The wording belongs to the daemon and the registry, not to Runhold, so the assertion is
		// on the outcome plus the phrasings either of them uses for a credential it did not get.
		// Measured on this build: the daemon reports "no basic auth credentials" for a registry
		// whose 401 carries a Basic challenge.
		require.NotZerof(t, res.exitCode,
			"a private image pulled without a credential succeeded: %s", res.combined())

		assert.Regexpf(
			t,
			`(?i)no basic auth credentials|unauthorized|authentication required|401`,
			res.combined(),
			"the failure is not an authentication failure: %s",
			res.combined(),
		)

		assert.Emptyf(t, fix.serviceContainers(t, "web"),
			"a container exists for a service whose image could not be pulled")
	})

	t.Run("with the inline credential the pull succeeds", func(t *testing.T) {
		fix := newComposeFixture(t, map[string]string{"compose.yaml": project})

		// Exactly the shape the agent validates and hands over: a directory holding a config.json
		// whose only key is `auths`, with inline material and no helper.
		fix.dockerConfig = inlineAuthConfig(t)

		res := fix.run(t, refreshArgv()...)
		require.Zerof(t, res.exitCode, "the credentialed pull failed: %s", res.combined())

		require.Lenf(t, fix.serviceContainers(t, "web"), 1,
			"want exactly one container for the service: %s", res.combined())
	})

	t.Run("the agent's policy agrees with what the daemon just did", func(t *testing.T) {
		// The same config file, read by the code that decides whether a refresh may be dispatched.
		// Without this, the policy and the measurement could drift apart: the agent would allow a
		// pull the registry refuses, or refuse one it would have served.
		dir := t.TempDir()

		err := os.WriteFile(filepath.Join(dir, composeauth.ConfigFileName),
			[]byte(inlineAuthConfig(t)), 0o600)
		require.NoError(t, err, "write the Docker config the policy reads")

		config, err := composeauth.Load(dir)
		require.NoError(t, err, "an auths-only config must be accepted")

		assert.NoError(t, config.Permit(registryHost, false),
			"the policy refuses a registry the daemon just pulled from with this file")

		require.ErrorIs(t, config.Permit("registry.invalid:5000", false),
			composeauth.ErrNoCredential,
			"the policy permits a registry this file names no credential for")

		// A public image needs none: the controller's own check resolved it anonymously, and
		// requiring a credential anyway would deny refresh to most of what people run.
		assert.NoError(t, config.Permit(registryHost, true),
			"an anonymously resolved image was refused for want of a credential")
	})
}

func TestComposeCLI_PinnedToolsSpeakToClusterDaemon(t *testing.T) {
	cli := clusterClient(t)

	t.Run("the pinned Docker CLI negotiates with the daemon", func(t *testing.T) {
		cliImage := pinnedDockerCLIImage(t)
		pullTestImage(t, cli, cliImage)

		stdout, stderr, code := runTool(t, cli, cliImage, nil,
			[]string{"version", "--format", "{{.Server.Version}}"})

		require.Zerof(t, code, "the pinned Docker CLI could not talk to the daemon: %s%s",
			stdout, stderr)

		// A version, not a mismatch: an API version the daemon refuses is reported by the client
		// as an error rather than as a failure to connect, so the exit code alone proves little.
		assert.NotEmpty(t, strings.TrimSpace(stdout), "no server version was reported")
		assert.NotRegexpf(t, `(?i)client version .* too new|API version`,
			stdout+stderr, "the client and the daemon disagree on the API version")
	})

	t.Run("the pinned plugin reports a version the agent's probe accepts", func(t *testing.T) {
		fix := newComposeFixture(t, map[string]string{"compose.yaml": baseProject})

		// The probe's own parsing, run over the real plugin's real output. A banner the probe
		// rejects would make a correctly deployed agent report Compose unavailable, and nothing
		// else in this suite would notice.
		version, err := composeprobe.ProbeCLI(t.Context(),
			//nolint:contextcheck // the runner ignores the probe's context on purpose: it drives
			// the pinned plugin in a container, bounded by opCtx instead.
			func(_ context.Context, _ string, args ...string) ([]byte, error) {
				res := fix.run(t, args...)
				require.Zerof(t, res.exitCode, "compose %v failed: %s", args, res.combined())

				return []byte(res.stdout), nil
			}, localPluginStub(t))
		require.NoError(t, err, "the pinned plugin's version was not accepted by the probe")

		assert.NotEmpty(t, version)
	})
}
