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
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// auditDepsSnippet is the makefile snippet that defines the dependency audit.
const auditDepsSnippet = ".mk/audit-deps.mk"

// TestGovulncheckIsPinned pins that the scanner is fetched at a fixed version. An unpinned
// go run @latest would make two runs of the same commit mean different things, and would fetch
// whatever the proxy serves on the day a release is cut.
func TestGovulncheckIsPinned(t *testing.T) {
	t.Parallel()

	snippet := readRepoFile(t, auditDepsSnippet)

	pin := regexp.MustCompile(`GOVULNCHECK_VERSION \?= (v\d+\.\d+\.\d+)`).
		FindStringSubmatch(snippet)
	if pin == nil {
		t.Fatalf("%s does not pin GOVULNCHECK_VERSION to an exact version:\n%s",
			auditDepsSnippet, snippet)
	}

	if strings.Contains(snippet, "govulncheck@latest") {
		t.Errorf("%s runs govulncheck@latest somewhere despite pinning %s",
			auditDepsSnippet, pin[1])
	}

	if !strings.Contains(snippet, "golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)") {
		t.Errorf("%s does not run govulncheck at the pinned version:\n%s",
			auditDepsSnippet, snippet)
	}
}

// auditDepsTools are the steps a job needs before it runs make audit-deps, whose recipe runs
// govulncheck (Go), npm audit (Node) and cargo deny (the Rust toolchain and cargo-deny): each a
// uses: prefix or a run: fragment, and what it sets up.
var auditDepsTools = []struct {
	what, uses, run string
}{
	{what: "Go", uses: "actions/setup-go@"},
	{what: "Node", uses: "actions/setup-node@"},
	{what: "Rust", run: "rustup toolchain install"},
	{what: "cargo-deny", uses: "leinardi/gh-composite-actions/setup-cargo-deny@"},
}

// TestAuditDepsJobsSetUpTheirTools: every workflow job that runs make audit-deps sets up every
// tool the target runs, so a job cannot fail on a missing scanner, or pass because a hook-only
// install happened to be on the runner.
func TestAuditDepsJobsSetUpTheirTools(t *testing.T) {
	t.Parallel()

	audited := 0

	for _, file := range pinsGitHubYAML(t) {
		jobs, problems := auditDepsJobProblems(t, file, pinsReadFile(t, file))
		audited += jobs

		for _, problem := range problems {
			t.Error(problem)
		}
	}

	// ci.yaml's audit, release.yaml's audit and scheduled-scan.yaml's dependencies.
	if audited < 3 {
		t.Errorf(
			"only %d workflow jobs run make audit-deps; the check would read too little",
			audited,
		)
	}
}

// TestAuditDepsJobRule is the negative control: a job with only Go and Node set up is missing
// Rust and cargo-deny, and one with everything is not.
func TestAuditDepsJobRule(t *testing.T) {
	t.Parallel()

	const sha = "@0123456789abcdef0123456789abcdef01234567"

	jobs, problems := auditDepsJobProblems(t, "sample.yaml", `jobs:
  partial:
    steps:
      - uses: actions/setup-go`+sha+`
      - uses: actions/setup-node`+sha+`
      - run: make audit-deps
  complete:
    steps:
      - uses: actions/setup-go`+sha+`
      - uses: actions/setup-node`+sha+`
      - run: rustup toolchain install --no-self-update
      - uses: leinardi/gh-composite-actions/setup-cargo-deny`+sha+`
      - run: make audit-deps
  unrelated:
    steps:
      - run: make go-build
`)
	if jobs != 2 || len(problems) != 2 {
		t.Errorf("want 2 audit jobs and 2 problems (partial: Rust, cargo-deny), got %d and %q",
			jobs, problems)
	}
}

// auditDepsStep is the part of a workflow step the audit-job check reads.
type auditDepsStep struct {
	Uses string `yaml:"uses"`
	Run  string `yaml:"run"`
}

// auditDepsJobProblems returns how many jobs of the workflow content run make audit-deps, and a
// problem for each tool such a job does not set up.
func auditDepsJobProblems(t *testing.T, file, content string) (audited int, problems []string) {
	t.Helper()

	var workflow struct {
		Jobs map[string]struct {
			Steps []auditDepsStep `yaml:"steps"`
		} `yaml:"jobs"`
	}

	err := yaml.Unmarshal([]byte(content), &workflow)
	if err != nil {
		t.Fatalf("parse %s: %v", file, err)
	}

	for name, job := range workflow.Jobs {
		if !slices.ContainsFunc(job.Steps, func(step auditDepsStep) bool {
			return strings.Contains(step.Run, "make audit-deps")
		}) {
			continue
		}

		audited++

		for _, tool := range auditDepsTools {
			if !slices.ContainsFunc(job.Steps, func(step auditDepsStep) bool {
				return (tool.uses != "" && strings.HasPrefix(step.Uses, tool.uses)) ||
					(tool.run != "" && strings.Contains(step.Run, tool.run))
			}) {
				problems = append(
					problems,
					fmt.Sprintf(
						"%s: job %s runs make audit-deps without %s",
						file,
						name,
						tool.what,
					),
				)
			}
		}
	}

	return audited, problems
}
