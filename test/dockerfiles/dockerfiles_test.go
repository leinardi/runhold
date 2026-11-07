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
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/composeprobe"
	"github.com/leinardi/runhold/test/dockerfiles"
)

const (
	controllerDockerfile   = "../../deployments/docker/controller.Dockerfile"
	agentDockerfile        = "../../deployments/docker/agent.Dockerfile"
	agentComposeDockerfile = "../../deployments/docker/agent-compose.Dockerfile"
)

// TestAgentImagesShareTheSameBuild: `agent-compose` is the agent image plus two tools, and the
// milestone requires it to ship *the same* agent binary. Nothing enforced that: the build stage,
// module download and compile, is duplicated across two files, so a base bump or an added ldflag in one of
// them would leave the two images shipping different binaries while both still claimed otherwise.
//
// The comparison ignores comments, because those describe each file's own context and diverge on
// purpose; it is the instructions that have to match.
func TestAgentImagesShareTheSameBuild(t *testing.T) {
	t.Parallel()

	base := buildInstructions(t, agentDockerfile)
	compose := buildInstructions(t, agentComposeDockerfile)

	if len(base) == 0 {
		t.Fatalf("%s: no build stage found — has the file been restructured?",
			filepath.Base(agentDockerfile))
	}

	if strings.Join(base, "\n") != strings.Join(compose, "\n") {
		t.Errorf(
			"the two agent images no longer build the same binary.\n\nagent.Dockerfile:\n%s\n\n"+
				"agent-compose.Dockerfile:\n%s",
			strings.Join(base, "\n"),
			strings.Join(compose, "\n"),
		)
	}
}

// TestAgentComposePinsItsToolsByDigest: a tag can be repointed under a build, so the two tools the
// Compose refresh shells out to are named by digest. This is what makes the verify stage's
// guarantees statements about specific bytes rather than about whatever the tag points at today.
func TestAgentComposePinsItsToolsByDigest(t *testing.T) {
	t.Parallel()

	froms := baseImages(t, agentComposeDockerfile)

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

// TestAgentComposeRuntimeHasNoShell: the runtime is the same shell-less static base as the default
// agent's. An image that gained a shell would be a different security posture shipped under the
// same name — and would make the verify stage's reason for existing disappear.
func TestAgentComposeRuntimeHasNoShell(t *testing.T) {
	t.Parallel()

	runtime := runtimeFrom(t, agentComposeDockerfile)

	if !strings.Contains(runtime, "dhi.io/static:") {
		t.Errorf("the runtime stage is %q, want the shell-less dhi.io/static base", runtime)
	}

	if agentRuntime := runtimeFrom(t, agentDockerfile); agentRuntime != runtime {
		t.Errorf("runtime bases differ:\n  agent:         %s\n  agent-compose: %s",
			agentRuntime, runtime)
	}
}

// runtimeFrom returns the base image of the stage the image actually ships.
func runtimeFrom(t *testing.T, path string) string {
	t.Helper()

	return runtimeStageOf(t, path).Image
}

// runtimeStageOf returns the stage the image actually ships.
//
// Identified by having no `AS <alias>` — an intermediate stage exists to be copied from and is
// therefore named; the final one is not. Taking the last stage positionally would quietly follow
// any stage appended after it, leaving these assertions pointed at something else while still
// passing.
func runtimeStageOf(t *testing.T, path string) dockerfiles.Stage {
	t.Helper()

	var found []dockerfiles.Stage

	for _, stage := range parseStages(t, path) {
		if stage.Name == "" {
			found = append(found, stage)
		}
	}

	if len(found) != 1 {
		t.Fatalf("%s: expected exactly one unnamed (runtime) stage, found %d", path, len(found))
	}

	return found[0]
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

	for _, stage := range parseStages(t, path) {
		if stage.Name != "build" {
			continue
		}

		result := make([]string, 0, len(stage.Instructions)+1)
		result = append(result, "FROM --platform="+stage.Platform+" "+stage.Image)

		return append(result, instructionLines(stage)...)
	}

	return nil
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

	want := composeprobe.DefaultPluginPath
	runtime := runtimeStage(t, agentComposeDockerfile)

	for _, line := range runtime {
		if strings.HasPrefix(line, "COPY ") && strings.HasSuffix(line, want) {
			return
		}
	}

	t.Errorf("no COPY in the runtime stage installs the Compose plugin at %s, which is where "+
		"composeprobe.DefaultPluginPath says it is:\n%s", want, strings.Join(runtime, "\n"))
}

// TestDefaultAgentShipsNoComposeTooling: Compose refresh is opt-in, and the opt-in is the image.
// An operator who has not asked for it must get no new binaries in their runtime — the reason two
// agent images exist at all rather than one that grew a Docker CLI.
func TestDefaultAgentShipsNoComposeTooling(t *testing.T) {
	t.Parallel()

	tooling := regexp.MustCompile(`(^|[\s/])docker:\S+|compose-bin:\S+|cli-plugins`)

	for _, stage := range parseStages(t, agentDockerfile) {
		for _, line := range append([]string{"FROM " + stage.Image}, instructionLines(stage)...) {
			if tooling.MatchString(line) {
				t.Errorf("the default agent image references Compose tooling, which belongs only "+
					"to agent-compose: %s", line)
			}
		}
	}
}

// runtimeStage returns the instructions of the stage the image ships, its FROM excluded.
func runtimeStage(t *testing.T, path string) []string {
	t.Helper()

	return instructionLines(runtimeStageOf(t, path))
}
