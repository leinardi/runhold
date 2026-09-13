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

	"github.com/leinardi/runhold/internal/terminal"
	"github.com/leinardi/runhold/internal/transport/wire"
)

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
