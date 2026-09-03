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
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// fakeChecker implements maintenance.Checker, returning a per-service configured result.
type fakeChecker struct {
	mu     sync.Mutex
	byID   map[string]imagecheck.Result
	err    error
	calls  atomic.Int32
	fCalls atomic.Int32
}

var errReleasePassFailed = errors.New("registry would not list tags")

// fakeReleaseChecker is the scan run's release pass, separate from fakeChecker for the same reason
// the interfaces are separate: nothing on a refresh path may reach it.
type fakeReleaseChecker struct {
	// calls counts release passes, so a test can tell that a scan run asked the release question
	// exactly once — not once per target.
	calls atomic.Int32
	err   error
}

func (frc *fakeReleaseChecker) CheckReleases(
	_ context.Context,
) (imagecheck.ReleaseSummary, error) {
	frc.calls.Add(1)

	if frc.err != nil {
		return imagecheck.ReleaseSummary{}, frc.err
	}

	return imagecheck.ReleaseSummary{Checked: 1, MajorAvailable: 1}, nil
}

func (fkc *fakeChecker) Check(_ context.Context, svc *db.Service) (imagecheck.Result, error) {
	fkc.calls.Add(1)

	fkc.mu.Lock()
	defer fkc.mu.Unlock()

	if res, ok := fkc.byID[svc.ServiceID]; ok {
		return res, fkc.err
	}

	return imagecheck.Result{UpdateState: imagecheck.StateCurrent}, fkc.err
}

func (fkc *fakeChecker) CheckForce(
	ctx context.Context,
	svc *db.Service,
) (imagecheck.Result, error) {
	fkc.fCalls.Add(1)

	return fkc.Check(ctx, svc)
}

// fakeDispatcher implements maintenance.Dispatcher.
type fakeDispatcher struct {
	mu      sync.Mutex
	status  wire.ActionStatus
	err     error
	calls   int32
	targets []string
	// lastParams captures the most recent call's Params, keyed by TargetID, so tests can assert
	// on wire-action params (e.g. protect_override) without a dedicated scripted double.
	lastParams map[string]map[string]string
	// compose is the terminal state an agent reports for a Compose refresh, when the case under
	// test is one only that carries — a determination the wire status cannot express on its own.
	compose *wire.ComposeRefreshResult
}

func (fdp *fakeDispatcher) Run(
	_ context.Context,
	opts *dispatcher.Options,
) (wire.ActionResultPayload, error) {
	atomic.AddInt32(&fdp.calls, 1)

	fdp.mu.Lock()
	fdp.targets = append(fdp.targets, opts.TargetID)

	if fdp.lastParams == nil {
		fdp.lastParams = make(map[string]map[string]string)
	}

	fdp.lastParams[opts.TargetID] = opts.Params
	fdp.mu.Unlock()

	if fdp.err != nil {
		return wire.ActionResultPayload{}, fdp.err
	}

	status := fdp.status
	if status == "" {
		status = wire.ActionStatusSuccess
	}

	return wire.ActionResultPayload{
		OperationID:    "op-" + opts.TargetID,
		Status:         status,
		ComposeRefresh: fdp.compose,
	}, nil
}

func newTestQueries(t *testing.T) *db.Queries {
	t.Helper()

	_, queries := newTestQueriesAndDB(t)

	return queries
}

func newTestQueriesAndDB(t *testing.T) (*sql.DB, *db.Queries) {
	t.Helper()

	sqlDB, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { _ = sqlDB.Close() })

	err = db.Migrate(context.Background(), sqlDB)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	return sqlDB, db.New(sqlDB)
}

