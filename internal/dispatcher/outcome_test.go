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
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// errMalformedPayload drives the OutcomeFn failure path.
var errMalformedPayload = errors.New("decode action result")

// replyStatus answers one request with the given status verbatim, so a test can hand the
// controller an answer it does not know how to read.
func replyStatus(conn *websocket.Conn, status wire.ActionStatus) {
	go func() {
		ctx := context.Background()

		var reqEnv wire.Envelope

		if wsjson.Read(ctx, conn, &reqEnv) != nil {
			return
		}

		payload, err := encodePayload(wire.ActionResultPayload{Status: status})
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

// settledEvent runs one dispatch and returns the single audit row it produced.
func settledEvent(
	t *testing.T,
	opts *dispatcher.Options,
	reply func(*websocket.Conn),
) db.AuditEvent {
	t.Helper()

	srv, agentHub, agentID, queries := setupHub(t)
	conn := dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	reply(conn)

	opts.AgentID = agentID
	if opts.Timeout == 0 {
		opts.Timeout = 3 * time.Second
	}

	_, _ = disp.Run(context.Background(), opts)

	events, err := queries.ListAuditEvents(
		context.Background(),
		db.ListAuditEventsParams{Limit: 10},
	)
	if err != nil || len(events) != 1 {
		t.Fatalf("audit events: %d (%v)", len(events), err)
	}

	return events[0]
}

// storedOutcome reads the row's outcome back through the same validator every reader uses.
func storedOutcome(t *testing.T, evt *db.AuditEvent) *audit.Outcome {
	t.Helper()

	if !evt.Outcome.Valid {
		t.Fatal("no outcome was recorded")
	}

	outcome, ok := audit.ParseOutcome([]byte(evt.Outcome.String))
	if !ok {
		t.Fatalf("recorded outcome does not validate: %s", evt.Outcome.String)
	}

	return outcome
}

// TestDispatcher_UnrecognizedStatusIsIndeterminate covers a deliberate behavior change. An answer
// whose status this build cannot read used to fall through to `success`, which contradicted the
// principle stated seven lines below it — a result Runhold cannot read is a result it does not
// have. Recording success beside an error outcome would be self-contradictory data.
func TestDispatcher_UnrecognizedStatusIsIndeterminate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		status wire.ActionStatus
	}{
		{name: "an empty status", status: ""},
		{name: "a status this build does not know", status: "half-done"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			evt := settledEvent(t, &dispatcher.Options{
				Action:     wire.ActionContainerRestart,
				TargetID:   "ctr-" + string(testCase.status) + "x",
				TargetType: audit.TargetContainer,
				// The caller knew something before dispatch; it describes an intention, and the
				// answer that arrived is not evidence for it.
				Outcome: &audit.Outcome{
					Kind: audit.KindLifecycle,
					Lifecycle: &audit.LifecycleOutcome{
						Op:         audit.LifecycleRestart,
						ObjectKind: audit.TargetContainer,
					},
				},
			}, func(conn *websocket.Conn) { replyStatus(conn, testCase.status) })

			if evt.Result != string(audit.ResultIndeterminate) {
				t.Errorf("audit result = %q, want indeterminate", evt.Result)
			}

			outcome := storedOutcome(t, &evt)
			if outcome.Kind != audit.KindError ||
				outcome.Error.Code != audit.ErrUnrecognizedStatus {
				t.Errorf("outcome = %+v, want error/unrecognized_status", outcome)
			}
		})
	}
}

