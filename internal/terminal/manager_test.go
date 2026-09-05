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

const (
	testAgentID     = "test-agent"
	testContainerID = "cont-term-test"
)

var errFakeSendFailure = errors.New("agent not connected")

var errFakeAuditFailure = errors.New("audit write failed")

// fakeHub is an in-memory stand-in for *hub.Hub covering the subset Manager uses, so lifecycle
// tests do not need a real agent WebSocket connection.
type fakeHub struct {
	mu            sync.Mutex
	sinks         map[string]chan wire.Envelope
	sinkAgent     map[string]string
	disconnects   map[string]chan struct{}
	overflows     map[string]chan struct{}
	sent          []wire.Envelope
	sendWaitCalls []wire.Envelope
	sendErr       error

	// sendWaitBlock, when non-nil, holds every SendWait until it is closed — the agent socket
	// being slow rather than broken.
	sendWaitBlock chan struct{}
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

// SendWait honors its context, which is what the outbound serializer relies on to cancel an
// in-flight send when the attachment that produced it is replaced.
func (f *fakeHub) SendWait(ctx context.Context, _ string, env *wire.Envelope) error {
	f.mu.Lock()
	block := f.sendWaitBlock
	f.mu.Unlock()

	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return ctx.Err() //nolint:wrapcheck // a fake reproducing the hub's own context error
		}
	}

	if ctx.Err() != nil {
		return ctx.Err() //nolint:wrapcheck // a fake reproducing the hub's own context error
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.sendWaitCalls = append(f.sendWaitCalls, *env)

	return nil
}

// disconnectAgent simulates the owning agent's WebSocket session ending, mirroring
// hub.cleanupAgentTerminalSessions: close the disconnect channel without touching the data
// channel.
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

// overflowSink simulates the hub dropping a frame because the session's sink was full.
func (f *fakeHub) overflowSink(sessionID string) bool {
	f.mu.Lock()
	overflow, ok := f.overflows[sessionID]
	f.mu.Unlock()

	if !ok {
		return false
	}

	close(overflow)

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

// deliver simulates the agent side sending env for sessionID.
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

// fakeAuditor records events and can be told to fail or to be slow, which is how the audit
// contract — synchronous and fail-closed for user-driven records, never blocking for the rest —
// is exercised.
type fakeAuditor struct {
	mu       sync.Mutex
	events   []audit.Event
	failOn   map[string]int
	delay    time.Duration
	delayFor string
}

func newFakeAuditor() *fakeAuditor {
	return &fakeAuditor{failOn: make(map[string]int)}
}

func (f *fakeAuditor) Record(ctx context.Context, evt *audit.Event) error {
	f.mu.Lock()
	remaining := f.failOn[evt.Action]

	if remaining > 0 {
		f.failOn[evt.Action] = remaining - 1
	}

	delay := time.Duration(0)
	if f.delayFor == evt.Action {
		delay = f.delay
	}

	f.mu.Unlock()

	if remaining > 0 {
		return errFakeAuditFailure
	}

	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return ctx.Err() //nolint:wrapcheck // a fake reproducing a real auditor's context error
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.events = append(f.events, *evt)

	return nil
}

// failNext makes the next n writes of action fail.
func (f *fakeAuditor) failNext(action string, times int) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.failOn[action] = times
}

func (f *fakeAuditor) sleepOn(action string, delay time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.delayFor = action
	f.delay = delay
}

func (f *fakeAuditor) recorded() []audit.Event {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]audit.Event(nil), f.events...)
}

func (f *fakeAuditor) actions() []string {
	events := f.recorded()
	out := make([]string, 0, len(events))

	for i := range events {
		out = append(out, events[i].Action)
	}

	return out
}

func (f *fakeAuditor) countOf(action string) int {
	count := 0

	for _, got := range f.actions() {
		if got == action {
			count++
		}
	}

	return count
}

func (f *fakeAuditor) lastOf(action string) (audit.Event, bool) {
	events := f.recorded()

	// Indexed rather than ranged: the events are wide enough that copying each one on the way
	// past shows up in the linters, and the newest match is the one that matters.
	for i := range events {
		idx := len(events) - 1 - i
		if events[idx].Action == action {
			return events[idx], true
		}
	}

	return audit.Event{}, false
}

var (
	aliceIdent = identity.Identity{
		Actor: "alice", Role: identity.RoleAdmin, Source: "local_admin",
	}
	bobIdent = identity.Identity{
		Actor: "bob", Role: identity.RoleAdmin, Source: "local_admin",
	}
	// aliceViaToken is the same actor from a different source: ownership is the pair, so this is
	// a different owner.
	aliceViaToken = identity.Identity{
		Actor: "alice", Role: identity.RoleAdmin, Source: "api_token",
	}
)

func enabledCfg() config.TerminalConfig {
	return config.TerminalConfig{
		Enabled:             true,
		DefaultShells:       []string{"/bin/bash", "/bin/sh"},
		MaxSessions:         32,
		MaxSessionsPerOwner: 8,
		MaxSessionsPerAgent: 8,
	}
}

