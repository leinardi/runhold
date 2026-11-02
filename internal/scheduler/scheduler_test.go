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

package scheduler

// White-box tests (package scheduler, not scheduler_test) so Stop()-drain and runJob() can be
// exercised directly — per the plan's test note, cron tick timing is not asserted here beyond a
// short synchronization wait; trust robfig/cron for schedule-firing correctness.

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/maintenance"
)

const testTimeout = 2 * time.Second

type fakeRunCall struct {
	ctx     context.Context //nolint:containedctx // captured for assertions on the context a run received
	jobName string
	opts    maintenance.RunOptions
}

type fakeRunner struct {
	mu    sync.Mutex
	calls []fakeRunCall
	err   error
}

func (f *fakeRunner) Run(
	ctx context.Context,
	jobName string,
	opts maintenance.RunOptions,
) (maintenance.RunReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.calls = append(f.calls, fakeRunCall{ctx: ctx, jobName: jobName, opts: opts})

	return maintenance.RunReport{}, f.err
}

func (f *fakeRunner) lastCall(t *testing.T) fakeRunCall {
	t.Helper()

	f.mu.Lock()
	defer f.mu.Unlock()

	if len(f.calls) != 1 {
		t.Fatalf("expected exactly 1 run call, got %d", len(f.calls))
	}

	return f.calls[0]
}

func TestScheduler_Register_SkipsDisabledJobsAndReportsNextRun(t *testing.T) {
	t.Parallel()

	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}

	sch := New(loc, &fakeRunner{})

	jobs := []maintenance.JobDefinition{
		{Name: "digest-refresh", Enabled: true, Schedule: "0 4 * * *"},
		{Name: "image-scan", Enabled: false, Schedule: "30 8 * * *"},
	}

	err = sch.Register(jobs)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	sch.Start(context.Background())
	t.Cleanup(func() { _ = sch.Stop(context.Background()) })

	next, ok := sch.NextRun("digest-refresh")
	if !ok {
		t.Fatal("expected an active cron entry for the enabled job")
	}

	if next.Location().String() != loc.String() {
		t.Errorf("NextRun location = %v, want %v", next.Location(), loc)
	}

	if !next.After(time.Now()) {
		t.Error("expected NextRun to be in the future")
	}

	_, ok = sch.NextRun("image-scan")
	if ok {
		t.Error("expected disabled job to have no cron entry")
	}

	_, ok = sch.NextRun("unknown-job")
	if ok {
		t.Error("expected unknown job to have no cron entry")
	}
}

// TestScheduler_Register_RecordsJitterEvenForDisabledJobs locks in that Register captures a job's
// configured jitter regardless of Enabled, so a manual trigger on a disabled job still gets its
// start delay (maintenance.md §10.5).
func TestScheduler_Register_RecordsJitterEvenForDisabledJobs(t *testing.T) {
	t.Parallel()

	sch := New(time.UTC, &fakeRunner{})

	jobs := []maintenance.JobDefinition{
		{Name: "weekly-prune", Enabled: false, Schedule: "30 4 * * 0", Jitter: 5 * time.Minute},
	}

	err := sch.Register(jobs)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}

	if sch.jitters["weekly-prune"] != 5*time.Minute {
		t.Errorf("jitters[weekly-prune] = %v, want 5m", sch.jitters["weekly-prune"])
	}
}

func TestScheduler_Register_InvalidScheduleReturnsError(t *testing.T) {
	t.Parallel()

	sch := New(time.UTC, &fakeRunner{})

	err := sch.Register([]maintenance.JobDefinition{
		{Name: "broken", Enabled: true, Schedule: "not a cron expression"},
	})
	if err == nil {
		t.Fatal("expected error for an invalid cron schedule")
	}
}

func TestScheduler_RunJob_UsesScheduleTriggerAndIdentity(t *testing.T) {
	t.Parallel()

	fr := &fakeRunner{}
	sch := New(time.UTC, fr)
	sch.Start(context.Background())

	sch.runJob("digest-refresh")

	call := fr.lastCall(t)

	if call.jobName != "digest-refresh" {
		t.Errorf("jobName = %q, want digest-refresh", call.jobName)
	}

	if call.opts.Trigger != audit.TriggerSchedule {
		t.Errorf("Trigger = %q, want %q", call.opts.Trigger, audit.TriggerSchedule)
	}

	if !call.opts.Persist {
		t.Error("expected Persist to be true for scheduled runs")
	}

	ident, ok := identity.FromContext(call.ctx)
	if !ok {
		t.Fatal("expected an identity attached to the run context")
	}

	if ident.Source != identity.SourceScheduler {
		t.Errorf("identity.Source = %q, want %q", ident.Source, identity.SourceScheduler)
	}

	if ident.Role != identity.RoleAdmin {
		t.Errorf("identity.Role = %q, want %q", ident.Role, identity.RoleAdmin)
	}
}

