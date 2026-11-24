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

package toolchain_test

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/leinardi/runhold/test/internal/toolgate"
)

// pinSource is one place a version is written: a file and the pattern whose first group is the
// version there. Every match counts.
type pinSource struct {
	file    string
	pattern *regexp.Regexp
}

// pinValue is one version found, and where.
type pinValue struct {
	value string
	file  string
}

// pinsActionStep is one step, in a workflow or a composite action, that uses an action or a
// reusable workflow.
type pinsActionStep struct {
	file string
	// uses is the uses: value as written; action is it without the @ref.
	uses   string
	action string
	with   map[string]string
}

const (
	pinsSetupNode       = "actions/setup-node"
	pinsSetupGo         = "actions/setup-go"
	pinsGolangciLint    = "golangci/golangci-lint-action"
	pinsSetupShellCheck = "leinardi/gh-composite-actions/setup-shellcheck"
	pinsReleaseYAML     = ".github/workflows/release.yaml"
	// pinsNodeLineRef is how the release workflow writes its Node line into a step.
	pinsNodeLineRef = "${{ env.NODE_LINE }}"
)

var (
	pinsGolangLine = regexp.MustCompile(`dhi\.io/golang:(\d+\.\d+)-`)
	pinsNodeImage  = regexp.MustCompile(`dhi\.io/node:(\d+)-`)
	pinsNodeMajor  = regexp.MustCompile(`^\d+$`)
	pinsExactTag   = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)
	pinsCommitSHA  = regexp.MustCompile(`^[^@\s]+@[0-9a-f]{40}$`)
	pinsDockerfile = []string{
		"deployments/docker/controller.Dockerfile",
		"deployments/docker/agent.Dockerfile",
		"deployments/docker/agent-compose.Dockerfile",
	}
)

// TestGoLineIsOneValue: .go-version, the go directive and the Go builder of every Dockerfile name
// the same Go line, so an image cannot build with a different Go than CI tests with; every setup-go
// step reads .go-version rather than writing a version. A release recovery switches to the patch
// the tag records with toolchain-recover, not with a second setup-go.
func TestGoLineIsOneValue(t *testing.T) {
	t.Parallel()

	sources := make([]pinSource, 0, 2+len(pinsDockerfile))
	sources = append(sources,
		pinSource{file: ".go-version", pattern: regexp.MustCompile(`^(\d+\.\d+)\s*$`)},
		pinSource{file: "go.mod", pattern: regexp.MustCompile(`(?m)^go (\d+\.\d+)(?:\.\d+)?$`)},
	)

	for _, file := range pinsDockerfile {
		sources = append(sources, pinSource{file: file, pattern: pinsGolangLine})
	}

	pinsExpectOneValue(t, "Go line", sources, nil)

	_, problems := pinsActionValues(pinsGitHubActionSteps(t), "")
	for _, problem := range problems[pinsSetupGo] {
		t.Error(problem)
	}
}

