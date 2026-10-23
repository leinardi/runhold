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

package terminal

import (
	"context"
	"database/sql"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// internalFakeHub is a trimmed stand-in for *hub.Hub, local to this white-box test file (which
// needs package terminal, not terminal_test, to reach the unexported startupTimeout field).
type internalFakeHub struct {
	mu    sync.Mutex
	sinks map[string]chan wire.Envelope
}

func newInternalFakeHub() *internalFakeHub {
	return &internalFakeHub{sinks: make(map[string]chan wire.Envelope)}
}

func (f *internalFakeHub) SendAndRegisterTerminalSink(
	sessionID, _ string,
	ch chan wire.Envelope,
	_ *wire.Envelope,
) (disconnect, overflow <-chan struct{}, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.sinks[sessionID] = ch

	return make(chan struct{}), make(chan struct{}), nil
}

func (f *internalFakeHub) UnregisterTerminalSink(sessionID string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	delete(f.sinks, sessionID)
}

func (*internalFakeHub) Send(string, *wire.Envelope) error { return nil }

func (*internalFakeHub) SendWait(context.Context, string, *wire.Envelope) error { return nil }

// deliver pushes an agent-origin envelope into a session's sink, the way the hub would.
func (f *internalFakeHub) deliver(sessionID string, env *wire.Envelope) {
	f.mu.Lock()
	sink := f.sinks[sessionID]
	f.mu.Unlock()

	if sink != nil {
		sink <- *env
	}
}

type internalFakeAuditor struct {
	mu     sync.Mutex
	events []audit.Event
}

func (f *internalFakeAuditor) Record(_ context.Context, evt *audit.Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.events = append(f.events, *evt)

	return nil
}

func (f *internalFakeAuditor) recorded() []audit.Event {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]audit.Event(nil), f.events...)
}

// TestManager_StartupTimeout covers an agent that accepts terminal.start but never replies — no
// terminal.started, no terminal.end. The session must not sit there until MaxSessionLifetime; the
// startup timeout ends it, and it ends through ending like every other deliberate end.
func TestManager_StartupTimeout(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	queries := seedInternalDB(t, ctx, "cont-startup-timeout")

	auditor := &internalFakeAuditor{}
	mgr := New(queries, newInternalFakeHub(), auditor, nil, config.TerminalConfig{
		Enabled:             true,
		DefaultShells:       []string{"/bin/bash"},
		MaxSessions:         4,
		MaxSessionsPerOwner: 4,
		MaxSessionsPerAgent: 4,
	})
	mgr.startupTimeout = 50 * time.Millisecond

	t.Cleanup(func() { _ = mgr.Close(context.Background()) })

	ident := identity.Identity{Actor: "alice", Role: identity.RoleAdmin, Source: "local_admin"}

	att, startErr := mgr.Start(ctx, ident, StartParams{ContainerID: "cont-startup-timeout"})
	if startErr != nil {
		t.Fatalf("Start: %v", startErr)
	}

	frame := awaitInternalFrame(t, att)
	if frame.Kind != FrameExit {
		t.Fatalf("frame kind = %q, want %q", frame.Kind, FrameExit)
	}

	if frame.Reason != reasonStartTimeout {
		t.Errorf("reason = %q, want %q", frame.Reason, reasonStartTimeout)
	}

	// The end record goes through the audit queue, so the drain in Close is what makes the
	// assertion below race-free.
	closeErr := mgr.Close(context.Background())
	if closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}

	actions := recordedActions(auditor)
	if len(actions) != 2 {
		t.Fatalf("audit actions = %v, want start + end", actions)
	}

	if actions[0] != "terminal.start" || actions[1] != "terminal.end" {
		t.Errorf("audit actions = %v, want [terminal.start terminal.end]", actions)
	}
}

// TestManager_IdleTimeoutEndsSession pins that idle is measured from admitted stdin: a session
// nobody types into ends, and one that is typed into does not.
func TestManager_IdleTimeoutEndsSession(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	queries := seedInternalDB(t, ctx, "cont-idle")

	fake := newInternalFakeHub()
	mgr := New(queries, fake, &internalFakeAuditor{}, nil, config.TerminalConfig{
		Enabled:             true,
		DefaultShells:       []string{"/bin/sh"},
		MaxIdle:             80 * time.Millisecond,
		MaxSessions:         4,
		MaxSessionsPerOwner: 4,
		MaxSessionsPerAgent: 4,
	})

	t.Cleanup(func() { _ = mgr.Close(context.Background()) })

	ident := identity.Identity{Actor: "alice", Role: identity.RoleAdmin, Source: "local_admin"}

	att, startErr := mgr.Start(ctx, ident, StartParams{ContainerID: "cont-idle"})
	if startErr != nil {
		t.Fatalf("Start: %v", startErr)
	}

	fake.deliver(att.SessionID, startedEnvelope(att.SessionID, "/bin/sh"))

	started := awaitInternalFrame(t, att)
	if started.Kind != FrameStarted {
		t.Fatalf("first frame kind = %q, want %q", started.Kind, FrameStarted)
	}

	// Typing keeps it alive well past one idle window.
	for range 6 {
		time.Sleep(20 * time.Millisecond)

		inputErr := mgr.Input(ctx, att.SessionID, att.ID, []byte("x"))
		if inputErr != nil {
			t.Fatalf("Input: %v", inputErr)
		}
	}

	frame := awaitInternalFrame(t, att)
	if frame.Kind != FrameExit {
		t.Fatalf("frame kind = %q, want %q", frame.Kind, FrameExit)
	}

	if frame.Reason != reasonIdleTimeout {
		t.Errorf("reason = %q, want %q", frame.Reason, reasonIdleTimeout)
	}
}

