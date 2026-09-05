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
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/go-chi/chi/v5"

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
	testShell       = "/bin/sh"
	testNodeID      = "stream-test-node"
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
// for the sink to appear first. It returns the session ID the controller assigned.
func (h *stubHub) deliverStarted(t *testing.T) string {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)

	for time.Now().Before(deadline) {
		h.mu.Lock()

		for sessionID, sink := range h.sinks {
			h.mu.Unlock()

			payload, err := json.Marshal(wire.TerminalStartedPayload{
				SessionID: sessionID,
				Shell:     testShell,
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

	return newStreamServerWithAuditor(t, nil)
}

// failingAuditor fails every write of one action, so the fail-closed paths can be exercised.
type failingAuditor struct {
	inner  audit.Auditor
	action string
}

func (aud *failingAuditor) Record(ctx context.Context, evt *audit.Event) error {
	if evt.Action == aud.action {
		return errAuditRefused
	}

	return aud.inner.Record(ctx, evt) //nolint:wrapcheck // pass-through to the real auditor
}

var errAuditRefused = errors.New("audit refused")

func newStreamServerWithAuditor(
	t *testing.T,
	failAction *string,
) (*httptest.Server, *stubHub, *terminal.Manager) {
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

	err = queries.UpsertNode(ctx, &db.UpsertNodeParams{
		NodeID:        testNodeID,
		Hostname:      testNodeID + ".local",
		Role:          "worker",
		Availability:  "active",
		Status:        "ready",
		EngineVersion: "27.0.0",
		OS:            "linux",
		Arch:          "amd64",
		CollectedAt:   time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed node: %v", err)
	}

	err = queries.UpsertContainer(ctx, &db.UpsertContainerParams{
		ContainerID: testContainerID,
		AgentID:     sql.NullString{String: testAgentID, Valid: true},
		NodeID:      sql.NullString{String: testNodeID, Valid: true},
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

	auditor := audit.New(queries)
	if failAction != nil {
		auditor = &failingAuditor{inner: auditor, action: *failAction}
	}

	mgr := terminal.New(queries, hub, auditor, nil, cfg)

	t.Cleanup(func() { _ = mgr.Close(context.Background()) })

	hdl := apiTerminal.New(mgr, cfg)

	router := chi.NewRouter()
	router.Get("/", hdl.StreamHandler)
	router.Get("/api/terminal/sessions", hdl.ListSessions)
	router.Delete("/api/terminal/sessions/{sessionId}", hdl.EndSession)

	srv := httptest.NewServer(router)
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

	sessionID := hub.deliverStarted(t)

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
	sessionID := hub.deliverStarted(t)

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
	hub.deliverStarted(t)

	started := readFrame(t, conn)
	if started.Type != "started" {
		t.Fatalf("first frame = %+v, want started", started)
	}

	// The client says nothing at all from here on.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		sessions := mgr.Sessions(context.Background())
		if len(sessions) == 1 && sessions[0].State == "detached" {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("session state = %+v, want one detached session", mgr.Sessions(context.Background()))
}

// TestEndSession_AuditFailureChangesNothing is the fail-closed half of the end path: the request
// is recorded before the session is touched, so a record that cannot be written means the session
// keeps running and the caller is told the truth.
func TestEndSession_AuditFailureChangesNothing(t *testing.T) {
	t.Parallel()

	failAction := "terminal.end_requested"
	srv, hub, mgr := newStreamServerWithAuditor(t, &failAction)

	conn := dialStream(t, srv, "containerId="+testContainerID+"&cols=80&rows=24")
	sessionID := hub.deliverStarted(t)

	started := readFrame(t, conn)
	if started.Type != "started" {
		t.Fatalf("first frame = %+v, want started", started)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodDelete,
		srv.URL+"/api/terminal/sessions/"+sessionID,
		http.NoBody,
	)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("execute request: %v", err)
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusInternalServerError)
	}

	sessions := mgr.Sessions(context.Background())
	if len(sessions) != 1 || sessions[0].State != "attached" {
		t.Fatalf("sessions = %+v, want the session untouched and still attached", sessions)
	}
}

// TestListSessions_ReportsLiveSessions covers the list surface: a live session is visible with the
// facts an operator needs to decide whether to end it, and no terminal output is ever included.
func TestListSessions_ReportsLiveSessions(t *testing.T) {
	t.Parallel()

	srv, hub, _ := newStreamServer(t)

	conn := dialStream(t, srv, "containerId="+testContainerID+"&cols=80&rows=24")
	hub.deliverStarted(t)

	started := readFrame(t, conn)
	if started.Type != "started" {
		t.Fatalf("first frame = %+v, want started", started)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(
		ctx, http.MethodGet, srv.URL+"/api/terminal/sessions", http.NoBody,
	)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("execute request: %v", err)
	}

	defer resp.Body.Close()

	// Decoded twice on purpose. The typed shape checks the values; the raw map checks that the
	// keys the schema publishes are actually the keys on the wire, which a typed decode cannot —
	// a renamed or missing key leaves a zero value that most assertions accept.
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read list: %v", err)
	}

	assertSessionKeys(t, raw)

	var body struct {
		Items []struct {
			SessionID     string `json:"sessionId"`
			ContainerID   string `json:"containerId"`
			ContainerName string `json:"containerName"`
			NodeID        string `json:"nodeId"`
			AgentID       string `json:"agentId"`
			Owner         struct {
				Source string `json:"source"`
				Actor  string `json:"actor"`
			} `json:"owner"`
			State       string `json:"state"`
			Shell       string `json:"shell"`
			StartedAt   string `json:"startedAt"`
			LastInputAt string `json:"lastInputAt"`
			AttachedAt  string `json:"attachedAt"`
			DetachedAt  string `json:"detachedAt"`
			AttachCount int    `json:"attachCount"`
		} `json:"items"`
		Total int `json:"total"`
	}

	err = json.Unmarshal(raw, &body)
	if err != nil {
		t.Fatalf("decode list: %v", err)
	}

	if body.Total != 1 || len(body.Items) != 1 {
		t.Fatalf("list = %+v, want exactly one session", body)
	}

	item := body.Items[0]

	if item.SessionID == "" || item.ContainerID != testContainerID ||
		item.ContainerName != testContainerID || item.AgentID != testAgentID ||
		item.NodeID != testNodeID {
		t.Errorf("session identity = %+v, want it to name the container, node and agent", item)
	}

	if item.State != "attached" || item.Shell != testShell || item.AttachCount != 1 {
		t.Errorf("session state = %+v, want the attached session's facts", item)
	}

	if item.StartedAt == "" || item.LastInputAt == "" {
		t.Errorf("session timestamps = %+v, want startedAt and lastInputAt", item)
	}

	// The starting browser is an attachment, so a session that has never been resumed still
	// reports when it was attached — and reports no detach.
	if item.AttachedAt == "" {
		t.Error("attachedAt is absent for a session that is attached")
	}

	if item.DetachedAt != "" {
		t.Errorf("detachedAt = %q, want it absent while attached", item.DetachedAt)
	}
}

// assertSessionKeys pins the wire field names of a listed session against the published schema. A
// typed decode cannot do this: a renamed or dropped key simply leaves the Go zero value.
func assertSessionKeys(t *testing.T, raw []byte) {
	t.Helper()

	var envelope struct {
		Items []map[string]json.RawMessage `json:"items"`
	}

	err := json.Unmarshal(raw, &envelope)
	if err != nil {
		t.Fatalf("decode list envelope: %v", err)
	}

	if len(envelope.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(envelope.Items))
	}

	item := envelope.Items[0]

	required := []string{
		"sessionId", "containerId", "containerName", "nodeId", "agentId", "owner",
		"state", "shell", "startedAt", "lastInputAt", "attachedAt", "attachCount",
	}
	for _, key := range required {
		if _, ok := item[key]; !ok {
			t.Errorf("listed session is missing the %q field", key)
		}
	}

	var owner map[string]json.RawMessage

	err = json.Unmarshal(item["owner"], &owner)
	if err != nil {
		t.Fatalf("decode owner: %v", err)
	}

	for _, key := range []string{"source", "actor"} {
		if _, ok := owner[key]; !ok {
			t.Errorf("listed session owner is missing the %q field", key)
		}
	}
}

// TestListSessions_ReportsDetachedSessions covers the state the list exists for: a session nobody
// is watching. It keeps both timestamps — when it was last attached and when it was detached —
// because "when did anyone last look at this" is the question an operator is asking.
func TestListSessions_ReportsDetachedSessions(t *testing.T) {
	t.Parallel()

	srv, hub, mgr := newStreamServer(t)

	conn := dialStream(t, srv, "containerId="+testContainerID+"&cols=80&rows=24")
	hub.deliverStarted(t)

	started := readFrame(t, conn)
	if started.Type != "started" {
		t.Fatalf("first frame = %+v, want started", started)
	}

	conn.CloseNow()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		sessions := mgr.Sessions(context.Background())
		if len(sessions) == 1 && sessions[0].State == "detached" {
			if sessions[0].AttachedAt == nil {
				t.Error("a detached session forgot when it was last attached")
			}

			if sessions[0].DetachedAt == nil {
				t.Error("a detached session does not report when it was detached")
			}

			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("sessions = %+v, want one detached session", mgr.Sessions(context.Background()))
}
