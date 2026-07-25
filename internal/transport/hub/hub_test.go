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
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// setupHubServer returns a test HTTP server with a Hub's ConnectHandler mounted,
// and an in-memory DB with the given agent pre-enrolled (token hash "testhash").
func setupHubServer(t *testing.T) (*httptest.Server, *hub.Hub, string) {
	t.Helper()

	sqlDB, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { sqlDB.Close() })

	ctx := context.Background()

	err = db.Migrate(ctx, sqlDB)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	queries := db.New(sqlDB)

	const agentID = "test-agent-hub"
	// Pre-computed bcrypt hash of "rawtoken" at MinCost — not a real credential.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err = queries.InsertAgent(ctx, &db.InsertAgentParams{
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

	h := hub.New(queries, nil)

	mux := http.NewServeMux()
	mux.HandleFunc("/connect", h.ConnectHandler)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return srv, h, agentID
}

func TestSend_AgentNotConnected(t *testing.T) {
	_, h, _ := setupHubServer(t)

	err := h.Send("nonexistent-agent", &wire.Envelope{Type: wire.TypePing})
	if err == nil {
		t.Fatal("expected error sending to disconnected agent")
	}
}

func TestSend_QueuesMessageToConnectedAgent(t *testing.T) {
	srv, h, agentID := setupHubServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	// Give the hub time to register the session.
	time.Sleep(50 * time.Millisecond)

	env := &wire.Envelope{
		Type: wire.TypeActionRequest,
		ID:   "test-msg-001",
	}

	err = h.Send(agentID, env)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}

	var received wire.Envelope

	err = wsjson.Read(ctx, conn, &received)
	if err != nil {
		t.Fatalf("read from agent conn: %v", err)
	}

	if received.ID != "test-msg-001" {
		t.Errorf("envelope id: got %q, want %q", received.ID, "test-msg-001")
	}

	conn.Close(websocket.StatusNormalClosure, "test done")
}

func TestConnect_AcceptsLargeInventorySnapshot(t *testing.T) {
	srv, h, agentID := setupHubServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	// Give the hub time to register the session.
	time.Sleep(50 * time.Millisecond)

	largeLabel := strings.Repeat("x", 400)
	snapshot := wire.InventorySnapshotPayload{
		Kinds: []wire.InventoryKind{wire.KindNode},
		Nodes: make([]wire.NodeRecord, 0, 100),
	}

	for idx := range 100 {
		snapshot.Nodes = append(snapshot.Nodes, wire.NodeRecord{
			NodeID:        "node-large-" + strconv.Itoa(idx),
			Hostname:      "large-node-" + strconv.Itoa(idx),
			Role:          "worker",
			Availability:  "active",
			Status:        "ready",
			EngineVersion: "27.0.0",
			OS:            "linux",
			Arch:          "amd64",
			Addr:          "10.0.0.1",
			Labels: map[string]string{
				"large": largeLabel,
			},
		})
	}

	rawPayload, marshalErr := json.Marshal(snapshot)
	if marshalErr != nil {
		t.Fatalf("marshal snapshot: %v", marshalErr)
	}

	if len(rawPayload) <= 32768 {
		t.Fatalf(
			"test snapshot size = %d, want larger than websocket default limit",
			len(rawPayload),
		)
	}

	env := wire.Envelope{
		Type:    wire.TypeInventorySnapshot,
		ID:      "large-snapshot-001",
		TS:      time.Now().UTC(),
		Payload: rawPayload,
	}

	writeErr := wsjson.Write(ctx, conn, env)
	if writeErr != nil {
		t.Fatalf("write large snapshot: %v", writeErr)
	}

	time.Sleep(50 * time.Millisecond)

	err = h.Send(agentID, &wire.Envelope{Type: wire.TypePing, ID: "post-large-snapshot"})
	if err != nil {
		t.Fatalf("send after large snapshot: %v", err)
	}

	var received wire.Envelope

	err = wsjson.Read(ctx, conn, &received)
	if err != nil {
		t.Fatalf("read after large snapshot: %v", err)
	}

	if received.ID != "post-large-snapshot" {
		t.Errorf("envelope id: got %q, want post-large-snapshot", received.ID)
	}

	conn.Close(websocket.StatusNormalClosure, "test done")
}

// setupHubServerWithQueries is like setupHubServer but also returns the underlying db.Queries so
// a test can inspect persisted rows directly instead of only observing hub behavior.
func setupHubServerWithQueries(t *testing.T) (*httptest.Server, *hub.Hub, string, *db.Queries) {
	t.Helper()

	sqlDB, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { sqlDB.Close() })

	ctx := context.Background()

	err = db.Migrate(ctx, sqlDB)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	queries := db.New(sqlDB)

	const agentID = "test-agent-hub-fk"
	// Pre-computed bcrypt hash of "rawtoken" at MinCost — not a real credential.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err = queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      "hub-test-host-fk",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	h := hub.New(queries, nil)

	mux := http.NewServeMux()
	mux.HandleFunc("/connect", h.ConnectHandler)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return srv, h, agentID, queries
}

// setupHubServerWithBus is like setupHubServer but wires a real eventbus.Bus so a test can
// observe published events (e.g. node.status_changed) instead of just persisted rows.
func setupHubServerWithBus(
	t *testing.T,
) (*httptest.Server, string, *eventbus.Bus, *db.Queries) {
	t.Helper()

	sqlDB, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { sqlDB.Close() })

	ctx := context.Background()

	err = db.Migrate(ctx, sqlDB)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	queries := db.New(sqlDB)

	const agentID = "test-agent-hub-bus"
	// Pre-computed bcrypt hash of "rawtoken" at MinCost — not a real credential.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err = queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      "hub-test-host-bus",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	bus := eventbus.New()
	h := hub.New(queries, bus)

	mux := http.NewServeMux()
	mux.HandleFunc("/connect", h.ConnectHandler)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return srv, agentID, bus, queries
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
		Kinds: []wire.InventoryKind{wire.KindNode},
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

