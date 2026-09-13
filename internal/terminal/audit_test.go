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
