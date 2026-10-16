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

	"github.com/leinardi/runhold/internal/transport/wire"
)

// FrameKind identifies a browser-facing frame the handler must serialize.
type FrameKind string

// Frame kinds handed to the WebSocket handler.
const (
	FrameStarted  FrameKind = "started"
	FrameAttached FrameKind = "attached"
	FrameOutput   FrameKind = "stdout"
	FrameExit     FrameKind = "exit"
	FrameError    FrameKind = "error"
)

// Frame is one browser-facing message. The handler owns the JSON shape; this carries the facts.
type Frame struct {
	Kind FrameKind

	// Offset is the log offset the reader has consumed through after this frame, and the value
	// to pass to Ack once it has actually been written. Only meaningful for FrameOutput.
	Offset uint64

	Data            []byte
	SessionID       string
	AttachmentID    string
	Shell           string
	Tried           []wire.TerminalShellProbe
	Custom          bool
	IdleTimeoutMs   int64
	ReplayTruncated bool
	Reason          string
	ExitCode        *int
	Code            string
	Message         string
}

// outboundEnvelope is one queued controller→agent message. gen ties it to the attachment that
// produced it, so a replacement can purge what the previous attachment had not sent yet; a stop
// envelope carries gen 0 and belongs to the session rather than to any attachment.
type outboundEnvelope struct {
	env wire.Envelope
	gen uint64
	ctx context.Context //nolint:containedctx // the entry is a deferred send; its context is what the sender rechecks before making it
}

// finalFrame is the last frame an attachment receives. A classified failure the agent reported is
// an error frame, not an exit: nothing ran, so there is no exit to report.
func (sess *session) finalFrame() *Frame {
	if sess.endCode != "" {
		return &Frame{
			Kind:      FrameError,
			Code:      sess.endCode,
			Message:   sess.endMessage,
			Tried:     sess.tried,
			SessionID: sess.id,
		}
	}

	return &Frame{
		Kind:      FrameExit,
		Reason:    sess.endReason,
		SessionID: sess.id,
		ExitCode:  sess.exitCode,
	}
}

// enqueueStop puts a terminal.stop at the head of the outbound queue. It jumps the queue because
// what is ahead of it is typing for a session that is over, and it carries no generation because
// it belongs to the session rather than to whichever attachment happens to be current.
func (sess *session) enqueueStop() {
	env, err := buildTerminalStopEnvelope(sess.id)
	if err != nil {
		return
	}

	// Deliberately not opsCtx. Close cancels that before it ends the sessions, and a stop queued
	// under it would be discarded by the sender's recheck — so shutdown would forget every
	// session without ever asking an agent to end it, which is the whole reason StopTerminal runs
	// first. lifecycleCtx is canceled only as the final forced cleanup, after the orderly path
	// has had its budget.
	sess.outbound = append(
		[]outboundEnvelope{{env: env, gen: 0, ctx: sess.mgr.lifecycleCtx}},
		sess.outbound...,
	)
}

// enqueue adds an envelope for the current attachment's generation.
func (sess *session) enqueue(env *wire.Envelope) error {
	if len(sess.outbound) >= outboundQueueSize {
		return ErrOutboundFull
	}

	entry := outboundEnvelope{env: *env, gen: sess.attGen, ctx: sess.mgr.opsCtx}
	if sess.att != nil {
		entry.ctx = sess.attCtx
	}

	sess.outbound = append(sess.outbound, entry)

	return nil
}

// purgeGeneration drops everything the outgoing attachment had queued but not yet handed to the
// sender, and cancels its context so an in-flight send stops too.
//
// The linearization rule this implements: input admitted before a replacement may still reach the
// agent, input ordered after it cannot. Absolute prevention would need generation fencing on the
// agent side.
func (sess *session) purgeGeneration(gen uint64) {
	kept := sess.outbound[:0]

	for _, entry := range sess.outbound {
		if entry.gen != gen {
			kept = append(kept, entry)
		}
	}

	sess.outbound = kept
}

func (sess *session) cancelGeneration() {
	if sess.attCancel != nil {
		sess.attCancel()
		sess.attCancel = nil
	}
}

// runSender is the one goroutine allowed to hand envelopes to the hub for this session. It exists
// so that a blocked SendWait stalls this session's outbound queue and nothing else — not the
// actor, and not another session.
func (sess *session) runSender(lifecycleCtx context.Context) {
	for {
		select {
		case entry := <-sess.sendCh:
			// Rechecked here rather than only at enqueue: an attachment can be replaced while
			// its envelope sits in the queue, and that is exactly the input that must not land.
			if entry.ctx.Err() == nil {
				//nolint:contextcheck // the entry carries the context it was queued under; the
				// sender's own lifecycle context would not cancel with the attachment
				_ = sess.mgr.hub.SendWait(entry.ctx, sess.agentID, &entry.env)
			}

			select {
			case sess.senderDone <- struct{}{}:
			case <-sess.ended:
				return
			case <-lifecycleCtx.Done():
				return
			}
		case <-sess.ended:
			// Without this the sender would park on sendCh for the life of the process,
			// keeping the session — and its pre-allocated 256 KiB output ring — reachable
			// long after the session itself is over.
			return
		case <-lifecycleCtx.Done():
			return
		}
	}
}
