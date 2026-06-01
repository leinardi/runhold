/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package hub_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/driftlock/internal/db"
	"github.com/leinardi/driftlock/internal/transport/hub"
	"github.com/leinardi/driftlock/internal/transport/wire"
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

	h := hub.New(queries)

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
