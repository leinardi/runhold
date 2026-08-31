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
)

const (
	agentDockerfile        = "../../deployments/docker/agent.Dockerfile"
	agentComposeDockerfile = "../../deployments/docker/agent-compose.Dockerfile"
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
