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
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/terminal"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/wire"
)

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

// TestAudit_AttachDetachOutcomes covers the two mid-session events: the record has to say a
// takeover happened, because that is the part an operator would object to.
func TestAudit_AttachDetachOutcomes(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	second, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: att.SessionID,
		Takeover:  true,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	waitForAudit(t, auditor, "terminal.attach")

	attach, _ := auditor.lastOf("terminal.attach")
	if attach.Outcome == nil || attach.Outcome.Terminal == nil {
		t.Fatalf("attach outcome = %+v, want a terminal arm", attach.Outcome)
	}

	if attach.Outcome.Terminal.Event != audit.TerminalAttach ||
		!attach.Outcome.Terminal.Takeover {
		t.Errorf(
			"attach outcome = %+v, want an attach event with takeover",
			attach.Outcome.Terminal,
		)
	}

	mgr.Detach(att.SessionID, second.ID, "client_disconnected")
	waitForAudit(t, auditor, "terminal.detach")

	detach, _ := auditor.lastOf("terminal.detach")
	if detach.Outcome == nil || detach.Outcome.Terminal == nil ||
		detach.Outcome.Terminal.Event != audit.TerminalDetach {
		t.Errorf("detach outcome = %+v, want a detach event", detach.Outcome)
	}
}

// TestAudit_EndOutcome: the end record is the one with something to say beyond its event — how long
// the session lasted, why it ended, and whether a process reported an exit code.
//
// The exit code is a pointer all the way through for one reason: a session whose process never
// reported one must not record a zero, which reads as a clean exit.
func TestAudit_EndOutcome(t *testing.T) {
	t.Parallel()

	zero := 0

	cases := []struct {
		name     string
		exitCode *int
	}{
		{"no exit reported", nil},
		{"clean exit", &zero},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mgr, fake, auditor := setupManager(t, enabledCfg())

			att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

			endErr := mgr.End(context.Background(), aliceIdent, att.SessionID)
			if endErr != nil {
				t.Fatalf("End: %v", endErr)
			}

			awaitKind(t, att)

			fake.deliver(t, att.SessionID, endEnv(att.SessionID, "stopped", tc.exitCode))
			waitForNoSessions(t, mgr)

			closeErr := mgr.Close(context.Background())
			if closeErr != nil {
				t.Fatalf("Close: %v", closeErr)
			}

			end, ok := auditor.lastOf("terminal.end")
			if !ok {
				t.Fatal("no terminal.end recorded")
			}

			if end.Outcome == nil || end.Outcome.Terminal == nil {
				t.Fatalf("end outcome = %+v, want a terminal arm", end.Outcome)
			}

			ended := end.Outcome.Terminal
			if ended.Event != audit.TerminalEnd {
				t.Errorf("event = %q, want %q", ended.Event, audit.TerminalEnd)
			}

			if ended.DurationMs < 0 {
				t.Errorf("durationMs = %d, want the session's own duration", ended.DurationMs)
			}

			// The operator's own reason wins over the agent's account of how it stopped.
			if ended.EndReason != audit.EndEndedByOperator {
				t.Errorf("endReason = %q, want %q", ended.EndReason, audit.EndEndedByOperator)
			}

			switch {
			case tc.exitCode == nil && ended.ExitCode != nil:
				t.Errorf("exitCode = %d, want none: no exit was reported", *ended.ExitCode)
			case tc.exitCode != nil && (ended.ExitCode == nil || *ended.ExitCode != 0):
				t.Errorf("exitCode = %v, want 0 kept as a reported value", ended.ExitCode)
			}

			if !end.Outcome.Valid() {
				t.Error("the end outcome must validate, or it is stored as NULL")
			}
		})
	}
}

// TestAudit_EndRequestedOutcome: the request is a record of its own, made before the session has
// ended and kept even when the end is then refused.
func TestAudit_EndRequestedOutcome(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	err := mgr.RecordEndRequest(
		context.Background(), aliceIdent, att.SessionID, audit.ResultSuccess, nil,
	)
	if err != nil {
		t.Fatalf("RecordEndRequest: %v", err)
	}

	evt, ok := auditor.lastOf("terminal.end_requested")
	if !ok {
		t.Fatal("no terminal.end_requested recorded")
	}

	if evt.Outcome == nil || evt.Outcome.Terminal == nil ||
		evt.Outcome.Terminal.Event != audit.TerminalEndRequested {
		t.Errorf("outcome = %+v, want an end_requested event", evt.Outcome)
	}
}

