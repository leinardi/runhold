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
	"path/filepath"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/leinardi/runhold/test/internal/toolgate"
)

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

func readRepoFile(t *testing.T, name string) string {
	t.Helper()

	data, err := os.ReadFile(filepath.Join(toolgate.RepoRoot(t), name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}

	return string(data)
}
