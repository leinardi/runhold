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
	"testing"

	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/transport/wire"
)

var (
	errTestRegistryUnreachable = errors.New("registry unreachable")
	errTestAgentUnreachable    = errors.New("agent unreachable")
)

// TestRefresher_Evaluate_ClassificationTable locks in the eligibility classification switch
// (maintenance.md §10.3) that used to live inline in the HTTP handler. Every UpdateState /
// FailureClass / override combination the engine can observe must map to exactly one
// EligibilityClass so the scheduler and the manual HTTP endpoint agree on what "eligible" means.
func TestRefresher_Evaluate_ClassificationTable(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		check     imagecheck.Result
		override  bool
		wantClass maintenance.EligibilityClass
	}{
		{
			name: "update available",
			check: imagecheck.Result{
				UpdateState:  checkmodel.StateUpdateAvailable,
				RemoteDigest: "sha256:new",
			},
			wantClass: maintenance.ClassEligible,
		},
		{
			name: "update available but registry unreachable for remote digest",
			check: imagecheck.Result{
				UpdateState:  checkmodel.StateUpdateAvailable,
				RemoteDigest: "",
			},
			wantClass: maintenance.ClassNoRemoteDigest,
		},
		{
			name:      "current",
			check:     imagecheck.Result{UpdateState: checkmodel.StateCurrent},
			wantClass: maintenance.ClassNotEligible,
		},
		{
			name: "digest-only pinned reported via failure class regardless of state",
			check: imagecheck.Result{
				UpdateState:  checkmodel.StatePinned,
				FailureClass: checkmodel.FailureClassDigestOnlyPinned,
			},
			wantClass: maintenance.ClassDigestOnlyPinned,
		},
		{
			// Its own class, not the not-eligible default: a run report must not read "up to
			// date" for a reference nobody compared.
			name:      "digest-pinned is pinned",
			check:     imagecheck.Result{UpdateState: checkmodel.StatePinned},
			wantClass: maintenance.ClassPinned,
		},
		{
			name:      "semver-pinned without override is pinned",
			check:     imagecheck.Result{UpdateState: checkmodel.StateSemverPinned},
			override:  false,
			wantClass: maintenance.ClassPinned,
		},
		{
			name: "semver-pinned with override is eligible",
			check: imagecheck.Result{
				UpdateState:  checkmodel.StateSemverPinned,
				RemoteDigest: "sha256:new",
			},
			override:  true,
			wantClass: maintenance.ClassEligible,
		},
		{
			name:      "monitor without override is policy blocked",
			check:     imagecheck.Result{UpdateState: checkmodel.StateMonitor},
			override:  false,
			wantClass: maintenance.ClassPolicyBlocked,
		},
		{
			// runhold.update=disabled outranks a semver-pinned tag: the check reads monitor, so a
			// scheduled refresh reports the label as the block, and the override can lift it.
			name: "disabled label on a semver-pinned tag is policy blocked",
			check: imagecheck.Result{
				UpdateState: checkmodel.StateMonitor,
				Reason:      checkmodel.ReasonUpdateDisabled,
			},
			wantClass: maintenance.ClassPolicyBlocked,
		},
		{
			name: "disabled label on a semver-pinned tag with override is eligible",
			check: imagecheck.Result{
				UpdateState:  checkmodel.StateMonitor,
				Reason:       checkmodel.ReasonUpdateDisabled,
				RemoteDigest: "sha256:new",
			},
			override:  true,
			wantClass: maintenance.ClassEligible,
		},
		{
			name: "monitor with override is eligible",
			check: imagecheck.Result{
				UpdateState:  checkmodel.StateMonitor,
				RemoteDigest: "sha256:new",
			},
			override:  true,
			wantClass: maintenance.ClassEligible,
		},
		{
			name:      "auth failed is a registry failure, never override-eligible",
			check:     imagecheck.Result{UpdateState: checkmodel.StateAuthFailed},
			override:  true,
			wantClass: maintenance.ClassRegistryFailure,
		},
		{
			name:      "forbidden is a registry failure",
			check:     imagecheck.Result{UpdateState: checkmodel.StateForbidden},
			wantClass: maintenance.ClassRegistryFailure,
		},
		{
			name:      "registry error is a registry failure",
			check:     imagecheck.Result{UpdateState: checkmodel.StateRegistryError},
			wantClass: maintenance.ClassRegistryFailure,
		},
		{
			name:      "manifest mismatch is a registry failure",
			check:     imagecheck.Result{UpdateState: checkmodel.StateManifestMismatch},
			wantClass: maintenance.ClassRegistryFailure,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			queries := newTestQueries(t)
			insertTestService(t, queries, "svc-1", "agent-1", nil)

			checker := &fakeChecker{byID: map[string]imagecheck.Result{"svc-1": tc.check}}
			refresher := maintenance.NewRefresher(queries, checker, &fakeDispatcher{}, nil)

			svc, err := queries.GetServiceByID(context.Background(), "svc-1")
			if err != nil {
				t.Fatalf("GetService: %v", err)
			}

			eval, err := refresher.Evaluate(context.Background(), svc, tc.override)
			if err != nil {
				t.Fatalf("Evaluate: %v", err)
			}

			if eval.Class != tc.wantClass {
				t.Errorf("Class = %q, want %q", eval.Class, tc.wantClass)
			}
		})
	}
}

