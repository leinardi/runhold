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
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestTerminalSink_RoutesFramesToRegisteredSession covers the WP4 terminal routing added in
// handleMessage: a terminal.output envelope for a registered session must reach the sink
// channel, and TerminalSessionAgentID must report the routing entry.
func TestTerminalSink_RoutesFramesToRegisteredSession(t *testing.T) {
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

	const sessionID = "term-sess-routed"

	sink := make(chan wire.Envelope, 1)
	h.RegisterTerminalSink(sessionID, agentID, sink)

	defer h.UnregisterTerminalSink(sessionID)

	gotAgentID, ok := h.TerminalSessionAgentID(sessionID)
	if !ok || gotAgentID != agentID {
		t.Fatalf("TerminalSessionAgentID = (%q, %v), want (%q, true)", gotAgentID, ok, agentID)
	}

	outputPayload, marshalErr := json.Marshal(
		wire.TerminalOutputPayload{SessionID: sessionID, Data: []byte("hello")},
	)
	if marshalErr != nil {
		t.Fatalf("marshal terminal output payload: %v", marshalErr)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeTerminalOutput,
		ID:      "term-output-routed",
		Payload: outputPayload,
	})
	if writeErr != nil {
		t.Fatalf("write terminal.output envelope: %v", writeErr)
	}

	select {
	case env := <-sink:
		var payload wire.TerminalOutputPayload

		unmarshalErr := json.Unmarshal(env.Payload, &payload)
		if unmarshalErr != nil {
			t.Fatalf("unmarshal routed payload: %v", unmarshalErr)
		}

		if string(payload.Data) != "hello" {
			t.Errorf("routed data = %q, want %q", payload.Data, "hello")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for routed terminal.output envelope")
	}
}

// TestTerminalSink_CleanupOnAgentDisconnect covers ending active terminal sessions when their
// owning agent disconnects: the session's disconnect channel must close, and the registry
// entry must be removed.
func TestTerminalSink_CleanupOnAgentDisconnect(t *testing.T) {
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

	fixture.waitForSession(t, agentID)

	const sessionID = "term-sess-disconnect"

	sink := make(chan wire.Envelope, 1)
	disconnect := h.RegisterTerminalSink(sessionID, agentID, sink)

	conn.Close(websocket.StatusNormalClosure, "closing")

	select {
	case <-disconnect:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for disconnect channel to close")
	}

	_, ok := h.TerminalSessionAgentID(sessionID)
	if ok {
		t.Error("terminal sink should be removed after agent disconnect")
	}
}

// TestTerminalSink_CleanupOnAgentDisconnect_FullDataChannel covers the bug fix: the disconnect
// notification must never be dropped for lack of room on the data channel. It reproduces the
// exact failure mode — a completely full sink.ch — and asserts the disconnect channel still
// closes immediately, since it is a dedicated channel that cleanupAgentTerminalSessions closes
// rather than sends on.
func TestTerminalSink_CleanupOnAgentDisconnect_FullDataChannel(t *testing.T) {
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

	fixture.waitForSession(t, agentID)

	const sessionID = "term-sess-disconnect-full"

	// Unbuffered and never drained: any attempt to send on it would block forever.
	sink := make(chan wire.Envelope)
	disconnect := h.RegisterTerminalSink(sessionID, agentID, sink)

	conn.Close(websocket.StatusNormalClosure, "closing")

	select {
	case <-disconnect:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for disconnect channel to close with a full/undrained sink")
	}

	_, ok := h.TerminalSessionAgentID(sessionID)
	if ok {
		t.Error("terminal sink should be removed after agent disconnect")
	}
}