// TestUpsertNode_PublishesNodeStatusChangedOnTransition covers the node.status_changed event
// added to fix conflating Swarm node health with agent Docker health (notifications.md
// "node.unhealthy" must come from a node's own Swarm status, not agent.status_changed): no event
// on a node's first snapshot, an event on a real transition, and no event when status repeats.
func TestUpsertNode_PublishesNodeStatusChangedOnTransition(t *testing.T) {
	srv, agentID, bus, _ := setupHubServerWithBus(t)

	sub := bus.Subscribe()
	defer sub.Unsubscribe()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + agentID + ":rawtoken"}},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	// Give the hub time to register the session, and drain the "online" agent.status_changed
	// event so it doesn't get mistaken for a node.status_changed event below.
	time.Sleep(50 * time.Millisecond)
	drainEvents(sub)

	sendNodeSnapshot(t, ctx, conn, "node-status-1", "ready")

	firstSnapshotEvent := nextNodeStatusEvent(sub, 200*time.Millisecond)
	if firstSnapshotEvent != nil {
		t.Errorf("expected no node.status_changed on first snapshot, got %+v", firstSnapshotEvent)
	}

	sendNodeSnapshot(t, ctx, conn, "node-status-1", "down")

	transitionEvent := nextNodeStatusEvent(sub, 2*time.Second)
	if transitionEvent == nil {
		t.Fatal("expected a node.status_changed event on ready->down transition, got none")
	}

	if transitionEvent["status"] != "down" ||
		transitionEvent["previousStatus"] != "ready" ||
		transitionEvent["nodeId"] != "node-status-1" {
		t.Errorf(
			"node.status_changed payload = %+v, want status=down previousStatus=ready nodeId=node-status-1",
			transitionEvent,
		)
	}

	sendNodeSnapshot(t, ctx, conn, "node-status-1", "down")

	repeatEvent := nextNodeStatusEvent(sub, 200*time.Millisecond)
	if repeatEvent != nil {
		t.Errorf("expected no node.status_changed when status repeats, got %+v", repeatEvent)
	}
}

func TestUpsertService_PublishesUpdateStatusChangedOnTransition(t *testing.T) {
	srv, agentID, bus, _ := setupHubServerWithBus(t)

	sub := bus.Subscribe()
	defer sub.Unsubscribe()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + agentID + ":rawtoken"}},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	time.Sleep(50 * time.Millisecond)
	drainEvents(sub)

	sendServiceSnapshot(t, ctx, conn, "svc-status-1", "updating")

	// "updating" is itself a notable first-seen state (hub.go's notableFirstSeen gate): a
	// service first observed mid-rollout must still produce the "service update started"
	// milestone, so this — unlike a first-seen unremarkable state — does publish.
	firstSnapshotEvent := nextServiceUpdateStatusEvent(sub, 2*time.Second)
	if firstSnapshotEvent == nil {
		t.Fatal("expected a service.update_status_changed event on first-seen updating, got none")
	}

	if firstSnapshotEvent["state"] != "updating" || firstSnapshotEvent["previousState"] != "" ||
		firstSnapshotEvent["serviceId"] != "svc-status-1" {
		t.Errorf(
			"service.update_status_changed payload = %+v, want state=updating previousState=\"\" serviceId=svc-status-1",
			firstSnapshotEvent,
		)
	}

	sendServiceSnapshot(t, ctx, conn, "svc-status-1", "paused")

	transitionEvent := nextServiceUpdateStatusEvent(sub, 2*time.Second)
	if transitionEvent == nil {
		t.Fatal(
			"expected a service.update_status_changed event on updating->paused transition, got none",
		)
	}

	if transitionEvent["state"] != "paused" ||
		transitionEvent["previousState"] != "updating" ||
		transitionEvent["serviceId"] != "svc-status-1" {
		t.Errorf(
			"service.update_status_changed payload = %+v, want state=paused previousState=updating serviceId=svc-status-1",
			transitionEvent,
		)
	}

	sendServiceSnapshot(t, ctx, conn, "svc-status-1", "paused")

	repeatEvent := nextServiceUpdateStatusEvent(sub, 200*time.Millisecond)
	if repeatEvent != nil {
		t.Errorf(
			"expected no service.update_status_changed when state repeats, got %+v",
			repeatEvent,
		)
	}
}

// TestUpsertService_PersistsUpdateTransitionHistory guards against the services table's
// current-state-only column collapsing a multi-phase rollout: every distinct state the rollout
// passes through must land its own service_update_transitions row, not just the first and the
// current one, otherwise the timeline's swarm lane and forensics panel cannot reconstruct what
// actually happened (paused, then rollback_started, then rollback_completed).
func TestUpsertService_PersistsUpdateTransitionHistory(t *testing.T) {
	srv, _, agentID, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + agentID + ":rawtoken"}},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	time.Sleep(50 * time.Millisecond)

	for _, state := range []string{"updating", "paused", "rollback_started", "rollback_completed"} {
		sendServiceSnapshot(t, ctx, conn, "svc-history-1", state)
		time.Sleep(50 * time.Millisecond)
	}

	var rows []db.ServiceUpdateTransition

	deadline := time.After(2 * time.Second)

	for {
		rows, err = queries.ListServiceUpdateTransitionsByService(ctx, "svc-history-1", 10)
		if err != nil {
			t.Fatalf("list service update transitions: %v", err)
		}

		if len(rows) >= 4 {
			break
		}

		select {
		case <-deadline:
			t.Fatalf("timed out waiting for 4 transition rows, got %d: %+v", len(rows), rows)
		case <-time.After(50 * time.Millisecond):
		}
	}

	got := make([]string, len(rows))
	for idx := range rows {
		got[idx] = rows[idx].State // newest first (query orders DESC)
	}

	// The very first "updating" observed for a brand-new service still produces a row: it is a
	// "notable first seen" state (see hub.go upsertService's notableFirstSeen gate) — without it
	// the timeline's swarm lane would never show "service update started" for a service first
	// observed mid-rollout.
	want := []string{"rollback_completed", "rollback_started", "paused", "updating"}
	if len(got) != len(want) {
		t.Fatalf("transition states: got %v want %v", got, want)
	}

	for idx, state := range want {
		if got[idx] != state {
			t.Errorf("transition[%d]: got %q want %q (full: %v)", idx, got[idx], state, got)
		}
	}
}

