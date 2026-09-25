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

// Package sdkboundary_test pins the depguard rule that keeps the Docker SDK behind
// internal/dockerclient. A deny entry that stops matching fails nothing on its own: the linter just
// goes quiet. So this test reads the rule out of .golangci.yaml and checks it against every path the
// SDK is published under, whichever module the repository happens to use today.
package sdkboundary_test

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const ruleName = "docker-sdk-boundary"

// sdkPrefixes are the module trees the Docker SDK is published under: the monorepo it lived in up
// to v28, and the split client and api modules (plus the daemon's own v2 module) from v29 on.
var sdkPrefixes = []string{"github.com/docker/docker", "github.com/moby/moby"}

// knownSDKPaths are packages that exist under those trees. A deny list that misses any of them
// lets a production file reach the engine without going through internal/dockerclient.
var knownSDKPaths = []string{
	"github.com/docker/docker/client",
	"github.com/docker/docker/api/types",
	"github.com/docker/docker/api/types/container",
	"github.com/docker/docker/api/types/filters",
	"github.com/docker/docker/api/types/swarm",
	"github.com/docker/docker/pkg/stdcopy",
	"github.com/moby/moby/client",
	"github.com/moby/moby/client/pkg/versions",
	"github.com/moby/moby/api/types",
	"github.com/moby/moby/api/types/container",
	"github.com/moby/moby/api/types/events",
	"github.com/moby/moby/api/types/swarm",
	"github.com/moby/moby/api/pkg/stdcopy",
	"github.com/moby/moby/v2/daemon",
}

// neighbors share a leading string with the SDK trees but are not the SDK. Denying them would make
// the rule an obstacle rather than a boundary, and would be the first sign of a prefix without its
// trailing slash.
var neighbors = []string{
	"github.com/docker/docker-credential-helpers/client",
	"github.com/docker/go-connections/nat",
	"github.com/docker/go-units",
	"github.com/moby/sys/atomicwriter",
	"github.com/moby/sys/sequential",
	"github.com/moby/term",
	"github.com/moby/docker-image-spec/specs-go/v1",
}

// allowedTrees are the only places a Docker SDK import may live: the production boundary, the
// read-only collector, and the two test harnesses.
var allowedTrees = []string{
	"!**/internal/dockerclient/**.go",
	"!**/internal/agent/collector/**.go",
	"!**/internal/testenv/**.go",
	"!**/test/integration/**.go",
}

type depguardRule struct {
	Files []string `yaml:"files"`
	Deny  []struct {
		Pkg  string `yaml:"pkg"`
		Desc string `yaml:"desc"`
	} `yaml:"deny"`
}

type golangciConfig struct {
	Linters struct {
		Settings struct {
			Depguard struct {
				Rules map[string]yaml.Node `yaml:"rules"`
			} `yaml:"depguard"`
		} `yaml:"settings"`
	} `yaml:"linters"`
}

// ruleKeys are the only settings the boundary rule may carry. depguard also reads allow and
// list-mode, and either one can exempt part of an SDK tree without touching the deny list: in the
// default mode a longer allow entry beats a shorter deny entry. A key outside this set fails the
// test instead of being dropped by the decoder.
var ruleKeys = []string{"deny", "files"}

// TestBoundaryRuleHasNoEscapeHatch pins that the rule carries only what the other tests check.
func TestBoundaryRuleHasNoEscapeHatch(t *testing.T) {
	t.Parallel()

	node := loadRuleNode(t)

	var settings map[string]any

	err := node.Decode(&settings)
	if err != nil {
		t.Fatalf("decode depguard rule %q: %v", ruleName, err)
	}

	for key := range settings {
		if !slices.Contains(ruleKeys, key) {
			t.Errorf(
				"depguard rule %q sets %q: only %v are checked here, so it could weaken the boundary unseen",
				ruleName,
				key,
				ruleKeys,
			)
		}
	}
}

// TestBoundaryRuleExists pins the rule itself: gone, or emptied, and the boundary is gone with it.
func TestBoundaryRuleExists(t *testing.T) {
	t.Parallel()

	rule := loadRule(t)

	if len(denied(rule)) == 0 {
		t.Fatalf("depguard rule %q has an empty deny list", ruleName)
	}

	for _, entry := range rule.Deny {
		if strings.TrimSpace(entry.Desc) == "" {
			t.Errorf(
				"deny entry %q has no desc: the lint message is the only pointer to dockerclient",
				entry.Pkg,
			)
		}
	}
}

// TestBoundaryDeniesEverySDKPath checks the deny list against every path the SDK can be imported
// under: the known packages, every go.mod require in either tree, and every import this repository
// actually makes from either tree.
func TestBoundaryDeniesEverySDKPath(t *testing.T) {
	t.Parallel()

	deny := denied(loadRule(t))

	paths := slices.Clone(knownSDKPaths)
	paths = append(paths, sdkRequires(t)...)
	paths = append(paths, sdkImports(t)...)

	for _, path := range paths {
		if !isDenied(path, deny) {
			t.Errorf(
				"%s is Docker SDK but depguard rule %q does not deny it (deny list: %v)",
				path,
				ruleName,
				deny,
			)
		}
	}
}

// TestBoundarySparesNeighbors checks the other direction: a prefix that is too short denies
// modules that only happen to be spelled like the SDK.
func TestBoundarySparesNeighbors(t *testing.T) {
	t.Parallel()

	deny := denied(loadRule(t))

	for _, path := range neighbors {
		if isDenied(path, deny) {
			t.Errorf(
				"%s is not Docker SDK but depguard rule %q denies it (deny list: %v)",
				path,
				ruleName,
				deny,
			)
		}
	}
}

