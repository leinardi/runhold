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
	"context"
	"fmt"

	"github.com/moby/moby/client"
)

// containerStateRunning is Docker's own state string for a running container. A running container's
// writable layer is not reclaimable: pruning does not touch it.
const containerStateRunning = "running"

// ReclaimableUsage is what each prune category would free on this engine, in bytes.
//
// It is a *plan*, not a measurement of the disk: it says what Docker believes it could release,
// which is the number an operator weighs before running a prune. What the filesystem actually has
// free is a separate reading, taken from the filesystem itself.
//
// Every figure is what `docker system df` calls reclaimable, computed the same way: an object still
// in use is not reclaimable, whatever it weighs, and bytes another category already counted are not
// counted again.
type ReclaimableUsage struct {
	Images     int64
	Containers int64
	Volumes    int64
	BuildCache int64
}

// DiskUsageOptions selects what one DiskUsage call measures.
type DiskUsageOptions struct {
	// Volumes includes the volume category. Sizing volumes makes the daemon walk every volume
	// directory, which is almost the whole cost of the call: on a host with 761 volumes it was about
	// 5 s of daemon CPU against 56 ms for the other three categories together. A caller that
	// leaves it out gets Volumes as zero, which it must not report as a measurement.
	Volumes bool
}

// DiskUsage asks the engine what a prune would free, per category.
//
// Read-only: it inspects and never removes. It is one call rather than four because the daemon
// computes the whole answer in one pass, and four calls would describe four different moments. The
// volume category joins that call only when asked for, because of what it costs.
func (cli *Client) DiskUsage(
	ctx context.Context,
	opts DiskUsageOptions,
) (*ReclaimableUsage, error) {
	usage, err := cli.docker.DiskUsage(ctx, diskUsageRequest(opts))
	if err != nil {
		return nil, fmt.Errorf("disk usage: %w", err)
	}

	result := &ReclaimableUsage{}

	result.Images = reclaimableImageBytes(&usage)

	for idx := range usage.Containers.Items {
		cont := &usage.Containers.Items[idx]

		// SizeRw is the writable layer — the only part of a container prune reclaims, since its
		// image layers are shared and counted above.
		if cont.State != containerStateRunning {
			result.Containers += cont.SizeRw
		}
	}

	for _, vol := range usage.Volumes.Items {
		// UsageData is nil when the daemon declined to compute it, which is not zero: a volume of
		// unknown size is left out rather than counted as free space that is not there.
		if vol.UsageData == nil || vol.UsageData.RefCount != 0 {
			continue
		}

		if vol.UsageData.Size > 0 {
			result.Volumes += vol.UsageData.Size
		}
	}

	result.BuildCache = reclaimableBuildCacheBytes(&usage)

	return result, nil
}

// diskUsageRequest is the category list one DiskUsage call asks the daemon for. Every category
// is named, because a request that names none makes the daemon walk them all, volumes included.
//
// Verbose is what makes an API 1.52+ daemon list the objects themselves rather than only its own
// totals. The figures below are computed from those objects, not taken from the daemon's
// Reclaimable, so that they mean the same thing on every engine version: before 1.52 there was no
// daemon total to take, and its formulas differ from ours (it counts a shared image layer as
// reclaimable, for one).
func diskUsageRequest(opts DiskUsageOptions) client.DiskUsageOptions {
	return client.DiskUsageOptions{
		Containers: true,
		Images:     true,
		BuildCache: true,
		Volumes:    opts.Volumes,
		Verbose:    true,
	}
}

// reclaimableBuildCacheBytes is `docker system df`'s own build-cache figure: the unused records
// that hold bytes of their own.
//
// A shared record is skipped because its bytes are image layers the image store still holds, and
// LayersSize already counted them for the Images figure above. Counting them here too would put
// the same bytes in the total twice: on a workstation with a long build history that is easily
// several gigabytes of space the operator will never get back by pruning.
//
// Deliberately a different number from planBuildCachePrune's, for the same reason
// reclaimableImageBytes differs from planImagePrune's. That one answers "how much would this prune
// free", and a build-cache prune really does evict the shared records — the daemon reports their
// size in SpaceReclaimed, so the dry run has to as well or it would not match the real thing. This
// one answers "how much of the disk would come back", which for a shared record is nothing while
// the image survives.
func reclaimableBuildCacheBytes(usage *client.DiskUsageResult) int64 {
	total := int64(0)

	for idx := range usage.BuildCache.Items {
		record := &usage.BuildCache.Items[idx]

		if record.InUse || record.Shared || record.Size <= 0 {
			continue
		}

		total += record.Size
	}

	return total
}

// reclaimableImageBytes is `docker system df`'s own image figure: the total size of all layers on
// disk, minus what the images still in use occupy.
//
// Not the sum of the unused images' sizes, which is the obvious formula and the wrong one: an
// image's Size counts every layer it uses, including layers it shares with other images, so ten
// images on one base would each contribute the base and the total could overstate by a multiple.
// Subtracting the in-use images' exclusive footprint (Size minus SharedSize) from LayersSize counts
// each layer exactly once.
//
// This is deliberately a different number from planImagePrune's: that one answers "how much would
// *this* prune policy free", filtered by protect labels and age, while this answers "how much is
// sitting on the disk unused". A summary that named the second and an action that delivered the
// first would be an operator's problem, so the two are never presented as the same figure.
func reclaimableImageBytes(usage *client.DiskUsageResult) int64 {
	inUse := int64(0)

	for idx := range usage.Images.Items {
		img := &usage.Images.Items[idx]

		// Size is -1 when the daemon did not compute it. Guarded like planImagePrune does, since
		// subtracting a sentinel would inflate the reclaimable total rather than shrink it.
		if img.Containers <= 0 || img.Size <= 0 {
			continue
		}

		exclusive := img.Size
		if img.SharedSize > 0 {
			exclusive -= img.SharedSize
		}

		if exclusive > 0 {
			inUse += exclusive
		}
	}

	// Images.TotalSize is the size of every layer on disk: LayersSize on an API 1.47 daemon, which
	// the client carries over into this field, and the daemon's own image total from 1.52 on.
	//
	// Clamped rather than trusted: the two figures come from separate daemon accounting, and a
	// negative "reclaimable" is a nonsense answer to show an operator.
	return max(usage.Images.TotalSize-inUse, 0)
}