// TestUpsertService_StaleSnapshotDoesNotReverseNewerState covers two managers independently
// collecting and reporting the same cluster-wide service: a delayed write carrying an older
// collectedAt must never overwrite a fresher write already committed, and must not record a
// spurious transition derived from data that was never actually applied. Without the
// collected_at guard on UpsertService, a late-arriving "updating" snapshot collected before an
// already-committed "completed" one would revert the row and fabricate a completed->updating
// transition.
func TestUpsertService_StaleSnapshotDoesNotReverseNewerState(t *testing.T) {
	srv, _, agentID, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + agentID + ":rawtoken"}},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	time.Sleep(50 * time.Millisecond)

	const serviceID = "svc-stale-1"

	// The fresher write, as if from a manager that collected later but its message arrived first.
	sendServiceSnapshotAt(t, ctx, conn, serviceID, "completed", "2026-01-01T10:01:00Z")
	// The delayed write, collected earlier by a different manager, arriving after.
	sendServiceSnapshotAt(t, ctx, conn, serviceID, "updating", "2026-01-01T10:00:00Z")

	var svc *db.Service

	deadline := time.After(2 * time.Second)

	for {
		svc, err = queries.GetServiceByID(ctx, serviceID)
		if err == nil && svc.CollectedAt == "2026-01-01T10:01:00Z" {
			break
		}

		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("get service: %v", err)
		}

		select {
		case <-deadline:
			t.Fatalf(
				"timed out waiting for first snapshot to land, service = %+v (err: %v)",
				svc,
				err,
			)
		case <-time.After(20 * time.Millisecond):
		}
	}

	// Give the stale, second snapshot time to be processed (and rejected) before asserting.
	time.Sleep(200 * time.Millisecond)

	svc, err = queries.GetServiceByID(ctx, serviceID)
	if err != nil {
		t.Fatalf("get service: %v", err)
	}

	if svc.UpdateState.String != "completed" {
		t.Errorf(
			"update_state = %q after stale write, want it to stay %q (the fresher write)",
			svc.UpdateState.String, "completed",
		)
	}

	rows, err := queries.ListServiceUpdateTransitionsByService(ctx, serviceID, 10)
	if err != nil {
		t.Fatalf("list service update transitions: %v", err)
	}

	if len(rows) != 0 {
		t.Errorf(
			"service_update_transitions = %+v, want none: the stale write must not record a"+
				" completed->updating transition that was never actually applied",
			rows,
		)
	}
}

