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

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/volume"
	dockerclient "github.com/docker/docker/client"
	"github.com/docker/docker/pkg/stdcopy"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/composescan"
	"github.com/leinardi/runhold/internal/testenv"
)

// This file is the measurement Phase 6 is built on: what the *pinned* Compose plugin actually does,
// established against a real daemon rather than assumed from the spec. What it found:
//
//   - `config --hash <service>` is stable across invocations and independent of whether the image
//     has been pulled, and equals the `com.docker.compose.config-hash` label Compose stamps on the
//     container it creates. That is what makes hash parity usable as the refresh's drift signal.
//   - `config --services` / `--networks` / `--volumes` emit bare names and render no environment
//     value, from `environment:`, an `env_file:`, or `.env`. `--networks` also lists the implicit
//     `default` network, which no file declares.
//   - Every field ServiceHash excludes — Build, PullPolicy, Scale, Deploy.Replicas, DependsOn,
//     Profiles — leaves the hash equal on this build, so the pinned argv is the only thing standing
//     between a digest refresh and a different mutation. Each is neutralised by it. Which flag does
//     the neutralising was measured by removing them one at a time: `--scale` is what holds the
//     replica count, `--no-deps` is what leaves a dependency unstarted, `--pull always` is what
//     overrides `pull_policy: never`. `--no-build` turned out not to be the operative flag for a
//     service that declares both `image:` and `build:` — `--pull always` already sends Compose to
//     the registry — so it stands as the explicit guarantee rather than the acting one.
//   - A service behind a profile is *absent* from the project rather than merely not started, so an
//     agent's configured profiles must reach the argv or the refresh cannot find its own service.
//   - `up --no-deps <service>` **creates the project network and volume that service uses** when
//     they are missing, and leaves declared-but-unused ones alone. Phase 6's existence gate has to
//     account for that: a refresh cannot be described as "only the image reference changes" while
//     it can also bring a network or a volume into being.
//
// Each of those is asserted below, so a plugin bump that changes any of them fails here rather than
// silently changing what a refresh does.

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

// opCtx bounds one Docker API call.
//
// Derived from context.Background rather than from t.Context(): teardown runs after the test's own
// context is canceled, and a fixture that could not clean up would leave a project's containers,
// networks and volumes behind for every later case to trip over.
func opCtx(bound time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), bound)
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
	cli *dockerclient.Client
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

	cli, err := dockerclient.NewClientWithOpts(
		dockerclient.WithHost(cluster.Manager.DockerHost),
		dockerclient.WithAPIVersionNegotiation(),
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

	createCtx, cancelCreate := opCtx(composeWait)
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
		removeCtx, cancelRemove := opCtx(composeWait)
		defer cancelRemove()

		_ = fix.cli.ContainerRemove(removeCtx, created.ID, container.RemoveOptions{Force: true})
	})

	err := fix.copyProject(t, created.ID)
	if err != nil {
		return composeResult{}, err
	}

	startCtx, cancelStart := opCtx(composeWait)
	defer cancelStart()

	err = fix.cli.ContainerStart(startCtx, created.ID, container.StartOptions{})
	if err != nil {
		return composeResult{}, fmt.Errorf("start the compose plugin container: %w", err)
	}

	ctx, cancel := opCtx(composeWait)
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

// composeConfigDir is where a fixture's Docker config lands inside the plugin container. It is a
// directory, not a file, because DOCKER_CONFIG names the directory the CLI reads config.json from —
// the same shape the agent hands a refresh.
const composeConfigDir = "/docker-config"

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

	ctx, cancel := opCtx(composeWait)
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

	ctx, cancel := opCtx(composeWait)
	defer cancel()

	found, err := fix.cli.ContainerList(ctx, container.ListOptions{
		All: true,
		Filters: filters.NewArgs(
			filters.Arg("label", "com.docker.compose.project="+fix.name)),
	})
	require.NoError(t, err, "list the project's containers")

	return found
}

