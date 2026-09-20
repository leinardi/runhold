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

package dispatcher_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// replyOnce answers a single action.request with success, so a test can drive one dispatch to a
// decided outcome. Failure outcomes are covered in dispatcher_test.go, which builds its own
// responder.
func replyOnce(conn *websocket.Conn) {
	go func() {
		ctx := context.Background()

		var reqEnv wire.Envelope

		if wsjson.Read(ctx, conn, &reqEnv) != nil {
			return
		}

		payload, err := encodePayload(wire.ActionResultPayload{
			Status: wire.ActionStatusSuccess,
		})
		if err != nil {
			return
		}

		_ = wsjson.Write(ctx, conn, wire.Envelope{
			Type:    wire.TypeActionResult,
			ID:      reqEnv.ID,
			Payload: payload,
		})
	}()
}

// replyCompose answers one request with a Compose refresh result carrying the given
// determination, which is how an agent reports what its postcondition check actually established.
func replyCompose(conn *websocket.Conn, status wire.ActionStatus, determination string) {
	go func() {
		ctx := context.Background()

		var reqEnv wire.Envelope

		if wsjson.Read(ctx, conn, &reqEnv) != nil {
			return
		}

		payload, err := encodePayload(wire.ActionResultPayload{
			Status: status,
			ComposeRefresh: &wire.ComposeRefreshResult{
				Version:       wire.ComposeRefreshResultVersion,
				Determination: determination,
				Cause:         "node-unobservable",
			},
		})
		if err != nil {
			return
		}

		_ = wsjson.Write(ctx, conn, wire.Envelope{
			Type:    wire.TypeActionResult,
			ID:      reqEnv.ID,
			Payload: payload,
		})
	}()
}

// TestDispatcher_ComposeTerminalStateDecidesTheAuditResult: a `partial` wire status is two very
// different outcomes wearing one word. "Some instances refreshed and some did not" is an
// observation and audits as `partial`; "the agent could not tell what happened" audits as
// `indeterminate` and quarantines the target. Reading only the status would either retry straight
// into an in-flight `compose up` or block a workload whose state Runhold can see perfectly well.
func TestDispatcher_ComposeTerminalStateDecidesTheAuditResult(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name          string
		determination string
		status        wire.ActionStatus
		want          audit.Result
		quarantined   bool
		// keepsCallerOutcome says whether the caller's pre-dispatch facts survive. They do not once
		// the determination says nothing is known: that is an intention, not an event.
		keepsCallerOutcome bool
	}{
		{
			name:               "an observed mixed result",
			determination:      "mixed",
			status:             wire.ActionStatusPartial,
			want:               audit.ResultPartial,
			keepsCallerOutcome: true,
		},
		{
			// The determination decides, not the status: an answer carrying a Compose result is
			// read from its terminal state even when the status is one this build cannot read.
			name:               "a status this build does not know",
			determination:      "mixed",
			status:             "half-done",
			want:               audit.ResultPartial,
			keepsCallerOutcome: true,
		},
		{
			name:          "a postcondition that could not be evaluated",
			determination: "unevaluated",
			status:        wire.ActionStatusPartial,
			want:          audit.ResultIndeterminate,
			quarantined:   true,
		},
		{
			name:          "a determination this build does not understand",
			determination: "something-newer",
			status:        wire.ActionStatusPartial,
			want:          audit.ResultIndeterminate,
			quarantined:   true,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			srv, agentHub, agentID, queries := setupHub(t)
			conn := dialAgent(t, srv, agentHub, agentID)

			disp := dispatcher.New(agentHub, noopAuditor{}, queries)

			replyCompose(conn, testCase.status, testCase.determination)

			targetID := "cmp_" + testCase.determination + string(testCase.status)

			_, err := disp.Run(context.Background(), &dispatcher.Options{
				AgentID:                   agentID,
				Action:                    wire.ActionContainerRestart,
				TargetID:                  targetID,
				TargetType:                audit.TargetComposeService,
				Timeout:                   3 * time.Second,
				QuarantineOnIndeterminate: true,
				Outcome: &audit.Outcome{
					Kind: audit.KindDigest,
					Digest: &audit.DigestOutcome{
						Change: audit.DigestRefreshed,
					},
				},
			})
			if err != nil {
				t.Fatalf("run: %v", err)
			}

			events, err := queries.ListAuditEvents(context.Background(), db.ListAuditEventsParams{
				Limit: 10,
			})
			if err != nil || len(events) != 1 {
				t.Fatalf("audit events: %d (%v)", len(events), err)
			}

			if events[0].Result != string(testCase.want) {
				t.Errorf("audit result = %q, want %q", events[0].Result, testCase.want)
			}

			if events[0].Outcome.Valid != testCase.keepsCallerOutcome {
				t.Errorf("outcome recorded = %v (%q), want %v",
					events[0].Outcome.Valid, events[0].Outcome.String, testCase.keepsCallerOutcome)
			}

			_, err = queries.GetActionQuarantine(
				context.Background(), string(audit.TargetComposeService), targetID,
			)

			quarantined := err == nil
			if quarantined != testCase.quarantined {
				t.Errorf("quarantined = %v, want %v (%v)", quarantined, testCase.quarantined, err)
			}
		})
	}
}

