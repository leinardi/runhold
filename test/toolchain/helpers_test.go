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

// Package toolchain_test pins the repository's tooling, the properties of the checks it runs on
// itself that are otherwise kept only by hand: the npm install policy, the tool and runtime pins,
// the dependency audit and the fallow dead-code gate.
package toolchain_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/leinardi/runhold/test/internal/toolgate"
)

// repoRelative resolves a path against the repository root.
func repoRelative(t *testing.T, parts ...string) string {
	t.Helper()

	return filepath.Join(append([]string{toolgate.RepoRoot(t)}, parts...)...)
}

// readRepoFile reads a file by its path segments relative to the repository root.
func readRepoFile(t *testing.T, segments ...string) string {
	t.Helper()

	data, err := os.ReadFile(repoRelative(t, segments...))
	if err != nil {
		t.Fatalf("read %s: %v", filepath.Join(segments...), err)
	}

	return string(data)
}
