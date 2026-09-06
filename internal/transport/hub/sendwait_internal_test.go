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
	"errors"
	"testing"

	"github.com/leinardi/runhold/internal/transport/wire"
)

// A closed session with room in its buffer is the case a single select decides by coin toss: the
// send case is ready, and so is sess.done. Accepting the frame would report a delivery that can
// never happen — the write loop that would have flushed it has already exited — so done has to win
// every time, which is what enqueue does for Send and what SendWait now does too.
func TestSendWait_ClosedSessionWithRoomIsNotAccepted(t *testing.T) {
	t.Parallel()

	const agentID = "sendwait-closed"

	sess := &session{
		agentID: agentID,
		sendCh:  make(chan wire.Envelope, 1),
		done:    make(chan struct{}),
	}
	close(sess.done)

	agentHub := &Hub{sessions: map[string]*session{agentID: sess}}

	err := agentHub.SendWait(context.Background(), agentID, &wire.Envelope{Type: wire.TypePing})
	if !errors.Is(err, ErrAgentSessionClosed) {
		t.Errorf("SendWait on a closed session = %v, want %v", err, ErrAgentSessionClosed)
	}

	if len(sess.sendCh) != 0 {
		t.Error("a frame was queued on a closed session; nothing will ever flush it")
	}
}

// The cancellation counterpart: a caller that had already gone away before it got here must not
// have its frame queued, buffer room or not.
func TestSendWait_CanceledCallerWithRoomIsNotAccepted(t *testing.T) {
	t.Parallel()

	const agentID = "sendwait-canceled"

	sess := &session{
		agentID: agentID,
		sendCh:  make(chan wire.Envelope, 1),
		done:    make(chan struct{}),
	}

	agentHub := &Hub{sessions: map[string]*session{agentID: sess}}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := agentHub.SendWait(ctx, agentID, &wire.Envelope{Type: wire.TypePing})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("SendWait for a canceled caller = %v, want context.Canceled", err)
	}

	if len(sess.sendCh) != 0 {
		t.Error("a frame was queued for a caller that had already gone away")
	}
}
