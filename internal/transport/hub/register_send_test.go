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
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// reconnectWindow is how long the hook holds RegisterAndSend while a reconnect is under way: a
// real elapsed window in which the reconnect must stay blocked.
const reconnectWindow = 200 * time.Millisecond

// An agent that reconnects while an action is being sent cannot interleave inside
// RegisterAndSend: the entry's owner is the session that got the frame, and only that session's
// teardown — here, the supersede the reconnect causes — finishes it.
func TestRegisterAndSend_ReconnectDuringSendCannotInterleave(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID := fixture.hub, fixture.agentID

	first := fixture.dialAgent(t, agentID)
	defer first.CloseNow()

	firstSessionID, _ := agentHub.CurrentSessionID(agentID)

	reconnected := make(chan *websocket.Conn, 1)

	agentHub.SetBeforeEnqueueForTest(func() {
		go func() {
			reconnected <- fixture.dialAgentUnregistered(t, agentID)
		}()

		// A real window in which the reconnect runs as far as it can. Its registration needs the
		// hub lock this send holds, so it cannot complete inside it. Nothing here may read the
		// hub: a reader queued behind the waiting registration would deadlock the hook.
		time.Sleep(reconnectWindow)
	})

	entry, err := agentHub.RegisterAndSend(agentID, &wire.Envelope{
		Type: wire.TypeActionRequest,
		ID:   "op-reconnect",
	})
	if err != nil {
		t.Fatalf("RegisterAndSend: %v", err)
	}

	defer agentHub.ReleasePending(entry)

	if owner := entry.OwnerSessionIDForTest(); owner != firstSessionID {
		t.Fatalf(
			"entry owner = %s, want the session that got the frame (%s)",
			owner,
			firstSessionID,
		)
	}

	second := <-reconnected
	defer second.CloseNow()

	// The reconnect supersedes the first session; its teardown is what ends the wait.
	select {
	case <-entry.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("the superseded owner's teardown never finished the entry")
	}

	if outcome, _ := entry.Outcome(); outcome != hub.OutcomeDisconnected {
		t.Fatalf("outcome = %d, want OutcomeDisconnected", outcome)
	}
}
