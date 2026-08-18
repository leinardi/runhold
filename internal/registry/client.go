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
	"sync"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/name"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/google/go-containerregistry/pkg/v1/types"

	"github.com/leinardi/runhold/internal/image"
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
}

// Client resolves image digests from remote registries.
type Client interface {
	// ResolveDigest fetches the current digest for the given image reference and
	// platform.  For multi-arch images, Digest holds the platform-specific manifest
	// digest and IndexDigest holds the top-level index digest.
	ResolveDigest(ctx context.Context, ref image.Ref, platform Platform) (RemoteDigest, error)
}

// New returns a Client backed by go-containerregistry.
// cacheTTL controls how long resolved digests are cached; 0 uses the default TTL (5 minutes).
//
//nolint:ireturn // Client is the stable API boundary; concrete type is unexported
func New(creds *CredentialStore, cacheTTL time.Duration) Client {
	if cacheTTL == 0 {
		cacheTTL = defaultCacheTTL
	}

	return &registryClient{
		creds: creds,
		cache: newDigestCache(cacheTTL, time.Now),
	}
}

// registryClient is the default Client implementation.
type registryClient struct {
	creds *CredentialStore
	cache *digestCache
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

	desc, err := remote.Get(nameRef, remote.WithAuth(auth), remote.WithContext(ctx))
	if err != nil {
		return RemoteDigest{}, classifyError(err, matched, ref.Registry)
	}

	result, err := resolveDescriptor(desc, platform, matched, ref.Registry)
	if err != nil {
		return RemoteDigest{}, err
	}

	result.Anonymous = !matched

	return result, nil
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

	return RemoteDigest{Digest: desc.Digest.String()}, nil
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

	for idx := range manifest.Manifests {
		entry := &manifest.Manifests[idx]
		if entry.Platform == nil {
			continue
		}

		if !platformMatches(entry.Platform, platform) {
			continue
		}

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
