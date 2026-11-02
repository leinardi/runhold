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

	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/terminal"
)

// TestAttach_ReplaysBufferedOutput is what "resumable" means: output that arrived while nobody was
// looking is still there when someone comes back.
func TestAttach_ReplaysBufferedOutput(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	mgr.Detach(first.SessionID, first.ID, "client_disconnected")

	fake.deliver(t, first.SessionID, outputEnv(first.SessionID, []byte("while-detached")))

	second, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	attached := awaitFrame(t, second, 3*time.Second)
	if attached.Kind != terminal.FrameAttached {
		t.Fatalf("first frame kind = %q, want attached", attached.Kind)
	}

	if attached.ReplayTruncated {
		t.Error("replayTruncated set for a session well under the buffer size")
	}

	output := awaitFrame(t, second, 3*time.Second)
	if string(output.Data) != "while-detached" {
		t.Errorf("replayed output = %q, want %q", output.Data, "while-detached")
	}
}

// TestAttach_NudgesResizeTwice pins the redraw nudge: a full-screen program only repaints when the
// size changes, and after a re-attach the size is the size it already had.
func TestAttach_NudgesResizeTwice(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)
	mgr.Detach(first.SessionID, first.ID, "client_disconnected")

	_, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Cols:      100,
		Rows:      40,
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	rows := waitForResizeRows(t, fake, 2)
	if rows[0] != 41 || rows[1] != 40 {
		t.Errorf("resize rows = %v, want [41 40]", rows)
	}
}

// TestAttach_StartingIsRefused: there is nothing to attach to until the agent reports the shell.
func TestAttach_StartingIsRefused(t *testing.T) {
	t.Parallel()

	mgr, _, _ := setupManager(t, enabledCfg())

	att := startSession(t, mgr, aliceIdent, testContainerID)

	_, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: att.SessionID,
	})
	if !errors.Is(err, terminal.ErrSessionStarting) {
		t.Fatalf("Attach error = %v, want ErrSessionStarting", err)
	}
}

// TestAttach_OwnershipIsTheIdentityPair pins that ownership is (source, actor): a different actor
// is refused, and so is the same actor arriving through a different authentication source.
func TestAttach_OwnershipIsTheIdentityPair(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)
	mgr.Detach(att.SessionID, att.ID, "client_disconnected")

	for _, ident := range []identity.Identity{bobIdent, aliceViaToken} {
		_, err := mgr.Attach(context.Background(), ident, terminal.AttachParams{
			SessionID: att.SessionID,
		})
		if !errors.Is(err, terminal.ErrNotOwner) {
			t.Errorf("Attach as %s/%s error = %v, want ErrNotOwner", ident.Source, ident.Actor, err)
		}
	}
}

// TestAttach_LiveAttachmentNeedsTakeover is the fencing rule: a live attachment is never displaced
// by a stranger, only by the client that holds it or by an explicit takeover. Without it, two tabs
// would replace each other forever.
func TestAttach_LiveAttachmentNeedsTakeover(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	_, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
	})
	if !errors.Is(err, terminal.ErrAlreadyAttached) {
		t.Fatalf("Attach error = %v, want ErrAlreadyAttached", err)
	}

	// The same client reconnecting names what it held: admitted, and recorded as sameClient.
	same, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID:            first.SessionID,
		PreviousAttachmentID: first.ID,
		Cols:                 80,
		Rows:                 24,
	})
	if err != nil {
		t.Fatalf("same-client Attach: %v", err)
	}

	attachEvt, _ := auditor.lastOf("terminal.attach")
	if same, _ := detailsOf(t, &attachEvt)["sameClient"].(bool); !same {
		t.Error("sameClient not recorded for a reconnect naming its own attachment")
	}

	// A different connection has to claim it explicitly.
	_, err = mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
	})
	if !errors.Is(err, terminal.ErrAlreadyAttached) {
		t.Fatalf("Attach error = %v, want ErrAlreadyAttached", err)
	}

	third, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Takeover:  true,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("takeover Attach: %v", err)
	}

	if third.ID == same.ID {
		t.Error("takeover reused the displaced attachment's ID")
	}

	attachEvt, _ = auditor.lastOf("terminal.attach")
	if superseded, _ := detailsOf(t, &attachEvt)["superseded"].(bool); !superseded {
		t.Error("superseded not recorded for a takeover")
	}

	// The displaced connection is told why, and no detach record is written for a replacement.
	exit, _ := awaitKind(t, same)
	if exit.Reason != "superseded" {
		t.Errorf("displaced attachment exit reason = %q, want superseded", exit.Reason)
	}

	if auditor.countOf("terminal.detach") != 0 {
		t.Errorf("terminal.detach records = %d, want 0 for replacements",
			auditor.countOf("terminal.detach"))
	}
}

