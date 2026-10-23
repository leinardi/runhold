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
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/transport/wire"
	"github.com/leinardi/runhold/internal/workloadid"
)

// fakeChecker implements maintenance.Checker, returning a per-service configured result.
type fakeChecker struct {
	mu     sync.Mutex
	byID   map[string]imagecheck.Result
	err    error
	calls  atomic.Int32
	fCalls atomic.Int32
	// rechecks are the targets RecheckImage was asked about, in order; recheckResult and
	// recheckErr are what it answers.
	rechecks      []checkmodel.CheckTarget
	recheckResult imagecheck.Result
	recheckErr    error
	// imageChecks are the non-service targets CheckTargets was asked about; targetErrs fails the
	// check of a target by ID.
	imageChecks []checkmodel.CheckTarget
	targetErrs  map[string]error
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

	return imagecheck.Result{UpdateState: checkmodel.StateCurrent}, fkc.err
}

func (fkc *fakeChecker) CheckForce(
	ctx context.Context,
	svc *db.Service,
) (imagecheck.Result, error) {
	fkc.fCalls.Add(1)

	return fkc.Check(ctx, svc)
}

// CheckTargets answers each target that is not a service from byID, keyed on the target's ID,
// and records the targets so a test can see what the scan asked about.
func (fkc *fakeChecker) CheckTargets(
	_ context.Context,
	targets []checkmodel.CheckTarget,
) ([]imagecheck.TargetCheck, error) {
	fkc.mu.Lock()
	defer fkc.mu.Unlock()

	fkc.imageChecks = append(fkc.imageChecks, targets...)

	checks := make([]imagecheck.TargetCheck, len(targets))

	for idx := range targets {
		checks[idx].Result = imagecheck.Result{UpdateState: checkmodel.StateCurrent}

		if res, ok := fkc.byID[targets[idx].ID]; ok {
			checks[idx].Result = res
		}

		checks[idx].Err = fkc.targetErrs[targets[idx].ID]
	}

	return checks, nil
}

func (fkc *fakeChecker) RecheckImage(
	_ context.Context,
	target *checkmodel.CheckTarget,
) (imagecheck.Result, error) {
	fkc.mu.Lock()
	defer fkc.mu.Unlock()

	fkc.rechecks = append(fkc.rechecks, *target)

	return fkc.recheckResult, fkc.recheckErr
}

func (fkc *fakeChecker) recheckedTargets() []checkmodel.CheckTarget {
	fkc.mu.Lock()
	defer fkc.mu.Unlock()

	return append([]checkmodel.CheckTarget(nil), fkc.rechecks...)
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
	// output is what every call answers with, for a case that needs the agent's payload — a prune's
	// per-category result. Set before the run and only read during it.
	output *wire.OutputRef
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
		OutputRef:      fdp.output,
	}, nil
}

func newTestQueries(t *testing.T) *db.Queries {
	t.Helper()

	_, queries := newTestQueriesAndDB(t)

	return queries
}