// TestRefresher_Evaluate_OverrideUsesCheckForce verifies the override flag routes to CheckForce
// (the X-Runhold-Override manual-endpoint path) and non-override routes to Check (the path used
// by every scheduled/manual job run, which must always respect policy gates).
func TestRefresher_Evaluate_OverrideUsesCheckForce(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-1", "agent-1", nil)

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-1": {UpdateState: checkmodel.StateCurrent},
	}}
	refresher := maintenance.NewRefresher(queries, checker, &fakeDispatcher{}, nil)

	svc, err := queries.GetServiceByID(context.Background(), "svc-1")
	if err != nil {
		t.Fatalf("GetService: %v", err)
	}

	_, err = refresher.Evaluate(context.Background(), svc, false)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}

	if checker.calls.Load() != 1 || checker.fCalls.Load() != 0 {
		t.Errorf(
			"calls=%d fCalls=%d, want 1/0 for non-override",
			checker.calls.Load(),
			checker.fCalls.Load(),
		)
	}

	_, err = refresher.Evaluate(context.Background(), svc, true)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}

	// fakeChecker.CheckForce delegates to Check internally, so calls increments on both paths;
	// fCalls only increments for the override (CheckForce) path.
	if checker.calls.Load() != 2 || checker.fCalls.Load() != 1 {
		t.Errorf(
			"calls=%d fCalls=%d, want 2/1 after an override call",
			checker.calls.Load(),
			checker.fCalls.Load(),
		)
	}
}

func TestRefresher_Evaluate_CheckerError_Propagates(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-1", "agent-1", nil)

	wantErr := errTestRegistryUnreachable
	checker := &fakeChecker{err: wantErr}
	refresher := maintenance.NewRefresher(queries, checker, &fakeDispatcher{}, nil)

	svc, err := queries.GetServiceByID(context.Background(), "svc-1")
	if err != nil {
		t.Fatalf("GetService: %v", err)
	}

	_, err = refresher.Evaluate(context.Background(), svc, false)
	if !errors.Is(err, wantErr) {
		t.Fatalf("Evaluate error = %v, want wrapping %v", err, wantErr)
	}
}

