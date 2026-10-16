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
	_, ok := lim.Reserve(key)

	return ok
}

// Reservation is one token Reserve took. Refund gives it back; doing nothing keeps it spent.
//
// The zero Reservation refunds nothing.
type Reservation struct {
	lim  *Limiter
	key  string
	once *sync.Once
}

// Reserve takes one token from key's bucket, atomically, and reports whether there was one. It is
// Allow for a caller that learns only afterwards whether the request should have counted: take the
// token before the work, so concurrent callers cannot all see a full bucket and all proceed, then
// Refund when the request turns out not to be one the limit is about.
func (lim *Limiter) Reserve(key string) (Reservation, bool) {
	lim.mu.Lock()
	defer lim.mu.Unlock()

	state := lim.refillLocked(key)
	if state.tokens < 1 {
		return Reservation{}, false
	}

	state.tokens--

	return Reservation{lim: lim, key: key, once: new(sync.Once)}, true
}

// Refund returns the reserved token to its bucket, at most once, and never past Burst. A key
// evicted since the reservation is not brought back: it would start full anyway.
func (res Reservation) Refund() {
	if res.lim == nil {
		return
	}

	res.once.Do(func() {
		res.lim.mu.Lock()
		defer res.lim.mu.Unlock()

		_, tracked := res.lim.buckets[res.key]
		if !tracked {
			return
		}

		state := res.lim.refillLocked(res.key)
		state.tokens = min(res.lim.burst, state.tokens+1)
	})
}

// RetryAfter is how long a key with an empty bucket waits for its next token: one refill period.
func (lim *Limiter) RetryAfter() time.Duration {
	return lim.refill
}

// Len returns how many keys are tracked.
func (lim *Limiter) Len() int {
	lim.mu.Lock()
	defer lim.mu.Unlock()

	return len(lim.buckets)
}

// refillLocked returns key's bucket, created full when the key is not tracked, with the tokens
// earned since it was last seen added.
func (lim *Limiter) refillLocked(key string) *bucket {
	now := lim.now()

	state, ok := lim.buckets[key]
	if !ok {
		lim.makeRoomLocked(now)

		state = &bucket{tokens: lim.burst, lastSeen: now}
		lim.buckets[key] = state
	}

	state.tokens = min(lim.burst, state.tokens+float64(now.Sub(state.lastSeen))/float64(lim.refill))
	state.lastSeen = now

	return state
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