// TestPruneServicesNotIn_RemovesRowLastWrittenByADifferentAgent covers a service whose row's
// agent_id reflects whichever manager last wrote it (UpsertService's ON CONFLICT), not whichever
// manager's snapshot is currently pruning: once that owning manager disconnects and the service is
// actually removed from Swarm, a still-connected manager's authoritative "I see zero services"
// snapshot must still be able to prune the row, even though it was never the one that wrote it.
func TestPruneServicesNotIn_RemovesRowLastWrittenByADifferentAgent(t *testing.T) {
	srv, _, agentA, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	connA, connB, agentB := dialSecondTestAgent(t, ctx, srv, agentA, queries)

	const serviceID = "svc-prune-owner-1"

	// Agent A reports the service first...
	sendServiceSnapshotAt(t, ctx, connA, serviceID, "", "2020-01-01T00:00:00Z")
	waitForServiceField(t, ctx, queries, serviceID, func(svc *db.Service) bool {
		return svc.CollectedAt == "2020-01-01T00:00:00Z"
	}, "agent A's snapshot to land")

	// ...then agent B reports the same cluster-wide service with a fresher collectedAt, becoming
	// the row's agent_id owner per UpsertService's ON CONFLICT.
	sendServiceSnapshotAt(t, ctx, connB, serviceID, "", "2021-01-01T00:00:00Z")
	waitForServiceField(t, ctx, queries, serviceID, func(svc *db.Service) bool {
		return svc.AgentID.String == agentB
	}, "agent B to become the row's owner")

	// Agent B is now gone (disconnected, its manager left the swarm); agent A's next authoritative
	// snapshot reports zero services — the service was actually removed. Pruning must not be
	// blocked by the row's agent_id belonging to agent B.
	emptySnapshot := wire.InventorySnapshotPayload{Kinds: []wire.InventoryKind{wire.KindService}}

	rawPayload, marshalErr := json.Marshal(emptySnapshot)
	if marshalErr != nil {
		t.Fatalf("marshal empty snapshot: %v", marshalErr)
	}

	writeErr := wsjson.Write(ctx, connA, wire.Envelope{
		Type:    wire.TypeInventorySnapshot,
		ID:      "snapshot-empty",
		Payload: rawPayload,
	})
	if writeErr != nil {
		t.Fatalf("write empty snapshot: %v", writeErr)
	}

	deadline := time.After(2 * time.Second)

	for {
		_, err := queries.GetServiceByID(ctx, serviceID)
		if errors.Is(err, sql.ErrNoRows) {
			return
		}

		select {
		case <-deadline:
			t.Fatalf(
				"timed out waiting for agent A's empty snapshot to prune the row owned by agent B",
			)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// dialSecondTestAgent enrolls and dials a second agent (agentB) alongside the already-enrolled
// agentA, for tests that need two independent manager connections. Both sockets are closed via
// t.Cleanup.
func dialSecondTestAgent(
	t *testing.T,
	ctx context.Context,
	srv *httptest.Server,
	agentA string,
	queries *db.Queries,
) (connA, connB *websocket.Conn, agentB string) {
	t.Helper()

	agentB = "test-agent-hub-fk-2"
	// Pre-computed bcrypt hash of "rawtoken" at MinCost — not a real credential.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       agentB,
		TokenHash:     tokenHash,
		Hostname:      "hub-test-host-fk-2",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert second agent: %v", err)
	}

	wsURL := "ws" + srv.URL[4:] + "/connect"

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

	time.Sleep(50 * time.Millisecond)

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

func sendServiceSnapshot(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	serviceID, updateState string,
) {
	t.Helper()

	sendServiceSnapshotAt(t, ctx, conn, serviceID, updateState, "")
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
		Kinds: []wire.InventoryKind{wire.KindService},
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

func nextServiceUpdateStatusEvent(
	sub *eventbus.Subscription,
	timeout time.Duration,
) map[string]string {
	deadline := time.After(timeout)

	for {
		select {
		case evt := <-sub.C():
			if evt.Type != eventbus.EventServiceUpdateStatusChanged {
				continue
			}

			payload, ok := evt.Payload.(map[string]string)
			if !ok {
				continue
			}

			return payload
		case <-deadline:
			return nil
		}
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

// nextNodeStatusEvent returns the payload of the next node.status_changed event received within
// timeout, discarding any other event types (e.g. agent.status_changed), or nil if none arrives.
func nextNodeStatusEvent(sub *eventbus.Subscription, timeout time.Duration) map[string]string {
	deadline := time.After(timeout)

	for {
		select {
		case evt := <-sub.C():
			if evt.Type != eventbus.EventNodeStatusChanged {
				continue
			}

			payload, ok := evt.Payload.(map[string]string)
			if !ok {
				continue
			}

			return payload
		case <-deadline:
			return nil
		}
	}
}

// TestConnect_ScrubsDanglingTaskReferences covers the case where a snapshot's task references a
// service (or node) that isn't present in that same snapshot — e.g. a Swarm task lingering after
// its service was removed. Before the fix, the task's dangling service_id/node_id FK caused the
// whole snapshot to abort mid-way, so later steps (containers, networks, ...) were never applied.
// The hub must instead null out the dangling reference and keep processing the rest of the
// snapshot.
func TestConnect_ScrubsDanglingTaskReferences(t *testing.T) {
	srv, _, agentID, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	// Give the hub time to register the session.
	time.Sleep(50 * time.Millisecond)

	snapshot := wire.InventorySnapshotPayload{
		Kinds: []wire.InventoryKind{wire.KindContainer},
		// No wire.NodeRecord and no wire.ServiceRecord: this task's ServiceID/NodeID are
		// dangling on arrival, mirroring an orphaned Swarm task.
		Tasks: []wire.TaskRecord{{
			TaskID:       "task-orphan-1",
			ServiceID:    "service-does-not-exist",
			NodeID:       "node-does-not-exist",
			ImageRef:     "alpine:3.19",
			CurrentState: "shutdown",
			DesiredState: "shutdown",
			CollectedAt:  time.Now().UTC().Format(time.RFC3339),
		}},
		Containers: []wire.ContainerRecord{{
			ContainerID: "container-after-orphan-task-1",
			Name:        "after-orphan-task",
			ImageRef:    "alpine:3.19",
			Status:      "running",
			CollectedAt: time.Now().UTC().Format(time.RFC3339),
		}},
	}

	rawPayload, marshalErr := json.Marshal(snapshot)
	if marshalErr != nil {
		t.Fatalf("marshal snapshot: %v", marshalErr)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeInventorySnapshot,
		ID:      "orphan-task-snapshot-001",
		TS:      time.Now().UTC(),
		Payload: rawPayload,
	})
	if writeErr != nil {
		t.Fatalf("write snapshot: %v", writeErr)
	}

	// Give the hub time to process the snapshot.
	time.Sleep(100 * time.Millisecond)

	task, getErr := queries.GetTaskByID(ctx, "task-orphan-1")
	if getErr != nil {
		t.Fatalf("get task: %v", getErr)
	}

	if task.ServiceID.Valid {
		t.Errorf("task.ServiceID: got %q, want NULL (dangling reference)", task.ServiceID.String)
	}

	if task.NodeID.Valid {
		t.Errorf("task.NodeID: got %q, want NULL (dangling reference)", task.NodeID.String)
	}

	container, getErr := queries.GetContainerByID(ctx, "container-after-orphan-task-1")
	if getErr != nil {
		t.Fatalf(
			"get container: %v (container step must still run despite the orphan task)",
			getErr,
		)
	}

	if container.ContainerID != "container-after-orphan-task-1" {
		t.Errorf(
			"container.ContainerID: got %q, want %q",
			container.ContainerID,
			"container-after-orphan-task-1",
		)
	}
}

func TestPending_RoundTrip(t *testing.T) {
	srv, h, agentID := setupHubServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	time.Sleep(50 * time.Millisecond)

	const envelopeID = "action-req-001"

	resultCh := make(chan wire.ActionResultPayload, 1)
	h.RegisterPending(envelopeID, resultCh)

	defer h.UnregisterPending(envelopeID)

	// Simulate agent sending an action.result back with the same envelope ID.
	resultPayload := wire.ActionResultPayload{
		OperationID: "op-001",
		Status:      wire.ActionStatusSuccess,
	}
	env := wire.Envelope{
		Type: wire.TypeActionResult,
		ID:   envelopeID,
	}

	rawPayload, marshalErr := json.Marshal(resultPayload)
	if marshalErr != nil {
		t.Fatalf("marshal result: %v", marshalErr)
	}

	env.Payload = rawPayload

	writeErr := wsjson.Write(ctx, conn, env)
	if writeErr != nil {
		t.Fatalf("write result: %v", writeErr)
	}

	select {
	case got := <-resultCh:
		if got.Status != wire.ActionStatusSuccess {
			t.Errorf("status: got %q, want success", got.Status)
		}

		if got.OperationID != "op-001" {
			t.Errorf("operationID: got %q, want op-001", got.OperationID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for action result")
	}

	conn.Close(websocket.StatusNormalClosure, "test done")
}

func TestPending_UnregisterDropsResult(t *testing.T) {
	_, h, _ := setupHubServer(t)

	resultCh := make(chan wire.ActionResultPayload, 1)
	h.RegisterPending("req-123", resultCh)
	h.UnregisterPending("req-123")

	// After unregister, completePending is a no-op: channel stays empty.
	select {
	case <-resultCh:
		t.Error("received result after unregister — channel should be empty")
	default:
	}
}

func TestSend_DropOnSessionClosed(t *testing.T) {
	srv, h, agentID := setupHubServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	// Close connection then immediately try to send.
	conn.Close(websocket.StatusNormalClosure, "closing")
	time.Sleep(100 * time.Millisecond)

	// After session ends, Send should fail gracefully (not panic).
	_ = h.Send(agentID, &wire.Envelope{Type: wire.TypePing})
}

// TestHandleMessage_IgnoresTerminalEnvelopes covers the WP3 no-op cases added ahead of WP4's
// real terminal session routing: the hub must not error, panic, or tear down the agent session
// when it receives terminal.* envelopes it does not yet route anywhere.
func TestHandleMessage_IgnoresTerminalEnvelopes(t *testing.T) {
	srv, h, agentID := setupHubServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	// Give the hub time to register the session.
	time.Sleep(50 * time.Millisecond)

	// wired-in-WP4 case: agent sends output/started/end before the hub has a sink to route to.
	outputPayload, err := json.Marshal(
		wire.TerminalOutputPayload{SessionID: "sess-1", Data: []byte("hi")},
	)
	if err != nil {
		t.Fatalf("marshal terminal output payload: %v", err)
	}

	err = wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeTerminalOutput,
		ID:      "term-output-001",
		Payload: outputPayload,
	})
	if err != nil {
		t.Fatalf("write terminal.output envelope: %v", err)
	}

	// wrong-direction case: an agent should never send terminal.input, but the hub must still
	// tolerate it (mirrors the existing action.request "controller→agent only" case).
	inputPayload, err := json.Marshal(
		wire.TerminalInputPayload{SessionID: "sess-1", Data: []byte("ls\n")},
	)
	if err != nil {
		t.Fatalf("marshal terminal input payload: %v", err)
	}

	err = wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeTerminalInput,
		ID:      "term-input-001",
		Payload: inputPayload,
	})
	if err != nil {
		t.Fatalf("write terminal.input envelope: %v", err)
	}

	// Give the hub a moment to process both ignored envelopes before asserting liveness.
	time.Sleep(50 * time.Millisecond)

	// The session must still be alive: a controller->agent Send should still reach it.
	err = h.Send(
		agentID,
		&wire.Envelope{Type: wire.TypeActionRequest, ID: "after-terminal-envelopes"},
	)
	if err != nil {
		t.Fatalf("Send after terminal envelopes: %v", err)
	}

	var received wire.Envelope

	err = wsjson.Read(ctx, conn, &received)
	if err != nil {
		t.Fatalf("read from agent conn: %v", err)
	}

	if received.ID != "after-terminal-envelopes" {
		t.Errorf("envelope id: got %q, want %q", received.ID, "after-terminal-envelopes")
	}
}

func TestSendWait_AgentNotConnected(t *testing.T) {
	_, h, _ := setupHubServer(t)

	err := h.SendWait(
		context.Background(),
		"nonexistent-agent",
		&wire.Envelope{Type: wire.TypePing},
	)
	if err == nil {
		t.Fatal("expected error sending to disconnected agent")
	}
}

func TestSendWait_ContextCanceled(t *testing.T) {
	srv, h, agentID := setupHubServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	// Give the hub time to register the session.
	time.Sleep(50 * time.Millisecond)

	// The write loop drains the send channel concurrently, so a fixed send count is not a
	// reliable way to reach a full buffer — it races the drain. Instead, send until the
	// buffer is actually reported full: the test client never reads, so once the OS socket
	// buffers fill, the write loop's blocking write stalls and stops draining, and Send's own
	// buffer-full error proves the channel cannot accept more without waiting.
	fillDeadline := time.Now().Add(15 * time.Second)

	var full bool

	for time.Now().Before(fillDeadline) {
		sendErr := h.Send(agentID, &wire.Envelope{Type: wire.TypePing})
		if errors.Is(sendErr, hub.ErrAgentSendBufferFull) {
			full = true

			break
		}

		if sendErr != nil {
			t.Fatalf("unexpected send error: %v", sendErr)
		}
	}

	if !full {
		t.Fatal("timed out waiting for the agent send buffer to fill")
	}

	sendCtx, sendCancel := context.WithCancel(context.Background())
	sendCancel()

	err = h.SendWait(sendCtx, agentID, &wire.Envelope{Type: wire.TypePing})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("SendWait error = %v, want context.Canceled", err)
	}
}

func TestSendWait_DeliversWhenBufferHasRoom(t *testing.T) {
	srv, h, agentID := setupHubServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	time.Sleep(50 * time.Millisecond)

	sendErr := h.SendWait(ctx, agentID, &wire.Envelope{Type: wire.TypePing, ID: "send-wait-001"})
	if sendErr != nil {
		t.Fatalf("SendWait: %v", sendErr)
	}

	var received wire.Envelope

	err = wsjson.Read(ctx, conn, &received)
	if err != nil {
		t.Fatalf("read from agent conn: %v", err)
	}

	if received.ID != "send-wait-001" {
		t.Errorf("envelope id: got %q, want send-wait-001", received.ID)
	}
}

// TestTerminalSink_RoutesFramesToRegisteredSession covers the WP4 terminal routing added in
// handleMessage: a terminal.output envelope for a registered session must reach the sink
// channel, and TerminalSessionAgentID must report the routing entry.
func TestTerminalSink_RoutesFramesToRegisteredSession(t *testing.T) {
	srv, h, agentID := setupHubServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	time.Sleep(50 * time.Millisecond)

	const sessionID = "term-sess-routed"

	sink := make(chan wire.Envelope, 1)
	h.RegisterTerminalSink(sessionID, agentID, sink)

	defer h.UnregisterTerminalSink(sessionID)

	gotAgentID, ok := h.TerminalSessionAgentID(sessionID)
	if !ok || gotAgentID != agentID {
		t.Fatalf("TerminalSessionAgentID = (%q, %v), want (%q, true)", gotAgentID, ok, agentID)
	}

	outputPayload, marshalErr := json.Marshal(
		wire.TerminalOutputPayload{SessionID: sessionID, Data: []byte("hello")},
	)
	if marshalErr != nil {
		t.Fatalf("marshal terminal output payload: %v", marshalErr)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeTerminalOutput,
		ID:      "term-output-routed",
		Payload: outputPayload,
	})
	if writeErr != nil {
		t.Fatalf("write terminal.output envelope: %v", writeErr)
	}

	select {
	case env := <-sink:
		var payload wire.TerminalOutputPayload

		unmarshalErr := json.Unmarshal(env.Payload, &payload)
		if unmarshalErr != nil {
			t.Fatalf("unmarshal routed payload: %v", unmarshalErr)
		}

		if string(payload.Data) != "hello" {
			t.Errorf("routed data = %q, want %q", payload.Data, "hello")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for routed terminal.output envelope")
	}
}

// TestTerminalSink_CleanupOnAgentDisconnect covers ending active terminal sessions when their
// owning agent disconnects: the session's disconnect channel must close, and the registry
// entry must be removed.
func TestTerminalSink_CleanupOnAgentDisconnect(t *testing.T) {
	srv, h, agentID := setupHubServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	time.Sleep(50 * time.Millisecond)

	const sessionID = "term-sess-disconnect"

	sink := make(chan wire.Envelope, 1)
	disconnect := h.RegisterTerminalSink(sessionID, agentID, sink)

	conn.Close(websocket.StatusNormalClosure, "closing")

	select {
	case <-disconnect:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for disconnect channel to close")
	}

	_, ok := h.TerminalSessionAgentID(sessionID)
	if ok {
		t.Error("terminal sink should be removed after agent disconnect")
	}
}

// TestTerminalSink_CleanupOnAgentDisconnect_FullDataChannel covers the bug fix: the disconnect
// notification must never be dropped for lack of room on the data channel. It reproduces the
// exact failure mode — a completely full sink.ch — and asserts the disconnect channel still
// closes immediately, since it is a dedicated channel that cleanupAgentTerminalSessions closes
// rather than sends on.
func TestTerminalSink_CleanupOnAgentDisconnect_FullDataChannel(t *testing.T) {
	srv, h, agentID := setupHubServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	time.Sleep(50 * time.Millisecond)

	const sessionID = "term-sess-disconnect-full"

	// Unbuffered and never drained: any attempt to send on it would block forever.
	sink := make(chan wire.Envelope)
	disconnect := h.RegisterTerminalSink(sessionID, agentID, sink)

	conn.Close(websocket.StatusNormalClosure, "closing")

	select {
	case <-disconnect:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for disconnect channel to close with a full/undrained sink")
	}

	_, ok := h.TerminalSessionAgentID(sessionID)
	if ok {
		t.Error("terminal sink should be removed after agent disconnect")
	}
}

func TestHandleDockerEvent_PersistsAndPublishes(t *testing.T) {
	srv, agentID, bus, queries := setupHubServerWithBus(t)

	sub := bus.Subscribe()
	defer sub.Unsubscribe()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + agentID + ":rawtoken"}},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	time.Sleep(50 * time.Millisecond)
	drainEvents(sub)

	occurred := time.Now().UTC().Truncate(time.Second)

	rawPayload, marshalErr := json.Marshal(wire.DockerEventPayload{
		Type:        "container",
		Action:      "die",
		ActorID:     "cnt-evt-1",
		ActorName:   "web.1.abc",
		ServiceID:   "svc-evt-1",
		ContainerID: "cnt-evt-1",
		Scope:       "local",
		Attributes:  map[string]string{"exitCode": "137"},
		OccurredAt:  occurred,
	})
	if marshalErr != nil {
		t.Fatalf("marshal docker event: %v", marshalErr)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeDockerEvent,
		ID:      "docker-event-1",
		Payload: rawPayload,
	})
	if writeErr != nil {
		t.Fatalf("write docker event: %v", writeErr)
	}

	published := nextDockerEvent(sub, 2*time.Second)
	if published == nil {
		t.Fatal("expected a docker.event on the bus, got none")
	}

	if published.AgentID != agentID || published.Action != "die" {
		t.Errorf("published event: got agent %q action %q, want %q/die",
			published.AgentID, published.Action, agentID)
	}

	stored, err := queries.ListDockerEventsByService(ctx, "svc-evt-1", 10)
	if err != nil {
		t.Fatalf("list stored docker events: %v", err)
	}

	if len(stored) != 1 {
		t.Fatalf("stored events: got %d, want 1", len(stored))
	}

	if stored[0].AgentID != agentID {
		t.Errorf("stored agent id: got %q, want %q", stored[0].AgentID, agentID)
	}

	if stored[0].Attributes["exitCode"] != "137" {
		t.Errorf("stored exitCode: got %q, want 137", stored[0].Attributes["exitCode"])
	}

	if !stored[0].OccurredAt.Equal(occurred) {
		t.Errorf("stored occurred_at: got %v, want %v", stored[0].OccurredAt, occurred)
	}
}

