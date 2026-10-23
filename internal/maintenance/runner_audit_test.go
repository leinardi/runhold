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
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/audit/audittest"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/protectoverride"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestRunner_Run_Success_AuditEventCarriesRunID locks in that recordRunAudit's job.run event
// carries the run's RunID, so Activity can link back to the run report (maintenance.md §10.7).
func TestRunner_Run_Success_AuditEventCarriesRunID(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	auditor := &audittest.Recorder{}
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

	events := auditor.Pointers()
	if len(events) != 1 {
		t.Fatalf("recorded events: got %d, want 1", len(events))
	}

	if events[0].Action != "job.run" {
		t.Errorf("Action = %q, want job.run", events[0].Action)
	}

	if events[0].RunID != report.RunID {
		t.Errorf("RunID = %q, want %q", events[0].RunID, report.RunID)
	}

	// The counts are duplicated into the outcome, not moved: prev_state still carries the summary
	// sinks have always exported.
	outcome := events[0].Outcome
	if outcome == nil || outcome.Kind != audit.KindRun {
		t.Fatalf("outcome = %+v, want a run arm", outcome)
	}

	if events[0].PrevState == "" {
		t.Error("the run summary must stay in prev_state as well")
	}
}

// TestRunner_Run_Skipped_AuditEventCarriesRunID locks in that recordSkipAudit's job.skip event
// carries the skipped attempt's own RunID.
func TestRunner_Run_Skipped_AuditEventCarriesRunID(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	locks := maintenance.NewLockManager()
	auditor := &audittest.Recorder{}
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

	events := auditor.Pointers()
	if len(events) != 1 {
		t.Fatalf("recorded events: got %d, want 1", len(events))
	}

	if events[0].Action != "job.skip" {
		t.Errorf("Action = %q, want job.skip", events[0].Action)
	}

	// The phrase is a closed slug; the sentence naming the holding run stays in error_details.
	outcome := events[0].Outcome
	if outcome == nil || outcome.Kind != audit.KindReason ||
		outcome.Reason.Reason != audit.ReasonJobLocked {
		t.Fatalf("outcome = %+v, want reason/job-locked", outcome)
	}

	if events[0].ErrorDetails == "" {
		t.Error("the skip sentence must still be recorded in error details")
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
	auditor := &audittest.Recorder{}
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

	events := auditor.Pointers()
	if len(events) != 1 {
		t.Fatalf("recorded events: got %d, want 1", len(events))
	}

	if events[0].Result != audit.ResultFailure {
		t.Errorf("Result = %q, want failure", events[0].Result)
	}

	if events[0].RunID != report.RunID {
		t.Errorf("RunID = %q, want %q", events[0].RunID, report.RunID)
	}

	// A run that never reached target evaluation has no counts to report.
	outcome := events[0].Outcome
	if outcome == nil || outcome.Kind != audit.KindError ||
		outcome.Error.Code != audit.ErrRunFailed {
		t.Fatalf("outcome = %+v, want error/run_failed", outcome)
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
	// A real db-backed auditor, not audittest.Recorder: this test checks OperationID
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

	// Lifting the protect label is a decision about targets, so it reads as one: "protect labels
	// overridden", not as a job that ran.
	for _, evt := range events {
		if evt.Action != protectoverride.Action {
			continue
		}

		outcome, ok := audit.ParseOutcome([]byte(evt.Outcome.String))
		if !ok || outcome.Kind != audit.KindReason ||
			outcome.Reason.Reason != audit.ReasonProtectOverridden {
			t.Errorf("override outcome = %q, want reason/protect-labels-overridden",
				evt.Outcome.String)
		}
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

// TestRunner_Run_PruneJobAuditReadsAsAPrune locks in that a prune job's own run event reads as a
// prune, summed over its targets: a dry run's row says what it would reclaim and would remove, as
// each node's prune does, rather than "would update" counts that mean nothing for a prune. The run
// summary stays in prev_state, where sinks have always read it.
func TestRunner_Run_PruneJobAuditReadsAsAPrune(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")
	insertTestNode(t, queries, "node-2", "agent-2", "online")

	// Every node answers with the same estimate, so the sum is twice it.
	raw, err := json.Marshal(pruneEnvelopeFixture{Result: &dockerclient.PruneResult{
		Containers: &dockerclient.PruneCategoryResult{Count: 3, SpaceReclaimed: 1_000_000},
		Images: &dockerclient.PruneCategoryResult{
			Count: 2, SpaceReclaimed: 500_000, ProtectedSkipped: 1,
		},
	}})
	if err != nil {
		t.Fatalf("marshal prune result: %v", err)
	}

	pruner := maintenance.NewPruner(&fakeDispatcher{output: &wire.OutputRef{Inline: raw}})
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	auditor := &audittest.Recorder{}
	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true, Images: true},
	})
	runner := maintenance.NewRunner(
		queries, refresher, pruner, auditor, nil, maintenance.NewLockManager(), jobs,
	)

	_, err = runner.Run(context.Background(), maintenance.JobNamePrune, maintenance.RunOptions{
		Trigger: audit.TriggerManual, Actor: "roberto", Persist: true, DryRun: true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	var run *audit.Event

	for _, evt := range auditor.Pointers() {
		if evt.Action == "job.dry_run" {
			run = evt
		}
	}

	if run == nil {
		t.Fatalf("no job.dry_run event among %d recorded", len(auditor.Pointers()))
	}

	if run.Outcome == nil || run.Outcome.Kind != audit.KindPrune || run.Outcome.Prune == nil {
		t.Fatalf("outcome = %+v, want a prune arm", run.Outcome)
	}

	want := audit.PruneOutcome{
		DryRun:           true,
		ReclaimedBytes:   3_000_000,
		Removed:          10,
		Containers:       6,
		Images:           4,
		ProtectedSkipped: 2,
	}
	if *run.Outcome.Prune != want {
		t.Errorf("prune outcome = %+v, want %+v", *run.Outcome.Prune, want)
	}

	if run.PrevState == "" {
		t.Error("the run summary must stay in prev_state")
	}
}

// TestRunner_Run_FailedPruneJobAuditKeepsItsCounts: when no target reported a prune — every
// dispatch failed — there is nothing to sum, and a zero prune would read "nothing to prune" for a
// run that never ran. The row keeps the run counts, failures included.
func TestRunner_Run_FailedPruneJobAuditKeepsItsCounts(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestNode(t, queries, "node-1", "agent-1", "online")
	insertTestNode(t, queries, "node-2", "agent-2", "online")

	pruner := maintenance.NewPruner(&fakeDispatcher{status: wire.ActionStatusFailure})
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)
	auditor := &audittest.Recorder{}
	jobs := newTestPruneJobs(t, &config.PruneJobConfig{
		Enabled:  true,
		Schedule: "30 4 * * 0",
		Targets:  config.PruneTargetsConfig{Nodes: []string{"all"}},
		Policy:   config.PrunePolicyConfig{Containers: true},
	})
	runner := maintenance.NewRunner(
		queries, refresher, pruner, auditor, nil, maintenance.NewLockManager(), jobs,
	)

	_, err := runner.Run(context.Background(), maintenance.JobNamePrune, maintenance.RunOptions{
		Trigger: audit.TriggerManual, Actor: "roberto", Persist: true, DryRun: true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	var run *audit.Event

	for _, evt := range auditor.Pointers() {
		if evt.Action == "job.dry_run" {
			run = evt
		}
	}

	if run == nil {
		t.Fatalf("no job.dry_run event among %d recorded", len(auditor.Pointers()))
	}

	if run.Outcome == nil || run.Outcome.Kind != audit.KindRun || run.Outcome.Run == nil {
		t.Fatalf("outcome = %+v, want the run counts", run.Outcome)
	}

	want := audit.RunOutcome{DryRun: true, Scanned: 2, Failed: 2}
	if *run.Outcome.Run != want {
		t.Errorf("run outcome = %+v, want %+v", *run.Outcome.Run, want)
	}
}
