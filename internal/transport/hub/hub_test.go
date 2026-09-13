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
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// setupHubServer returns a test HTTP server with a Hub's ConnectHandler mounted,
// and an in-memory DB with the given agent pre-enrolled (token hash "testhash").
func setupHubServer(t *testing.T) (*httptest.Server, *hub.Hub, string) {
	t.Helper()

	return setupHubServerWithOptions(t)
}

// setupHubServerWithOptions is setupHubServer with hub options applied — used by the liveness tests,
// which need a probe cadence measured in milliseconds rather than the 30-second default.
func setupHubServerWithOptions(
	t *testing.T,
	opts ...hub.Option,
) (*httptest.Server, *hub.Hub, string) {
	t.Helper()

	ctx := context.Background()

	queries := dbtest.Queries(t)

	const agentID = "test-agent-hub"
	// Pre-computed bcrypt hash of "rawtoken" at MinCost — not a real credential.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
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

	h := hub.New(queries, nil, opts...)

	mux := http.NewServeMux()
	mux.HandleFunc("/connect", h.ConnectHandler)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return srv, h, agentID
}

func TestSend_AgentNotConnected(t *testing.T) {
	t.Parallel()

	_, h, _ := setupHubServer(t)

	err := h.Send("nonexistent-agent", &wire.Envelope{Type: wire.TypePing})
	if err == nil {
		t.Fatal("expected error sending to disconnected agent")
	}
}

