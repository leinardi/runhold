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

package registry_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gcrreg "github.com/google/go-containerregistry/pkg/registry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/registry"
)

// stepClock is a clock the test moves by hand, so a 30-minute backoff can be
// waited out in no time at all.
type stepClock struct {
	mu  sync.Mutex
	now time.Time
}

func newStepClock() *stepClock {
	return &stepClock{now: time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)}
}

func (sck *stepClock) Now() time.Time {
	sck.mu.Lock()
	defer sck.mu.Unlock()

	return sck.now
}

func (sck *stepClock) advance(delta time.Duration) {
	sck.mu.Lock()
	defer sck.mu.Unlock()

	sck.now = sck.now.Add(delta)
}

// tagLimitServer answers every tag-list request with 429 until told otherwise,
// and counts the requests that actually reached it.
type tagLimitServer struct {
	retryAfter string

	requests atomic.Int64
	allow    atomic.Bool
}

func (tls *tagLimitServer) ServeHTTP(resp http.ResponseWriter, req *http.Request) {
	if req.URL.Path == "/v2/" {
		resp.WriteHeader(http.StatusOK)

		return
	}

	tls.requests.Add(1)

	if tls.allow.Load() {
		resp.Header().Set("Content-Type", "application/json")
		resp.WriteHeader(http.StatusOK)
		fmt.Fprint(resp, `{"name":"test/app","tags":["1.0.0"]}`)

		return
	}

	if tls.retryAfter != "" {
		resp.Header().Set("Retry-After", tls.retryAfter)
	}

	resp.WriteHeader(http.StatusTooManyRequests)
}

// throttleFixture is a client whose clock and backoff store the test controls,
// pointed at a server the test controls.
type throttleFixture struct {
	client registry.Client
	lister registry.TagLister
	store  registry.BackoffStore
	clock  *stepClock
	host   string
}

func newThrottleFixture(t *testing.T, handler http.Handler) *throttleFixture {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	clock := newStepClock()
	store := registry.NewMemoryBackoffStore()
	client := registry.New(nil, 0, registry.WithBackoffStore(store), registry.WithClock(clock.Now))

	lister, ok := registry.TagListerFrom(client)
	require.True(t, ok)

	return &throttleFixture{
		client: client,
		lister: lister,
		store:  store,
		clock:  clock,
		host:   strings.TrimPrefix(srv.URL, "http://"),
	}
}

func (tfx *throttleFixture) listTags(t *testing.T) error {
	t.Helper()

	ref, err := image.Parse(tfx.host + "/test/app:1.0.0")
	require.NoError(t, err)

	_, listErr := tfx.lister.ListTags(context.Background(), ref)

	//nolint:wrapcheck // a test helper hands the error straight to the assertions
	return listErr
}

func (tfx *throttleFixture) tagState(t *testing.T) (registry.BackoffState, bool) {
	t.Helper()

	state, ok, err := tfx.store.Get(context.Background(), tfx.host, registry.ClassTags)
	require.NoError(t, err)

	return state, ok
}

// TestThrottle_BacksOffAfter429 proves the second request is refused before it
// is made: a rate-limited registry is not asked again until it said it may be.
func TestThrottle_BacksOffAfter429(t *testing.T) {
	t.Parallel()

	server := &tagLimitServer{}
	fix := newThrottleFixture(t, server)

	err := fix.listTags(t)
	require.Error(t, err)
	require.ErrorIs(t, err, registry.ErrRateLimited)
	require.Equal(t, int64(1), server.requests.Load())

	err = fix.listTags(t)
	require.Error(t, err)
	require.ErrorIs(t, err, registry.ErrHostBackoff)
	require.ErrorIs(
		t,
		err,
		registry.ErrRateLimited,
		"backoff keeps the rate_limited classification",
	)
	assert.Equal(t, int64(1), server.requests.Load(), "a backed-off host must not be contacted")

	state, ok := fix.tagState(t)
	require.True(t, ok)
	assert.Equal(t, 1, state.Attempt)
	assert.Equal(t, fix.clock.Now().Add(30*time.Second), state.NextAttemptAt)
}

