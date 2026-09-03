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

package registry

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/leinardi/runhold/internal/registry/hostnorm"
)

// OpClass names what a registry request was for.  Backoff is keyed by it as well
// as by host: a registry that rate-limits Runhold for listing tags has said
// nothing about resolving digests, and digest resolution is the mutation-
// critical path — a same-reference refresh resolves one immediately before
// applying it.  Backing that off because release detection was too eager would
// let an informational feature refuse an operator action.
type OpClass string

const (
	// ClassManifests is digest resolution.
	ClassManifests OpClass = "manifests"
	// ClassTags is release-detection tag listing.
	ClassTags OpClass = "tags"
)

// endpoint is the path fragment of the registry API this class actually asks
// for.  It is what separates the request that answers the operation from the
// version check and token exchange that precede it: a registry rate-limits
// pulls, not its own version endpoint, so a 200 from `/v2/` says nothing about
// whether the limit has lifted — and letting it clear a backoff would reset the
// doubling on every attempt.
func (cls OpClass) endpoint() string {
	if cls == ClassTags {
		return "/tags/list"
	}

	return "/manifests/"
}

const (
	// backoffBase is the first wait after a 429 with no Retry-After; each
	// further 429 doubles it.
	backoffBase = 30 * time.Second
	// maxBackoff caps both the doubling and any Retry-After a registry asks
	// for, so one strange header cannot silence a registry for days.
	maxBackoff = 30 * time.Minute
	// maxBackoffShift is where doubling stops mattering (30s << 6 is past the
	// cap) and, more importantly, where shifting stops being defined.
	maxBackoffShift = 6
)

// ErrHostBackoff is returned instead of making a request while a host is backed
// off.  It wraps ErrRateLimited so the failure classifies as rate_limited
// (images.md §9.9) — the vocabulary is unchanged, this is the same condition
// observed earlier rather than a new one.
var ErrHostBackoff = fmt.Errorf("%w: host is in backoff", ErrRateLimited)

// BackoffState is what is remembered about one (host, class) pair.
type BackoffState struct {
	// Attempt counts consecutive 429s, and is what the doubling is computed from.
	Attempt int
	// NextAttemptAt is when a request may be made again.
	NextAttemptAt time.Time
	// SetAt is when this backoff was recorded.  A later success only clears a
	// backoff that was recorded before the successful request started.
	SetAt time.Time
	// LastError is a short, fixed description.  Registry response bodies are
	// never stored.
	LastError string
}

// BackoffStore persists host backoff.  It is an interface because the same rules
// are enforced in memory before there is a database and against SQLite after.
type BackoffStore interface {
	// Get returns the state for a (host, class) pair, reporting whether one exists.
	Get(ctx context.Context, host string, class OpClass) (BackoffState, bool, error)
	// Set records or replaces the state for a (host, class) pair.
	Set(ctx context.Context, host string, class OpClass, state BackoffState) error
	// ClearOlderThan removes the state for a (host, class) pair only when it was
	// recorded before startedAt.  A request that started before a concurrent 429
	// must not erase the newer backoff when it succeeds: its answer describes an
	// earlier moment, and the ordering has to hold across a restart too, which is
	// why both sides are timestamps rather than a process-local counter.
	ClearOlderThan(ctx context.Context, host string, class OpClass, startedAt time.Time) error
}

// NewMemoryBackoffStore returns a BackoffStore that lives for the life of the
// process.  It is the store Runhold uses before the database-backed one is wired.
//
//nolint:ireturn // the interface is the boundary callers hold
func NewMemoryBackoffStore() BackoffStore {
	return &memBackoffStore{states: make(map[backoffKey]BackoffState)}
}

type backoffKey struct {
	host  string
	class OpClass
}

type memBackoffStore struct {
	mu     sync.Mutex
	states map[backoffKey]BackoffState
}

func (mbs *memBackoffStore) Get(
	_ context.Context,
	host string,
	class OpClass,
) (BackoffState, bool, error) {
	mbs.mu.Lock()
	defer mbs.mu.Unlock()

	state, ok := mbs.states[backoffKey{host: host, class: class}]

	return state, ok, nil
}

func (mbs *memBackoffStore) Set(
	_ context.Context,
	host string,
	class OpClass,
	state BackoffState,
) error {
	mbs.mu.Lock()
	defer mbs.mu.Unlock()

	mbs.states[backoffKey{host: host, class: class}] = state

	return nil
}

func (mbs *memBackoffStore) ClearOlderThan(
	_ context.Context,
	host string,
	class OpClass,
	startedAt time.Time,
) error {
	mbs.mu.Lock()
	defer mbs.mu.Unlock()

	key := backoffKey{host: host, class: class}

	state, ok := mbs.states[key]
	if ok && state.SetAt.Before(startedAt) {
		delete(mbs.states, key)
	}

	return nil
}

