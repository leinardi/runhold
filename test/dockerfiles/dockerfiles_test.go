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
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/composeprobe"
)

const (
	controllerDockerfile   = "../../deployments/docker/controller.Dockerfile"
	agentDockerfile        = "../../deployments/docker/agent.Dockerfile"
	agentComposeDockerfile = "../../deployments/docker/agent-compose.Dockerfile"
	releaseWorkflow        = "../../.github/workflows/release.yaml"
	ciWorkflow             = "../../.github/workflows/ci.yaml"
	makefilePath           = "../../Makefile"
)

// TestAgentImagesShareTheSameBuild: `agent-compose` is the agent image plus two tools, and the
// milestone requires it to ship *the same* agent binary. Nothing enforced that: the module-download
// and compile stages are duplicated across two files, so a base bump or an added ldflag in one of
// them would leave the two images shipping different binaries while both still claimed otherwise.
//
// The comparison ignores comments, because those describe each file's own context and diverge on
// purpose; it is the instructions that have to match.
func TestAgentImagesShareTheSameBuild(t *testing.T) {
	t.Parallel()

	base := buildInstructions(t, agentDockerfile)
	compose := buildInstructions(t, agentComposeDockerfile)

	if len(base) == 0 {
		t.Fatalf("%s: no deps/build instructions found — has the file been restructured?",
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

	froms := fromLines(t, agentComposeDockerfile)

	// Matched by pattern rather than by the exact string written today: `docker.io/library/docker:`
	// and the short `docker:` form are the same image, and a needle that only knew one of them
	// would stop matching the moment the reference was rewritten.
	tools := map[string]*regexp.Regexp{
		// Preceded by a space or a slash, so the short `docker:28-cli` form and the fully
		// qualified `docker.io/library/docker:28-cli` are both matched.
		"the Docker CLI":     regexp.MustCompile(`[\s/]docker:\S+`),
		"the Compose plugin": regexp.MustCompile(`compose-bin:\S+`),
	}

	for want, pattern := range tools {
		matched := 0

		for _, line := range froms {
			if !pattern.MatchString(line) {
				continue
			}

			matched++

			if !strings.Contains(line, "@sha256:") {
				t.Errorf("%s is not pinned by digest: %s", want, line)
			}
		}

		// A reference written another way — the short `docker:28-cli` form, or a mirror — would
		// otherwise match nothing and leave this test passing while checking nothing, which is
		// exactly how a mechanical guard stops guarding without anyone noticing.
		if matched == 0 {
			t.Errorf("no FROM line references %s; the digest check no longer covers it:\n%s",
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

// runtimeFrom returns the FROM line of the stage the image actually ships.
//
// Identified by having no `AS <alias>` — an intermediate stage exists to be copied from and is
// therefore named; the final one is not. Taking the last FROM positionally would quietly follow any
// stage appended after it, leaving these assertions pointed at something else while still passing.
func runtimeFrom(t *testing.T, path string) string {
	t.Helper()

	var found []string

	for _, line := range fromLines(t, path) {
		if !strings.Contains(strings.ToUpper(line), " AS ") {
			found = append(found, line)
		}
	}

	if len(found) != 1 {
		t.Fatalf("%s: expected exactly one unnamed (runtime) stage, found %d: %v",
			path, len(found), found)
	}

	return found[0]
}

// TestEveryImageIsBuiltAndReleased: an image that nothing builds is an image nobody signs,
// attests, or discovers is broken. The release workflow's IMAGES list, its per-image build and
// attest steps, and the Makefile's DOCKER_TARGETS are hand-maintained copies of the same set, and a
// new Dockerfile that lands in none of them looks finished while being unreachable — which is
// exactly what agent-compose was between its own phase and this one.
func TestEveryImageIsBuiltAndReleased(t *testing.T) {
	t.Parallel()

	images := dockerfileNames(t)

	if len(images) < 3 {
		t.Fatalf("expected the three shipped images, found %v", images)
	}

	// Membership in the parsed lists and whole-line matches, not a substring search over the
	// files: every one of these names appears elsewhere in both — the release job's artifact list,
	// the Makefile's per-image variables — so a free-text search would stay green with an entry
	// deleted. And "agent" is a substring of "agent-compose", which no such search can tell apart.
	release := readFile(t, releaseWorkflow)
	released := workflowEnvList(t, release, "IMAGES")
	makefile := readFile(t, makefilePath)
	targets := makeListEntries(t, makefile, "DOCKER_TARGETS")

	for _, image := range images {
		if !slices.Contains(released, image) {
			t.Errorf("%s is not in the release workflow's IMAGES %v: it would never be checked, "+
				"signed or tagged", image, released)
		}

		// The release job builds and attests each image in a step of its own, so the list above
		// is not enough: an image with no build step reports no digest, and one with no attest
		// step is published without provenance.
		for _, line := range []string{
			"file: deployments/docker/" + image + ".Dockerfile",
			"subject-name: ${{ env.IMAGE_PREFIX }}" + image,
		} {
			if !hasLine(release, line) {
				t.Errorf("the release workflow has no `%s` step line: %s would not be built or "+
					"attested", line, image)
			}
		}

		if !slices.Contains(targets, image) {
			t.Errorf("%s is not in DOCKER_TARGETS %v: `make docker-build` iterates that list and "+
				"would skip it", image, targets)
		}

		// docker.mk tags from IMAGE_NAME_<t> and builds DOCKERFILE_<t>; a target missing either
		// builds the wrong file or tags an image whose name is just ":<tag>".
		for _, prefix := range []string{"IMAGE_NAME_", "DOCKERFILE_"} {
			if !definesMakeVar(makefile, prefix+image) {
				t.Errorf("%s%s is not defined; `make docker-build-%s` cannot build correctly",
					prefix, image, image)
			}
		}
	}
}

// workflowEnvList returns the names in a space-separated workflow env value (`KEY: a b c`).
func workflowEnvList(t *testing.T, workflow, key string) []string {
	t.Helper()

	for line := range strings.SplitSeq(workflow, "\n") {
		if value, found := strings.CutPrefix(strings.TrimSpace(line), key+":"); found {
			return strings.Fields(value)
		}
	}

	t.Fatalf("no %s env in %s", key, releaseWorkflow)

	return nil
}

// hasLine reports whether a line of the file, trimmed, is exactly want.
func hasLine(file, want string) bool {
	for line := range strings.SplitSeq(file, "\n") {
		if strings.TrimSpace(line) == want {
			return true
		}
	}

	return false
}

// matrixEntries returns the names in a one-line GitHub Actions matrix (`key: [a, b, c]`).
func matrixEntries(t *testing.T, workflow, key string) []string {
	t.Helper()

	line := matrixLine(t, workflow, key)

	start := strings.Index(line, "[")
	end := strings.LastIndex(line, "]")

	if start < 0 || end < start {
		t.Fatalf("matrix %q is not a one-line list: %s", key, line)
	}

	var result []string

	for part := range strings.SplitSeq(line[start+1:end], ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}

	return result
}

// makeListEntries returns the values assigned to a `NAME := a b c` Make variable.
func makeListEntries(t *testing.T, makefile, name string) []string {
	t.Helper()

	for line := range strings.SplitSeq(makefile, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, name) {
			continue
		}

		_, value, found := strings.Cut(trimmed, ":=")
		if !found {
			continue
		}

		return strings.Fields(value)
	}

	t.Fatalf("%s is not assigned in %s", name, makefilePath)

	return nil
}

// definesMakeVar reports whether the Makefile assigns exactly this variable — not one whose name
// merely starts with it, so IMAGE_NAME_agent is not satisfied by IMAGE_NAME_agent-compose.
func definesMakeVar(makefile, name string) bool {
	for line := range strings.SplitSeq(makefile, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, name) {
			continue
		}

		rest := strings.TrimSpace(strings.TrimPrefix(trimmed, name))
		if strings.HasPrefix(rest, ":=") || strings.HasPrefix(rest, "?=") {
			return true
		}
	}

	return false
}

// TestImageListIsNotTheBinaryList: the release workflow compiles ./cmd/<name> for each of its
// BINARIES, and agent-compose has no such command — it is the agent binary plus two tools. Listing
// it there would fail the build; listing it only there would leave the image unreleased.
func TestImageListIsNotTheBinaryList(t *testing.T) {
	t.Parallel()

	release := readFile(t, releaseWorkflow)

	binaries := workflowEnvList(t, release, "BINARIES")
	images := workflowEnvList(t, release, "IMAGES")

	if slices.Contains(binaries, "agent-compose") {
		t.Errorf(
			"agent-compose is in BINARIES %v, but ./cmd/agent-compose does not exist",
			binaries,
		)
	}

	if !slices.Contains(images, "agent-compose") {
		t.Errorf("agent-compose is missing from IMAGES %v", images)
	}
}

func matrixLine(t *testing.T, workflow, key string) string {
	t.Helper()

	for line := range strings.SplitSeq(workflow, "\n") {
		if trimmed := strings.TrimSpace(line); strings.HasPrefix(trimmed, key) {
			return trimmed
		}
	}

	t.Fatalf("no %s matrix in %s", key, releaseWorkflow)

	return ""
}

// dockerfileNames lists the images this repository ships, by Dockerfile name.
func dockerfileNames(t *testing.T) []string {
	t.Helper()

	entries, err := os.ReadDir(filepath.Dir(agentDockerfile))
	if err != nil {
		t.Fatalf("read deployments/docker: %v", err)
	}

	var result []string

	for _, entry := range entries {
		if name, ok := strings.CutSuffix(entry.Name(), ".Dockerfile"); ok {
			result = append(result, name)
		}
	}

	return result
}

func readFile(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return string(data)
}

// buildInstructions returns the instructions of the deps and build stages, comments and blank lines
// removed. Those two stages are the ones that decide which binary an image ships.
func buildInstructions(t *testing.T, path string) []string {
	t.Helper()

	var (
		result    []string
		collected bool
		inStage   bool
	)

	for _, line := range readLines(t, path) {
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, "#") || trimmed == "" {
			continue
		}

		if strings.HasPrefix(trimmed, "FROM ") {
			// The deps and build stages are the two that start from the Go builder; everything
			// after them is what makes each image what it is, and is expected to differ.
			inStage = strings.Contains(trimmed, "dhi.io/golang")
			if !inStage && collected {
				break
			}
		}

		if !inStage {
			continue
		}

		collected = true

		result = append(result, trimmed)
	}

	return result
}

func fromLines(t *testing.T, path string) []string {
	t.Helper()

	var result []string

	for _, line := range readLines(t, path) {
		if trimmed := strings.TrimSpace(line); strings.HasPrefix(trimmed, "FROM ") {
			result = append(result, trimmed)
		}
	}

	if len(result) == 0 {
		t.Fatalf("%s: no FROM instructions found", path)
	}

	return result
}

func readLines(t *testing.T, path string) []string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return strings.Split(string(data), "\n")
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

	tooling := regexp.MustCompile(`[\s/]docker:\S+|compose-bin:\S+|cli-plugins`)

	for _, line := range readLines(t, agentDockerfile) {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") || trimmed == "" {
			continue
		}

		if tooling.MatchString(trimmed) {
			t.Errorf("the default agent image references Compose tooling, which belongs only to "+
				"agent-compose: %s", trimmed)
		}
	}
}

// TestBothArchitecturesArePinCheckedInCI: the pinned tools are cross-copied from images built for
// the target architecture, and an arm64-only breakage — a tool with no arm64 build, or one that
// needs a dynamic loader the runtime does not have — would otherwise surface at release rather
// than on the dependabot pull request that moved the pin.
func TestBothArchitecturesArePinCheckedInCI(t *testing.T) {
	t.Parallel()

	workflow := readFile(t, ciWorkflow)

	platforms := matrixEntries(t, workflow, "platform:")
	for _, want := range []string{"linux/amd64", "linux/arm64"} {
		if !slices.Contains(platforms, want) {
			t.Errorf("%s is not in the CI platform matrix %v", want, platforms)
		}
	}

	// The matrix proves nothing on its own: it has to be the verify stage of this image that is
	// built for each platform, since that stage is where the architecture and the loader are
	// asserted.
	for _, want := range []string{"--target verify", "agent-compose.Dockerfile"} {
		if !strings.Contains(workflow, want) {
			t.Errorf(
				"the CI workflow no longer builds %q; the platform matrix guards nothing",
				want,
			)
		}
	}
}

// runtimeStage returns the instructions of the stage the image ships, comments removed.
func runtimeStage(t *testing.T, path string) []string {
	t.Helper()

	var (
		result  []string
		inStage bool
	)

	for _, line := range readLines(t, path) {
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, "#") || trimmed == "" {
			continue
		}

		if strings.HasPrefix(trimmed, "FROM ") {
			// Identified by having no alias, for the same reason runtimeFrom does: taking the last
			// stage positionally would quietly follow anything appended after it.
			inStage = !strings.Contains(strings.ToUpper(trimmed), " AS ")
			result = nil
		}

		if inStage {
			result = append(result, trimmed)
		}
	}

	if len(result) == 0 {
		t.Fatalf("%s: no runtime stage found", path)
	}

	return result
}

