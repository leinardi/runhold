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
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// agentConnectedValue reads runhold_agent_connected for agentID, or -1 when the series does
// not exist.
func agentConnectedValue(t *testing.T, agentID string) float64 {
	t.Helper()

	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}

	for _, family := range families {
		if family.GetName() != "runhold_agent_connected" {
			continue
		}

		for _, metric := range family.GetMetric() {
			for _, label := range metric.GetLabel() {
				if label.GetName() == "agent_id" && label.GetValue() == agentID {
					return metric.GetGauge().GetValue()
				}
			}
		}
	}

	return -1
}

// enrollGaugeTestAgent enrolls agentID with the credential dialHubAgent presents. The
// runhold_agent_connected gauge is process-global and keyed by agent ID, and a session another test
// opened under the shared setupHubServer agent can tear down late and zero that series
// mid-assertion, so a test that reads the gauge needs an agent ID nothing else reports under.
func enrollGaugeTestAgent(t *testing.T, queries *db.Queries, agentID string) {
	t.Helper()

	// Pre-computed bcrypt hash of "rawtoken" at MinCost — not a real credential.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err := queries.InsertAgent(context.Background(), &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      agentID + "-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("enroll %s: %v", agentID, err)
	}
}

// TestConnect_SupersededSessionDoesNotReportAgentOffline covers a reconnect that registers a
// replacement session before the previous socket's read loop notices the disconnect. The dead
// session's teardown must not evict the live session, mark the agent offline, or zero its
// connected gauge — the agent is connected.
func TestConnect_SupersededSessionDoesNotReportAgentOffline(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, queries := fixture.srv, fixture.hub, fixture.queries

	const agentID = "test-agent-gauge-superseded"

	enrollGaugeTestAgent(t, queries, agentID)

	stale := dialHubAgent(t, srv, agentID)
	staleTornDown := teardownDone(t, agentHub, agentID)
	current := dialHubAgent(t, srv, agentID)

	defer current.CloseNow()

	// Drop the older connection; its teardown runs while the newer session is registered.
	stale.CloseNow()
	waitClosed(t, staleTornDown, "the superseded session's teardown")

	err := agentHub.Send(
		agentID,
		&wire.Envelope{Type: wire.TypeActionRequest, ID: "post-reconnect"},
	)
	if err != nil {
		t.Errorf(
			"Send after reconnect: %v, want the replacement session to still be registered",
			err,
		)
	}

	agentRec, err := queries.GetAgentByID(context.Background(), agentID)
	if err != nil {
		t.Fatalf("get agent: %v", err)
	}

	if agentRec.Status != "online" {
		t.Errorf("agent status = %q, want online", agentRec.Status)
	}

	if got := agentConnectedValue(t, agentID); got != 1 {
		t.Errorf("runhold_agent_connected = %v, want 1", got)
	}
}

// TestConnect_ReconnectClosesStaleSession guards against a superseded connection staying live
// and able to ingest: without register() force-closing it, a slow-closing proxy or a stray
// in-flight message on the old socket could still be written to the DB concurrently with the
// new session, corrupting service/container state or duplicating timeline events. Unlike the
// tests above, this one does NOT close the stale connection itself — the server must do it.
func TestConnect_ReconnectClosesStaleSession(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID := fixture.srv, fixture.agentID

	stale := dialHubAgent(t, srv, agentID)
	defer stale.CloseNow()

	current := dialHubAgent(t, srv, agentID)
	defer current.CloseNow()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// The stale socket was never closed by this test — only a reconnect happened. If the server
	// hasn't force-closed it, this read blocks until the context deadline instead of failing
	// immediately with a close error.
	var env wire.Envelope

	err := wsjson.Read(ctx, stale, &env)
	if err == nil {
		t.Fatal(
			"read on stale session: got nil error, want the server to have closed it on reconnect",
		)
	}

	if ctx.Err() != nil {
		t.Fatalf("read on stale session timed out instead of failing closed: %v", err)
	}
}