// setupManager returns a Manager backed by a real in-memory DB (seeded with containers owned by
// testAgentID) and a fakeHub/fakeAuditor for assertions.
//
//nolint:gocritic // mirrors terminal.New's by-value TerminalConfig so tests pass literals inline
func setupManager(
	t *testing.T,
	cfg config.TerminalConfig,
	extraContainers ...string,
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
		AgentID:       testAgentID,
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

	for _, containerID := range append([]string{testContainerID}, extraContainers...) {
		err = queries.UpsertContainer(ctx, &db.UpsertContainerParams{
			ContainerID: containerID,
			AgentID:     sql.NullString{String: testAgentID, Valid: true},
			Name:        containerID + "-name",
			ImageRef:    "alpine:3",
			Status:      "running",
			CollectedAt: time.Now().UTC().Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("seed container %q: %v", containerID, err)
		}
	}

	fake := newFakeHub()
	auditor := newFakeAuditor()
	mgr := terminal.New(queries, fake, auditor, nil, cfg)

	t.Cleanup(func() { _ = mgr.Close(context.Background()) })

	return mgr, fake, auditor
}

// ---- frame helpers ----

// awaitFrame polls until a frame arrives or the deadline passes. It acknowledges output the way a
// healthy writer would, so slow-client detection only fires in the tests that want it.
func awaitFrame(t *testing.T, att *terminal.Attachment, timeout time.Duration) terminal.Frame {
	t.Helper()

	frame, ok := pollFrame(att, timeout)
	if !ok {
		t.Fatal("timeout waiting for a session frame")
	}

	return frame
}

func pollFrame(att *terminal.Attachment, timeout time.Duration) (frame terminal.Frame, ok bool) {
	deadline := time.After(timeout)

	for {
		polled, gotOne := att.Poll()
		if gotOne {
			if polled.Kind == terminal.FrameOutput {
				att.Ack(polled.Offset)
			}

			return polled, true
		}

		select {
		case <-att.Notify:
		case <-deadline:
			return terminal.Frame{}, false
		}
	}
}

// awaitKind drains frames until one of the wanted kind arrives, collecting the output it passes.
func awaitKind(t *testing.T, att *terminal.Attachment) (frame terminal.Frame, output string) {
	t.Helper()

	const timeout = 3 * time.Second

	kind := terminal.FrameExit
	deadline := time.Now().Add(timeout)

	var collected strings.Builder

	for time.Now().Before(deadline) {
		frame, ok := pollFrame(att, time.Until(deadline))
		if !ok {
			break
		}

		if frame.Kind == terminal.FrameOutput {
			collected.Write(frame.Data)
		}

		if frame.Kind == kind {
			return frame, collected.String()
		}
	}

	t.Fatalf("timeout waiting for a %q frame", kind)

	return terminal.Frame{}, ""
}

func startSession(
	t *testing.T,
	mgr *terminal.Manager,
	ident identity.Identity,
	containerID string,
) *terminal.Attachment {
	t.Helper()

	att, err := mgr.Start(context.Background(), ident, terminal.StartParams{
		ContainerID: containerID,
		Cols:        80,
		Rows:        24,
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}

	return att
}

// startAndAwaitStarted starts a session and plays the agent's terminal.started back, leaving the
// session attached and running — the state most tests want to begin from.
func startAndAwaitStarted(
	t *testing.T,
	mgr *terminal.Manager,
	fake *fakeHub,
	ident identity.Identity,
) *terminal.Attachment {
	t.Helper()

	att := startSession(t, mgr, ident, testContainerID)

	if !fake.deliver(t, att.SessionID, startedEnv(att.SessionID, "/bin/bash")) {
		t.Fatal("no sink registered for the new session")
	}

	frame := awaitFrame(t, att, 3*time.Second)
	if frame.Kind != terminal.FrameStarted {
		t.Fatalf("first frame kind = %q, want %q", frame.Kind, terminal.FrameStarted)
	}

	return att
}

func startedEnv(sessionID, shell string) *wire.Envelope {
	return envelopeOf(wire.TypeTerminalStarted, wire.TerminalStartedPayload{
		SessionID: sessionID,
		Shell:     shell,
	})
}

func outputEnv(sessionID string, data []byte) *wire.Envelope {
	return envelopeOf(wire.TypeTerminalOutput, wire.TerminalOutputPayload{
		SessionID: sessionID,
		Data:      data,
	})
}

func classifiedEndEnv(
	sessionID, reason string,
	code wire.ErrorCode,
	message string,
) *wire.Envelope {
	return envelopeOf(wire.TypeTerminalEnd, wire.TerminalEndPayload{
		SessionID: sessionID,
		Reason:    reason,
		Code:      code,
		Message:   message,
	})
}

func endEnv(sessionID, reason string, exitCode *int) *wire.Envelope {
	return envelopeOf(wire.TypeTerminalEnd, wire.TerminalEndPayload{
		SessionID: sessionID,
		Reason:    reason,
		ExitCode:  exitCode,
	})
}

func envelopeOf(msgType wire.MessageType, payload any) *wire.Envelope {
	data, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}

	return &wire.Envelope{Type: msgType, Payload: data}
}

func detailsOf(t *testing.T, evt *audit.Event) map[string]any {
	t.Helper()

	out := map[string]any{}

	err := json.Unmarshal([]byte(evt.PrevState), &out)
	if err != nil {
		t.Fatalf("unmarshal audit details %q: %v", evt.PrevState, err)
	}

	return out
}

// ---- start ----

// TestStart_AuditsAcceptanceBeforeDispatch pins decision 10 at its most consequential point: the
// terminal.start record is written before anything reaches the agent, so a session the controller
// accepted can never be invisible in the audit trail.
func TestStart_AuditsAcceptanceBeforeDispatch(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	auditor.sleepOn("terminal.start", 100*time.Millisecond)

	done := make(chan struct{})

	go func() {
		defer close(done)

		_, _ = mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
			ContainerID: testContainerID,
		})
	}()

	// While the audit write is in flight, nothing has been dispatched.
	time.Sleep(40 * time.Millisecond)

	if len(fake.sentEnvelopes()) != 0 {
		t.Error("terminal.start reached the agent before its audit record was written")
	}

	<-done

	if auditor.countOf("terminal.start") != 1 {
		t.Errorf("terminal.start records = %d, want 1", auditor.countOf("terminal.start"))
	}

	if len(fake.sentEnvelopes()) != 1 {
		t.Errorf("dispatched envelopes = %d, want 1", len(fake.sentEnvelopes()))
	}
}

// TestStart_AuditFailureDispatchesNothing is the fail-closed half: no record, no session.
func TestStart_AuditFailureDispatchesNothing(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	auditor.failNext("terminal.start", 1)

	_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
		ContainerID: testContainerID,
	})
	if err == nil {
		t.Fatal("Start succeeded despite a failing audit write")
	}

	if len(fake.sentEnvelopes()) != 0 {
		t.Error("a start was dispatched despite its audit record failing")
	}

	if len(mgr.Sessions(context.Background())) != 0 {
		t.Error("a session survived a failed start audit")
	}

	// The reservation must have been given back, or the next start would be refused.
	_ = startSession(t, mgr, aliceIdent, testContainerID)
}

// TestStart_SendFailureRecordsStartAndEnd covers a dispatch that the hub refuses: the acceptance
// was already recorded, so the session has to be closed out with an end record rather than
// vanishing.
func TestStart_SendFailureRecordsStartAndEnd(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	fake.mu.Lock()
	fake.sendErr = errFakeSendFailure
	fake.mu.Unlock()

	_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
		ContainerID: testContainerID,
	})
	if err == nil {
		t.Fatal("Start succeeded despite a hub send failure")
	}

	closeErr := mgr.Close(context.Background())
	if closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}

	if auditor.countOf("terminal.start") != 1 || auditor.countOf("terminal.end") != 1 {
		t.Fatalf("audit actions = %v, want one start and one end", auditor.actions())
	}

	end, _ := auditor.lastOf("terminal.end")
	if reason, _ := detailsOf(t, &end)["reason"].(string); reason != "start_failed" {
		t.Errorf("end reason = %q, want start_failed", reason)
	}
}

// TestStart_UnknownContainerIsNotAudited keeps the existing convention: pre-dispatch validation
// failures are 404-shaped and are not audited.
func TestStart_UnknownContainerIsNotAudited(t *testing.T) {
	t.Parallel()

	mgr, _, auditor := setupManager(t, enabledCfg())

	_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
		ContainerID: "no-such-container",
	})
	if !errors.Is(err, terminal.ErrContainerNotFound) {
		t.Fatalf("Start error = %v, want ErrContainerNotFound", err)
	}

	if len(auditor.actions()) != 0 {
		t.Errorf("audit actions = %v, want none", auditor.actions())
	}
}

func TestStart_DisabledIsRefused(t *testing.T) {
	t.Parallel()

	mgr, _, _ := setupManager(t, config.TerminalConfig{Enabled: false})

	_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
		ContainerID: testContainerID,
	})
	if !errors.Is(err, terminal.ErrDisabled) {
		t.Fatalf("Start error = %v, want ErrDisabled", err)
	}
}

// ---- ordering ----

// TestOrdering_StartedPrecedesOutput pins the first rule of the frame order: whatever the agent
// sends, the browser sees started before any output, so it never renders bytes for a session it
// has not been told about.
func TestOrdering_StartedPrecedesOutput(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startSession(t, mgr, aliceIdent, testContainerID)

	fake.deliver(t, att.SessionID, startedEnv(att.SessionID, "/bin/bash"))
	fake.deliver(t, att.SessionID, outputEnv(att.SessionID, []byte("hello")))

	first := awaitFrame(t, att, 3*time.Second)
	if first.Kind != terminal.FrameStarted {
		t.Fatalf("first frame kind = %q, want started", first.Kind)
	}

	second := awaitFrame(t, att, 3*time.Second)
	if second.Kind != terminal.FrameOutput || string(second.Data) != "hello" {
		t.Fatalf("second frame = %+v, want stdout hello", second)
	}
}

