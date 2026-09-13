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

package hub

import (
	"context"
	"fmt"

	"github.com/leinardi/runhold/internal/transport/wire"
)

// RegisterPending registers a channel that will receive the action.result for envelopeID.
// The caller must call UnregisterPending when done (e.g. on timeout).
func (hub *Hub) RegisterPending(envelopeID string, resultCh chan wire.ActionResultPayload) {
	hub.pendingMu.Lock()
	defer hub.pendingMu.Unlock()

	hub.pending[envelopeID] = resultCh
}

// UnregisterPending removes the pending channel for envelopeID.
func (hub *Hub) UnregisterPending(envelopeID string) {
	hub.pendingMu.Lock()
	defer hub.pendingMu.Unlock()

	delete(hub.pending, envelopeID)
}

// Send queues an envelope for delivery to the given agent.
// Returns an error if the agent is not connected or the send buffer is full.
// Messages are dropped (not buffered to disk) when the buffer is full; callers
// should treat ErrAgentSendBufferFull as transient.
func (hub *Hub) Send(agentID string, env *wire.Envelope) error {
	hub.mu.RLock()
	sess, ok := hub.sessions[agentID]
	hub.mu.RUnlock()

	if !ok {
		return fmt.Errorf("send to agent %q: %w", agentID, ErrAgentNotConnected)
	}

	return enqueue(sess, env)
}

// enqueue performs Send's non-blocking hand-off to a specific session's write loop. Taking the
// session explicitly (rather than resolving it from agentID) lets the register-and-send helpers
// bind an entry's owner to the exact session they dispatch on.
func enqueue(sess *session, env *wire.Envelope) error {
	// A closed session must never report a successful send: once the write loop has exited, a
	// frame accepted into the buffered sendCh is one nothing will ever flush. Testing done in
	// its own select first makes "session closed" win deterministically over the buffered-send
	// path, which a combined select would otherwise pick at random when both are ready.
	select {
	case <-sess.done:
		return fmt.Errorf("send to agent %q: %w", sess.agentID, ErrAgentSessionClosed)
	default:
	}

	select {
	case sess.sendCh <- *env:
		return nil
	case <-sess.done:
		return fmt.Errorf("send to agent %q: %w", sess.agentID, ErrAgentSessionClosed)
	default:
		return fmt.Errorf("send to agent %q: %w", sess.agentID, ErrAgentSendBufferFull)
	}
}

// SendWait queues an envelope for delivery to the given agent, blocking until the session's
// send buffer has room, the agent session closes, or ctx is canceled. Unlike Send, it never
// drops a message on a full buffer: used for terminal.input/resize (D2), where losing a
// keystroke or resize is worse than the caller waiting briefly.
func (hub *Hub) SendWait(ctx context.Context, agentID string, env *wire.Envelope) error {
	hub.mu.RLock()
	sess, ok := hub.sessions[agentID]
	hub.mu.RUnlock()

	if !ok {
		return fmt.Errorf("send to agent %q: %w", agentID, ErrAgentNotConnected)
	}

	// Two conditions that must beat the buffered-send path, tested one at a time so each wins
	// deterministically — in a combined select, a ready send case is chosen at random against them.
	//
	// A caller that had already gone away before it got here must never have its frame sent: the
	// keystroke of an abandoned terminal session would otherwise reach the agent about half the
	// time. And a closed session must never report a successful send, for the reason enqueue gives:
	// a frame accepted into the buffer of a session whose write loop has exited is one nothing will
	// ever flush.
	//
	// What this cannot decide is a context canceled while this call is already blocked below.
	// Cancellation and the frame entering the queue are then concurrent events with no order
	// between them to preserve — a lock shared with the canceller would only move where the coin is
	// flipped, not remove it — so the guarantee offered is the one a caller can reason about:
	// cancel before the call and nothing is sent.
	select {
	case <-ctx.Done():
		return fmt.Errorf("send to agent %q: %w", agentID, ctx.Err())
	default:
	}

	select {
	case <-sess.done:
		return fmt.Errorf("send to agent %q: %w", agentID, ErrAgentSessionClosed)
	default:
	}

	select {
	case sess.sendCh <- *env:
		return nil
	case <-sess.done:
		return fmt.Errorf("send to agent %q: %w", agentID, ErrAgentSessionClosed)
	case <-ctx.Done():
		return fmt.Errorf("send to agent %q: %w", agentID, ctx.Err())
	}
}

func (hub *Hub) completePending(envelopeID string, result wire.ActionResultPayload) {
	hub.pendingMu.Lock()
	resultCh, ok := hub.pending[envelopeID]
	hub.pendingMu.Unlock()

	if !ok {
		return
	}

	select {
	case resultCh <- result:
	default:
	}
}
