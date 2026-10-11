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
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/leinardi/runhold/test/internal/toolgate"
)

// vacuousFlags turn a gate with nothing to check, or a failing one, into a pass. None of these may
// appear where gates are defined, unless vacuousAllowed names the exact line and says why.
var vacuousFlags = []struct {
	name    string
	pattern *regexp.Regexp
}{
	{"--passWithNoTests", regexp.MustCompile(`--pass-?[Ww]ith-?[Nn]o-?[Tt]ests`)},
	{"--no-error-on-unmatched-pattern", regexp.MustCompile(`--no-error-on-unmatched-pattern`)},
	{"|| true", regexp.MustCompile(`\|\|\s*(true\b|:(\s|;|$)|exit\s+0\b)`)},
	{"make's - recipe prefix", regexp.MustCompile(`^\t[@+]*-`)},
	{".IGNORE", regexp.MustCompile(`^\.IGNORE\b`)},
	{
		"make --ignore-errors",
		regexp.MustCompile(`\$\(MAKE\).*\s(-[a-zA-Z]*i[a-zA-Z]*|--ignore-errors)\b`),
	},
	{"continue-on-error", regexp.MustCompile(`continue-on-error`)},
	{
		"if: false",
		regexp.MustCompile(`\bif:\s*(["']?false["']?\s*$|["']?\$\{\{\s*false\s*\}\}["']?)`),
	},
}

// vacuousAllowance is one line that carries a flag on purpose: the file, the flag, the line's
// exact trimmed text, and why it gates nothing.
type vacuousAllowance struct {
	file   string
	flag   string
	line   string
	reason string
}

