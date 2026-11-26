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

package dockerfiles_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/leinardi/runhold/test/dockerfiles"
)

// shippedDockerfiles are the three images the release builds.
var shippedDockerfiles = []string{controllerDockerfile, agentDockerfile, agentComposeDockerfile}

// rustAgentDockerfiles are the Rust port's agent images, which build the same binary from the
// same context.
var rustAgentDockerfiles = []string{rustAgentDockerfile, rustAgentComposeDockerfile}

// rustDockerfiles are the Rust port's images, the controller and the agents, built by make only
// until the release takes them; their bases are pinned by the same rules as the shipped ones.
var rustDockerfiles = append([]string{rustControllerDockerfile}, rustAgentDockerfiles...)

// pinnedDockerfiles is every Dockerfile whose bases and frontend are held to the pin rules.
var pinnedDockerfiles = append(append([]string{}, shippedDockerfiles...), rustDockerfiles...)

// TestSyntaxDirectiveIsPinned pins the BuildKit frontend that reads each Dockerfile. A bare
// docker/dockerfile:1.7 is a tag that can be moved under a build, and Dependabot never updates the
// line, so it is a literal reference pinned by digest, bumped by hand.
func TestSyntaxDirectiveIsPinned(t *testing.T) {
	t.Parallel()

	for _, path := range pinnedDockerfiles {
		syntax, ok := dockerfiles.Syntax(readFile(t, path))
		if !ok {
			t.Errorf("%s has no syntax parser directive on its first line", path)

			continue
		}

		if dockerfiles.Repository(syntax) != "docker/dockerfile" {
			t.Errorf("%s reads with the frontend %q, want docker/dockerfile", path, syntax)
		}

		if !dockerfiles.DigestPinned(syntax) {
			t.Errorf("%s reads with the frontend %q, which is not pinned by digest", path, syntax)
		}
	}
}

// dhiTagShapes is the explicit tag each dhi.io base must carry. dhi.io republishes its tags often to
// ship security fixes, so its bases are pinned by an explicit tag and no digest, and a rebuild
// picks the fixes up; a digest would turn every republish into a pull request. Explicit means the
// Go line or patch for golang (never the floating "1-" major), the Node line for node, the exact
// release for rust (the musl standard libraries installed on it are of that one release), and the
// dated tag for static. A dhi.io repository not listed here fails until it is given a shape.
var dhiTagShapes = map[string]*regexp.Regexp{
	"dhi.io/golang": regexp.MustCompile(`^\d+\.\d+(\.\d+)?-`),
	"dhi.io/node":   regexp.MustCompile(`^\d+(\.\d+){0,2}-`),
	"dhi.io/rust":   regexp.MustCompile(`^\d+\.\d+\.\d+-`),
	"dhi.io/static": regexp.MustCompile(`^\d{8}(-|$)`),
}

// TestEveryBaseIsPinned: every stage starts from a literal base. A dhi.io base carries an explicit
// tag of its repository's shape and no digest; any other base is pinned by digest, because a tag
// alone can be repointed under a build and Dependabot updates only literal FROM lines. The Go
// builder's tag is held to the .go-version line by test/toolchain, the Rust builder's to
// rust-toolchain.toml by TestRustReleaseIsOneValue.
func TestEveryBaseIsPinned(t *testing.T) {
	t.Parallel()

	for _, path := range pinnedDockerfiles {
		var earlier []string

		for _, stage := range parseStages(t, path) {
			if problem := stageBaseProblem(stage.Image, earlier); problem != "" {
				t.Errorf("%s: stage %q starts from %q: %s", path, stage.Name, stage.Image, problem)
			}

			earlier = append(earlier, stage.Name)
		}
	}
}

// stageBaseProblem says what is wrong with a stage's base, or nothing: an earlier stage of the
// same file and the empty scratch image pull nothing, so they need no pin (a Rust target is FROM
// its base stage, and the dist stage, which the build replaces with the dist context, FROM
// scratch); any other base is held to basePinProblem.
func stageBaseProblem(image string, earlier []string) string {
	if image == "scratch" || (image != "" && slices.Contains(earlier, image)) {
		return ""
	}

	return basePinProblem(image)
}

// basePinProblem says what is wrong with how a base reference is pinned, or nothing.
func basePinProblem(image string) string {
	if !strings.HasPrefix(image, "dhi.io/") {
		if !dockerfiles.DigestPinned(image) {
			return "not a literal digest-pinned reference"
		}

		return ""
	}

	if strings.Contains(image, "@") {
		return "a dhi.io base is pinned by tag, not by digest (dhi.io republishes its tags with fixes)"
	}

	shape, known := dhiTagShapes[dockerfiles.Repository(image)]
	if !known {
		return "a dhi.io repository with no tag shape in dhiTagShapes"
	}

	if strings.Contains(image, "$") || !shape.MatchString(dockerfiles.Tag(image)) {
		return "not an explicit tag of the shape " + shape.String()
	}

	return ""
}