// TestNodeLineIsOneValue: the Node major is one value everywhere it is written: the controller's
// web stage, the Node types, the release workflow's NODE_LINE and every setup-node step, which
// must write it as a literal major (or, in the release workflow, as NODE_LINE). Dependabot's caps
// on the node image and on the Node types sit one line above it.
func TestNodeLineIsOneValue(t *testing.T) {
	t.Parallel()

	nodeLine := regexp.MustCompile(`(?m)^\s*NODE_LINE:\s*"?(\d+)"?\s*$`).
		FindStringSubmatch(pinsReadFile(t, pinsReleaseYAML))
	if nodeLine == nil {
		t.Fatalf("%s sets no NODE_LINE", pinsReleaseYAML)
	}

	values, problems := pinsActionValues(pinsGitHubActionSteps(t), nodeLine[1])
	for _, problem := range problems[pinsSetupNode] {
		t.Error(problem)
	}

	pinsExpectOneValue(t, "Node line", []pinSource{
		{file: "deployments/docker/controller.Dockerfile", pattern: pinsNodeImage},
		{file: "deployments/docker/rust/controller.Dockerfile", pattern: pinsNodeImage},
		{
			file:    "web/package.json",
			pattern: regexp.MustCompile(`"@types/node":\s*"[\^~]?(\d+)\.`),
		},
		{file: pinsReleaseYAML, pattern: regexp.MustCompile(`(?m)^\s*NODE_LINE:\s*"?(\d+)"?\s*$`)},
	}, values[pinsSetupNode])

	major, err := strconv.Atoi(nodeLine[1])
	if err != nil {
		t.Fatalf("NODE_LINE %q: %v", nodeLine[1], err)
	}

	dependabot := pinsReadFile(t, ".github/dependabot.yml")

	for _, name := range []string{"node", "@types/node"} {
		capped := regexp.MustCompile(`dependency-name: "` + regexp.QuoteMeta(name) +
			`"\s+versions: \[">= (\d+)"\]`).FindStringSubmatch(dependabot)
		if capped == nil {
			t.Errorf(
				".github/dependabot.yml does not cap %s, so it can move off the Node line",
				name,
			)

			continue
		}

		if want := strconv.Itoa(major + 1); capped[1] != want {
			t.Errorf("Dependabot caps %s at >= %s, want >= %s (one above the Node line %s)",
				name, capped[1], want, nodeLine[1])
		}
	}
}

// TestGolangciLintIsOneVersion: every golangci-lint-action step, and the binary make meta-tests
// installs, is the golangci-lint the pre-commit hook pins, by an exact version.
func TestGolangciLintIsOneVersion(t *testing.T) {
	t.Parallel()

	values, problems := pinsActionValues(pinsGitHubActionSteps(t), "")
	for _, problem := range problems[pinsGolangciLint] {
		t.Error(problem)
	}

	pinsExpectOneValue(t, "golangci-lint", []pinSource{
		{
			file: ".pre-commit-config.yaml",
			pattern: regexp.MustCompile(
				`repo: https://github\.com/golangci/golangci-lint\s+rev:\s*(v[\d.]+)`,
			),
		},
		{
			file:    ".mk/verify.mk",
			pattern: regexp.MustCompile(`GOLANGCI_LINT_VERSION \?= (v[\d.]+)`),
		},
	}, values[pinsGolangciLint])
}

// TestShellCheckIsOneVersion: droast's ShellCheck bridge runs the shellcheck on PATH, which CI
// installs with setup-shellcheck; every such step must name the release the shellcheck-py hook
// wraps (its rev adds a fourth component for the wrapper), which Dependabot moves. A step without
// a version would take the action's default, which a bump of the action can move.
func TestShellCheckIsOneVersion(t *testing.T) {
	t.Parallel()

	var steps []pinValue

	for _, step := range pinsGitHubActionSteps(t) {
		if step.action != pinsSetupShellCheck {
			continue
		}

		version := step.with["version"]
		if version == "" {
			t.Errorf("%s: setup-shellcheck must name its version", step.file)

			continue
		}

		steps = append(steps, pinValue{version, step.file})
	}

	if len(steps) == 0 {
		t.Fatal("no step under .github uses setup-shellcheck; the check would compare nothing")
	}

	pinsExpectOneValue(t, "ShellCheck", []pinSource{
		{
			file: ".pre-commit-config.yaml",
			pattern: regexp.MustCompile(
				`repo: https://github\.com/shellcheck-py/shellcheck-py\s+rev:\s*(v\d+\.\d+\.\d+)`,
			),
		},
	}, steps)
}

// TestActionsArePinnedBySHA: every action and reusable workflow from another repository is pinned
// by a full commit SHA, which a tag move cannot change under a run; local ones are this commit's.
func TestActionsArePinnedBySHA(t *testing.T) {
	t.Parallel()

	steps := pinsGitHubActionSteps(t)
	if len(steps) == 0 {
		t.Fatal("no step under .github uses an action; the scan would check nothing")
	}

	for _, step := range steps {
		if strings.HasPrefix(step.uses, "./") {
			continue
		}

		if !pinsCommitSHA.MatchString(step.uses) {
			t.Errorf("%s: %q is not pinned by a full commit SHA", step.file, step.uses)
		}
	}
}

