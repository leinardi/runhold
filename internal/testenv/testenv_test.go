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

package testenv

import (
	"bytes"
	"fmt"
	"log/slog"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

func TestParseOwner(t *testing.T) {
	t.Parallel()

	owner, err := ParseOwner("host:with:colons:4242")
	if err != nil || owner != (Owner{Host: "host:with:colons", PID: 4242}) {
		t.Errorf("ParseOwner = %+v, %v", owner, err)
	}

	if owner.String() != "host:with:colons:4242" {
		t.Errorf("String = %q", owner.String())
	}

	for _, bad := range []string{"", "host", ":42", "host:", "host:abc", "host:0", "host:-1"} {
		_, err = ParseOwner(bad)
		if err == nil {
			t.Errorf("ParseOwner(%q) succeeded", bad)
		}
	}
}

func TestCurrentOwnerIsThisProcess(t *testing.T) {
	t.Parallel()

	owner, err := CurrentOwner()
	if err != nil {
		t.Fatal(err)
	}

	parsed, err := ParseOwner(owner.String())
	if err != nil || parsed != owner || owner.PID != os.Getpid() {
		t.Errorf("owner %+v round-trips to %+v, %v", owner, parsed, err)
	}
}

// TestSweepRules pins when another environment may be removed: stale, not kept, and owned by a
// process on this host that is gone. Anything else, including a label that cannot be read, keeps
// it, so a concurrent suite on the same daemon is never swept from under itself.
func TestSweepRules(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 10, 9, 12, 0, 0, 0, time.UTC)
	old := now.Add(-2 * time.Hour).Format(time.RFC3339)
	young := now.Add(-30 * time.Minute).Format(time.RFC3339)

	rules := SweepRules{
		Now:        now,
		StaleAfter: DefaultStaleAfter,
		Host:       "here",
		Self:       "self0000",
		Alive:      func(pid int) bool { return pid == 100 },
	}

	for _, test := range []struct {
		name   string
		env    Found
		remove bool
	}{
		{"stale and its owner is gone", Found{ID: "a", Owner: "here:200", Started: old}, true},
		{"the current environment", Found{ID: "self0000", Owner: "here:200", Started: old}, false},
		{"kept after a failure", Found{ID: "a", Owner: "here:200", Started: old, Keep: true}, false},
		{"younger than the window", Found{ID: "a", Owner: "here:200", Started: young}, false},
		{"owner still running", Found{ID: "a", Owner: "here:100", Started: old}, false},
		{"owned by another host", Found{ID: "a", Owner: "there:200", Started: old}, false},
		{"unreadable owner", Found{ID: "a", Owner: "nonsense", Started: old}, false},
		{"unreadable start", Found{ID: "a", Owner: "here:200", Started: "yesterday"}, false},
		{"labels from before the owner existed", Found{ID: "a"}, false},
	} {
		verdict := rules.Decide(test.env)
		if verdict.Remove != test.remove || verdict.Reason == "" {
			t.Errorf(
				"%s: remove = %v (%s), want %v",
				test.name,
				verdict.Remove,
				verdict.Reason,
				test.remove,
			)
		}
	}
}

// TestStaleAfterFromEnv cannot run in parallel: it sets the variable it reads.
func TestStaleAfterFromEnv(t *testing.T) {
	t.Setenv(EnvStaleAfter, "")

	got, err := StaleAfterFromEnv()
	if err != nil || got != DefaultStaleAfter {
		t.Errorf("default = %v, %v", got, err)
	}

	t.Setenv(EnvStaleAfter, "90m")

	got, err = StaleAfterFromEnv()
	if err != nil || got != 90*time.Minute {
		t.Errorf("90m = %v, %v", got, err)
	}

	for _, bad := range []string{"6", "soon", "-1h", "0s"} {
		t.Setenv(EnvStaleAfter, bad)

		_, err = StaleAfterFromEnv()
		if err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestProcessAlive(t *testing.T) {
	t.Parallel()

	if !ProcessAlive(os.Getpid()) {
		t.Error("this process is not alive")
	}

	// Far above any pid_max, so no process can hold it.
	if ProcessAlive(math.MaxInt32) {
		t.Error("an impossible PID is alive")
	}
}

// TestLoggerRedacts pins that a secret never reaches the log, however it is handed over.
func TestLoggerRedacts(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer

	logger := newLogger(&out).With(slog.Any("token", Secret("with-attrs")))
	logger.Info(
		"run",
		slog.String("secret", "plain-secret"),
		slog.Any("password", Secret("typed-secret")),
		slog.Group("registry", slog.Any("auth", Secret("grouped-secret"))),
		slog.String("node", "manager-0"),
	)

	logged := out.String()

	for _, secret := range []string{"with-attrs", "plain-secret", "typed-secret", "grouped-secret"} {
		if strings.Contains(logged, secret) {
			t.Errorf("%q reached the log:\n%s", secret, logged)
		}
	}

	if !strings.Contains(logged, "node=manager-0") {
		t.Errorf("an ordinary attribute is missing from the log:\n%s", logged)
	}

	got := fmt.Sprintf("%v %s %#v", Secret("x"), Secret("x"), Secret("x"))
	if strings.Contains(got, "x") {
		t.Errorf("fmt printed a Secret: %s", got)
	}
}
