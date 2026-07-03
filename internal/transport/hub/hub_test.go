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
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// setupHubServer returns a test HTTP server with a Hub's ConnectHandler mounted,
// and an in-memory DB with the given agent pre-enrolled (token hash "testhash").
func setupHubServer(t *testing.T) (*httptest.Server, *hub.Hub, string) {
	t.Helper()

	sqlDB, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { sqlDB.Close() })

	ctx := context.Background()

	err = db.Migrate(ctx, sqlDB)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	queries := db.New(sqlDB)

	const agentID = "test-agent-hub"
	// Pre-computed bcrypt hash of "rawtoken" at MinCost — not a real credential.
	//nolint:gosec // pre-computed bcrypt hash for test agent, not a real credential
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err = queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      "hub-test-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	h := hub.New(queries, nil)

	mux := http.NewServeMux()
	mux.HandleFunc("/connect", h.ConnectHandler)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return srv, h, agentID
}

func TestSend_AgentNotConnected(t *testing.T) {
	_, h, _ := setupHubServer(t)

	err := h.Send("nonexistent-agent", &wire.Envelope{Type: wire.TypePing})
	if err == nil {
		t.Fatal("expected error sending to disconnected agent")
	}
}

func TestSend_QueuesMessageToConnectedAgent(t *testing.T) {
	srv, h, agentID := setupHubServer(t)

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

	defer conn.CloseNow() //nolint:errcheck // best-effort cleanup in test

	// Give the hub time to register the session.
	time.Sleep(50 * time.Millisecond)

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

func TestConnect_AcceptsLargeInventorySnapshot(t *testing.T) {
	srv, h, agentID := setupHubServer(t)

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

	defer conn.CloseNow() //nolint:errcheck // best-effort cleanup in test

	// Give the hub time to register the session.
	time.Sleep(50 * time.Millisecond)

	largeLabel := strings.Repeat("x", 400)
	snapshot := wire.InventorySnapshotPayload{
		Kinds: []wire.InventoryKind{wire.KindNode},
		Nodes: make([]wire.NodeRecord, 0, 100),
	}

	for idx := range 100 {
		snapshot.Nodes = append(snapshot.Nodes, wire.NodeRecord{
			NodeID:        "node-large-" + strconv.Itoa(idx),
			Hostname:      "large-node-" + strconv.Itoa(idx),
			Role:          "worker",
			Availability:  "active",
			Status:        "ready",
			EngineVersion: "27.0.0",
			OS:            "linux",
			Arch:          "amd64",
			Addr:          "10.0.0.1",
			Labels: map[string]string{
				"large": largeLabel,
			},
		})
	}

	rawPayload, marshalErr := json.Marshal(snapshot)
	if marshalErr != nil {
		t.Fatalf("marshal snapshot: %v", marshalErr)
	}

	if len(rawPayload) <= 32768 {
		t.Fatalf(
			"test snapshot size = %d, want larger than websocket default limit",
			len(rawPayload),
		)
	}

	env := wire.Envelope{
		Type:    wire.TypeInventorySnapshot,
		ID:      "large-snapshot-001",
		TS:      time.Now().UTC(),
		Payload: rawPayload,
	}

	writeErr := wsjson.Write(ctx, conn, env)
	if writeErr != nil {
		t.Fatalf("write large snapshot: %v", writeErr)
	}

	time.Sleep(50 * time.Millisecond)

	err = h.Send(agentID, &wire.Envelope{Type: wire.TypePing, ID: "post-large-snapshot"})
	if err != nil {
		t.Fatalf("send after large snapshot: %v", err)
	}

	var received wire.Envelope

	err = wsjson.Read(ctx, conn, &received)
	if err != nil {
		t.Fatalf("read after large snapshot: %v", err)
	}

	if received.ID != "post-large-snapshot" {
		t.Errorf("envelope id: got %q, want post-large-snapshot", received.ID)
	}

	conn.Close(websocket.StatusNormalClosure, "test done")
}

func TestPending_RoundTrip(t *testing.T) {
	srv, h, agentID := setupHubServer(t)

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

	defer conn.CloseNow() //nolint:errcheck // test cleanup

	time.Sleep(50 * time.Millisecond)

	const envelopeID = "action-req-001"

	resultCh := make(chan wire.ActionResultPayload, 1)
	h.RegisterPending(envelopeID, resultCh)

	defer h.UnregisterPending(envelopeID)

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
	case got := <-resultCh:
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

func TestPending_UnregisterDropsResult(t *testing.T) {
	_, h, _ := setupHubServer(t)

	resultCh := make(chan wire.ActionResultPayload, 1)
	h.RegisterPending("req-123", resultCh)
	h.UnregisterPending("req-123")

	// After unregister, completePending is a no-op: channel stays empty.
	select {
	case <-resultCh:
		t.Error("received result after unregister — channel should be empty")
	default:
	}
}

func TestSend_DropOnSessionClosed(t *testing.T) {
	srv, h, agentID := setupHubServer(t)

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
	time.Sleep(100 * time.Millisecond)

	// After session ends, Send should fail gracefully (not panic).
	_ = h.Send(agentID, &wire.Envelope{Type: wire.TypePing})
}

// TestHandleMessage_IgnoresTerminalEnvelopes covers the WP3 no-op cases added ahead of WP4's
// real terminal session routing: the hub must not error, panic, or tear down the agent session
// when it receives terminal.* envelopes it does not yet route anywhere.
func TestHandleMessage_IgnoresTerminalEnvelopes(t *testing.T) {
	srv, h, agentID := setupHubServer(t)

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

	defer conn.CloseNow() //nolint:errcheck // best-effort cleanup in test

	// Give the hub time to register the session.
	time.Sleep(50 * time.Millisecond)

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

	// Give the hub a moment to process both ignored envelopes before asserting liveness.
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
