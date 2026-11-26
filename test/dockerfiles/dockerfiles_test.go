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

// Package dockerfiles_test asserts the properties of the shipped container images that are
// otherwise kept only by hand.
package dockerfiles_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/composeprobe"
	"github.com/leinardi/runhold/test/dockerfiles"
)

const (
	controllerDockerfile       = "../../deployments/docker/controller.Dockerfile"
	agentDockerfile            = "../../deployments/docker/agent.Dockerfile"
	agentComposeDockerfile     = "../../deployments/docker/agent-compose.Dockerfile"
	rustControllerDockerfile   = "../../deployments/docker/rust/controller.Dockerfile"
	rustAgentDockerfile        = "../../deployments/docker/rust/agent.Dockerfile"
	rustAgentComposeDockerfile = "../../deployments/docker/rust/agent-compose.Dockerfile"

	// rustPluginSource declares the Rust agent's compose::probe::DEFAULT_PLUGIN_PATH.
	rustPluginSource = "../../crates/runhold-agent/src/compose/probe/plugin.rs"

	// rustRuntimeStage is the default target of a Rust Dockerfile, the one make docker-build
	// builds: named, unlike the Go files' final stage, because the prebuilt target, which the
	// release ships, sits beside it. Both are FROM rustBaseStage and add only their binary.
	rustRuntimeStage  = "runtime"
	rustPrebuiltStage = "prebuilt"
	rustBaseStage     = "base"
)

// agentImages is one agent image and its Compose variant, and where that agent resolves the
// Compose plugin.
type agentImages struct {
	name       string
	plain      string
	compose    string
	pluginPath func(t *testing.T) string
}

// agentPairs are the Go agent images and the Rust port's. Every invariant of the Go pair holds for
// the Rust pair, so each test below runs on both.
var agentPairs = []agentImages{
	{
		name:       "go",
		plain:      agentDockerfile,
		compose:    agentComposeDockerfile,
		pluginPath: func(*testing.T) string { return composeprobe.DefaultPluginPath },
	},
	{
		name:       "rust",
		plain:      rustAgentDockerfile,
		compose:    rustAgentComposeDockerfile,
		pluginPath: rustDefaultPluginPath,
	},
}

// rustPluginConst is the Rust declaration of the plugin path, read from the source because the
// constant lives in a crate this Go test cannot import.
var rustPluginConst = regexp.MustCompile(
	`(?m)^pub const DEFAULT_PLUGIN_PATH: &str = "([^"]+)";$`,
)

// rustDefaultPluginPath returns compose::probe::DEFAULT_PLUGIN_PATH as the Rust agent declares it.
func rustDefaultPluginPath(t *testing.T) string {
	t.Helper()

	match := rustPluginConst.FindStringSubmatch(readFile(t, rustPluginSource))
	if match == nil {
		t.Fatalf("%s declares no DEFAULT_PLUGIN_PATH; has the constant moved?", rustPluginSource)
	}

	return match[1]
}

// TestAgentImagesShareTheSameBuild: `agent-compose` is the agent image plus two tools, and the
// milestone requires it to ship *the same* agent binary. Nothing enforced that: the build stage,
// module download and compile, is duplicated across two files, so a base bump or an added ldflag in one of
// them would leave the two images shipping different binaries while both still claimed otherwise.
//
// The comparison ignores comments, because those describe each file's own context and diverge on
// purpose; it is the instructions that have to match.
func TestAgentImagesShareTheSameBuild(t *testing.T) {
	t.Parallel()

	for _, pair := range agentPairs {
		t.Run(pair.name, func(t *testing.T) {
			t.Parallel()

			base := buildInstructions(t, pair.plain)
			compose := buildInstructions(t, pair.compose)

			if len(base) == 0 {
				t.Fatalf("%s: no build stage found — has the file been restructured?", pair.plain)
			}

			if strings.Join(base, "\n") != strings.Join(compose, "\n") {
				t.Errorf(
					"the two agent images no longer build the same binary.\n\n%s:\n%s\n\n%s:\n%s",
					pair.plain,
					strings.Join(base, "\n"),
					pair.compose,
					strings.Join(compose, "\n"),
				)
			}
		})
	}
}