// TestBoundaryAllowsExactlyTheFourTrees pins the exemptions: one more tree is one more place the
// SDK can be called from without review against the IaC-safety invariant.
func TestBoundaryAllowsExactlyTheFourTrees(t *testing.T) {
	t.Parallel()

	got := slices.Clone(loadRule(t).Files)
	want := slices.Clone(allowedTrees)

	sort.Strings(got)
	sort.Strings(want)

	if !slices.Equal(got, want) {
		t.Errorf("depguard rule %q exempts %v, want exactly %v", ruleName, got, want)
	}
}

// isDenied reports whether depguard v2.2.1 would deny path under the given deny list. It mirrors
// strInPrefixList in depguard's settings.go: the list is sorted, the one entry that would sort
// immediately before path is the only candidate, and a trailing $ asks for an exact match rather
// than a prefix. Checking against a copy of the algorithm rather than a plain HasPrefix loop keeps
// a subtlety of the real matcher -- only one candidate is ever tried -- from hiding a gap.
func isDenied(path string, deny []string) bool {
	sorted := slices.Clone(deny)
	sort.Strings(sorted)

	index := sort.Search(len(sorted), func(i int) bool {
		return strings.TrimRight(sorted[i], "$") > path
	}) - 1
	if index < 0 {
		return false
	}

	candidate := sorted[index]
	if exact, ok := strings.CutSuffix(candidate, "$"); ok {
		return path == exact
	}

	// depguard's own next step, not an addition: an entry with neither a dot nor a slash is taken
	// for a standard-library package, which can never prefix an import path that has a dot in it.
	if !strings.ContainsAny(candidate, "./") && strings.ContainsRune(path, '.') {
		return false
	}

	return strings.HasPrefix(path, candidate)
}

// denied returns the rule's deny entries as package prefixes.
func denied(rule depguardRule) []string {
	deny := make([]string, 0, len(rule.Deny))
	for _, entry := range rule.Deny {
		deny = append(deny, entry.Pkg)
	}

	return deny
}

// loadRule reads the boundary rule out of the repository's golangci-lint configuration.
func loadRule(t *testing.T) depguardRule {
	t.Helper()

	node := loadRuleNode(t)

	var rule depguardRule

	err := node.Decode(&rule)
	if err != nil {
		t.Fatalf("decode depguard rule %q: %v", ruleName, err)
	}

	return rule
}

// loadRuleNode returns the boundary rule's undecoded YAML, so a caller can see every key it sets.
func loadRuleNode(t *testing.T) yaml.Node {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(repoRoot(t), ".golangci.yaml"))
	if err != nil {
		t.Fatalf("read .golangci.yaml: %v", err)
	}

	var config golangciConfig

	err = yaml.Unmarshal(data, &config)
	if err != nil {
		t.Fatalf("parse .golangci.yaml: %v", err)
	}

	node, ok := config.Linters.Settings.Depguard.Rules[ruleName]
	if !ok {
		t.Fatalf("depguard rule %q is missing from .golangci.yaml", ruleName)
	}

	return node
}

// sdkRequires returns a package path inside every go.mod require that belongs to either SDK tree.
// A module root is not always a package (github.com/docker/docker has no Go files at its root), so
// the check is made on a path inside the module -- what an import of it would look like -- and on
// the root itself when the root is below the tree's own prefix, as github.com/moby/moby/client is.
func sdkRequires(t *testing.T) []string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(repoRoot(t), "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}

	var paths []string

	for _, module := range requiredModules(string(data)) {
		for _, prefix := range sdkPrefixes {
			if module != prefix && !strings.HasPrefix(module, prefix+"/") {
				continue
			}

			paths = append(paths, module+"/client")
			if module != prefix {
				paths = append(paths, module)
			}
		}
	}

	return paths
}

// requiredModules returns the module paths named in go.mod's require directives, in either the
// single-line or the block form.
func requiredModules(goMod string) []string {
	var modules []string

	inBlock := false

	for line := range strings.SplitSeq(goMod, "\n") {
		line = strings.TrimSpace(line)

		switch {
		case line == "require (":
			inBlock = true
		case inBlock && line == ")":
			inBlock = false
		case inBlock && line != "" && !strings.HasPrefix(line, "//"):
			modules = append(modules, strings.Fields(line)[0])
		case strings.HasPrefix(line, "require "):
			modules = append(modules, strings.Fields(line)[1])
		}
	}

	return modules
}

// sdkImports returns every import path under either SDK tree that a Go file in this repository
// makes, whatever its build tags.
func sdkImports(t *testing.T) []string {
	t.Helper()

	root := repoRoot(t)
	seen := map[string]bool{}

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		if entry.IsDir() {
			name := entry.Name()
			if path != root &&
				(strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor") {
				return filepath.SkipDir
			}

			return nil
		}

		if !strings.HasSuffix(path, ".go") {
			return nil
		}

		file, parseErr := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if parseErr != nil {
			return fmt.Errorf("parse %s: %w", path, parseErr)
		}

		for _, spec := range file.Imports {
			importPath, unquoteErr := strconv.Unquote(spec.Path.Value)
			if unquoteErr != nil {
				return fmt.Errorf("unquote an import in %s: %w", path, unquoteErr)
			}

			for _, prefix := range sdkPrefixes {
				if strings.HasPrefix(importPath, prefix+"/") {
					seen[importPath] = true
				}
			}
		}

		return nil
	})
	if err != nil {
		t.Fatalf("scan the repository's imports: %v", err)
	}

	imports := make([]string, 0, len(seen))
	for path := range seen {
		imports = append(imports, path)
	}

	sort.Strings(imports)

	return imports
}

// repoRoot is the repository this test lives in.
func repoRoot(t *testing.T) string {
	t.Helper()

	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve the repository root: %v", err)
	}

	return root
}