// TestManager_MaxIdleZeroNeverFires pins that 0 disables the idle clock rather than expiring
// immediately.
func TestManager_MaxIdleZeroNeverFires(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	queries := seedInternalDB(t, ctx, "cont-idle-zero")

	fake := newInternalFakeHub()
	mgr := New(queries, fake, &internalFakeAuditor{}, nil, config.TerminalConfig{
		Enabled:             true,
		DefaultShells:       []string{"/bin/sh"},
		MaxIdle:             0,
		MaxSessions:         4,
		MaxSessionsPerOwner: 4,
		MaxSessionsPerAgent: 4,
	})

	t.Cleanup(func() { _ = mgr.Close(context.Background()) })

	ident := identity.Identity{Actor: "alice", Role: identity.RoleAdmin, Source: "local_admin"}

	att, startErr := mgr.Start(ctx, ident, StartParams{ContainerID: "cont-idle-zero"})
	if startErr != nil {
		t.Fatalf("Start: %v", startErr)
	}

	fake.deliver(att.SessionID, startedEnvelope(att.SessionID, "/bin/sh"))
	awaitInternalFrame(t, att)

	time.Sleep(200 * time.Millisecond)

	if len(mgr.Sessions(context.Background())) != 1 {
		t.Error("session ended despite max_idle being disabled")
	}
}

func startedEnvelope(sessionID, shell string) *wire.Envelope {
	payload, err := json.Marshal(wire.TerminalStartedPayload{SessionID: sessionID, Shell: shell})
	if err != nil {
		panic(err)
	}

	return &wire.Envelope{Type: wire.TypeTerminalStarted, Payload: payload}
}

func awaitInternalFrame(t *testing.T, att *Attachment) Frame {
	t.Helper()

	deadline := time.After(3 * time.Second)

	for {
		frame, ok := att.Poll()
		if ok {
			if frame.Kind == FrameOutput {
				att.Ack(frame.Offset)
			}

			return frame
		}

		select {
		case <-att.Notify:
		case <-deadline:
			t.Fatal("timeout waiting for a session frame")

			return Frame{}
		}
	}
}

func recordedActions(auditor *internalFakeAuditor) []string {
	events := auditor.recorded()
	actions := make([]string, 0, len(events))

	for i := range events {
		actions = append(actions, events[i].Action)
	}

	return actions
}

func seedInternalDB(t *testing.T, ctx context.Context, containerID string) *db.Queries {
	t.Helper()

	//nolint:contextcheck // an in-memory test database has nothing for the caller context to cancel
	queries := dbtest.Queries(t)

	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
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
		ContainerID: containerID,
		AgentID:     sql.NullString{String: "test-agent", Valid: true},
		Name:        containerID + "-name",
		ImageRef:    "alpine:3",
		Status:      "running",
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed container: %v", err)
	}

	return queries
}

// The orderly share of the close budget holds a session whose agent never answers: the whole wait
// for its terminal.end, then the wait for its aborted writer. The context is the one the
// controller passes at shutdown, a deadline CloseBudget away, which is what caps the budget.
func TestCloseBudget_OrderlyShareHoldsAnUnansweredEnd(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), CloseBudget)
	defer cancel()

	orderly, _ := closeBudgets(ctx)
	if orderly < endingTimeout+forcedCloseWait {
		t.Errorf(
			"orderly close budget = %s, want at least %s + %s",
			orderly,
			endingTimeout,
			forcedCloseWait,
		)
	}
}

// TestManager_SessionInfoReportsLastInputInUTC: the session list reports lastInputAt in UTC, as
// every other timestamp, while the stored value keeps the monotonic reading the idle timer uses.
func TestManager_SessionInfoReportsLastInputInUTC(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	queries := seedInternalDB(t, ctx, "cont-utc")

	mgr := New(queries, newInternalFakeHub(), &internalFakeAuditor{}, nil, config.TerminalConfig{
		Enabled:             true,
		DefaultShells:       []string{"/bin/bash"},
		MaxSessions:         4,
		MaxSessionsPerOwner: 4,
		MaxSessionsPerAgent: 4,
	})
	// This agent never answers, so Close waits out the end; that wait is not what is under test.
	mgr.endingTimeout = 50 * time.Millisecond

	t.Cleanup(func() { _ = mgr.Close(context.Background()) })

	ident := identity.Identity{Actor: "alice", Role: identity.RoleAdmin, Source: "local_admin"}

	_, startErr := mgr.Start(ctx, ident, StartParams{ContainerID: "cont-utc"})
	if startErr != nil {
		t.Fatalf("Start: %v", startErr)
	}

	sessions := mgr.Sessions(ctx)
	if len(sessions) != 1 {
		t.Fatalf("sessions = %d, want 1", len(sessions))
	}

	// time.Now() is in time.Local even where the local zone is UTC, so this tells the two apart.
	if loc := sessions[0].LastInputAt.Location(); loc != time.UTC {
		t.Errorf("lastInputAt location = %v, want UTC", loc)
	}
}
