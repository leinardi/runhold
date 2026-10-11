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

package sdkboundary_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/leinardi/runhold/test/internal/toolgate"
)

// sdkImport is the SDK package the scratch module imports: one the repository depends on, so the
// scratch module resolves it from the module cache with this repository's go.sum.
const sdkImport = "github.com/moby/moby/client"

// TestBoundaryLinterRuns pins that depguard actually runs: a rule that is never evaluated stops
// nothing, and every other test here would still pass.
func TestBoundaryLinterRuns(t *testing.T) {
	t.Parallel()

	var config struct {
		Linters struct {
			Default string   `yaml:"default"`
			Disable []string `yaml:"disable"`
		} `yaml:"linters"`
	}

	err := yaml.Unmarshal([]byte(readRepoFile(t, ".golangci.yaml")), &config)
	if err != nil {
		t.Fatalf("parse .golangci.yaml: %v", err)
	}

	if config.Linters.Default != "all" {
		t.Errorf("linters.default is %q, want all", config.Linters.Default)
	}

	if slices.Contains(config.Linters.Disable, "depguard") {
		t.Error("depguard is disabled, so the Docker SDK boundary never runs")
	}
}

// TestLinterReportsTheBoundary runs golangci-lint on a scratch module with this repository's
// configuration, go.mod and go.sum: an SDK import outside internal/dockerclient must be reported
// under the boundary rule, and the same import inside it must not.
func TestLinterReportsTheBoundary(t *testing.T) {
	t.Parallel()

	linter := toolgate.Lookup(t, toolgate.GolangciLint)

	dir := t.TempDir()

	for _, name := range []string{".golangci.yaml", "go.mod", "go.sum"} {
		writeScratch(t, dir, name, readRepoFile(t, name))
	}

	source := "package %s\n\nimport _ \"" + sdkImport + "\"\n"
	writeScratch(t, dir, filepath.Join("internal", "x", "x.go"),
		strings.Replace(source, "%s", "x", 1))
	writeScratch(t, dir, filepath.Join("internal", "dockerclient", "d.go"),
		strings.Replace(source, "%s", "dockerclient", 1))

	// The configuration as written decides which linters run: an --enable-only here would turn a
	// disabled depguard back on and hide exactly the regression this test is for.
	cmd := exec.CommandContext(
		t.Context(),
		linter,
		"run",
		"--max-issues-per-linter=0",
		"--max-same-issues=0",
		// One issue per line would let another linter's finding hide the boundary's.
		"--uniq-by-line=false",
		"./...",
	)
	cmd.Dir = dir

	out, _ := cmd.CombinedOutput()
	output := string(out)

	want := "import '" + sdkImport + "' is not allowed from list '" + ruleName + "'"

	var reported, exempt bool

	for line := range strings.SplitSeq(output, "\n") {
		if !strings.Contains(line, want) {
			continue
		}

		switch {
		case strings.Contains(line, filepath.Join("internal", "x", "x.go")):
			reported = true
		case strings.Contains(line, filepath.Join("internal", "dockerclient")):
			exempt = true
		}
	}

	if !reported {
		t.Errorf("golangci-lint did not report the SDK import in internal/x:\n%s", output)
	}

	if exempt {
		t.Errorf("golangci-lint reported the SDK import inside internal/dockerclient:\n%s", output)
	}
}

func readRepoFile(t *testing.T, name string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(toolgate.RepoRoot(t), name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}

	return string(data)
}

func writeScratch(t *testing.T, dir, name, content string) {
	t.Helper()

	path := filepath.Join(dir, name)

	err := os.MkdirAll(filepath.Dir(path), 0o750)
	if err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(path), err)
	}

	err = os.WriteFile(path, []byte(content), 0o600)
	if err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}
