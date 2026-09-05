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
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/terminal"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const testContainerID = "cont-term-test"

var errFakeSendFailure = errors.New("agent not connected")

// fakeHub is a minimal, in-memory stand-in for *hub.Hub covering the subset Manager uses,
// so lifecycle tests do not need a real agent WebSocket connection.
type fakeHub struct {
	mu            sync.Mutex
	sinks         map[string]chan wire.Envelope
	sinkAgent     map[string]string
	disconnects   map[string]chan struct{}
	overflows     map[string]chan struct{}
	sent          []wire.Envelope
	sendWaitCalls []wire.Envelope
	sendErr       error
}

func newFakeHub() *fakeHub {
	return &fakeHub{
		sinks:       make(map[string]chan wire.Envelope),
		sinkAgent:   make(map[string]string),
		disconnects: make(map[string]chan struct{}),
		overflows:   make(map[string]chan struct{}),
	}
}

func (f *fakeHub) SendAndRegisterTerminalSink(
	sessionID, agentID string,
	ch chan wire.Envelope,
	env *wire.Envelope,
) (disconnect, overflow <-chan struct{}, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.sendErr != nil {
		return nil, nil, f.sendErr
	}

	f.sent = append(f.sent, *env)

	disconnectCh := make(chan struct{})
	overflowCh := make(chan struct{})
	f.sinks[sessionID] = ch
	f.sinkAgent[sessionID] = agentID
	f.disconnects[sessionID] = disconnectCh
	f.overflows[sessionID] = overflowCh

	return disconnectCh, overflowCh, nil
}

func (f *fakeHub) UnregisterTerminalSink(sessionID string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	delete(f.sinks, sessionID)
	delete(f.sinkAgent, sessionID)
	delete(f.disconnects, sessionID)
	delete(f.overflows, sessionID)
}

func (f *fakeHub) Send(_ string, env *wire.Envelope) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.sendErr != nil {
		return f.sendErr
	}

	f.sent = append(f.sent, *env)

	return nil
}

func (f *fakeHub) SendWait(_ context.Context, _ string, env *wire.Envelope) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.sendWaitCalls = append(f.sendWaitCalls, *env)

	return nil
}

// disconnectAgent simulates the owning agent's WebSocket session ending, mirroring
// hub.cleanupAgentTerminalSessions: close the disconnect channel without touching the data
// channel. It reports whether a sink was registered for sessionID.
func (f *fakeHub) disconnectAgent(sessionID string) bool {
	f.mu.Lock()
	disconnect, ok := f.disconnects[sessionID]
	f.mu.Unlock()

	if !ok {
		return false
	}

	close(disconnect)

	return true
}

func (f *fakeHub) sentEnvelopes() []wire.Envelope {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]wire.Envelope(nil), f.sent...)
}

func (f *fakeHub) sendWaitEnvelopes() []wire.Envelope {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]wire.Envelope(nil), f.sendWaitCalls...)
}

// deliver simulates the agent side sending env for sessionID. It reports whether a sink was
// registered to receive it.
func (f *fakeHub) deliver(t *testing.T, sessionID string, env *wire.Envelope) bool {
	t.Helper()

	f.mu.Lock()
	ch, ok := f.sinks[sessionID]
	f.mu.Unlock()

	if !ok {
		return false
	}

	ch <- *env

	return true
}

func (f *fakeHub) sinkRegistered(sessionID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	_, ok := f.sinks[sessionID]

	return ok
}

type fakeAuditor struct {
	mu     sync.Mutex
	events []audit.Event
}

func (f *fakeAuditor) Record(_ context.Context, evt *audit.Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.events = append(f.events, *evt)

	return nil
}

func (f *fakeAuditor) recorded() []audit.Event {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]audit.Event(nil), f.events...)
}

