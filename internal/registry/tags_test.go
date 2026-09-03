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
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gcrname "github.com/google/go-containerregistry/pkg/name"
	gcrreg "github.com/google/go-containerregistry/pkg/registry"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/registry"
)

// listTagsFor builds a client, resolves the reference and lists its repository.
func listTagsFor(t *testing.T, refStr string, opts ...registry.Option) ([]string, error) {
	t.Helper()

	ref, err := image.Parse(refStr)
	require.NoError(t, err)

	lister, ok := registry.TagListerFrom(registry.New(nil, 0, opts...))
	require.True(t, ok, "the default client must implement TagLister")

	tags, listErr := lister.ListTags(context.Background(), ref)

	//nolint:wrapcheck // a test helper hands the error straight to the assertions
	return tags, listErr
}

// TestListTags_InProcessRegistry lists a repository on a real OCI registry
// implementation, which is what proves the request shape is one a registry
// actually answers.
func TestListTags_InProcessRegistry(t *testing.T) {
	t.Parallel()

	regSrv := httptest.NewServer(gcrreg.New())
	t.Cleanup(regSrv.Close)

	regAddr := strings.TrimPrefix(regSrv.URL, "http://")
	want := []string{"1.2.3", "1.2.4", "1.3.0", "2.0.0"}

	for _, tag := range want {
		pushRandomImage(t, regAddr+"/test/app:"+tag)
	}

	got, err := listTagsFor(t, regAddr+"/test/app:1.2.3")
	require.NoError(t, err)
	assert.ElementsMatch(t, want, got)
}

// TestListTags_Paginates walks every page a registry offers.  The in-process
// registry above answers in one page whatever is asked of it, so server-driven
// pagination needs a server that actually emits Link headers.
func TestListTags_Paginates(t *testing.T) {
	t.Parallel()

	const (
		total    = 7
		pageSize = 2
	)

	fake := newFakeTagRegistry(total, pageSize)
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)

	got, err := listTagsFor(t, strings.TrimPrefix(srv.URL, "http://")+"/test/app:1.0.0")
	require.NoError(t, err)

	assert.Equal(t, fake.tags, got, "every page must be accumulated, in order")
	assert.Equal(t, 4, fake.pageCount(), "7 tags at 2 per page is 4 pages")
}

// TestListTags_StopsAtHardLimit proves the limit bounds memory rather than only
// bounding what is persisted: paging stops as soon as the accumulated count
// exceeds it, long before the repository has been downloaded.
func TestListTags_StopsAtHardLimit(t *testing.T) {
	t.Parallel()

	const (
		total    = 100
		pageSize = 2
		limit    = 5
	)

	fake := newFakeTagRegistry(total, pageSize)
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)

	_, err := listTagsFor(
		t,
		strings.TrimPrefix(srv.URL, "http://")+"/test/app:1.0.0",
		registry.WithTagHardLimit(limit),
	)

	require.Error(t, err)
	require.ErrorIs(t, err, registry.ErrTagListTooLarge)
	require.ErrorIs(
		t,
		err,
		registry.ErrTransport,
		"a too-large tag list is a transport-class failure",
	)
	assert.Contains(t, err.Error(), "test/app", "the detail must name the repository")
	assert.Contains(t, err.Error(), strconv.Itoa(limit), "the detail must name the limit")

	// 3 pages hold 6 tags, the first count above the limit of 5; a client that
	// only checked the total after listing would have read all 50 pages.
	assert.Equal(t, 3, fake.pageCount(), "paging must stop as soon as the limit is exceeded")
}

func TestListTags_RepositoryNotFound(t *testing.T) {
	t.Parallel()

	regSrv := httptest.NewServer(gcrreg.New())
	t.Cleanup(regSrv.Close)

	_, err := listTagsFor(t, strings.TrimPrefix(regSrv.URL, "http://")+"/test/missing:1.0.0")
	require.Error(t, err)
	assert.ErrorIs(t, err, registry.ErrNotFound)
}

