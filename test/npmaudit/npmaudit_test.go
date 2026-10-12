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

// Package npmaudit_test drives scripts/npm-audit.mjs against a stand-in npm that prints canned audit
// reports, so every way an exception can be refused is exercised without the network.
package npmaudit_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/test/internal/toolgate"
)

const (
	scriptPath     = "scripts/npm-audit.mjs"
	exceptionsPath = ".npm-audit-exceptions"
	braces         = "GHSA-vfj7-8cjw-p6xm"
	sourceMap      = "GHSA-68fv-2mgg-jv7q"
	unrelated      = "GHSA-aaaa-bbbb-cccc"
	day            = 24 * time.Hour
)

// advisory is one advisory a canned report carries, on the package it is filed against, with a
// second package that reaches it only by name, the way npm reports a transitive dependent.
type advisory struct {
	id       string
	severity string
}

// fakeNPM is a stand-in for npm: it prints prod.json when called with --omit=dev and full.json
// otherwise, and exits 1 as npm audit does whenever it finds anything.
const fakeNPM = `#!/bin/sh
dir=$(dirname "$0")
for arg in "$@"; do
  if [ "$arg" = "--omit=dev" ]; then
    cat "$dir/prod.json"
    exit 1
  fi
done
cat "$dir/full.json"
exit 1
`

// report builds an npm audit (report version 2) JSON document holding advisories.
func report(t *testing.T, advisories ...advisory) string {
	t.Helper()

	vulnerabilities := map[string]any{}
	counts := map[string]int{"info": 0, "low": 0, "moderate": 0, "high": 0, "critical": 0}

	for index, entry := range advisories {
		name := fmt.Sprintf("pkg%d", index)
		dependent := name + "-dependent"
		vulnerabilities[name] = map[string]any{
			"name":     name,
			"severity": entry.severity,
			"via": []any{map[string]any{
				"source":   1000 + index,
				"name":     name,
				"title":    "advisory " + entry.id,
				"url":      "https://github.com/advisories/" + entry.id,
				"severity": entry.severity,
				"range":    "<=1.0.0",
			}},
		}
		vulnerabilities[dependent] = map[string]any{
			"name":     dependent,
			"severity": entry.severity,
			"via":      []any{name},
		}
		counts[entry.severity] += 2
	}

	return mustJSON(t, map[string]any{
		"auditReportVersion": 2,
		"vulnerabilities":    vulnerabilities,
		"metadata":           map[string]any{"vulnerabilities": counts},
	})
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()

	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	return string(data)
}

// expiry is a date relative to today, in the UTC calendar the script reads it in.
func expiry(offset time.Duration) string {
	return time.Now().UTC().Add(offset).Format(time.DateOnly)
}

// entry is an exception with a one-line reason above it.
func entry(id string, offset time.Duration) string {
	return "# Reached only through test tooling.\n" + id + " exp:" + expiry(offset) + "\n"
}

// run executes the script with the stand-in npm first on PATH and returns its output and error.
func run(t *testing.T, full, prod, exceptions, level string) (string, error) {
	t.Helper()

	repo := toolgate.RepoRoot(t)
	readScript(t, repo)

	dir := t.TempDir()

	scratch, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatalf("open %s: %v", dir, err)
	}

	defer func() { _ = scratch.Close() }()

	err = scratch.Mkdir("bin", 0o750)
	if err != nil {
		t.Fatalf("create bin: %v", err)
	}

	for name, content := range map[string]string{
		"bin/npm":       fakeNPM,
		"bin/full.json": full,
		"bin/prod.json": prod,
		"exceptions":    exceptions,
	} {
		err = scratch.WriteFile(name, []byte(content), 0o600)
		if err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	err = scratch.Chmod("bin/npm", 0o700)
	if err != nil {
		t.Fatalf("make the stand-in npm executable: %v", err)
	}

	args := []string{
		filepath.Join(repo, scriptPath),
		filepath.Join(dir, "web"),
		level,
		filepath.Join(dir, "exceptions"),
	}

	cmd := exec.CommandContext(t.Context(), "node", args...)

	cmd.Env = append(os.Environ(),
		"PATH="+filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))

	out, err := cmd.CombinedOutput()

	return string(out), err
}

// readScript reads the script, which also makes it part of the test cache key: a program run only
// through exec is not, and an edited script would otherwise replay a cached pass.
func readScript(t *testing.T, root string) {
	t.Helper()

	_, err := os.ReadFile(filepath.Join(root, scriptPath))
	if err != nil {
		t.Fatalf("read the script: %v", err)
	}
}

