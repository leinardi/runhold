//go:build linux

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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/agent/composereport"
	"github.com/leinardi/runhold/internal/composeprobe"
)

// Linux only: the version is cached on the strength of a file stamp, and off Linux there is none,
// so every report forks as it always did.

var errProbeFailed = errors.New("exit status 1")

// forkCounter is a Runner that counts `version --short` forks and records which binary each ran.
type forkCounter struct {
	mu     sync.Mutex
	paths  []string
	fail   atomic.Bool
	during func()
	delay  time.Duration
}

func (fc *forkCounter) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if len(args) != 2 || args[0] != "version" {
		return nil, nil
	}

	fc.mu.Lock()
	fc.paths = append(fc.paths, name)
	during := fc.during
	fc.during = nil
	fc.mu.Unlock()

	if during != nil {
		during()
	}

	if fc.delay > 0 {
		time.Sleep(fc.delay)
	}

	if fc.fail.Load() {
		return nil, errProbeFailed
	}

	err := ctx.Err()
	if err != nil {
		return nil, fmt.Errorf("probe: %w", err)
	}

	return []byte("2.40.0\n"), nil
}

func (fc *forkCounter) forks() int {
	fc.mu.Lock()
	defer fc.mu.Unlock()

	return len(fc.paths)
}

func (fc *forkCounter) lastPath() string {
	fc.mu.Lock()
	defer fc.mu.Unlock()

	return fc.paths[len(fc.paths)-1]
}

// clock is an injected Now, set a minute past the real time by default so files the test has
// just written are outside the racy window.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func newClock() *clock {
	return &clock{now: time.Now().Add(time.Minute)}
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.now
}

func (c *clock) advance(by time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.now = c.now.Add(by)
}

func executable(t *testing.T, path, content string) {
	t.Helper()

	err := os.WriteFile(path, []byte(content), 0o600)
	if err != nil {
		t.Fatalf("write %s: %v", path, err)
	}

	err = os.Chmod(path, 0o700)
	if err != nil {
		t.Fatalf("chmod %s: %v", path, err)
	}
}

type cliHarness struct {
	builder *composereport.Builder
	runner  *forkCounter
	clock   *clock
	plugin  string
}

func newCLIHarness(t *testing.T, plugin string) *cliHarness {
	t.Helper()

	harness := &cliHarness{runner: &forkCounter{}, clock: newClock(), plugin: plugin}

	harness.builder = composereport.New(&composereport.Options{
		Run:        harness.runner.run,
		PluginPath: plugin,
		Root:       nativeRoot(t),
		DockerHost: testDockerHost,
		Now:        harness.clock.Now,
	})

	return harness
}

func pinnedPlugin(t *testing.T) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "docker-compose")
	executable(t, path, "#!/bin/sh\n")

	return path
}

func (h *cliHarness) build(t *testing.T) {
	t.Helper()

	h.builder.Build(t.Context())
}

func (h *cliHarness) requireForks(t *testing.T, want int, why string) {
	t.Helper()

	if got := h.runner.forks(); got != want {
		t.Fatalf("forks = %d, want %d: %s", got, want, why)
	}
}

// TestCLIVersionIsProbedOnceWhileThePluginIsUnchanged: the version only changes when the binary
// does, so a stable plugin is forked once however many heartbeats pass.
func TestCLIVersionIsProbedOnceWhileThePluginIsUnchanged(t *testing.T) {
	t.Parallel()

	harness := newCLIHarness(t, pinnedPlugin(t))

	for range 5 {
		harness.build(t)
	}

	harness.requireForks(t, 1, "five reports of an unchanged plugin")

	report := harness.builder.Build(t.Context())
	if report.CLIVersion != "2.40.0" {
		t.Errorf("cli version = %q, want the cached 2.40.0", report.CLIVersion)
	}
}