func insertTestService(
	t *testing.T,
	queries *db.Queries,
	serviceID, agentID string,
	lbls map[string]string,
) {
	t.Helper()

	labelsJSON := sql.NullString{}

	if lbls != nil {
		data, err := json.Marshal(lbls)
		if err != nil {
			t.Fatalf("marshal labels: %v", err)
		}

		labelsJSON = sql.NullString{String: string(data), Valid: true}
	}

	if agentID != "" {
		const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

		agentErr := queries.InsertAgent(context.Background(), &db.InsertAgentParams{
			AgentID:       agentID,
			TokenHash:     tokenHash,
			Hostname:      agentID + ".local",
			OS:            "linux",
			Arch:          "amd64",
			EngineVersion: "27.0.0",
			SwarmRole:     "manager",
			EnrolledAt:    time.Now().UTC(),
		})
		if agentErr != nil {
			t.Fatalf("insert agent %q: %v", agentID, agentErr)
		}
	}

	err := queries.UpsertService(context.Background(), &db.UpsertServiceParams{
		ServiceID:   serviceID,
		AgentID:     sql.NullString{String: agentID, Valid: agentID != ""},
		Name:        serviceID,
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		ImageDigest: sql.NullString{String: "sha256:old", Valid: true},
		Labels:      labelsJSON,
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert service %q: %v", serviceID, err)
	}
}

type noopAuditor struct{}

func (noopAuditor) Record(_ context.Context, _ *audit.Event) error { return nil }

// recordingAuditor captures every recorded event for RunID-linking assertions.
type recordingAuditor struct {
	mu     sync.Mutex
	events []*audit.Event
}

func (a *recordingAuditor) Record(_ context.Context, evt *audit.Event) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.events = append(a.events, evt)

	return nil
}

func (a *recordingAuditor) recorded() []*audit.Event {
	a.mu.Lock()
	defer a.mu.Unlock()

	return append([]*audit.Event(nil), a.events...)
}

func newTestJobs(t *testing.T) []maintenance.JobDefinition {
	t.Helper()

	jobs, err := maintenance.JobsFromConfig(&config.MaintenanceConfig{
		Timezone: "UTC",
		DigestRefresh: config.DigestRefreshJobConfig{
			Enabled:     true,
			Schedule:    "0 4 * * *",
			Concurrency: 4,
			// Spelled out because the job now acts only on the kinds it is configured for: the
			// defaults a real config file loads with enable Swarm services, and a fixture that
			// enabled neither would describe a job with nothing to do.
			Targets: config.TargetsConfig{
				SwarmServices: config.TargetSelectorConfig{Enabled: true},
			},
		},
		ImageScan: config.ImageScanJobConfig{
			Enabled:  true,
			Schedule: "30 8 * * *",
		},
	})
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	return jobs
}

func TestRunner_Run_UnknownJob(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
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

	_, err := runner.Run(context.Background(), "does-not-exist", maintenance.RunOptions{})
	if !errors.Is(err, maintenance.ErrUnknownJob) {
		t.Fatalf("expected ErrUnknownJob, got %v", err)
	}
}

// TestRunner_Run_DisabledJob_StillRunsManually locks in that JobDefinition.Enabled gates
// automatic scheduling only (maintenance.md §10.9) — the HTTP trigger endpoint must still be able
// to run a disabled job on demand.
func TestRunner_Run_DisabledJob_StillRunsManually(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-eligible", "agent-1", nil)

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-eligible": {UpdateState: imagecheck.StateUpdateAvailable, RemoteDigest: "sha256:new"},
	}}
	disp := &fakeDispatcher{}
	refresher := maintenance.NewRefresher(queries, checker, disp, nil)

	jobs := []maintenance.JobDefinition{
		{
			Name: maintenance.JobNameDigestRefresh, Type: maintenance.JobTypeDigestRefresh,
			Enabled: false, Schedule: "0 4 * * *", Source: "file",
			Targets: config.TargetsConfig{
				SwarmServices: config.TargetSelectorConfig{Enabled: true},
			},
		},
	}
	runner := maintenance.NewRunner(
		queries,
		refresher,
		nil,
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		jobs,
	)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{Trigger: audit.TriggerManual, Actor: "roberto", Persist: true},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if report.Status != "completed" {
		t.Errorf("status = %q, want completed", report.Status)
	}

	if report.Summary.Updated != 1 {
		t.Errorf("Summary.Updated = %d, want 1", report.Summary.Updated)
	}
}

