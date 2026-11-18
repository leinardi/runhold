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
	"log/slog"
	"sync/atomic"

	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// PendingOutcome is how a pending action entry finished. Each entry finishes exactly once.
type PendingOutcome int32

const (
	// pendingOpen is an entry nothing has finished yet.
	pendingOpen PendingOutcome = iota
	// OutcomeResult means the owning session delivered the agent's answer.
	OutcomeResult
	// OutcomeDisconnected means the owning session ended before an answer arrived. The action
	// was sent, so whether it took effect is unknown.
	OutcomeDisconnected
	// OutcomeTimeout means the waiter's action budget expired first.
	OutcomeTimeout
	// OutcomeCanceled means the waiter's context ended first.
	OutcomeCanceled
)

// PendingEntry is one action request awaiting its result, bound to the session it was sent on.
//
// Three parties can end the wait: the owning session delivering the answer, the owning session's
// teardown, and the waiter itself giving up. They race, and the answer has to be a rule rather
// than whichever channel a select happens to pick, so every one of them finishes the entry through
// the same compare-and-set and only the first wins. An accepted result therefore always beats a
// later teardown, timeout or cancellation.
type PendingEntry struct {
	envelopeID string
	owner      *session
	state      atomic.Int32
	done       chan struct{}
	// result is written by the winning finish before done is closed, and read only after it.
	result wire.ActionResultPayload
	// anyOwner lets any current session finish the entry. Only the test barrier sets it: no
	// production path constructs an entry without the session it was sent on.
	anyOwner bool
}

func newPendingEntry(envelopeID string, owner *session) *PendingEntry {
	return &PendingEntry{envelopeID: envelopeID, owner: owner, done: make(chan struct{})}
}

// Done is closed once the entry has finished, whoever finished it.
func (entry *PendingEntry) Done() <-chan struct{} {
	return entry.done
}

// Finish ends the entry with outcome unless something already ended it, and reports whether this
// call won. A waiter giving up calls it with OutcomeTimeout or OutcomeCanceled; when it loses, the
// entry's real outcome is available from Outcome.
func (entry *PendingEntry) Finish(outcome PendingOutcome) bool {
	return entry.finish(outcome, wire.ActionResultPayload{})
}

// Outcome waits for the entry to finish and returns how, with the agent's answer when the outcome
// is OutcomeResult.
func (entry *PendingEntry) Outcome() (PendingOutcome, wire.ActionResultPayload) {
	<-entry.done

	return PendingOutcome(entry.state.Load()), entry.result
}

func (entry *PendingEntry) finish(outcome PendingOutcome, result wire.ActionResultPayload) bool {
	if !entry.state.CompareAndSwap(int32(pendingOpen), int32(outcome)) {
		return false
	}

	entry.result = result
	close(entry.done)

	return true
}

// RegisterAndSend registers a pending entry for env and enqueues env on the agent's current
// session, as one step under the hub lock: the entry's owner is always the session the frame went
// out on. Resolving the session, registering and sending separately would let an agent reconnect
// in between, leaving an entry owned by one session while its frame went to another — and then
// the wrong session's teardown, or neither, would end the wait.
//
// When the enqueue fails nothing reached the agent, so the entry is removed and the error is a
// plain send failure. Otherwise the caller must call ReleasePending once it is done with the
// entry.
func (hub *Hub) RegisterAndSend(agentID string, env *wire.Envelope) (*PendingEntry, error) {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	sess, ok := hub.sessions[agentID]
	if !ok {
		return nil, fmt.Errorf("send to agent %q: %w", agentID, ErrAgentNotConnected)
	}

	entry := newPendingEntry(env.ID, sess)

	hub.pendingMu.Lock()
	hub.pending[env.ID] = entry
	hub.pendingMu.Unlock()

	if hub.beforeEnqueue != nil {
		hub.beforeEnqueue()
	}

	err := enqueue(sess, env)
	if err != nil {
		hub.ReleasePending(entry)

		return nil, err
	}

	return entry, nil
}

// ReleasePending removes entry from the pending table, if it is still the one registered under
// its envelope ID. A result arriving afterwards is logged and dropped.
func (hub *Hub) ReleasePending(entry *PendingEntry) {
	hub.pendingMu.Lock()
	defer hub.pendingMu.Unlock()

	if hub.pending[entry.envelopeID] == entry {
		delete(hub.pending, entry.envelopeID)
	}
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

// completePending finishes the pending entry for envelopeID with result, but only when sess is the
// session the action was sent on.
//
// A result from any other session — a replacement that reconnected, or a stale socket — is not
// the owner's answer: the entry stays pending, to be finished by its owner's result, its owner's
// teardown or its budget. A result for an entry that already finished, or that nobody is waiting
// for, is dropped. Both are logged with the operation ID, since either means an agent's answer was
// not recorded.
func (hub *Hub) completePending(sess *session, envelopeID string, result wire.ActionResultPayload) {
	hub.pendingMu.Lock()
	entry, found := hub.pending[envelopeID]
	hub.pendingMu.Unlock()

	log := logger.L().With(
		slog.String("operation_id", envelopeID),
		slog.String("agent_id", sess.agentID),
		slog.String("session_id", sess.sessionID),
	)

	if !found {
		log.Info("dropping action result nobody is waiting for")

		return
	}

	if !entry.anyOwner && entry.owner != sess {
		log.Warn("dropping action result from a session the action was not sent on",
			slog.String("owner_session_id", entry.owner.sessionID))

		return
	}

	if !entry.finish(OutcomeResult, result) {
		log.Info("dropping action result for an action that already ended",
			slog.Int("outcome", int(entry.state.Load())))
	}
}

// finishSessionEntries ends every pending entry sess owns as OutcomeDisconnected. It runs in the
// session's teardown, after its done channel has closed, so no entry can be registered on sess
// after the sweep: a RegisterAndSend that loses that race fails its enqueue and removes its own
// entry. Entries owned by any other session — a replacement included — are left alone.
func (hub *Hub) finishSessionEntries(sess *session) {
	hub.pendingMu.Lock()

	owned := make([]*PendingEntry, 0)

	for _, entry := range hub.pending {
		if entry.owner == sess {
			owned = append(owned, entry)
		}
	}

	hub.pendingMu.Unlock()

	for _, entry := range owned {
		entry.Finish(OutcomeDisconnected)
	}
}