func TestSend_QueuesMessageToConnectedAgent(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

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

	ctx := context.Background()

	queries := dbtest.Queries(t)

	const agentID = "test-agent-hub-fk"
	// Pre-computed bcrypt hash of "rawtoken" at MinCost — not a real credential.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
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
) (*httptest.Server, *hub.Hub, string, *eventbus.Bus, *db.Queries) {
	t.Helper()

	ctx := context.Background()

	queries := dbtest.Queries(t)

	const agentID = "test-agent-hub-bus"
	// Pre-computed bcrypt hash of "rawtoken" at MinCost — not a real credential.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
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

	return srv, h, agentID, bus, queries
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

// TestUpsertNode_PublishesNodeStatusChangedOnTransition covers the node.status_changed event
// added to fix conflating Swarm node health with agent Docker health (notifications.md
// "node.unhealthy" must come from a node's own Swarm status, not agent.status_changed): no event
// on a node's first snapshot, an event on a real transition, and no event when status repeats.
func TestUpsertNode_PublishesNodeStatusChangedOnTransition(t *testing.T) {
	t.Parallel()

	srv, _, agentID, bus, _ := setupHubServerWithBus(t)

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
	t.Parallel()

	srv, _, agentID, bus, _ := setupHubServerWithBus(t)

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
	t.Parallel()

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
	t.Parallel()

	srv, agentHub, agentID, queries := setupHubServerWithQueries(t)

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

	// Wait for the stale, second snapshot to be processed (and rejected) before asserting.
	syncSession(t, ctx, agentHub, conn)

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
// actually removed from Swarm, the confirmed cluster-wide leader's authoritative "I see zero
// services" snapshot must still be able to prune the row, even though it was never the one that
// wrote it — pruning is not scoped to the row's own agent_id, only to clusterWideKindsStep's
// confirmed leader (a separate, hub-wide concept from any individual row's owner).
func TestPruneServicesNotIn_RemovesRowLastWrittenByADifferentAgent(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentA, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	connA, connB, agentB := dialSecondTestAgent(t, ctx, srv, agentA, queries)

	const serviceID = "svc-prune-owner-1"

	// Agent A reports the service first, twice — clusterWideKindsStep requires two consecutive
	// snapshots from the same agent before trusting it to prune (see
	// clusterAuthorityConfirmThreshold), so this is what makes A the confirmed leader below.
	sendServiceSnapshotAt(t, ctx, connA, serviceID, "", "2020-01-01T00:00:00Z")
	waitForServiceField(t, ctx, queries, serviceID, func(svc *db.Service) bool {
		return svc.CollectedAt == "2020-01-01T00:00:00Z"
	}, "agent A's snapshot to land")
	sendServiceSnapshotAt(t, ctx, connA, serviceID, "", "2020-01-01T00:00:01Z")
	waitForServiceField(t, ctx, queries, serviceID, func(svc *db.Service) bool {
		return svc.CollectedAt == "2020-01-01T00:00:01Z"
	}, "agent A's second snapshot (confirming it as leader) to land")

	// ...then agent B reports the same cluster-wide service with a fresher collectedAt, becoming
	// the row's agent_id owner per UpsertService's ON CONFLICT. A single report from a new agent
	// is trusted for upsert immediately (Raft only elects an already-caught-up leader) — but it
	// also immediately displaces AND FENCES A (see decideClusterWideAuthorityLocked,
	// clusterAuthorityFenced): a stale, in-flight snapshot from a leader that has since been
	// superseded must never be trusted to delete a row the new leader only just wrote, and — since
	// A is now fenced — it can't regain that trust merely by repeating claims on the same
	// connection either.
	sendServiceSnapshotAt(t, ctx, connB, serviceID, "", "2021-01-01T00:00:00Z")
	waitForServiceField(t, ctx, queries, serviceID, func(svc *db.Service) bool {
		return svc.AgentID.String == agentB
	}, "agent B to become the row's owner")

	// Agent B is now gone (disconnected, its manager left the swarm); agent A reconnects — a
	// genuinely new session, unfenced from the start — and re-earns two consecutive confirming
	// reports before its absence-based prune is trusted.
	connA.CloseNow()
	waitSessionGone(t, agentHub, agentA)

	connA2 := dialHubAgent(t, srv, agentA)
	defer connA2.CloseNow()

	sendServiceSnapshotAt(t, ctx, connA2, serviceID, "", "2022-01-01T00:00:00Z")
	waitForServiceField(t, ctx, queries, serviceID, func(svc *db.Service) bool {
		return svc.CollectedAt == "2022-01-01T00:00:00Z"
	}, "reconnected agent A's first snapshot to land")
	sendServiceSnapshotAt(t, ctx, connA2, serviceID, "", "2022-01-01T00:00:01Z")
	waitForServiceField(t, ctx, queries, serviceID, func(svc *db.Service) bool {
		return svc.CollectedAt == "2022-01-01T00:00:01Z"
	}, "reconnected agent A's confirming snapshot to land")

	// This second consecutive report from reconnected A reaches the confirm threshold — and
	// reports zero services: the service was actually removed. Pruning must not be blocked by the
	// row's agent_id belonging to agent B.
	emptySnapshot := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2022-01-01T00:00:02Z",
		IsLeader:    true,
		Services:    []wire.ServiceRecord{},
	}

	rawPayload, marshalErr := json.Marshal(emptySnapshot)
	if marshalErr != nil {
		t.Fatalf("marshal empty snapshot: %v", marshalErr)
	}

	writeErr := wsjson.Write(ctx, connA2, wire.Envelope{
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

	// A real, current timestamp — the hub now rejects a missing/invalid collectedAt outright
	// (see handleInventorySnapshot), matching what every real agent always sends.
	sendServiceSnapshotAt(
		t,
		ctx,
		conn,
		serviceID,
		updateState,
		time.Now().UTC().Format(time.RFC3339),
	)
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

// nextServiceStatusEvent returns the payload of the next service.status_changed event received
// within timeout, discarding any other event types, or nil if none arrives.
func nextServiceStatusEvent(sub *eventbus.Subscription, timeout time.Duration) map[string]string {
	deadline := time.After(timeout)

	for {
		select {
		case evt := <-sub.C():
			if evt.Type != eventbus.EventServiceStatusChanged {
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

// TestServiceSnapshot_PublishesStatusChangedForSameSnapshotTaskTransition guards the fix for a
// bug where a service's replica-count status_changed event was only ever detected by comparing
// the incoming record's own reported ReplicasRunning against what was already stored -- both of
// which can be identical even though a task in this *same* snapshot transitions running -> failed,
// because the services step runs before the tasks step (snapshotSteps) and replicas_running is
// derived live from the tasks table, not from the service record's own (possibly stale) field.
// The event must fire based on the live count actually changing once the tasks step commits.
func TestServiceSnapshot_PublishesStatusChangedForSameSnapshotTaskTransition(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, bus, queries := setupHubServerWithBus(t)

	sub := bus.Subscribe()
	defer sub.Unsubscribe()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)

	drainEvents(sub)

	// Initial snapshot: service reports 1 running replica, backed by one running task.
	initial := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindTask, wire.KindService, wire.KindNode},
		CollectedAt: "2026-01-01T00:00:00Z",
		IsLeader:    true,
		Services: []wire.ServiceRecord{
			{
				ServiceID:       "svc-task-driven",
				Name:            "svc-task-driven",
				Mode:            "replicated",
				ImageRef:        "nginx:latest",
				ReplicasDesired: 1,
				ReplicasRunning: 1,
				Version:         1,
				CollectedAt:     "2026-01-01T00:00:00Z",
			},
		},
		Tasks: []wire.TaskRecord{
			{
				TaskID:       "task-1",
				ServiceID:    "svc-task-driven",
				CurrentState: "running",
				DesiredState: "running",
				ImageRef:     "nginx:latest",
				Version:      1,
				CollectedAt:  "2026-01-01T00:00:00Z",
			},
		},
	}

	writeSnapshot(t, ctx, conn, &initial, "snapshot-initial")
	syncSession(t, ctx, agentHub, conn)
	drainEvents(sub)

	waitForServiceField(t, ctx, queries, "svc-task-driven", func(svc *db.Service) bool {
		return svc.ReplicasRunning.Valid && svc.ReplicasRunning.Int64 == 1
	}, "initial replicas_running=1 to land")

	// Follow-up snapshot: the service record STILL says 1 (the agent's own Docker aggregate
	// hasn't caught up yet, or simply wasn't the trigger), but the task in this same payload has
	// transitioned to failed. The live, task-derived count must drop to 0 and publish a
	// status_changed event reflecting that -- not silently miss it because the service-level
	// field never changed.
	transition := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindTask, wire.KindService, wire.KindNode},
		CollectedAt: "2026-01-01T00:01:00Z",
		IsLeader:    true,
		Services: []wire.ServiceRecord{
			{
				ServiceID:       "svc-task-driven",
				Name:            "svc-task-driven",
				Mode:            "replicated",
				ImageRef:        "nginx:latest",
				ReplicasDesired: 1,
				ReplicasRunning: 1,
				Version:         1,
				CollectedAt:     "2026-01-01T00:00:00Z",
			},
		},
		Tasks: []wire.TaskRecord{
			{
				TaskID:       "task-1",
				ServiceID:    "svc-task-driven",
				CurrentState: "failed",
				DesiredState: "running",
				ImageRef:     "nginx:latest",
				Version:      2,
				CollectedAt:  "2026-01-01T00:01:00Z",
			},
		},
	}

	writeSnapshot(t, ctx, conn, &transition, "snapshot-transition")

	event := nextServiceStatusEvent(sub, 2*time.Second)
	if event == nil {
		t.Fatal(
			"expected a service.status_changed event for the same-snapshot task transition, got none",
		)
	}

	if event["serviceId"] != "svc-task-driven" || event["status"] != "0/1" ||
		event["previousStatus"] != "1/1" {
		t.Errorf(
			"service.status_changed payload = %+v, want serviceId=svc-task-driven status=0/1 previousStatus=1/1",
			event,
		)
	}
}

// TestConnect_ScrubsDanglingTaskReferences covers the case where a snapshot's task references a
// service (or node) that isn't present in that same snapshot — e.g. a Swarm task lingering after
// its service was removed. Before the fix, the task's dangling service_id/node_id FK caused the
// whole snapshot to abort mid-way, so later steps (containers, networks, ...) were never applied.
// The hub must instead null out the dangling reference and keep processing the rest of the
// snapshot.
func TestConnect_ScrubsDanglingTaskReferences(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHubServerWithQueries(t)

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
		Kinds:       []wire.InventoryKind{wire.KindContainer},
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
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

	// Wait for the hub to process the snapshot.
	syncSession(t, ctx, agentHub, conn)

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	waitSessionGone(t, h, agentID)

	// After session ends, Send should fail gracefully (not panic).
	_ = h.Send(agentID, &wire.Envelope{Type: wire.TypePing})
}

// TestHandleMessage_IgnoresTerminalEnvelopes covers the WP3 no-op cases added ahead of WP4's
// real terminal session routing: the hub must not error, panic, or tear down the agent session
// when it receives terminal.* envelopes it does not yet route anywhere.
func TestHandleMessage_IgnoresTerminalEnvelopes(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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

// A canceled caller must be refused even when the buffer has room — the case the full-buffer test
// above cannot pin, because the write loop frees a slot the moment it picks a frame up to write.
// With cancellation and a free slot both ready, a single combined select chooses between them at
// random, so an abandoned terminal session's keystroke reached the agent about half the time.
func TestSendWait_ContextCanceledWithRoomInBuffer(t *testing.T) {
	t.Parallel()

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

	sendCtx, sendCancel := context.WithCancel(context.Background())
	sendCancel()

	err = h.SendWait(sendCtx, agentID, &wire.Envelope{Type: wire.TypePing})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("SendWait error = %v, want context.Canceled", err)
	}
}

func TestSendWait_DeliversWhenBufferHasRoom(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

	srv, _, agentID, bus, queries := setupHubServerWithBus(t)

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
	t.Parallel()

	srv, _, agentID, bus, queries := setupHubServerWithBus(t)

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
	t.Parallel()

	srv, _, agentID, bus, queries := setupHubServerWithBus(t)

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
	t.Parallel()

	srv, _, agentID, bus, queries := setupHubServerWithBus(t)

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

// enrollGaugeTestAgent enrolls agentID with the credential dialHubAgent presents. The
// runhold_agent_connected gauge is process-global and keyed by agent ID, and a session another test
// opened under the shared setupHubServerWithQueries agent can tear down late and zero that series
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
	t.Parallel()

	srv, agentHub, _, queries := setupHubServerWithQueries(t)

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
	t.Parallel()

	srv, agentHub, _, queries := setupHubServerWithQueries(t)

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
	t.Parallel()

	srv, agentHub, agentID := setupHubServer(t)

	conn := dialHubAgent(t, srv, agentID)

	const sessionID = "term-atomic"

	disconnect, _, err := agentHub.SendAndRegisterTerminalSink(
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
// and returns neither channel.
func TestSendAndRegisterTerminalSink_NoAgentRegistersNothing(t *testing.T) {
	t.Parallel()

	_, agentHub, agentID := setupHubServer(t)

	disconnect, overflow, err := agentHub.SendAndRegisterTerminalSink(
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

	if overflow != nil {
		t.Error("overflow channel returned despite send failure")
	}

	if _, ok := agentHub.TerminalSessionAgentID("term-orphan"); ok {
		t.Error("terminal sink registered despite send failure")
	}
}

// registerTerminalSinkForTest dispatches a terminal sink registration on a live agent connection
// and drains the dispatched envelope off the socket, so the agent's outbound buffer is not left
// holding it. The sink it registers is never drained, which is the point: both callers are proving
// what the hub does once it is full.
func registerTerminalSinkForTest(
	t *testing.T,
	agentHub *hub.Hub,
	conn *websocket.Conn,
	sessionID, agentID string,
) <-chan struct{} {
	t.Helper()

	sink := make(chan wire.Envelope, hub.TerminalSinkBufSize)

	_, overflow, err := agentHub.SendAndRegisterTerminalSink(
		sessionID,
		agentID,
		sink,
		&wire.Envelope{Type: wire.TypeActionRequest, ID: "term-start-" + sessionID},
	)
	if err != nil {
		t.Fatalf("SendAndRegisterTerminalSink: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var dispatched wire.Envelope

	readErr := wsjson.Read(ctx, conn, &dispatched)
	if readErr != nil {
		t.Fatalf("read dispatched terminal.start: %v", readErr)
	}

	return overflow
}

// writeTerminalOutput sends one agent-origin terminal.output envelope for sessionID.
func writeTerminalOutput(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	sessionID string,
	seq int,
) {
	t.Helper()

	payload, marshalErr := json.Marshal(wire.TerminalOutputPayload{
		SessionID: sessionID,
		Data:      []byte("chunk-" + strconv.Itoa(seq)),
	})
	if marshalErr != nil {
		t.Fatalf("marshal terminal output payload: %v", marshalErr)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeTerminalOutput,
		ID:      "term-output-" + strconv.Itoa(seq),
		Payload: payload,
	})
	if writeErr != nil {
		t.Fatalf("write terminal.output %d: %v", seq, writeErr)
	}
}

// TestRouteTerminalFrame_FullSinkDoesNotStallAgentReadLoop is the reason terminal routing is
// non-blocking. The agent's read loop is the single goroutine that also dispatches that agent's
// heartbeats, inventory and action results, so a browser tab that stops reading its terminal must
// not be able to hold the rest of the node hostage. The sink here is never drained; the
// action.result written after it still has to come back promptly.
func TestRouteTerminalFrame_FullSinkDoesNotStallAgentReadLoop(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID := setupHubServer(t)

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	const sessionID = "term-sess-stalled"

	overflow := registerTerminalSinkForTest(t, agentHub, conn, sessionID, agentID)

	defer agentHub.UnregisterTerminalSink(sessionID)

	const envelopeID = "action-req-during-stall"

	resultCh := make(chan wire.ActionResultPayload, 1)
	agentHub.RegisterPending(envelopeID, resultCh)

	defer agentHub.UnregisterPending(envelopeID)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// One more frame than the sink can hold, so the last ones are certain to be dropped.
	for seq := range hub.TerminalSinkBufSize * 2 {
		writeTerminalOutput(t, ctx, conn, sessionID, seq)
	}

	resultPayload, marshalErr := json.Marshal(wire.ActionResultPayload{
		OperationID: "op-during-stall",
		Status:      wire.ActionStatusSuccess,
	})
	if marshalErr != nil {
		t.Fatalf("marshal action result: %v", marshalErr)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeActionResult,
		ID:      envelopeID,
		Payload: resultPayload,
	})
	if writeErr != nil {
		t.Fatalf("write action.result: %v", writeErr)
	}

	select {
	case got := <-resultCh:
		if got.OperationID != "op-during-stall" {
			t.Errorf("operationID = %q, want op-during-stall", got.OperationID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("action.result did not arrive: the undrained terminal sink stalled the read loop")
	}

	select {
	case <-overflow:
	case <-time.After(3 * time.Second):
		t.Fatal("overflow was not signaled after the sink was overrun")
	}
}

// TestRouteTerminalFrame_OverflowSignalledOnce pins the idempotence of the overflow signal. Every
// dropped frame after the first is the same condition, and a second close would panic on the
// agent's read loop — taking the whole agent connection down. The connection staying usable
// afterwards is what proves it did not happen.
func TestRouteTerminalFrame_OverflowSignalledOnce(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID := setupHubServer(t)

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	const sessionID = "term-sess-overflow-once"

	overflow := registerTerminalSinkForTest(t, agentHub, conn, sessionID, agentID)

	defer agentHub.UnregisterTerminalSink(sessionID)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Far more frames than the sink can hold: many separate drops, one signal.
	for seq := range hub.TerminalSinkBufSize * 4 {
		writeTerminalOutput(t, ctx, conn, sessionID, seq)
	}

	select {
	case <-overflow:
	case <-time.After(3 * time.Second):
		t.Fatal("overflow was not signaled after the sink was overrun")
	}

	// A second receive on a closed channel returns immediately; what matters is that the read
	// loop survived every subsequent drop, which an action.result round trip demonstrates.
	const envelopeID = "action-req-after-overflow"

	resultCh := make(chan wire.ActionResultPayload, 1)
	agentHub.RegisterPending(envelopeID, resultCh)

	defer agentHub.UnregisterPending(envelopeID)

	resultPayload, marshalErr := json.Marshal(wire.ActionResultPayload{
		OperationID: "op-after-overflow",
		Status:      wire.ActionStatusSuccess,
	})
	if marshalErr != nil {
		t.Fatalf("marshal action result: %v", marshalErr)
	}

	writeErr := wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeActionResult,
		ID:      envelopeID,
		Payload: resultPayload,
	})
	if writeErr != nil {
		t.Fatalf("write action.result: %v", writeErr)
	}

	select {
	case got := <-resultCh:
		if got.OperationID != "op-after-overflow" {
			t.Errorf("operationID = %q, want op-after-overflow", got.OperationID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("agent read loop died after repeated terminal-sink overflow")
	}
}

// TestSendAndRegisterStream_ConcurrentReconnects is a race-detector smoke test: repeatedly
// reconnecting the agent while streams are registered must never split an entry from its
// delivery session, deadlock, or race the registries.
func TestSendAndRegisterStream_ConcurrentReconnects(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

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

// TestServiceSnapshot_NonLeaderSnapshotIgnoredForClusterWideKinds exercises the full wire path: a
// manager that does not currently observe itself as Swarm leader (IsLeader=false) must never
// mutate cluster-wide inventory — not even to upsert, let alone prune — see clusterWideKindsStep
// and InventorySnapshotPayload.IsLeader for why no version or cluster-version field can stand in
// for this (SwarmKit's list handlers answer from a local, possibly-stale store.View()).
func TestServiceSnapshot_NonLeaderSnapshotIgnoredForClusterWideKinds(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentA, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentA)

	nonLeader := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:00:00Z",
		IsLeader:    false,
		Services: []wire.ServiceRecord{
			{
				ServiceID:   "svc-non-leader",
				Name:        "svc-non-leader",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     1,
				CollectedAt: "2026-01-01T00:00:00Z",
			},
		},
	}

	writeSnapshot(t, ctx, conn, &nonLeader, "snapshot-non-leader")
	syncSession(t, ctx, agentHub, conn)

	_, err := queries.GetServiceByID(ctx, "svc-non-leader")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf(
			"a non-leader's cluster-wide snapshot must not upsert, got err=%v (want sql.ErrNoRows)",
			err,
		)
	}
}

// TestServiceSnapshot_NewCandidateLeaderCanUpsertButNotYetPrune exercises the grace period a
// brand-new leader claim gets before its absence-based prune decisions are trusted — the scenario
// a real failover produces: an old leader wrote svc-b and is now gone; a new manager takes over
// and dials in claiming IsLeader=true. Its first snapshot may upsert immediately (Raft only
// elects an already-caught-up candidate) but must not prune svc-b just because this one snapshot
// doesn't list it — a single report isn't enough to rule out this specific manager's local
// store.View() simply not being caught up yet (see clusterWideKindsStep). Only once the same
// agent reports a second consecutive cluster-wide snapshot is it confirmed and its absence-based
// prune trusted — including for that same, confirming snapshot.
func TestServiceSnapshot_NewCandidateLeaderCanUpsertButNotYetPrune(t *testing.T) {
	t.Parallel()

	srv, _, agentA, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// svc-b as if written earlier by a now-departed leader; agentA has never reported anything.
	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-b",
		Name:        "svc-b",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     1,
		CollectedAt: "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("seed svc-b: %v", err)
	}

	conn := dialHubAgent(t, srv, agentA)

	// agentA's first-ever cluster-wide snapshot: claims leadership, lists only svc-a. Candidate,
	// streak=1 — not yet confirmed.
	candidate := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:01:00Z",
		IsLeader:    true,
		Services: []wire.ServiceRecord{
			{
				ServiceID:   "svc-a",
				Name:        "svc-a",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     1,
				CollectedAt: "2026-01-01T00:01:00Z",
			},
		},
	}

	writeSnapshot(t, ctx, conn, &candidate, "snapshot-candidate")

	waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
		return svc.Version == 1
	}, "svc-a's candidate-round write to land")

	_, err = queries.GetServiceByID(ctx, "svc-b")
	if err != nil {
		t.Fatalf(
			"svc-b must survive an unconfirmed candidate's first absence report: %v", err)
	}

	// Same agent's second consecutive cluster-wide snapshot, still only svc-a: streak reaches the
	// confirm threshold on this call, and this call's own prune decision is now trusted.
	confirmed := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:02:00Z",
		IsLeader:    true,
		Services: []wire.ServiceRecord{
			{
				ServiceID:   "svc-a",
				Name:        "svc-a",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     2,
				CollectedAt: "2026-01-01T00:02:00Z",
			},
		},
	}

	writeSnapshot(t, ctx, conn, &confirmed, "snapshot-confirmed")

	waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
		return svc.Version == 2
	}, "svc-a's confirming-round write to land")

	_, err = queries.GetServiceByID(ctx, "svc-b")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("svc-b should now be pruned by the confirmed leader's absence report, got err=%v",
			err)
	}
}