// TestListTags_OversizedPageRejected proves the per-page byte cap is real: a
// registry that answers one enormous page cannot exhaust memory, whatever the
// page size asked for.
func TestListTags_OversizedPageRejected(t *testing.T) {
	t.Parallel()

	const oversized = 9 << 20

	srv := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/v2/" {
			resp.WriteHeader(http.StatusOK)

			return
		}

		resp.Header().Set("Content-Type", "application/json")
		resp.WriteHeader(http.StatusOK)
		fmt.Fprintf(
			resp,
			`{"name":"test/app","tags":["1.0.0"],"padding":%q}`,
			strings.Repeat("a", oversized),
		)
	}))
	t.Cleanup(srv.Close)

	_, err := listTagsFor(t, strings.TrimPrefix(srv.URL, "http://")+"/test/app:1.0.0")
	require.Error(t, err)

	var tooLarge *http.MaxBytesError

	require.ErrorAs(t, err, &tooLarge, "the failure must be the byte cap, not some other error")
}

// TestListTags_EmptyPageWithMorePromised bounds a registry that makes no
// progress: without a stop rule the loop would run until the page cap while
// occupying the host gate, and the tag count it checks would never grow.
func TestListTags_EmptyPageWithMorePromised(t *testing.T) {
	t.Parallel()

	var requests atomic.Int64

	srv := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/v2/" {
			resp.WriteHeader(http.StatusOK)

			return
		}

		requests.Add(1)
		resp.Header().Set("Link", `</v2/test/app/tags/list?n=1000&last=x>; rel="next"`)
		resp.Header().Set("Content-Type", "application/json")
		resp.WriteHeader(http.StatusOK)
		fmt.Fprint(resp, `{"name":"test/app","tags":[]}`)
	}))
	t.Cleanup(srv.Close)

	_, err := listTagsFor(t, strings.TrimPrefix(srv.URL, "http://")+"/test/app:1.0.0")
	require.Error(t, err)
	require.ErrorIs(t, err, registry.ErrTransport)
	assert.Contains(t, err.Error(), "empty one")
	assert.Equal(t, int64(1), requests.Load(), "listing must stop on the first empty page")
}

// TestListTags_EmptyRepository is the case the empty-page rule must not catch: a
// repository with no tags answers one empty page and promises nothing after it.
func TestListTags_EmptyRepository(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/v2/" {
			resp.WriteHeader(http.StatusOK)

			return
		}

		resp.Header().Set("Content-Type", "application/json")
		resp.WriteHeader(http.StatusOK)
		fmt.Fprint(resp, `{"name":"test/app","tags":[]}`)
	}))
	t.Cleanup(srv.Close)

	got, err := listTagsFor(t, strings.TrimPrefix(srv.URL, "http://")+"/test/app:1.0.0")
	require.NoError(t, err)
	assert.Empty(t, got)
}

// TestListTags_PerHostGate proves tag listing goes through the same per-host
// gate as digest resolution: however many callers ask at once, one registry sees
// at most hostConcurrency requests in flight.
func TestListTags_PerHostGate(t *testing.T) {
	t.Parallel()

	const (
		callers  = 8
		maxInUse = 2
	)

	var (
		mu      sync.Mutex
		inUse   int
		highest int
	)

	srv := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/v2/" {
			resp.WriteHeader(http.StatusOK)

			return
		}

		mu.Lock()
		inUse++

		if inUse > highest {
			highest = inUse
		}
		mu.Unlock()

		time.Sleep(20 * time.Millisecond)

		mu.Lock()
		inUse--
		mu.Unlock()

		resp.Header().Set("Content-Type", "application/json")
		resp.WriteHeader(http.StatusOK)
		fmt.Fprint(resp, `{"name":"test/app","tags":["1.0.0"]}`)
	}))
	t.Cleanup(srv.Close)

	ref, err := image.Parse(strings.TrimPrefix(srv.URL, "http://") + "/test/app:1.0.0")
	require.NoError(t, err)

	lister, ok := registry.TagListerFrom(registry.New(nil, 0))
	require.True(t, ok)

	var wg sync.WaitGroup

	for range callers {
		wg.Go(func() {
			_, listErr := lister.ListTags(context.Background(), ref)
			assert.NoError(t, listErr)
		})
	}

	wg.Wait()

	mu.Lock()
	defer mu.Unlock()

	assert.LessOrEqual(
		t,
		highest,
		maxInUse,
		"one host must not see more than two concurrent requests",
	)
	assert.Positive(t, highest)
}

