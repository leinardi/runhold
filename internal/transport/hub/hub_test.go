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
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// hubServerOptions tunes setupHubServer. The zero value is a hub with no event bus and default options.
type hubServerOptions struct {
	// hubOptions are applied to hub.New — the liveness tests use them for a probe cadence measured in
	// milliseconds rather than the 30-second default.
	hubOptions []hub.Option
	// withBus wires a real eventbus.Bus so a test can observe published events (e.g.
	// node.status_changed) instead of just persisted rows.
	withBus bool
}

// hubServer is what setupHubServer builds: a test HTTP server with a Hub's ConnectHandler mounted
// on /connect, backed by an in-memory DB with one agent pre-enrolled under the "rawtoken" credential.
type hubServer struct {
	srv     *httptest.Server
	hub     *hub.Hub
	agentID string
	queries *db.Queries
	// bus is nil unless hubServerOptions.withBus was set.
	bus *eventbus.Bus
	// sqlDB is the pool behind queries, which the drain tests need: the pool is capped at one
	// connection, so a test that holds a transaction blocks every write a session's teardown makes —
	// the only deterministic way to keep a drain waiting.
	sqlDB *sql.DB
}

func setupHubServer(t *testing.T, opts hubServerOptions) *hubServer {
	t.Helper()

	sqlDB := dbtest.Open(t)
	queries := db.New(sqlDB)

	const agentID = "test-agent-hub"
	// Pre-computed bcrypt hash of "rawtoken" at MinCost — not a real credential.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err := queries.InsertAgent(context.Background(), &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      "hub-test-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	var bus *eventbus.Bus
	if opts.withBus {
		bus = eventbus.New()
	}

	agentHub := hub.New(queries, bus, opts.hubOptions...)

	mux := http.NewServeMux()
	mux.HandleFunc("/connect", agentHub.ConnectHandler)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return &hubServer{
		srv:     srv,
		hub:     agentHub,
		agentID: agentID,
		queries: queries,
		bus:     bus,
		sqlDB:   sqlDB,
	}
}

// sendNodeSnapshot dials (or reuses an existing) WS connection and sends a one-node inventory
// snapshot with the given status.
func sendNodeSnapshot(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	nodeID, status string,
) {
	t.Helper()

	snapshot := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindNode},
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
		Nodes: []wire.NodeRecord{{
			NodeID:        nodeID,
			Hostname:      "node-status-host",
			Role:          "worker",
			Availability:  "active",
			Status:        status,
			EngineVersion: "27.0.0",
			OS:            "linux",
			Arch:          "amd64",
		}},
	}

	rawPayload, marshalErr := json.Marshal(snapshot)
	if marshalErr != nil {
		t.Fatalf("marshal snapshot: %v", marshalErr)
	}

	env := wire.Envelope{
		Type:    wire.TypeInventorySnapshot,
		ID:      "snapshot-" + status,
		Payload: rawPayload,
	}

	writeErr := wsjson.Write(ctx, conn, env)
	if writeErr != nil {
		t.Fatalf("write snapshot: %v", writeErr)
	}
}

// dialSecondTestAgent enrolls and dials a second agent (agentB) alongside the already-enrolled
// agentA, for tests that need two independent manager connections. Both sockets are closed via
// t.Cleanup.
func dialSecondTestAgent(
	t *testing.T,
	ctx context.Context,
	fixture *hubServer,
	agentA string,
) (connA, connB *websocket.Conn, agentB string) {
	t.Helper()

	agentB = "test-agent-hub-2"
	// Pre-computed bcrypt hash of "rawtoken" at MinCost — not a real credential.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err := fixture.queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       agentB,
		TokenHash:     tokenHash,
		Hostname:      "hub-test-host-2",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert second agent: %v", err)
	}

	wsURL := "ws" + fixture.srv.URL[4:] + "/connect"

	connA, respA, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + agentA + ":rawtoken"}},
	})
	if respA != nil && respA.Body != nil {
		respA.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial agent A: %v", err)
	}

	t.Cleanup(func() { connA.CloseNow() })

	connB, respB, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + agentB + ":rawtoken"}},
	})
	if respB != nil && respB.Body != nil {
		respB.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial agent B: %v", err)
	}

	t.Cleanup(func() { connB.CloseNow() })

	fixture.waitForSession(t, agentA)
	fixture.waitForSession(t, agentB)

	return connA, connB, agentB
}