// TestServiceSnapshot_CompetingLeaderClaimRevokesOldAuthority guards the blocker scenario a
// review of the first version of this fix found: agent A is confirmed cluster-wide authority, B
// then claims leadership once and creates a brand-new service X that only B has ever seen (A's
// own view predates X's existence). This must displace AND fence A, AND force-close A's
// connection right there (see decideClusterWideAuthorityLocked): if the connection were left
// open, two of A's own already-in-flight/delayed snapshots (collected before X existed) could
// arrive consecutively afterward and — absent fencing — silently re-earn prune trust and
// permanently tombstone X, which B could then never legitimately restore. Closing the connection
// the moment A is fenced makes that scenario structurally impossible: A has nothing left to send
// on any longer, and its own eventual reconnect starts over unfenced (see
// TestClusterWideAuthority_FencedSessionMustReconnectToRegainAuthority).
func TestServiceSnapshot_CompetingLeaderClaimRevokesOldAuthority(t *testing.T) {
	t.Parallel()

	srv, _, agentA, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	connA, connB, _ := dialSecondTestAgent(t, ctx, srv, agentA, queries)

	// A confirms as authority, reporting only the pre-existing svc-old.
	sendServiceSnapshotAt(t, ctx, connA, "svc-old", "", "2020-01-01T00:00:00Z")
	waitForServiceField(t, ctx, queries, "svc-old", func(svc *db.Service) bool {
		return svc.CollectedAt == "2020-01-01T00:00:00Z"
	}, "agent A's first snapshot to land")
	sendServiceSnapshotAt(t, ctx, connA, "svc-old", "", "2020-01-01T00:00:01Z")
	waitForServiceField(t, ctx, queries, "svc-old", func(svc *db.Service) bool {
		return svc.CollectedAt == "2020-01-01T00:00:01Z"
	}, "agent A's confirming snapshot to land")

	// B claims leadership once and reports a brand-new service X that A has never seen. This
	// displaces AND fences A, and forces A's connection closed.
	sendServiceSnapshotAt(t, ctx, connB, "svc-new-from-b", "", "2021-01-01T00:00:00Z")
	waitForServiceField(t, ctx, queries, "svc-new-from-b", func(*db.Service) bool {
		return true
	}, "agent B's new service to land")

	// A's connection must now be dead: any further attempt to send on it fails outright, so its
	// own already-in-flight or delayed snapshots (which this test cannot even construct anymore,
	// since there is no live connection left to send them on) can never reach the hub.
	deadline := time.After(2 * time.Second)

	for {
		writeErr := wsjson.Write(ctx, connA, wire.Envelope{
			Type:    wire.TypeInventorySnapshot,
			ID:      "snapshot-should-fail",
			Payload: json.RawMessage(`{}`),
		})
		if writeErr != nil {
			break
		}

		select {
		case <-deadline:
			t.Fatal("agent A's connection was never force-closed after being displaced by B")
		case <-time.After(20 * time.Millisecond):
		}
	}

	svcOld, err := queries.GetServiceByID(ctx, "svc-old")
	if err != nil {
		t.Fatalf("svc-old must still exist: %v", err)
	}

	if svcOld.Version != 0 {
		t.Errorf("svc-old.version: got %d, want 0 (unchanged)", svcOld.Version)
	}

	_, err = queries.GetServiceByID(ctx, "svc-new-from-b")
	if err != nil {
		t.Fatalf("svc-new-from-b must survive, got err=%v", err)
	}

	tomb, tombErr := queries.GetResourceTombstone(ctx, "service", "svc-new-from-b")
	if tombErr == nil {
		t.Fatalf("svc-new-from-b must not be tombstoned, got %+v", tomb)
	} else if !errors.Is(tombErr, sql.ErrNoRows) {
		t.Fatalf("check tombstone: %v", tombErr)
	}
}