// TestResolveDigest_PerHostGate covers the other side of the shared gate: digest
// resolution is bounded per host too, not only tag listing.
func TestResolveDigest_PerHostGate(t *testing.T) {
	t.Parallel()

	const (
		callers  = 8
		maxInUse = 2
	)

	probe := &concurrencyProbe{
		next:  gcrreg.New(),
		delay: 20 * time.Millisecond,
		match: "/manifests/",
	}
	srv := httptest.NewServer(probe)
	t.Cleanup(srv.Close)

	regAddr := strings.TrimPrefix(srv.URL, "http://")
	pushRandomImage(t, regAddr+"/test/app:1.0.0")
	probe.reset()

	ref, err := image.Parse(regAddr + "/test/app:1.0.0")
	require.NoError(t, err)

	client := registry.New(nil, 0)

	var wg sync.WaitGroup

	for range callers {
		wg.Go(func() {
			_, resolveErr := client.ResolveDigest(
				context.Background(),
				ref,
				registry.Platform{OS: "linux", Arch: "amd64"},
			)
			assert.NoError(t, resolveErr)
		})
	}

	wg.Wait()

	assert.LessOrEqual(t, probe.highWater(), maxInUse)
	assert.Positive(t, probe.highWater())
}

// TestGate_ListingDoesNotBlockDigestResolution is the property the per-page
// acquire exists for.  Both of a host's slots are occupied by listings, and the
// digest resolution a same-reference refresh depends on must still be served —
// promptly, not once a listing has finished.  A gate held for a whole listing
// would make this wait for tens of round-trips.
func TestGate_ListingDoesNotBlockDigestResolution(t *testing.T) {
	t.Parallel()

	const (
		listings  = 2
		totalTags = 20
		pageSize  = 2
		pageDelay = 20 * time.Millisecond
	)

	var (
		listingsFinished atomic.Int64
		finishedAtDigest atomic.Int64
		digestServed     atomic.Bool
	)

	fake := newFakeTagRegistry(totalTags, pageSize)
	fake.delay = pageDelay
	upstream := gcrreg.New()

	srv := httptest.NewServer(http.HandlerFunc(func(resp http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/tags/list") {
			fake.ServeHTTP(resp, req)

			return
		}

		isRead := req.Method == http.MethodGet || req.Method == http.MethodHead
		if isRead && strings.Contains(req.URL.Path, "/manifests/") && !digestServed.Swap(true) {
			finishedAtDigest.Store(listingsFinished.Load())
		}

		upstream.ServeHTTP(resp, req)
	}))
	t.Cleanup(srv.Close)

	regAddr := strings.TrimPrefix(srv.URL, "http://")
	pushRandomImage(t, regAddr+"/test/app:1.0.0")
	digestServed.Store(false)

	ref, err := image.Parse(regAddr + "/test/app:1.0.0")
	require.NoError(t, err)

	client := registry.New(nil, 0)
	lister, ok := registry.TagListerFrom(client)
	require.True(t, ok)

	var wg sync.WaitGroup

	for range listings {
		wg.Go(func() {
			_, listErr := lister.ListTags(context.Background(), ref)
			require.NoError(t, listErr)
			listingsFinished.Add(1)
		})
	}

	wg.Go(func() {
		_, resolveErr := client.ResolveDigest(
			context.Background(),
			ref,
			registry.Platform{OS: "linux", Arch: "amd64"},
		)
		assert.NoError(t, resolveErr)
	})

	wg.Wait()

	require.True(t, digestServed.Load(), "the digest fetch must have reached the registry")
	assert.Zero(
		t,
		finishedAtDigest.Load(),
		"the digest fetch must be served while both listings are still paginating",
	)
}

