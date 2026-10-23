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

// Package registry provides a controller-side HTTP client for resolving image
// digests against remote registries.  All credential material is file-backed and
// is never logged, stored, or returned to API callers.
package registry

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/types"
	"golang.org/x/sync/semaphore"

	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/platformname"
	"github.com/leinardi/runhold/internal/registry/hostnorm"
)

const defaultCacheTTL = 5 * time.Minute

// Platform identifies the OS, architecture, and optional variant of a container image.
type Platform struct {
	OS      string // e.g. "linux"
	Arch    string // e.g. "amd64", "arm64", "arm"
	Variant string // e.g. "v7", "v8" — populated for multi-variant arch families (arm)
}

// String returns "os/arch" or "os/arch/variant" for use in cache keys and log messages.
func (pl Platform) String() string {
	if pl.Variant != "" {
		return pl.OS + "/" + pl.Arch + "/" + pl.Variant
	}

	return pl.OS + "/" + pl.Arch
}

// NormalizePlatform is the platform an OS and architecture name in the spelling image indexes use.
// Docker reports a node's and an engine's architecture as the kernel does (x86_64, aarch64,
// armv7l), and an index lists amd64, arm64 and arm with variant v7: matched as given, a node's
// platform would find no manifest, and its check row would never meet the one a scan writes.
func NormalizePlatform(osName, arch string) Platform {
	normOS, normArch, variant := platformname.Normalize(osName, arch)

	return Platform{OS: normOS, Arch: normArch, Variant: variant}
}

// RemoteDigest is the result of a remote digest resolution.
type RemoteDigest struct {
	// Digest is the platform-specific manifest digest.  For single-arch images
	// this equals IndexDigest.
	Digest string
	// IndexDigest is the top-level manifest list digest.  Empty for single-arch images.
	IndexDigest string
	// Anonymous is true when this successful resolution used no matched
	// credential — the registry accepted an anonymous request rather than one
	// authenticated against a configured entry (images.md §9.10.2).
	Anonymous bool
	// SizeBytes is the download size this platform's manifest declares: the
	// config blob plus every layer. It is registry-side and compressed, so it is
	// not what the image occupies on a node — layers are shared there, and only
	// the node can answer that.
	//
	// Zero means the size was not established. Sizing is informational and never
	// worth failing a digest resolution over, so a manifest that could not be
	// read for size leaves this at zero and the resolution succeeds regardless.
	SizeBytes int64
}

// Client resolves image digests from remote registries.
type Client interface {
	// ResolveDigest fetches the current digest for the given image reference and
	// platform.  For multi-arch images, Digest holds the platform-specific manifest
	// digest and IndexDigest holds the top-level index digest.
	ResolveDigest(ctx context.Context, ref image.Ref, platform Platform) (RemoteDigest, error)
}

// TagLister lists the tags a repository currently publishes.  It is a separate
// interface from Client on purpose: digest resolution is on the path of a
// same-reference refresh, tag listing never is, and keeping them apart means a
// tag-list failure cannot be mistaken for a digest failure — and that every
// existing Client fake keeps compiling.
type TagLister interface {
	// ListTags returns every tag of the repository ref belongs to.  The tag on
	// ref itself is irrelevant; only the registry and repository are used.
	ListTags(ctx context.Context, ref image.Ref) ([]string, error)
}

// Option customizes a Client at construction time.
type Option func(*registryClient)

// WithTagHardLimit caps how many tags ListTags will accumulate before it gives
// up on a repository.  A limit of 0 or less keeps the default.
func WithTagHardLimit(limit int) Option {
	return func(rgc *registryClient) {
		if limit > 0 {
			rgc.tagHardLimit = limit
		}
	}
}

// WithBackoffStore replaces the in-memory host-backoff store with a durable one,
// so a backoff a registry asked for survives a controller restart.
func WithBackoffStore(store BackoffStore) Option {
	return func(rgc *registryClient) {
		if store != nil {
			rgc.backoff = store
		}
	}
}

// WithClock replaces the clock used for cache expiry and host backoff.
func WithClock(nowFn func() time.Time) Option {
	return func(rgc *registryClient) {
		if nowFn != nil {
			rgc.now = nowFn
			rgc.cache.nowFn = nowFn
		}
	}
}