// serviceContainers is containers narrowed to one service.
func (fix *composeFixture) serviceContainers(t *testing.T, service string) []container.Summary {
	t.Helper()

	var matched []container.Summary

	for _, found := range fix.containers(t) {
		if found.Labels["com.docker.compose.service"] == service {
			matched = append(matched, found)
		}
	}

	return matched
}

// refreshArgv is the exact argv the milestone pins for a Compose digest refresh. Every assertion in
// TestE2E_V0_6_ComposeArgvNeutralizesExcludedHashFields is made against this and nothing else: the
// point is not that Compose can be made to behave, but that *these* flags make it behave.
func refreshArgv(service string, frozenCount int) []string {
	return []string{
		"up", "--detach", "--pull", "always", "--no-deps", "--no-build",
		"--scale", fmt.Sprintf("%s=%d", service, frozenCount),
		service,
	}
}

// baseProject is the smallest project these cases build on: one service that stays running.
const baseProject = `services:
  web:
    image: ` + composeAppImage + `
    command: ["sleep", "600"]
`

// TestE2E_V0_6_ComposeConfigHashIsStableAndDigestIndependent proves the signal Phase 6's parity
// gate is built on.
//
// The refresh decides "did the declaration change" by comparing `config --hash` against the label
// Compose itself stamped on the running container. If that hash moved for a reason other than an
// edit — a resolved digest, a re-pull, a different day — the gate would report drift that is not
// there and refuse a refresh nobody could explain.
func TestE2E_V0_6_ComposeConfigHashIsStableAndDigestIndependent(t *testing.T) {
	requireCluster(t)

	fix := newComposeFixture(t, map[string]string{"compose.yaml": baseProject})

	// Computed before the image exists locally. If the hash folded in a resolved digest, this
	// would either fail outright or differ from the post-pull answer below.
	removeImageIfPresent(t, fix.cli, composeAppImage)
	requireImageAbsent(t, fix.cli, composeAppImage)

	beforePull := fix.hash(t, "web")

	pullTestImage(t, fix.cli, composeAppImage)

	afterPull := fix.hash(t, "web")
	assert.Equal(t, beforePull, afterPull,
		"config --hash moved when the image was pulled, so it is not digest-independent")

	// Twice in a row, unchanged: a hash that varied run to run could never be compared with one
	// recorded earlier.
	assert.Equal(t, afterPull, fix.hash(t, "web"),
		"config --hash is not stable across two invocations of the same declaration")

	// The parity claim itself: the hash the CLI reports is the hash Compose stamps on what it
	// creates, so the two are comparable at all.
	fix.mustRun(t, refreshArgv("web", 1)...)

	running := fix.serviceContainers(t, "web")
	require.Len(t, running, 1, "the fixture project must start exactly one container")

	assert.Equal(t, afterPull, running[0].Labels["com.docker.compose.config-hash"],
		"config --hash does not match the config-hash label Compose stamped on the container")

	// An edit that is not the image reference must move it, or the gate would pass a changed
	// declaration as unchanged.
	fix.write("compose.yaml", baseProject+"    environment:\n      TZ: UTC\n")
	assert.NotEqual(t, afterPull, fix.hash(t, "web"),
		"config --hash did not move when the declaration changed")
}