// TestOrdering_ExitMayBeTheOnlyFrame covers a session that dies before it ever started: there is no
// started frame to put in front of the ending frame, and the browser still has to learn what
// happened.
func TestOrdering_ExitMayBeTheOnlyFrame(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startSession(t, mgr, aliceIdent, testContainerID)

	fake.deliver(t, att.SessionID, endEnv(att.SessionID, "eof", nil))

	frame := awaitFrame(t, att, 3*time.Second)
	if frame.Kind != terminal.FrameExit {
		t.Fatalf("frame kind = %q, want exit", frame.Kind)
	}

	if frame.Reason != "eof" {
		t.Errorf("reason = %q, want eof", frame.Reason)
	}
}

// TestOrdering_ClassifiedFailureIsAnErrorFrame pins that a failure the agent classified keeps its
// code: shell_not_found means nothing ran, so it is an error rather than an exit the browser would
// render as a session that finished.
func TestOrdering_ClassifiedFailureIsAnErrorFrame(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startSession(t, mgr, aliceIdent, testContainerID)

	fake.deliver(t, att.SessionID, classifiedEndEnv(
		att.SessionID,
		"shell_not_found",
		wire.ErrorCodeShellNotFound,
		"no shell found",
	))

	frame := awaitFrame(t, att, 3*time.Second)
	if frame.Kind != terminal.FrameError {
		t.Fatalf("frame kind = %q, want error", frame.Kind)
	}

	if frame.Code != string(wire.ErrorCodeShellNotFound) {
		t.Errorf("code = %q, want %q", frame.Code, wire.ErrorCodeShellNotFound)
	}
}

// TestOrdering_NormalEndDrainsThroughEndOffset pins that a normal end is graceful: every byte the
// agent sent before the end reaches the browser, and only then the exit. Abort is not closed —
// nothing is torn out from under the writer.
func TestOrdering_NormalEndDrainsThroughEndOffset(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	fake.deliver(t, att.SessionID, outputEnv(att.SessionID, []byte("before-")))
	fake.deliver(t, att.SessionID, outputEnv(att.SessionID, []byte("the-end")))
	fake.deliver(t, att.SessionID, endEnv(att.SessionID, "eof", nil))

	exit, collected := awaitKind(t, att)
	if collected != "before-the-end" {
		t.Errorf("collected output = %q, want %q", collected, "before-the-end")
	}

	if exit.Reason != "eof" {
		t.Errorf("exit reason = %q, want eof", exit.Reason)
	}

	select {
	case <-att.Abort:
		t.Error("Abort was closed on a normal end")
	default:
	}
}

// ---- detach and resume ----

// TestDetach_KeepsSessionAliveAndAudits is the behavior change this whole feature is about:
// closing the browser tab detaches, and the session goes on running.
func TestDetach_KeepsSessionAliveAndAudits(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	mgr.Detach(att.SessionID, att.ID, "client_disconnected")

	select {
	case <-att.Abort:
	case <-time.After(3 * time.Second):
		t.Fatal("Abort was not closed on detach")
	}

	sessions := mgr.Sessions(context.Background())
	if len(sessions) != 1 || sessions[0].State != "detached" {
		t.Fatalf("sessions = %+v, want one detached session", sessions)
	}

	if !fake.sinkRegistered(att.SessionID) {
		t.Error("the hub sink was unregistered by a detach")
	}

	waitForAudit(t, auditor, "terminal.detach", 1)

	detach, _ := auditor.lastOf("terminal.detach")
	if reason, _ := detailsOf(t, &detach)["reason"].(string); reason != "client_disconnected" {
		t.Errorf("detach reason = %q, want client_disconnected", reason)
	}
}

// TestDetach_BeforeStartedEndsSession keeps the v0.3 behavior for the one case where resuming
// makes no sense: nobody can resume a session that never started.
func TestDetach_BeforeStartedEndsSession(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	att := startSession(t, mgr, aliceIdent, testContainerID)

	mgr.Detach(att.SessionID, att.ID, "client_disconnected")

	// The exec may already be running on the node, so the agent has to be asked to detach.
	// Forgetting the session without asking would orphan it.
	waitForStopEnvelope(t, fake)

	fake.deliver(t, att.SessionID, endEnv(att.SessionID, "stopped", nil))

	waitForNoSessions(t, mgr)

	closeErr := mgr.Close(context.Background())
	if closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}

	end, ok := auditor.lastOf("terminal.end")
	if !ok {
		t.Fatalf("audit actions = %v, want a terminal.end", auditor.actions())
	}

	details := detailsOf(t, &end)
	if reason, _ := details["reason"].(string); reason != "client_disconnected" {
		t.Errorf("end reason = %q, want client_disconnected", reason)
	}

	if stopped, _ := details["agentReportedStopped"].(bool); !stopped {
		t.Error("agentReportedStopped not recorded after the agent confirmed the stop")
	}
}

// TestDetach_StaleAttachmentIsNoop covers the deferred cleanup of a connection that has already
// been replaced: it must not detach whoever is attached now.
func TestDetach_StaleAttachmentIsNoop(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	mgr.Detach(first.SessionID, first.ID, "slow_client")

	second, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	// The first connection's deferred cleanup finally runs, naming an attachment that is gone.
	mgr.Detach(first.SessionID, first.ID, "client_disconnected")

	sessions := mgr.Sessions(context.Background())
	if len(sessions) != 1 || sessions[0].State != "attached" {
		t.Fatalf("sessions = %+v, want one attached session", sessions)
	}

	select {
	case <-second.Abort:
		t.Error("the current attachment was aborted by a stale detach")
	default:
	}
}

// TestAttach_ReplaysBufferedOutput is what "resumable" means: output that arrived while nobody was
// looking is still there when someone comes back.
func TestAttach_ReplaysBufferedOutput(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	mgr.Detach(first.SessionID, first.ID, "client_disconnected")

	fake.deliver(t, first.SessionID, outputEnv(first.SessionID, []byte("while-detached")))

	second, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	attached := awaitFrame(t, second, 3*time.Second)
	if attached.Kind != terminal.FrameAttached {
		t.Fatalf("first frame kind = %q, want attached", attached.Kind)
	}

	if attached.ReplayTruncated {
		t.Error("replayTruncated set for a session well under the buffer size")
	}

	output := awaitFrame(t, second, 3*time.Second)
	if string(output.Data) != "while-detached" {
		t.Errorf("replayed output = %q, want %q", output.Data, "while-detached")
	}
}

// TestAttach_NudgesResizeTwice pins the redraw nudge: a full-screen program only repaints when the
// size changes, and after a re-attach the size is the size it already had.
func TestAttach_NudgesResizeTwice(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)
	mgr.Detach(first.SessionID, first.ID, "client_disconnected")

	_, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Cols:      100,
		Rows:      40,
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	rows := waitForResizeRows(t, fake, 2)
	if rows[0] != 41 || rows[1] != 40 {
		t.Errorf("resize rows = %v, want [41 40]", rows)
	}
}

// TestAttach_StartingIsRefused: there is nothing to attach to until the agent reports the shell.
func TestAttach_StartingIsRefused(t *testing.T) {
	t.Parallel()

	mgr, _, _ := setupManager(t, enabledCfg())

	att := startSession(t, mgr, aliceIdent, testContainerID)

	_, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: att.SessionID,
	})
	if !errors.Is(err, terminal.ErrSessionStarting) {
		t.Fatalf("Attach error = %v, want ErrSessionStarting", err)
	}
}

