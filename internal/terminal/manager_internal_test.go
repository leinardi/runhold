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

func (f *internalFakeHub) RegisterTerminalSink(
	sessionID, _ string,
	ch chan wire.Envelope,
) <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.sinks[sessionID] = ch

	return make(chan struct{})
}

func (f *internalFakeHub) UnregisterTerminalSink(sessionID string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	delete(f.sinks, sessionID)
}

func (*internalFakeHub) Send(string, *wire.Envelope) error { return nil }

func (*internalFakeHub) SendWait(context.Context, string, *wire.Envelope) error { return nil }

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

// TestManager_StartupTimeout covers the WP4 gap: an agent that accepts terminal.start but never
// replies (no terminal.started, no terminal.end) must not strand the browser until
// MaxSessionLifetime — a short startupTimeout must end the session first.
//
//nolint:gocyclo,cyclop // linear sequence of assertions across a full session lifecycle
func TestManager_StartupTimeout(t *testing.T) {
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
		ContainerID: "cont-startup-timeout",
		AgentID:     sql.NullString{String: "test-agent", Valid: true},
		Name:        "startup-timeout-container",
		ImageRef:    "alpine:3",
		Status:      "running",
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed container: %v", err)
	}

	auditor := &internalFakeAuditor{}
	mgr := New(queries, newInternalFakeHub(), auditor, config.TerminalConfig{
		Enabled:       true,
		DefaultShells: []string{"/bin/bash"},
	})
	mgr.startupTimeout = 50 * time.Millisecond

	ident := identity.Identity{Actor: "alice", Role: identity.RoleAdmin, Source: "local_admin"}

	sess, startErr := mgr.Start(ctx, ident, StartParams{ContainerID: "cont-startup-timeout"})
	if startErr != nil {
		t.Fatalf("Start: %v", startErr)
	}

	// The agent never replies: no terminal.started, no terminal.end. Only the startup timeout
	// should end the session.
	select {
	case frame, ok := <-sess.Frames:
		if !ok {
			t.Fatal("Frames closed with no terminal.end frame")
		}

		if frame.Type != wire.TypeTerminalEnd {
			t.Fatalf("frame type = %q, want %q", frame.Type, wire.TypeTerminalEnd)
		}

		var payload wire.TerminalEndPayload

		unmarshalErr := json.Unmarshal(frame.Payload, &payload)
		if unmarshalErr != nil {
			t.Fatalf("unmarshal end payload: %v", unmarshalErr)
		}

		if payload.Reason != "start_timeout" {
			t.Errorf("reason = %q, want start_timeout", payload.Reason)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for start_timeout terminal.end frame")
	}

	// Frames closes only after pump's end-of-session bookkeeping (including the audit write)
	// has fully returned, so waiting for the close makes the audit check below race-free.
	select {
	case _, ok := <-sess.Frames:
		if ok {
			t.Fatal("expected no further frames after terminal.end")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for Frames to close")
	}

	events := auditor.recorded()
	if len(events) != 2 {
		t.Fatalf("audit events = %d, want 2 (start + end)", len(events))
	}
}