// TestThrottle_DoublesPerConsecutive429 covers the 30s·2^attempt schedule.
func TestThrottle_DoublesPerConsecutive429(t *testing.T) {
	t.Parallel()

	server := &tagLimitServer{}
	fix := newThrottleFixture(t, server)

	require.Error(t, fix.listTags(t))

	first, ok := fix.tagState(t)
	require.True(t, ok)
	assert.Equal(t, fix.clock.Now().Add(30*time.Second), first.NextAttemptAt)

	fix.clock.advance(31 * time.Second)
	require.Error(t, fix.listTags(t))

	second, ok := fix.tagState(t)
	require.True(t, ok)
	assert.Equal(t, 2, second.Attempt)
	assert.Equal(t, fix.clock.Now().Add(60*time.Second), second.NextAttemptAt)
	assert.Equal(t, int64(2), server.requests.Load())
}

// TestThrottle_HonorsRetryAfterSeconds prefers what the registry asked for over
// Runhold's own schedule.
func TestThrottle_HonorsRetryAfterSeconds(t *testing.T) {
	t.Parallel()

	server := &tagLimitServer{retryAfter: "5"}
	fix := newThrottleFixture(t, server)

	require.Error(t, fix.listTags(t))

	state, ok := fix.tagState(t)
	require.True(t, ok)
	assert.Equal(t, fix.clock.Now().Add(5*time.Second), state.NextAttemptAt)

	fix.clock.advance(4 * time.Second)
	require.ErrorIs(t, fix.listTags(t), registry.ErrHostBackoff)
	require.Equal(t, int64(1), server.requests.Load())

	fix.clock.advance(2 * time.Second)
	require.Error(t, fix.listTags(t))
	assert.Equal(
		t,
		int64(2),
		server.requests.Load(),
		"the host may be contacted once the wait is over",
	)
}

// TestThrottle_HonorsRetryAfterHTTPDate covers the header's other legal form.
func TestThrottle_HonorsRetryAfterHTTPDate(t *testing.T) {
	t.Parallel()

	clock := newStepClock()
	server := &tagLimitServer{retryAfter: clock.Now().Add(90 * time.Second).Format(http.TimeFormat)}
	fix := newThrottleFixture(t, server)

	require.Error(t, fix.listTags(t))

	state, ok := fix.tagState(t)
	require.True(t, ok)
	assert.Equal(t, fix.clock.Now().Add(90*time.Second), state.NextAttemptAt)
}

// TestThrottle_SuccessClearsBackoff proves a later success ends the backoff
// rather than leaving it to expire.
func TestThrottle_SuccessClearsBackoff(t *testing.T) {
	t.Parallel()

	server := &tagLimitServer{}
	fix := newThrottleFixture(t, server)

	require.Error(t, fix.listTags(t))

	fix.clock.advance(31 * time.Second)
	server.allow.Store(true)

	require.NoError(t, fix.listTags(t))

	_, ok := fix.tagState(t)
	assert.False(t, ok, "a success must clear the backoff it outlived")
}

// TestThrottle_ClassIsolation is the property the class key exists for: release
// detection being rate-limited must not refuse the digest resolution a
// same-reference refresh performs immediately before applying it.
func TestThrottle_ClassIsolation(t *testing.T) {
	t.Parallel()

	upstream := gcrreg.New()
	tagLimited := &tagLimitServer{}

	var manifestRequests atomic.Int64

	srv := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/tags/list") {
			tagLimited.ServeHTTP(resp, req)

			return
		}

		if strings.Contains(req.URL.Path, "/manifests/") && req.Method == http.MethodGet {
			manifestRequests.Add(1)
		}

		upstream.ServeHTTP(resp, req)
	}))
	t.Cleanup(srv.Close)

	regAddr := strings.TrimPrefix(srv.URL, "http://")
	pushRandomImage(t, regAddr+"/test/app:1.0.0")

	clock := newStepClock()
	store := registry.NewMemoryBackoffStore()
	client := registry.New(nil, 0, registry.WithBackoffStore(store), registry.WithClock(clock.Now))
	lister, ok := registry.TagListerFrom(client)
	require.True(t, ok)

	ref, err := image.Parse(regAddr + "/test/app:1.0.0")
	require.NoError(t, err)

	_, err = lister.ListTags(context.Background(), ref)
	require.ErrorIs(t, err, registry.ErrRateLimited)

	_, err = lister.ListTags(context.Background(), ref)
	require.ErrorIs(t, err, registry.ErrHostBackoff, "tag listing is backed off")

	_, err = client.ResolveDigest(
		context.Background(),
		ref,
		registry.Platform{OS: "linux", Arch: "amd64"},
	)
	require.NoError(t, err, "digest resolution must be unaffected by a tag-listing backoff")
	assert.Equal(t, int64(1), manifestRequests.Load(), "the digest request must reach the registry")

	_, hasManifestBackoff, err := store.Get(context.Background(), regAddr, registry.ClassManifests)
	require.NoError(t, err)
	assert.False(t, hasManifestBackoff)
}

