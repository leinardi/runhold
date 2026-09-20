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

// Package packagemap_test drives scripts/check-package-map.sh against scratch modules, and once
// against this repository so a package added without a row fails a Go test too.
package packagemap_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const docFile = "PACKAGES.md"

const commandTimeout = 2 * time.Minute

// TestPackageMap covers what the map is for: it has to be complete, and it has to be current.
func TestPackageMap(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		packages []string
		rows     []string
		wantErr  bool
		want     string
	}{
		{
			name:     "a row for every package passes",
			packages: []string{"alpha", "beta/gamma"},
			rows:     []string{"alpha", "beta/gamma"},
		},
		{
			name:     "a subtree row covers the packages under it",
			packages: []string{"beta/gamma", "beta/delta"},
			rows:     []string{"beta/*"},
		},
		{
			name:     "a package with no row fails",
			packages: []string{"alpha", "beta/gamma"},
			rows:     []string{"alpha"},
			wantErr:  true,
			want:     "internal/beta/gamma: no row",
		},
		{
			name:     "a row for a package that is gone fails",
			packages: []string{"alpha"},
			rows:     []string{"alpha", "beta/gamma"},
			wantErr:  true,
			want:     "beta/gamma: row in the package map covers no package",
		},
		{
			name:     "a subtree row that covers nothing fails",
			packages: []string{"alpha"},
			rows:     []string{"alpha", "beta/*"},
			wantErr:  true,
			want:     "beta/*: row in the package map covers no package",
		},
		{
			// A subtree row does not stand in for the package at its own root: internal/beta is
			// a package of its own, and beta/* says nothing about it.
			name:     "a subtree row does not cover its own root package",
			packages: []string{"beta", "beta/gamma"},
			rows:     []string{"beta/*"},
			wantErr:  true,
			want:     "internal/beta: no row",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			dir := scratchModule(t, testCase.packages, testCase.rows)

			output, err := runChecker(t, dir)

			if testCase.wantErr && err == nil {
				t.Fatalf("the check passed but should not have:\n%s", output)
			}

			if !testCase.wantErr && err != nil {
				t.Fatalf("the check failed but should not have: %v\n%s", err, output)
			}

			if testCase.want != "" && !strings.Contains(output, testCase.want) {
				t.Errorf("the failure does not name what to fix, wanted %q:\n%s",
					testCase.want, output)
			}
		})
	}
}

// TestPackageMapSkipsExcludedPackages pins that the exclusions are real: generated code and
// test-only helpers are unmapped on purpose, and must not be reported as missing rows.
func TestPackageMapSkipsExcludedPackages(t *testing.T) {
	t.Parallel()

	dir := scratchModule(
		t,
		[]string{"alpha", "db/sqlcgen", "logtest", "testsync"},
		[]string{"alpha"},
	)

	output, err := runChecker(t, dir)
	if err != nil {
		t.Fatalf("an excluded package was reported as missing: %v\n%s", err, output)
	}
}

// TestPackageMapNeedsItsMarkers pins that a document without the markers fails rather than
// quietly checking an empty table and passing.
func TestPackageMapNeedsItsMarkers(t *testing.T) {
	t.Parallel()

	dir := scratchModule(t, []string{"alpha"}, []string{"alpha"})
	writeFile(t, dir, docFile, "# no markers here\n")

	output, err := runChecker(t, dir)
	if err == nil {
		t.Fatalf("a document with no markers passed:\n%s", output)
	}
}

// TestPackageMapNeedsRowsBetweenItsMarkers pins the likelier accident than losing the markers:
// rewriting the section and leaving them around an empty table. An empty map must fail rather than
// agree with everything.
func TestPackageMapNeedsRowsBetweenItsMarkers(t *testing.T) {
	t.Parallel()

	dir := scratchModule(t, []string{"alpha"}, nil)

	output, err := runChecker(t, dir)
	if err == nil {
		t.Fatalf("an empty map passed:\n%s", output)
	}

	if !strings.Contains(output, "no rows between its markers") {
		t.Errorf("the failure does not name the empty table:\n%s", output)
	}
}

// TestPackageMapNeedsBackquotedPaths pins how a row that is not written as this table writes them
// is treated. A first cell without backquotes is not read as a row at all, so the package it names
// is reported as unmapped -- closed rather than silently accepted, and the message says which
// package to go and look at.
func TestPackageMapNeedsBackquotedPaths(t *testing.T) {
	t.Parallel()

	dir := scratchModule(t, []string{"alpha", "beta"}, []string{"alpha", "beta"})
	writeFile(t, dir, docFile, strings.Join([]string{
		"<!-- package-map start -->",
		"",
		"| Package | Responsibility |",
		"| --- | --- |",
		"| alpha | no backquotes |",
		"| `beta` | a row as this table writes them |",
		"",
		"<!-- package-map end -->",
		"",
	}, "\n"))

	output, err := runChecker(t, dir)
	if err == nil {
		t.Fatalf("a row without backquotes was accepted as a row:\n%s", output)
	}

	if !strings.Contains(output, "internal/alpha: no row") {
		t.Errorf("the failure does not name the package left unmapped:\n%s", output)
	}
}

// TestRepositoryPackageMapIsCurrent runs the checker over this repository, which is what the hook
// does. It is here so a package added or deleted without touching AGENTS.md fails `make go-test`.
func TestRepositoryPackageMapIsCurrent(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve the repository root: %v", err)
	}

	output, runErr := runChecker(t, root, "AGENTS.md")
	if runErr != nil {
		t.Fatalf("the package map and internal/ disagree: %v\n%s", runErr, output)
	}
}

// scratchModule builds a module with one Go package per named path under internal/, and a document
// carrying the map between its markers.
func scratchModule(t *testing.T, packages, rows []string) string {
	t.Helper()

	dir := t.TempDir()

	writeFile(t, dir, "go.mod", "module example.com/scratch\n\ngo 1.26\n")

	for _, path := range packages {
		name := path
		if index := strings.LastIndex(path, "/"); index >= 0 {
			name = path[index+1:]
		}

		writeFile(t, dir, filepath.Join("internal", path, name+".go"), "package "+name+"\n")
	}

	const framing = 7 // four header lines, and three closing the document

	table := make([]string, 0, len(rows)+framing)
	table = append(table,
		"<!-- package-map start -->",
		"",
		"| Package | Responsibility |",
		"| --- | --- |",
	)

	for _, row := range rows {
		table = append(table, "| `"+row+"` | scratch |")
	}

	table = append(table, "", "<!-- package-map end -->", "")

	writeFile(t, dir, docFile, strings.Join(table, "\n"))

	return dir
}

// writeFile writes one file inside the scratch module, creating the directories above it.
func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()

	path := filepath.Join(dir, name)

	err := os.MkdirAll(filepath.Dir(path), 0o750)
	if err != nil {
		t.Fatalf("create the directory for %s: %v", name, err)
	}

	err = os.WriteFile(path, []byte(content), 0o600)
	if err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

// runChecker runs the script inside a module, against the named document (the scratch one by
// default), and returns its combined output.
func runChecker(t *testing.T, dir string, document ...string) (string, error) {
	t.Helper()

	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "check-package-map.sh"))
	if err != nil {
		t.Fatalf("resolve the script path: %v", err)
	}

	target := docFile
	if len(document) > 0 {
		target = document[0]
	}

	ctx, cancel := context.WithTimeout(t.Context(), commandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, script)
	cmd.Dir = dir

	cmd.Env = append(os.Environ(), "PACKAGE_MAP_DOC="+target)

	output, runErr := cmd.CombinedOutput()

	return string(output), runErr
}
