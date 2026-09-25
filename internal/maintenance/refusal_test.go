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
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

type noopPublisher struct{}

func (noopPublisher) PublishAudit(*audit.Event) {}

const refusalMessage = "service update is not supported for this service: its spec attaches " +
	"networks through the deprecated top-level Networks field, which an update would drop; " +
	"redeploy the service from its definition"

// TestRunner_Run_DigestRefresh_ServiceUpdateRefusal follows an agent's refusal of one service's
// refresh through everything a scheduled run persists about it, with the real dispatcher in the
// loop. Maintenance keeps the message rather than the code -- the history row and the run report
// carry a sentence and a generic failure class -- so the code itself is asserted where it is kept,
// on the audit event the run links to. The other service in the same run still refreshes.
func TestRunner_Run_DigestRefresh_ServiceUpdateRefusal(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-legacy", "agent-legacy", nil)
	insertTestService(t, queries, "svc-ok", "agent-ok", nil)

	agentHub := hub.New(queries, nil)
	refused := apitest.FailOnce(t, agentHub, "agent-legacy",
		wire.ErrorCodeServiceUpdateUnsupported, refusalMessage)
	applied := apitest.AnswerOnce(t, agentHub, "agent-ok", nil)

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-legacy": {UpdateState: checkmodel.StateUpdateAvailable, RemoteDigest: "sha256:new"},
		"svc-ok":     {UpdateState: checkmodel.StateUpdateAvailable, RemoteDigest: "sha256:new"},
	}}
	refresher := maintenance.NewRefresher(
		queries, checker, dispatcher.New(agentHub, noopPublisher{}, queries), nil)
	runner := maintenance.NewRunner(
		queries, refresher, nil, noopAuditor{}, nil, maintenance.NewLockManager(), newTestJobs(t),
	)

	report, err := runner.Run(context.Background(), maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{Trigger: audit.TriggerSchedule, Actor: "scheduler", Persist: true})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	for name, actions := range map[string]<-chan wire.ActionType{"refused": refused, "applied": applied} {
		select {
		case action := <-actions:
			if action != maintenance.DigestRefreshAction {
				t.Errorf("%s agent was asked for %q", name, action)
			}
		default:
			t.Errorf("%s agent was never dispatched to", name)
		}
	}

	if report.Summary.Updated != 1 || report.Summary.Failed != 1 {
		t.Errorf("summary = %+v, want one updated and one failed", report.Summary)
	}

	details := map[string]string{}
	for _, target := range report.Targets {
		details[target.ServiceID] = target.Detail
	}

	if !strings.Contains(details["svc-legacy"], refusalMessage) {
		t.Errorf("refused target detail = %q, want the refusal message", details["svc-legacy"])
	}

	assertRefusedHistory(t, queries)
	assertLinkedRefusalEvent(t, queries, report.RunID)

	okRuns, err := queries.ListImageUpdateRunsByTarget(context.Background(), "service", "svc-ok")
	if err != nil || len(okRuns) != 1 || okRuns[0].Outcome != maintenance.OutcomeApplied {
		t.Errorf("svc-ok history = %+v (%v), want one applied row", okRuns, err)
	}
}

func assertRefusedHistory(t *testing.T, queries *db.Queries) {
	t.Helper()

	runs, err := queries.ListImageUpdateRunsByTarget(context.Background(), "service", "svc-legacy")
	if err != nil || len(runs) != 1 {
		t.Fatalf("svc-legacy history rows = %d (%v), want 1", len(runs), err)
	}

	if !maintenance.NeedsAttention(runs[0].Outcome) {
		t.Errorf("history outcome = %q, want one that needs attention", runs[0].Outcome)
	}

	if runs[0].FailureDetail.String != refusalMessage {
		t.Errorf("failure_detail = %q, want the refusal message", runs[0].FailureDetail.String)
	}

	if runs[0].NewDigest.Valid {
		t.Errorf("new_digest = %q, want none: nothing was refreshed", runs[0].NewDigest.String)
	}
}

func assertLinkedRefusalEvent(t *testing.T, queries *db.Queries, runID string) {
	t.Helper()

	events, err := queries.ListAuditEvents(context.Background(),
		db.ListAuditEventsParams{Limit: 50})
	if err != nil {
		t.Fatalf("list audit events: %v", err)
	}

	for idx := range events {
		evt := &events[idx]
		if evt.TargetID != "svc-legacy" {
			continue
		}

		if evt.RunID.String != runID {
			t.Errorf("event run_id = %q, want the run's %q", evt.RunID.String, runID)
		}

		outcome, ok := audit.ParseOutcome([]byte(evt.Outcome.String))
		if !ok || outcome.Error == nil || outcome.Error.Code != audit.ErrServiceUpdateUnsupported {
			t.Errorf("event outcome = %q, want error code %q",
				evt.Outcome.String, audit.ErrServiceUpdateUnsupported)
		}

		return
	}

	t.Fatal("no audit event was recorded for the refused service")
}