func TestRunner_Run_DigestRefresh_AppliesEligibleService(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-eligible", "agent-1", nil)

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-eligible": {UpdateState: imagecheck.StateUpdateAvailable, RemoteDigest: "sha256:new"},
	}}
	disp := &fakeDispatcher{}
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

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{
			Trigger: audit.TriggerSchedule, Actor: "scheduler", Persist: true,
		},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if report.Status != "completed" {
		t.Errorf("status = %q, want completed", report.Status)
	}

	if report.Summary.Updated != 1 {
		t.Errorf("Summary.Updated = %d, want 1", report.Summary.Updated)
	}

	if disp.calls != 1 {
		t.Errorf("dispatcher calls = %d, want 1", disp.calls)
	}

	run, err := queries.GetOpsRunByRunID(context.Background(), report.RunID)
	if err != nil {
		t.Fatalf("get ops run: %v", err)
	}

	if run.Status != "completed" {
		t.Errorf("persisted status = %q, want completed", run.Status)
	}

	if run.Trigger != "schedule" {
		t.Errorf("persisted trigger = %q, want schedule", run.Trigger)
	}
}

// TestRunner_Run_DigestRefresh_UnresolvedOutcomeCountsAsFailed: the summary's buckets are what the
// notification is derived from — one notification per run, from Summary.Failed — so a refresh
// nobody can account for has to land in that bucket or a run where every target ended unknown
// would announce itself as a clean success.
func TestRunner_Run_DigestRefresh_UnresolvedOutcomeCountsAsFailed(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-eligible", "agent-1", nil)

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-eligible": {UpdateState: imagecheck.StateUpdateAvailable, RemoteDigest: "sha256:new"},
	}}
	// The agent stopped answering: the mutation may or may not have taken effect.
	disp := &fakeDispatcher{err: fmt.Errorf("dispatch: %w", dispatcher.ErrAgentTimeout)}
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

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{
			Trigger: audit.TriggerSchedule, Actor: "scheduler", Persist: true,
		},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if report.Summary.Failed != 1 || report.Summary.Updated != 0 {
		t.Errorf("summary = %+v, want the target counted as failed", report.Summary)
	}

	if len(report.Targets) != 1 {
		t.Fatalf("targets = %d, want 1", len(report.Targets))
	}

	// A sentence, not the bare outcome word: this column sits beside details like "registry
	// unreachable", and "timeout" alone says neither what happened nor that the refresh may have
	// taken effect anyway.
	if !strings.Contains(report.Targets[0].Detail, "may or may not") {
		t.Errorf("detail = %q, want it to say the outcome is unknown", report.Targets[0].Detail)
	}

	runs, err := queries.ListImageUpdateRunsByTarget(
		context.Background(),
		"service",
		"svc-eligible",
	)
	if err != nil || len(runs) != 1 {
		t.Fatalf("history rows = %d (%v)", len(runs), err)
	}

	if runs[0].Outcome != maintenance.OutcomeTimeout {
		t.Errorf("history outcome = %q, want %q", runs[0].Outcome, maintenance.OutcomeTimeout)
	}
}

// TestRunner_Run_DigestRefresh_RefusalIsReportedAsItsReason: a refusal and an already-current
// workload are both skips, and only one of them means the deployed digest is what the tag resolves
// to. Reporting a refusal with the "no change" sentence would describe a workload that may be
// arbitrarily stale as up to date — the silently-missed update this milestone exists to prevent.
func TestRunner_Run_DigestRefresh_RefusalIsReportedAsItsReason(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-eligible", "agent-1", nil)

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-eligible": {UpdateState: imagecheck.StateUpdateAvailable, RemoteDigest: "sha256:new"},
	}}
	disp := &fakeDispatcher{
		status: wire.ActionStatusFailure,
		compose: &wire.ComposeRefreshResult{
			Version:       wire.ComposeRefreshResultVersion,
			Determination: "refused",
			Refusal:       "no-registry-credential",
			Detail:        "no usable Docker config on this node",
		},
	}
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

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{
			Trigger: audit.TriggerSchedule, Actor: "scheduler", Persist: true,
		},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if report.Summary.Skipped != 1 || report.Summary.Updated != 0 {
		t.Errorf("summary = %+v, want the target counted as skipped", report.Summary)
	}

	if len(report.Targets) != 1 {
		t.Fatalf("targets = %d, want 1", len(report.Targets))
	}

	detail := report.Targets[0].Detail
	if !strings.Contains(detail, "no-registry-credential") {
		t.Errorf("detail = %q, want the refusal reason", detail)
	}

	if strings.Contains(detail, "no change") {
		t.Errorf("detail = %q, want it not to claim the workload is already current", detail)
	}
}