// TestAttach_OwnershipIsTheIdentityPair pins that ownership is (source, actor): a different actor
// is refused, and so is the same actor arriving through a different authentication source.
func TestAttach_OwnershipIsTheIdentityPair(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)
	mgr.Detach(att.SessionID, att.ID, "client_disconnected")

	for _, ident := range []identity.Identity{bobIdent, aliceViaToken} {
		_, err := mgr.Attach(context.Background(), ident, terminal.AttachParams{
			SessionID: att.SessionID,
		})
		if !errors.Is(err, terminal.ErrNotOwner) {
			t.Errorf("Attach as %s/%s error = %v, want ErrNotOwner", ident.Source, ident.Actor, err)
		}
	}
}

// TestAttach_LiveAttachmentNeedsTakeover is the fencing rule: a live attachment is never displaced
// by a stranger, only by the client that holds it or by an explicit takeover. Without it, two tabs
// would replace each other forever.
func TestAttach_LiveAttachmentNeedsTakeover(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	_, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
	})
	if !errors.Is(err, terminal.ErrAlreadyAttached) {
		t.Fatalf("Attach error = %v, want ErrAlreadyAttached", err)
	}

	// The same client reconnecting names what it held: admitted, and recorded as sameClient.
	same, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID:            first.SessionID,
		PreviousAttachmentID: first.ID,
		Cols:                 80,
		Rows:                 24,
	})
	if err != nil {
		t.Fatalf("same-client Attach: %v", err)
	}

	attachEvt, _ := auditor.lastOf("terminal.attach")
	if same, _ := detailsOf(t, &attachEvt)["sameClient"].(bool); !same {
		t.Error("sameClient not recorded for a reconnect naming its own attachment")
	}

	// A different connection has to claim it explicitly.
	_, err = mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
	})
	if !errors.Is(err, terminal.ErrAlreadyAttached) {
		t.Fatalf("Attach error = %v, want ErrAlreadyAttached", err)
	}

	third, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Takeover:  true,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("takeover Attach: %v", err)
	}

	if third.ID == same.ID {
		t.Error("takeover reused the displaced attachment's ID")
	}

	attachEvt, _ = auditor.lastOf("terminal.attach")
	if superseded, _ := detailsOf(t, &attachEvt)["superseded"].(bool); !superseded {
		t.Error("superseded not recorded for a takeover")
	}

	// The displaced connection is told why, and no detach record is written for a replacement.
	exit, _ := awaitKind(t, same)
	if exit.Reason != "superseded" {
		t.Errorf("displaced attachment exit reason = %q, want superseded", exit.Reason)
	}

	if auditor.countOf("terminal.detach") != 0 {
		t.Errorf("terminal.detach records = %d, want 0 for replacements",
			auditor.countOf("terminal.detach"))
	}
}

// TestAttach_AfterAnOrdinaryDropIsAdmitted is the resume path itself: a browser that lost its
// socket comes back naming the attachment it held, and is attached.
//
// Remembering an ordinary drop as an abort would answer this — every reconnect the frontend
// makes — with "your attachment was aborted" instead, and no session could ever be resumed.
func TestAttach_AfterAnOrdinaryDropIsAdmitted(t *testing.T) {
	t.Parallel()

	for _, reason := range []string{"client_disconnected", "read_deadline"} {
		t.Run(reason, func(t *testing.T) {
			t.Parallel()

			mgr, fake, _ := setupManager(t, enabledCfg())

			first := startAndAwaitStarted(t, mgr, fake, aliceIdent)
			mgr.Detach(first.SessionID, first.ID, reason)

			second, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
				SessionID:            first.SessionID,
				PreviousAttachmentID: first.ID,
				Cols:                 80,
				Rows:                 24,
			})
			if err != nil {
				t.Fatalf("Attach after %s: %v", reason, err)
			}

			if second.ID == first.ID {
				t.Error("the reconnect reused the dropped attachment's ID")
			}
		})
	}
}

// TestAttach_PreviousAbortedReportsWhy covers the client that comes back with the ID that was
// taken from it: it learns it was superseded, rather than a generic conflict it cannot act on.
func TestAttach_PreviousAbortedReportsWhy(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	_, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Takeover:  true,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("takeover Attach: %v", err)
	}

	_, err = mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID:            first.SessionID,
		PreviousAttachmentID: first.ID,
	})

	var aborted *terminal.PreviousAbortedError
	if !errors.As(err, &aborted) {
		t.Fatalf("Attach error = %v, want PreviousAbortedError", err)
	}

	if aborted.Reason != "superseded" {
		t.Errorf("abort reason = %q, want superseded", aborted.Reason)
	}
}

// TestAttach_AuditFailureLeavesTheOldAttachment is the two-phase attach's whole point: the
// replacement only becomes real once the record is written.
func TestAttach_AuditFailureLeavesTheOldAttachment(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	auditor.failNext("terminal.attach", 1)

	_, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Takeover:  true,
	})
	if err == nil {
		t.Fatal("Attach succeeded despite a failing audit write")
	}

	select {
	case <-first.Abort:
		t.Error("the existing attachment was aborted by a failed attach")
	default:
	}

	// The pending marker must have been released, or the next attach would see ErrAlreadyAttached
	// forever.
	_, err = mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Takeover:  true,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("Attach after a released reservation: %v", err)
	}
}

// TestInput_StaleAttachmentIsRefused pins that a replaced connection cannot keep typing into the
// session it lost.
func TestInput_StaleAttachmentIsRefused(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	_, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Takeover:  true,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	inputErr := mgr.Input(context.Background(), first.SessionID, first.ID, []byte("ls"))
	if !errors.Is(inputErr, terminal.ErrStaleAttachment) {
		t.Errorf("Input error = %v, want ErrStaleAttachment", inputErr)
	}

	resizeErr := mgr.Resize(context.Background(), first.SessionID, first.ID, 100, 40)
	if !errors.Is(resizeErr, terminal.ErrStaleAttachment) {
		t.Errorf("Resize error = %v, want ErrStaleAttachment", resizeErr)
	}
}

// TestInput_OutboundQueueFullIsReported covers a saturated agent socket: the chunk is refused
// rather than absorbed, so the browser can say the input was dropped.
func TestInput_OutboundQueueFullIsReported(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	fake.mu.Lock()
	fake.sendWaitBlock = make(chan struct{})
	fake.mu.Unlock()

	t.Cleanup(func() {
		fake.mu.Lock()
		close(fake.sendWaitBlock)
		fake.mu.Unlock()
	})

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	// 256 queued plus the one the sender is holding; the next has nowhere to go.
	var lastErr error

	for range 300 {
		lastErr = mgr.Input(context.Background(), att.SessionID, att.ID, []byte("x"))
		if lastErr != nil {
			break
		}
	}

	if !errors.Is(lastErr, terminal.ErrOutboundFull) {
		t.Fatalf("Input error = %v, want ErrOutboundFull", lastErr)
	}
}

// ---- end ----