// TestCLIVersionIsReprobedWhenThePluginChanges: every way of replacing the binary moves its stamp.
func TestCLIVersionIsReprobedWhenThePluginChanges(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		change func(t *testing.T, plugin string)
	}{
		{
			name: "rewritten",
			change: func(t *testing.T, plugin string) {
				t.Helper()
				executable(t, plugin, "#!/bin/sh\necho a different binary\n")
			},
		},
		{
			name: "chmod",
			change: func(t *testing.T, plugin string) {
				t.Helper()

				err := os.Chmod(plugin, 0o750)
				if err != nil {
					t.Fatalf("chmod: %v", err)
				}
			},
		},
		{
			name: "replaced by rename",
			change: func(t *testing.T, plugin string) {
				t.Helper()

				replacement := plugin + ".new"
				executable(t, replacement, "#!/bin/sh\n")

				err := os.Rename(replacement, plugin)
				if err != nil {
					t.Fatalf("rename: %v", err)
				}
			},
		},
		{
			// Same inode, same size, mtime put back: only ctime tells. The kernel moves ctime on
			// the write and again on the utimes call, and nothing outside it can set ctime back.
			name: "rewritten in place with its mtime restored",
			change: func(t *testing.T, plugin string) {
				t.Helper()

				info, err := os.Stat(plugin)
				if err != nil {
					t.Fatalf("stat: %v", err)
				}

				// Real elapsed window: kernel timestamps can be as coarse as a scheduler tick, so
				// a rewrite in the same tick as the creation could leave ctime unmoved.
				time.Sleep(20 * time.Millisecond)

				file, err := os.OpenFile(plugin, os.O_WRONLY, 0)
				if err != nil {
					t.Fatalf("open: %v", err)
				}

				_, err = file.WriteString("#!/bin/X\n")
				if err != nil {
					t.Fatalf("rewrite: %v", err)
				}

				err = file.Close()
				if err != nil {
					t.Fatalf("close: %v", err)
				}

				err = os.Chtimes(plugin, info.ModTime(), info.ModTime())
				if err != nil {
					t.Fatalf("restore mtime: %v", err)
				}
			},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			harness := newCLIHarness(t, pinnedPlugin(t))
			harness.build(t)
			harness.build(t)
			harness.requireForks(t, 1, "the plugin has not changed yet")

			testCase.change(t, harness.plugin)

			harness.build(t)
			harness.requireForks(t, 2, "the plugin changed")
		})
	}
}

// TestCLIVersionFollowsARetargetedSymlink: a pinned path that is a link is stamped through it, so
// pointing it at another binary is a change.
func TestCLIVersionFollowsARetargetedSymlink(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	first := filepath.Join(dir, "compose-a")
	second := filepath.Join(dir, "compose-b")
	link := filepath.Join(dir, "docker-compose")

	executable(t, first, "#!/bin/sh\n")
	executable(t, second, "#!/bin/sh\n")

	err := os.Symlink(first, link)
	if err != nil {
		t.Fatalf("symlink: %v", err)
	}

	harness := newCLIHarness(t, link)
	harness.build(t)
	harness.build(t)
	harness.requireForks(t, 1, "the link has not moved yet")

	err = os.Remove(link)
	if err != nil {
		t.Fatalf("remove link: %v", err)
	}

	err = os.Symlink(second, link)
	if err != nil {
		t.Fatalf("retarget link: %v", err)
	}

	harness.build(t)
	harness.requireForks(t, 2, "the link points at another binary")
}

// TestCLIVersionIsNeverCachedFromAFailure: a failed or interrupted probe says nothing lasting, so
// the next report probes again.
func TestCLIVersionIsNeverCachedFromAFailure(t *testing.T) {
	t.Parallel()

	t.Run("the probe failed", func(t *testing.T) {
		t.Parallel()

		harness := newCLIHarness(t, pinnedPlugin(t))
		harness.runner.fail.Store(true)

		harness.build(t)
		harness.build(t)
		harness.requireForks(t, 2, "a failed probe must not be cached")

		harness.runner.fail.Store(false)

		harness.build(t)
		harness.build(t)
		harness.requireForks(t, 3, "the first success is cached")
	})

	t.Run("the probe was interrupted", func(t *testing.T) {
		t.Parallel()

		harness := newCLIHarness(t, pinnedPlugin(t))

		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		harness.builder.Build(ctx)
		harness.build(t)
		harness.requireForks(t, 2, "an interrupted probe must not be cached")
	})
}

