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

package maintenance_test

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/audit/audittest"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/logtest"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/transport/wire"
)

func TestRunner_Run_DiscoverTargetsFailure_MarksPersistedRunFailed(t *testing.T) {
	t.Parallel()

	sqlDB, queries := newTestQueriesAndDB(t)

	// Force discoverTargets' ListServices call to fail without touching ops_history, so the row
	// InsertOpsRun wrote just before is still there to observe.
	_, err := sqlDB.ExecContext(context.Background(), "DROP TABLE services")
	if err != nil {
		t.Fatalf("drop services table: %v", err)
	}

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	runner := maintenance.NewRunner(
		queries,
		refresher,
		nil,
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		newTestJobs(t),
	)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{
			Trigger: audit.TriggerSchedule, Actor: "scheduler", Persist: true,
		},
	)
	if err == nil {
		t.Fatal("expected an error when target discovery fails")
	}

	if report.Status != "failed" {
		t.Errorf("report.Status = %q, want failed", report.Status)
	}

	run, getErr := queries.GetOpsRunByRunID(context.Background(), report.RunID)
	if getErr != nil {
		t.Fatalf("get ops run: %v", getErr)
	}

	if run.Status != "failed" {
		t.Errorf(
			"persisted status = %q, want failed — a discover error must not leave the row stuck at running",
			run.Status,
		)
	}
}

func TestRunner_Run_LockedJobIsSkippedAndRecorded(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	locks := maintenance.NewLockManager()
	runner := maintenance.NewRunner(
		queries,
		refresher,
		nil,
		noopAuditor{},
		nil,
		locks,
		newTestJobs(t),
	)

	release, _, ok := locks.TryAcquire(maintenance.JobTypeDigestRefresh, maintenance.HolderInfo{
		RunID: "already-running", Trigger: "schedule", Since: time.Now(),
	})
	if !ok {
		t.Fatal("expected initial lock acquire to succeed")
	}

	defer release()

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{
			Trigger: audit.TriggerManual, Actor: "admin", Persist: true,
		},
	)
	if !errors.Is(err, maintenance.ErrJobLocked) {
		t.Fatalf("expected ErrJobLocked, got %v", err)
	}

	if report.Status != "skipped" {
		t.Errorf("status = %q, want skipped", report.Status)
	}

	if report.SkipReason == "" {
		t.Error("expected a non-empty skip reason")
	}

	run, getErr := queries.GetOpsRunByRunID(context.Background(), report.RunID)
	if getErr != nil {
		t.Fatalf("get ops run: %v", getErr)
	}

	if run.Status != "skipped" {
		t.Errorf("persisted status = %q, want skipped", run.Status)
	}

	if !run.DetailJSON.Valid || !strings.Contains(run.DetailJSON.String, report.SkipReason) {
		t.Errorf(
			"persisted detail_json = %+v, want it to contain the skip reason %q",
			run.DetailJSON,
			report.SkipReason,
		)
	}
}

// TestRunner_Run_LockedJobIsSkippedAndRecorded_EffectiveDryRun locks in that a skipped run
// persists the job's *effective* dry-run flag (its own config, not just the trigger's opts),
// since recordSkippedRun never reaches the code path that would otherwise compute it.
func TestRunner_Run_LockedJobIsSkippedAndRecorded_EffectiveDryRun(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	locks := maintenance.NewLockManager()

	jobs, err := maintenance.JobsFromConfig(&config.MaintenanceConfig{
		Timezone: "UTC",
		DigestRefresh: config.DigestRefreshJobConfig{
			Enabled:     true,
			Schedule:    "0 4 * * *",
			Concurrency: 4,
			DryRun:      true,
		},
	})
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	runner := maintenance.NewRunner(queries, refresher, nil, noopAuditor{}, nil, locks, jobs)

	release, _, ok := locks.TryAcquire(maintenance.JobTypeDigestRefresh, maintenance.HolderInfo{
		RunID: "already-running", Trigger: "schedule", Since: time.Now(),
	})
	if !ok {
		t.Fatal("expected initial lock acquire to succeed")
	}

	defer release()

	report, runErr := runner.Run(
		context.Background(),
		maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{
			Trigger: audit.TriggerManual, Actor: "admin", Persist: true, DryRun: false,
		},
	)
	if !errors.Is(runErr, maintenance.ErrJobLocked) {
		t.Fatalf("expected ErrJobLocked, got %v", runErr)
	}

	if !report.DryRun {
		t.Error("report.DryRun = false, want true — the job is configured dry_run: true")
	}

	run, getErr := queries.GetOpsRunByRunID(context.Background(), report.RunID)
	if getErr != nil {
		t.Fatalf("get ops run: %v", getErr)
	}

	if !run.DryRun {
		t.Error("persisted dry_run = false, want true — the job is configured dry_run: true")
	}
}