// concurrencyProbe wraps a handler and records how many matching requests were
// ever in flight at once.
type concurrencyProbe struct {
	next  http.Handler
	delay time.Duration
	match string

	mu      sync.Mutex
	inUse   int
	highest int
}

func (cpr *concurrencyProbe) ServeHTTP(resp http.ResponseWriter, req *http.Request) {
	if !strings.Contains(req.URL.Path, cpr.match) {
		cpr.next.ServeHTTP(resp, req)

		return
	}

	cpr.enter()
	time.Sleep(cpr.delay)
	cpr.next.ServeHTTP(resp, req)
	cpr.leave()
}

func (cpr *concurrencyProbe) enter() {
	cpr.mu.Lock()
	defer cpr.mu.Unlock()

	cpr.inUse++
	if cpr.inUse > cpr.highest {
		cpr.highest = cpr.inUse
	}
}

func (cpr *concurrencyProbe) leave() {
	cpr.mu.Lock()
	defer cpr.mu.Unlock()

	cpr.inUse--
}

func (cpr *concurrencyProbe) highWater() int {
	cpr.mu.Lock()
	defer cpr.mu.Unlock()

	return cpr.highest
}

func (cpr *concurrencyProbe) reset() {
	cpr.mu.Lock()
	defer cpr.mu.Unlock()

	cpr.highest = 0
}

func pushRandomImage(t *testing.T, refStr string) {
	t.Helper()

	ref, err := gcrname.ParseReference(refStr)
	require.NoError(t, err)

	img, err := random.Image(256, 1)
	require.NoError(t, err)

	require.NoError(t, remote.Write(ref, img))
}

// fakeTagRegistry serves a paginated tag list, counting the pages it hands out.
// A real registry decides its own page size and advertises the next page with a
// Link header; this one does the same so the lister has something to follow.
type fakeTagRegistry struct {
	tags     []string
	pageSize int
	delay    time.Duration

	mu    sync.Mutex
	pages int
}

func newFakeTagRegistry(total, pageSize int) *fakeTagRegistry {
	tags := make([]string, 0, total)
	for idx := range total {
		// Zero-padded so lexical order (what "last" paginates by) is stable.
		tags = append(tags, fmt.Sprintf("1.0.%03d", idx))
	}

	return &fakeTagRegistry{tags: tags, pageSize: pageSize}
}

func (ftr *fakeTagRegistry) ServeHTTP(resp http.ResponseWriter, req *http.Request) {
	if req.URL.Path == "/v2/" {
		resp.WriteHeader(http.StatusOK)

		return
	}

	if !strings.HasSuffix(req.URL.Path, "/tags/list") {
		resp.WriteHeader(http.StatusNotFound)

		return
	}

	ftr.mu.Lock()
	ftr.pages++
	ftr.mu.Unlock()

	time.Sleep(ftr.delay)

	repo := strings.TrimSuffix(strings.TrimPrefix(req.URL.Path, "/v2/"), "/tags/list")
	start := 0

	last := req.URL.Query().Get("last")
	if last != "" {
		for idx, tag := range ftr.tags {
			if tag > last {
				start = idx

				break
			}
		}
	}

	end := min(start+ftr.pageSize, len(ftr.tags))
	page := ftr.tags[start:end]

	if end < len(ftr.tags) {
		resp.Header().Set("Link", fmt.Sprintf(
			`</v2/%s/tags/list?n=%d&last=%s>; rel="next"`,
			repo, ftr.pageSize, page[len(page)-1],
		))
	}

	resp.Header().Set("Content-Type", "application/json")
	resp.WriteHeader(http.StatusOK)

	err := json.NewEncoder(resp).Encode(map[string]any{"name": repo, "tags": page})
	if err != nil {
		panic(err)
	}
}

func (ftr *fakeTagRegistry) pageCount() int {
	ftr.mu.Lock()
	defer ftr.mu.Unlock()

	return ftr.pages
}