// TestAttach_AfterAnOrdinaryDropIsAdmitted is the resume path itself: a browser that lost its
// socket comes back naming the attachment it held, and is attached.
//
// Remembering an ordinary drop as an abort would answer this — every reconnect the frontend
// makes — with "your attachment was aborted" instead, and no session could ever be resumed.
func TestAttach_AfterAnOrdinaryDropIsAdmitted(t *testing.T) {
	t.Parallel()

	for _, reason := range []string{"client_disconnected", "read_deadline"} {
		t.Run(reason, func(t *testing.T) {
			t.Parallel()

			mgr, fake, _ := setupManager(t, enabledCfg())

			first := startAndAwaitStarted(t, mgr, fake, aliceIdent)
			mgr.Detach(first.SessionID, first.ID, reason)

			second, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
				SessionID:            first.SessionID,
				PreviousAttachmentID: first.ID,
				Cols:                 80,
				Rows:                 24,
			})
			if err != nil {
				t.Fatalf("Attach after %s: %v", reason, err)
			}

			if second.ID == first.ID {
				t.Error("the reconnect reused the dropped attachment's ID")
			}
		})
	}
}

// TestAttach_PreviousAbortedReportsWhy covers the client that comes back with the ID that was
// taken from it: it learns it was superseded, rather than a generic conflict it cannot act on.
func TestAttach_PreviousAbortedReportsWhy(t *testing.T) {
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
		t.Fatalf("takeover Attach: %v", err)
	}

	_, err = mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID:            first.SessionID,
		PreviousAttachmentID: first.ID,
	})

	var aborted *terminal.PreviousAbortedError
	if !errors.As(err, &aborted) {
		t.Fatalf("Attach error = %v, want PreviousAbortedError", err)
	}

	if aborted.Reason != "superseded" {
		t.Errorf("abort reason = %q, want superseded", aborted.Reason)
	}
}

// TestAttach_AuditFailureLeavesTheOldAttachment is the two-phase attach's whole point: the
// replacement only becomes real once the record is written.
func TestAttach_AuditFailureLeavesTheOldAttachment(t *testing.T) {
	t.Parallel()

	mgr, fake, auditor := setupManager(t, enabledCfg())

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	auditor.failNext("terminal.attach", 1)

	_, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Takeover:  true,
	})
	if err == nil {
		t.Fatal("Attach succeeded despite a failing audit write")
	}

	select {
	case <-first.Abort:
		t.Error("the existing attachment was aborted by a failed attach")
	default:
	}

	// The pending marker must have been released, or the next attach would see ErrAlreadyAttached
	// forever.
	_, err = mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Takeover:  true,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("Attach after a released reservation: %v", err)
	}
}

// TestAttach_ReplayTruncatedIsReported: the browser is told when earlier output is gone rather
// than shown a replay that silently begins mid-stream.
func TestAttach_ReplayTruncatedIsReported(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	first := startAndAwaitStarted(t, mgr, fake, aliceIdent)

	// Delivered while attached and read to the end, so the log provably holds every byte before
	// the re-attach asks whether anything was dropped.
	const (
		chunkSize = 64 * 1024
		chunks    = 6
	)

	chunk := make([]byte, chunkSize)
	for range chunks {
		fake.deliver(t, first.SessionID, outputEnv(first.SessionID, chunk))
	}

	read := 0
	for read < chunkSize*chunks {
		frame := awaitFrame(t, first, 5*time.Second)
		if frame.Kind == terminal.FrameOutput {
			read += len(frame.Data)
		}
	}

	mgr.Detach(first.SessionID, first.ID, "client_disconnected")

	second, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: first.SessionID,
		Cols:      80,
		Rows:      24,
	})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	attached := awaitFrame(t, second, 3*time.Second)
	if !attached.ReplayTruncated {
		t.Error("replayTruncated not reported after more output than the buffer holds")
	}
}

// TestAttach_ClosingIsRefused pins D5's decision order: an attach landing during the orderly-end
// window is refused rather than admitted, audited, and immediately shut down.
func TestAttach_ClosingIsRefused(t *testing.T) {
	t.Parallel()

	mgr, fake, _ := setupManager(t, enabledCfg())

	att := startAndAwaitStarted(t, mgr, fake, aliceIdent)
	mgr.Detach(att.SessionID, att.ID, "client_disconnected")

	closed := make(chan error, 1)

	go func() { closed <- mgr.Close(context.Background()) }()

	// Close is asynchronous, so wait until it has actually taken effect — a refused Start is the
	// observable proof of that — before asking what an attach does.
	waitForClosing(t, mgr)

	attached, err := mgr.Attach(context.Background(), aliceIdent, terminal.AttachParams{
		SessionID: att.SessionID,
		Cols:      80,
		Rows:      24,
	})
	if attached != nil {
		t.Fatal("an attach was admitted while the manager was closing")
	}

	if !errors.Is(err, terminal.ErrClosing) && !errors.Is(err, terminal.ErrSessionNotFound) &&
		!errors.Is(err, terminal.ErrSessionEnding) {
		t.Errorf("Attach error = %v, want ErrClosing, ErrSessionEnding or ErrSessionNotFound", err)
	}

	closeErr := <-closed
	if closeErr != nil {
		t.Errorf("Close: %v", closeErr)
	}
}
