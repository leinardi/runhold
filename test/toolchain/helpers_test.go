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

	"gopkg.in/yaml.v3"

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

// preCommitHook is one hook's mapping as written; its keys are pre-commit's own snake_case names.
type preCommitHook map[string]any

// preCommitHooks parses .pre-commit-config.yaml and returns its hooks by id; an id with aliases
// (the actionlint and shellcheck variants) appears more than once.
func preCommitHooks(t *testing.T) map[string][]preCommitHook {
	t.Helper()

	var config struct {
		Repos []struct {
			Hooks []preCommitHook `yaml:"hooks"`
		} `yaml:"repos"`
	}

	err := yaml.Unmarshal([]byte(readRepoFile(t, ".pre-commit-config.yaml")), &config)
	if err != nil {
		t.Fatalf("parse .pre-commit-config.yaml: %v", err)
	}

	hooks := map[string][]preCommitHook{}

	for _, repo := range config.Repos {
		for _, hook := range repo.Hooks {
			id, _ := hook["id"].(string)
			hooks[id] = append(hooks[id], hook)
		}
	}

	return hooks
}

// singleHook returns the one hook with the given id, failing when it is missing or defined twice.
func singleHook(t *testing.T, id string) preCommitHook {
	t.Helper()

	hooks := preCommitHooks(t)[id]
	if len(hooks) != 1 {
		t.Fatalf(".pre-commit-config.yaml defines the %s hook %d times, want once", id, len(hooks))
	}

	return hooks[0]
}
