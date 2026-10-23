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
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/maintenance"
)

const (
	skipAction = "refresh.skipped"
	// skipTargetID is the one service every test here seeds: it has no agent, so every run decides
	// the same agent-offline skip about it.
	skipTargetID = "svc-offline"
)

// newSkipRunner builds a runner whose audit events land in the database, which is what the skip
// deduper reads: a recorder that only keeps events in memory would make every run look like the
// first one.
func newSkipRunner(t *testing.T, queries *db.Queries) *maintenance.Runner {
	t.Helper()

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	return maintenance.NewRunner(
		queries, refresher, nil, audit.New(queries), nil,
		maintenance.NewLockManager(), newTestJobs(t),
	)
}

func runRefreshJob(t *testing.T, runner *maintenance.Runner, opts maintenance.RunOptions) {
	t.Helper()

	_, err := runner.Run(context.Background(), maintenance.JobNameDigestRefresh, opts)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func skipEvents(t *testing.T, queries *db.Queries) []db.AuditEvent {
	t.Helper()

	events, err := queries.ListAuditEventsFiltered(context.Background(), &db.AuditFilterParams{
		Action:   skipAction,
		TargetID: skipTargetID,
		Limit:    50,
	})
	if err != nil {
		t.Fatalf("list audit events: %v", err)
	}

	return events
}

// TestNoteRefreshSkip_WritesOnChangeStaysSilentOnRepeat is the rule the whole action exists for: a
// condition that persists across scan ticks is recorded once, not once per tick.
func TestNoteRefreshSkip_WritesOnChangeStaysSilentOnRepeat(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, skipTargetID, "", nil)

	runner := newSkipRunner(t, queries)
	opts := maintenance.RunOptions{
		Trigger: audit.TriggerSchedule,
		Actor:   "scheduler",
		Persist: true,
	}

	runRefreshJob(t, runner, opts)

	events := skipEvents(t, queries)
	if len(events) != 1 {
		t.Fatalf("after the first run: got %d skip events, want 1", len(events))
	}

	if events[0].Result != string(audit.ResultSuccess) {
		t.Errorf("Result = %q, want %q", events[0].Result, audit.ResultSuccess)
	}

	outcome, ok := audit.ParseOutcome([]byte(events[0].Outcome.String))
	if !ok || outcome.Reason == nil {
		t.Fatalf("outcome %q did not parse into a reason arm", events[0].Outcome.String)
	}

	if outcome.Reason.Reason != audit.ReasonAgentOffline {
		t.Errorf("reason = %q, want %q", outcome.Reason.Reason, audit.ReasonAgentOffline)
	}

	// node_id is a node ID, and a Swarm service has tasks on however many nodes Swarm chose. The
	// agent ID the run report carries would be listed in the Activity node facet beside real node
	// IDs and match no node filter.
	if events[0].NodeID.Valid && events[0].NodeID.String != "" {
		t.Errorf("NodeID = %q, want empty for a Swarm service", events[0].NodeID.String)
	}

	// The second tick decides exactly the same thing. Nothing new happened, so nothing is written.
	runRefreshJob(t, runner, opts)

	if events := skipEvents(t, queries); len(events) != 1 {
		t.Fatalf("after the repeat run: got %d skip events, want 1", len(events))
	}
}

// TestNoteRefreshSkip_WritesAgainAfterAnotherEvent covers the other half of the rule: the deduper
// compares against the last event of any kind, so once something else is recorded about the target
// the next skip is news again. Without it a target that recovered and then broke the same way would
// never be reported a second time.
func TestNoteRefreshSkip_WritesAgainAfterAnotherEvent(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, skipTargetID, "", nil)

	runner := newSkipRunner(t, queries)
	opts := maintenance.RunOptions{
		Trigger: audit.TriggerSchedule,
		Actor:   "scheduler",
		Persist: true,
	}

	runRefreshJob(t, runner, opts)

	auditor := audit.New(queries)

	err := auditor.Record(context.Background(), &audit.Event{
		Trigger:    audit.TriggerManual,
		Actor:      "roberto",
		TargetType: audit.TargetService,
		TargetID:   skipTargetID,
		TargetName: skipTargetID,
		Action:     "service.restart",
		Result:     audit.ResultSuccess,
		StartedAt:  time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("record intervening event: %v", err)
	}

	runRefreshJob(t, runner, opts)

	if events := skipEvents(t, queries); len(events) != 2 {
		t.Fatalf("after the intervening event: got %d skip events, want 2", len(events))
	}
}