// New returns a Client backed by go-containerregistry.
// cacheTTL controls how long resolved digests are cached; 0 uses the default TTL (5 minutes).
//
//nolint:ireturn // Client is the stable API boundary; concrete type is unexported
func New(creds *CredentialStore, cacheTTL time.Duration, opts ...Option) Client {
	if cacheTTL == 0 {
		cacheTTL = defaultCacheTTL
	}

	client := &registryClient{
		creds:        creds,
		cache:        newDigestCache(cacheTTL, time.Now),
		gates:        newHostGates(),
		backoff:      NewMemoryBackoffStore(),
		now:          time.Now,
		tagHardLimit: defaultTagHardLimit,
	}

	for _, opt := range opts {
		opt(client)
	}

	return client
}

// TagListerFrom returns the TagLister behind a Client, when that Client has one.
// The two interfaces are separate but the default implementation satisfies both,
// so callers that need tag listing ask for it here rather than through a second
// constructor that would build a second per-host gate.
//
//nolint:ireturn // mirrors New: the interface is the boundary callers hold
func TagListerFrom(client Client) (TagLister, bool) {
	lister, ok := client.(TagLister)

	return lister, ok
}

// registryClient is the default Client implementation.
type registryClient struct {
	creds        *CredentialStore
	cache        *digestCache
	gates        *hostGates
	backoff      BackoffStore
	now          func() time.Time
	tagHardLimit int
}

func (rc *registryClient) ResolveDigest(
	ctx context.Context,
	ref image.Ref,
	platform Platform,
) (RemoteDigest, error) {
	// Digest-only references (e.g. nginx@sha256:...) have no mutable tag to
	// re-resolve. The engine classifies these as pinned before reaching here;
	// this guard defends against callers that bypass that check.
	if !ref.HasTag {
		return RemoteDigest{}, fmt.Errorf(
			"%w: digest-only reference %q cannot be re-resolved; the declared digest is the intent",
			ErrManifestMismatch,
			image.BaseRef(ref),
		)
	}

	cacheKey := image.BaseRef(ref) + "|" + platform.String()

	if cached, ok := rc.cache.get(cacheKey); ok {
		return cached, nil
	}

	result, err := rc.fetchDigest(ctx, ref, platform)
	if err != nil {
		return RemoteDigest{}, err
	}

	rc.cache.set(cacheKey, result)

	return result, nil
}

// fetchDigest performs the actual HTTP call(s) to the registry.
//
// Flow:
//  1. Parse the base reference (registry/repository:tag) as a go-containerregistry name.
//  2. Call remote.Get to fetch the manifest descriptor; one HTTP round-trip.
//  3. For OCI image index / Docker manifest lists: iterate entries to find the
//     platform-specific digest and report both the index digest and platform digest.
//  4. For single-arch images: the descriptor digest is the only digest.
func (rc *registryClient) fetchDigest(
	ctx context.Context,
	ref image.Ref,
	platform Platform,
) (RemoteDigest, error) {
	nameRef, err := name.ParseReference(image.BaseRef(ref))
	if err != nil {
		return RemoteDigest{}, fmt.Errorf("parse reference: %w", err)
	}

	auth := authn.Anonymous
	matched := false

	if rc.creds != nil {
		auth, matched = rc.creds.AuthFor(ref.Registry)
	}

	release, err := rc.gates.acquire(ctx, ref.Registry)
	if err != nil {
		return RemoteDigest{}, err
	}
	defer release()

	desc, err := remote.Get(
		nameRef,
		remote.WithAuth(auth),
		remote.WithContext(ctx),
		remote.WithTransport(rc.throttled(ref.Registry, ClassManifests, remote.DefaultTransport)),
	)
	if err != nil {
		return RemoteDigest{}, classifyError(err, matched, ref.Registry)
	}

	result, err := resolveDescriptor(desc, platform, matched, ref.Registry)
	if err != nil {
		return RemoteDigest{}, err
	}

	result.Anonymous = !matched

	// An index's per-platform size costs a second manifest GET, which this path cannot afford to
	// wait on indefinitely: a same-reference refresh asks for the digest immediately before acting,
	// and this call still holds the host's gate slot. The size gets its own short deadline, and a
	// size that misses it is simply not reported.
	if result.IndexDigest != "" && result.SizeBytes == 0 {
		result.SizeBytes = rc.childManifestSize(ctx, nameRef, result.Digest, auth, ref.Registry)
	}

	return result, nil
}

