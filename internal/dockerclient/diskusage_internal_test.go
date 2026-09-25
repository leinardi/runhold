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

package dockerclient

import (
	"testing"

	"github.com/moby/moby/api/types/build"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
)

// The DiskUsage SDK call itself is exercised against a real daemon in test/integration, matching
// the convention in prune_internal_test.go. This covers the arithmetic, which is where the answer
// can be wrong without anything failing.
func TestReclaimableImageBytes(t *testing.T) {
	t.Parallel()

	const gib = int64(1) << 30

	cases := []struct {
		name  string
		usage client.DiskUsageResult
		want  int64
	}{
		{
			// The formula that matters. Two images share a 4 GiB base; one is in use with 1 GiB of
			// its own, the other is not. Summing the unused image's own Size would answer 5 GiB and
			// count the base a second time, when deleting it frees only its own 1 GiB.
			name: "a shared layer is counted once, not once per image",
			usage: client.DiskUsageResult{
				Images: client.ImagesDiskUsage{
					TotalSize: 6 * gib,
					Items: []image.Summary{
						{Size: 5 * gib, SharedSize: 4 * gib, Containers: 1},
						{Size: 5 * gib, SharedSize: 4 * gib, Containers: 0},
					},
				},
			},
			want: 5 * gib,
		},
		{
			name: "an image with no container is entirely reclaimable",
			usage: client.DiskUsageResult{
				Images: client.ImagesDiskUsage{
					TotalSize: 3 * gib,
					Items: []image.Summary{
						{Size: 3 * gib, SharedSize: 0, Containers: 0},
					},
				},
			},
			want: 3 * gib,
		},
		{
			// In use is in use, running or not: removing the image would take the container's own
			// image out from under it.
			name: "an image with a stopped container is not reclaimable",
			usage: client.DiskUsageResult{
				Images: client.ImagesDiskUsage{
					TotalSize: 3 * gib,
					Items: []image.Summary{
						{Size: 3 * gib, SharedSize: 0, Containers: 1},
					},
				},
			},
			want: 0,
		},
		{
			// Docker reports -1 for a size it did not compute. Subtracting it would *add* to the
			// reclaimable total, which is the one direction that misleads an operator.
			name: "an uncomputed size is skipped rather than subtracted",
			usage: client.DiskUsageResult{
				Images: client.ImagesDiskUsage{
					TotalSize: 2 * gib,
					Items: []image.Summary{
						{Size: -1, SharedSize: -1, Containers: 1},
					},
				},
			},
			want: 2 * gib,
		},
		{
			// The two figures come from separate daemon accounting and can disagree. A negative
			// "reclaimable" is not an answer worth showing.
			name: "a disagreement between the totals clamps at zero",
			usage: client.DiskUsageResult{
				Images: client.ImagesDiskUsage{
					TotalSize: gib,
					Items: []image.Summary{
						{Size: 4 * gib, SharedSize: 0, Containers: 1},
					},
				},
			},
			want: 0,
		},
		{
			name:  "an engine with no images has nothing to reclaim",
			usage: client.DiskUsageResult{},
			want:  0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := reclaimableImageBytes(&tc.usage)
			if got != tc.want {
				t.Errorf("reclaimableImageBytes = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestReclaimableBuildCacheBytes(t *testing.T) {
	t.Parallel()

	const gib = int64(1) << 30

	cases := []struct {
		name  string
		usage client.DiskUsageResult
		want  int64
	}{
		{
			// The formula that matters. `docker buildx du` splits this engine's cache into shared
			// and private; only the private half is disk that a prune gives back, because the
			// shared half is image layers LayersSize already counted for the Images figure.
			name: "a shared record is left to the image figure that already counted it",
			usage: client.DiskUsageResult{
				BuildCache: client.BuildCacheDiskUsage{
					Items: []build.CacheRecord{
						{Size: 6 * gib, Shared: true},
						{Size: 3 * gib, Shared: false},
					},
				},
			},
			want: 3 * gib,
		},
		{
			name: "an unused private record is reclaimable",
			usage: client.DiskUsageResult{
				BuildCache: client.BuildCacheDiskUsage{
					Items: []build.CacheRecord{
						{Size: 2 * gib},
					},
				},
			},
			want: 2 * gib,
		},
		{
			// In use is in use: an active build is still holding it.
			name: "a record in use is not reclaimable",
			usage: client.DiskUsageResult{
				BuildCache: client.BuildCacheDiskUsage{
					Items: []build.CacheRecord{
						{Size: 2 * gib, InUse: true},
					},
				},
			},
			want: 0,
		},
		{
			// A record can be both, and either reason alone is enough to skip it.
			name: "a record both in use and shared is skipped once",
			usage: client.DiskUsageResult{
				BuildCache: client.BuildCacheDiskUsage{
					Items: []build.CacheRecord{
						{Size: 2 * gib, InUse: true, Shared: true},
					},
				},
			},
			want: 0,
		},
		{
			// Most records on a real engine weigh nothing; a negative would be the daemon
			// declining to say, and neither should move the total.
			name: "records with no size of their own contribute nothing",
			usage: client.DiskUsageResult{
				BuildCache: client.BuildCacheDiskUsage{
					Items: []build.CacheRecord{
						{Size: 0},
						{Size: -1},
						{Size: gib},
					},
				},
			},
			want: gib,
		},
		{
			name:  "an engine with no build cache has nothing to reclaim",
			usage: client.DiskUsageResult{},
			want:  0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := reclaimableBuildCacheBytes(&tc.usage)
			if got != tc.want {
				t.Errorf("reclaimableBuildCacheBytes = %d, want %d", got, tc.want)
			}
		})
	}
}

// TestDiskUsageRequest: the volume category is the expensive one, so it is asked for only when the
// caller says so -- and the three cheap categories are asked for either way. Every request is
// verbose, because an API 1.52+ daemon lists no objects without it and every figure here is
// computed from the objects.
func TestDiskUsageRequest(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		opts DiskUsageOptions
		want client.DiskUsageOptions
	}{
		{
			name: "without volumes the daemon is not asked to size them",
			opts: DiskUsageOptions{Volumes: false},
			want: client.DiskUsageOptions{
				Containers: true,
				Images:     true,
				BuildCache: true,
				Volumes:    false,
				Verbose:    true,
			},
		},
		{
			name: "with volumes all four categories are one call",
			opts: DiskUsageOptions{Volumes: true},
			want: client.DiskUsageOptions{
				Containers: true,
				Images:     true,
				BuildCache: true,
				Volumes:    true,
				Verbose:    true,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := diskUsageRequest(tc.opts)
			if got != tc.want {
				t.Errorf("diskUsageRequest(%+v) = %+v, want %+v", tc.opts, got, tc.want)
			}
		})
	}
}