// TestDispatcher_LeaseBlocksConcurrentDispatch covers the window quarantine alone cannot: a
// quarantine only exists once a result has settled, so between dispatch and settlement a second
// request would otherwise sail through and run a concurrent mutation against the same target. The
// intent row is written before anything is sent, and its UNIQUE index is the lease.
func TestDispatcher_LeaseBlocksConcurrentDispatch(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	_ = dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	// No agent reply, so the first Run holds the lease for its whole timeout.
	var (
		wg        sync.WaitGroup
		firstErr  error
		secondErr error
	)

	wg.Go(func() {
		_, firstErr = disp.Run(context.Background(), &dispatcher.Options{
			AgentID:    agentID,
			Action:     wire.ActionContainerRestart,
			TargetID:   "ctr-leased",
			TargetType: audit.TargetContainer,
			Timeout:    2 * time.Second,
		})
	})

	// Give the first dispatch time to take the lease before the second attempt.
	waitForIntent(t, queries, string(audit.TargetContainer), "ctr-leased")

	_, secondErr = disp.Run(context.Background(), &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionContainerRestart,
		TargetID:   "ctr-leased",
		TargetType: audit.TargetContainer,
		Timeout:    2 * time.Second,
	})

	if !errors.Is(secondErr, dispatcher.ErrTargetBusy) {
		t.Fatalf("second dispatch: got %v, want ErrTargetBusy", secondErr)
	}

	// The message must name the holder so a 409 tells the caller what to wait for.
	if !strings.Contains(secondErr.Error(), "operation ") {
		t.Errorf("busy error must name the holding operation, got %q", secondErr)
	}

	wg.Wait()

	if firstErr == nil {
		t.Fatal("precondition: the first dispatch was expected to time out")
	}

	// And the lease is released once the first settles, so the target is usable again.
	assertNoIntent(t, queries, string(audit.TargetContainer), "ctr-leased")
}

// TestDispatcher_TimeoutIsIndeterminateNotFailure: the agent stopping answering says nothing about
// whether the daemon carried out the mutation. Recording "failure" would tell an operator it did
// not happen, which Runhold does not know.
func TestDispatcher_TimeoutIsIndeterminateNotFailure(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	_ = dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	_, err := disp.Run(context.Background(), &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionContainerRestart,
		TargetID:   "ctr-timeout",
		TargetType: audit.TargetContainer,
		Timeout:    200 * time.Millisecond,
	})
	if !errors.Is(err, dispatcher.ErrAgentTimeout) {
		t.Fatalf("Run: got %v, want ErrAgentTimeout", err)
	}

	evt := requireAuditEvent(t, queries, string(audit.TargetContainer), "ctr-timeout")
	if evt.Result != string(audit.ResultIndeterminate) {
		t.Errorf("result: got %q, want %q", evt.Result, audit.ResultIndeterminate)
	}
}

