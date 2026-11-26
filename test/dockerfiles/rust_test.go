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
	"errors"
	"fmt"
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

// rustControllerContextExtras are the rules the controller's context adds to the agents': the web
// sources its web stage builds the SPA from, the sqlx offline data its queries are checked against,
// and the host's web builds and node_modules kept out of it.
var rustControllerContextExtras = []string{
	"!.sqlx/**",
	"!web/**",
	"web/dist",
	"web/dist-demo",
	"web/.cache",
	"**/node_modules",
}

// TestRustImagesHaveTheirOwnContext: each Rust Dockerfile has a <name>.Dockerfile.dockerignore
// beside it, which BuildKit reads in place of the root .dockerignore. The root one is the Go
// images': it keeps the host's target/ in the context, a build directory of gigabytes, and it is
// free to drop a file the Cargo workspace needs. Each is an allow-list that starts by excluding
// everything and ends by excluding every target directory, so no re-include above it can bring a
// host build back in. Both agent files take the same context, and the controller's is theirs plus
// exactly rustControllerContextExtras, so a workspace member re-included for one image is
// re-included for all of them.
func TestRustImagesHaveTheirOwnContext(t *testing.T) {
	t.Parallel()

	contexts := make(map[string][]string, len(rustDockerfiles))

	for _, path := range rustDockerfiles {
		rules := ignoreRules(readFile(t, path+".dockerignore"))

		if len(rules) == 0 || rules[0] != "*" || rules[len(rules)-1] != "**/target" {
			t.Errorf("%s.dockerignore is not an allow-list from * that ends with **/target:\n%s",
				path, strings.Join(rules, "\n"))
		}

		contexts[path] = rules
	}

	agents := contexts[rustAgentDockerfiles[0]]

	for _, path := range rustAgentDockerfiles[1:] {
		if !slices.Equal(agents, contexts[path]) {
			t.Errorf("%s.dockerignore differs from %s.dockerignore:\n%s\n\nversus:\n%s",
				path, rustAgentDockerfiles[0], strings.Join(contexts[path], "\n"),
				strings.Join(agents, "\n"))
		}
	}

	controller := contexts[rustControllerDockerfile]

	var extras, shared []string

	for _, rule := range controller {
		if slices.Contains(rustControllerContextExtras, rule) {
			extras = append(extras, rule)
		} else {
			shared = append(shared, rule)
		}
	}

	if !slices.Equal(shared, agents) {
		t.Errorf("%s.dockerignore, without its own rules, differs from %s.dockerignore:\n%s\n\n"+
			"versus:\n%s", rustControllerDockerfile, rustAgentDockerfiles[0],
			strings.Join(shared, "\n"), strings.Join(agents, "\n"))
	}

	if !slices.Equal(extras, rustControllerContextExtras) {
		t.Errorf("%s.dockerignore adds %v to the agents' context, want exactly %v, in that order",
			rustControllerDockerfile, extras, rustControllerContextExtras)
	}
}

// workspaceMembers reads the [workspace] members of the root Cargo.toml.
var workspaceMembers = regexp.MustCompile(`(?s)\nmembers\s*=\s*\[(.*?)\]`)

// workspaceMember is one quoted entry of the members list.
var workspaceMember = regexp.MustCompile(`"([^"]+)"`)

// TestRustContextsKeepEveryWorkspaceMember: cargo reads every workspace member's manifest even to
// build one binary, so a member an allow-list context does not re-include fails that image's build
// alone, which no host build or test sees (contract/ went missing so, finding 207). Each Rust
// context re-includes every member, by its own directory or one above it.
func TestRustContextsKeepEveryWorkspaceMember(t *testing.T) {
	t.Parallel()

	list := workspaceMembers.FindStringSubmatch(readFile(t, "../../Cargo.toml"))
	if list == nil {
		t.Fatal("../../Cargo.toml has no [workspace] members list")
	}

	members := workspaceMember.FindAllStringSubmatch(list[1], -1)
	if len(members) == 0 {
		t.Fatal("../../Cargo.toml lists no workspace member")
	}

	for _, path := range rustDockerfiles {
		rules := ignoreRules(readFile(t, path+".dockerignore"))

		for _, member := range members {
			kept, err := reincluded(rules, member[1])
			if err != nil {
				t.Fatalf("%s.dockerignore: %v", path, err)
			}

			if !kept {
				t.Errorf(
					"%s.dockerignore does not re-include the workspace member %s",
					path,
					member[1],
				)
			}
		}
	}
}

// errUnsupportedRule: a rule with a character class or an escape, which ignoreRule does not
// read; the test fails rather than guess what BuildKit would send.
var errUnsupportedRule = errors.New("unsupported .dockerignore rule")

// globTokens turns a quoted pattern's wildcards into expressions, ** before *: at each position
// the replacer tries its pairs in order.
var globTokens = strings.NewReplacer(
	`\*\*/`, "(.*/)?",
	`\*\*`, ".*",
	`\*`, "[^/]*",
	`\?`, "[^/]",
)

// memberProbes are the files of a member the build needs: its manifest and its sources.
var memberProbes = []string{"Cargo.toml", "src/lib.rs"}

