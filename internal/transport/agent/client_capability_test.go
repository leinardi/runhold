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
	"context"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/agent/dockerhealth"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// sentEnvelopes records what the heartbeat loop puts on the wire.
type sentEnvelopes struct {
	mu        sync.Mutex
	heartbeat []wire.HeartbeatPayload
}

func (sent *sentEnvelopes) send(kind wire.MessageType, payload any) error {
	if kind != wire.TypeHeartbeat {
		return nil
	}

	beat, ok := payload.(wire.HeartbeatPayload)
	if !ok {
		return nil
	}

	sent.mu.Lock()
	defer sent.mu.Unlock()

	sent.heartbeat = append(sent.heartbeat, beat)

	return nil
}

func (sent *sentEnvelopes) all() []wire.HeartbeatPayload {
	sent.mu.Lock()
	defer sent.mu.Unlock()

	return append([]wire.HeartbeatPayload(nil), sent.heartbeat...)
}

// capabilityClient is a Client wired with just enough to run its heartbeat loop.
func capabilityClient(t *testing.T, capability CapabilityFunc) *Client {
	t.Helper()

	stub := &stubEngineInfo{}
	stub.set(&dockerclient.EngineInfo{Hostname: "host", EngineVersion: "27.0.0"}, nil)

	return &Client{
		hello:      &wire.HelloPayload{},
		probe:      dockerhealth.NewWithGetter(stub),
		capability: capability,
	}
}

// TestHeartbeatLoop_ReportsCapabilityImmediatelyOnConnect covers the connect-time half of the
// session fence. The controller clears stored capability on every connect, so an agent that waited
// for the first tick would leave a full heartbeat interval — 30 seconds — in which a perfectly
// capable agent reads as not-yet-reported and the console offers nothing at all.
func TestHeartbeatLoop_ReportsCapabilityImmediatelyOnConnect(t *testing.T) {
	sent := &sentEnvelopes{}

	reported := &wire.ComposeCapability{
		Version:            wire.ComposeCapabilityVersion,
		CLIVersion:         "2.40.0",
		CapabilityComplete: true,
	}

	cli := capabilityClient(t, func(context.Context) *wire.ComposeCapability {
		return reported
	})

	// Canceled before the loop starts: whatever it sends, it sent before waiting for a tick.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	cli.heartbeatLoop(ctx, sent.send)

	beats := sent.all()
	if len(beats) != 1 {
		t.Fatalf("sent %d heartbeats, want exactly the immediate one", len(beats))
	}

	if beats[0].Report.Compose == nil {
		t.Fatal("the first heartbeat carried no capability report")
	}

	if beats[0].Report.Compose.CLIVersion != "2.40.0" {
		t.Errorf("cli version = %q, want the reporter's answer",
			beats[0].Report.Compose.CLIVersion)
	}
}

// TestHeartbeatLoop_ASlowReporterDoesNotStopTheHeartbeat covers the other side: an evaluation that
// reads files and shells out must not be able to stop the heartbeat itself, since an agent that
// stopped heartbeating would be marked degraded over what is only an unanswerable question about
// Compose.
func TestHeartbeatLoop_ASlowReporterDoesNotStopTheHeartbeat(t *testing.T) {
	sent := &sentEnvelopes{}

	var deadline time.Time

	cli := capabilityClient(t, func(capCtx context.Context) *wire.ComposeCapability {
		deadline, _ = capCtx.Deadline()

		return nil
	})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	cli.heartbeatLoop(ctx, sent.send)

	beats := sent.all()
	if len(beats) != 1 {
		t.Fatalf("sent %d heartbeats, want the heartbeat to go out regardless", len(beats))
	}

	if beats[0].Report.Compose != nil {
		t.Errorf("capability = %+v, want none when the reporter had no answer",
			beats[0].Report.Compose)
	}

	// The reporter runs under its own deadline rather than the session's, so a hung probe delays
	// one report instead of holding the heartbeat open indefinitely.
	if deadline.IsZero() {
		t.Error("the reporter was given no deadline")
	}

	if until := time.Until(deadline); until > defaultHeartbeatInterval {
		t.Errorf("reporter deadline is %s away, want well under the %s heartbeat interval",
			until, defaultHeartbeatInterval)
	}
}