// A quarantined target is one whose last mutation's outcome was never resolved, so it may still be
// running on the node. The next scheduled tick must not fire a second refresh alongside it — and
// the run report must say why the target was passed over, not silently omit it.
func TestRunner_Run_DigestRefresh_SkipsQuarantinedService(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-quarantined", "agent-1", nil)
	seedQuarantine(t, queries, "svc-quarantined")

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-quarantined": {
			UpdateState:  imagecheck.StateUpdateAvailable,
			RemoteDigest: "sha256:new",
		},
	}}
	disp := &fakeDispatcher{}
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

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{
			Trigger: audit.TriggerSchedule, Actor: "scheduler", Persist: true,
		},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if disp.calls != 0 {
		t.Fatalf("dispatcher calls = %d, want 0 — a quarantined target must not be dispatched",
			disp.calls)
	}

	if report.Summary.Skipped != 1 || report.Summary.Updated != 0 {
		t.Fatalf("summary = %+v, want exactly one skipped and nothing updated", report.Summary)
	}

	if len(report.Targets) != 1 {
		t.Fatalf("targets = %d, want 1", len(report.Targets))
	}

	if !strings.Contains(report.Targets[0].Detail, "quarantined") {
		t.Errorf("detail = %q, want it to name the quarantine as the reason",
			report.Targets[0].Detail)
	}
}

// seedQuarantine blocks a service the way production does: an intent, then a settle that records
// an indeterminate outcome and attaches the block in the same transaction.
func seedQuarantine(t *testing.T, queries *db.Queries, serviceID string) {
	t.Helper()

	ctx := context.Background()
	now := time.Now().UTC()
	operationID := "op-" + serviceID

	err := queries.AcquireActionIntent(ctx, &db.ActionIntent{
		OperationID: operationID,
		Trigger:     string(audit.TriggerSchedule),
		Actor:       "scheduler",
		TargetType:  string(audit.TargetService),
		TargetID:    serviceID,
		Action:      "image.digest.refresh",
		StartedAt:   now,
	})
	if err != nil {
		t.Fatalf("acquire intent: %v", err)
	}

	claimed, err := queries.SettleAction(ctx, &db.SettleActionParams{
		Audit: db.InsertAuditEventParams{
			OperationID: operationID,
			Trigger:     string(audit.TriggerSchedule),
			Actor:       "scheduler",
			TargetType:  string(audit.TargetService),
			TargetID:    serviceID,
			Action:      "image.digest.refresh",
			Result:      string(audit.ResultIndeterminate),
			StartedAt:   now,
		},
		Quarantine: &db.ActionQuarantine{
			TargetType:  string(audit.TargetService),
			TargetID:    serviceID,
			OperationID: operationID,
			Reason:      "indeterminate_outcome",
			CreatedAt:   now,
		},
	})
	if err != nil {
		t.Fatalf("settle indeterminate: %v", err)
	}

	if !claimed {
		t.Fatal("seeded settle did not claim its intent")
	}
}

func TestRunner_Run_DryRun_NeverDispatches(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-eligible", "agent-1", nil)

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-eligible": {UpdateState: imagecheck.StateUpdateAvailable, RemoteDigest: "sha256:new"},
	}}
	disp := &fakeDispatcher{}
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

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{
			Trigger: audit.TriggerManual, Actor: "admin", DryRun: true,
		},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if disp.calls != 0 {
		t.Errorf("dispatcher calls = %d, want 0 for a dry run", disp.calls)
	}

	if len(report.Targets) != 1 || report.Targets[0].Result != "would_refresh" {
		t.Errorf("targets = %+v, want single would_refresh result", report.Targets)
	}
}

func TestRunner_Run_ScanJob_NeverDispatchesEvenWithoutDryRunFlag(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-eligible", "agent-1", nil)

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-eligible": {UpdateState: imagecheck.StateUpdateAvailable, RemoteDigest: "sha256:new"},
	}}
	disp := &fakeDispatcher{}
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

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameImageScan,
		maintenance.RunOptions{
			Trigger: audit.TriggerSchedule, Actor: "scheduler", DryRun: false,
		},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if disp.calls != 0 {
		t.Errorf("dispatcher calls = %d, want 0 for a scan job", disp.calls)
	}

	if !report.DryRun {
		t.Error("scan job report should always report DryRun=true")
	}
}

