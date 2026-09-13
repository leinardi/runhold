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
)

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