// sizeFetchTimeout bounds the one extra manifest fetch an index's size costs. Short on purpose:
// the number is informational, the caller may be a refresh decision, and the host gate is held
// throughout.
const sizeFetchTimeout = 3 * time.Second

// childManifestSize fetches one platform's manifest out of an index and sums what the registry
// would send for it.
//
// Best-effort in every direction: a parse failure, a refused request, a host already in backoff or
// the deadline above all yield zero, which the caller stores as "unknown". The digest this size
// describes has already been resolved by the time this runs, so nothing here can turn a successful
// resolution into a failed one.
func (rc *registryClient) childManifestSize(
	ctx context.Context,
	nameRef name.Reference,
	digest string,
	auth authn.Authenticator,
	host string,
) int64 {
	childRef, err := name.NewDigest(nameRef.Context().Name() + "@" + digest)
	if err != nil {
		return 0
	}

	sizeCtx, cancel := context.WithTimeout(ctx, sizeFetchTimeout)
	defer cancel()

	desc, err := remote.Get(
		childRef,
		remote.WithAuth(auth),
		remote.WithContext(sizeCtx),
		remote.WithTransport(rc.throttled(host, ClassManifests, remote.DefaultTransport)),
	)
	if err != nil {
		return 0
	}

	return descriptorSize(desc)
}

// throttled wraps base so that 429s from this host and operation class are
// remembered, and so a host already in backoff is refused before a request is
// made.  The classes are separate keys: release detection being throttled must
// never refuse the digest resolution a same-reference refresh depends on.
func (rc *registryClient) throttled(
	host string,
	class OpClass,
	base http.RoundTripper,
) http.RoundTripper {
	return &throttleTransport{
		base:  base,
		store: rc.backoff,
		host:  host,
		class: class,
		now:   rc.now,
	}
}

// resolveDescriptor extracts digests from a remote.Descriptor.
// For manifest lists / image indexes it finds the platform-specific entry;
// for plain images the descriptor digest is returned directly. matched and
// host are threaded through to classify a decode failure consistently with
// the initial fetch, though a decode error is not itself an auth failure.
func resolveDescriptor(
	desc *remote.Descriptor,
	platform Platform,
	matched bool,
	host string,
) (RemoteDigest, error) {
	mediaType := desc.MediaType

	if mediaType == types.OCIImageIndex || mediaType == types.DockerManifestList {
		return resolveIndexDigest(desc, platform, matched, host)
	}

	// Single-arch: the manifest this descriptor already carries is the platform's own, so its
	// sizes are read from bytes already in hand — no second request.
	return RemoteDigest{
		Digest:    desc.Digest.String(),
		SizeBytes: descriptorSize(desc),
	}, nil
}

// descriptorSize sums the image a descriptor already describes. A descriptor that cannot be read
// as an image leaves the size unknown rather than failing the resolution the digest came from.
func descriptorSize(desc *remote.Descriptor) int64 {
	img, err := desc.Image()
	if err != nil {
		return 0
	}

	return manifestSize(img)
}

// manifestSize sums what the registry would have to send: the config blob plus every layer, as the
// manifest declares them.
//
// Best-effort by design. It is called after the digest — the answer a refresh depends on — has
// already been resolved, and a size that cannot be read is reported as unknown rather than turned
// into a failed check.
func manifestSize(img v1.Image) int64 {
	manifest, err := img.Manifest()
	if err != nil || manifest == nil {
		return 0
	}

	total := manifest.Config.Size
	for idx := range manifest.Layers {
		total += manifest.Layers[idx].Size
	}

	return total
}

func resolveIndexDigest(
	desc *remote.Descriptor,
	platform Platform,
	matched bool,
	host string,
) (RemoteDigest, error) {
	idx, err := desc.ImageIndex()
	if err != nil {
		return RemoteDigest{}, fmt.Errorf("get image index: %w", classifyError(err, matched, host))
	}

	manifest, err := idx.IndexManifest()
	if err != nil {
		return RemoteDigest{}, fmt.Errorf("get index manifest: %w", err)
	}

	indexDigest := desc.Digest.String()

	for pos := range manifest.Manifests {
		entry := &manifest.Manifests[pos]
		if entry.Platform == nil {
			continue
		}

		if !platformMatches(entry.Platform, platform) {
			continue
		}

		// SizeBytes is deliberately left unset here. The index entry declares the size of the child
		// *manifest*, not of the image it describes, so a real size costs one more fetch — which
		// fetchDigest performs on its own deadline, after the digest this resolution exists for is
		// already in hand. The whole RemoteDigest, size included, is then cached under the digest,
		// so that fetch happens once per cache lifetime rather than once per check.
		return RemoteDigest{
			Digest:      entry.Digest.String(),
			IndexDigest: indexDigest,
		}, nil
	}

	return RemoteDigest{}, fmt.Errorf(
		"%w: %s not in index %s",
		ErrManifestMismatch,
		platform,
		indexDigest,
	)
}

