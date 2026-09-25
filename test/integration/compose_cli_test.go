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
	"slices"
	"testing"
	"time"

	rawdocker "github.com/moby/moby/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/composelabels"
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
//     between a digest refresh and a different mutation. Each is neutralized by it. Which flag does
//     the neutralizing was measured by removing them one at a time: `--scale` is what holds the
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

// replacementGap is longer than the one-second resolution of the daemon's creation time.
const replacementGap = 1100 * time.Millisecond

// TestComposeCLI_ConfigHashIsStableAndDigestIndependent proves the signal Phase 6's parity
// gate is built on.
//
// The refresh decides "did the declaration change" by comparing `config --hash` against the label
// Compose itself stamped on the running container. If that hash moved for a reason other than an
// edit — a resolved digest, a re-pull, a different day — the gate would report drift that is not
// there and refuse a refresh nobody could explain.
func TestComposeCLI_ConfigHashIsStableAndDigestIndependent(t *testing.T) {
	requireCluster(t)

	fix := newComposeFixture(t, map[string]string{"compose.yaml": baseProject})

	// Computed before the image exists locally. If the hash folded in a resolved digest, this
	// would either fail outright or differ from the post-pull answer below.
	removeImageIfPresent(t, fix.cli, composeAppImage)
	requireImageAbsent(t, fix.cli, composeAppImage)

	beforePull := fix.hash(t)

	pullTestImage(t, fix.cli, composeAppImage)

	afterPull := fix.hash(t)
	assert.Equal(t, beforePull, afterPull,
		"config --hash moved when the image was pulled, so it is not digest-independent")

	// Twice in a row, unchanged: a hash that varied run to run could never be compared with one
	// recorded earlier.
	assert.Equal(t, afterPull, fix.hash(t),
		"config --hash is not stable across two invocations of the same declaration")

	// The parity claim itself: the hash the CLI reports is the hash Compose stamps on what it
	// creates, so the two are comparable at all.
	fix.mustRun(t, refreshArgv()...)

	running := fix.serviceContainers(t, "web")
	require.Len(t, running, 1, "the fixture project must start exactly one container")

	assert.Equal(t, afterPull, running[0].Labels[composelabels.ConfigHash],
		"config --hash does not match the config-hash label Compose stamped on the container")

	// An edit that is not the image reference must move it, or the gate would pass a changed
	// declaration as unchanged.
	fix.write("compose.yaml", baseProject+"    environment:\n      TZ: UTC\n")
	assert.NotEqual(t, afterPull, fix.hash(t),
		"config --hash did not move when the declaration changed")
}

// TestComposeCLI_NameListsRenderNoEnvironment covers the allowlist the design rests on.
//
// `config --format json` renders resolved environment values, and nothing in Runhold may log,
// store, transport or persist those. The name-list subcommands are used instead — so what they
// actually emit is worth proving rather than assuming, especially since the same project carries
// the secret in three different shapes.
//
// The subtests run in parallel; the top level deliberately does not, because a parallel top-level
// test is unsafe suite-wide — the prune tests delete stopped containers and dangling images
// cluster-wide, and newController uses t.Setenv.
//
//nolint:tparallel // the top level stays serial on purpose; see the paragraph above
func TestComposeCLI_NameListsRenderNoEnvironment(t *testing.T) {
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
			// These share one fixture but only run `config`, and each tryRun gets its own plugin
			// container, so nothing is contended.
			t.Parallel()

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

// TestComposeCLI_ArgvNeutralizesExcludedHashFields is the case the parity gate cannot do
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
//
// The subtests run in parallel apart from the two that delete the shared app image. That mix is
// also why this test carries no //nolint:tparallel, unlike the two fully parallel tests below:
// tparallel only reports a serial top level when every subtest is parallel, so a directive here
// would be unused and nolintlint (allow-unused: false) strips it again.
func TestComposeCLI_ArgvNeutralizesExcludedHashFields(t *testing.T) {
	requireCluster(t)

	// The replicas case needs a baseline that already carries a deploy block. Adding one where
	// there was none changes more than the replica count -- Compose hashes the rest of Deploy --
	// and would measure the wrong thing: the plan's scenario is an edit taking replicas 1 to 2.
	const deployBase = baseProject + `    deploy:
      replicas: 1
`

	cases := []struct {
		name string
		// serial keeps a case out of the parallel set. Set it on the cases whose `before` hook
		// deletes composeAppImage, which every other fixture shares.
		serial bool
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
				t.Helper()

				assert.Len(t, fix.serviceContainers(t, "web"), 1,
					"the replica count changed under a refresh that only pins the image")
			},
		},
		{
			name: "scale",
			edited: baseProject + `    scale: 3
`,
			assert: func(t *testing.T, fix *composeFixture) {
				t.Helper()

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
			name:   "build",
			serial: true,
			edited: baseProject + `    build:
      context: ./nowhere
`,
			before: func(t *testing.T, fix *composeFixture) {
				t.Helper()

				fix.mustRun(t, "down", "--timeout", "1")
				removeImageIfPresent(t, fix.cli, composeAppImage)
				requireImageAbsent(t, fix.cli, composeAppImage)
			},
			assert: func(t *testing.T, fix *composeFixture) {
				t.Helper()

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
				t.Helper()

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
			name:   "pull_policy",
			serial: true,
			edited: baseProject + `    pull_policy: never
`,
			before: func(t *testing.T, fix *composeFixture) {
				t.Helper()

				fix.mustRun(t, "down", "--timeout", "1")
				removeImageIfPresent(t, fix.cli, composeAppImage)
				requireImageAbsent(t, fix.cli, composeAppImage)
			},
			assert: func(t *testing.T, fix *composeFixture) {
				t.Helper()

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
				t.Helper()

				assert.Len(t, fix.serviceContainers(t, "web"), 1,
					"naming the service did not start exactly the one service")
			},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			// Go runs the serial cases inline and defers the parallel ones until this parent
			// returns, so the image-deleting cases are done before any parallel case starts.
			if !testCase.serial {
				t.Parallel()
			}

			base := testCase.base
			if base == "" {
				base = baseProject
			}

			fix := newComposeFixture(t, map[string]string{"compose.yaml": base})

			var prefix []string
			if testCase.profile != "" {
				prefix = []string{"--profile", testCase.profile}
			}

			before := fix.hash(t, prefix...)
			fix.mustRun(t, append(prefix, refreshArgv()...)...)

			if testCase.before != nil {
				testCase.before(t, fix)
			}

			fix.write("compose.yaml", testCase.edited)

			assert.Equal(t, before, fix.hash(t, prefix...),
				"this build now hashes the edit; the parity gate catches it on its own, and this "+
					"case is no longer measuring what makes the argv load-bearing")

			res := fix.run(t, append(prefix, refreshArgv()...)...)
			require.Zerof(t, res.exitCode, "the pinned argv failed: %s", res.combined())

			testCase.assert(t, fix)
		})
	}
}

