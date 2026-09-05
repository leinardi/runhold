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

package terminal_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	apiTerminal "github.com/leinardi/runhold/internal/api/terminal"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/terminal"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	testAgentID     = "stream-test-agent"
	testContainerID = "stream-test-container"
)

// stubHub stands in for the agent hub so these tests exercise real WebSockets against a real
// session manager without needing a live agent connection.
type stubHub struct {
	mu    sync.Mutex
	sinks map[string]chan wire.Envelope
}

func newStubHub() *stubHub {
	return &stubHub{sinks: make(map[string]chan wire.Envelope)}
}

func (h *stubHub) SendAndRegisterTerminalSink(
	sessionID, _ string,
	ch chan wire.Envelope,
	_ *wire.Envelope,
) (disconnect, overflow <-chan struct{}, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.sinks[sessionID] = ch

	return make(chan struct{}), make(chan struct{}), nil
}

func (h *stubHub) UnregisterTerminalSink(sessionID string) {
	h.mu.Lock()
	defer h.mu.Unlock()

	delete(h.sinks, sessionID)
}

func (*stubHub) Send(string, *wire.Envelope) error { return nil }

func (*stubHub) SendWait(context.Context, string, *wire.Envelope) error { return nil }

// deliverStarted plays the agent's terminal.started for whichever session is registered, waiting
// for the sink to appear first.
func (h *stubHub) deliverStarted(t *testing.T, shell string) string {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)

	for time.Now().Before(deadline) {
		h.mu.Lock()

		for sessionID, sink := range h.sinks {
			h.mu.Unlock()

			payload, err := json.Marshal(wire.TerminalStartedPayload{
				SessionID: sessionID,
				Shell:     shell,
			})
			if err != nil {
				t.Fatalf("marshal started payload: %v", err)
			}

			sink <- wire.Envelope{Type: wire.TypeTerminalStarted, Payload: payload}

			return sessionID
		}

		h.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}

	t.Fatal("no terminal sink was registered")

	return ""
}

type serverFrame struct {
	Type            string `json:"type"`
	SessionID       string `json:"sessionId"`
	AttachmentID    string `json:"attachmentId"`
	Shell           string `json:"shell"`
	Code            string `json:"code"`
	Reason          string `json:"reason"`
	ReplayTruncated bool   `json:"replayTruncated"`
}

func newStreamServer(t *testing.T) (*httptest.Server, *stubHub, *terminal.Manager) {
	t.Helper()

	ctx := context.Background()

	sqlDB, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { sqlDB.Close() })

	err = db.Migrate(ctx, sqlDB)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	queries := db.New(sqlDB)

	err = queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       testAgentID,
		TokenHash:     "unused",
		Hostname:      "stream-test",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("seed agent: %v", err)
	}

	err = queries.UpsertContainer(ctx, &db.UpsertContainerParams{
		ContainerID: testContainerID,
		AgentID:     sql.NullString{String: testAgentID, Valid: true},
		Name:        "stream-test-container",
		ImageRef:    "alpine:3",
		Status:      "running",
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed container: %v", err)
	}

	cfg := config.TerminalConfig{
		Enabled:             true,
		DefaultShells:       []string{"/bin/sh"},
		MaxSessions:         8,
		MaxSessionsPerOwner: 8,
		MaxSessionsPerAgent: 8,
	}

	hub := newStubHub()
	mgr := terminal.New(queries, hub, audit.New(queries), nil, cfg)

	t.Cleanup(func() { _ = mgr.Close(context.Background()) })

	srv := httptest.NewServer(http.HandlerFunc(apiTerminal.New(mgr, cfg).StreamHandler))
	t.Cleanup(srv.Close)

	return srv, hub, mgr
}

func dialStream(t *testing.T, srv *httptest.Server, query string) *websocket.Conn {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	//nolint:bodyclose // response body consumed internally by the websocket upgrade handshake
	conn, _, err := websocket.Dial(ctx, "ws"+srv.URL[len("http"):]+"?"+query, nil)
	if err != nil {
		t.Fatalf("dial %q: %v", query, err)
	}

	t.Cleanup(func() { conn.CloseNow() })

	return conn
}

func readFrame(t *testing.T, conn *websocket.Conn) serverFrame {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var frame serverFrame

	err := wsjson.Read(ctx, conn, &frame)
	if err != nil {
		t.Fatalf("read frame: %v", err)
	}

	return frame
}