// platformMatches reports whether a manifest list entry's platform satisfies want.
// When want.Variant is set, the entry's variant must match exactly (arm/v7 ≠ arm/v8).
// When want.Variant is empty, any variant is accepted (typical for amd64/arm64).
func platformMatches(entry *v1.Platform, want Platform) bool {
	if entry == nil {
		return false
	}

	if entry.OS != want.OS || entry.Architecture != want.Arch {
		return false
	}

	if want.Variant != "" && entry.Variant != want.Variant {
		return false
	}

	return true
}

// hostGates bounds how many registry requests Runhold has in flight against one
// registry at a time.  It is per host rather than global because the limits that
// matter — Docker Hub's pull-rate budget, a self-hosted registry's capacity —
// are per host, and one slow registry must not starve the others.  Digest
// resolution and tag listing share the gate: it bounds load, and load is load
// whichever endpoint produced it.
type hostGates struct {
	mu    sync.Mutex
	gates map[string]*semaphore.Weighted
}

// hostConcurrency is how many concurrent requests one registry host may receive
// (edge-cases.md §15.6, batch-by-registry).
const hostConcurrency = 2

func newHostGates() *hostGates {
	return &hostGates{gates: make(map[string]*semaphore.Weighted)}
}

// gateFor returns the gate for a host, creating it on first use.  The key is the
// canonical host so that every spelling of one registry shares one budget; a
// host that cannot be canonicalized keys off its raw spelling rather than
// failing the request, because a gate is a courtesy, not a correctness gate.
func (hg *hostGates) gateFor(host string) *semaphore.Weighted {
	key, err := hostnorm.Normalize(host)
	if err != nil {
		key = host
	}

	hg.mu.Lock()
	defer hg.mu.Unlock()

	gate, ok := hg.gates[key]
	if !ok {
		gate = semaphore.NewWeighted(hostConcurrency)
		hg.gates[key] = gate
	}

	return gate
}

// acquire blocks until a slot on host is free or ctx is done.
//
// It is not re-entrant: a caller that already holds a slot must not acquire a
// second one for the same host, or hostConcurrency concurrent callers deadlock
// waiting for each other.  Nested registry calls — the per-platform manifest
// fetch inside an index resolution, for instance — run under the slot their
// caller already holds.
func (hg *hostGates) acquire(ctx context.Context, host string) (release func(), err error) {
	gate := hg.gateFor(host)

	err = gate.Acquire(ctx, 1)
	if err != nil {
		return nil, fmt.Errorf("%w: wait for a %s request slot: %w", ErrTransport, host, err)
	}

	return func() { gate.Release(1) }, nil
}

// digestCache is a simple in-memory TTL cache for resolved digests.
// It uses lazy eviction: stale entries are removed only on access.
type digestCache struct {
	mu      sync.RWMutex
	entries map[string]cacheEntry
	ttl     time.Duration
	nowFn   func() time.Time // injectable for testing
}

type cacheEntry struct {
	result    RemoteDigest
	expiresAt time.Time
}

func newDigestCache(ttl time.Duration, nowFn func() time.Time) *digestCache {
	return &digestCache{
		entries: make(map[string]cacheEntry),
		ttl:     ttl,
		nowFn:   nowFn,
	}
}

func (dc *digestCache) get(key string) (RemoteDigest, bool) {
	dc.mu.RLock()
	entry, ok := dc.entries[key]
	dc.mu.RUnlock()

	if !ok || dc.nowFn().After(entry.expiresAt) {
		return RemoteDigest{}, false
	}

	return entry.result, true
}

func (dc *digestCache) set(key string, result RemoteDigest) {
	dc.mu.Lock()
	dc.entries[key] = cacheEntry{
		result:    result,
		expiresAt: dc.nowFn().Add(dc.ttl),
	}
	dc.mu.Unlock()
}