// TestRefresher_Apply_Success is the Apply-parity half of the extraction: this is a verbatim move
// of the dispatch + history + eventbus logic that used to live inline in the HTTP handler
// (actions.go Handler.RefreshDigest), so both the manual endpoint and the scheduler must observe
// identical behavior for the same eligible evaluation.
func TestRefresher_Apply_Success(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-1", "agent-1", nil)

	svc, err := queries.GetServiceByID(context.Background(), "svc-1")
	if err != nil {
		t.Fatalf("GetService: %v", err)
	}

	disp := &fakeDispatcher{}
	bus := eventbus.New()
	sub := bus.Subscribe()

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, disp, bus)

	eval := &maintenance.Evaluation{
		Class: maintenance.ClassEligible,
		Check: imagecheck.Result{
			UpdateState:  checkmodel.StateUpdateAvailable,
			RemoteDigest: "sha256:new",
		},
	}

	result, err := refresher.Apply(context.Background(), svc, eval, "roberto")
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if result.Outcome != "applied" {
		t.Errorf("Outcome = %q, want applied", result.Outcome)
	}

	if result.NewDigest != "sha256:new" {
		t.Errorf("NewDigest = %q, want sha256:new", result.NewDigest)
	}

	if disp.calls != 1 {
		t.Errorf("dispatcher calls = %d, want 1", disp.calls)
	}

	select {
	case evt := <-sub.C():
		if evt.Type != eventbus.EventDigestRefreshApplied {
			t.Errorf("event type = %q, want %q", evt.Type, eventbus.EventDigestRefreshApplied)
		}
	default:
		t.Error("expected an EventDigestRefreshApplied event to be published")
	}
}

func TestRefresher_Apply_DispatcherError_RecordsFailedOutcome(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-1", "agent-1", nil)

	svc, err := queries.GetServiceByID(context.Background(), "svc-1")
	if err != nil {
		t.Fatalf("GetService: %v", err)
	}

	dispatchErr := errTestAgentUnreachable
	disp := &fakeDispatcher{err: dispatchErr}
	bus := eventbus.New()
	sub := bus.Subscribe()

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, disp, bus)

	eval := &maintenance.Evaluation{
		Class: maintenance.ClassEligible,
		Check: imagecheck.Result{
			UpdateState:  checkmodel.StateUpdateAvailable,
			RemoteDigest: "sha256:new",
		},
	}

	result, err := refresher.Apply(context.Background(), svc, eval, "roberto")
	if !errors.Is(err, dispatchErr) {
		t.Fatalf("Apply error = %v, want wrapping %v", err, dispatchErr)
	}

	if result.Outcome != "failed" {
		t.Errorf("Outcome = %q, want failed", result.Outcome)
	}

	if result.NewDigest != "" {
		t.Errorf("NewDigest = %q, want empty on failure", result.NewDigest)
	}

	select {
	case evt := <-sub.C():
		if evt.Type != eventbus.EventDigestRefreshFailed {
			t.Errorf("event type = %q, want %q", evt.Type, eventbus.EventDigestRefreshFailed)
		}
	default:
		t.Error("expected an EventDigestRefreshFailed event to be published")
	}
}

func TestRefresher_Apply_AgentReportedFailure_RecordsFailedOutcome(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-1", "agent-1", nil)

	svc, err := queries.GetServiceByID(context.Background(), "svc-1")
	if err != nil {
		t.Fatalf("GetService: %v", err)
	}

	disp := &fakeDispatcher{status: wire.ActionStatusFailure}
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, disp, nil)

	eval := &maintenance.Evaluation{
		Class: maintenance.ClassEligible,
		Check: imagecheck.Result{
			UpdateState:  checkmodel.StateUpdateAvailable,
			RemoteDigest: "sha256:new",
		},
	}

	result, err := refresher.Apply(context.Background(), svc, eval, "roberto")
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if result.Outcome != "failed" {
		t.Errorf("Outcome = %q, want failed", result.Outcome)
	}

	if result.NewDigest != "" {
		t.Errorf("NewDigest = %q, want empty when the agent reports failure", result.NewDigest)
	}
}