// TestE2E_V0_6_ComposeNameListsRenderNoEnvironment covers the allowlist the design rests on.
//
// `config --format json` renders resolved environment values, and nothing in Runhold may log,
// store, transport or persist those. The name-list subcommands are used instead — so what they
// actually emit is worth proving rather than assuming, especially since the same project carries
// the secret in three different shapes.
func TestE2E_V0_6_ComposeNameListsRenderNoEnvironment(t *testing.T) {
	requireCluster(t)

	const secret = "s3cr3t-must-not-appear"

	project := `services:
  web:
    image: ` + composeAppImage + `
    command: ["sleep", "600"]
    environment:
      INLINE_TOKEN: ` + secret + `
      INTERPOLATED_TOKEN: ${INTERPOLATED_TOKEN}
    env_file: web.env
    networks: [front]
    volumes:
      - data:/data
  sidecar:
    image: ` + composeAppImage + `
    command: ["sleep", "600"]
networks:
  front: {}
volumes:
  data: {}
`

	fix := newComposeFixture(t, map[string]string{
		"compose.yaml": project,
		"web.env":      "FILE_TOKEN=" + secret + "\n",
		".env":         "INTERPOLATED_TOKEN=" + secret + "\n",
	})

	cases := []struct {
		name string
		args []string
		want []string
	}{
		{
			name: "services",
			args: []string{"config", "--services"},
			want: []string{"sidecar", "web"},
		},
		{
			// Measured, not assumed: the list carries the implicit `default` network too, because a
			// service that declares none — sidecar, here — gets it. A consumer of these names that
			// expected only what the file spells out would find one it never declared.
			name: "networks",
			args: []string{"config", "--networks"},
			want: []string{"default", "front"},
		},
		{name: "volumes", args: []string{"config", "--volumes"}, want: []string{"data"}},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			res := fix.mustRun(t, testCase.args...)

			assert.ElementsMatch(t, testCase.want, nonEmptyLines(res.stdout),
				"%v emitted something other than the declared names", testCase.args)

			// The whole invocation, not just stdout: a warning on stderr would travel into a log
			// line just as readily.
			assert.NotContains(t, res.combined(), secret,
				"%v rendered an environment value", testCase.args)
		})
	}
}