// TestConnect_CurrentSessionReportsAgentOffline is the counterpart: the last session standing
// still owns the offline transition, so the guard above cannot silence it entirely.
func TestConnect_CurrentSessionReportsAgentOffline(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, queries := fixture.srv, fixture.hub, fixture.queries

	const agentID = "test-agent-gauge-current"

	enrollGaugeTestAgent(t, queries, agentID)

	conn := dialHubAgent(t, srv, agentID)
	tornDown := teardownDone(t, agentHub, agentID)

	conn.CloseNow()
	waitClosed(t, tornDown, "the session's teardown")

	err := agentHub.Send(agentID, &wire.Envelope{Type: wire.TypeActionRequest, ID: "post-close"})
	if err == nil {
		t.Error("Send after disconnect: got nil error, want the session to be unregistered")
	}

	agentRec, err := queries.GetAgentByID(context.Background(), agentID)
	if err != nil {
		t.Fatalf("get agent: %v", err)
	}

	if agentRec.Status != "offline" {
		t.Errorf("agent status = %q, want offline", agentRec.Status)
	}

	if got := agentConnectedValue(t, agentID); got != 0 {
		t.Errorf("runhold_agent_connected = %v, want 0", got)
	}
}

// TestConnect_SupersededSessionReapsOnlyItsOwnStreams pins the ownership scoping: when a
// superseded session tears down, it must reap the log/terminal streams it opened (so the dead
// socket's browser stream unblocks and the terminal session ends with its bookkeeping) while
// leaving the replacement session's freshly-opened streams untouched.
func TestConnect_SupersededSessionReapsOnlyItsOwnStreams(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, agentID := fixture.srv, fixture.hub, fixture.agentID

	stale := dialHubAgent(t, srv, agentID)

	// Streams opened while the stale session is current are owned by it.
	const staleStreamID, staleTermID = "stream-stale", "term-stale"

	staleSink := make(chan wire.Envelope, 1)

	agentHub.RegisterStream(staleStreamID, agentID, hub.StreamKindContainer)
	staleDisconnect := agentHub.RegisterTerminalSink(staleTermID, agentID, staleSink)

	// The reconnect becomes the current session for the agent.
	current := dialHubAgent(t, srv, agentID)
	defer current.CloseNow()

	const freshStreamID, freshTermID = "stream-fresh", "term-fresh"

	agentHub.RegisterStream(freshStreamID, agentID, hub.StreamKindContainer)
	agentHub.RegisterTerminalSink(freshTermID, agentID, make(chan wire.Envelope, 1))

	// Tear down the superseded session.
	stale.CloseNow()

	// Its own terminal must end (disconnect channel closed by cleanup).
	select {
	case <-staleDisconnect:
	case <-time.After(3 * time.Second):
		t.Fatal("superseded session did not reap its own terminal session")
	}

	// Stale-owned entries are gone: the teardown sweeps streams before it closes terminal sinks.
	if _, ok := agentHub.StreamAgentID(staleStreamID); ok {
		t.Error("superseded session did not reap its own log stream")
	}

	if _, ok := agentHub.TerminalSessionAgentID(staleTermID); ok {
		t.Error("superseded session did not reap its own terminal registry entry")
	}

	// Replacement-owned entries survive: the dead socket must not tear them down.
	if _, ok := agentHub.StreamAgentID(freshStreamID); !ok {
		t.Error("superseded session tore down the replacement session's log stream")
	}

	if _, ok := agentHub.TerminalSessionAgentID(freshTermID); !ok {
		t.Error("superseded session tore down the replacement session's terminal session")
	}
}