// TestEveryBuildStampsBuildinfo: the controller and the agent report their build from
// internal/buildinfo, and Settings -> Agents compares the two. A build path that still stamped
// package main would ship a binary reporting its VCS revision or "devel" while every other path
// reports the tag — a version difference the console would flag on hosts running the same release.
func TestEveryBuildStampsBuildinfo(t *testing.T) {
	t.Parallel()

	paths := []string{
		controllerDockerfile,
		agentDockerfile,
		agentComposeDockerfile,
		releaseWorkflow,
		makefilePath,
	}

	for _, path := range paths {
		content := readFile(t, path)

		if !strings.Contains(content, "internal/buildinfo.version") {
			t.Errorf("%s does not stamp internal/buildinfo.version", filepath.Base(path))
		}

		if strings.Contains(content, "main.version") {
			t.Errorf(
				"%s still stamps main.version, which no main package declares",
				filepath.Base(path),
			)
		}
	}
}

// TestControllerImageRunsUnprivilegedOnItsOwnData pins the shape of the controller runtime stage.
//
// The smoke tests in test/image are what prove the image works; this is the cheap guard that runs
// in every `go test ./...` and names why each line is there, so a line deleted during an unrelated
// edit is caught before anyone builds. The three facts are one mechanism: an unprivileged user, a
// directory that user owns, and a database path inside it — remove any one and the controller
// cannot start.
func TestControllerImageRunsUnprivilegedOnItsOwnData(t *testing.T) {
	t.Parallel()

	runtime := runtimeStage(t, controllerDockerfile)
	joined := strings.Join(runtime, "\n")

	user := ""

	for _, line := range runtime {
		if rest, ok := strings.CutPrefix(line, "USER "); ok {
			user = strings.TrimSpace(rest)
		}
	}

	if user == "" {
		t.Fatalf("the controller runtime stage declares no USER, so it runs as whatever the base "+
			"image defaults to:\n%s", joined)
	}

	uid, _, _ := strings.Cut(user, ":")

	numeric, err := strconv.Atoi(uid)
	if err != nil {
		t.Fatalf("USER %q is not a numeric UID: a name resolves through a passwd entry the base "+
			"image is free to change, and Kubernetes cannot enforce runAsNonRoot on it", user)
	}

	if numeric == 0 {
		t.Fatalf("USER %q is root", user)
	}

	// The data directory is copied in with that ownership, because the base has no shell to chown
	// with and a fresh volume inherits whatever the image's own directory carries.
	if !strings.Contains(joined, "--chown="+user+" /out/data /data") {
		t.Errorf("no COPY gives /data to %s; a fresh volume would be root-owned and the "+
			"controller could not create its database:\n%s", user, joined)
	}

	// The configured default is the relative "runhold.db", which would resolve against a working
	// directory this user cannot write to.
	if !strings.Contains(joined, "ENV RUNHOLD_DB__PATH=/data/runhold.db") {
		t.Errorf("the image does not set RUNHOLD_DB__PATH to an absolute path under /data:\n%s",
			joined)
	}

	if !strings.Contains(joined, `VOLUME ["/data"]`) {
		t.Errorf("/data is not declared as a volume, so an operator who mounts nothing writes the "+
			"database into the container layer:\n%s", joined)
	}
}
