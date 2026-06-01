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

package dispatcher_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/driftlock/internal/audit"
	"github.com/leinardi/driftlock/internal/db"
	"github.com/leinardi/driftlock/internal/dispatcher"
	"github.com/leinardi/driftlock/internal/transport/hub"
	"github.com/leinardi/driftlock/internal/transport/wire"
)

// noopAuditor discards all events.
type noopAuditor struct{}

func (noopAuditor) Record(_ context.Context, _ *audit.Event) error { return nil }

// setupHub creates an in-memory DB, migrates, inserts a test agent, and returns
// a hub with a test HTTP server and the raw token used for auth.
func setupHub(t *testing.T) (*httptest.Server, *hub.Hub, string) {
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

	const agentID = "disp-test-agent"
	//nolint:gosec // pre-computed bcrypt hash for test agent, not a real credential
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err = queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      "disp-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	agentHub := hub.New(queries, nil)

	mux := http.NewServeMux()
	mux.HandleFunc("/connect", agentHub.ConnectHandler)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return srv, agentHub, agentID
}

// dialAgent dials the hub and returns the connection.
func dialAgent(t *testing.T, srv *httptest.Server, agentID string) *websocket.Conn {
	t.Helper()

	ctx := context.Background()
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

	t.Cleanup(func() { conn.CloseNow() }) //nolint:errcheck // best-effort cleanup

	// Allow hub to register the session.
	time.Sleep(50 * time.Millisecond)

	return conn
}

func TestDispatcher_Success(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID := setupHub(t)
	conn := dialAgent(t, srv, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{})

	// Simulate agent reading the action.request and replying with action.result.
	go func() {
		ctx := context.Background()

		var reqEnv wire.Envelope

		readErr := wsjson.Read(ctx, conn, &reqEnv)
		if readErr != nil {
			return
		}

		resultEnv := wire.Envelope{
			Type: wire.TypeActionResult,
			ID:   reqEnv.ID,
		}

		payload, marshalErr := encodePayload(wire.ActionResultPayload{
			OperationID: "will-be-overwritten",
			Status:      wire.ActionStatusSuccess,
		})
		if marshalErr != nil {
			return
		}

		resultEnv.Payload = payload

		_ = wsjson.Write(ctx, conn, resultEnv)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := disp.Run(ctx, &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionContainerRestart,
		TargetID:   "c1",
		TargetType: audit.TargetContainer,
		Timeout:    3 * time.Second,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if result.Status != wire.ActionStatusSuccess {
		t.Errorf("status: got %q, want success", result.Status)
	}
}

func TestDispatcher_Timeout(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID := setupHub(t)
	_ = dialAgent(t, srv, agentID)

	disp := dispatcher.New(agentHub, noopAuditor{})

	// No agent goroutine replies — timeout fires.
	ctx := context.Background()

	_, err := disp.Run(ctx, &dispatcher.Options{
		AgentID:    agentID,
		Action:     wire.ActionContainerRestart,
		TargetID:   "c1",
		TargetType: audit.TargetContainer,
		Timeout:    100 * time.Millisecond,
	})

	if !errors.Is(err, dispatcher.ErrAgentTimeout) {
		t.Errorf("error: got %v, want ErrAgentTimeout", err)
	}
}

func TestDispatcher_AgentNotConnected(t *testing.T) {
	t.Parallel()

	_, agentHub, _ := setupHub(t)

	disp := dispatcher.New(agentHub, noopAuditor{})

	ctx := context.Background()

	_, err := disp.Run(ctx, &dispatcher.Options{
		AgentID:    "not-connected-agent",
		Action:     wire.ActionContainerRestart,
		TargetID:   "c1",
		TargetType: audit.TargetContainer,
	})
	if err == nil {
		t.Fatal("expected error for disconnected agent")
	}

	if errors.Is(err, dispatcher.ErrAgentTimeout) {
		t.Error("should not be a timeout error — agent is not connected")
	}
}

func encodePayload(payload any) ([]byte, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal payload: %w", err)
	}

	return data, nil
}