// TestSendAndRegisterStream_BindsOwnerToDeliverySession pins the atomicity guarantee: the stream
// entry is owned by the exact session the logs.start action was delivered to. The frame is read
// off that session's socket, then the session is closed and its teardown reaps the entry — which
// only happens if owner is that session.
func TestSendAndRegisterStream_BindsOwnerToDeliverySession(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, agentID := fixture.srv, fixture.hub, fixture.agentID

	conn := dialHubAgent(t, srv, agentID)

	const streamID = "stream-atomic"

	err := agentHub.SendAndRegisterStream(
		streamID,
		agentID,
		hub.StreamKindContainer,
		&wire.Envelope{
			Type: wire.TypeActionRequest,
			ID:   "logs-start",
		},
	)
	if err != nil {
		t.Fatalf("SendAndRegisterStream: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var got wire.Envelope

	readErr := wsjson.Read(ctx, conn, &got)
	if readErr != nil {
		t.Fatalf("read logs.start off owning session: %v", readErr)
	}

	if got.ID != "logs-start" {
		t.Errorf("delivered envelope id = %q, want logs-start", got.ID)
	}

	if _, ok := agentHub.StreamAgentID(streamID); !ok {
		t.Fatal("stream was not registered")
	}

	// Closing the delivery session must reap the entry: proves owner == delivery session.
	conn.CloseNow()

	testsync.WaitFor(
		t,
		syncTimeout,
		"the stream entry to be reaped with its owning session",
		func() bool {
			_, ok := agentHub.StreamAgentID(streamID)

			return !ok
		},
	)
}

// TestSendAndRegisterStream_NoAgentRegistersNothing proves a failed dispatch leaves no dangling
// entry.
func TestSendAndRegisterStream_NoAgentRegistersNothing(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentID := fixture.hub, fixture.agentID

	err := agentHub.SendAndRegisterStream(
		"stream-orphan",
		agentID,
		hub.StreamKindContainer,
		&wire.Envelope{
			Type: wire.TypeActionRequest,
			ID:   "logs-start",
		},
	)
	if err == nil {
		t.Fatal("SendAndRegisterStream: want error for disconnected agent, got nil")
	}

	if _, ok := agentHub.StreamAgentID("stream-orphan"); ok {
		t.Error("stream entry registered despite send failure")
	}
}

// TestSendAndRegisterStream_ConcurrentReconnects is a race-detector smoke test: repeatedly
// reconnecting the agent while streams are registered must never split an entry from its
// delivery session, deadlock, or race the registries.
func TestSendAndRegisterStream_ConcurrentReconnects(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, agentID := fixture.srv, fixture.hub, fixture.agentID

	conns := make([]*websocket.Conn, 0, 6)

	conns = append(conns, dialHubAgent(t, srv, agentID))

	done := make(chan struct{})

	go func() {
		defer close(done)

		for i := range 20 {
			_ = agentHub.SendAndRegisterStream(
				"stream-"+strconv.Itoa(i),
				agentID,
				hub.StreamKindContainer,
				&wire.Envelope{Type: wire.TypeActionRequest, ID: strconv.Itoa(i)},
			)

			time.Sleep(2 * time.Millisecond)
		}
	}()

	for range 5 {
		conns = append(conns, dialHubAgent(t, srv, agentID))

		time.Sleep(5 * time.Millisecond)
	}

	<-done

	for _, conn := range conns {
		conn.CloseNow()
	}
}

// TestSendAndRegisterStream_NoLeakRacingDisconnect drives the register-and-send helper into the
// exact window the teardown ordering closes: a stream registration racing its owning session's
// disconnect. Whichever way each race resolves — helper binds then the sweep reaps it, or the
// session is gone and the helper registers nothing — no entry may survive once every session has
// torn down. A registration that landed after a sweep-before-eviction would leak here.
func TestSendAndRegisterStream_NoLeakRacingDisconnect(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, agentID := fixture.srv, fixture.hub, fixture.agentID

	const iterations = 30

	for i := range iterations {
		conn := dialHubAgent(t, srv, agentID)
		streamID := "leak-" + strconv.Itoa(i)

		var wg sync.WaitGroup

		wg.Add(2)

		go func() {
			defer wg.Done()

			_ = agentHub.SendAndRegisterStream(
				streamID,
				agentID,
				hub.StreamKindContainer,
				&wire.Envelope{Type: wire.TypeActionRequest, ID: streamID},
			)
		}()

		go func() {
			defer wg.Done()

			conn.CloseNow()
		}()

		wg.Wait()
	}

	// Wait for every session's teardown to finish before asserting the registry is empty.
	drainCtx, cancel := context.WithTimeout(context.Background(), syncTimeout)
	defer cancel()

	err := agentHub.DrainSessions(drainCtx)
	if err != nil {
		t.Fatalf("drain sessions: %v", err)
	}

	for i := range iterations {
		streamID := "leak-" + strconv.Itoa(i)
		if _, ok := agentHub.StreamAgentID(streamID); ok {
			t.Errorf("stream %q leaked after racing its owning session's disconnect", streamID)
		}
	}
}
