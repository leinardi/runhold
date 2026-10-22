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

// Package toolgate finds the external tools that the behavioral meta-tests drive.
//
// A behavioral test that skips when its tool is missing passes in exactly the place it is meant to
// guard. So a missing tool is a skip in a plain go test run and a failure wherever
// RUNHOLD_REQUIRE_TOOLS=1 is set, which `make meta-tests` (and through it the meta-tests commit
// hook) does. Docker is deliberately not a gated tool: every Docker-dependent test sits behind the
// integration or image build tag and never runs untagged.
package toolgate

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// RequireEnv is the variable that turns a missing tool from a skip into a failure.
const RequireEnv = "RUNHOLD_REQUIRE_TOOLS"

// GolangciLint is the one tool a meta-test drives.
const GolangciLint = "golangci-lint"

// Lookup returns the path of tool on PATH, or skips the test when it is missing and fails it when
// RequireEnv is set to 1.
func Lookup(t *testing.T, tool string) string {
	t.Helper()

	path, err := exec.LookPath(tool)
	if err == nil {
		return path
	}

	if os.Getenv(RequireEnv) == "1" {
		t.Fatalf("%s is required (%s=1) but was not found on PATH: %v", tool, RequireEnv, err)
	}

	t.Skipf("%s not found on PATH (%v); set %s=1 to make this a failure", tool, err, RequireEnv)

	return ""
}

// RepoRoot returns the repository root, found as the nearest ancestor of the working directory
// that holds go.mod.
func RepoRoot(t *testing.T) string {
	t.Helper()

	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("toolgate: working directory: %v", err)
	}

	for {
		_, statErr := os.Stat(filepath.Join(dir, "go.mod"))
		if statErr == nil {
			return dir
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("toolgate: no go.mod above the working directory")
		}

		dir = parent
	}
}