// TestAgentComposePinsItsToolsByDigest: a tag can be repointed under a build, so the two tools the
// Compose refresh shells out to are named by digest. This is what makes the verify stage's
// guarantees statements about specific bytes rather than about whatever the tag points at today.
func TestAgentComposePinsItsToolsByDigest(t *testing.T) {
	t.Parallel()

	for _, pair := range agentPairs {
		t.Run(pair.name, func(t *testing.T) {
			t.Parallel()

			assertToolsPinned(t, baseImages(t, pair.compose))
		})
	}
}

// assertToolsPinned checks that a stage is based on each of the Docker CLI and the Compose plugin,
// and that every such stage is pinned by digest.
func assertToolsPinned(t *testing.T, froms []string) {
	t.Helper()

	// Matched by pattern rather than by the exact string written today: `docker.io/library/docker:`
	// and the short `docker:` form are the same image, and a needle that only knew one of them
	// would stop matching the moment the reference was rewritten.
	tools := map[string]*regexp.Regexp{
		// At the start or after a slash, so the short `docker:28-cli` form and the fully
		// qualified `docker.io/library/docker:28-cli` are both matched.
		"the Docker CLI":     regexp.MustCompile(`(^|/)docker:\S+`),
		"the Compose plugin": regexp.MustCompile(`compose-bin:\S+`),
	}

	for want, pattern := range tools {
		matched := 0

		for _, line := range froms {
			if !pattern.MatchString(line) {
				continue
			}

			matched++

			if !dockerfiles.DigestPinned(line) {
				t.Errorf("%s is not pinned by digest: %s", want, line)
			}
		}

		// A reference written another way — the short `docker:28-cli` form, or a mirror — would
		// otherwise match nothing and leave this test passing while checking nothing, which is
		// exactly how a mechanical guard stops guarding without anyone noticing.
		if matched == 0 {
			t.Errorf("no stage is based on %s; the digest check no longer covers it:\n%s",
				want, strings.Join(froms, "\n"))
		}
	}
}

// TestRustAgentComposeTakesTheGoTools: the Rust agent-compose image is the Go one's counterpart,
// so it ships the same tool bytes, checked the same way. Its tool and verify stages are the Go
// file's, base and instructions alike: a digest moved in one file alone would leave the two images
// claiming one Compose CLI contract while shipping two plugins.
func TestRustAgentComposeTakesTheGoTools(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"docker-cli", "compose-bin", "verify"} {
		goStage := namedStageLines(t, agentComposeDockerfile, name)
		rustStage := namedStageLines(t, rustAgentComposeDockerfile, name)

		if len(goStage) == 0 {
			t.Errorf("%s has no %q stage; has the file been restructured?",
				agentComposeDockerfile, name)

			continue
		}

		if strings.Join(goStage, "\n") != strings.Join(rustStage, "\n") {
			t.Errorf("the %q stage differs.\n\ngo:\n%s\n\nrust:\n%s", name,
				strings.Join(goStage, "\n"), strings.Join(rustStage, "\n"))
		}
	}
}

// TestAgentComposeRuntimeHasNoShell: the runtime is the same shell-less static base as the default
// agent's. An image that gained a shell would be a different security posture shipped under the
// same name — and would make the verify stage's reason for existing disappear. The Rust agents run
// on the Go agents' base, so the port changes the binary and nothing under it.
func TestAgentComposeRuntimeHasNoShell(t *testing.T) {
	t.Parallel()

	goRuntime := runtimeFrom(t, agentComposeDockerfile)

	for _, pair := range agentPairs {
		runtime := runtimeFrom(t, pair.compose)

		if !strings.Contains(runtime, "dhi.io/static:") {
			t.Errorf("%s: the runtime stage is %q, want the shell-less dhi.io/static base",
				pair.compose, runtime)
		}

		if agentRuntime := runtimeFrom(t, pair.plain); agentRuntime != runtime {
			t.Errorf("%s runtime bases differ:\n  agent:         %s\n  agent-compose: %s",
				pair.name, agentRuntime, runtime)
		}

		if runtime != goRuntime {
			t.Errorf("%s runs on %q, the Go agents on %q", pair.compose, runtime, goRuntime)
		}
	}
}