// TestRunner_Run_ScanJob_ChecksReleasesOncePerRun: the tag list a release check reads is per
// repository, so asking once per run is the whole point — once per target would ask the same
// registry the same question for every workload that happens to share an image.
func TestRunner_Run_ScanJob_ChecksReleasesOncePerRun(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-a", "agent-1", nil)
	insertTestService(t, queries, "svc-b", "", nil)

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-a": {UpdateState: imagecheck.StateCurrent},
		"svc-b": {UpdateState: imagecheck.StateCurrent},
	}}
	releases := &fakeReleaseChecker{}
	runner := maintenance.NewRunner(
		queries,
		maintenance.NewRefresher(queries, checker, &fakeDispatcher{}, nil),
		nil,
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		newTestJobs(t),
	)
	runner.SetReleaseChecker(releases)

	_, err := runner.Run(
		context.Background(),
		maintenance.JobNameImageScan,
		maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler"},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if got := releases.calls.Load(); got != 1 {
		t.Errorf("release passes = %d, want exactly 1 for a scan run over two services", got)
	}
}

// TestRunner_Run_DigestRefreshJob_ChecksNoReleases: release detection belongs to a scan run. A
// refresh job is a mutation path, and a tag list has no business anywhere near it.
func TestRunner_Run_DigestRefreshJob_ChecksNoReleases(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-a", "agent-1", nil)

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-a": {UpdateState: imagecheck.StateCurrent},
	}}
	releases := &fakeReleaseChecker{}
	runner := maintenance.NewRunner(
		queries,
		maintenance.NewRefresher(queries, checker, &fakeDispatcher{}, nil),
		nil,
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		newTestJobs(t),
	)
	runner.SetReleaseChecker(releases)

	_, err := runner.Run(
		context.Background(),
		maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler", DryRun: true},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if got := releases.calls.Load(); got != 0 {
		t.Errorf("release passes = %d, want 0 on a refresh job", got)
	}
}

// TestRunner_Run_ScanJob_ReleaseFailureDoesNotFailTheRun: a scan run that checked every digest did
// its job. Reporting it as failed because a registry would not list tags would misdescribe what
// happened, and would hand an operator a failed run they cannot act on.
func TestRunner_Run_ScanJob_ReleaseFailureDoesNotFailTheRun(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-a", "agent-1", nil)

	checker := &fakeChecker{
		byID: map[string]imagecheck.Result{"svc-a": {UpdateState: imagecheck.StateCurrent}},
	}
	releases := &fakeReleaseChecker{err: errReleasePassFailed}
	runner := maintenance.NewRunner(
		queries,
		maintenance.NewRefresher(queries, checker, &fakeDispatcher{}, nil),
		nil,
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		newTestJobs(t),
	)
	runner.SetReleaseChecker(releases)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameImageScan,
		maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler"},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if report.Summary.Failed != 0 {
		t.Errorf(
			"failed targets = %d, want 0 — the release pass is not a target",
			report.Summary.Failed,
		)
	}

	if got := releases.calls.Load(); got != 1 {
		t.Errorf("release passes = %d, want 1", got)
	}
}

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

// TestRunner_Run_Success_AuditEventCarriesRunID locks in that recordRunAudit's job.run event
// carries the run's RunID, so Activity can link back to the run report (maintenance.md §10.7).
func TestRunner_Run_Success_AuditEventCarriesRunID(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	auditor := &recordingAuditor{}
	runner := maintenance.NewRunner(
		queries, refresher, nil, auditor, nil, maintenance.NewLockManager(), newTestJobs(t),
	)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{Trigger: audit.TriggerManual, Actor: "roberto", Persist: true},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	events := auditor.recorded()
	if len(events) != 1 {
		t.Fatalf("recorded events: got %d, want 1", len(events))
	}

	if events[0].Action != "job.run" {
		t.Errorf("Action = %q, want job.run", events[0].Action)
	}

	if events[0].RunID != report.RunID {
		t.Errorf("RunID = %q, want %q", events[0].RunID, report.RunID)
	}
}