// TestActionPinRules is the negative control: pinned steps give their values, and each unpinned
// form is a problem.
func TestActionPinRules(t *testing.T) {
	t.Parallel()

	const sha = "@0123456789abcdef0123456789abcdef01234567"

	steps, err := pinsParseActionSteps("sample.yaml", []byte(`jobs:
  lint:
    steps:
      - uses: actions/setup-node`+sha+` # v7.1.0
        with:
          node-version: "24"
      - uses: actions/setup-go`+sha+` # v7.0.0
        with:
          go-version-file: .go-version
      - uses: golangci/golangci-lint-action`+sha+` # v9.3.0
        with:
          install-only: true
          version: v2.14.0
`))
	if err != nil {
		t.Fatal(err)
	}

	values, problems := pinsActionValues(steps, "")
	if len(problems) != 0 ||
		!slices.Equal(values[pinsSetupNode], []pinValue{{"24", "sample.yaml"}}) ||
		!slices.Equal(values[pinsGolangciLint], []pinValue{{"v2.14.0", "sample.yaml"}}) {
		t.Errorf("pinned steps: %v, %v", values, problems)
	}

	steps, err = pinsParseActionSteps("action.yml", []byte(`runs:
  using: composite
  steps:
    - uses: actions/setup-node`+sha+`
      with:
        node-version: lts/*
    - uses: actions/setup-node`+sha+`
      with:
        node-version: ${{ env.NODE_LINE }}
    - uses: actions/setup-node`+sha+`
    - uses: actions/setup-go`+sha+`
      with:
        go-version: "1.26"
    - uses: actions/setup-go`+sha+`
      with:
        go-version: ${{ steps.tag.outputs.go_version }}
    - uses: actions/setup-go`+sha+`
    - uses: golangci/golangci-lint-action`+sha+`
      with:
        version: latest
`))
	if err != nil {
		t.Fatal(err)
	}

	// NODE_LINE is accepted only in the release workflow.
	values, problems = pinsActionValues(steps, "24")
	if count := len(slices.Concat(slices.Collect(maps.Values(problems))...)); count != 7 ||
		len(values) != 0 {
		t.Errorf("unpinned steps: want 7 problems and no values, got %v and %q", values, problems)
	}

	if pinsCommitSHA.MatchString("actions/checkout@v7") ||
		pinsCommitSHA.MatchString("actions/checkout@0123456") ||
		!pinsCommitSHA.MatchString("actions/checkout"+sha) {
		t.Error("the SHA rule accepts a tag or a short SHA, or refuses a full one")
	}
}

// pinsActionValues applies the pin rules to steps and returns the pinned values by action, and a
// problem by action for every step that breaks a rule. nodeLine is the release workflow's NODE_LINE, which a
// step in that file may write instead of the literal major.
func pinsActionValues(
	steps []pinsActionStep,
	nodeLine string,
) (values map[string][]pinValue, problems map[string][]string) {
	values = map[string][]pinValue{}
	problems = map[string][]string{}

	for _, step := range steps {
		release := step.file == pinsReleaseYAML

		switch step.action {
		case pinsSetupNode:
			version := step.with["node-version"]
			if release && version == pinsNodeLineRef && nodeLine != "" {
				version = nodeLine
			}

			if !pinsNodeMajor.MatchString(version) {
				problems[step.action] = append(problems[step.action], fmt.Sprintf(
					"%s: setup-node must get node-version as a literal Node major, got %q",
					step.file, version))

				continue
			}

			values[pinsSetupNode] = append(values[pinsSetupNode], pinValue{version, step.file})
		case pinsSetupGo:
			if step.with["go-version"] != "" || step.with["go-version-file"] != ".go-version" {
				problems[step.action] = append(problems[step.action], fmt.Sprintf(
					"%s: setup-go must read go-version-file: .go-version, got %v",
					step.file, step.with))
			}
		case pinsGolangciLint:
			version := step.with["version"]
			if !pinsExactTag.MatchString(version) {
				problems[step.action] = append(problems[step.action], fmt.Sprintf(
					"%s: golangci-lint-action must install an exact version, got %q",
					step.file, version))

				continue
			}

			values[pinsGolangciLint] = append(
				values[pinsGolangciLint],
				pinValue{version, step.file},
			)
		}
	}

	return values, problems
}

