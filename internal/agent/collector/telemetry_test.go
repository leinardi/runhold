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
	"errors"
	"testing"

	"github.com/leinardi/runhold/internal/agent/dockerhealth"
	"github.com/leinardi/runhold/internal/dockerclient"
)

// These tests live in the package rather than beside it: the disk sample is assembled from two
// sources that must not be able to fail each other, and both seams are unexported.
var (
	errNoEngine = errors.New("engine unreachable")
	// errNoPath is what statfs returns for a path the agent cannot see -- the ordinary case for an
	// agent in a container without the host's data root mounted into it.
	errNoPath = errors.New("no such file or directory")
)

type fakeUsage struct {
	usage *dockerclient.ReclaimableUsage
	err   error
}

func (f fakeUsage) DiskUsage(_ context.Context) (*dockerclient.ReclaimableUsage, error) {
	return f.usage, f.err
}

func okStatfs(_ string) (filesystemStat, error) {
	const (
		total = 500 * 1000 * 1000 * 1000
		used  = 420 * 1000 * 1000 * 1000
	)

	return filesystemStat{TotalBytes: total, UsedBytes: used}, nil
}

func failingStatfs(_ string) (filesystemStat, error) {
	return filesystemStat{}, errNoPath
}

func fullUsage() fakeUsage {
	return fakeUsage{usage: &dockerclient.ReclaimableUsage{
		Images:     4,
		Containers: 3,
		Volumes:    2,
		BuildCache: 1,
	}}
}

// TestDiskTelemetry_ReportsBothHalves: the two readings answer different questions — how full the
// disk is, and how much of Docker's share a prune would free — and an operator deciding whether to
// prune needs both.
func TestDiskTelemetry_ReportsBothHalves(t *testing.T) {
	t.Parallel()

	sample := diskTelemetry(context.Background(), "/var/lib/docker", okStatfs, fullUsage())

	if !sample.Available {
		t.Fatal("a readable data root must produce an available reading")
	}

	if sample.TotalBytes == 0 || sample.UsedBytes == 0 {
		t.Errorf("total/used = %d/%d, want the filesystem's own figures",
			sample.TotalBytes, sample.UsedBytes)
	}

	if sample.Reclaimable == nil || sample.Reclaimable.Total() != 10 {
		t.Errorf("reclaimable = %+v, want the sum of the four categories (10)", sample.Reclaimable)
	}

	if sample.DockerRootDir != "/var/lib/docker" {
		t.Errorf("dockerRootDir = %q, want the path the reading was taken at", sample.DockerRootDir)
	}

	if sample.CollectedAt.IsZero() {
		t.Error("a sample must carry when it was taken — it rides several heartbeats")
	}
}

// TestDiskTelemetry_UnreadableRootIsUnavailableNotEmpty is the case that actually happens: the
// agent runs in a container and the host's data root is not mounted into it. Reporting zero bytes
// would render as a disk that is entirely empty, so the reading says it could not be taken — and
// still names the path, because "cannot see /var/lib/docker" tells an operator what to mount.
func TestDiskTelemetry_UnreadableRootIsUnavailableNotEmpty(t *testing.T) {
	t.Parallel()

	sample := diskTelemetry(context.Background(), "/var/lib/docker", failingStatfs, fullUsage())

	if sample.Available {
		t.Fatal("an unreadable data root must not report an available reading")
	}

	if sample.TotalBytes != 0 || sample.UsedBytes != 0 {
		t.Errorf("total/used = %d/%d, want no figures at all when nothing was measured",
			sample.TotalBytes, sample.UsedBytes)
	}

	if sample.DockerRootDir != "/var/lib/docker" {
		t.Errorf("dockerRootDir = %q, want the path that could not be read", sample.DockerRootDir)
	}

	// The engine could still answer, and its answer is independent of the mount.
	if sample.Reclaimable == nil || sample.Reclaimable.Total() != 10 {
		t.Errorf("reclaimable = %+v, want the engine's answer despite the unreadable mount",
			sample.Reclaimable)
	}
}

// TestDiskTelemetry_EngineFailureKeepsTheFilesystemReading: the halves come from different sources,
// so a busy engine must not cost the reading that did succeed.
func TestDiskTelemetry_EngineFailureKeepsTheFilesystemReading(t *testing.T) {
	t.Parallel()

	sample := diskTelemetry(
		context.Background(),
		"/var/lib/docker",
		okStatfs,
		fakeUsage{err: errNoEngine},
	)

	if !sample.Available || sample.TotalBytes == 0 {
		t.Error("an engine failure must not discard the filesystem reading")
	}

	// Absent, not zero: zero is the answer "a prune would free nothing", which nobody established.
	if sample.Reclaimable != nil {
		t.Errorf("reclaimable = %+v, want it absent when the engine did not answer",
			sample.Reclaimable)
	}
}

// TestDiskTelemetry_NoRootDirTakesNoReading: an engine that reports no data root gives nothing to
// statfs, and statfs("") would fail anyway — the point is that it is not attempted.
func TestDiskTelemetry_NoRootDirTakesNoReading(t *testing.T) {
	t.Parallel()

	called := false
	statfs := func(path string) (filesystemStat, error) {
		called = true

		return okStatfs(path)
	}

	sample := diskTelemetry(context.Background(), "", statfs, fullUsage())

	if called {
		t.Error("no data root means nothing to measure; statfs must not be called")
	}

	if sample.Available {
		t.Error("a sample with no data root must not report an available reading")
	}
}

// TestDiskUsage_NoSampleWhileDockerIsUnreachable: nil means "no reading", and it has to stay
// distinguishable from a reading that was taken and came back unavailable. With Docker down there
// is neither a data root to measure nor an engine to ask, and the agent's Docker health already
// says why.
func TestDiskUsage_NoSampleWhileDockerIsUnreachable(t *testing.T) {
	t.Parallel()

	coll := New(nil, dockerhealth.New(nil))

	if sample := coll.DiskUsage(context.Background()); sample != nil {
		t.Errorf("DiskUsage = %+v, want nil while Docker is unreachable", sample)
	}
}