// vacuousAllowed is the closed list of deliberate uses. Each entry must still match a line, so a
// rewritten line drops out of the list instead of leaving an allowance nothing uses.
var vacuousAllowed = []vacuousAllowance{
	{
		file:   ".mk/docker-run.mk",
		flag:   "make's - recipe prefix",
		line:   "-@docker rm -f -v runhold-dev-agent runhold-dev-controller >/dev/null 2>&1",
		reason: "docker-run-clean removes what may not exist; absence is the goal, not an error",
	},
	{
		file:   ".mk/docker-run.mk",
		flag:   "make's - recipe prefix",
		line:   "-@docker network rm runhold-dev >/dev/null 2>&1",
		reason: "docker-run-clean removes what may not exist; absence is the goal, not an error",
	},
	{
		file:   ".github/workflows/release.yaml",
		flag:   "|| true",
		line:   `{ grep -E "$RELEASE_TAG_REGEX" || true; } | sort -V | tail -n1`,
		reason: "grep exits 1 when no tag matches, which is the no-release-yet answer",
	},
	{
		file:   ".github/workflows/release.yaml",
		flag:   "|| true",
		line:   `git tag --points-at HEAD | { grep -E "$RELEASE_TAG_REGEX" || true; } | grep -qxF "$1"`,
		reason: "grep exits 1 when no tag matches; the grep -q after it decides",
	},
	{
		file:   ".github/workflows/release.yaml",
		flag:   "|| true",
		line:   `PREVIOUS=$({ git tag --merged "HEAD^" 2>/dev/null || true; } | highest_release)`,
		reason: "the first commit has no HEAD^, and then there is no previous release",
	},
	{
		file:   ".github/workflows/release.yaml",
		flag:   "|| true",
		line:   `| { grep -E "$RELEASE_TAG_REGEX" || true; } \`,
		reason: "grep exits 1 when no tag matches, which is the no-release-yet answer",
	},
}

// TestNoVacuousFlags scans the files that define gates: the make fragments, the web scripts, the
// pre-commit configuration and every YAML file under .github, the workflows included.
func TestNoVacuousFlags(t *testing.T) {
	t.Parallel()

	root := toolgate.RepoRoot(t)

	fragments := vacuousGlob(t, root, ".mk", ".mk")
	if len(fragments) == 0 {
		t.Fatal("no make fragments found under .mk/; the scan would check nothing")
	}

	workflows := pinsGitHubYAML(t)

	files := make([]string, 0, 3+len(fragments)+len(workflows))
	files = append(files, "Makefile", "web/package.json", ".pre-commit-config.yaml")
	files = append(files, fragments...)
	files = append(files, workflows...)

	used := make([]bool, len(vacuousAllowed))

	for _, rel := range files {
		for _, hit := range vacuousHits(pinsReadFile(t, rel)) {
			if index := vacuousAllowedIndex(rel, hit); index >= 0 {
				used[index] = true

				continue
			}

			t.Errorf("%s:%d: %s: %s", rel, hit.number, hit.flag, hit.line)
		}
	}

	for index, allowance := range vacuousAllowed {
		if !used[index] {
			t.Errorf("the allowance for %s (%s: %s) matches no line; remove it",
				allowance.file, allowance.flag, allowance.line)
		}
	}
}

// TestVacuousFlagsAreRecognized is the negative control: each flag, written as a gate would carry
// it, is found, and an allowance covers its own line only.
func TestVacuousFlagsAreRecognized(t *testing.T) {
	t.Parallel()

	for _, sample := range []string{
		`"test": "vitest run --passWithNoTests"`,
		`"lint": "eslint src --no-error-on-unmatched-pattern"`,
		"\tnpm --prefix web run lint || true",
		"\tgo vet ./... ||:",
		"\tgo vet ./... || exit 0",
		"\t-npm --prefix web run lint",
		"\t@-go vet ./...",
		".IGNORE: verify-web",
		"\t$(MAKE) -i go-test",
		"\t$(MAKE) --ignore-errors go-test",
		"        continue-on-error: true",
		"    if: false",
		"    if: ${{ false }}",
		"    if: 'false'",
		"    if: \"${{ false }}\"",
	} {
		if len(vacuousHits(sample)) == 0 {
			t.Errorf("no vacuous flag found in %q", sample)
		}
	}

	for _, hit := range vacuousHits("\t-@docker rm -f -v runhold-dev-agent >/dev/null 2>&1\n") {
		if vacuousAllowedIndex(".mk/docker-run.mk", hit) >= 0 {
			t.Errorf("an allowance covers a line it does not name: %s", hit.line)
		}
	}

	allowed := vacuousAllowed[0]
	for _, hit := range vacuousHits("\t" + allowed.line + "\n") {
		if vacuousAllowedIndex(".mk/clean.mk", hit) >= 0 {
			t.Errorf("an allowance covers its line in another file: %s", hit.line)
		}
	}
}

// vacuousHit is one flag found on one line.
type vacuousHit struct {
	number int
	flag   string
	line   string
}

func vacuousHits(content string) []vacuousHit {
	var hits []vacuousHit

	for index, line := range strings.Split(content, "\n") {
		for _, flag := range vacuousFlags {
			if flag.pattern.MatchString(line) {
				hits = append(hits, vacuousHit{index + 1, flag.name, strings.TrimSpace(line)})
			}
		}
	}

	return hits
}

// vacuousAllowedIndex returns the index of the allowance covering the hit, or -1.
func vacuousAllowedIndex(file string, hit vacuousHit) int {
	for index, allowance := range vacuousAllowed {
		if allowance.file == file && allowance.flag == hit.flag && allowance.line == hit.line {
			return index
		}
	}

	return -1
}

// vacuousGlob lists the files directly in dir (relative to root) with the suffix, as
// slash-separated paths relative to root.
func vacuousGlob(t *testing.T, root, dir, suffix string) []string {
	t.Helper()

	entries, err := os.ReadDir(filepath.Join(root, dir))
	if err != nil {
		t.Fatalf("list %s: %v", dir, err)
	}

	var files []string

	for _, entry := range entries {
		if entry.Type()&fs.ModeType == 0 && strings.HasSuffix(entry.Name(), suffix) {
			files = append(files, dir+"/"+entry.Name())
		}
	}

	return files
}
