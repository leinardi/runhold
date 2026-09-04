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
	DiskUsage(ctx context.Context) (*dockerclient.ReclaimableUsage, error)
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
		// truth, and the agent's Docker health already says why.
		return nil
	}

	return diskTelemetry(ctx, snap.Info.DockerRootDir, coll.statfs, coll.diskUsage)
}

// diskTelemetry assembles one sample from the two sources, neither of which can fail the other.
func diskTelemetry(
	ctx context.Context,
	rootDir string,
	statfs statfsFunc,
	usage diskUsageReader,
) *wire.DiskTelemetry {
	sample := &wire.DiskTelemetry{
		DockerRootDir: rootDir,
		CollectedAt:   time.Now().UTC(),
	}

	readFilesystem(sample, statfs)
	readReclaimable(ctx, sample, usage)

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
// A failed query leaves the sample otherwise intact: the filesystem reading is the more important
// half and does not depend on this one, and sending nothing because the engine was busy would lose
// both.
func readReclaimable(ctx context.Context, sample *wire.DiskTelemetry, reader diskUsageReader) {
	usage, err := reader.DiskUsage(ctx)
	if err != nil {
		logger.L().Debug("disk telemetry: engine could not report reclaimable space",
			slog.String("err", err.Error()),
		)

		return
	}

	sample.Reclaimable = &wire.ReclaimableBytes{
		Images:     usage.Images,
		Containers: usage.Containers,
		Volumes:    usage.Volumes,
		BuildCache: usage.BuildCache,
	}
}
