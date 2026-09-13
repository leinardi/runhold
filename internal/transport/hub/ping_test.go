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

package hub_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// announcePingPong dials an agent session and says Hello at a protocol version that answers pongs,
// which is what makes the hub probe it at all — see wire.ProtocolVersionPingPong.
func announcePingPong(
	ctx context.Context,
	t *testing.T,
	serverURL, agentID string,
) *websocket.Conn {
	t.Helper()

	conn := dialAgent(ctx, t, serverURL, agentID)

	sendEnvelope(ctx, t, conn, wire.TypeHello, wire.HelloPayload{
		Hostname:        "hub-test-host",
		DockerAvailable: true,
		ProtocolVersion: wire.ProtocolVersionPingPong,
	})

	return conn
}

// TestPingLoop_ClosesSessionOfSilentAgent is the whole point of the liveness probe: an agent whose
// socket still accepts writes but never answers is indistinguishable from a healthy one until the
// controller asks a question of its own. Two unanswered probes must end the session, so the ordinary
// teardown path marks the agent offline instead of leaving it listed online indefinitely.
func TestPingLoop_ClosesSessionOfSilentAgent(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(
		t,
		hubServerOptions{
			hubOptions: []hub.Option{hub.WithPingConfig(100*time.Millisecond, 40*time.Millisecond)},
		},
	)
	srv, agentHub, agentID := fixture.srv, fixture.hub, fixture.agentID

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := announcePingPong(ctx, t, srv.URL, agentID)

	// Read but never answer: the frames arrive, so this is a live TCP connection with a peer that
	// has stopped participating — exactly the half-open case a heartbeat cannot detect.
	for {
		var env wire.Envelope

		err := wsjson.Read(ctx, conn, &env)
		if err != nil {
			break
		}

		if env.Type != wire.TypePing {
			t.Errorf("received %q, want only pings on an idle session", env.Type)
		}
	}

	if ctx.Err() != nil {
		t.Fatal("the hub never closed the session of an agent that answered no pings")
	}

	// The close must feed the existing offline path, not just drop the socket.
	deadline := time.Now().Add(5 * time.Second)

	for {
		sendErr := agentHub.Send(agentID, &wire.Envelope{Type: wire.TypePing})
		if sendErr != nil {
			break
		}

		if time.Now().After(deadline) {
			t.Fatal("the session stayed registered after the hub closed its socket")
		}

		time.Sleep(10 * time.Millisecond)
	}
}

// TestPingLoop_KeepsSessionOfAnsweringAgent is the other half of the contract, and the one that
// matters most in production: an agent that answers must survive indefinitely. A probe that closed
// healthy sessions would turn liveness detection into a reconnect storm on exactly the clusters
// where reconnects are most expensive.
func TestPingLoop_KeepsSessionOfAnsweringAgent(t *testing.T) {
	t.Parallel()

	const pingInterval = 100 * time.Millisecond

	fixture := setupHubServer(
		t,
		hubServerOptions{
			hubOptions: []hub.Option{hub.WithPingConfig(pingInterval, 50*time.Millisecond)},
		},
	)
	srv, agentHub, agentID := fixture.srv, fixture.hub, fixture.agentID

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := announcePingPong(ctx, t, srv.URL, agentID)

	pinged := make(chan struct{}, 1)

	go func() {
		for {
			var env wire.Envelope

			err := wsjson.Read(ctx, conn, &env)
			if err != nil {
				return
			}

			if env.Type != wire.TypePing {
				continue
			}

			select {
			case pinged <- struct{}{}:
			default:
			}

			writeErr := wsjson.Write(ctx, conn, wire.Envelope{
				Type: wire.TypePong,
				ID:   env.ID,
				TS:   time.Now().UTC(),
			})
			if writeErr != nil {
				return
			}
		}
	}()

	select {
	case <-pinged:
	case <-time.After(5 * time.Second):
		t.Fatal("no ping was ever sent to a connected agent")
	}

	// Well past maxMissedPongs worth of probes: if answers were being ignored, the session would
	// already be gone by now.
	time.Sleep(6 * pingInterval)

	err := agentHub.Send(agentID, &wire.Envelope{Type: wire.TypePing, ID: "still-connected"})
	if err != nil {
		t.Fatalf("session of an answering agent was closed: %v", err)
	}
}

