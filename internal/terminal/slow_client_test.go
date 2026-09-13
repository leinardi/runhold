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
)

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