// TestHandleDockerEvent_RejectsUnknownType guards against the controller trusting an arbitrary
// "type" string on the wire: it cannot verify a forwarded event actually came from a daemon, so
// it must re-apply the same allow-list the agent's own Docker subscription uses
// (dockerclient.Subscribe: container/service/network/volume) rather than accepting anything with
// a non-empty type/action.
func TestHandleDockerEvent_RejectsUnknownType(t *testing.T) {
	srv, agentID, bus, queries := setupHubServerWithBus(t)

	sub := bus.Subscribe()
	defer sub.Unsubscribe()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + agentID + ":rawtoken"}},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	time.Sleep(50 * time.Millisecond)
	drainEvents(sub)

	rawPayload, marshalErr := json.Marshal(wire.DockerEventPayload{
		Type:       "plugin", // not in allowedDockerEventTypes
		Action:     "install",
		ActorID:    "evt-bad-type",
		OccurredAt: time.Now().UTC(),
	})
	if marshalErr != nil {
		t.Fatalf("marshal docker event: %v", marshalErr)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeDockerEvent,
		ID:      "docker-event-bad-type",
		Payload: rawPayload,
	})
	if writeErr != nil {
		t.Fatalf("write docker event: %v", writeErr)
	}

	if published := nextDockerEvent(sub, 300*time.Millisecond); published != nil {
		t.Errorf("expected an unrecognized event type to be dropped, got %+v", published)
	}

	stored, err := queries.ListDockerEventsByService(ctx, "evt-bad-type", 10)
	if err != nil {
		t.Fatalf("list stored docker events: %v", err)
	}

	if len(stored) != 0 {
		t.Errorf("expected no persisted rows for an unrecognized event type, got %d", len(stored))
	}
}

