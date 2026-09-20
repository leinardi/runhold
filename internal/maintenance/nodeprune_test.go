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
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/testsync"
)

// TestRunner_PlanNodePrune_ReturnsDryRunTarget covers the node-scoped preview endpoint's engine
// method: it must use the configured prune job's policy and always run dry (never delete).
func TestRunner_PlanNodePrune_ReturnsDryRunTarget(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")

	disp := &fakeDispatcher{}
	pruner := maintenance.NewPruner(disp)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	target, err := runner.PlanNodePrune(context.Background(), "node-1")
	if err != nil {
		t.Fatalf("PlanNodePrune: %v", err)
	}

	if target.Result != "would_prune" {
		t.Errorf("Result = %q, want would_prune", target.Result)
	}

	if got := disp.lastParams["node-1"]["dry_run"]; got != "true" {
		t.Errorf("dry_run param = %q, want %q", got, "true")
	}

	if got := disp.lastParams["node-1"]["protect_override"]; got != "false" {
		t.Errorf("protect_override param = %q, want %q (preview never overrides)", got, "false")
	}
}

// TestRunner_PlanNodePrune_QuarantinedNodeStillPlans: a quarantine blocks mutations, and a preview
// is not one. Refusing to preview a quarantined node would withhold exactly the information an
// operator needs to decide whether to acknowledge the block.
func TestRunner_PlanNodePrune_QuarantinedNodeStillPlans(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")
	seedNodeQuarantine(t, queries, "node-1")

	disp := &fakeDispatcher{}
	pruner := maintenance.NewPruner(disp)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	target, err := runner.PlanNodePrune(context.Background(), "node-1")
	if err != nil {
		t.Fatalf("PlanNodePrune: %v", err)
	}

	if target.Result != "would_prune" {
		t.Fatalf("Result = %q (%s), want would_prune", target.Result, target.Detail)
	}
}

// seedNodeQuarantine blocks a node the way production does: an intent, then a settle that records
// an indeterminate outcome and attaches the block in the same transaction.
func seedNodeQuarantine(t *testing.T, queries *db.Queries, nodeID string) {
	t.Helper()

	ctx := context.Background()
	now := time.Now().UTC()
	operationID := "op-" + nodeID

	err := queries.AcquireActionIntent(ctx, &db.ActionIntent{
		OperationID: operationID,
		Trigger:     string(audit.TriggerSchedule),
		Actor:       "scheduler",
		TargetType:  string(audit.TargetNode),
		TargetID:    nodeID,
		Action:      "node.prune",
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
			TargetType:  string(audit.TargetNode),
			TargetID:    nodeID,
			Action:      "node.prune",
			Result:      string(audit.ResultIndeterminate),
			StartedAt:   now,
		},
		Quarantine: &db.ActionQuarantine{
			TargetType:  string(audit.TargetNode),
			TargetID:    nodeID,
			OperationID: operationID,
			Reason:      "indeterminate_outcome",
			CreatedAt:   now,
		},
	})
	if err != nil || !claimed {
		t.Fatalf("seed quarantine: claimed=%v err=%v", claimed, err)
	}
}

// TestRunner_PlanNodePrune_OfflineAgentReportsFailed mirrors the scheduled-job behavior
// (edge-cases.md §15.12): an unreachable agent must be reported failed, not silently skipped.
func TestRunner_PlanNodePrune_OfflineAgentReportsFailed(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "offline")

	pruner := maintenance.NewPruner(&fakeDispatcher{})
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Policy: config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	target, err := runner.PlanNodePrune(context.Background(), "node-1")
	if err != nil {
		t.Fatalf("PlanNodePrune: %v", err)
	}

	if target.Result != "failed" {
		t.Errorf("Result = %q, want failed", target.Result)
	}
}

// TestRunner_PlanNodePrune_UnknownNodeReturnsError covers the 404 path the HTTP handler maps.
func TestRunner_PlanNodePrune_UnknownNodeReturnsError(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)

	pruner := maintenance.NewPruner(&fakeDispatcher{})
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Policy: config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries, refresher, pruner, noopAuditor{}, nil, maintenance.NewLockManager(), jobs,
	)

	_, err := runner.PlanNodePrune(context.Background(), "does-not-exist")
	if err == nil {
		t.Fatal("expected an error for an unknown node")
	}
}

// --- node-scoped run ----------------------------------------------------------------------------

func newNodePruneRunner(
	t *testing.T,
	queries *db.Queries,
	disp *fakeDispatcher,
) *maintenance.Runner {
	t.Helper()

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})

	return maintenance.NewRunner(
		queries,
		maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil),
		maintenance.NewPruner(disp),
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		jobs,
	)
}

// waitForOpsRun polls until the run reaches a terminal status — the node prune dispatches in the
// background, so the row it finishes is what the test has to wait on.
func waitForOpsRun(t *testing.T, queries *db.Queries, runID string) db.OpsHistory {
	t.Helper()

	var row db.OpsHistory

	testsync.WaitFor(
		t,
		3*time.Second,
		fmt.Sprintf("run %s to reach a terminal status", runID),
		func() bool {
			found, err := queries.GetOpsRunByRunID(context.Background(), runID)
			if err != nil {
				return false
			}

			row = found

			return row.Status != "running"
		},
	)

	return row
}

