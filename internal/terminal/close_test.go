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

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/terminal"
)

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
	mgr.SetEndingTimeoutForTest(shortEndingTimeout)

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

	// The wait for terminal.end expired, so nothing reported what became of the process.
	if outcome, _ := details["processOutcome"].(string); outcome != "unknown" {
		t.Errorf("process outcome = %q, want unknown", outcome)
	}

	if end.Outcome == nil || end.Outcome.Terminal == nil ||
		end.Outcome.Terminal.ProcessOutcome != audit.ProcessUnknown {
		t.Errorf("end outcome = %+v, want process outcome unknown", end.Outcome)
	}
}