// TestDispatcher_UndecidedReadIsFailureNotIndeterminate: `indeterminate` means a mutation may have
// taken effect, which is never true of a read — a prune dry run only previewed. Both ways an answer can arrive unreadable are covered, because both are reachable on
// a read-only dispatch.
func TestDispatcher_UndecidedReadIsFailureNotIndeterminate(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		targetID  string
		outcomeFn func(*wire.ActionResultPayload) (*audit.Outcome, error)
		reply     func(*websocket.Conn)
		wantCode  audit.ErrorCode
	}{
		{
			name:     "a status this build does not know",
			targetID: "node-read-unrecognized",
			reply:    func(conn *websocket.Conn) { replyStatus(conn, "half-done") },
			wantCode: audit.ErrUnrecognizedStatus,
		},
		{
			name:     "a payload the builder cannot read",
			targetID: "node-read-malformed",
			outcomeFn: func(*wire.ActionResultPayload) (*audit.Outcome, error) {
				return nil, errMalformedPayload
			},
			reply:    replyOnce,
			wantCode: audit.ErrMalformedPayload,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			evt := settledEvent(t, &dispatcher.Options{
				Action:     wire.ActionNodePrune,
				TargetID:   testCase.targetID,
				TargetType: audit.TargetNode,
				Params:     map[string]string{"dry_run": "true"},
				ReadOnly:   true,
				OutcomeFn:  testCase.outcomeFn,
			}, testCase.reply)

			if evt.Result != string(audit.ResultFailure) {
				t.Errorf("read audited as %q, want failure — nothing was mutated", evt.Result)
			}

			outcome := storedOutcome(t, &evt)
			if outcome.Kind != audit.KindError || outcome.Error.Code != testCase.wantCode {
				t.Errorf("outcome = %+v, want error/%s", outcome, testCase.wantCode)
			}
		})
	}
}

// TestDispatcher_OutcomeFnPanicSettles: the builder is caller-supplied code running between the
// exchange and the settle. A panic there must not unwind past settle, or the intent keeps the
// lease and the target stays blocked until the sweep.
func TestDispatcher_OutcomeFnPanicSettles(t *testing.T) {
	t.Parallel()

	evt := settledEvent(t, &dispatcher.Options{
		Action:     wire.ActionContainerRestart,
		TargetID:   "ctr-panic",
		TargetType: audit.TargetContainer,
		OutcomeFn: func(*wire.ActionResultPayload) (*audit.Outcome, error) {
			panic("builder bug")
		},
	}, replyOnce)

	if evt.Result != string(audit.ResultIndeterminate) {
		t.Errorf("audit result = %q, want indeterminate", evt.Result)
	}

	outcome := storedOutcome(t, &evt)
	if outcome.Kind != audit.KindError || outcome.Error.Code != audit.ErrMalformedPayload {
		t.Errorf("outcome = %+v, want error/malformed_payload", outcome)
	}
}

// TestDispatcher_CallerOutcomeRecordedOnSuccess: a bare success carries no facts of its own, so the
// phrase is the one the caller already had from the inventory row in hand.
func TestDispatcher_CallerOutcomeRecordedOnSuccess(t *testing.T) {
	t.Parallel()

	evt := settledEvent(t, &dispatcher.Options{
		Action:     wire.ActionContainerRestart,
		TargetID:   "ctr-success",
		TargetType: audit.TargetContainer,
		Outcome: &audit.Outcome{
			Kind: audit.KindLifecycle,
			Lifecycle: &audit.LifecycleOutcome{
				Op:         audit.LifecycleRestart,
				ObjectKind: audit.TargetContainer,
				PriorState: audit.PriorRunning,
			},
		},
	}, replyOnce)

	if evt.Result != string(audit.ResultSuccess) {
		t.Fatalf("audit result = %q, want success", evt.Result)
	}

	outcome := storedOutcome(t, &evt)
	if outcome.Kind != audit.KindLifecycle || outcome.Lifecycle.PriorState != audit.PriorRunning {
		t.Errorf("outcome = %+v, want the caller's lifecycle facts", outcome)
	}
}

// TestDispatcher_OutcomeFnErrorSettlesIndeterminate: a payload that cannot be read is an outcome
// Runhold does not have. It is not the success the status claimed, and it is not a failure either.
func TestDispatcher_OutcomeFnErrorSettlesIndeterminate(t *testing.T) {
	t.Parallel()

	evt := settledEvent(t, &dispatcher.Options{
		Action:     wire.ActionContainerRestart,
		TargetID:   "ctr-malformed",
		TargetType: audit.TargetContainer,
		OutcomeFn: func(*wire.ActionResultPayload) (*audit.Outcome, error) {
			return nil, errMalformedPayload
		},
	}, replyOnce)

	if evt.Result != string(audit.ResultIndeterminate) {
		t.Errorf("audit result = %q, want indeterminate", evt.Result)
	}

	outcome := storedOutcome(t, &evt)
	if outcome.Kind != audit.KindError || outcome.Error.Code != audit.ErrMalformedPayload {
		t.Errorf("outcome = %+v, want error/malformed_payload", outcome)
	}
}

