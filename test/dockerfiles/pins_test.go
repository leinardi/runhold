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
	"strings"
	"testing"

	"github.com/leinardi/runhold/test/dockerfiles"
)

// shippedDockerfiles are the three images the release builds.
var shippedDockerfiles = []string{controllerDockerfile, agentDockerfile, agentComposeDockerfile}

// TestSyntaxDirectiveIsPinned pins the BuildKit frontend that reads each Dockerfile. A bare
// docker/dockerfile:1.7 is a tag that can be moved under a build, and Dependabot never updates the
// line, so it is a literal reference pinned by digest, bumped by hand.
func TestSyntaxDirectiveIsPinned(t *testing.T) {
	t.Parallel()

	for _, path := range shippedDockerfiles {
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

// TestEveryBaseIsPinnedByDigest: every stage starts from a literal base pinned by digest, because
// a tag alone can be repointed under a build and Dependabot updates only literal FROM lines. The
// Go builder's tag is held to the .go-version line by test/toolchain.
func TestEveryBaseIsPinnedByDigest(t *testing.T) {
	t.Parallel()

	for _, path := range shippedDockerfiles {
		for _, stage := range parseStages(t, path) {
			if !dockerfiles.DigestPinned(stage.Image) {
				t.Errorf("%s: stage %q starts from %q, which is not a literal digest-pinned "+
					"reference", path, stage.Name, stage.Image)
			}
		}
	}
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