// TestHandleDockerEvent_ClampsFutureTimestamp guards against a malformed or compromised agent
// injecting an event with a far-future occurred_at: docker_events.occurred_at is the retention
// cutoff column, so an event timestamped years ahead would never age out under a normal
// time-based prune sweep.
func TestHandleDockerEvent_ClampsFutureTimestamp(t *testing.T) {
	srv, agentID, bus, queries := setupHubServerWithBus(t)

	sub := bus.Subscribe()
	defer sub.Unsubscribe()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + agentID + ":rawtoken"}},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	time.Sleep(50 * time.Millisecond)
	drainEvents(sub)

	rawPayload, marshalErr := json.Marshal(wire.DockerEventPayload{
		Type:        "container",
		Action:      "die",
		ActorID:     "cnt-future",
		ContainerID: "cnt-future",
		OccurredAt:  time.Now().UTC().AddDate(1, 0, 0), // a year ahead
	})
	if marshalErr != nil {
		t.Fatalf("marshal docker event: %v", marshalErr)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeDockerEvent,
		ID:      "docker-event-future",
		Payload: rawPayload,
	})
	if writeErr != nil {
		t.Fatalf("write docker event: %v", writeErr)
	}

	published := nextDockerEvent(sub, 2*time.Second)
	if published == nil {
		t.Fatal("expected a docker.event on the bus, got none")
	}

	if published.OccurredAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Errorf("published occurred_at %v was not clamped to server time", published.OccurredAt)
	}

	stored, err := queries.ListDockerEventsByContainer(ctx, "cnt-future", 10)
	if err != nil {
		t.Fatalf("list stored docker events: %v", err)
	}

	if len(stored) != 1 {
		t.Fatalf("stored events: got %d, want 1", len(stored))
	}

	if stored[0].OccurredAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Errorf("stored occurred_at %v was not clamped to server time", stored[0].OccurredAt)
	}
}