// waitForServiceField polls GetServiceByID(serviceID) until match reports true, or fails the test
// after 2s. what describes the condition being waited for, for the timeout message.
func waitForServiceField(
	t *testing.T,
	ctx context.Context,
	queries *db.Queries,
	serviceID string,
	match func(*db.Service) bool,
	what string,
) {
	t.Helper()

	deadline := time.After(2 * time.Second)

	for {
		svc, err := queries.GetServiceByID(ctx, serviceID)
		if err == nil && match(svc) {
			return
		}

		select {
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// sendServiceSnapshotAt is sendServiceSnapshot with explicit control over the record's
// collectedAt, for tests that need to construct an out-of-order arrival between two snapshots.
func sendServiceSnapshotAt(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	serviceID, updateState, collectedAt string,
) {
	t.Helper()

	snapshot := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: collectedAt,
		// Trusted as leader by default so callers exercising upsert/transition behavior don't
		// also need to think about cluster-wide authority — see clusterWideKindsStep. Tests that
		// specifically exercise leader-confirmation gating build their own payload instead.
		IsLeader: true,
		Services: []wire.ServiceRecord{{
			ServiceID:   serviceID,
			Name:        "svc-status-name",
			Mode:        "replicated",
			ImageRef:    "nginx:1.27",
			UpdateState: updateState,
			CollectedAt: collectedAt,
		}},
	}

	rawPayload, marshalErr := json.Marshal(snapshot)
	if marshalErr != nil {
		t.Fatalf("marshal snapshot: %v", marshalErr)
	}

	env := wire.Envelope{
		Type:    wire.TypeInventorySnapshot,
		ID:      "snapshot-" + updateState + "-" + collectedAt,
		Payload: rawPayload,
	}

	writeErr := wsjson.Write(ctx, conn, env)
	if writeErr != nil {
		t.Fatalf("write snapshot: %v", writeErr)
	}
}

// drainEvents discards every event currently buffered (or arriving within 100ms) on sub.
func drainEvents(sub *eventbus.Subscription) {
	deadline := time.After(100 * time.Millisecond)

	for {
		select {
		case <-sub.C():
		case <-deadline:
			return
		}
	}
}

// dialAgent connects as agentID and returns once the hub has registered the new session.
//
// Waiting on the registration rather than sleeping past it is the difference between a test that
// is slow and one that is wrong: everything these tests do next -- sending to the agent, asserting
// on what the snapshot produced -- is addressed to a session that must already exist, and a fixed
// pause is a guess about a machine.
//
// The condition is a session ID *different* from the one registered before the dial, not merely
// a session ID. A reconnect supersedes an existing session, so "some session is registered" is
// already true the moment it starts, and a test that proceeded on it would register its streams
// against the session it is about to replace.
func (fix *hubServer) dialAgent(t *testing.T, agentID string) *websocket.Conn {
	t.Helper()

	previous, _ := fix.hub.CurrentSessionID(agentID)

	conn := fix.dialAgentUnregistered(t, agentID)

	testsync.WaitFor(t, sessionWait, "the hub to register the new session", func() bool {
		current, ok := fix.hub.CurrentSessionID(agentID)

		return ok && current != previous
	})

	return conn
}

// waitForSession waits until the hub has registered a session for agentID, for a test that dialed
// the socket itself rather than through dialAgent.
func (fix *hubServer) waitForSession(t *testing.T, agentID string) {
	t.Helper()

	testsync.WaitFor(t, sessionWait, "the hub to register the session", func() bool {
		_, ok := fix.hub.CurrentSessionID(agentID)

		return ok
	})
}

// dialAgentUnregistered connects as agentID without waiting for the hub to register the session.
// For the one case where registration is the thing under test and may never happen at all.
func (fix *hubServer) dialAgentUnregistered(t *testing.T, agentID string) *websocket.Conn {
	t.Helper()

	// t.Context rather than a fresh background context: the handshake belongs to this test, and
	// deriving from it keeps a caller that already holds a context from having to thread one in
	// just to dial.
	ctx, cancel := context.WithTimeout(t.Context(), dialTimeout)
	defer cancel()

	conn, wsResp, err := websocket.Dial(
		ctx,
		"ws"+fix.srv.URL[4:]+"/connect",
		&websocket.DialOptions{
			HTTPHeader: http.Header{
				"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
			},
		},
	)
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	return conn
}

// sessionWait is how long a hub test waits for the hub to reach a state its own API reports.
const sessionWait = 5 * time.Second

// dialTimeout bounds the websocket handshake itself.
const dialTimeout = 10 * time.Second

// writeSnapshot marshals and sends an inventory.snapshot envelope over conn.
func writeSnapshot(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	payload *wire.InventorySnapshotPayload,
	envelopeID string,
) {
	t.Helper()

	rawPayload, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}

	err = wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeInventorySnapshot,
		ID:      envelopeID,
		Payload: rawPayload,
	})
	if err != nil {
		t.Fatalf("write snapshot: %v", err)
	}
}