// TestE2E_V0_6_ComposeArgvNeutralizesExcludedHashFields is the case the parity gate cannot do
// without.
//
// Compose's ServiceHash deliberately zeroes Build, PullPolicy, Scale, Deploy.Replicas, DependsOn
// and Profiles before hashing. Each of these edits therefore changes what `up` would do — a scale
// change, a build, a dependency start — while leaving the hash equal, so hash parity alone would
// wave every one of them through. The pinned argv is what does not.
//
// All six leave the hash equal on this build, which each case asserts before it asserts anything
// else: that equality is the premise that makes the argv load-bearing at all. A plugin bump that
// starts hashing one of these fields fails here — which is the safer direction, since the parity
// gate would then catch that edit on its own, but it means the case has stopped measuring what it
// was written to measure and needs rewriting rather than deleting.
func TestE2E_V0_6_ComposeArgvNeutralizesExcludedHashFields(t *testing.T) {
	requireCluster(t)

	// The replicas case needs a baseline that already carries a deploy block. Adding one where
	// there was none changes more than the replica count -- Compose hashes the rest of Deploy --
	// and would measure the wrong thing: the plan's scenario is an edit taking replicas 1 to 2.
	const deployBase = baseProject + `    deploy:
      replicas: 1
`

	cases := []struct {
		name string
		// base is the project before the edit; empty means baseProject.
		base string
		// edited is the project after the excluded field changes.
		edited string
		// profile, when set, is passed to every invocation — a service behind a profile is not part
		// of the project at all without it.
		profile string
		// before runs after the first `up` and before the edited project is applied, for a case
		// that needs the world put in a particular state to be observable.
		before func(t *testing.T, fix *composeFixture)
		// assert checks what the pinned argv actually did.
		assert func(t *testing.T, fix *composeFixture)
	}{
		{
			// The one the plan calls out by name: replicas 1 -> 2 hashes equal, and an unguarded
			// `up` would create a second container.
			name: "deploy.replicas",
			base: deployBase,
			edited: baseProject + `    deploy:
      replicas: 2
`,
			assert: func(t *testing.T, fix *composeFixture) {
				assert.Len(t, fix.serviceContainers(t, "web"), 1,
					"the replica count changed under a refresh that only pins the image")
			},
		},
		{
			name: "scale",
			edited: baseProject + `    scale: 3
`,
			assert: func(t *testing.T, fix *composeFixture) {
				assert.Len(t, fix.serviceContainers(t, "web"), 1,
					"the service scaled under a refresh that only pins the image")
			},
		},
		{
			// The build context does not exist, so a build attempt fails outright rather than
			// quietly succeeding, and the image is removed first so Compose has to obtain one.
			//
			// Measured while writing this: under the pinned argv it is `--pull always` that decides
			// the outcome — the service is refreshed from the registry and never built, with or
			// without `--no-build`. So this case asserts the property the plan asks for (a `build:`
			// section cannot turn a digest refresh into a build) rather than pretending to isolate
			// the flag; `--no-build` remains in the argv as the explicit guarantee for the day the
			// pull flag stops taking precedence.
			name: "build",
			edited: baseProject + `    build:
      context: ./nowhere
`,
			before: func(t *testing.T, fix *composeFixture) {
				fix.mustRun(t, "down", "--timeout", "1")
				removeImageIfPresent(t, fix.cli, composeAppImage)
				requireImageAbsent(t, fix.cli, composeAppImage)
			},
			assert: func(t *testing.T, fix *composeFixture) {
				assert.Len(
					t,
					fix.serviceContainers(t, "web"),
					1,
					"the service did not come up, so a `build:` section changed what the refresh did",
				)
			},
		},
		{
			name: "depends_on",
			edited: baseProject + `    depends_on: [helper]
  helper:
    image: ` + composeAppImage + `
    command: ["sleep", "600"]
`,
			assert: func(t *testing.T, fix *composeFixture) {
				assert.Empty(t, fix.serviceContainers(t, "helper"),
					"a dependency was started under --no-deps")
			},
		},
		{
			// pull_policy is excluded from the hash, and the argv pins --pull always: a file that
			// said never must not be able to turn a digest refresh into a no-op.
			//
			// The image has to be gone for that to be observable at all. With it present locally
			// the service comes up either way, and the assertion would read the same in the world
			// where the flag wins and the world where the file does.
			name: "pull_policy",
			edited: baseProject + `    pull_policy: never
`,
			before: func(t *testing.T, fix *composeFixture) {
				fix.mustRun(t, "down", "--timeout", "1")
				removeImageIfPresent(t, fix.cli, composeAppImage)
				requireImageAbsent(t, fix.cli, composeAppImage)
			},
			assert: func(t *testing.T, fix *composeFixture) {
				assert.Len(t, fix.serviceContainers(t, "web"), 1,
					"the service did not come up, so --pull always did not override pull_policy")
			},
		},
		{
			// Profiles are different in kind from the rest: a service behind a profile is not
			// disabled, it is *absent* — `config --hash` answers "no such service: disabled" — so
			// the configured profiles have to reach the argv for the service to exist at all. This
			// case runs with the profile enabled on both sides, which is what an agent configured
			// for that project does.
			name: "profiles",
			edited: baseProject + `    profiles: [manual]
`,
			profile: "manual",
			assert: func(t *testing.T, fix *composeFixture) {
				assert.Len(t, fix.serviceContainers(t, "web"), 1,
					"naming the service did not start exactly the one service")
			},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			base := testCase.base
			if base == "" {
				base = baseProject
			}

			fix := newComposeFixture(t, map[string]string{"compose.yaml": base})

			var prefix []string
			if testCase.profile != "" {
				prefix = []string{"--profile", testCase.profile}
			}

			before := fix.hash(t, "web", prefix...)
			fix.mustRun(t, append(prefix, refreshArgv("web", 1)...)...)

			if testCase.before != nil {
				testCase.before(t, fix)
			}

			fix.write("compose.yaml", testCase.edited)

			assert.Equal(t, before, fix.hash(t, "web", prefix...),
				"this build now hashes the edit; the parity gate catches it on its own, and this "+
					"case is no longer measuring what makes the argv load-bearing")

			res := fix.run(t, append(prefix, refreshArgv("web", 1)...)...)
			require.Zerof(t, res.exitCode, "the pinned argv failed: %s", res.combined())

			testCase.assert(t, fix)
		})
	}
}

