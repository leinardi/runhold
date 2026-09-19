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

// Package ratelimit is a keyed token-bucket limiter whose own state is bounded: a fixed maximum
// number of tracked keys, idle keys forgotten, and the least recently used key evicted when the
// table is full. A limiter protecting a public endpoint must not itself be a way to exhaust
// memory — one client spraying source addresses must cost at most MaxKeys entries.
package ratelimit

import (
	"sync"
	"time"
)

// Config sets a Limiter's rate and bounds.
type Config struct {
	// Burst is how many requests a key may make at once, and the bucket's capacity.
	Burst int
	// Refill is how long it takes to earn back one request.
	Refill time.Duration
	// MaxKeys caps how many keys are tracked at once.
	MaxKeys int
	// Now replaces time.Now, for tests. nil means time.Now.
	Now func() time.Time
}

type bucket struct {
	tokens   float64
	lastSeen time.Time
}

// Limiter decides, per key, whether a request may proceed. It is safe for concurrent use.
type Limiter struct {
	burst   float64
	refill  time.Duration
	maxKeys int
	now     func() time.Time

	mu      sync.Mutex
	buckets map[string]*bucket
}

// New returns a Limiter. Burst, Refill and MaxKeys must be positive.
func New(cfg Config) *Limiter {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}

	return &Limiter{
		burst:   float64(cfg.Burst),
		refill:  cfg.Refill,
		maxKeys: cfg.MaxKeys,
		now:     now,
		buckets: make(map[string]*bucket, cfg.MaxKeys),
	}
}

// Allow reports whether key may make a request now, and if so spends one token.
//
// A key that is not tracked starts with a full bucket. That is also what an evicted key gets back,
// which is the price of bounded state: under a flood of distinct keys the least recently seen ones
// are forgotten, and each costs the flooder a key slot of its own.
func (lim *Limiter) Allow(key string) bool {
	lim.mu.Lock()
	defer lim.mu.Unlock()

	now := lim.now()

	state, ok := lim.buckets[key]
	if !ok {
		lim.makeRoomLocked(now)

		state = &bucket{tokens: lim.burst, lastSeen: now}
		lim.buckets[key] = state
	}

	state.tokens = min(lim.burst, state.tokens+float64(now.Sub(state.lastSeen))/float64(lim.refill))
	state.lastSeen = now

	if state.tokens < 1 {
		return false
	}

	state.tokens--

	return true
}

// Len returns how many keys are tracked.
func (lim *Limiter) Len() int {
	lim.mu.Lock()
	defer lim.mu.Unlock()

	return len(lim.buckets)
}

// makeRoomLocked frees a slot for a new key when the table is full: first every key idle long
// enough to have refilled completely — forgetting it changes nothing, it would start full anyway —
// then, if none was, the least recently seen key.
func (lim *Limiter) makeRoomLocked(now time.Time) {
	if len(lim.buckets) < lim.maxKeys {
		return
	}

	fullAfter := time.Duration(lim.burst * float64(lim.refill))

	var (
		oldestKey  string
		oldestSeen time.Time
	)

	for key, state := range lim.buckets {
		if now.Sub(state.lastSeen) >= fullAfter {
			delete(lim.buckets, key)

			continue
		}

		if oldestKey == "" || state.lastSeen.Before(oldestSeen) {
			oldestKey, oldestSeen = key, state.lastSeen
		}
	}

	if len(lim.buckets) >= lim.maxKeys {
		delete(lim.buckets, oldestKey)
	}
}