// setupManager returns a Manager backed by a real in-memory DB (seeded with one container
// owned by testAgentID) and a fakeHub/fakeAuditor for assertions.
//
//nolint:gocritic // mirrors terminal.New's by-value TerminalConfig so tests pass literals inline
func setupManager(
	t *testing.T,
	cfg config.TerminalConfig,
) (*terminal.Manager, *fakeHub, *fakeAuditor) {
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
		AgentID:       "test-agent",
		TokenHash:     "unused-in-this-test",
		Hostname:      "term-test-host",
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
		AgentID:     sql.NullString{String: "test-agent", Valid: true},
		Name:        "term-test-container",
		ImageRef:    "alpine:3",
		Status:      "running",
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed container: %v", err)
	}

	fh := newFakeHub()
	fa := &fakeAuditor{}

	return terminal.New(queries, fh, fa, cfg), fh, fa
}

func testIdentity() identity.Identity {
	return identity.Identity{Actor: "alice", Role: identity.RoleAdmin, Source: "local_admin"}
}

func enabledCfg() config.TerminalConfig {
	return config.TerminalConfig{
		Enabled:       true,
		DefaultShells: []string{"/bin/bash", "/bin/sh"},
	}
}

func TestManager_Start_Disabled(t *testing.T) {
	t.Parallel()

	mgr, _, _ := setupManager(t, config.TerminalConfig{Enabled: false})

	_, err := mgr.Start(
		context.Background(),
		testIdentity(),
		terminal.StartParams{ContainerID: testContainerID},
	)
	if err == nil {
		t.Fatal("expected error when terminal disabled")
	}
}

func TestManager_Start_ContainerNotFound(t *testing.T) {
	t.Parallel()

	mgr, _, _ := setupManager(t, enabledCfg())

	_, err := mgr.Start(
		context.Background(),
		testIdentity(),
		terminal.StartParams{ContainerID: "does-not-exist"},
	)
	if err == nil {
		t.Fatal("expected error for missing container")
	}
}