// TestRefresher_Apply_AgentTimeout_RecordsTimeoutOutcome covers the row the three-value vocabulary
// got wrong.
//
// An agent that stops answering says nothing about whether the daemon carried out the mutation.
// The audit event already recorded `indeterminate` for exactly that reason, while the history row
// beside it said `failed` — asserting the refresh did not happen, which nobody knows. `timeout` is
// the history value that agrees with the audit record instead of contradicting it.
func TestRefresher_Apply_AgentTimeout_RecordsTimeoutOutcome(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-1", "agent-1", nil)

	svc, err := queries.GetServiceByID(context.Background(), "svc-1")
	if err != nil {
		t.Fatalf("GetService: %v", err)
	}

	disp := &fakeDispatcher{err: fmt.Errorf("dispatch: %w", dispatcher.ErrAgentTimeout)}
	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, disp, nil)

	eval := &maintenance.Evaluation{
		Class: maintenance.ClassEligible,
		Check: imagecheck.Result{
			UpdateState:  checkmodel.StateUpdateAvailable,
			RemoteDigest: "sha256:new",
		},
	}

	result, _ := refresher.Apply(context.Background(), svc, eval, "roberto")

	if result.Outcome != maintenance.OutcomeTimeout {
		t.Errorf("Outcome = %q, want %q", result.Outcome, maintenance.OutcomeTimeout)
	}

	runs, err := queries.ListImageUpdateRunsByTarget(context.Background(), "service", "svc-1")
	if err != nil || len(runs) != 1 {
		t.Fatalf("history rows = %d (%v)", len(runs), err)
	}

	if runs[0].Outcome != maintenance.OutcomeTimeout {
		t.Errorf("history outcome = %q, want %q", runs[0].Outcome, maintenance.OutcomeTimeout)
	}

	// No digest is recorded: the mutation may or may not have taken effect, and writing the digest
	// anyway would turn "may have" into a record saying it did.
	if runs[0].NewDigest.Valid {
		t.Errorf("history new digest = %q, want none for an unknown outcome",
			runs[0].NewDigest.String)
	}
}

// TestRefresher_Apply_ComposeNothingToDo_RecordsSkipped: the agent looked and saw every instance
// already running what the tag resolves to. The wire says success, and recording that as `applied`
// would claim a digest moved that did not — so the outcome comes from the terminal state the agent
// reported, and the announcement follows it rather than the status.
func TestRefresher_Apply_ComposeNothingToDo_RecordsSkipped(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-1", "agent-1", nil)

	svc, err := queries.GetServiceByID(context.Background(), "svc-1")
	if err != nil {
		t.Fatalf("GetService: %v", err)
	}

	disp := &fakeDispatcher{
		status: wire.ActionStatusSuccess,
		compose: &wire.ComposeRefreshResult{
			Version:       wire.ComposeRefreshResultVersion,
			Determination: "unchanged",
		},
	}
	bus := eventbus.New()
	sub := bus.Subscribe()

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, disp, bus)

	eval := &maintenance.Evaluation{
		Class: maintenance.ClassEligible,
		Check: imagecheck.Result{
			UpdateState:  checkmodel.StateUpdateAvailable,
			RemoteDigest: "sha256:new",
		},
	}

	result, err := refresher.Apply(context.Background(), svc, eval, "roberto")
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if result.Outcome != maintenance.OutcomeSkipped {
		t.Errorf("Outcome = %q, want %q", result.Outcome, maintenance.OutcomeSkipped)
	}

	if result.NewDigest != "" {
		t.Errorf("NewDigest = %q, want empty when nothing changed", result.NewDigest)
	}

	select {
	case evt := <-sub.C():
		if evt.Type != eventbus.EventDigestRefreshSkipped {
			t.Errorf("event type = %q, want %q", evt.Type, eventbus.EventDigestRefreshSkipped)
		}
	default:
		t.Error("expected an EventDigestRefreshSkipped event to be published")
	}
}

