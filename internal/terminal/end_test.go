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
	"errors"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/terminal"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// endTransitFloor is the least room the controller's wait for terminal.end may leave beyond the
// agent's own budget for it, for the stop and the end to cross a busy connection.
const endTransitFloor = 3 * time.Second

// TestEnd_WaitOutlastsTheAgentsBudget: the controller waits for terminal.end well past the longest
// the agent takes to send it. A wait that expired first records unknown for a process the agent saw
// exit, and agentReportedStopped false for an agent that did stop it.
func TestEnd_WaitOutlastsTheAgentsBudget(t *testing.T) {
	t.Parallel()

	if terminal.EndingTimeoutForTest < wire.TerminalEndBudget+endTransitFloor {
		t.Errorf("ending wait = %s, want at least the agent's %s budget plus %s in transit",
			terminal.EndingTimeoutForTest, wire.TerminalEndBudget, endTransitFloor)
	}
}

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
	stopAt := -1

	testsync.WaitFor(t, terminalWaitTimeout, "the stop to reach the agent", func() bool {
		stopAt = stopEnvelopeIndex(t, fake)

		return stopAt >= 0
	})

	if stopAt > 1 {
		t.Errorf(
			"stop reached the agent at index %d, want at most one in-flight input ahead of it",
			stopAt,
		)
	}
}

// stopEnvelopeIndex reports where the terminal.stop sits among the envelopes the agent has been
// sent, or -1 when it has not arrived.
func stopEnvelopeIndex(t *testing.T, fake *fakeHub) int {
	t.Helper()

	envelopes := fake.sendWaitEnvelopes()

	for i := range envelopes {
		if isStopEnvelope(t, &envelopes[i]) {
			return i
		}
	}

	return -1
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