// TestDispatcher_QuarantineOnIndeterminate: a target whose outcome was never resolved is blocked
// from further dispatch, because the mutation may still be in flight and repeating it could run a
// second one alongside the first.
func TestDispatcher_QuarantineOnIndeterminate(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	_ = dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	opts := &dispatcher.Options{
		AgentID:                   agentID,
		Action:                    wire.ActionContainerRestart,
		TargetID:                  "ctr-quarantined",
		TargetType:                audit.TargetContainer,
		Timeout:                   200 * time.Millisecond,
		QuarantineOnIndeterminate: true,
	}

	_, err := disp.Run(context.Background(), opts)
	if !errors.Is(err, dispatcher.ErrAgentTimeout) {
		t.Fatalf("first Run: got %v, want ErrAgentTimeout", err)
	}

	_, err = disp.Run(context.Background(), opts)
	if !errors.Is(err, dispatcher.ErrTargetQuarantined) {
		t.Fatalf("second Run: got %v, want ErrTargetQuarantined", err)
	}

	// Durable, not a runtime flag: a fresh Dispatcher over the same database — which is what a
	// controller restart amounts to — still refuses. An in-memory quarantine would evaporate
	// exactly when the controller restarts, which is one of the events that produces it.
	afterRestart := dispatcher.New(agentHub, noopAuditor{}, queries)

	_, err = afterRestart.Run(context.Background(), opts)
	if !errors.Is(err, dispatcher.ErrTargetQuarantined) {
		t.Fatalf("after restart: got %v, want ErrTargetQuarantined", err)
	}

	// Cleared only by an acknowledgement, after which dispatch is allowed again.
	cleared, err := queries.DeleteActionQuarantine(
		context.Background(), string(audit.TargetContainer), "ctr-quarantined",
	)
	if err != nil || !cleared {
		t.Fatalf("clear quarantine: cleared=%v err=%v", cleared, err)
	}

	conn := dialAgent(t, srv, agentHub, agentID)
	replyOnce(conn)

	_, err = disp.Run(context.Background(), &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionContainerRestart,
		TargetID:   "ctr-quarantined",
		TargetType: audit.TargetContainer,
		Timeout:    3 * time.Second,
	})
	if err != nil {
		t.Fatalf("after acknowledgement: %v", err)
	}
}

// TestDispatcher_QuarantineSurvivesAgentReconnect: the block lives in the controller's database,
// not in the agent session, so an agent that drops and comes back does not clear it. It must not:
// a reconnect says the transport recovered, never that the mutation nobody has an outcome for
// finished.
func TestDispatcher_QuarantineSurvivesAgentReconnect(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	conn := dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	opts := &dispatcher.Options{
		AgentID:                   agentID,
		Action:                    wire.ActionContainerRestart,
		TargetID:                  "ctr-reconnect",
		TargetType:                audit.TargetContainer,
		Timeout:                   200 * time.Millisecond,
		QuarantineOnIndeterminate: true,
	}

	_, err := disp.Run(context.Background(), opts)
	if !errors.Is(err, dispatcher.ErrAgentTimeout) {
		t.Fatalf("first Run: got %v, want ErrAgentTimeout", err)
	}

	// The agent drops and re-enrolls its session — a new hub session for the same agent.
	conn.CloseNow()

	reconnected := dialAgent(t, srv, agentHub, agentID)
	replyOnce(reconnected)

	_, err = disp.Run(context.Background(), opts)
	if !errors.Is(err, dispatcher.ErrTargetQuarantined) {
		t.Fatalf("after reconnect: got %v, want ErrTargetQuarantined", err)
	}
}

