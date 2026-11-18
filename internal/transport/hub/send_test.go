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
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

func TestSend_AgentNotConnected(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	h := fixture.hub

	err := h.Send("nonexistent-agent", &wire.Envelope{Type: wire.TypePing})
	if err == nil {
		t.Fatal("expected error sending to disconnected agent")
	}
}

func TestSend_QueuesMessageToConnectedAgent(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, h, agentID := fixture.srv, fixture.hub, fixture.agentID

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	fixture.waitForSession(t, agentID)

	env := &wire.Envelope{
		Type: wire.TypeActionRequest,
		ID:   "test-msg-001",
	}

	err = h.Send(agentID, env)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	var received wire.Envelope

	err = wsjson.Read(ctx, conn, &received)
	if err != nil {
		t.Fatalf("read from agent conn: %v", err)
	}

	if received.ID != "test-msg-001" {
		t.Errorf("envelope id: got %q, want %q", received.ID, "test-msg-001")
	}

	conn.Close(websocket.StatusNormalClosure, "test done")
}

func TestPending_RoundTrip(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, h, agentID := fixture.srv, fixture.hub, fixture.agentID

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	fixture.waitForSession(t, agentID)

	const envelopeID = "action-req-001"

	entry := h.RegisterPendingForTest(agentID, envelopeID)
	if entry == nil {
		t.Fatal("agent has no session to own the pending entry")
	}

	defer h.ReleasePending(entry)

	// Simulate agent sending an action.result back with the same envelope ID.
	resultPayload := wire.ActionResultPayload{
		OperationID: "op-001",
		Status:      wire.ActionStatusSuccess,
	}
	env := wire.Envelope{
		Type: wire.TypeActionResult,
		ID:   envelopeID,
	}

	rawPayload, marshalErr := json.Marshal(resultPayload)
	if marshalErr != nil {
		t.Fatalf("marshal result: %v", marshalErr)
	}

	env.Payload = rawPayload

	writeErr := wsjson.Write(ctx, conn, env)
	if writeErr != nil {
		t.Fatalf("write result: %v", writeErr)
	}

	select {
	case <-entry.Done():
		_, got := entry.Outcome()

		if got.Status != wire.ActionStatusSuccess {
			t.Errorf("status: got %q, want success", got.Status)
		}

		if got.OperationID != "op-001" {
			t.Errorf("operationID: got %q, want op-001", got.OperationID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for action result")
	}

	conn.Close(websocket.StatusNormalClosure, "test done")
}

func TestPending_ReleasedEntryDropsResult(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	h, agentID := fixture.hub, fixture.agentID

	conn := fixture.dialAgent(t, agentID)
	defer conn.CloseNow()

	entry := h.RegisterPendingForTest(agentID, "req-123")
	if entry == nil {
		t.Fatal("agent has no session to own the pending entry")
	}

	h.ReleasePending(entry)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeActionResult,
		ID:      "req-123",
		Payload: json.RawMessage(`{"status":"success"}`),
	})
	if writeErr != nil {
		t.Fatalf("write result: %v", writeErr)
	}

	syncSession(t, ctx, h, conn)

	select {
	case <-entry.Done():
		outcome, _ := entry.Outcome()
		t.Errorf("released entry finished with outcome %d; it must stay untouched", outcome)
	default:
	}
}

func TestSend_DropOnSessionClosed(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, h, agentID := fixture.srv, fixture.hub, fixture.agentID

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	// Close connection then immediately try to send.
	conn.Close(websocket.StatusNormalClosure, "closing")
	waitSessionGone(t, h, agentID)

	// After session ends, Send should fail gracefully (not panic).
	_ = h.Send(agentID, &wire.Envelope{Type: wire.TypePing})
}

