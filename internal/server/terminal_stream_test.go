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
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/registry"
	"github.com/leinardi/runhold/internal/server"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// newTerminalTestServer starts an httptest.Server wired with the given auth and terminal
// config, backed by a real in-memory SQLite database.
//
//nolint:gocritic // config structs passed by value intentionally; test callers use inline literals
func newTerminalTestServer(
	t *testing.T,
	authCfg config.AuthConfig,
	terminalCfg config.TerminalConfig,
) (*httptest.Server, *db.Queries) {
	t.Helper()

	queries := dbtest.Queries(t)
	srv := server.New(
		&config.Config{
			Server:    config.ServerConfig{Addr: ":0"},
			Auth:      authCfg,
			Terminal:  terminalCfg,
			Inventory: config.InventoryConfig{CompletenessStaleAfter: time.Minute},
			Resources: config.ResourcesConfig{ReclaimCandidateAfter: time.Hour},
		},
		audit.New(queries),
		queries,
		registry.New(nil, 0),
	)
	testSrv := httptest.NewServer(srv.Handler())
	t.Cleanup(testSrv.Close)

	return testSrv, queries
}

// TestTerminalStream_Disabled403 covers WP4: enabled=false must reject before the WebSocket
// upgrade with a plain HTTP 403, not a WS-level error frame.
func TestTerminalStream_Disabled403(t *testing.T) {
	t.Parallel()

	sq, _ := newTerminalTestServer(
		t,
		config.AuthConfig{Mode: config.AuthModeNone},
		config.TerminalConfig{Enabled: false},
	)

	assertUpgradeStatus(t, sq.URL, "", http.StatusForbidden)
}

// TestTerminalStream_ViewerForbidden covers WP4: a viewer-role caller must be rejected by the
// admin RBAC gate before ever reaching the handler (no WebSocket upgrade attempted).
func TestTerminalStream_ViewerForbidden(t *testing.T) {
	t.Parallel()

	tokenFile := filepath.Join(t.TempDir(), "viewer.token")

	err := os.WriteFile(tokenFile, []byte("viewer-tok"), 0o600)
	if err != nil {
		t.Fatalf("write token file: %v", err)
	}

	authCfg := config.AuthConfig{
		Mode: config.AuthModeAPITokens,
		APITokens: []config.APITokenAuthConfig{
			{Name: "viewer", Role: "viewer", TokenFile: tokenFile},
		},
	}

	sq, _ := newTerminalTestServer(t, authCfg, config.TerminalConfig{Enabled: true})

	// The viewer may obtain a terminal ticket — role checks happen at the upgrade, on the
	// ticket's identity — and the upgrade is then refused by the admin gate.
	assertUpgradeStatus(t, sq.URL, "viewer-tok", http.StatusForbidden)
}

