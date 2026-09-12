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
	"encoding/json"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// These helpers let a test wait for the hub to have done something instead of sleeping for long
// enough that it probably has. Each one names the hub behavior it relies on: if that behavior
// changes, the helper times out and fails the test rather than letting it pass unexamined.

const (
	syncTimeout      = 5 * time.Second
	syncPollInterval = 5 * time.Millisecond
)

var syncProbeSeq atomic.Int64

func nextSyncProbeID(prefix string) string {
	return prefix + strconv.FormatInt(syncProbeSeq.Add(1), 10)
}

// syncSession returns once the hub has fully handled every envelope written on conn before the call.
//
// runSession reads a session's envelopes and handles them one at a time, in order, and an action
// result reaches its pending channel from inside that loop (handleMessage → completePending). So
// the barrier's result cannot arrive before everything written ahead of it has been applied. A
// session the hub has closed or superseded drops the barrier, and the wait fails.
func syncSession(t *testing.T, ctx context.Context, agentHub *hub.Hub, conn *websocket.Conn) {
	t.Helper()

	barrierID := nextSyncProbeID("sync-barrier-")
	resultCh := make(chan wire.ActionResultPayload, 1)

	agentHub.RegisterPending(barrierID, resultCh)
	defer agentHub.UnregisterPending(barrierID)

	err := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeActionResult,
		ID:      barrierID,
		Payload: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("write sync barrier: %v", err)
	}

	select {
	case <-resultCh:
	case <-time.After(syncTimeout):
		t.Fatal("the hub never handled the sync barrier; was the session closed or superseded?")
	}
}

// waitUntil polls done until it reports true, failing the test after syncTimeout.
func waitUntil(t *testing.T, what string, done func() bool) {
	t.Helper()

	deadline := time.Now().Add(syncTimeout)

	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}

		time.Sleep(syncPollInterval)
	}
}

// waitSessionGone returns once agentID has no current session. becomeOfflineIfCurrent revokes the
// session's cluster-wide authority and unregisters it under the same lock, so both are done when
// this returns; the rest of the teardown (offline write, stream and sink sweeps) may still be running.
func waitSessionGone(t *testing.T, agentHub *hub.Hub, agentID string) {
	t.Helper()

	waitUntil(t, "agent "+agentID+" to have no current session", func() bool {
		_, ok := agentHub.CurrentSessionID(agentID)

		return !ok
	})
}

// teardownDone returns a channel that closes once the teardown of agentID's current session has
// finished. It parks a terminal sink on that session, and runSession's teardown closes a sink's
// disconnect channel in cleanupAgentTerminalSessions, its last step: after the offline transition,
// its metrics, and the stream sweep. Call it while the session to watch is the agent's current one.
func teardownDone(t *testing.T, agentHub *hub.Hub, agentID string) <-chan struct{} {
	t.Helper()

	return agentHub.RegisterTerminalSink(
		nextSyncProbeID("teardown-probe-"),
		agentID,
		make(chan wire.Envelope, 1),
	)
}

// waitClosed waits for ch to close, failing the test after syncTimeout.
func waitClosed(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()

	select {
	case <-ch:
	case <-time.After(syncTimeout):
		t.Fatalf("timed out waiting for %s", what)
	}
}