// TestEnd_AgentStoppedIsRecordedHonestly pins the audit contract for a requested end: the reason
// is the one the operator asked for, and agentReportedStopped says whether the agent confirmed —
// never that the process exited, which the controller cannot observe.
func TestEnd_AgentStoppedIsRecordedHonestly(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	err := mgr.End(context.Background(), aliceIdent, att.SessionID)
	if err != nil {
		t.Fatalf("End: %v", err)
	}

	exit, _ := awaitKind(t, att)
	if exit.Reason != "ended_by_operator" {
		t.Errorf("exit reason = %q, want ended_by_operator", exit.Reason)
	}

	fake.deliver(t, att.SessionID, endEnv(att.SessionID, "stopped", nil))

	waitForNoSessions(t, mgr)

	closeErr := mgr.Close(context.Background())
	if closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}

	end, _ := auditor.lastOf("terminal.end")
	details := detailsOf(t, &end)

	if reason, _ := details["reason"].(string); reason != "ended_by_operator" {
		t.Errorf("end reason = %q, want ended_by_operator", reason)
	}

	if stopped, _ := details["agentReportedStopped"].(bool); !stopped {
		t.Error("agentReportedStopped not recorded after the agent confirmed")
	}
}

// TestEnd_StopIsEnqueuedAheadOfTypedInput pins that the stop jumps the queue: what is ahead of it
// is typing for a session that is over.
func TestEnd_StopIsEnqueuedAheadOfTypedInput(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	fake.mu.Lock()
	fake.sendWaitBlock = make(chan struct{})
	fake.mu.Unlock()

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	for range 5 {
		_ = mgr.Input(context.Background(), att.SessionID, att.ID, []byte("x"))
	}

	err := mgr.End(context.Background(), aliceIdent, att.SessionID)
	if err != nil {
		t.Fatalf("End: %v", err)
	}

	fake.mu.Lock()
	close(fake.sendWaitBlock)
	fake.sendWaitBlock = nil
	fake.mu.Unlock()

	// One chunk was already in the sender's hands when the stop was enqueued, and nothing can
	// recall it. Everything still in the queue, though, must come after the stop.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		envelopes := fake.sendWaitEnvelopes()

		stopAt := -1

		for i := range envelopes {
			if isStopEnvelope(t, &envelopes[i]) {
				stopAt = i

				break
			}
		}

		if stopAt < 0 {
			time.Sleep(10 * time.Millisecond)

			continue
		}

		if stopAt > 1 {
			t.Errorf(
				"stop reached the agent at index %d, want at most one in-flight input ahead of it",
				stopAt,
			)
		}

		return
	}

	t.Fatal("the stop never reached the agent after the send was released")
}

// TestEnd_SecondEndIsRefused: a session already ending cannot be ended again.
func TestEnd_SecondEndIsRefused(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	endErr := mgr.End(context.Background(), aliceIdent, att.SessionID)
	if endErr != nil {
		t.Fatalf("End: %v", endErr)
	}

	err := mgr.End(context.Background(), aliceIdent, att.SessionID)
	if !errors.Is(err, terminal.ErrSessionEnding) && !errors.Is(err, terminal.ErrSessionNotFound) {
		t.Errorf("second End error = %v, want ErrSessionEnding or ErrSessionNotFound", err)
	}
}

// TestEnd_AgentDisconnectEndsSession: a detached session's PTY lives on its node, so losing the
// node loses the session. Resuming would be a lie.
func TestEnd_AgentDisconnectEndsSession(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	if !fake.disconnectAgent(att.SessionID) {
		t.Fatal("no sink registered for the session")
	}

	exit, _ := awaitKind(t, att)
	if exit.Reason != "agent_disconnected" {
		t.Errorf("exit reason = %q, want agent_disconnected", exit.Reason)
	}

	waitForNoSessions(t, mgr)

	closeErr := mgr.Close(context.Background())
	if closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}

	end, _ := auditor.lastOf("terminal.end")
	if reason, _ := detailsOf(t, &end)["reason"].(string); reason != "agent_disconnected" {
		t.Errorf("end reason = %q, want agent_disconnected", reason)
	}
}

// TestEnd_HubOverflowEndsWithControllerOverrun covers a controller-side stall: the hub had to drop
// a frame, so the log has a hole in it and the session ends rather than replaying a silent gap.
func TestEnd_HubOverflowEndsWithControllerOverrun(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	if !fake.overflowSink(att.SessionID) {
		t.Fatal("no sink registered for the session")
	}

	exit, _ := awaitKind(t, att)
	if exit.Reason != "controller_overrun" {
		t.Errorf("exit reason = %q, want controller_overrun", exit.Reason)
	}

	// The agent is still asked to stop, and its answer is still observed.
	fake.deliver(t, att.SessionID, endEnv(att.SessionID, "stopped", nil))

	waitForNoSessions(t, mgr)

	closeErr := mgr.Close(context.Background())
	if closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}

	end, _ := auditor.lastOf("terminal.end")
	details := detailsOf(t, &end)

	if reason, _ := details["reason"].(string); reason != "controller_overrun" {
		t.Errorf("end reason = %q, want controller_overrun", reason)
	}

	if stopped, _ := details["agentReportedStopped"].(bool); !stopped {
		t.Error("agentReportedStopped not recorded after the agent confirmed the stop")
	}
}

// TestEnd_AgentEofDuringEndingKeepsBothFacts covers the exec ending on its own while a stop was in
// flight: the agent's account wins, and the request that was made is still recorded.
func TestEnd_AgentEofDuringEndingKeepsBothFacts(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	err := mgr.End(context.Background(), aliceIdent, att.SessionID)
	if err != nil {
		t.Fatalf("End: %v", err)
	}

	exitCode := 0
	fake.deliver(t, att.SessionID, endEnv(att.SessionID, "eof", &exitCode))

	waitForNoSessions(t, mgr)

	closeErr := mgr.Close(context.Background())
	if closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}

	end, _ := auditor.lastOf("terminal.end")
	details := detailsOf(t, &end)

	if reason, _ := details["reason"].(string); reason != "eof" {
		t.Errorf("end reason = %q, want eof", reason)
	}

	if requested, _ := details["endRequested"].(string); requested != "ended_by_operator" {
		t.Errorf("endRequested = %q, want ended_by_operator", requested)
	}

	if stopped, _ := details["agentReportedStopped"].(bool); stopped {
		t.Error("agentReportedStopped set when the agent reported eof, not stopped")
	}
}

// ---- limits ----

// TestLimits_PerOwnerAndPerAgent pins that every limit counts every live state, detached included:
// a detached session still holds a PTY on its node.
func TestLimits_PerOwnerAndPerAgent(t *testing.T) {
	t.Parallel()

	cfg := enabledCfg()
	cfg.MaxSessions = 3
	cfg.MaxSessionsPerOwner = 2
	cfg.MaxSessionsPerAgent = 3

	mgr, fake, _ := setupManager(t, cfg, "cont-b", "cont-c")

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)
	mgr.Detach(first.SessionID, first.ID, "client_disconnected")

	_ = startSession(t, mgr, aliceIdent, "cont-b")

	_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
		ContainerID: "cont-c",
	})
	if !errors.Is(err, terminal.ErrSessionLimit) {
		t.Fatalf("third start error = %v, want ErrSessionLimit", err)
	}

	// A different owner still has room under the per-owner cap, up to the global one.
	_ = startSession(t, mgr, bobIdent, "cont-c")

	_, err = mgr.Start(context.Background(), bobIdent, terminal.StartParams{
		ContainerID: testContainerID,
	})
	if !errors.Is(err, terminal.ErrSessionLimit) {
		t.Fatalf("global-limit start error = %v, want ErrSessionLimit", err)
	}
}