func newTestQueriesAndDB(t *testing.T) (*sql.DB, *db.Queries) {
	t.Helper()

	sqlDB := dbtest.Open(t)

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
		"svc-eligible": {UpdateState: checkmodel.StateUpdateAvailable, RemoteDigest: "sha256:new"},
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
		"svc-eligible": {UpdateState: checkmodel.StateUpdateAvailable, RemoteDigest: "sha256:new"},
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
		"svc-eligible": {UpdateState: checkmodel.StateUpdateAvailable, RemoteDigest: "sha256:new"},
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
		"svc-eligible": {UpdateState: checkmodel.StateUpdateAvailable, RemoteDigest: "sha256:new"},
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
			UpdateState:  checkmodel.StateUpdateAvailable,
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

	// A service line names no node: the agent that reported the service is not a node, and its
	// tasks run wherever Swarm placed them.
	if report.Targets[0].Node != "" {
		t.Errorf("node = %q, want none for a Swarm service", report.Targets[0].Node)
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
		"svc-eligible": {UpdateState: checkmodel.StateUpdateAvailable, RemoteDigest: "sha256:new"},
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
		"svc-eligible": {UpdateState: checkmodel.StateUpdateAvailable, RemoteDigest: "sha256:new"},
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
		"svc-a": {UpdateState: checkmodel.StateCurrent},
		"svc-b": {UpdateState: checkmodel.StateCurrent},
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
		"svc-a": {UpdateState: checkmodel.StateCurrent},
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
		byID: map[string]imagecheck.Result{"svc-a": {UpdateState: checkmodel.StateCurrent}},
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

// TestRunner_Run_ScanJob_ChecksEveryWorkload: a scan's scope reads "All workloads", and the
// workloads view lists Compose services and standalone containers beside the services. Each gets
// one line, a Compose service once however many replicas it runs, while a Swarm task's container
// and a `compose run` one-off — neither a workload — get none. A Compose service on mixed images
// and an image nobody can name are reported rather than asked about, and a line names the node its
// container runs on, never the agent.
func TestRunner_Run_ScanJob_ChecksEveryWorkload(t *testing.T) {
	t.Parallel()

	const bareID = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-1", "agent-1", nil)
	insertTestNode(t, queries, "node-a", "", "")
	insertTestNode(t, queries, "node-b", "", "")

	composeID := workloadid.Compose("agent-1", "media", "web")
	media := scanContainer{
		project: "media",
		service: "web",
		image:   "nginx:1",
		digest:  "nginx@sha256:old",
		node:    "node-a",
	}

	seedScanContainer(t, queries, "mixed-app-1", &scanContainer{
		project: "mixed", service: "app", image: "nginx:1", digest: "nginx@sha256:one",
	})
	seedScanContainer(t, queries, "mixed-app-2", &scanContainer{
		project: "mixed", service: "app", image: "nginx:2", digest: "nginx@sha256:two",
	})
	seedScanContainer(t, queries, "local-built-1", &scanContainer{
		project: "local", service: "built", image: bareID, imageID: bareID,
	})
	seedScanContainer(t, queries, "broken", &scanContainer{image: "redis:7", node: "node-b"})

	seedScanContainer(t, queries, "media-web-1", &media)
	seedScanContainer(t, queries, "media-web-2", &media)
	seedScanContainer(
		t,
		queries,
		"solo",
		&scanContainer{image: "redis:7", digest: "redis@sha256:aaa"},
	)
	seedScanContainer(t, queries, "untagged", &scanContainer{image: bareID, imageID: bareID})
	seedScanContainer(
		t,
		queries,
		"svc-1-task",
		&scanContainer{image: "nginx:latest", taskID: "task-1"},
	)
	seedScanContainer(t, queries, "media-run", &scanContainer{
		project: "media", service: "web", image: "nginx:1",
		labels: `{"com.docker.compose.oneoff":"True"}`,
	})

	checker := &fakeChecker{
		byID: map[string]imagecheck.Result{
			composeID: {UpdateState: checkmodel.StateUpdateAvailable, RemoteDigest: "sha256:new"},
			"solo":    {UpdateState: checkmodel.StateSemverPinned},
		},
		targetErrs: map[string]error{"broken": errCheckFailed},
	}
	runner := maintenance.NewRunner(
		queries,
		maintenance.NewRefresher(queries, checker, &fakeDispatcher{}, nil),
		nil,
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		newTestJobs(t),
	)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameImageScan,
		maintenance.RunOptions{Trigger: audit.TriggerManual, Actor: "admin"},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	want := map[string]maintenance.TargetResult{
		"svc-1": {
			TargetType: "service", Result: "skipped", Detail: "up to date", OldDigest: "sha256:old",
		},
		"media/web": {
			TargetType: "compose_service", Result: "would_refresh",
			Detail: "would refresh to new digest", OldDigest: "sha256:old", NewDigest: "sha256:new",
			Node: "node-a",
		},
		"solo": {
			TargetType: "container", Result: "skipped", Detail: "skipped: semver-pinned",
			OldDigest: "sha256:aaa",
		},
		"untagged": {
			TargetType: "container", Result: "skipped",
			Detail: "skipped: the image names no registry repository to check",
		},
		"mixed/app": {
			TargetType: "compose_service",
			Result:     "skipped",
			OldDigest:  "sha256:one",
			Detail:     "skipped: the instances run different images; there is no single digest to compare",
		},
		"local/built": {
			TargetType: "compose_service", Result: "skipped",
			Detail: "skipped: the image names no registry repository to check",
		},
		"broken": {
			TargetType: "container", Result: "failed", Node: "node-b",
			Detail: `check image "redis:7": parse image ref`,
		},
	}

	if report.Summary.Scanned != len(want) || len(report.Targets) != len(want) {
		t.Fatalf("scanned %d, %d lines; want %d: %+v",
			report.Summary.Scanned, len(report.Targets), len(want), report.Targets)
	}

	for _, line := range report.Targets {
		expected, ok := want[line.TargetName]
		if !ok {
			t.Errorf("unexpected line for %q: %+v", line.TargetName, line)

			continue
		}

		if line.TargetType != expected.TargetType || line.Result != expected.Result ||
			line.Detail != expected.Detail || line.OldDigest != expected.OldDigest ||
			line.NewDigest != expected.NewDigest {
			t.Errorf("line %q = %+v, want %+v", line.TargetName, line, expected)
		}

		// A service line names no node: its reporting agent is not where its tasks run.
		if line.Node != expected.Node {
			t.Errorf("line %q node = %q, want %q", line.TargetName, line.Node, expected.Node)
		}

		// Only a service line carries the legacy service pair: a container ID in serviceId would
		// resolve to a service that does not exist.
		if line.TargetType != "service" && (line.ServiceID != "" || line.Service != "") {
			t.Errorf(
				"line %q carries service fields %q/%q",
				line.TargetName,
				line.ServiceID,
				line.Service,
			)
		}
	}

	if report.Summary.Updated != 1 || report.Summary.Skipped != 5 || report.Summary.Failed != 1 {
		t.Errorf("summary = %+v, want 1 would-refresh, 5 skipped and 1 failed", report.Summary)
	}

	checked := checker.imageChecks
	if len(checked) != 3 {
		t.Fatalf(
			"image checks = %+v, want the Compose service and the two named containers",
			checked,
		)
	}

	for _, target := range checked {
		if target.ID == composeID &&
			(len(target.Platforms) != 1 || !target.PlatformsComplete) {
			t.Errorf(
				"compose target platforms = %+v (complete %v), want its one platform, complete",
				target.Platforms,
				target.PlatformsComplete,
			)
		}
	}
}

// TestRunner_Run_ScanJob_PinnedIsNotUpToDate: a pinned reference was never compared with anything,
// so its line says it was skipped as pinned. Only a current image reads "up to date".
func TestRunner_Run_ScanJob_PinnedIsNotUpToDate(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-current", "agent-1", nil)
	upsertServiceForAgent(t, queries, "svc-digest", "agent-1")
	upsertServiceForAgent(t, queries, "svc-semver", "agent-1")
	upsertServiceForAgent(t, queries, "svc-major", "agent-1")

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-current": {UpdateState: checkmodel.StateCurrent},
		"svc-digest":  {UpdateState: checkmodel.StatePinned},
		"svc-semver":  {UpdateState: checkmodel.StateSemverPinned},
		"svc-major":   {UpdateState: checkmodel.StateMajorAvailable},
	}}
	runner := maintenance.NewRunner(
		queries,
		maintenance.NewRefresher(queries, checker, &fakeDispatcher{}, nil),
		nil,
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		newTestJobs(t),
	)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameImageScan,
		maintenance.RunOptions{Trigger: audit.TriggerManual, Actor: "admin"},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	want := map[string]string{
		"svc-current": "up to date",
		"svc-digest":  "skipped: pinned",
		"svc-semver":  "skipped: semver-pinned",
		"svc-major":   "skipped: image state is " + checkmodel.StateMajorAvailable,
	}

	for _, line := range report.Targets {
		if line.Result != "skipped" || line.Detail != want[line.TargetName] {
			t.Errorf("line %q = %s %q, want skipped %q",
				line.TargetName, line.Result, line.Detail, want[line.TargetName])
		}
	}

	if len(report.Targets) != len(want) {
		t.Errorf("lines = %d, want %d", len(report.Targets), len(want))
	}
}

