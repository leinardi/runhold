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
	"errors"
	"fmt"
	"os"
	"time"
)

const (
	// EnvStaleAfter overrides how old an abandoned environment must be before the sweep removes it.
	EnvStaleAfter = "RUNHOLD_TEST_STALE_AFTER"
	// DefaultStaleAfter is the age below which no other environment is ever removed.
	DefaultStaleAfter = time.Hour
)

var errBadStaleAfter = errors.New("bad stale-after window")

// Found is one environment as its labels describe it. Every resource of an environment carries the
// same envid, owner and started labels; Keep is set when any of them carries the keep label.
type Found struct {
	ID      string
	Owner   string
	Started string
	Keep    bool
}

// Verdict is the sweep's decision about one environment, with the reason a reader is shown.
type Verdict struct {
	Env    Found
	Remove bool
	Reason string
}

// SweepRules decides which environments are abandoned. Another envid is removed only when all of
// these hold: it is older than StaleAfter, it is not kept, and its owner is provably dead -- on this
// host, and its PID does not exist. A foreign host is never assumed dead, and a label that cannot
// be read proves nothing, so an environment created before these labels existed is left to
// make sweep-test-leaks.
type SweepRules struct {
	Now        time.Time
	StaleAfter time.Duration
	Host       string
	// Self is the current envid, which a sweep never touches; Down owns it.
	Self string
	// Alive reports whether a PID exists on this host.
	Alive func(pid int) bool
}

// Decide applies the rules to one environment.
func (r SweepRules) Decide(env Found) Verdict {
	keep := func(reason string) Verdict { return Verdict{Env: env, Reason: reason} }

	if env.ID == r.Self {
		return keep("the current environment")
	}

	if env.Keep {
		return keep("kept after a failure")
	}

	started, err := time.Parse(time.RFC3339, env.Started)
	if err != nil {
		return keep("its started label is unreadable")
	}

	if age := r.Now.Sub(started); age < r.StaleAfter {
		return keep(fmt.Sprintf("started %s ago, under %s", age.Round(time.Minute), r.StaleAfter))
	}

	owner, err := ParseOwner(env.Owner)
	if err != nil {
		return keep("its owner label is unreadable")
	}

	if owner.Host != r.Host {
		return keep("owned by another host, " + owner.Host)
	}

	if r.Alive(owner.PID) {
		return keep(fmt.Sprintf("its owner, PID %d, is still running", owner.PID))
	}

	return Verdict{
		Env:    env,
		Remove: true,
		Reason: fmt.Sprintf("stale, and its owner PID %d is gone", owner.PID),
	}
}

// StaleAfterFromEnv reads RUNHOLD_TEST_STALE_AFTER, defaulting to one hour. A value that is not a
// positive duration is an error rather than a default: a typo must not shorten the window.
func StaleAfterFromEnv() (time.Duration, error) {
	raw := os.Getenv(EnvStaleAfter)
	if raw == "" {
		return DefaultStaleAfter, nil
	}

	value, err := time.ParseDuration(raw)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf(
			"%w: %s=%q is not a positive duration",
			errBadStaleAfter,
			EnvStaleAfter,
			raw,
		)
	}

	return value, nil
}

// DefaultRules returns the sweep rules for this process: now, this host, the configured window and
// a PID check on this host.
func DefaultRules(self string) (SweepRules, error) {
	staleAfter, err := StaleAfterFromEnv()
	if err != nil {
		return SweepRules{}, err
	}

	host, err := os.Hostname()
	if err != nil {
		return SweepRules{}, fmt.Errorf("hostname: %w", err)
	}

	return SweepRules{
		Now:        time.Now(),
		StaleAfter: staleAfter,
		Host:       host,
		Self:       self,
		Alive:      ProcessAlive,
	}, nil
}