// pinsGitHubActionSteps parses every YAML file under .github for steps that use an action.
func pinsGitHubActionSteps(t *testing.T) []pinsActionStep {
	t.Helper()

	var steps []pinsActionStep

	for _, file := range pinsGitHubYAML(t) {
		parsed, err := pinsParseActionSteps(file, []byte(pinsReadFile(t, file)))
		if err != nil {
			t.Fatal(err)
		}

		steps = append(steps, parsed...)
	}

	return steps
}

// pinsGitHubYAML lists every YAML file under .github, slash-separated and relative to the
// repository root: the workflows, the composite actions and the Dependabot configuration.
func pinsGitHubYAML(t *testing.T) []string {
	t.Helper()

	root := toolgate.RepoRoot(t)

	var files []string

	err := filepath.WalkDir(
		filepath.Join(root, ".github"),
		func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}

			if entry.IsDir() ||
				(!strings.HasSuffix(path, ".yaml") && !strings.HasSuffix(path, ".yml")) {
				return nil
			}

			rel, err := filepath.Rel(root, path)
			if err != nil {
				return fmt.Errorf("relative path of %s: %w", path, err)
			}

			files = append(files, filepath.ToSlash(rel))

			return nil
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	return files
}

// pinsParseActionSteps finds every mapping with a uses: key anywhere in the document, so job steps,
// reusable workflow calls and composite action steps alike.
func pinsParseActionSteps(file string, content []byte) ([]pinsActionStep, error) {
	var document any

	err := yaml.Unmarshal(content, &document)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", file, err)
	}

	var (
		steps []pinsActionStep
		walk  func(node any)
	)

	walk = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			if uses, ok := value["uses"].(string); ok {
				action, _, _ := strings.Cut(uses, "@")
				step := pinsActionStep{
					file:   file,
					uses:   uses,
					action: action,
					with:   map[string]string{},
				}

				inputs, _ := value["with"].(map[string]any)
				for key, input := range inputs {
					step.with[key] = fmt.Sprint(input)
				}

				steps = append(steps, step)
			}

			for _, child := range value {
				walk(child)
			}
		case []any:
			for _, child := range value {
				walk(child)
			}
		}
	}

	walk(document)

	return steps, nil
}

// pinsExpectOneValue fails unless every source has the pin and all found values, the extra ones
// included, agree.
func pinsExpectOneValue(t *testing.T, what string, sources []pinSource, extra []pinValue) {
	t.Helper()

	found := map[string][]string{}

	for _, value := range extra {
		found[value.value] = append(found[value.value], value.file)
	}

	for _, source := range sources {
		matches := source.pattern.FindAllStringSubmatch(pinsReadFile(t, source.file), -1)
		if len(matches) == 0 {
			t.Errorf("%s: %s does not write it (%s)", what, source.file, source.pattern)
		}

		for _, match := range matches {
			found[match[1]] = append(found[match[1]], source.file)
		}
	}

	if len(found) > 1 {
		values := make([]string, 0, len(found))
		for value, files := range found {
			values = append(values, value+" in "+strings.Join(slices.Compact(files), ", "))
		}

		slices.Sort(values)
		t.Errorf("%s is not one value: %s", what, strings.Join(values, "; "))
	}
}

// pinsReadFile reads a file by its slash-separated path relative to the repository root.
func pinsReadFile(t *testing.T, rel string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(toolgate.RepoRoot(t), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}

	return string(data)
}