// TestRustAgentImagesKeepTheGoConventions: the Rust images replace the Go ones at the cutover, and
// a deployment must not notice: the same user, entrypoint, binary and plugin paths, and labels.
// Both Rust targets are compared with the Go runtime stage instruction for instruction
// (assertRustShipsTheGoRuntime); the base image is TestAgentComposeRuntimeHasNoShell's.
func TestRustAgentImagesKeepTheGoConventions(t *testing.T) {
	t.Parallel()

	for goFile, rustFile := range map[string]string{
		agentDockerfile:        rustAgentDockerfile,
		agentComposeDockerfile: rustAgentComposeDockerfile,
	} {
		assertRustShipsTheGoRuntime(t, goFile, rustFile, nil)
	}
}

// runtimeFrom returns the base image of the stage the image actually ships, followed through the
// file's own stages to the external image it starts from: a Rust target is FROM its base stage.
func runtimeFrom(t *testing.T, path string) string {
	t.Helper()

	stages := parseStages(t, path)
	image := runtimeStageOf(t, path).Image

	for range stages {
		found := namedStages(stages, image)
		if len(found) != 1 {
			return image
		}

		image = found[0].Image
	}

	t.Fatalf("%s: the stages' FROM lines form a cycle at %q", path, image)

	return ""
}

// runtimeStageOf returns the stage the image actually ships.
//
// In a Go file, identified by having no `AS <alias>` — an intermediate stage exists to be copied
// from and is therefore named; the final one is not. Taking the last stage positionally would
// quietly follow any stage appended after it, leaving these assertions pointed at something else
// while still passing. A Rust file names its target `runtime`, so there it is that stage, which
// must also be the last: `make docker-build` passes no --target, and BuildKit then builds the last
// stage.
func runtimeStageOf(t *testing.T, path string) dockerfiles.Stage {
	t.Helper()

	stages := parseStages(t, path)

	if strings.Contains(path, "/docker/rust/") {
		last := stages[len(stages)-1]
		if last.Name != rustRuntimeStage || len(namedStages(stages, rustRuntimeStage)) != 1 {
			t.Fatalf("%s: expected exactly one %q stage, and last; the last stage is %q",
				path, rustRuntimeStage, last.Name)
		}

		return last
	}

	found := namedStages(stages, "")
	if len(found) != 1 {
		t.Fatalf("%s: expected exactly one unnamed (runtime) stage, found %d", path, len(found))
	}

	return found[0]
}

// namedStages returns the stages called name; an empty name selects the unnamed ones.
func namedStages(stages []dockerfiles.Stage, name string) []dockerfiles.Stage {
	var found []dockerfiles.Stage

	for _, stage := range stages {
		if stage.Name == name {
			found = append(found, stage)
		}
	}

	return found
}

func readFile(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return string(data)
}

// buildInstructions returns the build stage, its base included, one instruction per entry: the
// stage that downloads the modules and compiles the binary, and so decides which binary an image
// ships. Comments are not instructions, so they may differ.
func buildInstructions(t *testing.T, path string) []string {
	t.Helper()

	return namedStageLines(t, path, "build")
}

// namedStageLines returns one named stage, its FROM included, one instruction per entry: nothing
// when the file has no such stage, and a failure when it has more than one.
func namedStageLines(t *testing.T, path, name string) []string {
	t.Helper()

	found := namedStages(parseStages(t, path), name)
	if len(found) == 0 {
		return nil
	}

	if len(found) > 1 {
		t.Fatalf("%s: %d stages are named %q", path, len(found), name)
	}

	stage := found[0]
	result := make([]string, 0, len(stage.Instructions)+1)
	result = append(result, "FROM --platform="+stage.Platform+" "+stage.Image)

	return append(result, instructionLines(stage)...)
}

