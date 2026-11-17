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
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/leinardi/runhold/test/dockerfiles"
)

const (
	rustToolchainFile = "../../rust-toolchain.toml"
	rustDockerfileDir = "../../deployments/docker/rust"
	// rustBuilderRepository is the base of the Rust build stage.
	rustBuilderRepository = "dhi.io/rust"
)

var (
	rustChannel = regexp.MustCompile(`(?m)^channel\s*=\s*"([^"]+)"\s*$`)
	// rustBuilderRelease is the exact release at the head of a dhi.io/rust tag.
	rustBuilderRelease = regexp.MustCompile(`^(\d+\.\d+\.\d+)-`)
	rustVersionArg     = regexp.MustCompile(`^RUST_VERSION=(\S+)$`)
)

// TestRustReleaseIsOneValue: the builder image's tag and the RUST_VERSION the musl standard
// libraries are fetched for name rust-toolchain.toml's exact release. dhi.io/rust has no rustup and
// ignores the toolchain file, so a bump that missed a Dockerfile would build the image with another
// compiler than CI tests with, or install a standard library of another release than the
// compiler's, which rustc refuses.
func TestRustReleaseIsOneValue(t *testing.T) {
	t.Parallel()

	channel := rustChannel.FindStringSubmatch(readFile(t, rustToolchainFile))
	if channel == nil {
		t.Fatalf("%s names no channel", rustToolchainFile)
	}

	for _, path := range rustDockerfiles {
		builders := 0

		for _, stage := range parseStages(t, path) {
			if dockerfiles.Repository(stage.Image) != rustBuilderRepository {
				continue
			}

			builders++

			tag := rustBuilderRelease.FindStringSubmatch(dockerfiles.Tag(stage.Image))
			if len(tag) != 2 || tag[1] != channel[1] {
				t.Errorf("%s: stage %q builds on %s, want the release %s of %s",
					path, stage.Name, stage.Image, channel[1], rustToolchainFile)
			}

			assertRustVersionArg(t, path, stage, channel[1])
		}

		if builders == 0 {
			t.Errorf("%s: no stage builds on %s; the release check covers nothing",
				path, rustBuilderRepository)
		}
	}
}

// assertRustVersionArg checks that a build stage declares RUST_VERSION once, as want.
func assertRustVersionArg(t *testing.T, path string, stage dockerfiles.Stage, want string) {
	t.Helper()

	var found []string

	for _, instruction := range stage.Instructions {
		if instruction.Keyword != "ARG" {
			continue
		}

		if match := rustVersionArg.FindStringSubmatch(instruction.Args); match != nil {
			found = append(found, match[1])
		}
	}

	if len(found) != 1 || found[0] != want {
		t.Errorf("%s: stage %q declares RUST_VERSION as %v, want once, as %s",
			path, stage.Name, found, want)
	}
}

// TestRustImagesHaveTheirOwnContext: each Rust Dockerfile has a <name>.Dockerfile.dockerignore
// beside it, which BuildKit reads in place of the root .dockerignore. The root one is the Go
// images': it keeps the host's target/ in the context, a build directory of gigabytes, and it is
// free to drop a file the Cargo workspace needs. Both Rust files take the same context, an
// allow-list that starts by excluding everything and ends by excluding every target directory, so
// no re-include above it can bring a host build back in.
func TestRustImagesHaveTheirOwnContext(t *testing.T) {
	t.Parallel()

	var first []string

	for _, path := range rustDockerfiles {
		rules := ignoreRules(readFile(t, path+".dockerignore"))

		if len(rules) == 0 || rules[0] != "*" || rules[len(rules)-1] != "**/target" {
			t.Errorf("%s.dockerignore is not an allow-list from * that ends with **/target:\n%s",
				path, strings.Join(rules, "\n"))
		}

		if first == nil {
			first = rules

			continue
		}

		if !slices.Equal(first, rules) {
			t.Errorf("%s.dockerignore differs from %s.dockerignore:\n%s\n\nversus:\n%s",
				path, rustDockerfiles[0], strings.Join(rules, "\n"), strings.Join(first, "\n"))
		}
	}
}

// ignoreRules returns a .dockerignore's rules, comments and blank lines dropped.
func ignoreRules(content string) []string {
	var rules []string

	for line := range strings.SplitSeq(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		rules = append(rules, trimmed)
	}

	return rules
}

// TestEveryRustDockerfileIsChecked: the lists the tests above iterate name every Dockerfile under
// deployments/docker/rust, so a new one cannot escape the pin, context and convention checks.
func TestEveryRustDockerfileIsChecked(t *testing.T) {
	t.Parallel()

	found, err := filepath.Glob(filepath.Join(rustDockerfileDir, "*.Dockerfile"))
	if err != nil {
		t.Fatalf("glob %s: %v", rustDockerfileDir, err)
	}

	listed := make([]string, 0, len(rustDockerfiles))
	for _, path := range rustDockerfiles {
		listed = append(listed, filepath.Clean(path))
	}

	slices.Sort(found)
	slices.Sort(listed)

	if !slices.Equal(found, listed) {
		t.Errorf("deployments/docker/rust holds %v, the tests check %v", found, listed)
	}
}