// TestClusterWideAuthority_FencedSessionMustReconnectToRegainAuthority guards the only way back
// for a fenced session: reconnecting. A is displaced and fenced (and force-closed) by B; A
// reconnects — a genuinely new *session, never in the fenced set — and re-earns cluster-wide
// authority the normal way, via two fresh consecutive claims.
func TestClusterWideAuthority_FencedSessionMustReconnectToRegainAuthority(t *testing.T) {
	t.Parallel()

	srv, _, agentA, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	connA, connB, _ := dialSecondTestAgent(t, ctx, srv, agentA, queries)

	// Seed svc-b as if from an earlier, already-departed authority.
	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   "svc-b",
		Name:        "svc-b",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     1,
		CollectedAt: "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("seed svc-b: %v", err)
	}

	// A's first report.
	sendServiceSnapshotAt(t, ctx, connA, "svc-a", "", "2026-01-01T00:01:00Z")
	waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
		return svc.CollectedAt == "2026-01-01T00:01:00Z"
	}, "agent A's first snapshot to land")

	// B claims once, displacing, fencing, and force-closing A's connection.
	sendServiceSnapshotAt(t, ctx, connB, "svc-b-owner-check", "", "2026-01-01T00:02:00Z")
	waitForServiceField(t, ctx, queries, "svc-b-owner-check", func(*db.Service) bool {
		return true
	}, "agent B's interleaving snapshot to land")

	// A reconnects: a brand-new session, unfenced, that still needs two fresh consecutive claims.
	deadline := time.After(2 * time.Second)

	for {
		writeErr := wsjson.Write(ctx, connA, wire.Envelope{
			Type:    wire.TypeInventorySnapshot,
			ID:      "snapshot-should-fail",
			Payload: json.RawMessage(`{}`),
		})
		if writeErr != nil {
			break
		}

		select {
		case <-deadline:
			t.Fatal("agent A's connection was never force-closed after being displaced by B")
		case <-time.After(20 * time.Millisecond):
		}
	}

	connA2 := dialHubAgent(t, srv, agentA)
	defer connA2.CloseNow()

	sendServiceSnapshotAt(t, ctx, connA2, "svc-a", "", "2026-01-01T00:06:00Z")
	waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
		return svc.CollectedAt == "2026-01-01T00:06:00Z"
	}, "reconnected A's first snapshot to land")

	_, err = queries.GetServiceByID(ctx, "svc-b")
	if err != nil {
		t.Fatalf("svc-b must survive reconnected A's first (unconfirmed) claim: %v", err)
	}

	sendServiceSnapshotAt(t, ctx, connA2, "svc-a", "", "2026-01-01T00:07:00Z")
	waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
		return svc.CollectedAt == "2026-01-01T00:07:00Z"
	}, "reconnected A's confirming snapshot to land")

	_, err = queries.GetServiceByID(ctx, "svc-b")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf(
			"svc-b should now be pruned by reconnected A's fresh confirmation, got err=%v", err)
	}
}

