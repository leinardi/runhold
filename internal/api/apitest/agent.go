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

package apitest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// sessionSettle bounds how long AnswerOnce waits for the hub to register the session; a dispatch
// sent before then would find no agent.
const sessionSettle = time.Second

// AnswerOnce connects a fake agent to agentHub as agentID, answers the first action request with
// success carrying inline as its output, and reports the action it was asked for on the returned
// channel. The agent row must already exist.
//
// It is how a handler test that holds a concrete *dispatcher.Dispatcher drives a whole dispatch
// without a real node. The channel is also how such a test proves that *nothing* reached an
// agent: a non-blocking receive that finds it empty.
func AnswerOnce(
	tb testing.TB,
	agentHub *hub.Hub,
	agentID string,
	inline []byte,
) <-chan wire.ActionType {
	tb.Helper()

	return connectFakeAgent(tb, agentHub, agentID, wire.ActionResultPayload{
		Status:    wire.ActionStatusSuccess,
		OutputRef: &wire.OutputRef{Inline: inline},
	})
}

// FailOnce is AnswerOnce with the opposite answer: the first action request is refused with code
// and message, as an agent reports an action it could not perform.
func FailOnce(
	tb testing.TB,
	agentHub *hub.Hub,
	agentID string,
	code wire.ErrorCode,
	message string,
) <-chan wire.ActionType {
	tb.Helper()

	return connectFakeAgent(tb, agentHub, agentID, wire.ActionResultPayload{
		Status: wire.ActionStatusFailure,
		Error:  &wire.ErrorPayload{Code: code, Message: message},
	})
}

// FailOnceWithoutDetail is FailOnce for the answer an agent is not supposed to give: a failure
// carrying no error payload at all. It exists because that is the branch every handler's failure
// mapping falls back to, and a fallback nothing exercises is a fallback that can quietly become
// an empty code and an empty message.
func FailOnceWithoutDetail(
	tb testing.TB,
	agentHub *hub.Hub,
	agentID string,
) <-chan wire.ActionType {
	tb.Helper()

	return connectFakeAgent(tb, agentHub, agentID, wire.ActionResultPayload{
		Status: wire.ActionStatusFailure,
	})
}

// connectFakeAgent dials agentHub as agentID and answers its first action request with result.
func connectFakeAgent(
	tb testing.TB,
	agentHub *hub.Hub,
	agentID string,
	result wire.ActionResultPayload,
) <-chan wire.ActionType {
	tb.Helper()

	// Read before the dial: a redial of the same agent supersedes the session already registered,
	// so "some session exists" is true before the new one lands and would let a dispatch go to the
	// session this connection is about to replace.
	previous, _ := agentHub.CurrentSessionID(agentID)

	mux := http.NewServeMux()
	mux.HandleFunc("/connect", agentHub.ConnectHandler)

	srv := httptest.NewServer(mux)
	tb.Cleanup(srv.Close)

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/connect"

	conn, wsResp, err := websocket.Dial(context.Background(), wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + agentID + ":rawtoken"}},
	})
	if wsResp != nil && wsResp.Body != nil {
		_ = wsResp.Body.Close()
	}

	if err != nil {
		tb.Fatalf("dial fake agent: %v", err)
	}

	tb.Cleanup(func() { _ = conn.CloseNow() })

	testsync.WaitFor(
		tb,
		sessionSettle,
		"the hub to register the fake agent's new session",
		func() bool {
			current, ok := agentHub.CurrentSessionID(agentID)

			return ok && current != previous
		},
	)

	actions := make(chan wire.ActionType, 1)

	go answer(conn, result, actions)

	return actions
}

func answer(conn *websocket.Conn, result wire.ActionResultPayload, actions chan<- wire.ActionType) {
	ctx := context.Background()

	var reqEnv wire.Envelope

	err := wsjson.Read(ctx, conn, &reqEnv)
	if err != nil {
		return
	}

	var request wire.ActionRequestPayload

	_ = json.Unmarshal(reqEnv.Payload, &request)
	actions <- request.Action

	result.OperationID = reqEnv.ID

	payload, err := json.Marshal(result)
	if err != nil {
		return
	}

	_ = wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeActionResult,
		ID:      reqEnv.ID,
		Payload: payload,
	})
}