// TestE2E_V0_6_ComposeProfiledServiceIsAbsentWithoutItsProfile records why the agent's configured
// profiles have to reach the argv.
//
// A service behind a profile is not merely not-started: the project does not contain it, and every
// subcommand says so. A refresh that omitted the configured profiles would not refresh less — it
// would fail to find the service it was dispatched for.
func TestE2E_V0_6_ComposeProfiledServiceIsAbsentWithoutItsProfile(t *testing.T) {
	requireCluster(t)

	fix := newComposeFixture(t, map[string]string{
		"compose.yaml": baseProject + "    profiles: [manual]\n",
	})

	res := fix.run(t, "config", "--hash", "web")
	assert.NotZero(t, res.exitCode, "config --hash found a service behind a profile nobody enabled")
	assert.Contains(t, res.combined(), "web",
		"the failure does not name the service it could not find")

	assert.Empty(t, nonEmptyLines(fix.mustRun(t, "config", "--services").stdout),
		"config --services listed a service behind a profile nobody enabled")

	// With the profile the agent is configured for, the same project has the service back.
	assert.Equal(t, []string{"web"},
		nonEmptyLines(fix.mustRun(t, "--profile", "manual", "config", "--services").stdout),
		"enabling the configured profile did not bring the service back")
}

// TestE2E_V0_6_ComposeWildcardProfileEnumeratesEveryService measures the wildcard the declaration
// publisher depends on (internal/agent/composereport.allProfiles).
//
// The declared set must never be smaller than the project that actually runs. An operator can start
// a profile the agent's configuration does not list, and the two readers of a declaration set both
// treat absence as a fact: the resource projection would call that service's network and volume
// unused, and orphan classification would report its live containers as leftovers safe to delete.
// So the publisher enumerates with every profile enabled, and this asserts the pinned plugin
// actually understands that — a bump that changes it fails here rather than silently narrowing the
// declared set.
func TestE2E_V0_6_ComposeWildcardProfileEnumeratesEveryService(t *testing.T) {
	requireCluster(t)

	fix := newComposeFixture(t, map[string]string{
		"compose.yaml": baseProject + `  gated:
    image: ` + composeAppImage + `
    command: ["sleep", "600"]
    profiles: [manual]
`,
	})

	assert.Equal(t, []string{"web"},
		nonEmptyLines(fix.mustRun(t, "config", "--services").stdout),
		"config --services listed a profiled service nobody enabled")

	assert.ElementsMatch(t, []string{"gated", "web"},
		nonEmptyLines(fix.mustRun(t, "--profile", "*", "config", "--services").stdout),
		`--profile "*" did not enumerate every service the project defines`)
}

// TestE2E_V0_6_ComposeUpCreatesMissingProjectResources measures what `up <service>` does about
// project-level networks and volumes that are not there.
//
// --no-deps bounds dependent *services*; it says nothing about project-level resources, and Compose
// creating one is a runtime mutation entirely outside a digest refresh's remit. The answer decides
// how strict Phase 6's existence gate has to be, so it is measured here rather than assumed — and
// asserted, so a future plugin bump that changes it fails this suite instead of silently widening
// what a refresh does.
func TestE2E_V0_6_ComposeUpCreatesMissingProjectResources(t *testing.T) {
	requireCluster(t)

	// One network and one volume the target service uses, and one of each it does not: "declared
	// but unused" is the case where creation would be hardest to justify.
	project := `services:
  web:
    image: ` + composeAppImage + `
    command: ["sleep", "600"]
    networks: [used]
    volumes:
      - used-data:/data
networks:
  used: {}
  unused: {}
volumes:
  used-data: {}
  unused-data: {}
`

	cases := []struct {
		name string
		// present says which of the four resources exist before `up` runs.
		present []string
	}{
		{name: "nothing present", present: nil},
		{name: "only what the service uses is present", present: []string{"used", "used-data"}},
		{name: "only what it does not use is present", present: []string{"unused", "unused-data"}},
		{
			name:    "everything present",
			present: []string{"used", "unused", "used-data", "unused-data"},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			fix := newComposeFixture(t, map[string]string{"compose.yaml": project})

			for _, name := range testCase.present {
				fix.precreate(t, name)
			}

			res := fix.run(t, refreshArgv("web", 1)...)
			require.Zerof(t, res.exitCode, "the pinned argv failed: %s", res.combined())

			// Measured behaviour of the pinned plugin: `up` reconciles the project's own resources,
			// so anything the *targeted service* needs is created if missing. Phase 6's existence
			// gate has to account for that: a refresh cannot be described as "only the image
			// reference changes" if it can also bring a network or a volume into being.
			assert.True(t, fix.hasNetwork(t, "used"),
				"the network the service uses was not present after up")
			assert.True(t, fix.hasVolume(t, "used-data"),
				"the volume the service uses was not present after up")

			// The other half of the measurement: whether a declared resource nothing in the
			// targeted service references is created too.
			assert.Equal(t, sliceContains(testCase.present, "unused"), fix.hasNetwork(t, "unused"),
				"a declared network the targeted service does not use changed presence")
			assert.Equal(t, sliceContains(testCase.present, "unused-data"),
				fix.hasVolume(t, "unused-data"),
				"a declared volume the targeted service does not use changed presence")
		})
	}
}

