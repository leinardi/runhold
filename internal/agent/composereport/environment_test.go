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

package composereport_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/agent/composereport"
	"github.com/leinardi/runhold/internal/composeprobe"
)

// countingMounts answers the agent's self-inspection with an identity bind over dir, counting the
// lookups, and failing while failing is set.
type countingMounts struct {
	dir     string
	calls   atomic.Int64
	failing atomic.Bool
	delay   time.Duration
}

func (cm *countingMounts) lookup(context.Context, string) ([]composeprobe.Mount, error) {
	cm.calls.Add(1)

	if cm.delay > 0 {
		// Long enough that every goroutine released by the barrier arrives while this one is
		// still in flight; without the shared flight each would miss the empty cache and look up.
		time.Sleep(cm.delay)
	}

	if cm.failing.Load() {
		return nil, errSocketDenied
	}

	resolved, err := filepath.EvalSymlinks(cm.dir)
	if err != nil {
		return nil, fmt.Errorf("resolve %q: %w", cm.dir, err)
	}

	return []composeprobe.Mount{{Type: "bind", Source: resolved, Destination: resolved}}, nil
}

func containerBuilder(t *testing.T) (*composereport.Builder, *countingMounts) {
	t.Helper()

	dir, projects := workingProject(t)
	mounts := &countingMounts{dir: dir}

	builder := composereport.New(&composereport.Options{
		Projects:   projects,
		Run:        workingCLI,
		Root:       containerRoot(t),
		Mounts:     mounts.lookup,
		PluginPath: pluginFixture(t),
		DockerHost: testDockerHost,
	})

	return builder, mounts
}

func requireEligible(t *testing.T, builder *composereport.Builder, want bool) {
	t.Helper()

	report := builder.Build(t.Context())
	if len(report.Projects) != 1 || report.Projects[0].RefreshEligible != want {
		t.Fatalf("projects = %+v, want one with eligible=%v", report.Projects, want)
	}
}

// TestBuildEstablishesTheEnvironmentOnce: a container's mounts are fixed when it is created, so the
// agent inspects itself once per process rather than once per heartbeat.
func TestBuildEstablishesTheEnvironmentOnce(t *testing.T) {
	t.Parallel()

	builder, mounts := containerBuilder(t)

	for range 5 {
		requireEligible(t, builder, true)
	}

	if got := mounts.calls.Load(); got != 1 {
		t.Errorf("mount lookups = %d over five reports, want 1", got)
	}
}

// TestBuildSharesAColdDetection: heartbeats of an old and a new session can overlap, and "once per
// process" has to hold then too.
func TestBuildSharesAColdDetection(t *testing.T) {
	t.Parallel()

	builder, mounts := containerBuilder(t)
	mounts.delay = 100 * time.Millisecond

	const goroutines = 8

	var (
		barrier sync.WaitGroup
		done    sync.WaitGroup
		start   = make(chan struct{})
	)

	barrier.Add(goroutines)
	done.Add(goroutines)

	for range goroutines {
		go func() {
			defer done.Done()

			barrier.Done()
			<-start

			builder.Build(t.Context())
		}()
	}

	barrier.Wait()
	close(start)
	done.Wait()

	if got := mounts.calls.Load(); got != 1 {
		t.Errorf("mount lookups = %d across %d concurrent cold reports, want 1", got, goroutines)
	}
}

// TestBuildRetriesAFailedDetection: a failed self-inspection is used for its own report, where it
// is refused, and never kept — the next report inspects again, and the first success is kept.
func TestBuildRetriesAFailedDetection(t *testing.T) {
	t.Parallel()

	builder, mounts := containerBuilder(t)
	mounts.failing.Store(true)

	requireEligible(t, builder, false)
	requireEligible(t, builder, false)

	if got := mounts.calls.Load(); got != 2 {
		t.Fatalf("mount lookups = %d over two failing reports, want 2 (never cached)", got)
	}

	mounts.failing.Store(false)

	requireEligible(t, builder, true)
	requireEligible(t, builder, true)

	if got := mounts.calls.Load(); got != 3 {
		t.Errorf("mount lookups = %d, want 3: retried once more, then kept", got)
	}
}

// TestBuildRefusesAnUndeterminedEnvironment: an agent that cannot read its own /proc/self is not
// assumed native. It is reported not refresh-eligible, and the answer is never kept: once the
// evidence can be read, the next report says so.
func TestBuildRefusesAnUndeterminedEnvironment(t *testing.T) {
	t.Parallel()

	root := nativeRoot(t)
	mountinfo := filepath.Join(root, "proc", "self", "mountinfo")

	// A directory where the file should be: it exists and cannot be read, whoever runs the test.
	err := os.Remove(mountinfo)
	if err != nil {
		t.Fatalf("remove: %v", err)
	}

	err = os.Mkdir(mountinfo, 0o750)
	if err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	_, projects := workingProject(t)

	builder := composereport.New(&composereport.Options{
		Projects:   projects,
		Run:        workingCLI,
		Root:       root,
		PluginPath: pluginFixture(t),
		DockerHost: testDockerHost,
	})

	report := builder.Build(t.Context())
	if len(report.Projects) != 1 || report.Projects[0].RefreshEligible {
		t.Fatalf("projects = %+v, want the project refused", report.Projects)
	}

	if !strings.Contains(
		report.Projects[0].Reason,
		"could not establish whether it runs in a container",
	) {
		t.Errorf("reason = %q, want it to say the environment could not be established",
			report.Projects[0].Reason)
	}

	err = os.Remove(mountinfo)
	if err != nil {
		t.Fatalf("remove: %v", err)
	}

	write(t, mountinfo, "653 652 0:59 / / rw,relatime - ext4 /dev/sda1 rw\n")

	requireEligible(t, builder, true)
}