// assertUpgradeStatus dials a terminal start with a valid ticket issued to bearer and asserts the
// upgrade is refused with want before any WebSocket is established.
func assertUpgradeStatus(t *testing.T, serverURL, bearer string, want int) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wsURL := "ws" + serverURL[len("http"):] + "/api/stream/terminal?containerId=whatever"

	conn, resp, err := websocket.Dial(ctx, withTicket(ctx, t, wsURL, bearer), nil)
	if err == nil {
		conn.CloseNow()

		t.Fatal("upgrade succeeded, want it refused")
	}

	if resp == nil {
		t.Fatalf("dial failed without an HTTP response: %v", err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != want {
		t.Errorf("status = %d, want %d", resp.StatusCode, want)
	}
}

// TestTerminalStream_MissingContainer_ErrorFrame covers WP4: once the WebSocket has upgraded,
// a resolution failure (unknown container) cannot be reported as an HTTP status — it must
// arrive as an error frame over the socket.
func TestTerminalStream_MissingContainer_ErrorFrame(t *testing.T) {
	t.Parallel()

	sq, _ := newTerminalTestServer(
		t,
		config.AuthConfig{Mode: config.AuthModeNone},
		config.TerminalConfig{
			Enabled:       true,
			DefaultShells: []string{"/bin/sh"},
		},
	)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + sq.URL[len("http"):] + "/api/stream/terminal?containerId=does-not-exist"

	//nolint:bodyclose // response body consumed internally by websocket upgrade handshake
	conn, _, err := websocket.Dial(ctx, withTicket(ctx, t, wsURL, ""), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	var frame struct {
		Type    string `json:"type"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}

	err = wsjson.Read(ctx, conn, &frame)
	if err != nil {
		t.Fatalf("read error frame: %v", err)
	}

	if frame.Type != "error" {
		t.Errorf("type = %q, want error", frame.Type)
	}

	if frame.Code != "not_found" {
		t.Errorf("code = %q, want not_found", frame.Code)
	}
}

// TestTerminalStream_UnknownSession_ErrorFrame covers attach mode through the real route: an
// unknown sessionId is reported as a frame, not an HTTP status, because the socket has already
// upgraded by the time the manager is asked.
//
// The socket-level attach arbitration and read-deadline cases live beside the handler in
// internal/api/terminal, where a session can be created against a stub hub without a live agent
// connection and the read deadline can be shortened.
func TestTerminalStream_UnknownSession_ErrorFrame(t *testing.T) {
	t.Parallel()

	sq, _ := newTerminalTestServer(
		t,
		config.AuthConfig{Mode: config.AuthModeNone},
		config.TerminalConfig{
			Enabled:             true,
			DefaultShells:       []string{"/bin/sh"},
			MaxSessions:         8,
			MaxSessionsPerOwner: 8,
			MaxSessionsPerAgent: 8,
		},
	)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + sq.URL[len("http"):] + "/api/stream/terminal?sessionId=does-not-exist"

	//nolint:bodyclose // response body consumed internally by websocket upgrade handshake
	conn, _, err := websocket.Dial(ctx, withTicket(ctx, t, wsURL, ""), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	var frame struct {
		Type string `json:"type"`
		Code string `json:"code"`
	}

	err = wsjson.Read(ctx, conn, &frame)
	if err != nil {
		t.Fatalf("read error frame: %v", err)
	}

	if frame.Type != "error" || frame.Code != "session_not_found" {
		t.Errorf("frame = %+v, want error/session_not_found", frame)
	}
}

// TestTerminalStream_StalledBrowserDoesNotStallTheAgent is the reason terminal routing is
// non-blocking, proved through the whole stack: a browser that stops reading its terminal must not
// be able to hold up anything else its node reports. The agent floods output into a socket nobody
// is draining, and its heartbeat still has to land.
func TestTerminalStream_StalledBrowserDoesNotStallTheAgent(t *testing.T) {
	t.Parallel()

	const bootstrapToken = "stalled-browser-bootstrap"

	sq, queries := newTerminalTestServer(t,
		config.AuthConfig{Mode: config.AuthModeNone, BootstrapToken: bootstrapToken},
		config.TerminalConfig{
			Enabled:             true,
			DefaultShells:       []string{"/bin/sh"},
			MaxSessions:         8,
			MaxSessionsPerOwner: 8,
			MaxSessionsPerAgent: 8,
		})

	// Enrollment and the connect handshake each run a production-cost bcrypt, so they happen
	// before the clock starts: ctx's budget is for the terminal traffic, not for hashing.
	agentID, rawToken := enrollTestAgent(t, sq.URL, bootstrapToken)
	agentConn := dialTestAgent(t, t.Context(), sq.URL, agentID, rawToken)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const containerID = "stalled-browser-container"

	err := queries.UpsertContainer(ctx, &db.UpsertContainerParams{
		ContainerID: containerID,
		AgentID:     sql.NullString{String: agentID, Valid: true},
		Name:        containerID,
		ImageRef:    "alpine:3",
		Status:      "running",
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	require.NoError(t, err)

	wsURL := "ws" + sq.URL[len("http"):] +
		"/api/stream/terminal?containerId=" + containerID + "&cols=80&rows=24"

	//nolint:bodyclose // response body consumed internally by websocket upgrade handshake
	browserConn, _, dialErr := websocket.Dial(ctx, withTicket(ctx, t, wsURL, ""), nil)
	require.NoError(t, dialErr)

	defer browserConn.CloseNow()

	// The agent receives the start action and reports the session started.
	var dispatched wire.Envelope

	require.NoError(t, wsjson.Read(ctx, agentConn, &dispatched))
	require.Equal(t, wire.TypeActionRequest, dispatched.Type)

	var request wire.ActionRequestPayload

	require.NoError(t, json.Unmarshal(dispatched.Payload, &request))

	sessionID := request.Params["session_id"]
	require.NotEmpty(t, sessionID)

	sendTestMessage(t, ctx, agentConn, wire.TypeTerminalStarted, wire.TerminalStartedPayload{
		SessionID: sessionID,
		Shell:     "/bin/sh",
	})

	// From here the browser reads nothing at all while the agent floods output.
	chunk := make([]byte, 16*1024)
	for range 64 {
		sendTestMessage(t, ctx, agentConn, wire.TypeTerminalOutput, wire.TerminalOutputPayload{
			SessionID: sessionID,
			Data:      chunk,
		})
	}

	before := agentLastSeen(t, ctx, queries, agentID)

	// A real elapsed gap, not a wait for anything: the assertion below is that last_seen moves
	// strictly past the reading taken above, so the heartbeat has to be sent at a later instant
	// than that reading was stamped.
	time.Sleep(50 * time.Millisecond)
	sendTestMessage(t, ctx, agentConn, wire.TypeHeartbeat, wire.HeartbeatPayload{})

	require.Eventually(t, func() bool {
		return agentLastSeen(t, ctx, queries, agentID).After(before)
	}, 10*time.Second, 20*time.Millisecond,
		"the agent's heartbeat never landed while a browser stopped reading its terminal")
}

func agentLastSeen(
	t *testing.T,
	ctx context.Context,
	queries *db.Queries,
	agentID string,
) time.Time {
	t.Helper()

	agent, err := queries.GetAgentByID(ctx, agentID)
	require.NoError(t, err)

	return agent.LastSeenAt.Time
}

// TestTerminalSessions_EndLifecycle drives the end endpoint through the real routing: an unknown
// session is a 404, a live one is a 204 whose attached socket learns it was ended by an operator,
// and a second end while the first is still in flight is a 409 rather than a second stop.
func TestTerminalSessions_EndLifecycle(t *testing.T) {
	t.Parallel()

	const bootstrapToken = "end-session-bootstrap"

	sq, queries := newTerminalTestServer(t,
		config.AuthConfig{Mode: config.AuthModeNone, BootstrapToken: bootstrapToken},
		config.TerminalConfig{
			Enabled:             true,
			DefaultShells:       []string{"/bin/sh"},
			MaxSessions:         8,
			MaxSessionsPerOwner: 8,
			MaxSessionsPerAgent: 8,
		})

	// Enrollment and the connect handshake each run a production-cost bcrypt, so they happen
	// before the clock starts: ctx's budget is for the terminal traffic, not for hashing.
	agentID, rawToken := enrollTestAgent(t, sq.URL, bootstrapToken)
	agentConn := dialTestAgent(t, t.Context(), sq.URL, agentID, rawToken)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const containerID = "end-session-container"

	require.NoError(t, queries.UpsertContainer(ctx, &db.UpsertContainerParams{
		ContainerID: containerID,
		AgentID:     sql.NullString{String: agentID, Valid: true},
		Name:        containerID,
		ImageRef:    "alpine:3",
		Status:      "running",
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	}))

	// An unknown session is a 404 before any session exists.
	require.Equal(t, http.StatusNotFound, deleteTerminalSession(t, ctx, sq.URL, "no-such-session"))

	wsURL := "ws" + sq.URL[len("http"):] +
		"/api/stream/terminal?containerId=" + containerID + "&cols=80&rows=24"

	//nolint:bodyclose // response body consumed internally by websocket upgrade handshake
	browserConn, _, dialErr := websocket.Dial(ctx, withTicket(ctx, t, wsURL, ""), nil)
	require.NoError(t, dialErr)

	defer browserConn.CloseNow()

	var dispatched wire.Envelope

	require.NoError(t, wsjson.Read(ctx, agentConn, &dispatched))

	var request wire.ActionRequestPayload

	require.NoError(t, json.Unmarshal(dispatched.Payload, &request))

	sessionID := request.Params["session_id"]
	require.NotEmpty(t, sessionID)

	sendTestMessage(t, ctx, agentConn, wire.TypeTerminalStarted, wire.TerminalStartedPayload{
		SessionID: sessionID,
		Shell:     "/bin/sh",
	})

	var started struct {
		Type string `json:"type"`
	}

	require.NoError(t, wsjson.Read(ctx, browserConn, &started))
	require.Equal(t, "started", started.Type)

	require.Equal(t, http.StatusNoContent, deleteTerminalSession(t, ctx, sq.URL, sessionID))

	// The attached browser is told why its session ended.
	var exit struct {
		Type   string `json:"type"`
		Reason string `json:"reason"`
	}

	require.NoError(t, wsjson.Read(ctx, browserConn, &exit))
	require.Equal(t, "exit", exit.Type)
	require.Equal(t, "ended_by_operator", exit.Reason)

	// The agent has not answered the stop, so the session is still ending — a second end is a
	// conflict, not a second stop.
	require.Equal(t, http.StatusConflict, deleteTerminalSession(t, ctx, sq.URL, sessionID))
}

func deleteTerminalSession(
	t *testing.T,
	ctx context.Context,
	serverURL, sessionID string,
) int {
	t.Helper()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodDelete,
		serverURL+"/api/terminal/sessions/"+sessionID,
		http.NoBody,
	)
	require.NoError(t, err)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)

	defer resp.Body.Close()

	return resp.StatusCode
}