// TestAuditCases runs the script over canned reports, one way of passing or failing at a time.
func TestAuditCases(t *testing.T) {
	t.Parallel()

	high := advisory{braces, "high"}
	clean := report(t)

	for name, test := range map[string]struct {
		full, prod, exceptions string
		pass                   bool
		want                   string
	}{
		"no advisories": {full: clean, prod: clean, pass: true},
		"a moderate advisory under a high level": {
			full: report(t, advisory{sourceMap, "moderate"}), prod: clean, pass: true,
		},
		"an unaccepted high advisory": {
			full: report(t, high), prod: clean, want: braces,
		},
		"an unaccepted critical advisory": {
			full: report(t, advisory{sourceMap, "critical"}), prod: clean, want: sourceMap,
		},
		"a severity the script does not know": {
			full: report(t, advisory{sourceMap, "severe"}), prod: clean, want: sourceMap,
		},
		"an accepted dev-only advisory": {
			full: report(t, high), prod: clean, exceptions: entry(braces, 30*day),
			pass: true, want: "accepted until",
		},
		"an accepted advisory expiring today": {
			full: report(t, high), prod: clean, exceptions: entry(braces, 0), pass: true,
		},
		"an accepted advisory beside an unaccepted one": {
			full: report(t, high, advisory{sourceMap, "high"}), prod: clean,
			exceptions: entry(braces, 30*day), want: sourceMap,
		},
		"an accepted advisory a production dependency reaches": {
			full: report(t, high), prod: report(t, high), exceptions: entry(braces, 30*day),
			want: "production dependency",
		},
		"an expired exception": {
			full: report(t, high), prod: clean, exceptions: entry(braces, -day), want: "expired",
		},
		"an expiry too far ahead": {
			full: report(t, high), prod: clean, exceptions: entry(braces, 93*day),
			want: "more than 92 days",
		},
		"an exception with no reason": {
			full: report(t, high), prod: clean,
			exceptions: braces + " exp:" + expiry(30*day) + "\n", want: "no reason",
		},
		"a reason separated from its exception": {
			full: report(t, high), prod: clean,
			exceptions: "# Reached only through test tooling.\n\n" + braces + " exp:" +
				expiry(30*day) + "\n",
			want: "no reason",
		},
		"an empty comment above the exception": {
			full: report(t, high), prod: clean,
			exceptions: "#\n" + braces + " exp:" + expiry(30*day) + "\n", want: "no reason",
		},
		"an exception without an expiry": {
			full: report(t, high), prod: clean,
			exceptions: "# Reached only through test tooling.\n" + braces + "\n", want: "is not",
		},
		"an expiry that is not a date": {
			full: report(t, high), prod: clean,
			exceptions: "# Reached only through test tooling.\n" + braces + " exp:2026-02-31\n",
			want:       "not a calendar date",
		},
		"an exception by package name": {
			full: report(t, high), prod: clean,
			exceptions: "# Reached only through test tooling.\nbraces exp:" + expiry(30*day) + "\n",
			want:       "is not",
		},
		"an exception listed twice": {
			full: report(t, high), prod: clean,
			exceptions: entry(braces, 30*day) + entry(braces, 30*day), want: "listed twice",
		},
		"an exception for an advisory the audit does not report": {
			full: clean, prod: clean, exceptions: entry(unrelated, 30*day), want: unrelated,
		},
		"an exception for an advisory reported under the level": {
			full: report(t, advisory{braces, "moderate"}), prod: clean,
			exceptions: entry(braces, 30*day), want: "does not report",
		},
		"npm printing an error instead of a report": {
			full: `{"error":{"code":"ENOLOCK","summary":"no lockfile"}}`, prod: clean,
			want: "did not produce an audit report",
		},
		"npm printing no JSON": {full: "npm ERR! network", prod: clean, want: "no JSON report"},
		"counts at the level with no advisory behind them": {
			full: mustJSON(t, map[string]any{
				"auditReportVersion": 2,
				"vulnerabilities": map[string]any{
					"orphan": map[string]any{"name": "orphan", "severity": "high", "via": []any{"other"}},
				},
				"metadata": map[string]any{"vulnerabilities": map[string]int{"high": 1, "total": 1}},
			}),
			prod: clean, want: "none of them names an advisory",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			out, err := run(t, test.full, test.prod, test.exceptions, "high")
			if test.pass && err != nil {
				t.Errorf("failed, want a pass: %v\n%s", err, out)
			}

			if !test.pass && err == nil {
				t.Errorf("passed, want a failure:\n%s", out)
			}

			if !strings.Contains(out, test.want) {
				t.Errorf("output does not mention %q:\n%s", test.want, out)
			}
		})
	}
}

// TestAuditRejectsAnUnknownLevel keeps a mistyped NPM_AUDIT_LEVEL from auditing at no level.
func TestAuditRejectsAnUnknownLevel(t *testing.T) {
	t.Parallel()

	out, err := run(t, report(t), report(t), "", "hihg")

	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Errorf("an unknown level exits with %v, want status 2:\n%s", err, out)
	}
}

// TestRepositoryExceptionsAreWellFormed runs the repository's own exceptions file against a report
// that holds exactly the advisories it accepts, all dev-only: every entry must parse, carry its
// reason and be inside its expiry window. Whether npm still reports them is the audit's question,
// which needs the network and is asked by make audit-deps.
func TestRepositoryExceptionsAreWellFormed(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Join(toolgate.RepoRoot(t), exceptionsPath))
	if err != nil {
		t.Fatalf("read %s: %v", exceptionsPath, err)
	}

	matches := regexp.MustCompile(`(?m)^(GHSA\S*) `).FindAllStringSubmatch(string(data), -1)
	accepted := make([]advisory, 0, len(matches))

	for _, match := range matches {
		accepted = append(accepted, advisory{match[1], "high"})
	}

	out, err := run(t, report(t, accepted...), report(t), string(data), "high")
	if err != nil {
		t.Errorf("%s does not pass its own script: %v\n%s", exceptionsPath, err, out)
	}
}