// TestClusterWideAuthority_FenceSurvivesDisplacingClaimantDeparture guards the blocker a review
// found: A is confirmed leader; B's claim displaces, fences, and force-closes A. If B itself then
// demotes or disconnects — its controller connection blipping does NOT mean B stopped being the
// real Swarm leader — that must NOT resurrect A's old (already-dead) connection or otherwise
// un-fence it: fencing is permanent per session and is never released as a side effect of a
// *different* session's departure (see clusterAuthorityFenced and
// decideClusterWideAuthorityLocked). A's only way back is its own reconnect, exercised here too.
func TestClusterWideAuthority_FenceSurvivesDisplacingClaimantDeparture(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		departB func(t *testing.T, ctx context.Context, agentHub *hub.Hub, connB *websocket.Conn, agentB string)
	}{
		{
			name: "demotes",
			departB: func(t *testing.T, ctx context.Context, agentHub *hub.Hub, connB *websocket.Conn, _ string) {
				t.Helper()

				bDemoted := wire.InventorySnapshotPayload{
					Kinds:       []wire.InventoryKind{wire.KindService},
					CollectedAt: "2026-01-01T00:01:01Z",
					IsLeader:    false,
					Services:    []wire.ServiceRecord{},
				}

				rawPayload, marshalErr := json.Marshal(bDemoted)
				if marshalErr != nil {
					panic(marshalErr) // test data; cannot fail
				}

				_ = wsjson.Write(ctx, connB, wire.Envelope{
					Type:    wire.TypeInventorySnapshot,
					ID:      "snapshot-b-demoted",
					Payload: rawPayload,
				})

				syncSession(t, ctx, agentHub, connB)
			},
		},
		{
			name: "disconnects",
			departB: func(t *testing.T, _ context.Context, agentHub *hub.Hub, connB *websocket.Conn, agentB string) {
				t.Helper()

				connB.CloseNow()
				waitSessionGone(t, agentHub, agentB)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			srv, agentHub, agentA, queries := setupHubServerWithQueries(t)

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			connA, connB, agentB := dialSecondTestAgent(t, ctx, srv, agentA, queries)

			// A confirms as authority.
			sendServiceSnapshotAt(t, ctx, connA, "svc-a", "", "2026-01-01T00:00:00Z")
			waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
				return svc.CollectedAt == "2026-01-01T00:00:00Z"
			}, "agent A's first snapshot to land")
			sendServiceSnapshotAt(t, ctx, connA, "svc-a", "", "2026-01-01T00:00:01Z")
			waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
				return svc.CollectedAt == "2026-01-01T00:00:01Z"
			}, "agent A's confirming snapshot to land")

			// Seed svc-old, as if written by whichever authority holds it once B displaces A.
			err := queries.UpsertService(ctx, &db.UpsertServiceParams{
				ServiceID:   "svc-old",
				Name:        "svc-old",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     1,
				CollectedAt: "2026-01-01T00:00:02Z",
			})
			if err != nil {
				t.Fatalf("seed svc-old: %v", err)
			}

			// B's claim displaces, fences, and force-closes A.
			sendServiceSnapshotAt(t, ctx, connB, "svc-b", "", "2026-01-01T00:01:00Z")
			waitForServiceField(t, ctx, queries, "svc-b", func(*db.Service) bool {
				return true
			}, "agent B's snapshot to land")

			// A's connection is already dead at this point.
			assertConnDead(t, ctx, connA)

			// B departs (either way) — this must not affect A's fence, since B's own departure
			// says nothing about A's eligibility.
			tc.departB(t, ctx, agentHub, connB, agentB)

			// svc-old and svc-b must be unaffected by any of this: nothing has been able to
			// mutate cluster-wide inventory since A was displaced.
			svcOld, err := queries.GetServiceByID(ctx, "svc-old")
			if err != nil {
				t.Fatalf("svc-old must survive B's departure: %v", err)
			}

			if svcOld.Version != 1 {
				t.Errorf("svc-old.version: got %d, want 1 (unchanged)", svcOld.Version)
			}

			_, err = queries.GetServiceByID(ctx, "svc-b")
			if err != nil {
				t.Fatalf("svc-b must survive B's own departure: %v", err)
			}

			// A's only way back is reconnecting — a fresh session, needing two fresh consecutive
			// claims like any other new candidate.
			connA2 := dialHubAgent(t, srv, agentA)
			defer connA2.CloseNow()

			sendServiceSnapshotAt(t, ctx, connA2, "svc-a", "", "2026-01-01T00:02:00Z")
			waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
				return svc.CollectedAt == "2026-01-01T00:02:00Z"
			}, "reconnected A's first snapshot to land")

			_, err = queries.GetServiceByID(ctx, "svc-old")
			if err != nil {
				t.Fatalf(
					"svc-old must survive reconnected A's first (unconfirmed) claim: %v", err)
			}

			sendServiceSnapshotAt(t, ctx, connA2, "svc-a", "", "2026-01-01T00:03:00Z")
			waitForServiceField(t, ctx, queries, "svc-a", func(svc *db.Service) bool {
				return svc.CollectedAt == "2026-01-01T00:03:00Z"
			}, "reconnected A's confirming snapshot to land")

			_, err = queries.GetServiceByID(ctx, "svc-old")
			if !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf(
					"svc-old should now be pruned by reconnected A's fresh confirmation, got err=%v",
					err,
				)
			}
		})
	}
}

// assertConnDead confirms conn's underlying connection no longer accepts writes — used to prove a
// session was force-closed (see decideClusterWideAuthorityLocked's fencing branch) without
// depending on the exact error string a given websocket implementation returns.
func assertConnDead(t *testing.T, ctx context.Context, conn *websocket.Conn) {
	t.Helper()

	deadline := time.After(2 * time.Second)

	for {
		writeErr := wsjson.Write(ctx, conn, wire.Envelope{
			Type:    wire.TypeInventorySnapshot,
			ID:      "snapshot-should-fail",
			Payload: json.RawMessage(`{}`),
		})
		if writeErr != nil {
			return
		}

		select {
		case <-deadline:
			t.Fatal("connection was never force-closed")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// TestClusterWideAuthority_ReconnectDoesNotResumeOldStreak guards that authority is bound to the
// specific session, not the agent ID: a disconnect and reconnect under the same agent ID must not
// let the new session inherit the old one's accumulated confirm streak, since the old session's
// trust says nothing about whether the new connection has actually re-observed the cluster
// consistently.
func TestClusterWideAuthority_ReconnectDoesNotResumeOldStreak(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	firstConn := dialHubAgent(t, srv, agentID)

	// firstConn's own two confirming snapshots include svc-old throughout, so its own
	// confirmation (which is itself authoritative to prune — see
	// decideClusterWideAuthorityLocked) never has cause to touch it. Only the *reconnected*
	// session's report will omit it, which is the scenario under test.
	svcOldRecord := wire.ServiceRecord{
		ServiceID:   "svc-old",
		Name:        "svc-old",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     1,
		CollectedAt: "2026-01-01T00:00:00Z",
	}

	first1 := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:01:00Z",
		IsLeader:    true,
		Services: []wire.ServiceRecord{svcOldRecord, {
			ServiceID:   "svc-x",
			Name:        "svc-x",
			Mode:        "replicated",
			ImageRef:    "nginx:latest",
			Version:     1,
			CollectedAt: "2026-01-01T00:01:00Z",
		}},
	}

	writeSnapshot(t, ctx, firstConn, &first1, "snapshot-first-1")
	waitForServiceField(t, ctx, queries, "svc-x", func(svc *db.Service) bool {
		return svc.CollectedAt == "2026-01-01T00:01:00Z"
	}, "first session's first snapshot to land")

	first2 := first1
	first2.CollectedAt = "2026-01-01T00:02:00Z"
	first2.Services = []wire.ServiceRecord{svcOldRecord, {
		ServiceID:   "svc-x",
		Name:        "svc-x",
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     2,
		CollectedAt: "2026-01-01T00:02:00Z",
	}}

	writeSnapshot(t, ctx, firstConn, &first2, "snapshot-first-2")
	waitForServiceField(t, ctx, queries, "svc-x", func(svc *db.Service) bool {
		return svc.Version == 2
	}, "first session's confirming snapshot to land")

	_, err := queries.GetServiceByID(ctx, "svc-old")
	if err != nil {
		t.Fatalf("svc-old must still exist after firstConn's own confirmation: %v", err)
	}

	firstConn.CloseNow()
	waitSessionGone(t, agentHub, agentID) // the authority revoke happens with the unregister

	secondConn := dialHubAgent(t, srv, agentID)
	defer secondConn.CloseNow()

	// The reconnected session's first report, omitting svc-old, must not be trusted to prune it —
	// it is a brand-new session with no accumulated streak, even though it shares agentID with a
	// session that was previously confirmed.
	notYetConfirmed := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:03:00Z",
		IsLeader:    true,
		Services: []wire.ServiceRecord{
			{
				ServiceID:   "svc-x",
				Name:        "svc-x",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     2,
				CollectedAt: "2026-01-01T00:03:00Z",
			},
		},
	}

	writeSnapshot(t, ctx, secondConn, &notYetConfirmed, "snapshot-reconnect-1")

	waitForServiceField(t, ctx, queries, "svc-x", func(svc *db.Service) bool {
		return svc.Version == 2
	}, "reconnected session's first update to land")

	_, err = queries.GetServiceByID(ctx, "svc-old")
	if err != nil {
		t.Fatalf(
			"svc-old must survive the reconnected session's first (unconfirmed) report: %v", err)
	}

	// A second consecutive report from the same (reconnected) session confirms it fresh.
	confirmed := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:04:00Z",
		IsLeader:    true,
		Services: []wire.ServiceRecord{
			{
				ServiceID:   "svc-x",
				Name:        "svc-x",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     3,
				CollectedAt: "2026-01-01T00:04:00Z",
			},
		},
	}

	writeSnapshot(t, ctx, secondConn, &confirmed, "snapshot-reconnect-2")

	waitForServiceField(t, ctx, queries, "svc-x", func(svc *db.Service) bool {
		return svc.Version == 3
	}, "reconnected session's second update to land")

	_, err = queries.GetServiceByID(ctx, "svc-old")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf(
			"svc-old should now be pruned by the reconnected session's own confirmation, got err=%v",
			err,
		)
	}
}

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

