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

package collector

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// filesystemStat is one reading of the filesystem holding a path.
type filesystemStat struct {
	TotalBytes int64
	UsedBytes  int64
}

// statfsFunc reads the filesystem holding path. Injected so the unavailable case -- by far the most
// interesting one, since the agent usually runs in a container that cannot see the host's data
// root -- is testable without arranging an unmounted path.
type statfsFunc func(path string) (filesystemStat, error)

// diskUsageReader is the dockerclient.Client subset a disk sample needs: one read-only query for
// what a prune would free. Kept minimal for the same reason dockerhealth.engineInfoGetter is --
// so the sample can be exercised without a Docker daemon.
type diskUsageReader interface {
	DiskUsage(
		ctx context.Context,
		opts dockerclient.DiskUsageOptions,
	) (*dockerclient.ReclaimableUsage, error)
}

// defaultVolumeInterval matches telemetry.volume_interval's default, for a collector nobody
// configured -- the tests, and any caller that never calls SetVolumeInterval.
const defaultVolumeInterval = 6 * time.Hour

// engineIdentity names the engine and data root a volume figure was measured on.
type engineIdentity struct {
	engineID string
	rootDir  string
}

// heldVolumes is the last measured volume figure and what it belongs to.
//
// Sizing volumes is almost the whole cost of asking the engine what a prune would free, so the
// figure is measured on its own slow cadence and carried between samples. It belongs to one engine:
// a different daemon, or the same daemon on a different data root, never inherits another's bytes.
// A daemon that merely restarted keeps its ID and its volumes, so the figure rightly survives that.
type heldVolumes struct {
	mu       sync.Mutex
	interval time.Duration
	held     bool
	bytes    int64
	at       time.Time
	identity engineIdentity
}

// SetVolumeInterval sets how long a measured volume figure is reused (telemetry.volume_interval).
// Zero turns the engine's reclaimable estimate off altogether; the filesystem half is unaffected.
func (coll *Collector) SetVolumeInterval(interval time.Duration) {
	coll.volumes.mu.Lock()
	defer coll.volumes.mu.Unlock()

	coll.volumes.interval = interval
}

// DiskUsage takes one reading of this host's disk, or returns nil when it could not take one.
//
// Nil means "no reading", never "no disk pressure": a caller that treated an absent sample as zero
// bytes used would report a full disk as empty. The distinction is carried all the way to the
// stored row (migration 038) rather than collapsed here.
//
// Two independent facts are gathered, and they answer different questions. The filesystem reading
// says how much room is left on the disk Docker writes to — what fills it is everything on it, not
// only Docker. The engine's reclaimable figures say how much of Docker's share a prune would
// release. An operator deciding whether to prune needs both: a prune that frees 2 GiB is only
// interesting against how much is actually missing.
func (coll *Collector) DiskUsage(ctx context.Context) *wire.DiskTelemetry {
	snap := coll.probe.Snapshot()
	if !snap.Available || snap.Info == nil {
		// Docker is unreachable, so there is neither a data root to measure nor an engine to ask.
		// Reporting an unavailable reading would be a claim about the host; reporting none is the
		// truth, and the agent's Docker health already says why. Whatever engine answers next is
		// not known to be the one the held volume figure came from, so it is measured afresh.
		coll.volumes.drop()

		return nil
	}

	identity := engineIdentity{engineID: snap.Info.EngineID, rootDir: snap.Info.DockerRootDir}

	sample := &wire.DiskTelemetry{
		DockerRootDir: identity.rootDir,
		CollectedAt:   coll.now().UTC(),
	}

	readFilesystem(sample, coll.statfs)
	coll.readReclaimable(ctx, sample, identity)

	return sample
}

// readFilesystem fills in the disk figures, leaving Available false when the path cannot be read.
//
// A failure here is logged at debug rather than warn: an agent running in a container without the
// host's data root mounted is a supported deployment, not a fault, and it would otherwise warn on
// every sample for the life of the process.
func readFilesystem(sample *wire.DiskTelemetry, statfs statfsFunc) {
	if sample.DockerRootDir == "" {
		return
	}

	stat, err := statfs(sample.DockerRootDir)
	if err != nil {
		logger.L().Debug("disk telemetry: data root not readable",
			slog.String("path", sample.DockerRootDir),
			slog.String("err", err.Error()),
		)

		return
	}

	sample.Available = true
	sample.TotalBytes = stat.TotalBytes
	sample.UsedBytes = stat.UsedBytes
}

// readReclaimable fills in what a prune would free, leaving it absent when the engine could not say.
// Absent rather than zero: zero is the answer "a prune would free nothing", which is a claim.
//
// The volume figure is reused while it is younger than the interval, and otherwise measured in the
// same call as the rest, so a present estimate always carries a measured volume figure and is never
// partial. A failed volume-inclusive call clears the held figure: the next sample measures again
// rather than carrying a stale figure past a failure.
//
// A failed query leaves the sample otherwise intact: the filesystem reading is the more important
// half and does not depend on this one, and sending nothing because the engine was busy would lose
// both.
func (coll *Collector) readReclaimable(
	ctx context.Context,
	sample *wire.DiskTelemetry,
	identity engineIdentity,
) {
	now := coll.now()

	reuse, heldBytes, enabled := coll.volumes.reusable(identity, now)
	if !enabled {
		return
	}

	usage, err := coll.diskUsage.DiskUsage(ctx, dockerclient.DiskUsageOptions{Volumes: !reuse})
	if err != nil {
		if !reuse {
			coll.volumes.drop()
		}

		logger.L().Debug("disk telemetry: engine could not report reclaimable space",
			slog.String("err", err.Error()),
		)

		return
	}

	volumes := heldBytes
	if !reuse {
		volumes = usage.Volumes
		coll.volumes.store(identity, volumes, now)
	}

	sample.Reclaimable = &wire.ReclaimableBytes{
		Images:     usage.Images,
		Containers: usage.Containers,
		Volumes:    volumes,
		BuildCache: usage.BuildCache,
	}
}

// reusable reports whether the held figure may stand in for a measurement at now, and what it is.
// enabled is false when the interval is zero and the engine is not to be asked at all. A figure
// held for another engine or data root is dropped here, before anything could report it.
func (hv *heldVolumes) reusable(
	identity engineIdentity,
	now time.Time,
) (reuse bool, bytes int64, enabled bool) {
	hv.mu.Lock()
	defer hv.mu.Unlock()

	if hv.interval <= 0 {
		return false, 0, false
	}

	if hv.held && hv.identity != identity {
		hv.held = false
	}

	if hv.held && now.Sub(hv.at) < hv.interval {
		return true, hv.bytes, true
	}

	return false, 0, true
}

// store records a volume figure measured at measuredAt on identity's engine.
func (hv *heldVolumes) store(identity engineIdentity, bytes int64, measuredAt time.Time) {
	hv.mu.Lock()
	defer hv.mu.Unlock()

	hv.held = true
	hv.bytes = bytes
	hv.at = measuredAt
	hv.identity = identity
}

// drop forgets the held figure, so the next sample measures volumes again.
func (hv *heldVolumes) drop() {
	hv.mu.Lock()
	defer hv.mu.Unlock()

	hv.held = false
}
