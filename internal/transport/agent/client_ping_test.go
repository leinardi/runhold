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

package agent

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/transport/wire"
)

// capturedReply records what handlePing handed to its send function.
type capturedReply struct {
	kind    wire.MessageType
	payload any
	calls   int
}

func (rec *capturedReply) send(kind wire.MessageType, payload any) error {
	rec.kind = kind
	rec.payload = payload
	rec.calls++

	return nil
}

func TestHandlePing_AnswersWithPongEchoingTheSendTime(t *testing.T) {
	sentAt := time.Date(2026, 9, 4, 10, 0, 0, 0, time.UTC)

	raw, err := json.Marshal(wire.PingPayload{SentAt: sentAt})
	if err != nil {
		t.Fatalf("marshal ping: %v", err)
	}

	rec := &capturedReply{}

	handlePing(&wire.Envelope{Type: wire.TypePing, ID: "ping-1", Payload: raw}, rec.send)

	if rec.calls != 1 {
		t.Fatalf("reply sent %d times, want exactly one pong", rec.calls)
	}

	if rec.kind != wire.TypePong {
		t.Errorf("replied with %q, want %q", rec.kind, wire.TypePong)
	}

	pong, ok := rec.payload.(wire.PingPayload)
	if !ok {
		t.Fatalf("reply payload is %T, want wire.PingPayload", rec.payload)
	}

	if !pong.SentAt.Equal(sentAt) {
		t.Errorf("echoed sentAt %s, want %s", pong.SentAt, sentAt)
	}
}

// TestHandlePing_AnswersEvenWhenThePayloadIsUnreadable: the controller counts silence as a missed
// pong and closes the session after two, so a payload this build cannot decode must still be
// answered. The envelope ID is what correlates the pair; the timestamp is only diagnostics.
func TestHandlePing_AnswersEvenWhenThePayloadIsUnreadable(t *testing.T) {
	rec := &capturedReply{}
	handlePing(
		&wire.Envelope{Type: wire.TypePing, ID: "ping-2", Payload: json.RawMessage(`"nonsense"`)},
		rec.send,
	)

	if rec.calls != 1 {
		t.Fatalf("reply sent %d times, want a pong despite the malformed payload", rec.calls)
	}

	if rec.kind != wire.TypePong {
		t.Errorf("replied with %q, want %q", rec.kind, wire.TypePong)
	}
}

func TestHeartbeatEvery_UsesTheConfiguredIntervalAndFallsBackToTheDefault(t *testing.T) {
	configured := (&Client{}).WithHeartbeatInterval(7 * time.Second)
	if heartbeatEvery(configured.heartbeatInterval) != 7*time.Second {
		t.Errorf("heartbeatEvery = %s, want the configured 7s",
			heartbeatEvery(configured.heartbeatInterval))
	}

	// A zero from an unset config must not reach time.NewTicker, which panics on it.
	unset := (&Client{}).WithHeartbeatInterval(0)
	if heartbeatEvery(unset.heartbeatInterval) != defaultHeartbeatInterval {
		t.Errorf("heartbeatEvery = %s, want the %s default when nothing was configured",
			heartbeatEvery(unset.heartbeatInterval), defaultHeartbeatInterval)
	}
}

// TestCapabilityBudget_NeverDisplacesTheNextHeartbeat: the evaluation runs inline in sendHeartbeat,
// and the cadence is now operator-set with a 5s floor. A fixed 10s ceiling alone would let a slow
// Compose probe push past the next tick at the low end of that range, and an agent that stops
// heartbeating is marked degraded over an unanswerable question about Compose.
func TestCapabilityBudget_NeverDisplacesTheNextHeartbeat(t *testing.T) {
	cases := []struct {
		interval time.Duration
		want     time.Duration
	}{
		{interval: 5 * time.Second, want: 2500 * time.Millisecond},
		{interval: 15 * time.Second, want: 7500 * time.Millisecond},
		{interval: 30 * time.Second, want: composeCapabilityTimeout},
		{interval: 10 * time.Minute, want: composeCapabilityTimeout},
	}

	for _, tc := range cases {
		got := capabilityBudget(tc.interval)
		if got != tc.want {
			t.Errorf("capabilityBudget(%s) = %s, want %s", tc.interval, got, tc.want)
		}

		if got >= tc.interval {
			t.Errorf("capabilityBudget(%s) = %s, which would displace the next heartbeat",
				tc.interval, got)
		}
	}
}