// scanContainer is what seedScanContainer varies between containers.
type scanContainer struct {
	project, service string
	image, imageID   string
	digest           string
	taskID           string
	labels           string
	node             string
}

func seedScanContainer(t *testing.T, queries *db.Queries, containerID string, spec *scanContainer) {
	t.Helper()

	err := queries.UpsertContainer(context.Background(), &db.UpsertContainerParams{
		ContainerID:    containerID,
		AgentID:        sql.NullString{String: "agent-1", Valid: true},
		NodeID:         sql.NullString{String: spec.node, Valid: spec.node != ""},
		Name:           containerID,
		ImageRef:       spec.image,
		ImageID:        sql.NullString{String: spec.imageID, Valid: spec.imageID != ""},
		ImageDigest:    sql.NullString{String: spec.digest, Valid: spec.digest != ""},
		Status:         "running",
		ComposeProject: sql.NullString{String: spec.project, Valid: spec.project != ""},
		ComposeService: sql.NullString{String: spec.service, Valid: spec.service != ""},
		SwarmTaskID:    sql.NullString{String: spec.taskID, Valid: spec.taskID != ""},
		PlatformOS:     sql.NullString{String: "linux", Valid: true},
		PlatformArch:   sql.NullString{String: "amd64", Valid: true},
		Labels:         sql.NullString{String: spec.labels, Valid: spec.labels != ""},
		CollectedAt:    time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed container %q: %v", containerID, err)
	}
}
