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
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/terminal"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestInput_StaleAttachmentIsRefused pins that a replaced connection cannot keep typing into the
// session it lost.
func TestInput_StaleAttachmentIsRefused(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	_, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Takeover:  true,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	inputErr := mgr.Input(context.Background(), first.SessionID, first.ID, []byte("ls"))
	if !errors.Is(inputErr, terminal.ErrStaleAttachment) {
		t.Errorf("Input error = %v, want ErrStaleAttachment", inputErr)
	}

	resizeErr := mgr.Resize(context.Background(), first.SessionID, first.ID, 100, 40)
	if !errors.Is(resizeErr, terminal.ErrStaleAttachment) {
		t.Errorf("Resize error = %v, want ErrStaleAttachment", resizeErr)
	}
}

// TestInput_OutboundQueueFullIsReported covers a saturated agent socket: the chunk is refused
// rather than absorbed, so the browser can say the input was dropped.
func TestInput_OutboundQueueFullIsReported(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	fake.mu.Lock()
	fake.sendWaitBlock = make(chan struct{})
	fake.mu.Unlock()

	t.Cleanup(func() {
		fake.mu.Lock()
		close(fake.sendWaitBlock)
		fake.mu.Unlock()
	})

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	// 256 queued plus the one the sender is holding; the next has nowhere to go.
	var lastErr error

	for range 300 {
		lastErr = mgr.Input(context.Background(), att.SessionID, att.ID, []byte("x"))
		if lastErr != nil {
			break
		}
	}

	if !errors.Is(lastErr, terminal.ErrOutboundFull) {
		t.Fatalf("Input error = %v, want ErrOutboundFull", lastErr)
	}
}

// TestInput_AdmittedBeforeReplacementIsStillDelivered pins the linearization rule from D2: input
// admitted before a replacement may still reach the agent, and input ordered after it may not.
// Absolute prevention would need generation fencing on the agent side.
func TestInput_AdmittedBeforeReplacementIsStillDelivered(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	inputErr := mgr.Input(context.Background(), first.SessionID, first.ID, []byte("early"))
	if inputErr != nil {
		t.Fatalf("Input: %v", inputErr)
	}

	testsync.WaitFor(t, terminalWaitTimeout, "the first input to reach the agent", func() bool {
		return len(fake.sendWaitEnvelopes()) > 0
	})

	_, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Takeover:  true,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	// Admitted before the replacement was discarded: the input the first attachment sent while it
	// still held the session must reach the agent.
	waitForInput(t, fake, "early")
}

// TestInput_QueuedForAnOldGenerationIsPurged is the other half of the rule: what the displaced
// attachment had queued but not yet sent never reaches the agent.
func TestInput_QueuedForAnOldGenerationIsPurged(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	fake.mu.Lock()
	fake.sendWaitBlock = make(chan struct{})
	fake.mu.Unlock()

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	// The first chunk is taken by the sender and blocks there; the rest queue behind it.
	for range 5 {
		inputErr := mgr.Input(context.Background(), first.SessionID, first.ID, []byte("stale"))
		if inputErr != nil {
			t.Fatalf("Input: %v", inputErr)
		}
	}

	_, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Takeover:  true,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	fake.mu.Lock()
	close(fake.sendWaitBlock)
	fake.sendWaitBlock = nil
	fake.mu.Unlock()

	// Give the sender time to drain whatever survived, then count.
	time.Sleep(200 * time.Millisecond)

	stale := 0

	for _, env := range fake.sendWaitEnvelopes() {
		if env.Type != wire.TypeTerminalInput {
			continue
		}

		var payload wire.TerminalInputPayload

		if json.Unmarshal(env.Payload, &payload) == nil && string(payload.Data) == "stale" {
			stale++
		}
	}

	// At most the one the sender already held when the replacement happened; the queued rest is
	// purged, and its in-flight context is canceled.
	if stale > 1 {
		t.Errorf("stale input envelopes delivered = %d, want at most 1 (the in-flight one)", stale)
	}
}