// TestLimits_ConcurrentStartsNeverExceed is the reservation's reason for existing: without it, two
// starts could both read the count, both find room, and both take the last slot.
func TestLimits_ConcurrentStartsNeverExceed(t *testing.T) {
	t.Parallel()

	cfg := enabledCfg()
	cfg.MaxSessions = 5
	cfg.MaxSessionsPerOwner = 5
	cfg.MaxSessionsPerAgent = 5

	mgr, _, _ := setupManager(t, cfg)

	const attempts = 40

	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		succeeded int
	)

	for range attempts {
		wg.Go(func() {
			_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
				ContainerID: testContainerID,
			})
			if err == nil {
				mu.Lock()
				succeeded++
				mu.Unlock()
			}
		})
	}

	wg.Wait()

	if succeeded > cfg.MaxSessions {
		t.Errorf("%d concurrent starts succeeded, want at most %d", succeeded, cfg.MaxSessions)
	}

	if len(mgr.Sessions(context.Background())) > cfg.MaxSessions {
		t.Errorf(
			"live sessions = %d, want at most %d",
			len(mgr.Sessions(context.Background())),
			cfg.MaxSessions,
		)
	}
}

// ---- slow client ----

// TestSlowClient_DetachesWithoutStallingTheAgent is the acknowledgement-based rule: a reader that
// never writes falls out of the replay buffer and is detached, while the agent's frames keep
// flowing the whole time.
func TestSlowClient_DetachesWithoutStallingTheAgent(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	// 512 KiB through a 256 KiB buffer, with nothing acknowledged.
	chunk := make([]byte, 32*1024)

	for i := range 16 {
		_ = i

		delivered := make(chan bool, 1)

		go func() { delivered <- fake.deliver(t, att.SessionID, outputEnv(att.SessionID, chunk)) }()

		select {
		case <-delivered:
		case <-time.After(3 * time.Second):
			t.Fatal("delivering agent output blocked on a slow browser")
		}
	}

	select {
	case <-att.Abort:
	case <-time.After(3 * time.Second):
		t.Fatal("a reader that never acknowledged was not detached")
	}

	sessions := mgr.Sessions(context.Background())
	if len(sessions) != 1 || sessions[0].State != "detached" {
		t.Fatalf("sessions = %+v, want one detached session", sessions)
	}

	waitForAudit(t, auditor, "terminal.detach", 1)

	detach, _ := auditor.lastOf("terminal.detach")
	if reason, _ := detailsOf(t, &detach)["reason"].(string); reason != "slow_client" {
		t.Errorf("detach reason = %q, want slow_client", reason)
	}

	// The aborted attachment is remembered, so the client learns why when it comes back.
	_, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID:            att.SessionID,
		PreviousAttachmentID: att.ID,
	})

	var aborted *terminal.PreviousAbortedError
	if !errors.As(err, &aborted) || aborted.Reason != "slow_client" {
		t.Errorf("Attach error = %v, want PreviousAbortedError{slow_client}", err)
	}
}

// TestAttach_ReplayTruncatedIsReported: the browser is told when earlier output is gone rather
// than shown a replay that silently begins mid-stream.
func TestAttach_ReplayTruncatedIsReported(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	// Delivered while attached and read to the end, so the log provably holds every byte before
	// the re-attach asks whether anything was dropped.
	const (
		chunkSize = 64 * 1024
		chunks    = 6
	)

	chunk := make([]byte, chunkSize)
	for range chunks {
		fake.deliver(t, first.SessionID, outputEnv(first.SessionID, chunk))
	}

	read := 0
	for read < chunkSize*chunks {
		frame := awaitFrame(t, first, 5*time.Second)
		if frame.Kind == terminal.FrameOutput {
			read += len(frame.Data)
		}
	}

	mgr.Detach(first.SessionID, first.ID, "client_disconnected")

	second, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	attached := awaitFrame(t, second, 3*time.Second)
	if !attached.ReplayTruncated {
		t.Error("replayTruncated not reported after more output than the buffer holds")
	}
}

// ---- audit contract ----

// TestAudit_SlowAuditorNeverDelaysTheAgent pins that automatic records go through the queue: a
// second-long audit write must not hold up a frame from the node.
func TestAudit_SlowAuditorNeverDelaysTheAgent(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	auditor.sleepOn("terminal.detach", time.Second)

	mgr.Detach(att.SessionID, att.ID, "client_disconnected")

	start := time.Now()

	fake.deliver(t, att.SessionID, outputEnv(att.SessionID, []byte("still-flowing")))

	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Errorf("delivering output took %v while an audit write was in flight", elapsed)
	}
}

// TestAudit_QueueSaturationLosesNothing: the never-drop rule holds even when every write is slow
// and there are more records than the queue can hold.
func TestAudit_QueueSaturationLosesNothing(t *testing.T) {
	t.Parallel()

	cfg := enabledCfg()
	cfg.MaxSessions = 40
	cfg.MaxSessionsPerOwner = 40
	cfg.MaxSessionsPerAgent = 40

	mgr, fake, auditor := setupManager(t, cfg)

	const sessions = 30

	for range sessions {
		att := startAndAwaitStarted(t, mgr, fake, aliceIdent)
		mgr.Detach(att.SessionID, att.ID, "client_disconnected")
	}

	closeErr := mgr.Close(context.Background())
	if closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}

	if got := auditor.countOf("terminal.detach"); got != sessions {
		t.Errorf("terminal.detach records = %d, want %d", got, sessions)
	}

	if got := auditor.countOf("terminal.end"); got != sessions {
		t.Errorf("terminal.end records = %d, want %d", got, sessions)
	}
}

// ---- shutdown ----

// TestClose_EndsEverySessionAndDrainsAudits pins the shutdown contract: every live session ends,
// every end record is written, and the whole thing fits in the budget.
func TestClose_EndsEverySessionAndDrainsAudits(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg(), "cont-b", "cont-c")

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)
	second := startSession(t, mgr, aliceIdent, "cont-b")

	fake.deliver(t, second.SessionID, startedEnv(second.SessionID, "/bin/sh"))

	closed := make(chan error, 1)

	go func() { closed <- mgr.Close(context.Background()) }()

	// The agents answer the stop, so the orderly path completes rather than timing out.
	for _, att := range []*terminal.Attachment{first, second} {
		go fake.deliver(t, att.SessionID, endEnv(att.SessionID, "stopped", nil))
	}

	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Close did not return within its budget")
	}

	if got := auditor.countOf("terminal.end"); got != 2 {
		t.Errorf("terminal.end records = %d, want 2", got)
	}

	if len(mgr.Sessions(context.Background())) != 0 {
		t.Errorf("live sessions = %d after Close, want 0", len(mgr.Sessions(context.Background())))
	}
}

// TestClose_RefusesNewWork: once closing, nothing new is accepted.
func TestClose_RefusesNewWork(t *testing.T) {
	t.Parallel()

	mgr, _, _ := setupManager(t, enabledCfg())

	err := mgr.Close(context.Background())
	if err != nil {
		t.Fatalf("Close: %v", err)
	}

	_, err = mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
		ContainerID: testContainerID,
	})
	if !errors.Is(err, terminal.ErrClosing) {
		t.Errorf("Start after Close error = %v, want ErrClosing", err)
	}
}