// TestHandleDockerEvent_FiltersNonAllowlistedAttributes guards against a compromised or buggy
// agent forwarding arbitrary Docker actor attributes: the daemon puts every label of the object
// (including operator-authored labels and environment-derived values) into Actor.Attributes, so
// the controller must re-apply the same allow-list the agent's own collector uses rather than
// trusting whatever "attributes" map arrives on the wire (wire-protocol.md: operator labels and
// environment values must never be forwarded or persisted).
func TestHandleDockerEvent_FiltersNonAllowlistedAttributes(t *testing.T) {
	srv, agentID, bus, queries := setupHubServerWithBus(t)

	sub := bus.Subscribe()
	defer sub.Unsubscribe()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	wsURL := "ws" + srv.URL[4:] + "/connect"

	conn, wsResp, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + agentID + ":rawtoken"}},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	defer conn.CloseNow()

	time.Sleep(50 * time.Millisecond)
	drainEvents(sub)

	rawPayload, marshalErr := json.Marshal(wire.DockerEventPayload{
		Type:        "container",
		Action:      "die",
		ActorID:     "cnt-attr-1",
		ContainerID: "cnt-attr-1",
		Attributes: map[string]string{
			"exitCode": "137",
			"password": "secret",
			"env.FOO":  "bar",
		},
		OccurredAt: time.Now().UTC(),
	})
	if marshalErr != nil {
		t.Fatalf("marshal docker event: %v", marshalErr)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeDockerEvent,
		ID:      "docker-event-attrs",
		Payload: rawPayload,
	})
	if writeErr != nil {
		t.Fatalf("write docker event: %v", writeErr)
	}

	published := nextDockerEvent(sub, 2*time.Second)
	if published == nil {
		t.Fatal("expected a docker.event on the bus, got none")
	}

	if _, ok := published.Attributes["password"]; ok {
		t.Error("published event carried a non-allow-listed attribute")
	}

	if published.Attributes["exitCode"] != "137" {
		t.Errorf("published exitCode: got %q, want 137", published.Attributes["exitCode"])
	}

	stored, err := queries.ListDockerEventsByContainer(ctx, "cnt-attr-1", 10)
	if err != nil {
		t.Fatalf("list stored docker events: %v", err)
	}

	if len(stored) != 1 {
		t.Fatalf("stored events: got %d, want 1", len(stored))
	}

	if _, ok := stored[0].Attributes["password"]; ok {
		t.Error("stored event carried a non-allow-listed attribute")
	}

	if _, ok := stored[0].Attributes["env.FOO"]; ok {
		t.Error("stored event carried a non-allow-listed attribute")
	}

	if stored[0].Attributes["exitCode"] != "137" {
		t.Errorf("stored exitCode: got %q, want 137", stored[0].Attributes["exitCode"])
	}
}

// nextDockerEvent returns the payload of the next docker.event received within timeout,
// discarding other event types, or nil if none arrives.
func nextDockerEvent(
	sub *eventbus.Subscription,
	timeout time.Duration,
) *hub.DockerEventBusPayload {
	deadline := time.After(timeout)

	for {
		select {
		case evt := <-sub.C():
			if evt.Type != eventbus.EventDockerEvent {
				continue
			}

			payload, ok := evt.Payload.(hub.DockerEventBusPayload)
			if !ok {
				return nil
			}

			return &payload
		case <-deadline:
			return nil
		}
	}
}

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

