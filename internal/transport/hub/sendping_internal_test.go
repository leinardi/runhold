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
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestSendPing_DistinguishesAFullBufferFromAClosedSession pins the two outcomes pingLoop branches
// on, and they are not interchangeable: a full buffer means this agent is not taking messages and
// counts as a missed probe (wire-protocol.md: "A failure to even queue the ping … counts as a miss
// on the same terms"), while a closed session means the teardown is already under way and must
// produce neither a miss nor a "missed consecutive liveness pongs" warning about a socket nobody
// lost.
func TestSendPing_DistinguishesAFullBufferFromAClosedSession(t *testing.T) {
	t.Parallel()

	sess := &session{
		agentID: "agent-sendping",
		sendCh:  make(chan wire.Envelope, 1),
		done:    make(chan struct{}),
	}

	err := sendPing(sess, time.Now().UTC())
	if err != nil {
		t.Fatalf("first probe on an idle session: %v", err)
	}

	queued := <-sess.sendCh
	if queued.Type != wire.TypePing {
		t.Errorf("queued a %q, want %q", queued.Type, wire.TypePing)
	}

	var payload wire.PingPayload

	unmarshalErr := json.Unmarshal(queued.Payload, &payload)
	if unmarshalErr != nil {
		t.Fatalf("decode ping payload: %v", unmarshalErr)
	}

	if payload.SentAt.IsZero() {
		t.Error("ping carried no sentAt")
	}

	// Saturate: one slot, one unread envelope.
	sess.sendCh <- wire.Envelope{Type: wire.TypePing}

	err = sendPing(sess, time.Now().UTC())
	if !errors.Is(err, ErrAgentSendBufferFull) {
		t.Errorf("probe on a saturated session = %v, want %v", err, ErrAgentSendBufferFull)
	}

	close(sess.done)

	err = sendPing(sess, time.Now().UTC())
	if !errors.Is(err, ErrAgentSessionClosed) {
		t.Errorf("probe on a closed session = %v, want %v", err, ErrAgentSessionClosed)
	}
}