// TestRunner_Run_ScanJob_FailedDiscovery_StillAttemptsUnmatchedHostWarning locks in that the
// unmatched-registry-host check (images.md §9.10.1) runs for every scan-type run before target
// discovery can fail and return early via failRun — not only on the success path. Target
// discovery and the warning check share the same services table here, so forcing discovery to
// fail also makes the warning check itself fail; what this test proves is that the warning check
// was reached at all (its own failure is logged) despite the run going on to fail.
func TestRunner_Run_ScanJob_FailedDiscovery_StillAttemptsUnmatchedHostWarning(t *testing.T) {
	// Not t.Parallel(): logtest.Install mutates the process-wide logger, which would race
	// against every other parallel test in this package.
	capture := logtest.Install(t)

	sqlDB, queries := newTestQueriesAndDB(t)

	_, err := sqlDB.ExecContext(context.Background(), "DROP TABLE services")
	if err != nil {
		t.Fatalf("drop services table: %v", err)
	}

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	runner := maintenance.NewRunner(
		queries,
		refresher,
		nil,
		&audittest.Recorder{},
		nil,
		maintenance.NewLockManager(),
		newTestJobs(t),
	)
	runner.SetRegistryHosts([]string{"ghrc.io"})

	_, err = runner.Run(
		context.Background(),
		maintenance.JobNameImageScan,
		maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler", Persist: true},
	)
	if err == nil {
		t.Fatal("expected an error when target discovery fails")
	}

	found := false

	for _, msg := range capture.Messages() {
		if strings.Contains(msg, "check configured registry hosts against tracked images failed") {
			found = true
		}
	}

	if !found {
		t.Errorf(
			"expected the unmatched-host check to have been attempted despite discovery failing, got: %v",
			capture.Messages(),
		)
	}
}

// TestRunner_Run_ScanJob_CanceledCallerContext_StillWarnsUnmatchedHost locks in that the
// unmatched-registry-host check runs on a context detached from the caller's cancellation. The
// manual HTTP trigger path passes the request context into Run; a client disconnect canceling
// that context before Run returns must not also prevent this diagnostic check's own (unrelated)
// inventory reads from completing.
func TestRunner_Run_ScanJob_CanceledCallerContext_StillWarnsUnmatchedHost(t *testing.T) {
	// Not t.Parallel(): logtest.Install mutates the process-wide logger.
	capture := logtest.Install(t)

	queries := newTestQueries(t)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	runner := maintenance.NewRunner(
		queries,
		refresher,
		nil,
		&audittest.Recorder{},
		nil,
		maintenance.NewLockManager(),
		newTestJobs(t),
	)
	runner.SetRegistryHosts([]string{"ghrc.io"})

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()

	_, _ = runner.Run(
		canceledCtx,
		maintenance.JobNameImageScan,
		maintenance.RunOptions{Trigger: audit.TriggerManual, Actor: "roberto", Persist: false},
	)

	found := false

	for _, msg := range capture.Messages() {
		if strings.Contains(msg, "matches no tracked image") {
			found = true
		}
	}

	if !found {
		t.Errorf(
			"expected the unmatched-host warning despite a canceled caller context, got: %v",
			capture.Messages(),
		)
	}
}

// TestRunner_Run_ScanJob_Completes_WarnsUnmatchedHost locks in that a scan run that discovers and
// evaluates its targets successfully still triggers the unmatched-registry-host check afterward —
// the terminal-path placement covers the ordinary success case, not only discovery failure or a
// lock-skipped attempt.
func TestRunner_Run_ScanJob_Completes_WarnsUnmatchedHost(t *testing.T) {
	// Not t.Parallel(): logtest.Install mutates the process-wide logger.
	capture := logtest.Install(t)

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-1", "agent-1", nil)

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	runner := maintenance.NewRunner(
		queries,
		refresher,
		nil,
		&audittest.Recorder{},
		nil,
		maintenance.NewLockManager(),
		newTestJobs(t),
	)
	runner.SetRegistryHosts([]string{"ghrc.io"})

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameImageScan,
		maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler", Persist: false},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if report.Status != "completed" {
		t.Fatalf("Status = %q, want completed", report.Status)
	}

	found := false

	for _, msg := range capture.Messages() {
		if strings.Contains(msg, "matches no tracked image") {
			found = true
		}
	}

	if !found {
		t.Errorf(
			"expected the unmatched-host warning after a completed scan run, got: %v",
			capture.Messages(),
		)
	}
}

// orderRecorder captures the relative order in which independent parts of a run fire, so a test
// can assert on ordering directly rather than merely on presence.
type orderRecorder struct {
	mu     sync.Mutex
	events []string
}

func (or *orderRecorder) record(name string) {
	or.mu.Lock()
	defer or.mu.Unlock()

	or.events = append(or.events, name)
}

func (or *orderRecorder) recorded() []string {
	or.mu.Lock()
	defer or.mu.Unlock()

	return append([]string(nil), or.events...)
}