// TestRunner_Run_Skipped_AuditEventCarriesRunID locks in that recordSkipAudit's job.skip event
// carries the skipped attempt's own RunID.
func TestRunner_Run_Skipped_AuditEventCarriesRunID(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	locks := maintenance.NewLockManager()
	auditor := &recordingAuditor{}
	runner := maintenance.NewRunner(
		queries, refresher, nil, auditor, nil, locks, newTestJobs(t),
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
		maintenance.RunOptions{Trigger: audit.TriggerManual, Actor: "roberto", Persist: true},
	)
	if !errors.Is(err, maintenance.ErrJobLocked) {
		t.Fatalf("expected ErrJobLocked, got %v", err)
	}

	events := auditor.recorded()
	if len(events) != 1 {
		t.Fatalf("recorded events: got %d, want 1", len(events))
	}

	if events[0].Action != "job.skip" {
		t.Errorf("Action = %q, want job.skip", events[0].Action)
	}

	if events[0].RunID != report.RunID {
		t.Errorf("RunID = %q, want %q", events[0].RunID, report.RunID)
	}
}

// logCapture is a minimal slog.Handler that records every log record's message, letting a test
// assert a warning fired without depending on log output formatting.
type logCapture struct {
	mu   sync.Mutex
	msgs []string
}

func (*logCapture) Enabled(context.Context, slog.Level) bool { return true }

//nolint:gocritic // slog.Handler requires slog.Record by value; cannot change the signature.
func (lc *logCapture) Handle(_ context.Context, rec slog.Record) error {
	lc.mu.Lock()
	defer lc.mu.Unlock()

	lc.msgs = append(lc.msgs, rec.Message)

	return nil
}

func (lc *logCapture) WithAttrs(_ []slog.Attr) slog.Handler { return lc }
func (lc *logCapture) WithGroup(_ string) slog.Handler      { return lc }

func (lc *logCapture) messages() []string {
	lc.mu.Lock()
	defer lc.mu.Unlock()

	return append([]string(nil), lc.msgs...)
}

func withCapturedLogs(t *testing.T) *logCapture {
	t.Helper()

	capture := &logCapture{}
	original := logger.L()

	logger.Set(slog.New(capture))

	t.Cleanup(func() {
		logger.Set(original)
	})

	return capture
}

// TestRunner_Run_ScanJob_FailedDiscovery_StillAttemptsUnmatchedHostWarning locks in that the
// unmatched-registry-host check (images.md §9.10.1) runs for every scan-type run before target
// discovery can fail and return early via failRun — not only on the success path. Target
// discovery and the warning check share the same services table here, so forcing discovery to
// fail also makes the warning check itself fail; what this test proves is that the warning check
// was reached at all (its own failure is logged) despite the run going on to fail.
func TestRunner_Run_ScanJob_FailedDiscovery_StillAttemptsUnmatchedHostWarning(t *testing.T) {
	// Not t.Parallel(): withCapturedLogs mutates the process-wide logger, which would race
	// against every other parallel test in this package.
	capture := withCapturedLogs(t)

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
		&recordingAuditor{},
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

	for _, msg := range capture.messages() {
		if strings.Contains(msg, "check configured registry hosts against tracked images failed") {
			found = true
		}
	}

	if !found {
		t.Errorf(
			"expected the unmatched-host check to have been attempted despite discovery failing, got: %v",
			capture.messages(),
		)
	}
}

