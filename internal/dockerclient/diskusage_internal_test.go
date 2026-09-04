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

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/image"
)

// The DiskUsage SDK call itself is exercised against a real daemon in test/integration, matching
// the convention in prune_internal_test.go. This covers the arithmetic, which is where the answer
// can be wrong without anything failing.
func TestReclaimableImageBytes(t *testing.T) {
	t.Parallel()

	const gib = int64(1) << 30

	cases := []struct {
		name  string
		usage types.DiskUsage
		want  int64
	}{
		{
			// The formula that matters. Two images share a 4 GiB base; one is in use with 1 GiB of
			// its own, the other is not. Summing the unused image's own Size would answer 5 GiB and
			// count the base a second time, when deleting it frees only its own 1 GiB.
			name: "a shared layer is counted once, not once per image",
			usage: types.DiskUsage{
				LayersSize: 6 * gib,
				Images: []*image.Summary{
					{Size: 5 * gib, SharedSize: 4 * gib, Containers: 1},
					{Size: 5 * gib, SharedSize: 4 * gib, Containers: 0},
				},
			},
			want: 5 * gib,
		},
		{
			name: "an image with no container is entirely reclaimable",
			usage: types.DiskUsage{
				LayersSize: 3 * gib,
				Images: []*image.Summary{
					{Size: 3 * gib, SharedSize: 0, Containers: 0},
				},
			},
			want: 3 * gib,
		},
		{
			// In use is in use, running or not: removing the image would take the container's own
			// image out from under it.
			name: "an image with a stopped container is not reclaimable",
			usage: types.DiskUsage{
				LayersSize: 3 * gib,
				Images: []*image.Summary{
					{Size: 3 * gib, SharedSize: 0, Containers: 1},
				},
			},
			want: 0,
		},
		{
			// Docker reports -1 for a size it did not compute. Subtracting it would *add* to the
			// reclaimable total, which is the one direction that misleads an operator.
			name: "an uncomputed size is skipped rather than subtracted",
			usage: types.DiskUsage{
				LayersSize: 2 * gib,
				Images: []*image.Summary{
					{Size: -1, SharedSize: -1, Containers: 1},
				},
			},
			want: 2 * gib,
		},
		{
			// The two figures come from separate daemon accounting and can disagree. A negative
			// "reclaimable" is not an answer worth showing.
			name: "a disagreement between the totals clamps at zero",
			usage: types.DiskUsage{
				LayersSize: gib,
				Images: []*image.Summary{
					{Size: 4 * gib, SharedSize: 0, Containers: 1},
				},
			},
			want: 0,
		},
		{
			name:  "an engine with no images has nothing to reclaim",
			usage: types.DiskUsage{},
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