// A node prune is the prune job's own policy applied to one node, recorded in the same history as a
// scheduled run — one story for prune, whatever triggered a given run.
func TestRunner_RunNodePrune_RecordsAPruneJobRun(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")

	disp := &fakeDispatcher{}
	runner := newNodePruneRunner(t, queries, disp)

	report, err := runner.RunNodePrune(context.Background(), "node-1", maintenance.RunOptions{
		Trigger: audit.TriggerManual, Actor: "admin", Persist: true,
	})
	if err != nil {
		t.Fatalf("RunNodePrune: %v", err)
	}

	if report.Status != "running" {
		t.Errorf(
			"Status = %q, want running — the run is answered before it finishes",
			report.Status,
		)
	}

	row := waitForOpsRun(t, queries, report.RunID)

	if row.JobName != maintenance.JobNamePrune || row.JobType != "prune" {
		t.Errorf("run recorded as %s/%s, want the prune job", row.JobName, row.JobType)
	}

	if row.Trigger != string(audit.TriggerManual) || row.Actor != "admin" {
		t.Errorf("run recorded as %s/%s, want manual/admin", row.Trigger, row.Actor)
	}

	if row.DryRun {
		t.Error("a node prune deletes; it must never record itself as a dry run")
	}

	if row.Status != "completed" {
		t.Errorf("Status = %q, want completed", row.Status)
	}

	if got := disp.lastParams["node-1"]["dry_run"]; got != "false" {
		t.Errorf("dry_run param = %q, want false", got)
	}
}

// A node whose agent is not reporting is refused outright: nothing is dispatched, and no run is
// recorded for a prune that never began.
func TestRunner_RunNodePrune_OfflineAgentIsRefused(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "offline")

	disp := &fakeDispatcher{}
	runner := newNodePruneRunner(t, queries, disp)

	_, err := runner.RunNodePrune(context.Background(), "node-1", maintenance.RunOptions{
		Trigger: audit.TriggerManual, Actor: "admin", Persist: true,
	})
	if !errors.Is(err, maintenance.ErrAgentOffline) {
		t.Fatalf("err = %v, want ErrAgentOffline", err)
	}

	if atomic.LoadInt32(&disp.calls) != 0 {
		t.Error("nothing may be dispatched to a node whose agent is gone")
	}
}

// The prune job-type lock is shared with the scheduled job, so a node prune asked for while one is
// running is recorded as skipped rather than queued — exactly as a second job run would be.
func TestRunner_RunNodePrune_LockedByAnotherPruneRun(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")

	locks := maintenance.NewLockManager()

	release, _, acquired := locks.TryAcquire(maintenance.JobTypePrune, maintenance.HolderInfo{
		RunID: "other-run", JobName: maintenance.JobNamePrune, Trigger: "schedule",
	})
	if !acquired {
		t.Fatal("fixture could not take the prune lock")
	}

	defer release()

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})

	disp := &fakeDispatcher{}
	runner := maintenance.NewRunner(
		queries,
		maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil),
		maintenance.NewPruner(disp),
		noopAuditor{},
		nil,
		locks,
		jobs,
	)

	report, err := runner.RunNodePrune(context.Background(), "node-1", maintenance.RunOptions{
		Trigger: audit.TriggerManual, Actor: "admin", Persist: true,
	})
	if !errors.Is(err, maintenance.ErrJobLocked) {
		t.Fatalf("err = %v, want ErrJobLocked", err)
	}

	if report.Status != "skipped" {
		t.Errorf("Status = %q, want skipped", report.Status)
	}

	if atomic.LoadInt32(&disp.calls) != 0 {
		t.Error("a blocked prune must dispatch nothing")
	}
}

// Only a manual trigger may drop runhold.prune.protect — the same rule the scheduled job carries.
func TestRunner_RunNodePrune_OverrideOnlyOnManualTrigger(t *testing.T) {
	t.Parallel()

	cases := []struct {
		trigger audit.Trigger
		want    string
	}{
		{audit.TriggerManual, "true"},
		{audit.TriggerSchedule, "false"},
	}

	for _, tc := range cases {
		queries := newTestQueries(t)
		insertTestNode(t, queries, "node-1", "agent-1", "online")

		disp := &fakeDispatcher{}
		runner := newNodePruneRunner(t, queries, disp)

		report, err := runner.RunNodePrune(context.Background(), "node-1", maintenance.RunOptions{
			Trigger: tc.trigger, Actor: "admin", Persist: true, Override: true,
		})
		if err != nil {
			t.Fatalf("%s: RunNodePrune: %v", tc.trigger, err)
		}

		waitForOpsRun(t, queries, report.RunID)

		if got := disp.lastParams["node-1"]["protect_override"]; got != tc.want {
			t.Errorf("%s: protect_override = %q, want %q", tc.trigger, got, tc.want)
		}
	}
}

// prune.dry_run is the operator's "this job only ever previews" switch. A per-node trigger that
// deleted under it would make the switch mean nothing on the surface where a prune is easiest to
// fire, so the run honors it and records itself as the dry run it was.
func TestRunner_RunNodePrune_HonoursConfiguredDryRun(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")

	disp := &fakeDispatcher{}

	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		DryRun:   true,
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})

	runner := maintenance.NewRunner(
		queries,
		maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil),
		maintenance.NewPruner(disp),
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		jobs,
	)

	report, err := runner.RunNodePrune(context.Background(), "node-1", maintenance.RunOptions{
		Trigger: audit.TriggerManual, Actor: "admin", Persist: true,
	})
	if err != nil {
		t.Fatalf("RunNodePrune: %v", err)
	}

	if !report.DryRun {
		t.Error("a run under a dry-run job must say so in the report it hands back")
	}

	row := waitForOpsRun(t, queries, report.RunID)
	if !row.DryRun {
		t.Error("the recorded run must say it was a dry run")
	}

	if got := disp.lastParams["node-1"]["dry_run"]; got != "true" {
		t.Errorf("dry_run param = %q, want true — nothing may be deleted under a dry-run job", got)
	}
}
