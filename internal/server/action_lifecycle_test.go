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

package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// agentReplyDelay is how long the fake agent sits on an action before answering. It must be
// comfortably longer than clientPatience so the client is guaranteed to be gone by the time the
// result arrives — that gap is the whole subject of this test.
const (
	agentReplyDelay = 700 * time.Millisecond
	clientPatience  = 100 * time.Millisecond
)

// TestClientDisconnectStillAudits proves the action lifecycle is owned by the operation, not by
// the HTTP request that started it.
//
// The agent has already been handed the action when the browser goes away, so the mutation is
// happening whether anyone is listening or not. Before the operation context existed, the
// disconnect canceled the dispatcher's wait, unregistered the result waiter, and dropped the
// audit write on the floor — a mutation performed with no record of it, which is exactly what
// AGENTS.md forbids.
func TestClientDisconnectStillAudits(t *testing.T) {
	t.Parallel()

	testSrv, queries := newLiveServerWithQueries(t, auditBootstrapToken)
	agentID, rawToken := enrollTestAgent(t, testSrv.URL, auditBootstrapToken)

	// waitTimeout bounds one assertion; this context spans the whole test (see
	// TestMutatingRoutesProduceAuditEvents).
	ctx := t.Context()

	conn := dialTestAgent(t, ctx, testSrv.URL, agentID, rawToken)

	sendTestMessage(t, ctx, conn, wire.TypeHello, wire.HelloPayload{
		Hostname:        "disconnect-host",
		OS:              "linux",
		Arch:            "amd64",
		EngineVersion:   testEngineVersion,
		SwarmRole:       "manager",
		DockerAvailable: true,
		SelfNodeID:      auditTestNodeID,
	})

	seedAuditInventory(t, ctx, testSrv.URL, conn)
	startSlowAgentResponder(ctx, conn, agentReplyDelay)

	// The client gives up long before the agent answers, exactly as a closed tab would.
	reqCtx, reqCancel := context.WithTimeout(ctx, clientPatience)
	defer reqCancel()

	req, err := http.NewRequestWithContext(
		reqCtx,
		http.MethodPost,
		testSrv.URL+"/api/containers/"+auditTestContainerID+"/restart",
		http.NoBody,
	)
	require.NoError(t, err)

	resp, err := http.DefaultClient.Do(req)
	require.Error(t, err, "the client must have given up before the agent replied")

	if resp != nil {
		resp.Body.Close()
	}

	// The restart still happened on the node, so it must still be audited — and audited as the
	// success the agent actually reported, not as a failure inferred from the client leaving.
	require.Eventually(t, func() bool {
		return auditResultFor(ctx, testSrv.URL, auditTestContainerID, "container.restart") ==
			"success"
	}, waitTimeout, waitPoll, "a disconnected client must not lose the audit event")

	// And the intent that guarded it is gone: the operation settled itself rather than being left
	// for the sweep, so the target is free for the next action.
	requireNoIntentFor(t, ctx, queries, auditTestContainerID)
}

// requireNoIntentFor asserts the target holds no dispatch lease.
func requireNoIntentFor(
	t *testing.T,
	ctx context.Context,
	queries *db.Queries,
	containerID string,
) {
	t.Helper()

	_, err := queries.GetActionIntentByTarget(ctx, string(audit.TargetContainer), containerID)
	require.ErrorIs(t, err, db.ErrNoIntent, "the settled operation must have released its lease")
}

// startSlowAgentResponder answers action requests after a delay, so the controller is still
// waiting when the client disconnects.
func startSlowAgentResponder(ctx context.Context, conn *websocket.Conn, delay time.Duration) {
	go func() {
		for {
			var env wire.Envelope

			readErr := wsjson.Read(ctx, conn, &env)
			if readErr != nil {
				return
			}

			if env.Type != wire.TypeActionRequest {
				continue
			}

			var actionReq wire.ActionRequestPayload
			if json.Unmarshal(env.Payload, &actionReq) != nil {
				return
			}

			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return
			}

			payload, marshalErr := json.Marshal(wire.ActionResultPayload{
				OperationID: actionReq.OperationID,
				Status:      wire.ActionStatusSuccess,
			})
			if marshalErr != nil {
				return
			}

			writeErr := wsjson.Write(ctx, conn, wire.Envelope{
				Type:    wire.TypeActionResult,
				ID:      env.ID,
				TS:      time.Now().UTC(),
				Payload: payload,
			})
			if writeErr != nil {
				return
			}
		}
	}()
}

// auditResultFor returns the result of the newest audit event for a target and action, or "" when
// there is none yet.
func auditResultFor(ctx context.Context, testSrvURL, targetID, action string) string {
	resp, err := doGet(ctx, testSrvURL, "/api/audit?target_id="+targetID+"&action="+action)
	if err != nil {
		return ""
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return ""
	}

	var list struct {
		Events []struct {
			Result string `json:"result"`
		} `json:"events"`
	}

	if json.NewDecoder(resp.Body).Decode(&list) != nil || len(list.Events) == 0 {
		return ""
	}

	return list.Events[0].Result
}