// TestSendAndRegisterTerminalSink_BindsOwnerToDeliverySession is the terminal counterpart of
// TestSendAndRegisterStream_BindsOwnerToDeliverySession.
func TestSendAndRegisterTerminalSink_BindsOwnerToDeliverySession(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID := fixture.hub, fixture.agentID

	conn := fixture.dialAgent(t, agentID)

	const sessionID = "term-atomic"

	disconnect, _, err := agentHub.SendAndRegisterTerminalSink(
		sessionID,
		agentID,
		make(chan wire.Envelope, 1),
		&wire.Envelope{Type: wire.TypeActionRequest, ID: "term-start"},
	)
	if err != nil {
		t.Fatalf("SendAndRegisterTerminalSink: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var got wire.Envelope

	readErr := wsjson.Read(ctx, conn, &got)
	if readErr != nil {
		t.Fatalf("read terminal.start off owning session: %v", readErr)
	}

	if got.ID != "term-start" {
		t.Errorf("delivered envelope id = %q, want term-start", got.ID)
	}

	// Closing the delivery session must end the terminal (disconnect closed by its teardown).
	conn.CloseNow()

	select {
	case <-disconnect:
	case <-time.After(3 * time.Second):
		t.Fatal("terminal disconnect not signaled by owning session teardown")
	}

	if _, ok := agentHub.TerminalSessionAgentID(sessionID); ok {
		t.Error("terminal entry survived its owning session's teardown")
	}
}

// TestSendAndRegisterTerminalSink_NoAgentRegistersNothing proves a failed dispatch leaves no sink
// and returns neither channel.
func TestSendAndRegisterTerminalSink_NoAgentRegistersNothing(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID := fixture.hub, fixture.agentID

	disconnect, overflow, err := agentHub.SendAndRegisterTerminalSink(
		"term-orphan",
		agentID,
		make(chan wire.Envelope, 1),
		&wire.Envelope{Type: wire.TypeActionRequest, ID: "term-start"},
	)
	if err == nil {
		t.Fatal("SendAndRegisterTerminalSink: want error for disconnected agent, got nil")
	}

	if disconnect != nil {
		t.Error("disconnect channel returned despite send failure")
	}

	if overflow != nil {
		t.Error("overflow channel returned despite send failure")
	}

	if _, ok := agentHub.TerminalSessionAgentID("term-orphan"); ok {
		t.Error("terminal sink registered despite send failure")
	}
}

// registerTerminalSinkForTest dispatches a terminal sink registration on a live agent connection
// and drains the dispatched envelope off the socket, so the agent's outbound buffer is not left
// holding it. The sink it registers is never drained, which is the point: both callers are proving
// what the hub does once it is full.
func registerTerminalSinkForTest(
	t *testing.T,
	agentHub *hub.Hub,
	conn *websocket.Conn,
	sessionID, agentID string,
) <-chan struct{} {
	t.Helper()

	sink := make(chan wire.Envelope, hub.TerminalSinkBufSize)

	_, overflow, err := agentHub.SendAndRegisterTerminalSink(
		sessionID,
		agentID,
		sink,
		&wire.Envelope{Type: wire.TypeActionRequest, ID: "term-start-" + sessionID},
	)
	if err != nil {
		t.Fatalf("SendAndRegisterTerminalSink: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var dispatched wire.Envelope

	readErr := wsjson.Read(ctx, conn, &dispatched)
	if readErr != nil {
		t.Fatalf("read dispatched terminal.start: %v", readErr)
	}

	return overflow
}

// writeTerminalOutput sends one agent-origin terminal.output envelope for sessionID.
func writeTerminalOutput(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	sessionID string,
	seq int,
) {
	t.Helper()

	payload, marshalErr := json.Marshal(wire.TerminalOutputPayload{
		SessionID: sessionID,
		Data:      []byte("chunk-" + strconv.Itoa(seq)),
	})
	if marshalErr != nil {
		t.Fatalf("marshal terminal output payload: %v", marshalErr)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeTerminalOutput,
		ID:      "term-output-" + strconv.Itoa(seq),
		Payload: payload,
	})
	if writeErr != nil {
		t.Fatalf("write terminal.output %d: %v", seq, writeErr)
	}
}

// TestRouteTerminalFrame_FullSinkDoesNotStallAgentReadLoop is the reason terminal routing is
// non-blocking. The agent's read loop is the single goroutine that also dispatches that agent's
// heartbeats, inventory and action results, so a browser tab that stops reading its terminal must
// not be able to hold the rest of the node hostage. The sink here is never drained; the
// action.result written after it still has to come back promptly.
func TestRouteTerminalFrame_FullSinkDoesNotStallAgentReadLoop(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID := fixture.hub, fixture.agentID

	conn := fixture.dialAgent(t, agentID)
	defer conn.CloseNow()

	const sessionID = "term-sess-stalled"

	overflow := registerTerminalSinkForTest(t, agentHub, conn, sessionID, agentID)

	defer agentHub.UnregisterTerminalSink(sessionID)

	const envelopeID = "action-req-during-stall"

	entry := agentHub.RegisterPendingForTest(agentID, envelopeID)
	if entry == nil {
		t.Fatal("agent has no session to own the pending entry")
	}

	defer agentHub.ReleasePending(entry)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// One more frame than the sink can hold, so the last ones are certain to be dropped.
	for seq := range hub.TerminalSinkBufSize * 2 {
		writeTerminalOutput(t, ctx, conn, sessionID, seq)
	}

	resultPayload, marshalErr := json.Marshal(wire.ActionResultPayload{
		OperationID: "op-during-stall",
		Status:      wire.ActionStatusSuccess,
	})
	if marshalErr != nil {
		t.Fatalf("marshal action result: %v", marshalErr)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeActionResult,
		ID:      envelopeID,
		Payload: resultPayload,
	})
	if writeErr != nil {
		t.Fatalf("write action.result: %v", writeErr)
	}

	select {
	case <-entry.Done():
		_, got := entry.Outcome()

		if got.OperationID != "op-during-stall" {
			t.Errorf("operationID = %q, want op-during-stall", got.OperationID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("action.result did not arrive: the undrained terminal sink stalled the read loop")
	}

	select {
	case <-overflow:
	case <-time.After(3 * time.Second):
		t.Fatal("overflow was not signaled after the sink was overrun")
	}
}

// TestRouteTerminalFrame_OverflowSignalledOnce pins the idempotence of the overflow signal. Every
// dropped frame after the first is the same condition, and a second close would panic on the
// agent's read loop — taking the whole agent connection down. The connection staying usable
// afterwards is what proves it did not happen.
func TestRouteTerminalFrame_OverflowSignalledOnce(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID := fixture.hub, fixture.agentID

	conn := fixture.dialAgent(t, agentID)
	defer conn.CloseNow()

	const sessionID = "term-sess-overflow-once"

	overflow := registerTerminalSinkForTest(t, agentHub, conn, sessionID, agentID)

	defer agentHub.UnregisterTerminalSink(sessionID)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Far more frames than the sink can hold: many separate drops, one signal.
	for seq := range hub.TerminalSinkBufSize * 4 {
		writeTerminalOutput(t, ctx, conn, sessionID, seq)
	}

	select {
	case <-overflow:
	case <-time.After(3 * time.Second):
		t.Fatal("overflow was not signaled after the sink was overrun")
	}

	// A second receive on a closed channel returns immediately; what matters is that the read
	// loop survived every subsequent drop, which an action.result round trip demonstrates.
	const envelopeID = "action-req-after-overflow"

	entry := agentHub.RegisterPendingForTest(agentID, envelopeID)
	if entry == nil {
		t.Fatal("agent has no session to own the pending entry")
	}

	defer agentHub.ReleasePending(entry)

	resultPayload, marshalErr := json.Marshal(wire.ActionResultPayload{
		OperationID: "op-after-overflow",
		Status:      wire.ActionStatusSuccess,
	})
	if marshalErr != nil {
		t.Fatalf("marshal action result: %v", marshalErr)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeActionResult,
		ID:      envelopeID,
		Payload: resultPayload,
	})
	if writeErr != nil {
		t.Fatalf("write action.result: %v", writeErr)
	}

	select {
	case <-entry.Done():
		_, got := entry.Outcome()

		if got.OperationID != "op-after-overflow" {
			t.Errorf("operationID = %q, want op-after-overflow", got.OperationID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("agent read loop died after repeated terminal-sink overflow")
	}
}