// TestCLIVersionIsNotCachedFromARacyStamp: a plugin modified within the racy window could change
// again without its stamp moving, so its version is not kept.
func TestCLIVersionIsNotCachedFromARacyStamp(t *testing.T) {
	t.Parallel()

	harness := newCLIHarness(t, pinnedPlugin(t))
	harness.clock.advance(-time.Minute) // back to the real time: the plugin was just written

	harness.build(t)
	harness.build(t)
	harness.requireForks(t, 2, "a racy stamp must not be cached")
}

// TestCLIVersionIsReprobedAtLeastHourly: a stamp is metadata, so even an unchanged one is not
// trusted forever.
func TestCLIVersionIsReprobedAtLeastHourly(t *testing.T) {
	t.Parallel()

	harness := newCLIHarness(t, pinnedPlugin(t))
	harness.build(t)

	harness.clock.advance(time.Hour - time.Second)
	harness.build(t)
	harness.requireForks(t, 1, "inside the hour the cached version stands")

	harness.clock.advance(time.Second)
	harness.build(t)
	harness.requireForks(t, 2, "at the hour the plugin is probed again")
}

// TestCLIVersionSharesAColdProbe: concurrent reports that miss the cache fork the plugin once.
func TestCLIVersionSharesAColdProbe(t *testing.T) {
	t.Parallel()

	harness := newCLIHarness(t, pinnedPlugin(t))
	// Long enough that every goroutine released by the barrier arrives while the fork is in flight.
	harness.runner.delay = 100 * time.Millisecond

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

			harness.builder.Build(t.Context())
		}()
	}

	barrier.Wait()
	close(start)
	done.Wait()

	harness.requireForks(t, 1, "concurrent cold reports share one fork")
}

// TestCLIVersionProbesThePluginItStamped: a higher-precedence plugin that appears while the probe
// runs must not have its version recorded under the plugin that was stamped. The fork runs exactly
// the binary this report resolved, and the next report resolves, stamps and forks the new one.
func TestCLIVersionProbesThePluginItStamped(t *testing.T) {
	t.Parallel()

	pinned := filepath.Join(t.TempDir(), "docker-compose")

	fallback, err := composeprobe.RequirePlugin(pinned)
	if err != nil {
		t.Skipf("no Compose plugin installed outside the pinned path to fall back to: %v", err)
	}

	harness := newCLIHarness(t, pinned)
	harness.runner.during = func() { executable(t, pinned, "#!/bin/sh\n") }

	harness.build(t)
	harness.requireForks(t, 1, "the first report probes")

	if got := harness.runner.lastPath(); got != fallback {
		t.Fatalf("the probe ran %q, want the %q this report resolved and stamped", got, fallback)
	}

	harness.build(t)
	harness.requireForks(t, 2, "the pinned plugin appeared, so the next report probes it")

	if got := harness.runner.lastPath(); got != pinned {
		t.Errorf("the second probe ran %q, want the newly resolved %q", got, pinned)
	}
}

// TestCLIVersionReprobesADifferentResolvedPath: resolution runs on every report, and a plugin at a
// different path is a different binary — the cache is keyed on the path as well as its stamp.
func TestCLIVersionReprobesADifferentResolvedPath(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	pinned := filepath.Join(dir, "docker-compose")
	executable(t, pinned, "#!/bin/sh\n")

	harness := newCLIHarness(t, pinned)
	harness.build(t)
	harness.build(t)
	harness.requireForks(t, 1, "a stable pinned plugin")

	// The pinned plugin goes away, so resolution falls back to whatever is installed elsewhere.
	err := os.Remove(pinned)
	if err != nil {
		t.Fatalf("remove: %v", err)
	}

	fallback, err := composeprobe.RequirePlugin(pinned)
	if err != nil {
		t.Skipf("no Compose plugin installed outside the pinned path to fall back to: %v", err)
	}

	harness.build(t)
	harness.requireForks(t, 2, "the resolved path changed")

	if got := harness.runner.lastPath(); got != fallback {
		t.Errorf("probe ran %q, want the fallback %q", got, fallback)
	}
}