// TestComposeCLI_ProfiledServiceIsAbsentWithoutItsProfile records why the agent's configured
// profiles have to reach the argv.
//
// A service behind a profile is not merely not-started: the project does not contain it, and every
// subcommand says so. A refresh that omitted the configured profiles would not refresh less — it
// would fail to find the service it was dispatched for.
func TestComposeCLI_ProfiledServiceIsAbsentWithoutItsProfile(t *testing.T) {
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

// TestComposeCLI_WildcardProfileEnumeratesEveryService measures the wildcard the declaration
// publisher depends on (internal/agent/composereport.allProfiles).
//
// The declared set must never be smaller than the project that actually runs. An operator can start
// a profile the agent's configuration does not list, and the two readers of a declaration set both
// treat absence as a fact: the resource projection would call that service's network and volume
// unused, and orphan classification would report its live containers as leftovers safe to delete.
// So the publisher enumerates with every profile enabled, and this asserts the pinned plugin
// actually understands that — a bump that changes it fails here rather than silently narrowing the
// declared set.
func TestComposeCLI_WildcardProfileEnumeratesEveryService(t *testing.T) {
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

// TestComposeCLI_UpCreatesMissingProjectResources measures what `up <service>` does about
// project-level networks and volumes that are not there.
//
// --no-deps bounds dependent *services*; it says nothing about project-level resources, and Compose
// creating one is a runtime mutation entirely outside a digest refresh's remit. The answer decides
// how strict Phase 6's existence gate has to be, so it is measured here rather than assumed — and
// asserted, so a future plugin bump that changes it fails this suite instead of silently widening
// what a refresh does.
//
// The subtests run in parallel; the top level deliberately does not, because a parallel top-level
// test is unsafe suite-wide — the prune tests delete stopped containers and dangling images
// cluster-wide, and newController uses t.Setenv.
//
//nolint:tparallel // the top level stays serial on purpose; see the paragraph above
func TestComposeCLI_UpCreatesMissingProjectResources(t *testing.T) {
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
			// Every fixture is keyed by composeProjectName(t), so these cases share no Docker
			// resources.
			t.Parallel()

			fix := newComposeFixture(t, map[string]string{"compose.yaml": project})

			for _, name := range testCase.present {
				fix.precreate(t, name)
			}

			res := fix.run(t, refreshArgv()...)
			require.Zerof(t, res.exitCode, "the pinned argv failed: %s", res.combined())

			// Measured behavior of the pinned plugin: `up` reconciles the project's own resources,
			// so anything the *targeted service* needs is created if missing. Phase 6's existence
			// gate has to account for that: a refresh cannot be described as "only the image
			// reference changes" if it can also bring a network or a volume into being.
			assert.True(t, fix.hasNetwork(t, "used"),
				"the network the service uses was not present after up")
			assert.True(t, fix.hasVolume(t, "used-data"),
				"the volume the service uses was not present after up")

			// The other half of the measurement: whether a declared resource nothing in the
			// targeted service references is created too.
			assert.Equal(
				t,
				slices.Contains(testCase.present, "unused"),
				fix.hasNetwork(t, "unused"),
				"a declared network the targeted service does not use changed presence",
			)
			assert.Equal(t, slices.Contains(testCase.present, "unused-data"),
				fix.hasVolume(t, "unused-data"),
				"a declared volume the targeted service does not use changed presence")
		})
	}
}

// TestComposeCLI_VolumeIdentityMovesWhenReplaced measures the assumption the refresh
// postcondition's volume identity rests on.
//
// A volume has no ID, so a removed-and-recreated one is identical in name, driver and mount point
// while everything that was in it is gone. The daemon's creation time is the only field that moves,
// and the whole "was this project's volume replaced while `up` ran" check is worthless if the
// daemon does not report one — so this asserts against the real daemon that it does, and that it
// changes when the volume is replaced.
func TestComposeCLI_VolumeIdentityMovesWhenReplaced(t *testing.T) {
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

	ctx, cancel := opCtx()
	defer cancel()

	_, err := fix.cli.VolumeRemove(
		ctx,
		fix.name+"_used-data",
		rawdocker.VolumeRemoveOptions{Force: true},
	)
	require.NoError(t, err, "remove the volume")

	fix.precreate(t, "used-data")

	replacement := fix.volumeCreatedAt(t, "used-data")
	require.NotEmpty(t, replacement, "the replacement reported no creation time")

	assert.NotEqual(t, original, replacement,
		"a replaced volume reported the same creation time, so the replacement would be invisible")
}
