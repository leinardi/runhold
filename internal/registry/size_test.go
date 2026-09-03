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
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	gcrname "github.com/google/go-containerregistry/pkg/name"
	gcrreg "github.com/google/go-containerregistry/pkg/registry"
	v1 "github.com/google/go-containerregistry/pkg/v1"
	"github.com/google/go-containerregistry/pkg/v1/empty"
	"github.com/google/go-containerregistry/pkg/v1/mutate"
	"github.com/google/go-containerregistry/pkg/v1/random"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/registry"
)

// declaredSize is what the registry says it would have to send: the config blob plus every layer,
// exactly as the manifest declares them. The test computes it from the image it pushed rather than
// hard-coding a number, so it stays true whatever random.Image produces.
func declaredSize(t *testing.T, img v1.Image) int64 {
	t.Helper()

	manifest, err := img.Manifest()
	require.NoError(t, err)

	total := manifest.Config.Size
	for idx := range manifest.Layers {
		total += manifest.Layers[idx].Size
	}

	return total
}

// countingRegistry counts the requests that reach the registry behind it, which is how a cache hit
// is told from a repeat fetch.
type countingRegistry struct {
	inner http.Handler

	mu       sync.Mutex
	requests int
}

func (reg *countingRegistry) ServeHTTP(resp http.ResponseWriter, req *http.Request) {
	reg.mu.Lock()
	reg.requests++
	reg.mu.Unlock()

	reg.inner.ServeHTTP(resp, req)
}

func (reg *countingRegistry) count() int {
	reg.mu.Lock()
	defer reg.mu.Unlock()

	return reg.requests
}

func (reg *countingRegistry) reset() {
	reg.mu.Lock()
	defer reg.mu.Unlock()

	reg.requests = 0
}

func resolveAgainst(t *testing.T, refStr string, platform registry.Platform) registry.RemoteDigest {
	t.Helper()

	ref, err := image.Parse(refStr)
	require.NoError(t, err)

	resolved, err := registry.New(nil, 0).ResolveDigest(context.Background(), ref, platform)
	require.NoError(t, err)

	return resolved
}

// TestResolveDigest_SizesASingleArchImage: the manifest for a plain image is already in the
// descriptor the digest came from, so the size costs no second request — and it is the sum the
// registry itself would transfer, not the size of the manifest document.
func TestResolveDigest_SizesASingleArchImage(t *testing.T) {
	t.Parallel()

	regSrv := httptest.NewServer(gcrreg.New())
	t.Cleanup(regSrv.Close)

	regAddr := strings.TrimPrefix(regSrv.URL, "http://")
	refStr := regAddr + "/test/app:1.0.0"

	img, err := random.Image(4096, 3)
	require.NoError(t, err)

	gcrRef, err := gcrname.ParseReference(refStr)
	require.NoError(t, err)
	require.NoError(t, remote.Write(gcrRef, img))

	resolved := resolveAgainst(t, refStr, registry.Platform{OS: "linux", Arch: "amd64"})

	assert.Equal(t, declaredSize(t, img), resolved.SizeBytes)
	assert.NotEmpty(t, resolved.Digest, "the digest is the answer a refresh depends on")
}

// TestResolveDigest_SizesThePlatformItResolved is the point of putting the size beside the
// platform digest: an index carries one image per platform, they weigh different amounts, and the
// index entry only declares the size of the child *manifest*, not of the image it describes.
func TestResolveDigest_SizesThePlatformItResolved(t *testing.T) {
	t.Parallel()

	regSrv := httptest.NewServer(gcrreg.New())
	t.Cleanup(regSrv.Close)

	regAddr := strings.TrimPrefix(regSrv.URL, "http://")
	refStr := regAddr + "/test/multi:1.0.0"

	amd64Img, err := random.Image(4096, 3)
	require.NoError(t, err)

	arm64Img, err := random.Image(1024, 1)
	require.NoError(t, err)

	idx := mutate.AppendManifests(empty.Index,
		mutate.IndexAddendum{
			Add:        amd64Img,
			Descriptor: v1.Descriptor{Platform: &v1.Platform{OS: "linux", Architecture: "amd64"}},
		},
		mutate.IndexAddendum{
			Add:        arm64Img,
			Descriptor: v1.Descriptor{Platform: &v1.Platform{OS: "linux", Architecture: "arm64"}},
		},
	)

	gcrRef, err := gcrname.ParseReference(refStr)
	require.NoError(t, err)
	require.NoError(t, remote.WriteIndex(gcrRef, idx))

	amd64 := resolveAgainst(t, refStr, registry.Platform{OS: "linux", Arch: "amd64"})
	arm64 := resolveAgainst(t, refStr, registry.Platform{OS: "linux", Arch: "arm64"})

	assert.Equal(t, declaredSize(t, amd64Img), amd64.SizeBytes)
	assert.Equal(t, declaredSize(t, arm64Img), arm64.SizeBytes)
	assert.NotEqual(t, amd64.SizeBytes, arm64.SizeBytes,
		"two platforms of one reference are two different images")
	assert.NotEmpty(t, amd64.IndexDigest, "an index resolution still reports the index digest")
}

// TestResolveDigest_SizeIsCachedWithTheDigest: the extra per-platform manifest fetch an index costs
// happens once per cache lifetime, not once per check, because the whole resolution is cached. The
// image here is an index precisely so that extra fetch is on the path being counted.
func TestResolveDigest_SizeIsCachedWithTheDigest(t *testing.T) {
	t.Parallel()

	counted := &countingRegistry{inner: gcrreg.New()}
	regSrv := httptest.NewServer(counted)
	t.Cleanup(regSrv.Close)

	regAddr := strings.TrimPrefix(regSrv.URL, "http://")
	refStr := regAddr + "/test/multi:1.0.0"

	img, err := random.Image(2048, 2)
	require.NoError(t, err)

	idx := mutate.AppendManifests(empty.Index, mutate.IndexAddendum{
		Add:        img,
		Descriptor: v1.Descriptor{Platform: &v1.Platform{OS: "linux", Architecture: "amd64"}},
	})

	gcrRef, err := gcrname.ParseReference(refStr)
	require.NoError(t, err)
	require.NoError(t, remote.WriteIndex(gcrRef, idx))

	ref, err := image.Parse(refStr)
	require.NoError(t, err)

	client := registry.New(nil, 0)
	platform := registry.Platform{OS: "linux", Arch: "amd64"}

	counted.reset()

	first, err := client.ResolveDigest(context.Background(), ref, platform)
	require.NoError(t, err)
	require.Equal(t, declaredSize(t, img), first.SizeBytes)

	fetches := counted.count()
	assert.Positive(t, fetches, "the first resolution of an index fetches the child manifest")

	counted.reset()

	second, err := client.ResolveDigest(context.Background(), ref, platform)
	require.NoError(t, err)

	assert.Equal(t, first.SizeBytes, second.SizeBytes)
	assert.Zero(t, counted.count(), "a cached resolution must reach the registry not at all")
}