// TestThrottle_StaleSuccessDoesNotClearNewerBackoff pins the ordering rule: a
// request that started before a concurrent 429 describes an earlier moment, so
// its success must not erase the newer backoff.  Both sides are timestamps
// rather than a counter precisely so the rule also holds across a restart.
func TestThrottle_StaleSuccessDoesNotClearNewerBackoff(t *testing.T) {
	t.Parallel()

	entered := make(chan struct{})
	release := make(chan struct{})
	limited := &tagLimitServer{}

	srv := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/v2/" {
			resp.WriteHeader(http.StatusOK)

			return
		}

		if strings.HasPrefix(req.URL.Path, "/v2/slow/") {
			close(entered)
			<-release

			resp.Header().Set("Content-Type", "application/json")
			resp.WriteHeader(http.StatusOK)
			fmt.Fprint(resp, `{"name":"slow/app","tags":["1.0.0"]}`)

			return
		}

		limited.ServeHTTP(resp, req)
	}))
	t.Cleanup(srv.Close)

	clock := newStepClock()
	store := registry.NewMemoryBackoffStore()
	client := registry.New(nil, 0, registry.WithBackoffStore(store), registry.WithClock(clock.Now))
	lister, ok := registry.TagListerFrom(client)
	require.True(t, ok)

	host := strings.TrimPrefix(srv.URL, "http://")

	slowRef, err := image.Parse(host + "/slow/app:1.0.0")
	require.NoError(t, err)
	fastRef, err := image.Parse(host + "/fast/app:1.0.0")
	require.NoError(t, err)

	var wg sync.WaitGroup

	wg.Go(func() {
		_, listErr := lister.ListTags(context.Background(), slowRef)
		assert.NoError(t, listErr)
	})

	<-entered

	// The 429 happens after the slow request started, so it is the newer fact.
	clock.advance(time.Second)

	_, err = lister.ListTags(context.Background(), fastRef)
	require.ErrorIs(t, err, registry.ErrRateLimited)

	before, ok, err := store.Get(context.Background(), host, registry.ClassTags)
	require.NoError(t, err)
	require.True(t, ok)

	close(release)
	wg.Wait()

	after, stillSet, err := store.Get(context.Background(), host, registry.ClassTags)
	require.NoError(t, err)
	require.True(t, stillSet, "a success that started before the 429 must not clear it")
	assert.Equal(t, before, after)
}

// TestBackoffStore_ClearOlderThan covers the store rule directly, including the
// case that must clear.
func TestBackoffStore_ClearOlderThan(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	base := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	store := registry.NewMemoryBackoffStore()

	state := registry.BackoffState{Attempt: 1, NextAttemptAt: base.Add(time.Minute), SetAt: base}
	require.NoError(t, store.Set(ctx, "example.com", registry.ClassTags, state))

	require.NoError(t, store.ClearOlderThan(ctx, "example.com", registry.ClassTags, base))

	_, ok, err := store.Get(ctx, "example.com", registry.ClassTags)
	require.NoError(t, err)
	require.True(t, ok, "a request that started at the same instant is not older")

	require.NoError(
		t,
		store.ClearOlderThan(ctx, "example.com", registry.ClassManifests, base.Add(time.Hour)),
	)

	_, ok, err = store.Get(ctx, "example.com", registry.ClassTags)
	require.NoError(t, err)
	require.True(t, ok, "clearing one class must not touch another")

	require.NoError(
		t,
		store.ClearOlderThan(ctx, "example.com", registry.ClassTags, base.Add(time.Hour)),
	)

	_, ok, err = store.Get(ctx, "example.com", registry.ClassTags)
	require.NoError(t, err)
	assert.False(t, ok, "a request that started after the backoff was set clears it")
}
