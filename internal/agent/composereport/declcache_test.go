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
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/agent/composereport"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// Linux only, like the CLI version cache: the declared sets are reused on the strength of file
// stamps, and off Linux there are none.

var errEnumerationFailed = errors.New("exit status 1")

// stepClock is an injected Now that starts a minute past the real time -- so the files a test just
// wrote are outside the racy window -- and moves one millisecond per call. hook, when set, runs on
// every call with the call's index.
type stepClock struct {
	mu    sync.Mutex
	base  time.Time
	calls int
	hook  func(call int)
}

func newStepClock() *stepClock {
	return &stepClock{base: time.Now().Add(time.Minute)}
}

func (sc *stepClock) Now() time.Time {
	sc.mu.Lock()
	sc.calls++
	call := sc.calls
	now := sc.base.Add(time.Duration(call) * time.Millisecond)
	hook := sc.hook
	sc.mu.Unlock()

	if hook != nil {
		hook(call)
	}

	return now
}

// callCount is how many calls have been made.
func (sc *stepClock) callCount() int {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	return sc.calls
}

// callOf is the index of the call that returned instant.
func (sc *stepClock) callOf(instant time.Time) int {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	return int(instant.Sub(sc.base) / time.Millisecond)
}

// peek is the time the next call would return, without making one.
func (sc *stepClock) peek() time.Time {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	return sc.base.Add(time.Duration(sc.calls+1) * time.Millisecond)
}

func (sc *stepClock) setHook(hook func(call int)) {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	sc.hook = hook
}

func (sc *stepClock) advance(by time.Duration) {
	sc.mu.Lock()
	defer sc.mu.Unlock()

	sc.base = sc.base.Add(by)
}

// enumerator answers the three name lists, counts forks per project, and lets a test act during a
// fork or fail one.
type enumerator struct {
	mu       sync.Mutex
	forks    map[string]int
	lastFork time.Time
	clock    *stepClock
	during   func(project string)
	failFor  string
	canceled bool
}

func newEnumerator(clock *stepClock) *enumerator {
	return &enumerator{forks: map[string]int{}, clock: clock}
}

func (en *enumerator) run(ctx context.Context, _ string, args ...string) ([]byte, error) {
	project := ""

	for idx := range args[:len(args)-1] {
		if args[idx] == "--project-name" {
			project = args[idx+1]
		}
	}

	en.mu.Lock()
	en.forks[project]++
	en.lastFork = en.clock.peek()
	during := en.during
	failing := en.failFor == project
	en.mu.Unlock()

	if during != nil {
		during(project)
	}

	if failing {
		if en.canceled {
			return nil, fmt.Errorf("enumerate: %w", context.DeadlineExceeded)
		}

		return nil, errEnumerationFailed
	}

	err := ctx.Err()
	if err != nil {
		return nil, fmt.Errorf("enumerate: %w", err)
	}

	switch args[len(args)-1] {
	case "--services":
		return []byte("web\n"), nil
	case "--networks":
		return []byte("default\n"), nil
	default:
		return []byte("data\n"), nil
	}
}

func (en *enumerator) count(project string) int {
	en.mu.Lock()
	defer en.mu.Unlock()

	return en.forks[project]
}

type declHarness struct {
	builder  *composereport.Builder
	clock    *stepClock
	runner   *enumerator
	plugin   string
	projects map[string]config.ComposeProjectConfig
}

// newDeclHarness configures one project per name, each in its own directory with a compose.yaml
// whose service reads web.env, and no env files configured -- so <working_dir>/.env is an input.
func newDeclHarness(t *testing.T, names ...string) *declHarness {
	t.Helper()

	clock := newStepClock()
	harness := &declHarness{
		clock:    clock,
		runner:   newEnumerator(clock),
		plugin:   pinnedPlugin(t),
		projects: map[string]config.ComposeProjectConfig{},
	}

	for _, name := range names {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "compose.yaml"), composeFile)
		write(t, filepath.Join(dir, "web.env"), "TZ=UTC\n")

		harness.projects[name] = config.ComposeProjectConfig{
			ProjectName: name,
			WorkingDir:  dir,
			ConfigFiles: []string{"compose.yaml"},
		}
	}

	harness.builder = composereport.New(&composereport.Options{
		Projects:   harness.projects,
		Run:        harness.runner.run,
		PluginPath: harness.plugin,
		Root:       nativeRoot(t),
		Now:        clock.Now,
	})

	return harness
}

func (h *declHarness) cycle(t *testing.T) *wire.ComposeProjectsSnapshot {
	t.Helper()

	return h.builder.Declarations(t.Context(), 1)
}

func (h *declHarness) requireForks(t *testing.T, project string, want int, why string) {
	t.Helper()

	if got := h.runner.count(project); got != want {
		t.Fatalf("%s: forks = %d, want %d: %s", project, got, want, why)
	}
}

func placed(snapshot *wire.ComposeProjectsSnapshot) []string {
	names := make([]string, 0, len(snapshot.Projects))
	for _, project := range snapshot.Projects {
		names = append(names, project.Project)
	}

	return names
}