// TestParseRejectsWhatTheAssertionsMustNotMiss is the negative control for the reader: each of
// these inputs has to come out as something the assertions above refuse.
func TestParseRejectsWhatTheAssertionsMustNotMiss(t *testing.T) {
	t.Parallel()

	const digest = "@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	for name, image := range map[string]string{
		"a tag only":              "dhi.io/static:20250419",
		"a variable tag":          "dhi.io/golang:${GO_LINE}-alpine3.23-dev" + digest,
		"a variable image":        "$BASE" + digest,
		"a short digest":          "dhi.io/static:20250419@sha256:0123",
		"a digest with no tag":    "dhi.io/static" + digest,
		"a stage name, not a ref": "build",
	} {
		if dockerfiles.DigestPinned(image) {
			t.Errorf("%s (%q) passes as digest-pinned", name, image)
		}
	}

	if !dockerfiles.DigestPinned("dhi.io/static:20250419" + digest) {
		t.Error("a literal tag plus digest does not pass as digest-pinned")
	}

	for name, image := range map[string]string{
		"a floating Go major":          "dhi.io/golang:1-alpine3.23-dev",
		"a dhi.io base with a digest":  "dhi.io/golang:1.26-alpine3.23-dev" + digest,
		"a variable Go line":           "dhi.io/golang:${GO_LINE}-alpine3.23-dev",
		"a Rust line, not a release":   "dhi.io/rust:1.98-debian13-dev",
		"a floating Rust major":        "dhi.io/rust:1-debian13-dev",
		"latest":                       "dhi.io/node:latest",
		"no tag":                       "dhi.io/static",
		"an unknown dhi.io repository": "dhi.io/python:3.13-dev",
		"another registry by tag only": "docker.io/library/docker:29.8.1-cli",
	} {
		if basePinProblem(image) == "" {
			t.Errorf("%s (%q) passes as pinned", name, image)
		}
	}

	for _, image := range []string{
		"dhi.io/golang:1.26-alpine3.23-dev",
		"dhi.io/golang:1.26.9-alpine3.23-dev",
		"dhi.io/node:24-alpine3.23-dev",
		"dhi.io/rust:1.98.1-debian13-dev",
		"dhi.io/static:20250419",
		"docker.io/library/docker:29.8.1-cli" + digest,
	} {
		if problem := basePinProblem(image); problem != "" {
			t.Errorf("%q is refused: %s", image, problem)
		}
	}

	// An earlier stage and scratch need no pin; a stage named only later, another file's stage, or
	// an empty name is still a reference to pull.
	for name, tc := range map[string]struct {
		image   string
		earlier []string
	}{
		"a later stage":            {"base", nil},
		"another stage's name":     {"base", []string{"build"}},
		"an unnamed earlier stage": {"", []string{""}},
		"scratch with a tag":       {"scratch:1", nil},
	} {
		if stageBaseProblem(tc.image, tc.earlier) == "" {
			t.Errorf("%s (%q after %q) passes as pinned", name, tc.image, tc.earlier)
		}
	}

	for _, image := range []string{"scratch", "base"} {
		if problem := stageBaseProblem(image, []string{"build", "base"}); problem != "" {
			t.Errorf("%q after the stages build and base is refused: %s", image, problem)
		}
	}

	stages, err := dockerfiles.Parse(
		"FROM a:1" + digest + " AS one\nRUN echo \\\n  two\n# note\nFROM b:2" + digest + "\nUSER 1:1\n",
	)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if len(stages) != 2 || stages[0].Name != "one" || stages[1].Name != "" ||
		strings.Join(instructionLines(stages[0]), "\n") != "RUN echo two" ||
		strings.Join(instructionLines(stages[1]), "\n") != "USER 1:1" {
		t.Errorf("parsed %+v", stages)
	}

	for name, content := range map[string]string{
		"no directive":              "FROM a:1" + digest + "\n",
		"after a comment":           "# note\n# syntax=docker/dockerfile:1.7" + digest + "\n",
		"after a blank line":        "\n# syntax=docker/dockerfile:1.7" + digest + "\n",
		"after an instruction":      "FROM a:1" + digest + "\n# syntax=docker/dockerfile:1.7" + digest + "\n",
		"a directive with no value": "# syntax=\n",
	} {
		if syntax, ok := dockerfiles.Syntax(content); ok {
			t.Errorf("%s: read the syntax directive %q, which BuildKit ignores", name, syntax)
		}
	}

	syntax, ok := dockerfiles.Syntax(
		"# check=error=true\n#Syntax = docker/dockerfile:1.7" + digest + "\n",
	)
	if !ok || syntax != "docker/dockerfile:1.7"+digest {
		t.Errorf("a directive after another directive read as %q, %v", syntax, ok)
	}

	_, err = dockerfiles.Parse("FROM a:1" + digest + "\nRUN echo \\\n")
	if err == nil {
		t.Error("a file ending inside a continuation parsed")
	}
}