// TestDispatcher_LeaseBlocksScheduledAgainstManual: the lease is per target, not per trigger. A
// scheduled refresh landing on a target an operator is already acting on is the exact collision
// the lease exists for, so the second caller is refused whichever one it is.
func TestDispatcher_LeaseBlocksScheduledAgainstManual(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	_ = dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	manualCtx := identity.NewContext(context.Background(), identity.Identity{
		Actor:  "operator",
		Source: "local_admin",
	})
	scheduledCtx := identity.NewContext(context.Background(), identity.Identity{
		Actor:  "scheduler",
		Source: identity.SourceScheduler,
	})

	var (
		wg           sync.WaitGroup
		manualErr    error
		scheduledErr error
	)

	// The manual action gets there first and holds the lease for its whole timeout (no reply).
	wg.Go(func() {
		_, manualErr = disp.Run(manualCtx, &dispatcher.Options{
			AgentID:    agentID,
			Action:     wire.ActionServiceRestart,
			TargetID:   "svc-contended",
			TargetType: audit.TargetService,
			Timeout:    2 * time.Second,
		})
	})

	waitForIntent(t, queries, string(audit.TargetService), "svc-contended")

	_, scheduledErr = disp.Run(scheduledCtx, &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionServiceDigestRefresh,
		TargetID:   "svc-contended",
		TargetType: audit.TargetService,
		Timeout:    2 * time.Second,
	})

	if !errors.Is(scheduledErr, dispatcher.ErrTargetBusy) {
		t.Fatalf("scheduled dispatch: got %v, want ErrTargetBusy", scheduledErr)
	}

	wg.Wait()

	if manualErr == nil {
		t.Fatal("precondition: the manual dispatch was expected to time out")
	}
}

// TestDispatcher_RestartMidFlightKeepsTargetLeased: the lease is a row, so it outlives the process
// that took it. A controller restarted while an action was in flight must not hand the target to a
// new caller — the first mutation may still be running on the node, and only the sweep (or the
// original operation) is allowed to decide it is over.
func TestDispatcher_RestartMidFlightKeepsTargetLeased(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	_ = dialAgent(t, srv, agentHub, agentID)

	// An intent left behind by the controller that died mid-flight.
	err := queries.AcquireActionIntent(context.Background(), &db.ActionIntent{
		OperationID: "op-before-restart",
		Trigger:     string(audit.TriggerManual),
		Actor:       "operator",
		TargetType:  string(audit.TargetContainer),
		TargetID:    "ctr-midflight",
		Action:      string(wire.ActionContainerRestart),
		StartedAt:   time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("seed in-flight intent: %v", err)
	}

	// A fresh Dispatcher over the same database is what a restarted controller amounts to.
	afterRestart := dispatcher.New(agentHub, noopAuditor{}, queries)

	_, err = afterRestart.Run(context.Background(), &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionContainerRestart,
		TargetID:   "ctr-midflight",
		TargetType: audit.TargetContainer,
		Timeout:    2 * time.Second,
	})
	if !errors.Is(err, dispatcher.ErrTargetBusy) {
		t.Fatalf("after restart: got %v, want ErrTargetBusy", err)
	}

	if !strings.Contains(err.Error(), "op-before-restart") {
		t.Errorf("busy error must name the surviving operation, got %q", err)
	}
}

