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
	"context"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// budgetFile is the committed ceiling and exemption list, at the repository root.
const budgetFile = ".file-budgets"

// TestFileBudgetsHookReadsTheWholeTree pins how the hook is wired. It scans the tree rather than a
// file list, which is the only way an entry for a file the commit deletes can be noticed, and
// pre-commit hands a hook no deleted paths at all.
func TestFileBudgetsHookReadsTheWholeTree(t *testing.T) {
	t.Parallel()

	block := hookBlock(t, readRepoFile(t, ".pre-commit-config.yaml"), "check-file-budgets")

	wants := []struct {
		fragment string
		why      string
	}{
		{
			fragment: "entry: scripts/check-file-budgets.sh",
			why:      "the hook has to run the script that holds the budgets",
		},
		{
			fragment: "pass_filenames: false",
			why:      "the script scans the tree; a file list would be read as arguments",
		},
		{
			fragment: "always_run: true",
			why:      "a commit that only deletes a budgeted file must still reach the hook",
		},
		{
			fragment: "stages: [pre-commit]",
			why:      "always_run makes a hook eligible at commit-msg too, where it means nothing",
		},
	}

	for _, want := range wants {
		if !strings.Contains(block, want.fragment) {
			t.Errorf("the check-file-budgets hook does not carry %q: %s\n%s",
				want.fragment, want.why, block)
		}
	}
}

// TestEslintTakesItsCeilingFromTheBudgetFile pins the single source of truth. Two copies of the
// ceiling, or two copies of the exemption list, drift apart silently: the number nobody edited
// wins in one mechanism and loses in the other, and the file budgets stop meaning anything.
func TestEslintTakesItsCeilingFromTheBudgetFile(t *testing.T) {
	t.Parallel()

	config := readRepoFile(t, "web", "eslint.config.ts")

	if !strings.Contains(config, "'../.file-budgets'") {
		t.Fatalf("eslint.config.ts does not read %s, so the ceiling exists twice:\n%s",
			budgetFile, config)
	}

	if !strings.Contains(config, "max: maxLines") {
		t.Errorf("eslint.config.ts does not take max-lines from the budget file's ceiling")
	}

	if !strings.Contains(config, "...budgetedFiles") {
		t.Errorf("eslint.config.ts does not exempt the budgeted files the budget file lists")
	}

	// Counted the same way on both sides, or a file passes one mechanism and fails the other for
	// reasons nobody can see in its source.
	for _, option := range []string{"skipBlankLines: false", "skipComments: false"} {
		if !strings.Contains(config, option) {
			t.Errorf("eslint.config.ts does not set %q, so it counts lines differently from "+
				"scripts/check-file-budgets.sh", option)
		}
	}
}

// TestEslintEnforcesTheCeiling is the behavioral half: the config could stop applying the rule
// and every string assertion above would still pass. Both extensions are probed, because most of
// the budgeted files are single-file components and a rule that quietly failed to reach a .vue --
// counting only its script block, or not firing on it at all -- would be a ceiling in name only.
//
// The probes are linted through standard input under a filename that never exists on disk. An
// oversized file written into web/src would be seen by anything else reading the tree at that
// moment, the repository's own budget check included, and a killed test run would leave it there.
func TestEslintEnforcesTheCeiling(t *testing.T) {
	t.Parallel()
	requireInstalledESLint(t)

	ceiling := committedCeiling(t)

	for _, probe := range []struct {
		name     string
		filename string
		source   func(lines int) string
	}{
		{name: "typescript", filename: "src/lib/ceiling-probe.ts", source: typescriptOfLength},
		{name: "component", filename: "src/components/CeilingProbe.vue", source: componentOfLength},
	} {
		t.Run(probe.name, func(t *testing.T) {
			t.Parallel()

			output, err := lintSource(t, probe.filename, probe.source(ceiling+1))
			if err == nil {
				t.Fatalf("%d lines passed a ceiling of %d:\n%s", ceiling+1, ceiling, output)
			}

			if !strings.Contains(output, "max-lines") {
				t.Fatalf("the file failed for some reason other than its length:\n%s", output)
			}

			// One line shorter has to pass, or the ceiling is not the number it says it is.
			output, err = lintSource(t, probe.filename, probe.source(ceiling))
			if err != nil {
				t.Fatalf("exactly %d lines failed the ceiling: %v\n%s", ceiling, err, output)
			}
		})
	}
}

