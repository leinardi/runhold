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
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/terminal"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// terminalWaitTimeout is how long a terminal test waits for work another goroutine has to finish.
// Generous rather than tuned: the sessions here start real actors, and a budget sized to a fast
// machine is how a suite acquires a flake nobody can reproduce.
const terminalWaitTimeout = 5 * time.Second

// shortEndingTimeout stands in for the shipped wait for the agent's terminal.end in tests of an end
// the agent never answers, which would otherwise each take that whole wait.
const shortEndingTimeout = 200 * time.Millisecond

// harnessEndingTimeout is every other test's wait for terminal.end: long enough for a fake agent's
// answer under the race detector, short enough that a Close over an unanswered session is quick.
const harnessEndingTimeout = time.Second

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
	// holdFor names the action whose next write blocks until holdRelease is closed; holdEntered
	// is closed the moment that write begins. See holdOn.
	holdFor     string
	holdEntered chan struct{}
	holdRelease chan struct{}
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

	var entered, release chan struct{}

	if remaining == 0 && f.holdFor == evt.Action {
		entered, release = f.holdEntered, f.holdRelease
		f.holdFor = ""
	}

	f.mu.Unlock()

	if remaining > 0 {
		return errFakeAuditFailure
	}

	if entered != nil {
		close(entered)

		select {
		case <-release:
		case <-ctx.Done():
			return fmt.Errorf("held audit write: %w", ctx.Err())
		}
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

// holdOn makes the next write of action block until release is called. entered is closed the
// moment that write begins, so a test can act while a caller is provably inside the write — the
// ordering a sleep can only guess at, and loses on a loaded machine. release is safe to call more
// than once, and is registered as a cleanup so a test that fails early does not leave the write
// blocked.
func (f *fakeAuditor) holdOn(
	tb testing.TB,
	action string,
) (entered <-chan struct{}, release func()) {
	tb.Helper()

	enteredCh := make(chan struct{})
	releaseCh := make(chan struct{})

	f.mu.Lock()
	f.holdFor = action
	f.holdEntered = enteredCh
	f.holdRelease = releaseCh
	f.mu.Unlock()

	var once sync.Once

	release = func() { once.Do(func() { close(releaseCh) }) }
	tb.Cleanup(release)

	return enteredCh, release
}

// awaitEntered waits for a write held by holdOn to begin.
func awaitEntered(tb testing.TB, entered <-chan struct{}, what string) {
	tb.Helper()

	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		tb.Fatalf("%s never began", what)
	}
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

	queries := dbtest.Queries(t)

	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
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
	// The fake agent answers at once or never, so the shipped wait would only make every Close
	// over an unanswered session take that long; a test of the wait itself shortens it further.
	mgr.SetEndingTimeoutForTest(harnessEndingTimeout)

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

// waitForNoSessions waits until every session has finished ending. Ends are asynchronous by
// design — the actor tells nobody it is done — so a test that asserts on what an end produced has
// to wait for the end itself first.
func waitForNoSessions(t *testing.T, mgr *terminal.Manager) {
	t.Helper()

	testsync.WaitFor(t, terminalWaitTimeout, "every session to finish ending", func() bool {
		return len(mgr.Sessions(context.Background())) == 0
	})
}

// waitForAudit waits for action to have been recorded at least once. Queued records are written off
// the caller's goroutine, so a test that asserts on one has to wait for it.
func waitForAudit(t *testing.T, auditor *fakeAuditor, action string) {
	t.Helper()

	testsync.WaitFor(t, terminalWaitTimeout, "a "+action+" audit record", func() bool {
		return auditor.countOf(action) >= 1
	})
}

func waitForResizeRows(t *testing.T, fake *fakeHub, want int) []uint16 {
	t.Helper()

	var rows []uint16

	testsync.WaitFor(
		t,
		terminalWaitTimeout,
		fmt.Sprintf("%d resize envelopes to reach the agent", want),
		func() bool {
			rows = resizeRows(fake)

			return len(rows) >= want
		},
	)

	return rows
}

// resizeRows reads the row counts off every resize envelope the agent has been sent.
func resizeRows(fake *fakeHub) []uint16 {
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

	return rows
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

	testsync.WaitFor(t, terminalWaitTimeout, "a terminal.stop to reach the agent", func() bool {
		return stopEnvelopeSent(t, fake)
	})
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

// waitForClosing blocks until the manager refuses new starts, which is the first observable effect
// of Close.
func waitForClosing(t *testing.T, mgr *terminal.Manager) {
	t.Helper()

	testsync.WaitFor(t, terminalWaitTimeout, "the manager to begin refusing starts", func() bool {
		_, err := mgr.Start(context.Background(), aliceIdent, terminal.StartParams{
			ContainerID: testContainerID,
		})

		return errors.Is(err, terminal.ErrClosing)
	})
}

// waitForInput waits for want to reach the agent as terminal input, failing the test if it never
// does.
func waitForInput(t *testing.T, fake *fakeHub, want string) {
	t.Helper()

	testsync.WaitFor(t, terminalWaitTimeout, "input "+want+" to reach the agent", func() bool {
		return inputReached(fake, want)
	})
}

// inputReached reports whether want has reached the agent as terminal input.
func inputReached(fake *fakeHub, want string) bool {
	for _, env := range fake.sendWaitEnvelopes() {
		if env.Type != wire.TypeTerminalInput {
			continue
		}

		var payload wire.TerminalInputPayload

		if json.Unmarshal(env.Payload, &payload) == nil && string(payload.Data) == want {
			return true
		}
	}

	return false
}