// TestHandleMessage_IgnoresTerminalEnvelopes covers the WP3 no-op cases added ahead of WP4's
// real terminal session routing: the hub must not error, panic, or tear down the agent session
// when it receives terminal.* envelopes it does not yet route anywhere.
func TestHandleMessage_IgnoresTerminalEnvelopes(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, h, agentID := fixture.srv, fixture.hub, fixture.agentID

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	fixture.waitForSession(t, agentID)

	// wired-in-WP4 case: agent sends output/started/end before the hub has a sink to route to.
	outputPayload, err := json.Marshal(
		wire.TerminalOutputPayload{SessionID: "sess-1", Data: []byte("hi")},
	)
	if err != nil {
		t.Fatalf("marshal terminal output payload: %v", err)
	}

	err = wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeTerminalOutput,
		ID:      "term-output-001",
		Payload: outputPayload,
	})
	if err != nil {
		t.Fatalf("write terminal.output envelope: %v", err)
	}

	// wrong-direction case: an agent should never send terminal.input, but the hub must still
	// tolerate it (mirrors the existing action.request "controller→agent only" case).
	inputPayload, err := json.Marshal(
		wire.TerminalInputPayload{SessionID: "sess-1", Data: []byte("ls\n")},
	)
	if err != nil {
		t.Fatalf("marshal terminal input payload: %v", err)
	}

	err = wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeTerminalInput,
		ID:      "term-input-001",
		Payload: inputPayload,
	})
	if err != nil {
		t.Fatalf("write terminal.input envelope: %v", err)
	}

	// An ordering barrier, not an eventual wait: an ignored envelope leaves no trace to poll for,
	// which is exactly what is under test, so there is no condition testsync.WaitFor could take.
	// This only gives the hub a chance to mishandle them before liveness is asserted below.
	time.Sleep(50 * time.Millisecond)

	// The session must still be alive: a controller->agent Send should still reach it.
	err = h.Send(
		agentID,
		&wire.Envelope{Type: wire.TypeActionRequest, ID: "after-terminal-envelopes"},
	)
	if err != nil {
		t.Fatalf("Send after terminal envelopes: %v", err)
	}

	var received wire.Envelope

	err = wsjson.Read(ctx, conn, &received)
	if err != nil {
		t.Fatalf("read from agent conn: %v", err)
	}

	if received.ID != "after-terminal-envelopes" {
		t.Errorf("envelope id: got %q, want %q", received.ID, "after-terminal-envelopes")
	}
}

func TestSendWait_AgentNotConnected(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	h := fixture.hub

	err := h.SendWait(
		context.Background(),
		"nonexistent-agent",
		&wire.Envelope{Type: wire.TypePing},
	)
	if err == nil {
		t.Fatal("expected error sending to disconnected agent")
	}
}

func TestSendWait_ContextCanceled(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, h, agentID := fixture.srv, fixture.hub, fixture.agentID

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	fixture.waitForSession(t, agentID)

	// The write loop drains the send channel concurrently, so a fixed send count is not a
	// reliable way to reach a full buffer — it races the drain. Instead, send until the
	// buffer is actually reported full: the test client never reads, so once the OS socket
	// buffers fill, the write loop's blocking write stalls and stops draining, and Send's own
	// buffer-full error proves the channel cannot accept more without waiting.
	fillDeadline := time.Now().Add(15 * time.Second)

	var full bool

	for time.Now().Before(fillDeadline) {
		sendErr := h.Send(agentID, &wire.Envelope{Type: wire.TypePing})
		if errors.Is(sendErr, hub.ErrAgentSendBufferFull) {
			full = true

			break
		}

		if sendErr != nil {
			t.Fatalf("unexpected send error: %v", sendErr)
		}
	}

	if !full {
		t.Fatal("timed out waiting for the agent send buffer to fill")
	}

	sendCtx, sendCancel := context.WithCancel(context.Background())
	sendCancel()

	err = h.SendWait(sendCtx, agentID, &wire.Envelope{Type: wire.TypePing})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("SendWait error = %v, want context.Canceled", err)
	}
}

// A canceled caller must be refused even when the buffer has room — the case the full-buffer test
// above cannot pin, because the write loop frees a slot the moment it picks a frame up to write.
// With cancellation and a free slot both ready, a single combined select chooses between them at
// random, so an abandoned terminal session's keystroke reached the agent about half the time.
func TestSendWait_ContextCanceledWithRoomInBuffer(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, h, agentID := fixture.srv, fixture.hub, fixture.agentID

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	fixture.waitForSession(t, agentID)

	sendCtx, sendCancel := context.WithCancel(context.Background())
	sendCancel()

	err = h.SendWait(sendCtx, agentID, &wire.Envelope{Type: wire.TypePing})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("SendWait error = %v, want context.Canceled", err)
	}
}

func TestSendWait_DeliversWhenBufferHasRoom(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, h, agentID := fixture.srv, fixture.hub, fixture.agentID

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	fixture.waitForSession(t, agentID)

	sendErr := h.SendWait(ctx, agentID, &wire.Envelope{Type: wire.TypePing, ID: "send-wait-001"})
	if sendErr != nil {
		t.Fatalf("SendWait: %v", sendErr)
	}

	var received wire.Envelope

	err = wsjson.Read(ctx, conn, &received)
	if err != nil {
		t.Fatalf("read from agent conn: %v", err)
	}

	if received.ID != "send-wait-001" {
		t.Errorf("envelope id: got %q, want send-wait-001", received.ID)
	}
}