// baseImages returns the base image of every stage, as written.
func baseImages(t *testing.T, path string) []string {
	t.Helper()

	stages := parseStages(t, path)

	result := make([]string, 0, len(stages))
	for _, stage := range stages {
		result = append(result, stage.Image)
	}

	return result
}

// parseStages reads one Dockerfile into its stages, failing the test on a file the reader cannot
// take apart rather than asserting on a guess.
func parseStages(t *testing.T, path string) []dockerfiles.Stage {
	t.Helper()

	stages, err := dockerfiles.Parse(readFile(t, path))
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}

	if len(stages) == 0 {
		t.Fatalf("%s: no FROM instructions found", path)
	}

	return stages
}

// instructionLines renders a stage's instructions, its FROM excluded, one per line.
func instructionLines(stage dockerfiles.Stage) []string {
	lines := make([]string, 0, len(stage.Instructions))
	for _, instruction := range stage.Instructions {
		lines = append(lines, instruction.Keyword+" "+instruction.Args)
	}

	return lines
}

// TestAgentComposeInstallsThePluginWhereTheAgentLooksForIt binds the image to the constant the
// agent resolves with. They are two hand-maintained halves of one fact, and moving either alone is
// silent: the agent falls back to searching the standard plugin directories and the inherited PATH,
// so it would report a version for a binary nobody pinned, or report Compose unavailable on an
// image that ships it — and the pin, the digest, and the verify stage would all still pass.
func TestAgentComposeInstallsThePluginWhereTheAgentLooksForIt(t *testing.T) {
	t.Parallel()

	for _, pair := range agentPairs {
		t.Run(pair.name, func(t *testing.T) {
			t.Parallel()

			want := pair.pluginPath(t)
			runtime := shippedLines(t, pair.compose)

			for _, line := range runtime {
				if strings.HasPrefix(line, "COPY ") && strings.HasSuffix(line, " "+want) {
					return
				}
			}

			t.Errorf("no COPY in the runtime stage of %s installs the Compose plugin at %s, "+
				"which is where the agent's default plugin path says it is:\n%s",
				pair.compose, want, strings.Join(runtime, "\n"))
		})
	}
}

// TestDefaultAgentShipsNoComposeTooling: Compose refresh is opt-in, and the opt-in is the image.
// An operator who has not asked for it must get no new binaries in their runtime — the reason two
// agent images exist at all rather than one that grew a Docker CLI.
func TestDefaultAgentShipsNoComposeTooling(t *testing.T) {
	t.Parallel()

	tooling := regexp.MustCompile(`(^|[\s/])docker:\S+|compose-bin:\S+|cli-plugins`)

	for _, pair := range agentPairs {
		for _, stage := range parseStages(t, pair.plain) {
			for _, line := range append([]string{"FROM " + stage.Image}, instructionLines(stage)...) {
				if tooling.MatchString(line) {
					t.Errorf("the default agent image %s references Compose tooling, which "+
						"belongs only to agent-compose: %s", pair.plain, line)
				}
			}
		}
	}
}

// runtimeStage returns the instructions of the stage the image ships, its FROM excluded.
func runtimeStage(t *testing.T, path string) []string {
	t.Helper()

	return instructionLines(runtimeStageOf(t, path))
}

// shippedLines returns what the shipped image runs: a Go file's runtime stage, or a Rust file's
// base stage followed by its runtime target's own instructions.
func shippedLines(t *testing.T, path string) []string {
	t.Helper()

	if !strings.Contains(path, "/docker/rust/") {
		return runtimeStage(t, path)
	}

	base := namedStages(parseStages(t, path), rustBaseStage)
	if len(base) != 1 {
		t.Fatalf("%s: expected exactly one %q stage, found %d", path, rustBaseStage, len(base))
	}

	return append(instructionLines(base[0]), runtimeStage(t, path)...)
}