func TestManager_Start_NoAgent(t *testing.T) {
	t.Parallel()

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

	err = queries.UpsertContainer(ctx, &db.UpsertContainerParams{
		ContainerID: "cont-no-agent",
		Name:        "no-agent-container",
		ImageRef:    "alpine:3",
		Status:      "running",
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed container: %v", err)
	}

	mgr := terminal.New(queries, newFakeHub(), &fakeAuditor{}, enabledCfg())

	_, err = mgr.Start(ctx, testIdentity(), terminal.StartParams{ContainerID: "cont-no-agent"})
	if err == nil {
		t.Fatal("expected error for container with no owning agent")
	}
}

func TestManager_Start_Success(t *testing.T) {
	t.Parallel()

	mgr, fh, fa := setupManager(t, enabledCfg())

	sess, err := mgr.Start(context.Background(), testIdentity(), terminal.StartParams{
		ContainerID: testContainerID,
		Cols:        80,
		Rows:        24,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	if sess.AgentID != "test-agent" {
		t.Errorf("AgentID = %q, want test-agent", sess.AgentID)
	}

	if !fh.sinkRegistered(sess.ID) {
		t.Error("expected terminal sink to be registered")
	}

	sent := fh.sentEnvelopes()
	if len(sent) != 1 {
		t.Fatalf("sent envelopes = %d, want 1", len(sent))
	}

	if sent[0].Type != wire.TypeActionRequest {
		t.Errorf("envelope type = %q, want %q", sent[0].Type, wire.TypeActionRequest)
	}

	var req wire.ActionRequestPayload

	err = json.Unmarshal(sent[0].Payload, &req)
	if err != nil {
		t.Fatalf("unmarshal action request: %v", err)
	}

	if req.Action != wire.ActionTerminalStart {
		t.Errorf("action = %q, want %q", req.Action, wire.ActionTerminalStart)
	}

	if req.TargetID != testContainerID {
		t.Errorf("target id = %q, want %q", req.TargetID, testContainerID)
	}

	if req.Params["session_id"] != sess.ID {
		t.Errorf("params[session_id] = %q, want %q", req.Params["session_id"], sess.ID)
	}

	var startParams wire.TerminalStartParams

	err = json.Unmarshal([]byte(req.Params["start"]), &startParams)
	if err != nil {
		t.Fatalf("unmarshal start params: %v", err)
	}

	if startParams.Cols != 80 || startParams.Rows != 24 {
		t.Errorf("cols/rows = %d/%d, want 80/24", startParams.Cols, startParams.Rows)
	}

	events := fa.recorded()
	if len(events) != 1 {
		t.Fatalf("audit events = %d, want 1", len(events))
	}

	if events[0].Action != "terminal.start" {
		t.Errorf("audit action = %q, want terminal.start", events[0].Action)
	}

	if strings.Contains(events[0].PrevState, "\n") || strings.Contains(events[0].PrevState, "ls ") {
		t.Errorf("audit PrevState looks like it captured session I/O: %q", events[0].PrevState)
	}

	mgr.Stop(sess.ID, "test done")
}

func TestManager_NaturalEnd_RecordsAuditAndClosesFrames(t *testing.T) {
	t.Parallel()

	mgr, fh, fa := setupManager(t, enabledCfg())

	sess, err := mgr.Start(
		context.Background(),
		testIdentity(),
		terminal.StartParams{ContainerID: testContainerID},
	)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	startedPayload, err := json.Marshal(
		wire.TerminalStartedPayload{SessionID: sess.ID, Shell: "/bin/bash"},
	)
	if err != nil {
		t.Fatalf("marshal started payload: %v", err)
	}

	delivered := fh.deliver(
		t,
		sess.ID,
		&wire.Envelope{Type: wire.TypeTerminalStarted, Payload: startedPayload},
	)
	if !delivered {
		t.Fatal("expected sink to accept terminal.started")
	}

	select {
	case frame := <-sess.Frames:
		if frame.Type != wire.TypeTerminalStarted {
			t.Fatalf("frame type = %q, want %q", frame.Type, wire.TypeTerminalStarted)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for terminal.started frame")
	}

	exitCode := 0

	endPayload, err := json.Marshal(wire.TerminalEndPayload{
		SessionID: sess.ID,
		Reason:    "eof",
		ExitCode:  &exitCode,
	})
	if err != nil {
		t.Fatalf("marshal end payload: %v", err)
	}

	fh.deliver(t, sess.ID, &wire.Envelope{Type: wire.TypeTerminalEnd, Payload: endPayload})

	select {
	case frame := <-sess.Frames:
		if frame.Type != wire.TypeTerminalEnd {
			t.Fatalf("frame type = %q, want %q", frame.Type, wire.TypeTerminalEnd)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for terminal.end frame")
	}

	// Frames must be closed once the session ends.
	select {
	case _, ok := <-sess.Frames:
		if ok {
			t.Fatal("expected Frames to be closed after terminal.end")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for Frames to close")
	}

	if fh.sinkRegistered(sess.ID) {
		t.Error("expected terminal sink to be unregistered after natural end")
	}

	events := fa.recorded()
	if len(events) != 2 {
		t.Fatalf("audit events = %d, want 2 (start + end)", len(events))
	}

	if events[1].Action != "terminal.end" {
		t.Errorf("second audit action = %q, want terminal.end", events[1].Action)
	}

	if !strings.Contains(events[1].PrevState, `"reason":"eof"`) {
		t.Errorf("end audit PrevState = %q, want it to contain reason eof", events[1].PrevState)
	}
}

func TestManager_Stop_ClientDisconnect(t *testing.T) {
	t.Parallel()

	mgr, fh, fa := setupManager(t, enabledCfg())

	sess, err := mgr.Start(
		context.Background(),
		testIdentity(),
		terminal.StartParams{ContainerID: testContainerID},
	)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	mgr.Stop(sess.ID, "client_disconnected")

	// Wait for the pump goroutine to close Frames as a signal that finish() has run.
	select {
	case _, ok := <-sess.Frames:
		if ok {
			t.Fatal("expected no frames after Stop before close")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for Frames to close after Stop")
	}

	sent := fh.sentEnvelopes()
	if len(sent) != 2 {
		t.Fatalf("sent envelopes = %d, want 2 (start + stop)", len(sent))
	}

	var stopReq wire.ActionRequestPayload

	err = json.Unmarshal(sent[1].Payload, &stopReq)
	if err != nil {
		t.Fatalf("unmarshal stop action: %v", err)
	}

	if stopReq.Action != wire.ActionTerminalStop {
		t.Errorf("action = %q, want %q", stopReq.Action, wire.ActionTerminalStop)
	}

	events := fa.recorded()
	if len(events) != 2 {
		t.Fatalf("audit events = %d, want 2", len(events))
	}

	if !strings.Contains(events[1].PrevState, `"reason":"client_disconnected"`) {
		t.Errorf("end audit PrevState = %q, want reason client_disconnected", events[1].PrevState)
	}

	// A second Stop must be a no-op (idempotent finish).
	mgr.Stop(sess.ID, "client_disconnected")

	if len(fa.recorded()) != 2 {
		t.Error("Stop called twice should not double-record the end audit event")
	}
}

func TestManager_Input_SendsWaitFrame(t *testing.T) {
	t.Parallel()

	mgr, fh, _ := setupManager(t, enabledCfg())

	sess, err := mgr.Start(
		context.Background(),
		testIdentity(),
		terminal.StartParams{ContainerID: testContainerID},
	)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	mgr.Input(context.Background(), sess.ID, []byte("ls\n"))

	calls := fh.sendWaitEnvelopes()
	if len(calls) != 1 {
		t.Fatalf("SendWait calls = %d, want 1", len(calls))
	}

	if calls[0].Type != wire.TypeTerminalInput {
		t.Errorf("type = %q, want %q", calls[0].Type, wire.TypeTerminalInput)
	}

	var payload wire.TerminalInputPayload

	err = json.Unmarshal(calls[0].Payload, &payload)
	if err != nil {
		t.Fatalf("unmarshal input payload: %v", err)
	}

	if string(payload.Data) != "ls\n" {
		t.Errorf("data = %q, want %q", payload.Data, "ls\n")
	}

	mgr.Stop(sess.ID, "test done")
}

func TestManager_Resize_SendsWaitFrame(t *testing.T) {
	t.Parallel()

	mgr, fh, _ := setupManager(t, enabledCfg())

	sess, err := mgr.Start(
		context.Background(),
		testIdentity(),
		terminal.StartParams{ContainerID: testContainerID},
	)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	mgr.Resize(context.Background(), sess.ID, 100, 40)

	calls := fh.sendWaitEnvelopes()
	if len(calls) != 1 {
		t.Fatalf("SendWait calls = %d, want 1", len(calls))
	}

	var payload wire.TerminalResizePayload

	err = json.Unmarshal(calls[0].Payload, &payload)
	if err != nil {
		t.Fatalf("unmarshal resize payload: %v", err)
	}

	if payload.Cols != 100 || payload.Rows != 40 {
		t.Errorf("cols/rows = %d/%d, want 100/40", payload.Cols, payload.Rows)
	}

	mgr.Stop(sess.ID, "test done")
}

func TestManager_InputResize_UnknownSessionIsNoOp(t *testing.T) {
	t.Parallel()

	mgr, fh, _ := setupManager(t, enabledCfg())

	mgr.Input(context.Background(), "unknown-session", []byte("data"))
	mgr.Resize(context.Background(), "unknown-session", 80, 24)

	if len(fh.sendWaitEnvelopes()) != 0 {
		t.Error("expected no SendWait calls for unknown session")
	}
}

func TestManager_LifetimeExceeded(t *testing.T) {
	t.Parallel()

	cfg := enabledCfg()
	cfg.MaxSessionLifetime = 20 * time.Millisecond

	mgr, fh, fa := setupManager(t, cfg)

	sess, err := mgr.Start(
		context.Background(),
		testIdentity(),
		terminal.StartParams{ContainerID: testContainerID},
	)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	var gotEnd bool

	for frame := range sess.Frames {
		if frame.Type != wire.TypeTerminalEnd {
			continue
		}

		var payload wire.TerminalEndPayload

		unmarshalErr := json.Unmarshal(frame.Payload, &payload)
		if unmarshalErr != nil {
			t.Fatalf("unmarshal end payload: %v", unmarshalErr)
		}

		if payload.Reason != "lifetime_exceeded" {
			t.Errorf("reason = %q, want lifetime_exceeded", payload.Reason)
		}

		gotEnd = true
	}

	if !gotEnd {
		t.Fatal("expected a terminal.end frame with reason lifetime_exceeded")
	}

	events := fa.recorded()
	if len(events) != 2 {
		t.Fatalf("audit events = %d, want 2", len(events))
	}

	if !strings.Contains(events[1].PrevState, `"reason":"lifetime_exceeded"`) {
		t.Errorf("end audit PrevState = %q, want reason lifetime_exceeded", events[1].PrevState)
	}

	sent := fh.sentEnvelopes()
	if len(sent) != 2 {
		t.Fatalf("sent envelopes = %d, want 2 (start + stop)", len(sent))
	}
}

// TestManager_AgentDisconnect_EndsSession covers the hub.go fix: agent-disconnect
// notification travels over a dedicated channel (closed, never sent-to) rather than the
// buffered data channel, so it can never be dropped for lack of buffer room.
func TestManager_AgentDisconnect_EndsSession(t *testing.T) {
	t.Parallel()

	mgr, fh, fa := setupManager(t, enabledCfg())

	sess, err := mgr.Start(
		context.Background(),
		testIdentity(),
		terminal.StartParams{ContainerID: testContainerID},
	)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	if !fh.disconnectAgent(sess.ID) {
		t.Fatal("expected a disconnect channel to be registered for the session")
	}

	select {
	case frame := <-sess.Frames:
		if frame.Type != wire.TypeTerminalEnd {
			t.Fatalf("frame type = %q, want %q", frame.Type, wire.TypeTerminalEnd)
		}

		var payload wire.TerminalEndPayload

		unmarshalErr := json.Unmarshal(frame.Payload, &payload)
		if unmarshalErr != nil {
			t.Fatalf("unmarshal end payload: %v", unmarshalErr)
		}

		if payload.Reason != "agent_disconnected" {
			t.Errorf("reason = %q, want agent_disconnected", payload.Reason)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for terminal.end frame after agent disconnect")
	}

	select {
	case _, ok := <-sess.Frames:
		if ok {
			t.Fatal("expected Frames to be closed after agent disconnect")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for Frames to close")
	}

	if fh.sinkRegistered(sess.ID) {
		t.Error("expected terminal sink to be unregistered after agent disconnect")
	}

	events := fa.recorded()
	if len(events) != 2 {
		t.Fatalf("audit events = %d, want 2", len(events))
	}

	if !strings.Contains(events[1].PrevState, `"reason":"agent_disconnected"`) {
		t.Errorf("end audit PrevState = %q, want reason agent_disconnected", events[1].PrevState)
	}
}

// TestManager_Start_SendFailureAudit covers the mutating-action checklist requirement that a
// dispatch bypassing the dispatcher package must audit failure, not just success.
func TestManager_Start_SendFailureAudit(t *testing.T) {
	t.Parallel()

	mgr, fh, fa := setupManager(t, enabledCfg())

	fh.sendErr = errFakeSendFailure

	_, err := mgr.Start(
		context.Background(),
		testIdentity(),
		terminal.StartParams{ContainerID: testContainerID},
	)
	if err == nil {
		t.Fatal("expected Start to fail when hub.Send fails")
	}

	events := fa.recorded()
	if len(events) != 1 {
		t.Fatalf("audit events = %d, want 1", len(events))
	}

	if events[0].Action != "terminal.start" {
		t.Errorf("audit action = %q, want terminal.start", events[0].Action)
	}

	if events[0].Result != audit.ResultFailure {
		t.Errorf("audit result = %q, want failure", events[0].Result)
	}

	if events[0].ErrorDetails == "" {
		t.Error("expected ErrorDetails to be populated on failure")
	}
}
