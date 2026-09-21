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
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/agent/dockerhealth"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// These tests live in the package rather than beside it: the disk sample is assembled from two
// sources that must not be able to fail each other, and both seams are unexported.
var (
	errNoEngine = errors.New("engine unreachable")
	// errNoPath is what statfs returns for a path the agent cannot see -- the ordinary case for an
	// agent in a container without the host's data root mounted into it.
	errNoPath = errors.New("no such file or directory")
)

const (
	testRootDir  = "/var/lib/docker"
	testEngineID = "engine-a"
)

// fakeUsage answers DiskUsage and records what each call asked for. Volumes it reports only when
// asked, like the daemon: a call without the volume type has no volume figure to give.
type fakeUsage struct {
	mu      sync.Mutex
	usage   dockerclient.ReclaimableUsage
	err     error
	asked   []dockerclient.DiskUsageOptions
	volumes int64
}

func (f *fakeUsage) DiskUsage(
	_ context.Context,
	opts dockerclient.DiskUsageOptions,
) (*dockerclient.ReclaimableUsage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.asked = append(f.asked, opts)

	if f.err != nil {
		return nil, f.err
	}

	usage := f.usage
	if opts.Volumes {
		usage.Volumes = f.volumes
	}

	return &usage, nil
}

// lastAskedVolumes reports whether the most recent call asked for volumes, failing when there was
// no call at all.
func (f *fakeUsage) lastAskedVolumes(t *testing.T) bool {
	t.Helper()

	f.mu.Lock()
	defer f.mu.Unlock()

	if len(f.asked) == 0 {
		t.Fatal("the engine was never asked")
	}

	return f.asked[len(f.asked)-1].Volumes
}

func (f *fakeUsage) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()

	return len(f.asked)
}