// TestDeclarationsAreEnumeratedOnceWhileInputsAreUnchanged: three forks per project, once, however
// many five-minute cycles pass -- and every cycle still publishes the whole set.
func TestDeclarationsAreEnumeratedOnceWhileInputsAreUnchanged(t *testing.T) {
	t.Parallel()

	harness := newDeclHarness(t, "alpha", "beta")

	for range 4 {
		snapshot := harness.cycle(t)
		if !snapshot.Complete || !slices.Equal(placed(snapshot), []string{"alpha", "beta"}) {
			t.Fatalf("snapshot = %+v, want both projects, complete", snapshot)
		}
	}

	harness.requireForks(t, "alpha", 3, "four cycles over unchanged inputs")
	harness.requireForks(t, "beta", 3, "four cycles over unchanged inputs")
}

// TestDeclarationsAreReenumeratedWhenAnInputChanges: every input of the three name lists moves the
// key -- a config file, an env file, a newly created .env, the plugin.
func TestDeclarationsAreReenumeratedWhenAnInputChanges(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		change func(t *testing.T, h *declHarness)
	}{
		{
			name: "the config file is rewritten",
			change: func(t *testing.T, h *declHarness) {
				t.Helper()
				write(
					t,
					filepath.Join(h.projects["alpha"].WorkingDir, "compose.yaml"),
					composeFile+"    restart: always\n",
				)
			},
		},
		{
			name: "a .env appears where no env file is configured",
			change: func(t *testing.T, h *declHarness) {
				t.Helper()
				write(t, filepath.Join(h.projects["alpha"].WorkingDir, ".env"), "TAG=2\n")
			},
		},
		{
			name: "the plugin is replaced",
			change: func(t *testing.T, h *declHarness) {
				t.Helper()

				replacement := h.plugin + ".new"
				executable(t, replacement, "#!/bin/sh\necho new\n")

				err := os.Rename(replacement, h.plugin)
				if err != nil {
					t.Fatalf("rename: %v", err)
				}
			},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			harness := newDeclHarness(t, "alpha")
			harness.cycle(t)
			harness.cycle(t)
			harness.requireForks(t, "alpha", 3, "unchanged so far")

			testCase.change(t, harness)

			snapshot := harness.cycle(t)
			harness.requireForks(t, "alpha", 6, "an input changed")

			if !snapshot.Complete || len(snapshot.Projects) != 1 {
				t.Errorf("snapshot = %+v, want the re-enumerated project, complete", snapshot)
			}
		})
	}
}

// TestDeclarationsFollowAConfiguredEnvFile: a configured env file is an input like a config file.
func TestDeclarationsFollowAConfiguredEnvFile(t *testing.T) {
	t.Parallel()

	harness := newDeclHarness(t, "alpha")

	project := harness.projects["alpha"]
	project.EnvFiles = []string{"web.env"}
	harness.projects["alpha"] = project

	harness.builder = composereport.New(&composereport.Options{
		Projects:   harness.projects,
		Run:        harness.runner.run,
		PluginPath: harness.plugin,
		Root:       nativeRoot(t),
		Now:        harness.clock.Now,
	})

	harness.cycle(t)
	harness.cycle(t)
	harness.requireForks(t, "alpha", 3, "unchanged so far")

	write(t, filepath.Join(harness.projects["alpha"].WorkingDir, "web.env"), "TZ=Europe/Rome\n")

	harness.cycle(t)
	harness.requireForks(t, "alpha", 6, "the configured env file changed")
}

// TestDeclarationsScanGate: a project the scan refuses -- here, one whose service references a file
// that is gone -- is enumerated every cycle as it always was, and never cached.
func TestDeclarationsScanGate(t *testing.T) {
	t.Parallel()

	harness := newDeclHarness(t, "alpha")
	harness.cycle(t)
	harness.requireForks(t, "alpha", 3, "the first cycle enumerates")

	err := os.Remove(filepath.Join(harness.projects["alpha"].WorkingDir, "web.env"))
	if err != nil {
		t.Fatalf("remove: %v", err)
	}

	harness.cycle(t)
	harness.cycle(t)
	harness.requireForks(t, "alpha", 9, "a refused scan forks every cycle and caches nothing")
}

// TestDeclarationsNotCachedWhenAnInputMovesDuringTheForks: the stamps before and after the forks
// must agree, or the three lists may describe two different files.
func TestDeclarationsNotCachedWhenAnInputMovesDuringTheForks(t *testing.T) {
	t.Parallel()

	harness := newDeclHarness(t, "alpha")

	var once sync.Once

	harness.runner.during = func(string) {
		once.Do(func() {
			write(
				t,
				filepath.Join(harness.projects["alpha"].WorkingDir, "compose.yaml"),
				composeFile+"    restart: always\n",
			)
		})
	}

	harness.cycle(t)
	harness.runner.during = nil
	harness.clock.advance(time.Minute) // past the racy window of that rewrite

	harness.cycle(t)
	harness.requireForks(t, "alpha", 6, "an enumeration torn by a change must not be cached")

	harness.cycle(t)
	harness.requireForks(t, "alpha", 6, "the clean enumeration after it is")
}