// TestClose_UnansweredSessionStillEnds covers an agent that never answers the stop: the session is
// closed out on the controller's own account, and the record says the agent did not confirm.
func TestClose_UnansweredSessionStillEnds(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	_ = startAndAwaitStarted(t, mgr, fake, aliceIdent)

	err := mgr.Close(context.Background())
	if err != nil {
		t.Fatalf("Close: %v", err)
	}

	// Shutdown cancels the operations context before it ends the sessions; the stop must not be
	// discarded along with it, or no agent would ever be asked to detach at shutdown.
	if !stopEnvelopeSent(t, fake) {
		t.Error("no terminal.stop reached the agent during Close")
	}

	end, ok := auditor.lastOf("terminal.end")
	if !ok {
		t.Fatalf("audit actions = %v, want a terminal.end", auditor.actions())
	}

	details := detailsOf(t, &end)
	if reason, _ := details["reason"].(string); reason != "controller_shutdown" {
		t.Errorf("end reason = %q, want controller_shutdown", reason)
	}

	if stopped, _ := details["agentReportedStopped"].(bool); stopped {
		t.Error("agentReportedStopped set for an agent that never answered")
	}
}

// ---- helpers ----

// waitForNoSessions waits until every session has finished ending. Ends are asynchronous by
// design — the actor tells nobody it is done — so a test that asserts on what an end produced has
// to wait for the end itself first.
func waitForNoSessions(t *testing.T, mgr *terminal.Manager) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(mgr.Sessions(context.Background())) == 0 {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("live sessions = %d, want 0", len(mgr.Sessions(context.Background())))
}

func waitForAudit(t *testing.T, auditor *fakeAuditor, action string, want int) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if auditor.countOf(action) >= want {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("%s records = %d, want %d", action, auditor.countOf(action), want)
}

func waitForResizeRows(t *testing.T, fake *fakeHub, want int) []uint16 {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)

	for time.Now().Before(deadline) {
		var rows []uint16

		for _, env := range fake.sendWaitEnvelopes() {
			if env.Type != wire.TypeTerminalResize {
				continue
			}

			var payload wire.TerminalResizePayload

			if json.Unmarshal(env.Payload, &payload) == nil {
				rows = append(rows, payload.Rows)
			}
		}

		if len(rows) >= want {
			return rows
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("fewer than %d resize envelopes reached the agent", want)

	return nil
}

// stopEnvelopeSent reports whether a terminal.stop action reached the agent.
func stopEnvelopeSent(t *testing.T, fake *fakeHub) bool {
	t.Helper()

	for _, group := range [][]wire.Envelope{fake.sendWaitEnvelopes(), fake.sentEnvelopes()} {
		for i := range group {
			if isStopEnvelope(t, &group[i]) {
				return true
			}
		}
	}

	return false
}

func waitForStopEnvelope(t *testing.T, fake *fakeHub) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if stopEnvelopeSent(t, fake) {
			return
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatal("no terminal.stop reached the agent")
}

func isStopEnvelope(t *testing.T, env *wire.Envelope) bool {
	t.Helper()

	if env.Type != wire.TypeActionRequest {
		return false
	}

	var payload wire.ActionRequestPayload

	if json.Unmarshal(env.Payload, &payload) != nil {
		return false
	}

	return payload.Action == wire.ActionTerminalStop
}

// ---- linearization ----

// TestStart_CloseBetweenAuditAndDispatch covers the riskiest window in the start sequence: the
// acceptance has been recorded but nothing has been dispatched, and Close arrives. The start must
// be refused, nothing may reach the agent, and Close must not return until the start has settled —
// otherwise it would snapshot a session map that is about to gain an entry.
func TestStart_CloseBetweenAuditAndDispatch(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	auditor.sleepOn("terminal.start", 200*time.Millisecond)

	type startResult struct {
		err error
	}

	started := make(chan startResult, 1)

	go func() {
		_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
			ContainerID: testContainerID,
		})
		started <- startResult{err: err}
	}()

	// Let the start get past its reservation and into the audit write, then close.
	time.Sleep(60 * time.Millisecond)

	closed := make(chan error, 1)

	go func() { closed <- mgr.Close(context.Background()) }()

	var result startResult

	select {
	case result = <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("Start never returned")
	}

	if !errors.Is(result.err, terminal.ErrClosing) {
		t.Errorf("Start error = %v, want ErrClosing", result.err)
	}

	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("Close: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Close did not return")
	}

	if len(fake.sentEnvelopes()) != 0 {
		t.Error("a start was dispatched after the manager began closing")
	}

	if auditor.countOf("terminal.end") != 1 {
		t.Errorf("terminal.end records = %d, want 1 for the accepted-but-undispatched start",
			auditor.countOf("terminal.end"))
	}

	end, _ := auditor.lastOf("terminal.end")
	if reason, _ := detailsOf(t, &end)["reason"].(string); reason != "controller_shutdown" {
		t.Errorf("end reason = %q, want controller_shutdown", reason)
	}
}

// TestAttach_ClosingIsRefused pins D5's decision order: an attach landing during the orderly-end
// window is refused rather than admitted, audited, and immediately shut down.
func TestAttach_ClosingIsRefused(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)
	mgr.Detach(att.SessionID, att.ID, "client_disconnected")

	closed := make(chan error, 1)

	go func() { closed <- mgr.Close(context.Background()) }()

	// Close is asynchronous, so wait until it has actually taken effect — a refused Start is the
	// observable proof of that — before asking what an attach does.
	waitForClosing(t, mgr)

	attached, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: att.SessionID,
		Cols:      80,
		Rows:      24,
	})
	if attached != nil {
		t.Fatal("an attach was admitted while the manager was closing")
	}

	if !errors.Is(err, terminal.ErrClosing) && !errors.Is(err, terminal.ErrSessionNotFound) &&
		!errors.Is(err, terminal.ErrSessionEnding) {
		t.Errorf("Attach error = %v, want ErrClosing, ErrSessionEnding or ErrSessionNotFound", err)
	}

	<-closed
}

// waitForClosing blocks until the manager refuses new starts, which is the first observable effect
// of Close.
func waitForClosing(t *testing.T, mgr *terminal.Manager) {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
			ContainerID: testContainerID,
		})
		if errors.Is(err, terminal.ErrClosing) {
			return
		}

		time.Sleep(2 * time.Millisecond)
	}

	t.Fatal("the manager never began refusing starts")
}

// TestOrdering_LateStartedWhileEndingIsNotForwarded covers the agent answering terminal.started
// after the controller has already begun ending the session: the shell is recorded for the audit
// trail, but the browser has been told the session is over and must not then see it start.
func TestOrdering_LateStartedWhileEndingIsNotForwarded(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startSession(t, mgr, aliceIdent, testContainerID)

	endErr := mgr.End(context.Background(), aliceIdent, att.SessionID)
	if endErr != nil {
		t.Fatalf("End: %v", endErr)
	}

	fake.deliver(t, att.SessionID, startedEnv(att.SessionID, "/bin/bash"))

	frame := awaitFrame(t, att, 3*time.Second)
	if frame.Kind == terminal.FrameStarted {
		t.Fatal("a started frame was forwarded after the session began ending")
	}

	if frame.Kind != terminal.FrameExit || frame.Reason != "ended_by_operator" {
		t.Errorf("frame = %+v, want exit/ended_by_operator", frame)
	}
}