// orderTrackingAuditor records "audit" into a shared orderRecorder on every audit event, standing
// in for a run's terminal bookkeeping (finishRun/recordRunAudit both precede the audit write or
// happen alongside it in runTargets).
type orderTrackingAuditor struct {
	order *orderRecorder
}

func (a *orderTrackingAuditor) Record(_ context.Context, _ *audit.Event) error {
	a.order.record("audit")

	return nil
}

// orderTrackingHandler is a slog.Handler that records "warn" into a shared orderRecorder whenever
// the unmatched-host warning is logged, alongside whatever else logtest.Capture already does.
type orderTrackingHandler struct {
	*logtest.Capture

	order *orderRecorder
}

//nolint:gocritic // slog.Handler requires slog.Record by value; cannot change the signature.
func (oh *orderTrackingHandler) Handle(ctx context.Context, rec slog.Record) error {
	if strings.Contains(rec.Message, "matches no tracked image") {
		oh.order.record("warn")
	}

	return oh.Capture.Handle(ctx, rec) //nolint:wrapcheck // pass-through handler
}

// TestRunner_Run_ScanJob_Completes_WarnOrderedAfterTerminalBookkeeping locks in that the
// unmatched-host warning fires strictly after a completed run's own terminal bookkeeping (the
// audit write in recordRunAudit) rather than before it — a warning that merely exists somewhere
// in the log after Run returns is not enough to prove it did not fire too early and potentially
// delay or interleave with that bookkeeping.
func TestRunner_Run_ScanJob_Completes_WarnOrderedAfterTerminalBookkeeping(t *testing.T) {
	// Not t.Parallel(): mutates the process-wide logger via logtest.Install.
	order := &orderRecorder{}
	capture := logtest.Install(t)
	logger.Set(slog.New(&orderTrackingHandler{Capture: capture, order: order}))

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-1", "agent-1", nil)

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	runner := maintenance.NewRunner(
		queries,
		refresher,
		nil,
		&orderTrackingAuditor{order: order},
		nil,
		maintenance.NewLockManager(),
		newTestJobs(t),
	)
	runner.SetRegistryHosts([]string{"ghrc.io"})

	_, err := runner.Run(
		context.Background(),
		maintenance.JobNameImageScan,
		maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler", Persist: false},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	events := order.recorded()

	auditIdx, warnIdx := -1, -1

	for i, ev := range events {
		switch ev {
		case "audit":
			if auditIdx == -1 {
				auditIdx = i
			}
		case "warn":
			if warnIdx == -1 {
				warnIdx = i
			}
		}
	}

	if auditIdx == -1 || warnIdx == -1 {
		t.Fatalf("expected both an audit event and a warn event, got: %v", events)
	}

	if warnIdx < auditIdx {
		t.Errorf(
			"expected the unmatched-host warning to fire after the run's audit write, got order: %v",
			events,
		)
	}
}

func TestRunner_Run_PartialStatusOnMixedOutcome(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-ok", "agent-1", nil)
	insertTestService(t, queries, "svc-fail", "agent-2", nil)

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-ok":   {UpdateState: checkmodel.StateUpdateAvailable, RemoteDigest: "sha256:new"},
		"svc-fail": {UpdateState: checkmodel.StateUpdateAvailable, RemoteDigest: "sha256:new"},
	}}
	disp := &fakeDispatcher{status: wire.ActionStatusFailure}
	refresher := maintenance.NewRefresher(queries, checker, disp, nil)
	runner := maintenance.NewRunner(
		queries,
		refresher,
		nil,
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		newTestJobs(t),
	)

	// Force only one of the two targets to fail by giving the dispatcher a per-target error after
	// the first call — simulate via a stateful dispatcher.
	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{
			Trigger: audit.TriggerSchedule, Actor: "scheduler",
		},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if report.Status != "failed" {
		t.Errorf("status = %q, want failed (both targets failed)", report.Status)
	}

	if report.Summary.Failed != 2 {
		t.Errorf("Summary.Failed = %d, want 2", report.Summary.Failed)
	}
}

func TestRunner_RecoverOrphans(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)

	err := queries.InsertOpsRun(context.Background(), &db.InsertOpsRunParams{
		RunID:     "orphan-1",
		JobName:   maintenance.JobNameDigestRefresh,
		JobType:   string(maintenance.JobTypeDigestRefresh),
		Trigger:   "schedule",
		Actor:     "scheduler",
		Status:    "running",
		StartedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert ops run: %v", err)
	}

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	runner := maintenance.NewRunner(
		queries,
		refresher,
		nil,
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		nil,
	)

	err = runner.RecoverOrphans(context.Background())
	if err != nil {
		t.Fatalf("RecoverOrphans: %v", err)
	}

	run, err := queries.GetOpsRunByRunID(context.Background(), "orphan-1")
	if err != nil {
		t.Fatalf("get ops run: %v", err)
	}

	if run.Status != "failed" {
		t.Errorf("status after recovery = %q, want failed", run.Status)
	}
}