// TestAudit_EveryEventNamesTheContainer: each record is filed under the container's name as well as
// its ID. An Activity row that names only a 64-character ID tells an operator nothing about which
// workload a shell was opened in.
func TestAudit_EveryEventNamesTheContainer(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	second, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: att.SessionID,
		Takeover:  true,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	mgr.Detach(att.SessionID, second.ID, "client_disconnected")

	err = mgr.RecordEndRequest(
		context.Background(), aliceIdent, att.SessionID, audit.ResultSuccess, nil,
	)
	if err != nil {
		t.Fatalf("RecordEndRequest: %v", err)
	}

	closeErr := mgr.Close(context.Background())
	if closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}

	for _, action := range []string{
		"terminal.start",
		"terminal.attach",
		"terminal.detach",
		"terminal.end_requested",
		"terminal.end",
	} {
		evt, ok := auditor.lastOf(action)
		if !ok {
			t.Errorf("no %s recorded", action)

			continue
		}

		if evt.TargetName != testContainerID+"-name" {
			t.Errorf(
				"%s target name = %q, want %q",
				action,
				evt.TargetName,
				testContainerID+"-name",
			)
		}
	}
}

// TestAudit_EndRecordsTheProcessOutcome: the end record says what the agent said became of the
// process. An agent that predates the field says nothing — with a nil exit code, which proves
// nothing either — and that is recorded as unknown, never as exited or running.
func TestAudit_EndRecordsTheProcessOutcome(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		reported wire.ProcessOutcome
		want     audit.ProcessOutcome
	}{
		{"an older agent", "", audit.ProcessUnknown},
		{"exited", wire.ProcessExited, audit.ProcessExited},
		{"still running", wire.ProcessRunning, audit.ProcessRunning},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			mgr, fake, auditor := setupManager(t, enabledCfg())

			att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

			endErr := mgr.End(context.Background(), aliceIdent, att.SessionID)
			if endErr != nil {
				t.Fatalf("End: %v", endErr)
			}

			awaitKind(t, att)

			fake.deliver(t, att.SessionID, envelopeOf(wire.TypeTerminalEnd, wire.TerminalEndPayload{
				SessionID:      att.SessionID,
				Reason:         "stopped",
				ProcessOutcome: tc.reported,
			}))
			waitForNoSessions(t, mgr)

			closeErr := mgr.Close(context.Background())
			if closeErr != nil {
				t.Fatalf("Close: %v", closeErr)
			}

			end, ok := auditor.lastOf("terminal.end")
			if !ok {
				t.Fatal("no terminal.end recorded")
			}

			if end.Outcome == nil || end.Outcome.Terminal == nil ||
				end.Outcome.Terminal.ProcessOutcome != tc.want {
				t.Errorf("end outcome = %+v, want process outcome %q", end.Outcome, tc.want)
			}

			if outcome, _ := detailsOf(t, &end)["processOutcome"].(string); outcome != string(
				tc.want,
			) {
				t.Errorf("details process outcome = %q, want %q", outcome, tc.want)
			}
		})
	}
}

// TestAudit_EndWaitExpiryRecordsUnknown: an operator's end that the agent never answers is closed
// out on the controller's own account once its wait expires, and nothing reported the process's
// fate.
func TestAudit_EndWaitExpiryRecordsUnknown(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	endErr := mgr.End(context.Background(), aliceIdent, att.SessionID)
	if endErr != nil {
		t.Fatalf("End: %v", endErr)
	}

	// No terminal.end is delivered: the session ends when the controller's wait for it expires,
	// five seconds on, so the wait here allows for that and a margin.
	testsync.WaitFor(t, 2*terminalWaitTimeout, "the end wait to expire", func() bool {
		return len(mgr.Sessions(context.Background())) == 0
	})

	closeErr := mgr.Close(context.Background())
	if closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}

	end, ok := auditor.lastOf("terminal.end")
	if !ok {
		t.Fatal("no terminal.end recorded")
	}

	if end.Outcome == nil || end.Outcome.Terminal == nil ||
		end.Outcome.Terminal.ProcessOutcome != audit.ProcessUnknown {
		t.Errorf("end outcome = %+v, want process outcome unknown", end.Outcome)
	}
}