// TestInput_AdmittedBeforeReplacementIsStillDelivered pins the linearization rule from D2: input
// admitted before a replacement may still reach the agent, and input ordered after it may not.
// Absolute prevention would need generation fencing on the agent side.
func TestInput_AdmittedBeforeReplacementIsStillDelivered(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	inputErr := mgr.Input(context.Background(), first.SessionID, first.ID, []byte("early"))
	if inputErr != nil {
		t.Fatalf("Input: %v", inputErr)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(fake.sendWaitEnvelopes()) > 0 {
			break
		}

		time.Sleep(5 * time.Millisecond)
	}

	_, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Takeover:  true,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	if !inputReached(t, fake, "early") {
		t.Error("input admitted before the replacement was discarded")
	}
}

// TestInput_QueuedForAnOldGenerationIsPurged is the other half of the rule: what the displaced
// attachment had queued but not yet sent never reaches the agent.
func TestInput_QueuedForAnOldGenerationIsPurged(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	fake.mu.Lock()
	fake.sendWaitBlock = make(chan struct{})
	fake.mu.Unlock()

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	// The first chunk is taken by the sender and blocks there; the rest queue behind it.
	for range 5 {
		inputErr := mgr.Input(context.Background(), first.SessionID, first.ID, []byte("stale"))
		if inputErr != nil {
			t.Fatalf("Input: %v", inputErr)
		}
	}

	_, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Takeover:  true,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	fake.mu.Lock()
	close(fake.sendWaitBlock)
	fake.sendWaitBlock = nil
	fake.mu.Unlock()

	// Give the sender time to drain whatever survived, then count.
	time.Sleep(200 * time.Millisecond)

	stale := 0

	for _, env := range fake.sendWaitEnvelopes() {
		if env.Type != wire.TypeTerminalInput {
			continue
		}

		var payload wire.TerminalInputPayload

		if json.Unmarshal(env.Payload, &payload) == nil && string(payload.Data) == "stale" {
			stale++
		}
	}

	// At most the one the sender already held when the replacement happened; the queued rest is
	// purged, and its in-flight context is canceled.
	if stale > 1 {
		t.Errorf("stale input envelopes delivered = %d, want at most 1 (the in-flight one)", stale)
	}
}

// ---- race coverage ----
//
// These carry no assertions beyond "nothing exploded": they exist to give the race detector
// concurrent access to the state the actor owns, from every direction a real deployment can.

func TestRace_AttachVersusOutput(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	var wg sync.WaitGroup

	wg.Go(func() {
		for range 50 {
			fake.deliver(t, att.SessionID, outputEnv(att.SessionID, []byte("noise")))
		}
	})

	wg.Go(func() {
		previous := att.ID

		for range 10 {
			next, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
				SessionID:            att.SessionID,
				PreviousAttachmentID: previous,
				Cols:                 80,
				Rows:                 24,
			})
			if err != nil {
				return
			}

			previous = next.ID
		}
	})

	wg.Go(func() {
		for range 50 {
			_, _ = pollFrame(att, time.Millisecond)
		}
	})

	wg.Wait()
}

func TestRace_ReplacementVersusInput(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	var wg sync.WaitGroup

	wg.Go(func() {
		for range 100 {
			_ = mgr.Input(context.Background(), att.SessionID, att.ID, []byte("x"))
			_ = mgr.Resize(context.Background(), att.SessionID, att.ID, 100, 40)
		}
	})

	wg.Go(func() {
		for range 10 {
			_, _ = mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
				SessionID: att.SessionID,
				Takeover:  true,
				Cols:      80,
				Rows:      24,
			})
		}
	})

	wg.Wait()
}

func TestRace_IdleVersusInput(t *testing.T) {
	t.Parallel()

	cfg := enabledCfg()
	cfg.MaxIdle = 20 * time.Millisecond

	mgr, fake, _ := setupManager(t, cfg)

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	var wg sync.WaitGroup

	wg.Go(func() {
		for range 100 {
			_ = mgr.Input(context.Background(), att.SessionID, att.ID, []byte("x"))

			time.Sleep(time.Millisecond)
		}
	})

	wg.Go(func() {
		for range 20 {
			_ = mgr.Sessions(context.Background())

			time.Sleep(2 * time.Millisecond)
		}
	})

	wg.Wait()
}

func TestRace_OverrunVersusAttach(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	chunk := make([]byte, 32*1024)

	var wg sync.WaitGroup

	wg.Go(func() {
		for range 20 {
			fake.deliver(t, att.SessionID, outputEnv(att.SessionID, chunk))
		}
	})

	wg.Go(func() {
		for range 10 {
			_, _ = mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
				SessionID: att.SessionID,
				Takeover:  true,
				Cols:      80,
				Rows:      24,
			})
		}
	})

	wg.Wait()
}

func TestRace_EndVersusNaturalEOF(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	var wg sync.WaitGroup

	wg.Add(2)

	go func() {
		defer wg.Done()

		_ = mgr.End(context.Background(), aliceIdent, att.SessionID)
	}()

	go func() {
		defer wg.Done()

		fake.deliver(t, att.SessionID, endEnv(att.SessionID, "eof", nil))
	}()

	wg.Wait()
	waitForNoSessions(t, mgr)
}

func TestRace_OverflowVersusEnd(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	var wg sync.WaitGroup

	wg.Add(2)

	go func() {
		defer wg.Done()

		fake.overflowSink(att.SessionID)
	}()

	go func() {
		defer wg.Done()

		_ = mgr.End(context.Background(), aliceIdent, att.SessionID)
	}()

	wg.Wait()

	fake.deliver(t, att.SessionID, endEnv(att.SessionID, "stopped", nil))
	waitForNoSessions(t, mgr)
}

// TestRace_CloseVersusStartAndAttach drives Close against starts in all three of their windows —
// before the reservation, between the audit and the dispatch, and after the dispatch — and against
// concurrent attaches and agent disconnects. It is also the -race check on the mgr.mu → hub.mu
// lock order, which holding the manager's lock across SendAndRegisterTerminalSink relies on.
func TestRace_CloseVersusStartAndAttach(t *testing.T) {
	t.Parallel()

	cfg := enabledCfg()
	cfg.MaxSessions = 40
	cfg.MaxSessionsPerOwner = 40
	cfg.MaxSessionsPerAgent = 40

	mgr, fake, _ := setupManager(t, cfg)

	// One session already running, so Close has something to end while starts are still arriving.
	existing := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	var wg sync.WaitGroup

	for range 12 {
		wg.Go(func() {
			att, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
				ContainerID: testContainerID,
			})
			if err == nil {
				mgr.Detach(att.SessionID, att.ID, "client_disconnected")
			}
		})
	}

	for range 4 {
		wg.Go(func() {
			_, _ = mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
				SessionID: existing.SessionID,
				Takeover:  true,
				Cols:      80,
				Rows:      24,
			})
		})
	}

	wg.Go(func() {
		fake.disconnectAgent(existing.SessionID)
	})

	wg.Go(func() {
		time.Sleep(5 * time.Millisecond)

		_ = mgr.Close(context.Background())
	})

	wg.Wait()
}

func inputReached(t *testing.T, fake *fakeHub, want string) bool {
	t.Helper()

	deadline := time.Now().Add(5 * time.Second)

	for time.Now().Before(deadline) {
		for _, env := range fake.sendWaitEnvelopes() {
			if env.Type != wire.TypeTerminalInput {
				continue
			}

			var payload wire.TerminalInputPayload

			if json.Unmarshal(env.Payload, &payload) == nil && string(payload.Data) == want {
				return true
			}
		}

		time.Sleep(10 * time.Millisecond)
	}

	return false
}