func dialHubAgent(t *testing.T, srv *httptest.Server, agentID string) *websocket.Conn {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn, wsResp, err := websocket.Dial(ctx, "ws"+srv.URL[4:]+"/connect", &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if wsResp != nil && wsResp.Body != nil {
		wsResp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	// Give the hub time to register the session.
	time.Sleep(50 * time.Millisecond)

	return conn
}

// TestConnect_SupersededSessionDoesNotReportAgentOffline covers a reconnect that registers a
// replacement session before the previous socket's read loop notices the disconnect. The dead
// session's teardown must not evict the live session, mark the agent offline, or zero its
// connected gauge — the agent is connected.
func TestConnect_SupersededSessionDoesNotReportAgentOffline(t *testing.T) {
	srv, agentHub, agentID, queries := setupHubServerWithQueries(t)

	stale := dialHubAgent(t, srv, agentID)
	current := dialHubAgent(t, srv, agentID)

	defer current.CloseNow()

	// Drop the older connection; its teardown runs while the newer session is registered.
	stale.CloseNow()
	time.Sleep(200 * time.Millisecond)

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
	srv, _, agentID, _ := setupHubServerWithQueries(t)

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
	srv, agentHub, agentID, queries := setupHubServerWithQueries(t)

	conn := dialHubAgent(t, srv, agentID)

	conn.CloseNow()
	time.Sleep(200 * time.Millisecond)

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
	srv, agentHub, agentID, _ := setupHubServerWithQueries(t)

	stale := dialHubAgent(t, srv, agentID)

	// Streams opened while the stale session is current are owned by it.
	const staleStreamID, staleTermID = "stream-stale", "term-stale"

	staleSink := make(chan wire.Envelope, 1)

	agentHub.RegisterStream(staleStreamID, agentID)
	staleDisconnect := agentHub.RegisterTerminalSink(staleTermID, agentID, staleSink)

	// The reconnect becomes the current session for the agent.
	current := dialHubAgent(t, srv, agentID)
	defer current.CloseNow()

	const freshStreamID, freshTermID = "stream-fresh", "term-fresh"

	agentHub.RegisterStream(freshStreamID, agentID)
	agentHub.RegisterTerminalSink(freshTermID, agentID, make(chan wire.Envelope, 1))

	// Tear down the superseded session.
	stale.CloseNow()

	// Its own terminal must end (disconnect channel closed by cleanup).
	select {
	case <-staleDisconnect:
	case <-time.After(3 * time.Second):
		t.Fatal("superseded session did not reap its own terminal session")
	}

	time.Sleep(100 * time.Millisecond)

	// Stale-owned entries are gone.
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
	srv, agentHub, agentID := setupHubServer(t)

	conn := dialHubAgent(t, srv, agentID)

	const streamID = "stream-atomic"

	err := agentHub.SendAndRegisterStream(streamID, agentID, &wire.Envelope{
		Type: wire.TypeActionRequest,
		ID:   "logs-start",
	})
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
	time.Sleep(150 * time.Millisecond)

	if _, ok := agentHub.StreamAgentID(streamID); ok {
		t.Error("stream entry survived its owning session's teardown")
	}
}

// TestSendAndRegisterStream_NoAgentRegistersNothing proves a failed dispatch leaves no dangling
// entry.
func TestSendAndRegisterStream_NoAgentRegistersNothing(t *testing.T) {
	_, agentHub, agentID := setupHubServer(t)

	err := agentHub.SendAndRegisterStream("stream-orphan", agentID, &wire.Envelope{
		Type: wire.TypeActionRequest,
		ID:   "logs-start",
	})
	if err == nil {
		t.Fatal("SendAndRegisterStream: want error for disconnected agent, got nil")
	}

	if _, ok := agentHub.StreamAgentID("stream-orphan"); ok {
		t.Error("stream entry registered despite send failure")
	}
}

// TestSendAndRegisterTerminalSink_BindsOwnerToDeliverySession is the terminal counterpart of
// TestSendAndRegisterStream_BindsOwnerToDeliverySession.
func TestSendAndRegisterTerminalSink_BindsOwnerToDeliverySession(t *testing.T) {
	srv, agentHub, agentID := setupHubServer(t)

	conn := dialHubAgent(t, srv, agentID)

	const sessionID = "term-atomic"

	disconnect, err := agentHub.SendAndRegisterTerminalSink(
		sessionID,
		agentID,
		make(chan wire.Envelope, 1),
		&wire.Envelope{Type: wire.TypeActionRequest, ID: "term-start"},
	)
	if err != nil {
		t.Fatalf("SendAndRegisterTerminalSink: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var got wire.Envelope

	readErr := wsjson.Read(ctx, conn, &got)
	if readErr != nil {
		t.Fatalf("read terminal.start off owning session: %v", readErr)
	}

	if got.ID != "term-start" {
		t.Errorf("delivered envelope id = %q, want term-start", got.ID)
	}

	// Closing the delivery session must end the terminal (disconnect closed by its teardown).
	conn.CloseNow()

	select {
	case <-disconnect:
	case <-time.After(3 * time.Second):
		t.Fatal("terminal disconnect not signaled by owning session teardown")
	}

	if _, ok := agentHub.TerminalSessionAgentID(sessionID); ok {
		t.Error("terminal entry survived its owning session's teardown")
	}
}

// TestSendAndRegisterTerminalSink_NoAgentRegistersNothing proves a failed dispatch leaves no sink
// and returns no disconnect channel.
func TestSendAndRegisterTerminalSink_NoAgentRegistersNothing(t *testing.T) {
	_, agentHub, agentID := setupHubServer(t)

	disconnect, err := agentHub.SendAndRegisterTerminalSink(
		"term-orphan",
		agentID,
		make(chan wire.Envelope, 1),
		&wire.Envelope{Type: wire.TypeActionRequest, ID: "term-start"},
	)
	if err == nil {
		t.Fatal("SendAndRegisterTerminalSink: want error for disconnected agent, got nil")
	}

	if disconnect != nil {
		t.Error("disconnect channel returned despite send failure")
	}

	if _, ok := agentHub.TerminalSessionAgentID("term-orphan"); ok {
		t.Error("terminal sink registered despite send failure")
	}
}

// TestSendAndRegisterStream_ConcurrentReconnects is a race-detector smoke test: repeatedly
// reconnecting the agent while streams are registered must never split an entry from its
// delivery session, deadlock, or race the registries.
func TestSendAndRegisterStream_ConcurrentReconnects(t *testing.T) {
	srv, agentHub, agentID := setupHubServer(t)

	conns := make([]*websocket.Conn, 0, 6)

	conns = append(conns, dialHubAgent(t, srv, agentID))

	done := make(chan struct{})

	go func() {
		defer close(done)

		for i := range 20 {
			_ = agentHub.SendAndRegisterStream(
				"stream-"+strconv.Itoa(i),
				agentID,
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
	srv, agentHub, agentID, _ := setupHubServerWithQueries(t)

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
				&wire.Envelope{Type: wire.TypeActionRequest, ID: streamID},
			)
		}()

		go func() {
			defer wg.Done()

			conn.CloseNow()
		}()

		wg.Wait()
	}

	// Let the last session's teardown settle before asserting the registry is empty.
	time.Sleep(300 * time.Millisecond)

	for i := range iterations {
		streamID := "leak-" + strconv.Itoa(i)
		if _, ok := agentHub.StreamAgentID(streamID); ok {
			t.Errorf("stream %q leaked after racing its owning session's disconnect", streamID)
		}
	}
}