// reincluded reports whether every probe file of member reaches the build context. The rules are
// read as BuildKit reads them: in order, the last matching rule deciding, a rule matching a file
// or any directory above it, and a ! rule re-including what an earlier rule excluded.
func reincluded(rules []string, member string) (bool, error) {
	for _, probe := range memberProbes {
		kept, err := sentToTheContext(rules, member+"/"+probe)
		if err != nil || !kept {
			return false, err
		}
	}

	return true, nil
}

// sentToTheContext reports whether file is in the context the rules leave: a path no rule
// matches is sent, and otherwise the last matching rule decides.
func sentToTheContext(rules []string, file string) (bool, error) {
	kept := true

	for _, rule := range rules {
		pattern, negated := strings.CutPrefix(rule, "!")

		matcher, err := ignoreRule(pattern)
		if err != nil {
			return false, fmt.Errorf("%q: %w", rule, err)
		}

		if matcher.MatchString(file) {
			kept = negated
		}
	}

	return kept, nil
}

// ignoreRule compiles a .dockerignore pattern as moby/patternmatcher does for the forms these
// files use: ** spans any number of path elements, * and ? stay within one, and a pattern
// matching a directory matches everything below it.
func ignoreRule(pattern string) (*regexp.Regexp, error) {
	pattern = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(pattern)), "/")
	if strings.ContainsAny(pattern, "[\\") {
		return nil, errUnsupportedRule
	}

	expr := "^" + globTokens.Replace(regexp.QuoteMeta(pattern)) + "(/.*)?$"

	matcher, err := regexp.Compile(expr)
	if err != nil {
		return nil, fmt.Errorf("compile %q: %w", expr, err)
	}

	return matcher, nil
}

// TestReincludedReadsTheRulesInOrder: the member check is only as good as its reading of the
// rules, so a later rule excluding the member again, or excluding its sources, must fail it.
func TestReincludedReadsTheRulesInOrder(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		rules  []string
		member string
		want   bool
	}{
		{"a directory above it", []string{"*", "!crates/**"}, "crates/runhold-agent", true},
		{"the member itself", []string{"*", "!meta/**"}, "meta", true},
		{"never re-included", []string{"*", "!crates/**"}, "testenv", false},
		{
			"excluded again later",
			[]string{"*", "!crates/**", "crates/runhold-agent"},
			"crates/runhold-agent", false,
		},
		{
			"its sources excluded later",
			[]string{"*", "!crates/**", "**/src"},
			"crates/runhold-agent", false,
		},
		{
			"re-included after that",
			[]string{"*", "!crates/**", "crates/*", "!crates/runhold-agent/**"},
			"crates/runhold-agent", true,
		},
		{
			"an unrelated later rule",
			[]string{"*", "!crates/**", "**/target", "web/dist"},
			"crates/runhold-agent", true,
		},
		{"a lookalike directory", []string{"*", "!crates/runhold/**"}, "crates/runhold-agent", false},
	} {
		got, err := reincluded(tc.rules, tc.member)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}

		if got != tc.want {
			t.Errorf("%s: reincluded(%q, %q) = %v, want %v", tc.name, tc.rules, tc.member, got,
				tc.want)
		}
	}

	_, err := reincluded([]string{"[ab]"}, "crates/x")
	if !errors.Is(err, errUnsupportedRule) {
		t.Errorf("a character class: err = %v, want errUnsupportedRule", err)
	}
}

// rustControllerDataCopy is the one line the Rust controller's base stage writes differently from
// the Go runtime stage: the empty state directory comes from the data stage, which compiles
// nothing, so the prebuilt target never runs the build stage.
var rustControllerDataCopy = map[string]string{
	"COPY --from=build --chown=65532:65532 /out/data /data": "COPY --from=data " +
		"--chown=65532:65532 /out/data /data",
}

// TestRustControllerKeepsTheGoConventions: the Rust controller image replaces the Go one at the
// cutover, and a deployment must not notice. Both its targets run the Go controller's runtime
// stage instruction for instruction (the user, the state directory and its ownership, the database
// path, the volume, the labels and the entrypoint), only the binary's source and the state
// directory's source stage differing (assertRustShipsTheGoRuntime), and it builds the SPA with the
// Go file's own web stage, so both images embed the same UI from the same tree. The base image is
// compared too: both controllers run on one base.
func TestRustControllerKeepsTheGoConventions(t *testing.T) {
	t.Parallel()

	if goBase, rustBase := runtimeFrom(t, controllerDockerfile),
		runtimeFrom(t, rustControllerDockerfile); goBase != rustBase {
		t.Errorf("%s runs on %q, %s on %q", rustControllerDockerfile, rustBase,
			controllerDockerfile, goBase)
	}

	assertRustShipsTheGoRuntime(t, controllerDockerfile, rustControllerDockerfile,
		rustControllerDataCopy)

	goWeb := namedStageLines(t, controllerDockerfile, "web")
	rustWeb := namedStageLines(t, rustControllerDockerfile, "web")

	if len(goWeb) == 0 || strings.Join(goWeb, "\n") != strings.Join(rustWeb, "\n") {
		t.Errorf("the web stages differ.\n\n%s:\n%s\n\n%s:\n%s",
			controllerDockerfile, strings.Join(goWeb, "\n"), rustControllerDockerfile,
			strings.Join(rustWeb, "\n"))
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