// TestRefresher_Apply_ComposeUnchangedAfterAFailedCommand_RecordsFailed: the same determination,
// the opposite verdict. Every instance healthy on the digest it already had is "already current"
// after a clean `up`, and after a failed one it is the proof the command changed nothing — which
// is why the exit code travels with the determination and is re-applied here rather than the
// controller reading the determination on its own.
func TestRefresher_Apply_ComposeUnchangedAfterAFailedCommand_RecordsFailed(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-1", "agent-1", nil)

	svc, err := queries.GetServiceByID(context.Background(), "svc-1")
	if err != nil {
		t.Fatalf("GetService: %v", err)
	}

	disp := &fakeDispatcher{
		status: wire.ActionStatusFailure,
		compose: &wire.ComposeRefreshResult{
			Version:       wire.ComposeRefreshResultVersion,
			Determination: "unchanged",
			ExitCode:      1,
		},
	}

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, disp, nil)

	eval := &maintenance.Evaluation{
		Class: maintenance.ClassEligible,
		Check: imagecheck.Result{
			UpdateState:  checkmodel.StateUpdateAvailable,
			RemoteDigest: "sha256:new",
		},
	}

	result, err := refresher.Apply(context.Background(), svc, eval, "roberto")
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if result.Outcome != maintenance.OutcomeFailed {
		t.Errorf("Outcome = %q, want %q", result.Outcome, maintenance.OutcomeFailed)
	}
}

func TestRefresher_RecordSkip_InsertsSkippedHistoryRow(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(t, queries, "svc-1", "agent-1", nil)

	svc, err := queries.GetServiceByID(context.Background(), "svc-1")
	if err != nil {
		t.Fatalf("GetService: %v", err)
	}

	refresher := maintenance.NewRefresher(queries, &fakeChecker{}, &fakeDispatcher{}, nil)

	eval := &maintenance.Evaluation{Class: maintenance.ClassNoRemoteDigest}

	err = refresher.RecordSkip(context.Background(), svc, eval, "scheduler")
	if err != nil {
		t.Fatalf("RecordSkip: %v", err)
	}

	runs, err := queries.ListImageUpdateRunsByTarget(context.Background(), "service", "svc-1")
	if err != nil {
		t.Fatalf("ListImageUpdateRunsByService: %v", err)
	}

	if len(runs) != 1 || runs[0].Outcome != "skipped" {
		t.Errorf("runs = %+v, want a single skipped run", runs)
	}
}

// TestRefresher_EvaluateImages_ClassifiesLikeAService: workloads that are not Swarm services are
// checked as one batch and classified by the same rules, without override, one answer per target in
// order — a target whose check failed outright carrying its error rather than a class.
func TestRefresher_EvaluateImages_ClassifiesLikeAService(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	checker := &fakeChecker{
		byID: map[string]imagecheck.Result{
			"ctr-pinned": {UpdateState: checkmodel.StateSemverPinned},
			"ctr-stale": {
				UpdateState:  checkmodel.StateUpdateAvailable,
				RemoteDigest: "sha256:new",
			},
		},
		targetErrs: map[string]error{"ctr-broken": errCheckFailed},
	}
	refresher := maintenance.NewRefresher(queries, checker, &fakeDispatcher{}, nil)

	ids := []string{"ctr-pinned", "ctr-stale", "ctr-other", "ctr-broken"}

	targets := make([]checkmodel.CheckTarget, 0, len(ids))
	for _, id := range ids {
		targets = append(targets, checkmodel.CheckTarget{ID: id, ImageRef: "redis:7"})
	}

	evaluations, err := refresher.EvaluateImages(context.Background(), targets)
	if err != nil {
		t.Fatalf("EvaluateImages: %v", err)
	}

	want := []maintenance.EligibilityClass{
		maintenance.ClassPinned, maintenance.ClassEligible, maintenance.ClassNotEligible, "",
	}

	for idx, id := range ids {
		if evaluations[idx].Class != want[idx] {
			t.Errorf("%s: class = %q, want %q", id, evaluations[idx].Class, want[idx])
		}
	}

	if !errors.Is(evaluations[3].Err, errCheckFailed) {
		t.Errorf("ctr-broken: err = %v, want the check's own failure", evaluations[3].Err)
	}

	if checker.calls.Load() != 0 || len(checker.imageChecks) != len(ids) {
		t.Errorf("service checks = %d, image checks = %d; want 0 and %d",
			checker.calls.Load(), len(checker.imageChecks), len(ids))
	}
}

var errCheckFailed = errors.New("parse image ref")
