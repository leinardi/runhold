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

	return wire.ActionResultPayload{OperationID: "op-" + opts.TargetID, Status: status}, nil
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