// TestPingLoop_ToleratesASingleMissedPong pins maxMissedPongs at two rather than one. A single miss
// is routinely just a busy agent — one persisting a large inventory write is not reading its socket
// at that moment — and closing on it would churn sessions on exactly the clusters where reconnects
// cost the most.
func TestPingLoop_ToleratesASingleMissedPong(t *testing.T) {
	t.Parallel()

	// Deliberately slacker than the other two: with every other pong skipped the miss counter sits
	// at 1 half the time, so one scheduling stall on an *answered* ping would close the session and
	// fail the test. The assertion is about the threshold, not about the cadence.
	const pingInterval = 200 * time.Millisecond

	fixture := setupHubServer(
		t,
		hubServerOptions{
			hubOptions: []hub.Option{hub.WithPingConfig(pingInterval, 100*time.Millisecond)},
		},
	)
	srv, agentHub, agentID := fixture.srv, fixture.hub, fixture.agentID

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := announcePingPong(ctx, t, srv.URL, agentID)

	go func() {
		answer := true

		for {
			var env wire.Envelope

			err := wsjson.Read(ctx, conn, &env)
			if err != nil {
				return
			}

			if env.Type != wire.TypePing {
				continue
			}

			// Every other ping goes unanswered: the miss counter must reach one and reset, never two.
			if answer {
				writeErr := wsjson.Write(ctx, conn, wire.Envelope{
					Type: wire.TypePong,
					ID:   env.ID,
					TS:   time.Now().UTC(),
				})
				if writeErr != nil {
					return
				}
			}

			answer = !answer
		}
	}()

	time.Sleep(10 * pingInterval)

	err := agentHub.Send(agentID, &wire.Envelope{Type: wire.TypePing, ID: "still-connected"})
	if err != nil {
		t.Fatalf("a session that missed alternate pongs was closed: %v", err)
	}
}

// TestPingLoop_LeavesPreV07AgentsAlone: an agent below wire.ProtocolVersionPingPong discards an
// unknown message type, as this protocol requires of it. Reading that silence as a liveness failure
// would put every not-yet-upgraded agent into a permanent close-and-redial loop for the whole of a
// controller-first upgrade — sweeping its live terminals and log streams on every cycle.
func TestPingLoop_LeavesPreV07AgentsAlone(t *testing.T) {
	t.Parallel()

	const pingInterval = 100 * time.Millisecond

	fixture := setupHubServer(
		t,
		hubServerOptions{
			hubOptions: []hub.Option{hub.WithPingConfig(pingInterval, 40*time.Millisecond)},
		},
	)
	srv, agentHub, agentID := fixture.srv, fixture.hub, fixture.agentID

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialAgent(ctx, t, srv.URL, agentID)

	sendEnvelope(ctx, t, conn, wire.TypeHello, wire.HelloPayload{
		Hostname:        "hub-test-host",
		DockerAvailable: true,
		// A Hello from a build that predates the field decodes to exactly this.
		ProtocolVersion: 0,
	})

	// Recorded rather than asserted inside the goroutine: it outlives the test body, and a t.Errorf
	// after the test has finished panics.
	var probed atomic.Bool

	go func() {
		for {
			var env wire.Envelope

			err := wsjson.Read(ctx, conn, &env)
			if err != nil {
				return
			}

			if env.Type == wire.TypePing {
				probed.Store(true)
			}
		}
	}()

	time.Sleep(10 * pingInterval)

	if probed.Load() {
		t.Error("an agent below ProtocolVersionPingPong was sent a ping")
	}

	err := agentHub.Send(agentID, &wire.Envelope{Type: wire.TypePing, ID: "still-connected"})
	if err != nil {
		t.Fatalf("the session of a pre-v0.7 agent was closed: %v", err)
	}
}
