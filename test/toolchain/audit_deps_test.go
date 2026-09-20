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
	"regexp"
	"strings"
	"testing"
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

// makeRecipe returns the recipe lines of one target, so a test can say what a target does rather
// than only what the file mentions somewhere. A target ends at the first line that is neither a
// recipe line nor a comment attached to one -- in practice, the blank line before the next target.
func makeRecipe(t *testing.T, snippet, target string) string {
	t.Helper()

	var recipe []string

	found := false

	for line := range strings.SplitSeq(snippet, "\n") {
		if !found {
			if strings.HasPrefix(line, target+":") {
				found = true
			}

			continue
		}

		if !strings.HasPrefix(line, "\t") {
			break
		}

		recipe = append(recipe, line)
	}

	if !found {
		t.Fatalf("%s defines no %s target:\n%s", auditDepsSnippet, target, snippet)
	}

	return strings.Join(recipe, "\n")
}

// TestAuditDepsCoversBothEcosystems pins that one command scans everything this repository
// depends on. The gitignored scripts root is optional by nature -- it exists only once the
// screenshot tooling has been installed -- so it is checked for rather than assumed.
func TestAuditDepsCoversBothEcosystems(t *testing.T) {
	t.Parallel()

	snippet := readRepoFile(t, auditDepsSnippet)

	if !strings.Contains(snippet, "audit-deps: audit-deps-go audit-deps-web audit-deps-scripts") {
		t.Errorf("%s does not aggregate every ecosystem into one command, so one of them gets "+
			"forgotten:\n%s", auditDepsSnippet, snippet)
	}

	recipes := []struct {
		target string
		want   string
		why    string
	}{
		{
			target: "audit-deps-go",
			want:   "\t$(GO) run $(GOVULNCHECK) ./...",
			why:    "govulncheck has to be run over every package, not over one entry point",
		},
		{
			target: "audit-deps-web",
			want:   "\tnpm --prefix \"$(REPO_ROOT)/web\" audit --audit-level=$(NPM_AUDIT_LEVEL)",
			why:    "the web workspace is audited at the configured level",
		},
		{
			target: "audit-deps-scripts",
			want:   `if [ -f "$(REPO_ROOT)/scripts/package-lock.json" ]`,
			why:    "the local scripts root is audited when installed and skipped when it is not",
		},
	}

	for _, recipe := range recipes {
		body := makeRecipe(t, snippet, recipe.target)
		if !strings.Contains(body, recipe.want) {
			t.Errorf("the %s recipe does not carry %q: %s\n%s",
				recipe.target, recipe.want, recipe.why, body)
		}
	}
}

// TestAuditDepsWebLeavesTheLocalScriptsRootAlone pins the split. The web target is what the commit
// hook runs, and the scripts root is gitignored, machine-local state: an advisory in a developer's
// own screenshot tooling must not refuse a commit that no committed file could fix, nor make the
// same commit pass on one machine and fail on another.
func TestAuditDepsWebLeavesTheLocalScriptsRootAlone(t *testing.T) {
	t.Parallel()

	snippet := readRepoFile(t, auditDepsSnippet)

	body := makeRecipe(t, snippet, "audit-deps-web")
	if strings.Contains(body, "scripts") {
		t.Errorf("audit-deps-web reaches into the local scripts root, so the commit hook that "+
			"runs it gates on untracked state:\n%s", body)
	}
}

// TestAuditDepsHooksFireOnDependencyChanges pins what the commit hooks watch. They are the cheap
// half of this guardrail: they run on a dependency change and on nothing else, which is also why
// they cannot replace the full scan.
func TestAuditDepsHooksFireOnDependencyChanges(t *testing.T) {
	t.Parallel()

	config := readRepoFile(t, ".pre-commit-config.yaml")

	cases := []struct {
		hook  string
		entry string
		files string
	}{
		{
			hook:  "audit-deps-go",
			entry: "entry: make audit-deps-go",
			files: `files: ^go\.(mod|sum)$`,
		},
		{
			hook:  "audit-deps-web",
			entry: "entry: make audit-deps-web",
			files: `files: ^web/package(-lock)?\.json$`,
		},
	}

	for _, testCase := range cases {
		block := hookBlock(t, config, testCase.hook)

		if !strings.Contains(block, testCase.entry) {
			t.Errorf("the %s hook does not run its make target:\n%s", testCase.hook, block)
		}

		if !strings.Contains(block, testCase.files) {
			t.Errorf("the %s hook watches the wrong files, so a dependency change could pass "+
				"unscanned:\n%s", testCase.hook, block)
		}

		// The trigger is the only thing keeping these off every commit: the targets themselves
		// are the full scan. always_run would make the hook eligible whatever changed, and
		// passing filenames would hand make a file list it would take for targets.
		if strings.Contains(block, "always_run") {
			t.Errorf("the %s hook always runs, which puts a full network scan on every "+
				"commit:\n%s", testCase.hook, block)
		}

		if !strings.Contains(block, "pass_filenames: false") {
			t.Errorf("the %s hook passes filenames to make, which would read them as "+
				"targets:\n%s", testCase.hook, block)
		}
	}
}