// TestFullSnapshot_OneEnvelopeConfirmsAtMostOnce guards the blocker a review found: a single full
// snapshot declares service, config, AND secret in one envelope. If authority were decided
// separately per kind, the service kind's decision would advance the streak to 1, the config
// kind's to 2 (reaching the confirm threshold and pruning), and the secret kind's to 3 (also
// pruning) — all within this agent's first-ever message, defeating the two-envelope confirmation
// requirement entirely. Authority must be decided exactly once per envelope and reused for all
// three kinds, so a lone full snapshot can only ever count as ONE confirmation step.
func TestFullSnapshot_OneEnvelopeConfirmsAtMostOnce(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Pre-existing config/secret, as if from an earlier authoritative source.
	err := queries.UpsertConfig(ctx, &db.UpsertConfigParams{
		ConfigID:    "cfg-old",
		Name:        "cfg-old",
		CollectedAt: "2026-01-01T00:00:00Z",
		Version:     1,
	})
	if err != nil {
		t.Fatalf("seed cfg-old: %v", err)
	}

	err = queries.UpsertSecret(ctx, &db.UpsertSecretParams{
		SecretID:    "sec-old",
		Name:        "sec-old",
		CollectedAt: "2026-01-01T00:00:00Z",
		Version:     1,
	})
	if err != nil {
		t.Fatalf("seed sec-old: %v", err)
	}

	conn := dialHubAgent(t, srv, agentID)

	fullSnapshot := func(collectedAt string) *wire.InventorySnapshotPayload {
		return &wire.InventorySnapshotPayload{
			Kinds: []wire.InventoryKind{
				wire.KindService,
				wire.KindConfig,
				wire.KindSecret,
			},
			CollectedAt: collectedAt,
			IsLeader:    true,
			// Explicit, non-nil empty arrays: a legitimate report that every one of them was
			// removed, distinct from an omitted/null array (which the hub now rejects outright —
			// see validateClusterWideArraysPresent). cfg-old/sec-old must survive unless and
			// until two SEPARATE envelopes confirm this agent as authority.
			Services: []wire.ServiceRecord{},
			Configs:  []wire.ConfigRecord{},
			Secrets:  []wire.SecretRecord{},
		}
	}

	writeSnapshot(t, ctx, conn, fullSnapshot("2026-01-01T00:01:00Z"), "snapshot-1")
	syncSession(t, ctx, agentHub, conn)

	_, err = queries.GetConfigByID(ctx, "cfg-old")
	if err != nil {
		t.Fatalf("cfg-old must survive a single envelope's report, got err=%v", err)
	}

	_, err = queries.GetSecretByID(ctx, "sec-old")
	if err != nil {
		t.Fatalf("sec-old must survive a single envelope's report, got err=%v", err)
	}

	// A second, separate envelope reaches the confirm threshold; now pruning is trusted.
	writeSnapshot(t, ctx, conn, fullSnapshot("2026-01-01T00:02:00Z"), "snapshot-2")
	syncSession(t, ctx, agentHub, conn)

	_, err = queries.GetConfigByID(ctx, "cfg-old")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("cfg-old should now be pruned by the second envelope's confirmation, got err=%v",
			err)
	}

	_, err = queries.GetSecretByID(ctx, "sec-old")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("sec-old should now be pruned by the second envelope's confirmation, got err=%v",
			err)
	}
}

// TestSnapshot_StaleFollowerServiceDoesNotBreakTaskFKScrub guards the fix for a bug where the
// tasks step's FK scrub trusted raw payload.Services rather than what was actually persisted: a
// non-leader (or not-yet-confirmed) snapshot's service records are rejected outright (never
// upserted), but if the tasks step still treated them as "known" because they were merely present
// in the payload, a task referencing one of them would violate the tasks.service_id FK and abort
// the rest of the snapshot's processing (containers, networks, volumes — everything after the
// tasks step in snapshotSteps). The scrub must be checked against the database's actual state.
func TestSnapshot_StaleFollowerServiceDoesNotBreakTaskFKScrub(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)

	// This agent has never claimed leadership (IsLeader=false): its service record for
	// "svc-stale" is rejected outright, so the row is never created. The same envelope also
	// reports a new task referencing that same, never-persisted service ID, plus a container —
	// both of which must still be recorded rather than the whole snapshot aborting on an FK
	// violation.
	payload := wire.InventorySnapshotPayload{
		Kinds: []wire.InventoryKind{
			wire.KindService,
			wire.KindTask,
			wire.KindNode,
			wire.KindContainer,
		},
		CollectedAt: "2026-01-01T00:00:00Z",
		IsLeader:    false,
		Services: []wire.ServiceRecord{
			{
				ServiceID:   "svc-stale",
				Name:        "svc-stale",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     1,
				CollectedAt: "2026-01-01T00:00:00Z",
			},
		},
		Tasks: []wire.TaskRecord{
			{
				TaskID:       "task-stale-follower",
				ServiceID:    "svc-stale",
				CurrentState: "running",
				DesiredState: "running",
				ImageRef:     "nginx:latest",
				CollectedAt:  "2026-01-01T00:00:00Z",
			},
		},
		Containers: []wire.ContainerRecord{
			{
				ContainerID: "container-after-tasks-step",
				Name:        "container-after-tasks-step",
				ImageRef:    "nginx:latest",
				Status:      "running",
				CollectedAt: "2026-01-01T00:00:00Z",
			},
		},
	}

	writeSnapshot(t, ctx, conn, &payload, "snapshot-stale-follower")
	syncSession(t, ctx, agentHub, conn)

	_, err := queries.GetServiceByID(ctx, "svc-stale")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("svc-stale must never be persisted (non-leader report), got err=%v", err)
	}

	task, err := queries.GetTaskByID(ctx, "task-stale-follower")
	if err != nil {
		t.Fatalf(
			"task-stale-follower must still be recorded (with its dangling FK scrubbed), got err=%v",
			err,
		)
	}

	if task.ServiceID.Valid {
		t.Errorf(
			"task-stale-follower.service_id: got %q, want scrubbed to NULL (svc-stale was never persisted)",
			task.ServiceID.String,
		)
	}

	// The steps after tasks (containers) must still have run — this is what a snapshot-aborting
	// FK violation would have prevented.
	_, err = queries.GetContainerByID(ctx, "container-after-tasks-step")
	if err != nil {
		t.Fatalf(
			"container-after-tasks-step must be recorded (snapshot must not abort at the tasks step): %v",
			err,
		)
	}
}