// TestE2E_V0_6_ComposeVolumeIdentityMovesWhenReplaced measures the assumption the refresh
// postcondition's volume identity rests on.
//
// A volume has no ID, so a removed-and-recreated one is identical in name, driver and mount point
// while everything that was in it is gone. The daemon's creation time is the only field that moves,
// and the whole "was this project's volume replaced while `up` ran" check is worthless if the
// daemon does not report one — so this asserts against the real daemon that it does, and that it
// changes when the volume is replaced.
func TestE2E_V0_6_ComposeVolumeIdentityMovesWhenReplaced(t *testing.T) {
	requireCluster(t)

	fix := newComposeFixture(t, map[string]string{"compose.yaml": `services:
  web:
    image: ` + composeAppImage + `
    command: ["sleep", "600"]
    volumes:
      - used-data:/data
volumes:
  used-data: {}
`})

	fix.precreate(t, "used-data")

	original := fix.volumeCreatedAt(t, "used-data")
	require.NotEmptyf(t, original,
		"the daemon reported no creation time for a local-driver volume, so nothing would "+
			"distinguish it from a replacement wearing its name")

	// The creation time has a one-second resolution, so a replacement inside the same second would
	// be indistinguishable from the original for reasons that have nothing to do with the daemon.
	time.Sleep(replacementGap)

	ctx, cancel := opCtx(composeWait)
	defer cancel()

	require.NoError(t, fix.cli.VolumeRemove(ctx, fix.name+"_used-data", true), "remove the volume")

	fix.precreate(t, "used-data")

	replacement := fix.volumeCreatedAt(t, "used-data")
	require.NotEmpty(t, replacement, "the replacement reported no creation time")

	assert.NotEqual(t, original, replacement,
		"a replaced volume reported the same creation time, so the replacement would be invisible")
}

// replacementGap is longer than the one-second resolution of the daemon's creation time.
const replacementGap = 1100 * time.Millisecond