// TestNoteRefreshSkip_DryRunRecordsNothing keeps a preview out of the record.
func TestNoteRefreshSkip_DryRunRecordsNothing(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, skipTargetID, "", nil)

	runRefreshJob(t, newSkipRunner(t, queries), maintenance.RunOptions{
		Trigger: audit.TriggerManual, Actor: "roberto", DryRun: true, Persist: true,
	})

	if events := skipEvents(t, queries); len(events) != 0 {
		t.Fatalf("a dry run recorded %d skip events, want 0", len(events))
	}
}

// TestNoteRefreshSkip_UnwritableTriggerRecordsNothing is the fail-closed half of the deduper.
//
// A trigger outside the audit_events CHECK fails the insert, and since the deduper compares against
// what was recorded, a row that never lands would be attempted again on every tick. Dropping it
// once is the quieter failure.
func TestNoteRefreshSkip_UnwritableTriggerRecordsNothing(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, skipTargetID, "", nil)

	runner := newSkipRunner(t, queries)
	// Persist is off: ops_history has the same CHECK, and this test is about the skip row, not
	// about how a run with an impossible trigger is recorded.
	opts := maintenance.RunOptions{Trigger: audit.Trigger("cron-daemon"), Actor: "x"}

	runRefreshJob(t, runner, opts)
	runRefreshJob(t, runner, opts)

	if events := skipEvents(t, queries); len(events) != 0 {
		t.Fatalf("an unwritable trigger recorded %d skip events, want 0", len(events))
	}
}

// TestNoteRefreshSkip_PinnedServiceRecordsItsPolicy: a digest refresh that passes over a pinned
// service says why, the way it does for a semver pin and a Compose workload, instead of letting
// the run read as though the service had been compared and found current. A disabled label on a
// semver-pinned tag outranks the pin, so its skip names the label (monitor), not the tag.
func TestNoteRefreshSkip_PinnedServiceRecordsItsPolicy(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		check      imagecheck.Result
		wantReason audit.ReasonSlug
	}{
		{
			name:       "digest pin",
			check:      imagecheck.Result{UpdateState: checkmodel.StatePinned},
			wantReason: audit.ReasonPinned,
		},
		{
			name: "disabled label on a semver-pinned tag",
			check: imagecheck.Result{
				UpdateState: checkmodel.StateMonitor,
				Reason:      checkmodel.ReasonUpdateDisabled,
			},
			wantReason: audit.ReasonMonitor,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			const pinnedID = "svc-pinned"

			queries := newTestQueries(t)
			insertTestService(t, queries, pinnedID, "agent-1", nil)

			checker := &fakeChecker{byID: map[string]imagecheck.Result{pinnedID: tc.check}}
			runner := maintenance.NewRunner(
				queries,
				maintenance.NewRefresher(queries, checker, &fakeDispatcher{}, nil),
				nil, audit.New(queries), nil, maintenance.NewLockManager(), newTestJobs(t),
			)

			runRefreshJob(t, runner, maintenance.RunOptions{
				Trigger: audit.TriggerSchedule, Actor: "scheduler", Persist: true,
			})

			events, err := queries.ListAuditEventsFiltered(
				context.Background(),
				&db.AuditFilterParams{
					Action:   skipAction,
					TargetID: pinnedID,
					Limit:    50,
				},
			)
			if err != nil {
				t.Fatalf("list audit events: %v", err)
			}

			if len(events) != 1 {
				t.Fatalf("got %d skip events, want 1", len(events))
			}

			outcome, ok := audit.ParseOutcome([]byte(events[0].Outcome.String))
			if !ok || outcome.Reason == nil {
				t.Fatalf("outcome %q did not parse into a reason arm", events[0].Outcome.String)
			}

			if outcome.Reason.Phase != audit.PhasePolicy || outcome.Reason.Reason != tc.wantReason {
				t.Errorf("skip = %s/%s, want %s/%s", outcome.Reason.Phase, outcome.Reason.Reason,
					audit.PhasePolicy, tc.wantReason)
			}
		})
	}
}