// TestStream_UnknownSessionIsAnErrorFrame: once the socket has upgraded there is no HTTP status
// left to report with, so an unknown session has to arrive as a frame.
func TestStream_UnknownSessionIsAnErrorFrame(t *testing.T) {
	t.Parallel()

	srv, _, _ := newStreamServer(t)

	conn := dialStream(t, srv, "sessionId=no-such-session")

	frame := readFrame(t, conn)
	if frame.Type != "error" || frame.Code != "session_not_found" {
		t.Errorf("frame = %+v, want error/session_not_found", frame)
	}
}

// TestStream_AttachFencingOverRealSockets walks the whole arbitration: a second connection is
// refused, an explicit takeover wins, the displaced connection is told why, and its retry with the
// stale attachment ID gets that reason back rather than a conflict it cannot act on.
func TestStream_AttachFencingOverRealSockets(t *testing.T) {
	t.Parallel()

	srv, hub, _ := newStreamServer(t)

	first := dialStream(t, srv, "containerId="+testContainerID+"&cols=80&rows=24")

	sessionID := hub.deliverStarted(t, "/bin/sh")

	started := readFrame(t, first)
	if started.Type != "started" {
		t.Fatalf("first frame = %+v, want started", started)
	}

	firstAttachment := started.AttachmentID

	// A stranger cannot displace a live attachment.
	second := dialStream(t, srv, "sessionId="+sessionID)

	refused := readFrame(t, second)
	if refused.Type != "error" || refused.Code != "already_attached" {
		t.Errorf("frame = %+v, want error/already_attached", refused)
	}

	// An explicit takeover can.
	third := dialStream(t, srv, "sessionId="+sessionID+"&takeover=true&cols=80&rows=24")

	attached := readFrame(t, third)
	if attached.Type != "attached" {
		t.Fatalf("frame = %+v, want attached", attached)
	}

	displaced := readFrame(t, first)
	if displaced.Type != "exit" || displaced.Reason != "superseded" {
		t.Errorf("displaced frame = %+v, want exit/superseded", displaced)
	}

	// The displaced client comes back with the ID it held and learns what happened to it.
	retry := dialStream(t, srv,
		"sessionId="+sessionID+"&previousAttachmentId="+firstAttachment)

	told := readFrame(t, retry)
	if told.Type != "error" || told.Code != "superseded" {
		t.Errorf("retry frame = %+v, want error/superseded", told)
	}
}

// TestStream_SameClientReconnectIsAdmittedWithoutTakeover covers the reconnect that needs no
// claim: a client naming the attachment it already holds is replacing itself.
func TestStream_SameClientReconnectIsAdmittedWithoutTakeover(t *testing.T) {
	t.Parallel()

	srv, hub, _ := newStreamServer(t)

	first := dialStream(t, srv, "containerId="+testContainerID+"&cols=80&rows=24")
	sessionID := hub.deliverStarted(t, "/bin/sh")

	started := readFrame(t, first)
	if started.Type != "started" {
		t.Fatalf("first frame = %+v, want started", started)
	}

	second := dialStream(t, srv,
		"sessionId="+sessionID+
			"&previousAttachmentId="+started.AttachmentID+
			"&cols=80&rows=24")

	attached := readFrame(t, second)
	if attached.Type != "attached" {
		t.Fatalf("frame = %+v, want attached", attached)
	}

	if attached.AttachmentID == started.AttachmentID {
		t.Error("the reconnect reused the previous attachment ID")
	}
}

// TestStream_ReadDeadlineDetachesWithoutEnding covers a socket whose peer vanished without a TCP
// reset. The server must notice on its own — and the session must survive, because a detach is
// not a death.
func TestStream_ReadDeadlineDetachesWithoutEnding(t *testing.T) {
	// Not parallel: it shortens a package-level deadline.
	previous := apiTerminal.BrowserReadDeadline
	apiTerminal.BrowserReadDeadline = 150 * time.Millisecond

	t.Cleanup(func() { apiTerminal.BrowserReadDeadline = previous })

	srv, hub, mgr := newStreamServer(t)

	conn := dialStream(t, srv, "containerId="+testContainerID+"&cols=80&rows=24")
	hub.deliverStarted(t, "/bin/sh")

	started := readFrame(t, conn)
	if started.Type != "started" {
		t.Fatalf("first frame = %+v, want started", started)
	}

	// The client says nothing at all from here on.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		sessions := mgr.Sessions()
		if len(sessions) == 1 && sessions[0].State == "detached" {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("session state = %+v, want one detached session", mgr.Sessions())
}