// goBinaryCopy is the Go runtime stage's COPY of the binary its build stage compiled.
var goBinaryCopy = regexp.MustCompile(`^COPY --from=build /out/(controller|agent) (/\S+)$`)

// goRuntimeWithoutBinary splits a Go runtime stage into its one COPY of the build stage's binary
// and the rest, each line of substitutions (Go line to Rust line) replaced, each used once.
func goRuntimeWithoutBinary(
	t *testing.T, goFile string, substitutions map[string]string,
) (rest, binaryCopy []string) {
	t.Helper()

	used := map[string]bool{}

	for _, line := range runtimeStage(t, goFile) {
		if goBinaryCopy.MatchString(line) {
			binaryCopy = append(binaryCopy, line)

			continue
		}

		if rust, ok := substitutions[line]; ok {
			used[line] = true
			line = rust
		}

		rest = append(rest, line)
	}

	if len(binaryCopy) != 1 {
		t.Fatalf("%s: the runtime stage copies %d binaries from the build stage, want one: %v",
			goFile, len(binaryCopy), binaryCopy)
	}

	for line := range substitutions {
		if !used[line] {
			t.Errorf("%s: the runtime stage has no %q to substitute", goFile, line)
		}
	}

	return rest, binaryCopy
}

// assertRustShipsTheGoRuntime checks a Rust Dockerfile's two targets against the Go file's runtime
// stage. The base stage is the Go runtime stage instruction for instruction, without the binary
// and with substitutions applied (goRuntimeWithoutBinary); the runtime target, FROM base, adds
// exactly the Go stage's COPY of the binary; and the prebuilt target, FROM base, adds exactly the
// release asset of the target platform, from the dist context, at the same path. So both targets
// run what the Go image runs, the binary's source alone differing.
func assertRustShipsTheGoRuntime(
	t *testing.T, goFile, rustFile string, substitutions map[string]string,
) {
	t.Helper()

	goBase, binaryCopy := goRuntimeWithoutBinary(t, goFile, substitutions)
	match := goBinaryCopy.FindStringSubmatch(binaryCopy[0])

	stages := parseStages(t, rustFile)

	base := namedStages(stages, rustBaseStage)
	if len(base) != 1 {
		t.Fatalf("%s: expected exactly one %q stage, found %d", rustFile, rustBaseStage, len(base))
	}

	if rustBase := instructionLines(base[0]); strings.Join(goBase, "\n") !=
		strings.Join(rustBase, "\n") {
		t.Errorf("the %q stage is not the Go runtime stage without its binary.\n\n%s:\n%s\n\n"+
			"%s:\n%s", rustBaseStage, goFile, strings.Join(goBase, "\n"), rustFile,
			strings.Join(rustBase, "\n"))
	}

	targets := map[string][]string{
		rustRuntimeStage: binaryCopy,
		rustPrebuiltStage: {
			"ARG TARGETOS",
			"ARG TARGETARCH",
			"COPY --from=dist --chmod=0755 " + match[1] + "-${TARGETOS}-${TARGETARCH} " + match[2],
		},
	}

	for name, want := range targets {
		found := namedStages(stages, name)
		if len(found) != 1 {
			t.Errorf("%s: expected exactly one %q stage, found %d", rustFile, name, len(found))

			continue
		}

		if found[0].Image != rustBaseStage {
			t.Errorf("%s: the %q target is FROM %q, want FROM %s", rustFile, name, found[0].Image,
				rustBaseStage)
		}

		if got := instructionLines(found[0]); strings.Join(got, "\n") != strings.Join(want, "\n") {
			t.Errorf("%s: the %q target runs:\n%s\n\nwant:\n%s", rustFile, name,
				strings.Join(got, "\n"), strings.Join(want, "\n"))
		}
	}
}