// volumeCreatedAt reports the daemon's creation time for one of the project's volumes.
func (fix *composeFixture) volumeCreatedAt(t *testing.T, name string) string {
	t.Helper()

	ctx, cancel := opCtx(composeWait)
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

// precreate creates one of the project's declared resources ahead of `up`, labelled the way Compose
// labels its own, so the plugin adopts it instead of treating it as a stranger.
func (fix *composeFixture) precreate(t *testing.T, name string) {
	t.Helper()

	ctx, cancel := opCtx(composeWait)
	defer cancel()

	labels := map[string]string{
		"com.docker.compose.project": fix.name,
		testenv.LabelEnvID:           cluster.Spec.EnvID,
	}

	switch name {
	case "used", "unused":
		_, err := fix.cli.NetworkCreate(ctx, fix.name+"_"+name, network.CreateOptions{
			Labels: map[string]string{
				"com.docker.compose.project": fix.name,
				"com.docker.compose.network": name,
				testenv.LabelEnvID:           cluster.Spec.EnvID,
			},
		})
		require.NoError(t, err, "pre-create network %q", name)
	default:
		labels["com.docker.compose.volume"] = name

		_, err := fix.cli.VolumeCreate(ctx, volume.CreateOptions{
			Name:   fix.name + "_" + name,
			Labels: labels,
		})
		require.NoError(t, err, "pre-create volume %q", name)
	}
}

func (fix *composeFixture) hasNetwork(t *testing.T, name string) bool {
	t.Helper()

	ctx, cancel := opCtx(composeWait)
	defer cancel()

	found, err := fix.cli.NetworkList(ctx, network.ListOptions{
		Filters: filters.NewArgs(filters.Arg("name", fix.name+"_"+name)),
	})
	require.NoError(t, err, "list networks")

	for _, candidate := range found {
		if candidate.Name == fix.name+"_"+name {
			return true
		}
	}

	return false
}

func (fix *composeFixture) hasVolume(t *testing.T, name string) bool {
	t.Helper()

	ctx, cancel := opCtx(composeWait)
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

// hash returns `config --hash <service>`'s answer, which the plugin prints as "<service> <hash>".
// extra carries any invocation-wide flags the case needs, such as an enabled profile.
func (fix *composeFixture) hash(t *testing.T, service string, extra ...string) string {
	t.Helper()

	res := fix.mustRun(t, append(append([]string{}, extra...), "config", "--hash", service)...)

	lines := nonEmptyLines(res.stdout)
	require.Lenf(t, lines, 1, "config --hash %s printed %v", service, lines)

	fields := strings.Fields(lines[0])
	require.Lenf(t, fields, 2, "config --hash %s printed %q", service, lines[0])
	require.Equal(t, service, fields[0], "config --hash named a different service")

	return fields[1]
}

// requireImageAbsent fails the test unless the image is genuinely gone.
//
// ImageRemove reports an error when something still holds the image, and removeImageIfPresent only
// logs — so without this check the before-and-after comparison could be made twice with the image
// present, and would pass while proving nothing.
func requireImageAbsent(t *testing.T, cli *dockerclient.Client, ref string) {
	t.Helper()

	ctx, cancel := opCtx(composeWait)
	defer cancel()

	_, err := cli.ImageInspect(ctx, ref)
	require.Truef(t, dockerclient.IsErrNotFound(err),
		"image %q is still present (inspect returned %v), so this case would compare two "+
			"post-pull answers and prove nothing", ref, err)
}

// removeImageIfPresent drops an image so a later invocation has to resolve it from scratch.
func removeImageIfPresent(t *testing.T, cli *dockerclient.Client, ref string) {
	t.Helper()

	_, err := cli.ImageRemove(t.Context(), ref, image.RemoveOptions{Force: true})
	if err != nil && !dockerclient.IsErrNotFound(err) {
		t.Logf("remove image %q: %v", ref, err)
	}
}

// containerOutput reads a finished container's streams, demultiplexed.
func containerOutput(cli *dockerclient.Client, containerID string) (string, string, error) {
	ctx, cancel := opCtx(composeWait)
	defer cancel()

	logs, err := cli.ContainerLogs(ctx, containerID, container.LogsOptions{
		ShowStdout: true,
		ShowStderr: true,
	})
	if err != nil {
		return "", "", fmt.Errorf("read the plugin container's output: %w", err)
	}

	defer func() { _ = logs.Close() }()

	var stdout, stderr bytes.Buffer

	_, err = stdcopy.StdCopy(&stdout, &stderr, logs)
	if err != nil {
		return "", "", fmt.Errorf("demultiplex the plugin container's output: %w", err)
	}

	return stdout.String(), stderr.String(), nil
}

func nonEmptyLines(out string) []string {
	var lines []string

	for _, line := range strings.Split(out, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			lines = append(lines, trimmed)
		}
	}

	return lines
}

func sliceContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}

	return false
}