func fullUsage() *fakeUsage {
	return &fakeUsage{
		usage:   dockerclient.ReclaimableUsage{Images: 4, Containers: 3, BuildCache: 1},
		volumes: 2,
	}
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

// stubEngine is the probe's view of the daemon, changeable between samples.
type stubEngine struct {
	mu   sync.Mutex
	info dockerclient.EngineInfo
	err  error
}

func (s *stubEngine) Info(_ context.Context) (*dockerclient.EngineInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.err != nil {
		return nil, s.err
	}

	info := s.info

	return &info, nil
}

// sampler is a collector wired to fakes: an engine the probe reads, a disk-usage reader and a clock.
type sampler struct {
	coll   *Collector
	engine *stubEngine
	probe  *dockerhealth.Probe
	usage  *fakeUsage
	now    time.Time
}

func newSampler(t *testing.T, rootDir string, statfs statfsFunc, usage *fakeUsage) *sampler {
	t.Helper()

	engine := &stubEngine{
		info: dockerclient.EngineInfo{EngineID: testEngineID, DockerRootDir: rootDir},
	}

	smp := &sampler{
		engine: engine,
		probe:  dockerhealth.NewWithGetter(engine),
		usage:  usage,
		now:    time.Date(2026, 9, 21, 12, 0, 0, 0, time.UTC),
	}

	smp.coll = &Collector{
		probe:     smp.probe,
		statfs:    statfs,
		diskUsage: usage,
		volumes:   heldVolumes{interval: defaultVolumeInterval},
		now:       func() time.Time { return smp.now },
	}

	smp.recheck(t)

	return smp
}

// recheck makes the probe read the stub engine again, as its poll would.
func (smp *sampler) recheck(t *testing.T) {
	t.Helper()

	smp.probe.Recheck(context.Background())
}

func (smp *sampler) sample() *wire.DiskTelemetry {
	return smp.coll.DiskUsage(context.Background())
}

// TestDiskTelemetry_ReportsBothHalves: the two readings answer different questions — how full the
// disk is, and how much of Docker's share a prune would free — and an operator deciding whether to
// prune needs both.
func TestDiskTelemetry_ReportsBothHalves(t *testing.T) {
	t.Parallel()

	sample := newSampler(t, testRootDir, okStatfs, fullUsage()).sample()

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

	if sample.DockerRootDir != testRootDir {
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

	sample := newSampler(t, testRootDir, failingStatfs, fullUsage()).sample()

	if sample.Available {
		t.Fatal("an unreadable data root must not report an available reading")
	}

	if sample.TotalBytes != 0 || sample.UsedBytes != 0 {
		t.Errorf("total/used = %d/%d, want no figures at all when nothing was measured",
			sample.TotalBytes, sample.UsedBytes)
	}

	if sample.DockerRootDir != testRootDir {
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

	sample := newSampler(t, testRootDir, okStatfs, &fakeUsage{err: errNoEngine}).sample()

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

	sample := newSampler(t, "", statfs, fullUsage()).sample()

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

// TestDiskTelemetry_VolumesOnTheirOwnCadence: sizing volumes is almost the whole cost of the
// estimate, so the first sample measures them, samples inside the interval reuse that figure
// without asking the engine to size them again, and the sample at the interval measures again.
func TestDiskTelemetry_VolumesOnTheirOwnCadence(t *testing.T) {
	t.Parallel()

	smp := newSampler(t, testRootDir, okStatfs, fullUsage())

	first := smp.sample()
	if !smp.usage.lastAskedVolumes(t) {
		t.Fatal("the first sample must measure volumes: nothing is held yet")
	}

	if first.Reclaimable == nil || first.Reclaimable.Volumes != 2 {
		t.Fatalf("reclaimable = %+v, want the measured volume figure (2)", first.Reclaimable)
	}

	// The daemon's volumes change, but inside the interval nobody asks it.
	smp.usage.volumes = 7
	smp.now = smp.now.Add(defaultVolumeInterval - time.Second)

	inside := smp.sample()
	if smp.usage.lastAskedVolumes(t) {
		t.Error("a sample inside the interval must not ask the engine to size volumes")
	}

	if inside.Reclaimable == nil || inside.Reclaimable.Volumes != 2 {
		t.Errorf("reclaimable = %+v, want the held volume figure (2)", inside.Reclaimable)
	}

	smp.now = smp.now.Add(time.Second)

	due := smp.sample()
	if !smp.usage.lastAskedVolumes(t) {
		t.Error("the sample at the interval must measure volumes again")
	}

	if due.Reclaimable == nil || due.Reclaimable.Volumes != 7 {
		t.Errorf("reclaimable = %+v, want the new volume figure (7)", due.Reclaimable)
	}
}

// TestDiskTelemetry_FailedVolumeMeasurementIsNotCarried: a failed volume-inclusive call leaves the
// estimate absent rather than partial, and clears the held figure so the next sample measures
// again instead of reporting a figure from before the failure.
func TestDiskTelemetry_FailedVolumeMeasurementIsNotCarried(t *testing.T) {
	t.Parallel()

	smp := newSampler(t, testRootDir, okStatfs, fullUsage())
	smp.sample()

	// Due, and the engine fails the volume-inclusive call.
	smp.now = smp.now.Add(defaultVolumeInterval)
	smp.usage.err = errNoEngine

	failed := smp.sample()
	if failed.Reclaimable != nil {
		t.Errorf("reclaimable = %+v, want it absent after a failed measurement", failed.Reclaimable)
	}

	if !failed.Available {
		t.Error("an engine failure must not discard the filesystem reading")
	}

	// The engine recovers a moment later. Nothing is held, so it is asked for volumes.
	smp.usage.err = nil
	smp.now = smp.now.Add(time.Minute)

	smp.sample()

	if !smp.usage.lastAskedVolumes(t) {
		t.Error("after a failed measurement the next sample must measure volumes again")
	}
}

// TestDiskTelemetry_HeldFigureBelongsToOneEngine: a different daemon or a different data root
// never inherits another's volume bytes, and neither does whatever answers after Docker was
// unavailable.
func TestDiskTelemetry_HeldFigureBelongsToOneEngine(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		change func(t *testing.T, smp *sampler)
	}{
		{
			name: "a different engine ID",
			change: func(t *testing.T, smp *sampler) {
				t.Helper()

				smp.engine.info.EngineID = "engine-b"
				smp.recheck(t)
			},
		},
		{
			name: "a different data root",
			change: func(t *testing.T, smp *sampler) {
				t.Helper()

				smp.engine.info.DockerRootDir = "/srv/docker"
				smp.recheck(t)
			},
		},
		{
			name: "Docker unavailable in between",
			change: func(t *testing.T, smp *sampler) {
				t.Helper()

				smp.engine.err = errNoEngine
				smp.recheck(t)

				if sample := smp.sample(); sample != nil {
					t.Fatalf("DiskUsage = %+v, want nil while Docker is unreachable", sample)
				}

				smp.engine.err = nil
				smp.recheck(t)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			smp := newSampler(t, testRootDir, okStatfs, fullUsage())
			smp.sample()

			tc.change(t, smp)

			// Well inside the interval: only the identity can make this sample measure.
			smp.now = smp.now.Add(time.Minute)
			smp.sample()

			if !smp.usage.lastAskedVolumes(t) {
				t.Error(
					"the held volume figure survived a change of engine; the sample must measure",
				)
			}
		})
	}
}

// TestDiskTelemetry_ZeroVolumeIntervalSkipsTheEngine: zero turns the engine's estimate off, so the
// engine is never asked and the estimate is absent — while the filesystem half is still reported.
func TestDiskTelemetry_ZeroVolumeIntervalSkipsTheEngine(t *testing.T) {
	t.Parallel()

	smp := newSampler(t, testRootDir, okStatfs, fullUsage())
	smp.coll.SetVolumeInterval(0)

	sample := smp.sample()

	if calls := smp.usage.calls(); calls != 0 {
		t.Errorf("the engine was asked %d times, want never", calls)
	}

	if sample.Reclaimable != nil {
		t.Errorf(
			"reclaimable = %+v, want it absent when the estimate is disabled",
			sample.Reclaimable,
		)
	}

	if !sample.Available || sample.TotalBytes == 0 {
		t.Error("the filesystem half must be reported whatever the volume interval")
	}
}