// TestScheduler_RunJob_WaitsOutJitterBeforeRunning locks in that a configured jitter delays
// dispatch by up to (but not exceeding) the configured maximum (maintenance.md §10.5).
func TestScheduler_RunJob_WaitsOutJitterBeforeRunning(t *testing.T) {
	t.Parallel()

	fr := &fakeRunner{}
	sch := New(time.UTC, fr)
	sch.Start(context.Background())

	const jitterDelay = 30 * time.Millisecond

	sch.jitters["weekly-prune"] = jitterDelay
	sch.jitter = func(maxDelay time.Duration) time.Duration { return maxDelay }

	before := time.Now()

	sch.runJob("weekly-prune")

	elapsed := time.Since(before)

	if elapsed < jitterDelay {
		t.Errorf("elapsed = %v, want at least the configured jitter %v", elapsed, jitterDelay)
	}

	fr.lastCall(t)
}

// TestScheduler_RunJob_ZeroJitterDispatchesImmediately locks in that jobs without a configured
// jitter are not delayed at all.
func TestScheduler_RunJob_ZeroJitterDispatchesImmediately(t *testing.T) {
	t.Parallel()

	fr := &fakeRunner{}
	sch := New(time.UTC, fr)
	sch.Start(context.Background())
	sch.jitter = func(time.Duration) time.Duration {
		t.Fatal("jitter function should not be called when no jitter is configured")

		return 0
	}

	sch.runJob("digest-refresh")

	fr.lastCall(t)
}

// TestScheduler_RunJob_JitterAbortedByContextCancellation locks in that a canceled base context
// skips the run entirely rather than dispatching once the jitter wait unblocks — this is what lets
// Stop() return promptly instead of always waiting out the full jitter window.
func TestScheduler_RunJob_JitterAbortedByContextCancellation(t *testing.T) {
	t.Parallel()

	fr := &fakeRunner{}
	sch := New(time.UTC, fr)

	ctx, cancel := context.WithCancel(context.Background())
	sch.Start(ctx)
	cancel()

	sch.jitters["weekly-prune"] = time.Hour
	sch.jitter = func(maxDelay time.Duration) time.Duration { return maxDelay }

	done := make(chan struct{})

	go func() {
		sch.runJob("weekly-prune")
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(testTimeout):
		t.Fatal("runJob did not return promptly after context cancellation")
	}

	fr.mu.Lock()
	defer fr.mu.Unlock()

	if len(fr.calls) != 0 {
		t.Errorf("expected no run call once the context was canceled, got %d", len(fr.calls))
	}
}

func TestScheduler_RunJob_JobLockedDoesNotPanic(t *testing.T) {
	t.Parallel()

	fr := &fakeRunner{err: maintenance.ErrJobLocked}
	sch := New(time.UTC, fr)
	sch.Start(context.Background())

	sch.runJob("digest-refresh")

	fr.lastCall(t)
}

// TestScheduler_Stop_WaitsForInFlightRun dispatches through the real cron loop (a fast "@every"
// interval, not a wall-clock-aligned standard schedule) so Stop's wait-for-in-flight behavior is
// exercised without asserting anything about when standard cron expressions fire.
func TestScheduler_Stop_WaitsForInFlightRun(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})
	release := make(chan struct{})

	sch := New(time.UTC, &fakeRunner{})

	// robfig/cron does not skip overlapping ticks on its own (no SkipIfStillRunning in the chain —
	// that arbitration is LockManager's job in production), so a 20ms interval can invoke this
	// closure more than once before the first call unblocks; guard the one-shot close with Once.
	var once sync.Once

	_, err := sch.cron.AddFunc("@every 20ms", func() {
		once.Do(func() { close(started) })
		<-release
	})
	if err != nil {
		t.Fatalf("AddFunc: %v", err)
	}

	sch.Start(context.Background())

	select {
	case <-started:
	case <-time.After(testTimeout):
		t.Fatal("timed out waiting for the job to start")
	}

	stopDone := make(chan error, 1)

	go func() {
		stopDone <- sch.Stop(context.Background())
	}()

	select {
	case stopErr := <-stopDone:
		t.Fatalf("Stop returned (%v) before the in-flight job finished", stopErr)
	case <-time.After(50 * time.Millisecond):
	}

	close(release)

	select {
	case stopErr := <-stopDone:
		if stopErr != nil {
			t.Errorf("Stop() = %v, want nil", stopErr)
		}
	case <-time.After(testTimeout):
		t.Fatal("timed out waiting for Stop to return after release")
	}
}

func TestScheduler_Stop_ReturnsErrorOnDeadlineExceeded(t *testing.T) {
	t.Parallel()

	started := make(chan struct{})

	release := make(chan struct{})
	defer close(release)

	sch := New(time.UTC, &fakeRunner{})

	// See the note in TestScheduler_Stop_WaitsForInFlightRun: overlapping @every ticks can invoke
	// this closure more than once before the first call unblocks.
	var once sync.Once

	_, err := sch.cron.AddFunc("@every 20ms", func() {
		once.Do(func() { close(started) })
		<-release
	})
	if err != nil {
		t.Fatalf("AddFunc: %v", err)
	}

	sch.Start(context.Background())

	select {
	case <-started:
	case <-time.After(testTimeout):
		t.Fatal("timed out waiting for the job to start")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	err = sch.Stop(ctx)
	if err == nil {
		t.Fatal("expected an error when the deadline elapses before the in-flight job finishes")
	}
}