// throttleTransport observes 429s and refuses requests to a host that is backed
// off for this operation class.  It is bound to one host at construction rather
// than reading the request URL, because a single logical request can touch two
// hosts — the registry and its token endpoint — and both belong to the same
// registry's budget.
//
// A backoff is a per-image outcome, never a run abort (images.md §9.10.3): the
// refusal travels back as one image's failure and every other image in the sweep
// is unaffected.
type throttleTransport struct {
	base  http.RoundTripper
	store BackoffStore
	host  string
	class OpClass
	now   func() time.Time
}

func (tt *throttleTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	started := tt.now()
	ctx := req.Context()

	until, blocked := tt.blockedUntil(ctx)
	if blocked {
		return nil, fmt.Errorf(
			"%w: %s %s until %s",
			ErrHostBackoff,
			tt.host,
			tt.class,
			until.UTC().Format(time.RFC3339),
		)
	}

	resp, err := tt.base.RoundTrip(req)
	if err != nil {
		return resp, err //nolint:wrapcheck // transport errors are classified by the caller
	}

	succeeded := resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices

	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		// Any 429 from this host is evidence of throttling, wherever it came
		// from — the registry, or the token endpoint in front of it.
		tt.recordRateLimit(ctx, resp)
	case succeeded && strings.Contains(req.URL.Path, tt.class.endpoint()):
		// Only a success on the class's own endpoint is evidence the limit
		// lifted.  It clears a backoff recorded before this request started, and
		// no other.  Ignoring the store error is deliberate: failing to clear
		// leaves a backoff that expires on its own.
		_ = tt.store.ClearOlderThan(ctx, tt.key(), tt.class, started)
	}

	return resp, nil
}

// blockedUntil reports whether the host is currently backed off for this class.
// A store that cannot answer is treated as "not backed off": the store exists to
// slow Runhold down, and a broken one must not stop it instead.
func (tt *throttleTransport) blockedUntil(ctx context.Context) (time.Time, bool) {
	state, ok, err := tt.store.Get(ctx, tt.key(), tt.class)
	if err != nil || !ok {
		return time.Time{}, false
	}

	if !tt.now().Before(state.NextAttemptAt) {
		return time.Time{}, false
	}

	return state.NextAttemptAt, true
}

// recordRateLimit records a 429, honoring Retry-After when the registry sent a
// usable one and doubling from the last attempt otherwise.
func (tt *throttleTransport) recordRateLimit(ctx context.Context, resp *http.Response) {
	now := tt.now()
	attempt := 0

	prev, ok, err := tt.store.Get(ctx, tt.key(), tt.class)
	if err == nil && ok {
		attempt = prev.Attempt
	}

	delay := retryAfterDelay(resp.Header.Get("Retry-After"), now)
	if delay <= 0 {
		delay = doublingDelay(attempt)
	}

	if delay > maxBackoff {
		delay = maxBackoff
	}

	// Ignoring the store error is deliberate: a backoff that could not be
	// recorded costs another 429, which is better than failing the sweep.
	_ = tt.store.Set(ctx, tt.key(), tt.class, BackoffState{
		Attempt:       attempt + 1,
		NextAttemptAt: now.Add(delay),
		SetAt:         now,
		LastError:     "registry returned 429",
	})
}

// key is the canonical host, so every spelling of one registry shares one
// backoff — the same key the concurrency gate uses.
func (tt *throttleTransport) key() string {
	canonical, err := hostnorm.Normalize(tt.host)
	if err != nil {
		return tt.host
	}

	return canonical
}

// doublingDelay is 30s doubled per consecutive 429, capped.
func doublingDelay(attempt int) time.Duration {
	if attempt > maxBackoffShift {
		attempt = maxBackoffShift
	}

	if attempt < 0 {
		attempt = 0
	}

	return backoffBase << attempt
}

// retryAfterDelay reads a Retry-After header in either of its two forms, seconds
// or an HTTP date.  A missing, unparseable or past value yields 0, which means
// "no instruction from the registry".
func retryAfterDelay(header string, now time.Time) time.Duration {
	if header == "" {
		return 0
	}

	seconds, err := strconv.Atoi(header)
	if err == nil {
		if seconds <= 0 {
			return 0
		}

		return time.Duration(seconds) * time.Second
	}

	when, err := http.ParseTime(header)
	if err != nil {
		return 0
	}

	delay := when.Sub(now)
	if delay <= 0 {
		return 0
	}

	return delay
}