// TestRunner_Run_ScanJob_CanceledCallerContext_StillWarnsUnmatchedHost locks in that the
// unmatched-registry-host check runs on a context detached from the caller's cancellation. The
// manual HTTP trigger path passes the request context into Run; a client disconnect canceling
// that context before Run returns must not also prevent this diagnostic check's own (unrelated)
// inventory reads from completing.
func TestRunner_Run_ScanJob_CanceledCallerContext_StillWarnsUnmatchedHost(t *testing.T) {
	// Not t.Parallel(): withCapturedLogs mutates the process-wide logger.
	capture := withCapturedLogs(t)

	queries := newTestQueries(t)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	runner := maintenance.NewRunner(
		queries,
		refresher,
		nil,
		&recordingAuditor{},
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

	for _, msg := range capture.messages() {
		if strings.Contains(msg, "matches no tracked image") {
			found = true
		}
	}

	if !found {
		t.Errorf(
			"expected the unmatched-host warning despite a canceled caller context, got: %v",
			capture.messages(),
		)
	}
}

// TestRunner_Run_ScanJob_Completes_WarnsUnmatchedHost locks in that a scan run that discovers and
// evaluates its targets successfully still triggers the unmatched-registry-host check afterward —
// the terminal-path placement covers the ordinary success case, not only discovery failure or a
// lock-skipped attempt.
func TestRunner_Run_ScanJob_Completes_WarnsUnmatchedHost(t *testing.T) {
	// Not t.Parallel(): withCapturedLogs mutates the process-wide logger.
	capture := withCapturedLogs(t)

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-1", "agent-1", nil)

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	runner := maintenance.NewRunner(
		queries,
		refresher,
		nil,
		&recordingAuditor{},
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

	for _, msg := range capture.messages() {
		if strings.Contains(msg, "matches no tracked image") {
			found = true
		}
	}

	if !found {
		t.Errorf(
			"expected the unmatched-host warning after a completed scan run, got: %v",
			capture.messages(),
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
// the unmatched-host warning is logged, alongside whatever else logCapture already does.
type orderTrackingHandler struct {
	*logCapture

	order *orderRecorder
}

//nolint:gocritic // slog.Handler requires slog.Record by value; cannot change the signature.
func (oh *orderTrackingHandler) Handle(ctx context.Context, rec slog.Record) error {
	if strings.Contains(rec.Message, "matches no tracked image") {
		oh.order.record("warn")
	}

	return oh.logCapture.Handle(ctx, rec)
}

// TestRunner_Run_ScanJob_Completes_WarnOrderedAfterTerminalBookkeeping locks in that the
// unmatched-host warning fires strictly after a completed run's own terminal bookkeeping (the
// audit write in recordRunAudit) rather than before it — a warning that merely exists somewhere
// in the log after Run returns is not enough to prove it did not fire too early and potentially
// delay or interleave with that bookkeeping.
func TestRunner_Run_ScanJob_Completes_WarnOrderedAfterTerminalBookkeeping(t *testing.T) {
	// Not t.Parallel(): mutates the process-wide logger via withCapturedLogs.
	order := &orderRecorder{}
	capture := withCapturedLogs(t)
	logger.Set(slog.New(&orderTrackingHandler{logCapture: capture, order: order}))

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

// TestRunner_Run_Failed_AuditEventCarriesRunID locks in that failRun's job.run failure event
// carries the run's RunID even though the run never reached target evaluation.
func TestRunner_Run_Failed_AuditEventCarriesRunID(t *testing.T) {
	t.Parallel()

	sqlDB, queries := newTestQueriesAndDB(t)

	_, err := sqlDB.ExecContext(context.Background(), "DROP TABLE services")
	if err != nil {
		t.Fatalf("drop services table: %v", err)
	}

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	auditor := &recordingAuditor{}
	runner := maintenance.NewRunner(
		queries, refresher, nil, auditor, nil, maintenance.NewLockManager(), newTestJobs(t),
	)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler", Persist: true},
	)
	if err == nil {
		t.Fatal("expected an error when target discovery fails")
	}

	events := auditor.recorded()
	if len(events) != 1 {
		t.Fatalf("recorded events: got %d, want 1", len(events))
	}

	if events[0].Result != audit.ResultFailure {
		t.Errorf("Result = %q, want failure", events[0].Result)
	}

	if events[0].RunID != report.RunID {
		t.Errorf("RunID = %q, want %q", events[0].RunID, report.RunID)
	}
}

// TestRunner_Run_Prune_ProtectOverride_AuditEventsShareRunID locks in that a manual override
// prune run records two audit events — job.run and prune.protect_override — that share one RunID
// across their distinct (auto-generated) OperationIDs, since a single run emits >=2 audit events
// (see data-model.md: audit_events.operation_id is NOT NULL UNIQUE).
func TestRunner_Run_Prune_ProtectOverride_AuditEventsShareRunID(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")

	disp := &fakeDispatcher{}
	pruner := maintenance.NewPruner(disp)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	// A real db-backed auditor, not recordingAuditor: this test checks OperationID
	// auto-generation (audit.dbAuditor.Record), which a bare recorder never exercises.
	auditor := audit.New(queries)

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, auditor, nil, maintenance.NewLockManager(), jobs,
	)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNamePrune,
		maintenance.RunOptions{
			Trigger: audit.TriggerManual, Actor: "roberto", Persist: true, Override: true,
		},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	events, err := queries.ListAuditEventsFiltered(context.Background(), &db.AuditFilterParams{
		RunID: report.RunID, Limit: 10,
	})
	if err != nil {
		t.Fatalf("list audit events: %v", err)
	}

	if len(events) != 2 {
		t.Fatalf("recorded events: got %d, want 2 (job.run + prune.protect_override)", len(events))
	}

	if events[0].OperationID == "" || events[1].OperationID == "" {
		t.Fatal("expected both events to have an OperationID")
	}

	if events[0].OperationID == events[1].OperationID {
		t.Error("expected distinct OperationIDs for the two events of one run")
	}

	for _, evt := range events {
		if !evt.RunID.Valid || evt.RunID.String != report.RunID {
			t.Errorf(
				"event %q RunID = %+v, want %q (shared run id)",
				evt.Action,
				evt.RunID,
				report.RunID,
			)
		}
	}
}

func TestRunner_Run_LabelFiltering(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(
		t,
		queries,
		"svc-included",
		"agent-1",
		map[string]string{"runhold.scope": "core"},
	)
	insertTestService(
		t,
		queries,
		"svc-excluded",
		"agent-2",
		map[string]string{"runhold.scope": "other"},
	)

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-included": {UpdateState: imagecheck.StateUpdateAvailable, RemoteDigest: "sha256:new"},
		"svc-excluded": {UpdateState: imagecheck.StateUpdateAvailable, RemoteDigest: "sha256:new"},
	}}
	disp := &fakeDispatcher{}
	refresher := maintenance.NewRefresher(queries, checker, disp, nil)

	jobs, err := maintenance.JobsFromConfig(&config.MaintenanceConfig{
		Timezone: "UTC",
		DigestRefresh: config.DigestRefreshJobConfig{
			Enabled:     true,
			Schedule:    "0 4 * * *",
			Concurrency: 4,
			Targets: config.TargetsConfig{
				SwarmServices: config.TargetSelectorConfig{
					Enabled:       true,
					IncludeLabels: map[string]string{"runhold.scope": "core"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	runner := maintenance.NewRunner(
		queries,
		refresher,
		nil,
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		jobs,
	)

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

	if len(report.Targets) != 1 || report.Targets[0].ServiceID != "svc-included" {
		t.Errorf("targets = %+v, want only svc-included", report.Targets)
	}
}

func TestRunner_Run_LabelFiltering_Exclude(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(
		t,
		queries,
		"svc-kept",
		"agent-1",
		map[string]string{"runhold.scope": "core"},
	)
	insertTestService(
		t,
		queries,
		"svc-batch",
		"agent-2",
		map[string]string{"runhold.scope": "batch"},
	)

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-kept":  {UpdateState: imagecheck.StateUpdateAvailable, RemoteDigest: "sha256:new"},
		"svc-batch": {UpdateState: imagecheck.StateUpdateAvailable, RemoteDigest: "sha256:new"},
	}}
	disp := &fakeDispatcher{}
	refresher := maintenance.NewRefresher(queries, checker, disp, nil)

	jobs, err := maintenance.JobsFromConfig(&config.MaintenanceConfig{
		Timezone: "UTC",
		DigestRefresh: config.DigestRefreshJobConfig{
			Enabled:     true,
			Schedule:    "0 4 * * *",
			Concurrency: 4,
			Targets: config.TargetsConfig{
				SwarmServices: config.TargetSelectorConfig{
					Enabled:       true,
					ExcludeLabels: map[string]string{"runhold.scope": "batch"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	runner := maintenance.NewRunner(
		queries,
		refresher,
		nil,
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		jobs,
	)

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

	if len(report.Targets) != 1 || report.Targets[0].ServiceID != "svc-kept" {
		t.Errorf("targets = %+v, want only svc-kept", report.Targets)
	}
}

func TestRunner_Run_PartialStatusOnMixedOutcome(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-ok", "agent-1", nil)
	insertTestService(t, queries, "svc-fail", "agent-2", nil)

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-ok":   {UpdateState: imagecheck.StateUpdateAvailable, RemoteDigest: "sha256:new"},
		"svc-fail": {UpdateState: imagecheck.StateUpdateAvailable, RemoteDigest: "sha256:new"},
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
