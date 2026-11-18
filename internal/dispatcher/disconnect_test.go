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
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// resultThenCloseIterations is how many times the result-then-close race is run. The old wait
// selected between two ready channels, so it lost the result about half the time; 200 rounds
// leave no realistic chance of a pass by luck.
const resultThenCloseIterations = 200

// freshHub serves a new hub for an agent already enrolled in queries, so a test can run many
// rounds against one database.
func freshHub(t *testing.T, queries *db.Queries) (*httptest.Server, *hub.Hub) {
	t.Helper()

	agentHub := hub.New(queries, nil)

	mux := http.NewServeMux()
	mux.HandleFunc("/connect", agentHub.ConnectHandler)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return srv, agentHub
}

// readActionRequest returns the next action.request the fake agent receives.
func readActionRequest(t *testing.T, ctx context.Context, conn *websocket.Conn) wire.Envelope {
	t.Helper()

	for {
		var env wire.Envelope

		err := wsjson.Read(ctx, conn, &env)
		if err != nil {
			t.Errorf("read action request: %v", err)

			return wire.Envelope{}
		}

		if env.Type == wire.TypeActionRequest {
			return env
		}
	}
}

func writeSuccess(ctx context.Context, conn *websocket.Conn, envelopeID string) error {
	payload, err := encodePayload(wire.ActionResultPayload{Status: wire.ActionStatusSuccess})
	if err != nil {
		return err
	}

	return wsjson.Write(ctx, conn, wire.Envelope{ //nolint:wrapcheck // test helper
		Type:    wire.TypeActionResult,
		ID:      envelopeID,
		Payload: payload,
	})
}

// waitTornDown returns once the agent's session is gone and its teardown — the one that finishes
// the session's pending entries — has run to the end. The read loop has exited once the session
// is no longer current; the drain then waits for the rest of its handler.
func waitTornDown(t *testing.T, agentHub *hub.Hub, agentID string) {
	t.Helper()

	testsync.WaitFor(t, sessionWait, "the agent session to end", func() bool {
		_, ok := agentHub.CurrentSessionID(agentID)

		return !ok
	})

	ctx, cancel := context.WithTimeout(context.Background(), sessionWait)
	defer cancel()

	err := agentHub.DrainSessions(ctx)
	if err != nil {
		t.Fatalf("drain: %v", err)
	}
}

// An agent that answers success and then drops its socket must be recorded as the success it
// reported. The hook holds the dispatcher until both the result and the teardown have happened,
// so both are ready when it wakes; the result, accepted first, must win every time.
func TestDispatcher_ResultThenCloseKeepsTheResult(t *testing.T) {
	t.Parallel()

	_, _, agentID, queries := setupHub(t)

	for iteration := range resultThenCloseIterations {
		srv, agentHub := freshHub(t, queries)
		conn := dialAgent(t, srv, agentHub, agentID)

		proceed := make(chan struct{})
		disp := dispatcher.New(agentHub, noopAuditor{}, queries)
		disp.SetWaitHookForTest(func(string) { <-proceed })

		go func() {
			ctx := context.Background()

			req := readActionRequest(t, ctx, conn)
			_ = writeSuccess(ctx, conn, req.ID)
			conn.CloseNow()
			waitTornDown(t, agentHub, agentID)
			close(proceed)
		}()

		targetID := fmt.Sprintf("c-result-then-close-%d", iteration)

		result, err := disp.Run(context.Background(), &dispatcher.Options{
			AgentID:                   agentID,
			Action:                    wire.ActionContainerRestart,
			TargetID:                  targetID,
			TargetType:                audit.TargetContainer,
			Timeout:                   5 * time.Second,
			QuarantineOnIndeterminate: true,
		})
		if err != nil {
			t.Fatalf("iteration %d: Run: %v", iteration, err)
		}

		if result.Status != wire.ActionStatusSuccess {
			t.Fatalf("iteration %d: status = %q, want success", iteration, result.Status)
		}

		_, quarantineErr := queries.GetActionQuarantine(
			context.Background(), string(audit.TargetContainer), targetID,
		)
		if !errors.Is(quarantineErr, db.ErrNoQuarantine) {
			t.Fatalf("iteration %d: quarantine = %v, want none", iteration, quarantineErr)
		}
	}
}