// TestDispatcher_ReadOnlyActionIgnoresLeaseAndQuarantine: a prune dry run is audited but changes
// nothing, so it must neither take the lease nor be refused while the target is blocked. Seeing
// what a prune would remove is precisely how an operator decides whether to acknowledge one.
func TestDispatcher_ReadOnlyActionIgnoresLeaseAndQuarantine(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	conn := dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)
	ctx := context.Background()
	now := time.Now().UTC()

	// The target is quarantined by an earlier unresolved outcome, and leased by a mutation that is
	// in flight right now — both of the things a read must ignore.
	err := queries.AcquireActionIntent(ctx, &db.ActionIntent{
		OperationID: "op-earlier",
		Trigger:     string(audit.TriggerManual),
		Actor:       "operator",
		TargetType:  string(audit.TargetNode),
		TargetID:    "node-previewed",
		Action:      string(wire.ActionNodePrune),
		StartedAt:   now,
	})
	if err != nil {
		t.Fatalf("seed earlier intent: %v", err)
	}

	claimed, err := queries.SettleAction(ctx, &db.SettleActionParams{
		Audit: db.InsertAuditEventParams{
			OperationID: "op-earlier",
			Trigger:     string(audit.TriggerManual),
			Actor:       "operator",
			TargetType:  string(audit.TargetNode),
			TargetID:    "node-previewed",
			Action:      string(wire.ActionNodePrune),
			Result:      string(audit.ResultIndeterminate),
			StartedAt:   now,
		},
		Quarantine: &db.ActionQuarantine{
			TargetType:  string(audit.TargetNode),
			TargetID:    "node-previewed",
			OperationID: "op-earlier",
			Reason:      "indeterminate_outcome",
			CreatedAt:   now,
		},
	})
	if err != nil || !claimed {
		t.Fatalf("seed quarantine: claimed=%v err=%v", claimed, err)
	}

	err = queries.AcquireActionIntent(ctx, &db.ActionIntent{
		OperationID: "op-holding-lease",
		Trigger:     string(audit.TriggerManual),
		Actor:       "operator",
		TargetType:  string(audit.TargetNode),
		TargetID:    "node-previewed",
		Action:      string(wire.ActionNodePrune),
		StartedAt:   now,
	})
	if err != nil {
		t.Fatalf("seed in-flight intent: %v", err)
	}

	replyOnce(conn)

	_, err = disp.Run(ctx, &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionNodePrune,
		TargetID:   "node-previewed",
		TargetType: audit.TargetNode,
		Timeout:    3 * time.Second,
		ReadOnly:   true,
		Params:     map[string]string{"dry_run": "true"},
		// A read records its outcome like anything else, so the outcome must be written on this
		// path too rather than only on the mutating one.
		Outcome: &audit.Outcome{
			Kind:  audit.KindPrune,
			Prune: &audit.PruneOutcome{DryRun: true, ReclaimedBytes: 1024, Removed: 2},
		},
	})
	if err != nil {
		t.Fatalf("read-only dispatch must not be blocked: %v", err)
	}

	// It is still audited — the seeded indeterminate event plus the read's own success — and the
	// mutation's lease is untouched.
	events := listAuditEvents(t, queries, string(audit.TargetNode), "node-previewed")
	if len(events) != 2 {
		t.Fatalf("audit events = %d, want 2 (the seeded outcome and the read)", len(events))
	}

	var sawRead bool

	for idx := range events {
		// The seed is a prune too, so the read is told apart by its operation, not its action.
		if events[idx].OperationID != "op-earlier" {
			sawRead = true

			if events[idx].Result != string(audit.ResultSuccess) {
				t.Errorf("read audited as %q, want success", events[idx].Result)
			}

			outcome := storedOutcome(t, &events[idx])
			if outcome.Kind != audit.KindPrune || !outcome.Prune.DryRun {
				t.Errorf("read outcome = %+v, want the dry-run prune facts", outcome)
			}
		}
	}

	if !sawRead {
		t.Error("the read must still produce its own audit event")
	}

	intent, err := queries.GetActionIntentByTarget(
		ctx, string(audit.TargetNode), "node-previewed",
	)
	if err != nil {
		t.Fatalf("the mutation's lease must survive the read: %v", err)
	}

	if intent.OperationID != "op-holding-lease" {
		t.Errorf("lease holder = %q, want op-holding-lease", intent.OperationID)
	}
}