// TestDeclarationsDropAProjectThatChangedAfterItWasEnumerated: a project's inputs are re-stamped
// after the whole set is assembled. One that moved while a later project was enumerated is dropped,
// the snapshot is incomplete so the retry picks it up, and its cache entry is gone.
func TestDeclarationsDropAProjectThatChangedAfterItWasEnumerated(t *testing.T) {
	t.Parallel()

	harness := newDeclHarness(t, "alpha", "beta")

	var once sync.Once

	harness.runner.during = func(project string) {
		if project != "beta" {
			return
		}

		once.Do(func() {
			write(
				t,
				filepath.Join(harness.projects["alpha"].WorkingDir, "compose.yaml"),
				composeFile+"    restart: always\n",
			)
		})
	}

	snapshot := harness.cycle(t)
	harness.runner.during = nil

	if !slices.Equal(placed(snapshot), []string{"beta"}) {
		t.Fatalf("projects = %v, want alpha dropped", placed(snapshot))
	}

	if snapshot.Complete || !strings.Contains(snapshot.IncompleteReason, "alpha") {
		t.Errorf("complete = %v reason = %q, want incomplete, naming alpha",
			snapshot.Complete, snapshot.IncompleteReason)
	}

	harness.clock.advance(time.Minute)

	harness.cycle(t)
	harness.requireForks(t, "alpha", 6, "alpha's entry is gone, so the retry enumerates it again")
	harness.requireForks(t, "beta", 3, "beta was unchanged and cached")
}

// TestDeclarationsNeverCacheAFailure: a failed or timed-out enumeration is not an answer.
func TestDeclarationsNeverCacheAFailure(t *testing.T) {
	t.Parallel()

	for _, timedOut := range []bool{false, true} {
		t.Run(fmt.Sprintf("timed out %v", timedOut), func(t *testing.T) {
			t.Parallel()

			harness := newDeclHarness(t, "alpha")
			harness.runner.failFor = "alpha"
			harness.runner.canceled = timedOut

			snapshot := harness.cycle(t)
			if snapshot.Complete || len(snapshot.Projects) != 0 {
				t.Fatalf("snapshot = %+v, want alpha unenumerated", snapshot)
			}

			harness.runner.failFor = ""

			harness.cycle(t)
			harness.cycle(t)

			// One failed fork, then three for the retry, then nothing: only the success is kept.
			harness.requireForks(t, "alpha", 4, "the failure is not cached; the success is")
		})
	}
}

// TestDeclarationsAreReenumeratedAtLeastHourly: a stamp is metadata, so even unchanged inputs are
// not trusted forever.
func TestDeclarationsAreReenumeratedAtLeastHourly(t *testing.T) {
	t.Parallel()

	harness := newDeclHarness(t, "alpha")
	harness.cycle(t)

	harness.clock.advance(59 * time.Minute)
	harness.cycle(t)
	harness.requireForks(t, "alpha", 3, "inside the hour")

	harness.clock.advance(time.Minute)
	harness.cycle(t)
	harness.requireForks(t, "alpha", 6, "at the hour")
}

// TestDeclarationsCollectedAtOrdering: CollectedAt is taken after the last fork and before every
// project's final re-stamp, so a change landing at that very instant is still caught.
func TestDeclarationsCollectedAtOrdering(t *testing.T) {
	t.Parallel()

	harness := newDeclHarness(t, "alpha")

	first := harness.cycle(t)
	if first.CollectedAt.Before(harness.runner.lastFork) {
		t.Errorf("CollectedAt %s is earlier than the last fork at %s",
			first.CollectedAt, harness.runner.lastFork)
	}

	// A cached cycle, to learn which of its clock calls is CollectedAt. Every cached cycle makes the
	// same calls in the same order, so the next one can be interrupted at exactly that call.
	start := harness.clock.callCount()
	learn := harness.cycle(t)
	offset := harness.clock.callOf(learn.CollectedAt) - start

	harness.requireForks(t, "alpha", 3, "the second cycle was served from the cache")

	start = harness.clock.callCount()

	harness.clock.setHook(func(call int) {
		if call == start+offset {
			write(
				t,
				filepath.Join(harness.projects["alpha"].WorkingDir, "compose.yaml"),
				composeFile+"    restart: always\n",
			)
		}
	})

	third := harness.cycle(t)
	harness.clock.setHook(nil)

	if harness.clock.callOf(third.CollectedAt)-start != offset {
		t.Fatalf("the cached cycle's calls changed order; the interruption missed CollectedAt")
	}

	if len(third.Projects) != 0 || third.Complete {
		t.Errorf("snapshot = %+v, want alpha dropped: its re-stamp must follow CollectedAt", third)
	}
}
