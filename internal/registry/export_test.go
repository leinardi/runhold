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
	"time"

	v1 "github.com/google/go-containerregistry/pkg/v1"
)

// PlatformMatchesForTest exposes platformMatches for unit testing.
func PlatformMatchesForTest(entry *v1.Platform, want Platform) bool {
	return platformMatches(entry, want)
}

// ClassifyError exposes the internal classifyError function for unit tests.
var ClassifyError = classifyError

// TestDigestCache wraps a digestCache so external tests can exercise its
// TTL logic without the cache type being part of the public API.
type TestDigestCache struct {
	inner *digestCache
}

// NewDigestCacheForTest returns a TestDigestCache with an injectable clock.
func NewDigestCacheForTest(ttl time.Duration, nowFn func() time.Time) *TestDigestCache {
	return &TestDigestCache{inner: newDigestCache(ttl, nowFn)}
}

// Get is the test-visible wrapper around digestCache.get.
func (dc *TestDigestCache) Get(key string) (RemoteDigest, bool) {
	return dc.inner.get(key)
}

// Set is the test-visible wrapper around digestCache.set.
func (dc *TestDigestCache) Set(key string, result RemoteDigest) {
	dc.inner.set(key, result)
}