// TestEslintExemptsTheBudgetedFiles pins the other side of the same wiring. Each budgeted path is
// linted with source that is over the ceiling, so a run that reported max-lines would mean the
// exemption is no longer being read from the budget file -- and the whole frontend would fail to
// lint, since every budgeted file is over the ceiling today.
func TestEslintExemptsTheBudgetedFiles(t *testing.T) {
	t.Parallel()
	requireInstalledESLint(t)

	ceiling := committedCeiling(t)
	budgeted := budgetedPaths(t)

	if len(budgeted) == 0 {
		t.Skip("no file is budgeted, so there is no exemption to check")
	}

	for _, path := range budgeted {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			source := typescriptOfLength
			if strings.HasSuffix(path, ".vue") {
				source = componentOfLength
			}

			output, _ := lintSource(t, strings.TrimPrefix(path, "web/"), source(ceiling+1))
			if strings.Contains(output, "max-lines") {
				t.Errorf("%s is budgeted but ESLint still holds it to the ceiling:\n%s",
					path, output)
			}
		})
	}
}

// typescriptOfLength returns a lint-clean TypeScript module of exactly the requested line count.
func typescriptOfLength(lines int) string {
	return "export const probe = 1\n" + strings.Repeat("// filler\n", lines-1)
}

// componentOfLength returns a lint-clean single-file component of exactly the requested line
// count. The template holds no text, so the i18n rules have nothing to say about it.
func componentOfLength(lines int) string {
	head := []string{
		"<template>",
		"  <div />",
		"</template>",
		"",
		`<script setup lang="ts">`,
	}
	tail := []string{"</script>"}

	body := strings.Repeat("// filler\n", lines-len(head)-len(tail))

	return strings.Join(head, "\n") + "\n" + body + strings.Join(tail, "\n") + "\n"
}

// committedCeiling returns the ceiling the budget file declares.
func committedCeiling(t *testing.T) int {
	t.Helper()

	found := regexp.MustCompile(`(?m)^#\s*ceiling\s+(\d+)\s*$`).
		FindStringSubmatch(readRepoFile(t, budgetFile))
	if found == nil {
		t.Fatalf("%s declares no ceiling", budgetFile)
	}

	ceiling, err := strconv.Atoi(found[1])
	if err != nil {
		t.Fatalf("the ceiling in %s is not a number: %v", budgetFile, err)
	}

	return ceiling
}

// budgetedPaths returns the repository-relative paths the budget file exempts.
func budgetedPaths(t *testing.T) []string {
	t.Helper()

	var paths []string

	for line := range strings.SplitSeq(readRepoFile(t, budgetFile), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		path, _, found := strings.Cut(line, "\t")
		if !found {
			t.Fatalf("%s carries a line that is not an entry: %q", budgetFile, line)
		}

		paths = append(paths, path)
	}

	return paths
}

// requireInstalledESLint skips the behavioral tests when the workspace has not been installed:
// such a run can say nothing about the ceiling, and failing it would only report a missing install.
func requireInstalledESLint(t *testing.T) {
	t.Helper()

	_, err := os.Stat(repoRelative(t, "web", "node_modules", ".bin", "eslint"))
	if err != nil {
		t.Skipf("web/node_modules/.bin/eslint is not installed (run npm --prefix web ci): %v", err)
	}
}

// lintSource lints source text as though it were the named file inside the web workspace. ESLint
// resolves the flat config from that name, so the rules are the ones that path would really get,
// while nothing is written to the tree. The cache the npm script uses is off: the same name
// carries different text between runs.
func lintSource(t *testing.T, filename, source string) (string, error) {
	t.Helper()

	ctx, cancel := context.WithTimeout(t.Context(), commandTimeout)
	defer cancel()

	binary := repoRelative(t, "web", "node_modules", ".bin", "eslint")

	cmd := exec.CommandContext(ctx, binary, "--no-cache", "--stdin", "--stdin-filename", filename)
	cmd.Dir = repoRelative(t, "web")
	cmd.Stdin = strings.NewReader(source)

	output, err := cmd.CombinedOutput()

	return string(output), err
}
