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

package hub_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestDrainSessions_WaitsForSessionTeardown is the property the integration harness depends on:
// once DrainSessions returns, no session goroutine is still writing to the database. Both DB writes
// a teardown makes — the offline transition and the compose-capability clear — are asserted with no
// sleep and no polling in between, so a drain that returned while the handler was still running
// would fail here rather than intermittently somewhere else.
func TestDrainSessions_WaitsForSessionTeardown(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, agentID, queries := fixture.srv, fixture.hub, fixture.agentID, fixture.queries

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	ctx := context.Background()

	// Recorded after the session is up, because becomeOnline clears the capability itself: this
	// value can only be removed again by the teardown the drain is supposed to wait for.
	err := queries.UpdateAgentComposeCapability(ctx, &db.UpdateAgentComposeCapabilityParams{
		AgentID:        agentID,
		SessionID:      "drain-test-session",
		CapabilityJSON: `{"supported":true}`,
		CLIVersion:     "2.29.0",
		ReportedAt:     time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("seed compose capability: %v", err)
	}

	drainCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	err = agentHub.DrainSessions(drainCtx)
	if err != nil {
		t.Fatalf("DrainSessions: %v", err)
	}

	agentRec, err := queries.GetAgentByID(ctx, agentID)
	if err != nil {
		t.Fatalf("get agent: %v", err)
	}

	if agentRec.Status != "offline" {
		t.Errorf(
			"agent status = %q, want offline: the drain returned before the offline write",
			agentRec.Status,
		)
	}

	if agentRec.ComposeCapability.Valid {
		t.Error(
			"compose capability is still set: the drain returned before the teardown's clear, " +
				"which runs after the offline write",
		)
	}
}

// TestDrainSessions_RefusesConnectionAfterDrainStarted covers the other half of the contract: a
// connection accepted after the snapshot would never be waited for, so it must not be accepted at
// all. Production callers stop their listener first, but the hub cannot rely on that.
func TestDrainSessions_RefusesConnectionAfterDrainStarted(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, agentID := fixture.srv, fixture.hub, fixture.agentID

	drainCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	err := agentHub.DrainSessions(drainCtx)
	if err != nil {
		t.Fatalf("DrainSessions on an idle hub: %v", err)
	}

	conn, wsResp, err := websocket.Dial(
		drainCtx,
		"ws"+srv.URL[4:]+"/connect",
		&websocket.DialOptions{
			HTTPHeader: http.Header{
				"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
			},
		},
	)
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		// The handshake itself failing is an acceptable shape of refusal.
		return
	}

	defer conn.CloseNow()

	readCtx, readCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer readCancel()

	var env wire.Envelope

	err = wsjson.Read(readCtx, conn, &env)
	if err == nil {
		t.Fatal("read on a connection made after the drain started: got nil error, want it closed")
	}

	if readCtx.Err() != nil {
		t.Fatalf("connection made after the drain started stayed open: %v", err)
	}
}

// TestDrainSessions_ReturnsErrorWhenContextExpires pins the bound: a teardown that cannot finish
// must not hold the caller past its deadline. The wedge is real rather than simulated — the test
// holds the pool's single connection in a transaction, which is exactly what a session's offline
// write then waits on.
func TestDrainSessions_ReturnsErrorWhenContextExpires(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, agentID, sqlDB := fixture.srv, fixture.hub, fixture.agentID, fixture.sqlDB

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	tx, err := sqlDB.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("begin blocking transaction: %v", err)
	}

	// Released before the test returns so the wedged teardown can finish and the deferred DB close
	// is not racing a query that is still parked on the pool.
	defer func() {
		_ = tx.Rollback()

		settleCtx, settleCancel := context.WithTimeout(context.Background(), syncTimeout)
		defer settleCancel()

		_ = agentHub.DrainSessions(settleCtx)
	}()

	drainCtx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	err = agentHub.DrainSessions(drainCtx)
	if err == nil {
		t.Fatal("DrainSessions: got nil error, want the expired context reported")
	}

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("DrainSessions error = %v, want it to wrap context.DeadlineExceeded", err)
	}
}