// TestDispatcher_TimeoutDiscardsTheCallerOutcome: on a timeout the caller's pre-dispatch facts
// describe an intention, not an event — the agent never said whether any of it happened. The
// OutcomeFn never runs either, because there is no answer to derive one from.
func TestDispatcher_TimeoutDiscardsTheCallerOutcome(t *testing.T) {
	t.Parallel()

	evt := settledEvent(t, &dispatcher.Options{
		Action:     wire.ActionContainerRestart,
		TargetID:   "ctr-timeout",
		TargetType: audit.TargetContainer,
		Timeout:    50 * time.Millisecond,
		Outcome: &audit.Outcome{
			Kind: audit.KindLifecycle,
			Lifecycle: &audit.LifecycleOutcome{
				Op:         audit.LifecycleRestart,
				ObjectKind: audit.TargetContainer,
			},
		},
		OutcomeFn: func(*wire.ActionResultPayload) (*audit.Outcome, error) {
			t.Error("OutcomeFn ran for an exchange that produced no answer")

			return nil, nil //nolint:nilnil // unreachable; the assertion above is the point
		},
	}, func(*websocket.Conn) {})

	if evt.Result != string(audit.ResultIndeterminate) {
		t.Errorf("audit result = %q, want indeterminate", evt.Result)
	}

	outcome := storedOutcome(t, &evt)
	if outcome.Kind != audit.KindError || outcome.Error.Code != audit.ErrTimeoutReported {
		t.Errorf("outcome = %+v, want error/timeout", outcome)
	}
}

// TestDispatcher_ReportedErrorCodeBecomesTheOutcome: a failure is described by the code the agent
// reported — both where no OutcomeFn is set, and where one is set but produced nothing, which is
// what a builder does with a bare failure that carries no payload to read.
func TestDispatcher_ReportedErrorCodeBecomesTheOutcome(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		targetID  string
		outcomeFn func(*wire.ActionResultPayload) (*audit.Outcome, error)
	}{
		{name: "no builder", targetID: "ctr-failure"},
		{
			name:     "a builder that describes nothing",
			targetID: "ctr-failure-builder",
			outcomeFn: func(*wire.ActionResultPayload) (*audit.Outcome, error) {
				return nil, nil //nolint:nilnil // exactly what a bare failure gives a builder
			},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			assertReportedErrorCode(t, testCase.targetID, testCase.outcomeFn)
		})
	}
}

func assertReportedErrorCode(
	t *testing.T,
	targetID string,
	outcomeFn func(*wire.ActionResultPayload) (*audit.Outcome, error),
) {
	t.Helper()

	evt := settledEvent(t, &dispatcher.Options{
		Action:     wire.ActionContainerRestart,
		TargetID:   targetID,
		TargetType: audit.TargetContainer,
		OutcomeFn:  outcomeFn,
	}, func(conn *websocket.Conn) {
		go func() {
			ctx := context.Background()

			var reqEnv wire.Envelope

			if wsjson.Read(ctx, conn, &reqEnv) != nil {
				return
			}

			payload, err := encodePayload(wire.ActionResultPayload{
				Status: wire.ActionStatusFailure,
				Error: &wire.ErrorPayload{
					Code:    wire.ErrorCodeConflict,
					Message: "container is not running",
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
	})

	if evt.Result != string(audit.ResultFailure) {
		t.Fatalf("audit result = %q, want failure", evt.Result)
	}

	outcome := storedOutcome(t, &evt)
	if outcome.Kind != audit.KindError || outcome.Error.Code != audit.ErrConflict {
		t.Errorf("outcome = %+v, want error/conflict", outcome)
	}
}