// An agent that drops its socket before answering ends the wait at once, well inside its
// budget, and a mutation already sent is recorded indeterminate under its own code. A result
// that arrives afterwards — here on the reconnected session — is dropped; the record stands.
func TestDispatcher_CloseThenLateResultStaysIndeterminate(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	conn := dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	operationIDs := make(chan string, 1)
	lateSent := make(chan struct{})

	go func() {
		defer close(lateSent)

		ctx := context.Background()

		req := readActionRequest(t, ctx, conn)
		operationIDs <- req.ID

		conn.CloseNow()

		second := dialAgent(t, srv, agentHub, agentID)
		_ = writeSuccess(ctx, second, req.ID)
	}()

	const budget = 30 * time.Second

	started := time.Now()

	_, err := disp.Run(context.Background(), &dispatcher.Options{
		AgentID:                   agentID,
		Action:                    wire.ActionContainerRestart,
		TargetID:                  "c-close-then-result",
		TargetType:                audit.TargetContainer,
		Timeout:                   budget,
		QuarantineOnIndeterminate: true,
	})

	elapsed := time.Since(started)

	disconnected, ok := errors.AsType[*dispatcher.DisconnectedError](err)
	if !ok || !errors.Is(err, dispatcher.ErrAgentDisconnected) {
		t.Fatalf("Run error = %v, want a DisconnectedError", err)
	}

	if elapsed > budget/2 {
		t.Fatalf("Run took %v: the disconnect did not end the wait", elapsed)
	}

	operationID := <-operationIDs
	if disconnected.OperationID != operationID {
		t.Fatalf("error names operation %q, want %q", disconnected.OperationID, operationID)
	}

	// The late result has been sent on the reconnected session; the record must not move.
	<-lateSent

	event, getErr := queries.GetAuditEventByOperationID(context.Background(), operationID)
	if getErr != nil {
		t.Fatalf("get audit event: %v", getErr)
	}

	if event.Result != string(audit.ResultIndeterminate) ||
		!strings.Contains(event.Outcome.String, string(audit.ErrAgentDisconnected)) {
		t.Fatalf("audit row = %s / %s, want indeterminate with agent_disconnected",
			event.Result, event.Outcome.String)
	}

	// The action's own policy quarantines on an indeterminate outcome.
	_, quarantineErr := queries.GetActionQuarantine(
		context.Background(), string(audit.TargetContainer), "c-close-then-result",
	)
	if quarantineErr != nil {
		t.Fatalf("quarantine: %v, want one", quarantineErr)
	}
}

// A read whose agent drops its socket returns ErrAgentDisconnected at once, and records nothing.
func TestDispatcher_CallDisconnectedReturnsPromptly(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHub(t)
	conn := dialAgent(t, srv, agentHub, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{}, queries)

	go func() {
		_ = readActionRequest(t, context.Background(), conn)
		conn.CloseNow()
	}()

	const budget = 30 * time.Second

	started := time.Now()

	_, err := disp.Call(context.Background(), &dispatcher.CallOptions{
		AgentID:  agentID,
		Action:   wire.ActionInspectContainer,
		TargetID: "c-inspect",
		Timeout:  budget,
	})
	if !errors.Is(err, dispatcher.ErrAgentDisconnected) {
		t.Fatalf("Call error = %v, want ErrAgentDisconnected", err)
	}

	if _, isMutation := errors.AsType[*dispatcher.DisconnectedError](err); isMutation {
		t.Fatal("a read was answered as a mutation that may have taken effect")
	}

	if time.Since(started) > budget/2 {
		t.Fatal("the disconnect did not end the read's wait")
	}
}