// TestSnapshot_UndeclaredKindsCannotBypassClusterWideAuthority guards a bypass a review found: a
// non-leader agent (IsLeader=false) that declares only wire.KindTask in Kinds — omitting
// service/config/secret entirely — while still populating Services/Configs/Secrets records must
// not have them upserted anyway. clusterWideKindsStep used to skip the authority decision
// whenever Kinds didn't declare a cluster-wide kind (reasoning that "a snapshot that doesn't
// carry the kind can't affect leader state"), which also meant it defaulted canUpsert=true
// unconditionally — a real agent always keeps Kinds in sync with what it populates
// (collector.go), so this only ever mattered for a non-leader (or malicious) sender omitting
// Kinds specifically to bypass leader gating on its cluster-wide records. Authority must be
// decided whenever the records are present, regardless of what Kinds claims.
func TestSnapshot_UndeclaredKindsCannotBypassClusterWideAuthority(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)

	payload := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindTask},
		CollectedAt: "2026-01-01T00:00:00Z",
		IsLeader:    false,
		Services: []wire.ServiceRecord{
			{
				ServiceID:   "svc-smuggled",
				Name:        "svc-smuggled",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     1,
				CollectedAt: "2026-01-01T00:00:00Z",
			},
		},
		Configs: []wire.ConfigRecord{
			{
				ConfigID:    "cfg-smuggled",
				Name:        "cfg-smuggled",
				CollectedAt: "2026-01-01T00:00:00Z",
				Version:     1,
			},
		},
		Secrets: []wire.SecretRecord{
			{
				SecretID:    "sec-smuggled",
				Name:        "sec-smuggled",
				CollectedAt: "2026-01-01T00:00:00Z",
				Version:     1,
			},
		},
	}

	writeSnapshot(t, ctx, conn, &payload, "snapshot-undeclared-kinds")
	syncSession(t, ctx, agentHub, conn)

	_, err := queries.GetServiceByID(ctx, "svc-smuggled")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf(
			"svc-smuggled must not be upserted: a non-leader can't bypass authority by omitting"+
				" its kind from Kinds, got err=%v", err)
	}

	_, err = queries.GetConfigByID(ctx, "cfg-smuggled")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("cfg-smuggled must not be upserted via the same bypass, got err=%v", err)
	}

	_, err = queries.GetSecretByID(ctx, "sec-smuggled")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("sec-smuggled must not be upserted via the same bypass, got err=%v", err)
	}
}

// assertMalformedSnapshotDoesNotCountTowardAuthority seeds svc-seeded, sends a malformed envelope
// via sendMalformed, then proves that envelope was rejected outright rather than merely upserting
// nothing: a single well-formed envelope alone can never prune anything (the confirm threshold
// requires two), so testing only "svc-seeded survives one malformed envelope" would pass even
// without validation — it would pass for the same reason ANY unconfirmed first message can't
// prune. This instead sends the malformed envelope, then a first VALID one (asserting survival —
// if the malformed one had wrongly counted toward the streak, this valid one would be the
// CONFIRMING second and would prune), then a second VALID one (asserting the row IS now pruned —
// proving the guard doesn't block authority forever either, only the malformed input itself).
func assertMalformedSnapshotDoesNotCountTowardAuthority(
	t *testing.T,
	ctx context.Context,
	agentHub *hub.Hub,
	conn *websocket.Conn,
	queries *db.Queries,
	sendMalformed func(),
) {
	t.Helper()

	const serviceID = "svc-seeded"

	err := queries.UpsertService(ctx, &db.UpsertServiceParams{
		ServiceID:   serviceID,
		Name:        serviceID,
		Mode:        "replicated",
		ImageRef:    "nginx:latest",
		Version:     1,
		CollectedAt: "2026-01-01T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("seed %s: %v", serviceID, err)
	}

	sendMalformed()

	valid1 := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:01:00Z",
		IsLeader:    true,
		Services:    []wire.ServiceRecord{},
	}
	writeSnapshot(t, ctx, conn, &valid1, "snapshot-valid-1")
	syncSession(t, ctx, agentHub, conn)

	svc, err := queries.GetServiceByID(ctx, serviceID)
	if err != nil {
		t.Fatalf(
			"%s must survive the first valid envelope — the malformed one sent before it must"+
				" not have counted toward the confirm streak, got err=%v", serviceID, err)
	}

	if svc.Version != 1 {
		t.Errorf("%s.version: got %d, want 1 (unchanged) — the malformed envelope must not have"+
			" upserted anything either", serviceID, svc.Version)
	}

	valid2 := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:02:00Z",
		IsLeader:    true,
		Services:    []wire.ServiceRecord{},
	}
	writeSnapshot(t, ctx, conn, &valid2, "snapshot-valid-2")
	syncSession(t, ctx, agentHub, conn)

	_, err = queries.GetServiceByID(ctx, serviceID)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf(
			"%s should now be pruned by the second valid envelope's confirmation (proving normal"+
				" authority progression still works, and was only ever blocked by the malformed"+
				" input itself), got err=%v", serviceID, err)
	}
}

// TestSnapshot_MissingCollectedAtRejectedWithoutPruning guards handleInventorySnapshot's
// collectedAt validation directly: an empty collectedAt must reject the whole snapshot rather
// than being silently accepted as some default ordering value — and, critically, must not count
// toward the cluster-wide confirm streak either (see
// assertMalformedSnapshotDoesNotCountTowardAuthority).
func TestSnapshot_MissingCollectedAtRejectedWithoutPruning(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)

	assertMalformedSnapshotDoesNotCountTowardAuthority(t, ctx, agentHub, conn, queries, func() {
		payload := wire.InventorySnapshotPayload{
			Kinds:       []wire.InventoryKind{wire.KindService},
			CollectedAt: "",
			IsLeader:    true,
			Services:    []wire.ServiceRecord{},
		}
		writeSnapshot(t, ctx, conn, &payload, "snapshot-missing-collected-at")
	})
}

// TestSnapshot_InvalidCollectedAtRejectedWithoutPruning is
// TestSnapshot_MissingCollectedAtRejectedWithoutPruning's counterpart for a non-empty but
// non-RFC-3339 collectedAt (e.g. a truncated or garbled timestamp) — the same rejection must
// apply, not just to the empty-string case.
func TestSnapshot_InvalidCollectedAtRejectedWithoutPruning(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)

	assertMalformedSnapshotDoesNotCountTowardAuthority(t, ctx, agentHub, conn, queries, func() {
		payload := wire.InventorySnapshotPayload{
			Kinds:       []wire.InventoryKind{wire.KindService},
			CollectedAt: "not-a-real-timestamp",
			IsLeader:    true,
			Services:    []wire.ServiceRecord{},
		}
		writeSnapshot(t, ctx, conn, &payload, "snapshot-invalid-collected-at")
	})
}

// TestSnapshot_NullClusterWideArrayRejectedWithoutPruning guards
// validateClusterWideArraysPresent's null-array branch directly: Kinds declares "service"
// authoritative but Services is left as its Go zero value (nil), which encoding/json serializes
// as an explicit JSON null rather than omitting the key. The whole snapshot must be rejected —
// including not counting toward the confirm streak — rather than being treated as
// "authoritatively confirmed gone".
func TestSnapshot_NullClusterWideArrayRejectedWithoutPruning(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)

	assertMalformedSnapshotDoesNotCountTowardAuthority(t, ctx, agentHub, conn, queries, func() {
		payload := wire.InventorySnapshotPayload{
			Kinds:       []wire.InventoryKind{wire.KindService},
			CollectedAt: "2026-01-01T00:00:30Z",
			IsLeader:    true,
			// Services deliberately left nil, not []wire.ServiceRecord{} — encoding/json
			// serializes a nil slice as an explicit JSON null.
		}

		rawPayload, marshalErr := json.Marshal(payload)
		if marshalErr != nil {
			t.Fatalf("marshal snapshot: %v", marshalErr)
		}

		if !strings.Contains(string(rawPayload), `"services":null`) {
			t.Fatalf(
				"test precondition failed: expected the marshaled payload to contain"+
					` "services":null, got %s`, rawPayload)
		}

		writeSnapshot(t, ctx, conn, &payload, "snapshot-null-services")
	})
}