// TestDispatcher_SuccessDoesNotQuarantine: only an unresolved outcome blocks a target. A decided
// failure is decided — the mutation did not happen — so there is nothing in flight to protect.
func TestDispatcher_SuccessDoesNotQuarantine(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	conn := dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	replyOnce(conn)

	_, err := disp.Run(context.Background(), &dispatcher.Options{
		AgentID:                   agentID,
		Action:                    wire.ActionContainerRestart,
		TargetID:                  "ctr-ok",
		TargetType:                audit.TargetContainer,
		Timeout:                   3 * time.Second,
		QuarantineOnIndeterminate: true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	_, err = queries.GetActionQuarantine(
		context.Background(), string(audit.TargetContainer), "ctr-ok",
	)
	if !errors.Is(err, db.ErrNoQuarantine) {
		t.Errorf("a successful action must not quarantine its target, got %v", err)
	}
}

// TestDispatcher_SweepSettlesOrphanedIntent covers the crash gap: a controller that dies between
// dispatching and settling leaves an intent holding the lease with nobody to release it. The sweep
// settles it as indeterminate AND quarantines the target in the same transaction, so the target is
// never momentarily free between the lease being cleaned up and the block replacing it.
func TestDispatcher_SweepSettlesOrphanedIntent(t *testing.T) {
	t.Parallel()

	_, agentHub, _, queries := setupHub(t)
	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	ctx := context.Background()
	orphanedAt := time.Now().UTC().Add(-2 * dispatcher.IntentExpiry)

	err := queries.AcquireActionIntent(ctx, &db.ActionIntent{
		OperationID: "op-orphan",
		Trigger:     string(audit.TriggerManual),
		Actor:       "someone",
		TargetType:  string(audit.TargetComposeService),
		TargetID:    "cmp_media_api",
		Action:      "compose.refresh_digest",
		StartedAt:   orphanedAt,
	})
	if err != nil {
		t.Fatalf("seed orphaned intent: %v", err)
	}

	disp.SweepExpiredIntents(ctx, time.Now().UTC())

	evt := requireAuditEvent(t, queries, string(audit.TargetComposeService), "cmp_media_api")
	if evt.Result != string(audit.ResultIndeterminate) {
		t.Errorf("swept result: got %q, want %q", evt.Result, audit.ResultIndeterminate)
	}

	if evt.OperationID != "op-orphan" {
		t.Errorf("swept event must carry the orphan's operation id, got %q", evt.OperationID)
	}

	// The phrase is static: the controller that dispatched this is gone, so nothing else is known
	// about what the action did.
	outcome := storedOutcome(t, &evt)
	if outcome.Kind != audit.KindError || outcome.Error.Code != audit.ErrOrphaned {
		t.Errorf("swept outcome = %+v, want error/orphaned", outcome)
	}

	quarantine, err := queries.GetActionQuarantine(
		ctx, string(audit.TargetComposeService), "cmp_media_api",
	)
	if err != nil {
		t.Fatalf("the sweep must quarantine what it could not resolve: %v", err)
	}

	if quarantine.OperationID != "op-orphan" {
		t.Errorf("quarantine operation id: got %q, want op-orphan", quarantine.OperationID)
	}

	assertNoIntent(t, queries, string(audit.TargetComposeService), "cmp_media_api")
}

// TestDispatcher_SweepIgnoresFreshIntents: an in-flight operation is not an abandoned one. Sweeping
// a live intent would settle an action whose real outcome is still coming and free its lease while
// the mutation runs.
func TestDispatcher_SweepIgnoresFreshIntents(t *testing.T) {
	t.Parallel()

	_, agentHub, _, queries := setupHub(t)
	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	ctx := context.Background()

	err := queries.AcquireActionIntent(ctx, &db.ActionIntent{
		OperationID: "op-fresh",
		Trigger:     string(audit.TriggerManual),
		Actor:       "someone",
		TargetType:  string(audit.TargetContainer),
		TargetID:    "ctr-fresh",
		Action:      "container.restart",
		StartedAt:   time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("seed intent: %v", err)
	}

	disp.SweepExpiredIntents(ctx, time.Now().UTC())

	_, err = queries.GetActionIntentByTarget(ctx, string(audit.TargetContainer), "ctr-fresh")
	if err != nil {
		t.Errorf("a fresh intent must survive the sweep, got %v", err)
	}
}

// TestDispatcher_SettleActionClaimsExactlyOnce is the guard the whole design rests on: a completing
// action and a concurrent sweep must not both append for one operation. operation_id is NOT NULL
// UNIQUE, so a second append would fail hard rather than duplicating — the claim is what makes the
// loser a no-op instead.
func TestDispatcher_SettleActionClaimsExactlyOnce(t *testing.T) {
	t.Parallel()

	queries := setupQueries(t)
	ctx := context.Background()

	started := time.Now().UTC()

	err := queries.AcquireActionIntent(ctx, &db.ActionIntent{
		OperationID: "op-race",
		Trigger:     string(audit.TriggerManual),
		Actor:       "someone",
		TargetType:  string(audit.TargetContainer),
		TargetID:    "ctr-race",
		Action:      "container.restart",
		StartedAt:   started,
	})
	if err != nil {
		t.Fatalf("seed intent: %v", err)
	}

	settle := func(result audit.Result) (bool, error) {
		return queries.SettleAction(ctx, &db.SettleActionParams{
			Audit: db.InsertAuditEventParams{
				OperationID: "op-race",
				Trigger:     string(audit.TriggerManual),
				Actor:       "someone",
				TargetType:  string(audit.TargetContainer),
				TargetID:    "ctr-race",
				Action:      "container.restart",
				Result:      string(result),
				StartedAt:   started,
			},
		})
	}

	first, err := settle(audit.ResultSuccess)
	if err != nil || !first {
		t.Fatalf("first settle: claimed=%v err=%v", first, err)
	}

	second, err := settle(audit.ResultIndeterminate)
	if err != nil {
		t.Fatalf("second settle must be a clean no-op, got %v", err)
	}

	if second {
		t.Error("a second settle must not claim an intent that is already gone")
	}

	events := listAuditEvents(t, queries, string(audit.TargetContainer), "ctr-race")
	if len(events) != 1 {
		t.Fatalf("exactly one audit event per operation, got %d", len(events))
	}

	if events[0].Result != string(audit.ResultSuccess) {
		t.Errorf("the winning outcome must stand, got %q", events[0].Result)
	}
}

// --- helpers ------------------------------------------------------------------------------

func waitForIntent(t *testing.T, queries *db.Queries, targetType, targetID string) {
	t.Helper()

	deadline := time.After(3 * time.Second)

	for {
		_, err := queries.GetActionIntentByTarget(context.Background(), targetType, targetID)
		if err == nil {
			return
		}

		select {
		case <-deadline:
			t.Fatalf("timed out waiting for the intent on %s/%s", targetType, targetID)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func assertNoIntent(t *testing.T, queries *db.Queries, targetType, targetID string) {
	t.Helper()

	_, err := queries.GetActionIntentByTarget(context.Background(), targetType, targetID)
	if !errors.Is(err, db.ErrNoIntent) {
		t.Errorf("the lease must be released once settled, got %v", err)
	}
}

func listAuditEvents(
	t *testing.T,
	queries *db.Queries,
	targetType, targetID string,
) []db.AuditEvent {
	t.Helper()

	events, err := queries.ListAuditEventsFiltered(context.Background(), &db.AuditFilterParams{
		TargetType: targetType,
		TargetID:   targetID,
		Limit:      50,
	})
	if err != nil {
		t.Fatalf("list audit events: %v", err)
	}

	return events
}

func requireAuditEvent(
	t *testing.T,
	queries *db.Queries,
	targetType, targetID string,
) db.AuditEvent {
	t.Helper()

	events := listAuditEvents(t, queries, targetType, targetID)
	if len(events) != 1 {
		t.Fatalf("expected exactly one audit event for %s/%s, got %d",
			targetType, targetID, len(events))
	}

	return events[0]
}
