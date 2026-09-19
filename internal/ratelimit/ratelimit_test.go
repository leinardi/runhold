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

package ratelimit_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/ratelimit"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

func newLimiter(clk *clock, burst, maxKeys int) *ratelimit.Limiter {
	return ratelimit.New(
		ratelimit.Config{Burst: burst, Refill: 10 * time.Second, MaxKeys: maxKeys, Now: clk.Now},
	)
}

func TestAllow_BurstThenRefill(t *testing.T) {
	t.Parallel()

	clk := &clock{now: time.Unix(0, 0)}
	lim := newLimiter(clk, 3, 10)

	for i := range 3 {
		if !lim.Allow("a") {
			t.Fatalf("request %d within the burst refused", i+1)
		}
	}

	if lim.Allow("a") {
		t.Fatal("request over the burst allowed")
	}

	if !lim.Allow("b") {
		t.Error("another key was throttled by the first key's spending")
	}

	clk.now = clk.now.Add(9 * time.Second)

	if lim.Allow("a") {
		t.Error("allowed before a full refill interval")
	}

	clk.now = clk.now.Add(time.Second)

	if !lim.Allow("a") {
		t.Error("refused after a refill interval")
	}
}

func TestAllow_StateIsBounded(t *testing.T) {
	t.Parallel()

	clk := &clock{now: time.Unix(0, 0)}
	lim := newLimiter(clk, 1, 3)

	for i := range 100 {
		clk.now = clk.now.Add(time.Millisecond)

		lim.Allow(fmt.Sprintf("spray-%d", i))

		if lim.Len() > 3 {
			t.Fatalf("tracking %d keys, want at most 3", lim.Len())
		}
	}
}

func TestAllow_EvictsTheLeastRecentlySeenKey(t *testing.T) {
	t.Parallel()

	clk := &clock{now: time.Unix(0, 0)}
	lim := newLimiter(clk, 1, 2)

	lim.Allow("old") // spent

	clk.now = clk.now.Add(time.Second)

	lim.Allow("recent") // spent

	clk.now = clk.now.Add(time.Second)

	lim.Allow("new") // table full: evicts "old", the least recently seen

	if lim.Allow("recent") {
		t.Error("the recently seen key was evicted; its spent bucket should still throttle it")
	}
}

func TestAllow_ForgetsIdleKeysBeforeEvictingActiveOnes(t *testing.T) {
	t.Parallel()

	clk := &clock{now: time.Unix(0, 0)}
	lim := newLimiter(clk, 1, 2)

	lim.Allow("idle")

	clk.now = clk.now.Add(time.Minute) // idle has fully refilled

	lim.Allow("active")
	lim.Allow("newcomer") // frees idle's slot, not active's

	if lim.Allow("active") {
		t.Error("the active key's spent bucket was dropped instead of the idle key")
	}

	if lim.Len() != 2 {
		t.Errorf("tracking %d keys, want 2", lim.Len())
	}
}