// TestSnapshot_OmittedClusterWideArrayRejectedWithoutPruning guards
// validateClusterWideArraysPresent's entirely-missing-key branch, distinct from the explicit-null
// case above: a hand-built raw envelope declares "service" authoritative in kinds but never
// includes a "services" key in the JSON object at all (not reachable via a normal
// wire.InventorySnapshotPayload{} struct literal, since encoding/json always emits the key for
// that field — this is what a genuinely malformed or hand-crafted malicious message looks like).
// Must be rejected outright, including not counting toward the confirm streak.
func TestSnapshot_OmittedClusterWideArrayRejectedWithoutPruning(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)

	assertMalformedSnapshotDoesNotCountTowardAuthority(t, ctx, agentHub, conn, queries, func() {
		// No "services" key at all, even though kinds declares "service" authoritative.
		rawPayload := json.RawMessage(
			`{"collectedAt":"2026-01-01T00:00:30Z","isLeader":true,"kinds":["service"]}`,
		)

		writeErr := wsjson.Write(ctx, conn, wire.Envelope{
			Type:    wire.TypeInventorySnapshot,
			ID:      "snapshot-omitted-services",
			Payload: rawPayload,
		})
		if writeErr != nil {
			t.Fatalf("write snapshot: %v", writeErr)
		}
	})
}

// TestInventoryDelta_ServiceRemovalIsNotHandled guards the fix for a bug where a service-removal
// inventory.delta bypassed every version/tombstone guard: handleInventoryDelta used to run a
// plain, unconditional DeleteServiceByID for wire.KindService, with no cutoff and no tombstone,
// so a delayed snapshot from a different manager that still listed the service could resurrect
// it via a plain INSERT once the row was gone. Services are cluster-wide and must only ever be
// removed through an authoritative snapshot (collector.go no longer sends this delta for
// services at all -- see its ServiceEventType handling) -- so the hub must treat a
// service-removal delta, if one somehow arrives, as a no-op rather than deleting the row.
func TestInventoryDelta_ServiceRemovalIsNotHandled(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentA, queries := setupHubServerWithQueries(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentA)

	snapshot := wire.InventorySnapshotPayload{
		Kinds:       []wire.InventoryKind{wire.KindService},
		CollectedAt: "2026-01-01T00:00:00Z",
		IsLeader:    true,
		Services: []wire.ServiceRecord{
			{
				ServiceID:   "svc-delta-remove",
				Name:        "svc-delta-remove",
				Mode:        "replicated",
				ImageRef:    "nginx:latest",
				Version:     5,
				CollectedAt: "2026-01-01T00:00:00Z",
			},
		},
	}

	writeSnapshot(t, ctx, conn, &snapshot, "snapshot-initial")

	waitForServiceField(t, ctx, queries, "svc-delta-remove", func(*db.Service) bool {
		return true
	}, "initial service write to land")

	deltaPayload := wire.InventoryDeltaPayload{
		Remove: []wire.DeltaItem{{Kind: wire.KindService, ID: "svc-delta-remove"}},
	}

	rawPayload, err := json.Marshal(deltaPayload)
	if err != nil {
		t.Fatalf("marshal delta: %v", err)
	}

	err = wsjson.Write(ctx, conn, wire.Envelope{
		Type:    wire.TypeInventoryDelta,
		ID:      "delta-service-remove",
		Payload: rawPayload,
	})
	if err != nil {
		t.Fatalf("write delta: %v", err)
	}

	syncSession(t, ctx, agentHub, conn)

	_, err = queries.GetServiceByID(ctx, "svc-delta-remove")
	if err != nil {
		t.Fatalf("service must survive a service-removal delta (not handled), got err=%v", err)
	}
}

// setupHubServerForDrain is setupHubServerWithQueries plus the *sql.DB behind it, which the drain
// tests need: the pool is capped at one connection, so a test that holds a transaction blocks every
// write a session's teardown makes — the only deterministic way to keep a drain waiting.
func setupHubServerForDrain(
	t *testing.T,
) (*httptest.Server, *hub.Hub, string, *db.Queries, *sql.DB) {
	t.Helper()

	sqlDB := dbtest.Open(t)

	ctx := context.Background()

	queries := db.New(sqlDB)

	const agentID = "test-agent-hub-drain"
	// Pre-computed bcrypt hash of "rawtoken" at MinCost — not a real credential.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err := queries.InsertAgent(ctx, &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      "hub-test-host-drain",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "worker",
		EnrolledAt:    time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("insert agent: %v", err)
	}

	agentHub := hub.New(queries, nil)

	mux := http.NewServeMux()
	mux.HandleFunc("/connect", agentHub.ConnectHandler)

	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	return srv, agentHub, agentID, queries, sqlDB
}

// TestDrainSessions_WaitsForSessionTeardown is the property the integration harness depends on:
// once DrainSessions returns, no session goroutine is still writing to the database. Both DB writes
// a teardown makes — the offline transition and the compose-capability clear — are asserted with no
// sleep and no polling in between, so a drain that returned while the handler was still running
// would fail here rather than intermittently somewhere else.
func TestDrainSessions_WaitsForSessionTeardown(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, queries, _ := setupHubServerForDrain(t)

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	ctx := context.Background()

	// Recorded after the session is up, because becomeOnline clears the capability itself: this
	// value can only be removed again by the teardown the drain is supposed to wait for.
	err := queries.UpdateAgentComposeCapability(ctx, &db.UpdateAgentComposeCapabilityParams{
		AgentID:        agentID,
		SessionID:      "drain-test-session",
		CapabilityJSON: `{"supported":true}`,
		CLIVersion:     "2.29.0",
		ReportedAt:     time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("seed compose capability: %v", err)
	}

	drainCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	err = agentHub.DrainSessions(drainCtx)
	if err != nil {
		t.Fatalf("DrainSessions: %v", err)
	}

	agentRec, err := queries.GetAgentByID(ctx, agentID)
	if err != nil {
		t.Fatalf("get agent: %v", err)
	}

	if agentRec.Status != "offline" {
		t.Errorf(
			"agent status = %q, want offline: the drain returned before the offline write",
			agentRec.Status,
		)
	}

	if agentRec.ComposeCapability.Valid {
		t.Error(
			"compose capability is still set: the drain returned before the teardown's clear, " +
				"which runs after the offline write",
		)
	}
}

// TestDrainSessions_RefusesConnectionAfterDrainStarted covers the other half of the contract: a
// connection accepted after the snapshot would never be waited for, so it must not be accepted at
// all. Production callers stop their listener first, but the hub cannot rely on that.
func TestDrainSessions_RefusesConnectionAfterDrainStarted(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, _, _ := setupHubServerForDrain(t)

	drainCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	err := agentHub.DrainSessions(drainCtx)
	if err != nil {
		t.Fatalf("DrainSessions on an idle hub: %v", err)
	}

	conn, wsResp, err := websocket.Dial(
		drainCtx,
		"ws"+srv.URL[4:]+"/connect",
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
		// The handshake itself failing is an acceptable shape of refusal.
		return
	}

	defer conn.CloseNow()

	readCtx, readCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer readCancel()

	var env wire.Envelope

	err = wsjson.Read(readCtx, conn, &env)
	if err == nil {
		t.Fatal("read on a connection made after the drain started: got nil error, want it closed")
	}

	if readCtx.Err() != nil {
		t.Fatalf("connection made after the drain started stayed open: %v", err)
	}
}

// TestDrainSessions_ReturnsErrorWhenContextExpires pins the bound: a teardown that cannot finish
// must not hold the caller past its deadline. The wedge is real rather than simulated — the test
// holds the pool's single connection in a transaction, which is exactly what a session's offline
// write then waits on.
func TestDrainSessions_ReturnsErrorWhenContextExpires(t *testing.T) {
	t.Parallel()

	srv, agentHub, agentID, _, sqlDB := setupHubServerForDrain(t)

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	tx, err := sqlDB.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("begin blocking transaction: %v", err)
	}

	// Released before the test returns so the wedged teardown can finish and the deferred DB close
	// is not racing a query that is still parked on the pool.
	defer func() {
		_ = tx.Rollback()

		settleCtx, settleCancel := context.WithTimeout(context.Background(), syncTimeout)
		defer settleCancel()

		_ = agentHub.DrainSessions(settleCtx)
	}()

	drainCtx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	err = agentHub.DrainSessions(drainCtx)
	if err == nil {
		t.Fatal("DrainSessions: got nil error, want the expired context reported")
	}

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("DrainSessions error = %v, want it to wrap context.DeadlineExceeded", err)
	}
}
