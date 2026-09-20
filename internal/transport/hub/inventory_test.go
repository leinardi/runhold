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
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/transport/wire"
)

func TestConnect_AcceptsLargeInventorySnapshot(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, h, agentID := fixture.srv, fixture.hub, fixture.agentID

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

	fixture.waitForSession(t, agentID)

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

	// An ordering barrier, not an eventual wait. What is under test is that the hub read a frame
	// above the library's default limit at all, and a cluster-wide kind is not persisted until a
	// second consecutive snapshot confirms this agent's authority — so the database says nothing
	// about this one frame, and there is no condition for testsync.WaitFor to poll.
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

// TestUpsertNode_PublishesNodeStatusChangedOnTransition covers the node.status_changed event
// added to fix conflating Swarm node health with agent Docker health (notifications.md
// "node.unhealthy" must come from a node's own Swarm status, not agent.status_changed): no event
// on a node's first snapshot, an event on a real transition, and no event when status repeats.
func TestUpsertNode_PublishesNodeStatusChangedOnTransition(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{withBus: true})
	srv, agentID, bus := fixture.srv, fixture.agentID, fixture.bus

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

	// The "online" agent.status_changed event is published as the session registers, so waiting for
	// the session is what makes draining it here reliable: it must not be mistaken for a
	// node.status_changed event below.
	fixture.waitForSession(t, agentID)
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

	fixture := setupHubServer(t, hubServerOptions{withBus: true})
	srv, agentID, bus := fixture.srv, fixture.agentID, fixture.bus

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

	fixture.waitForSession(t, agentID)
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

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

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

	fixture.waitForSession(t, agentID)

	// A real elapsed gap between snapshots, not a wait: the transitions below are asserted in
	// order, and rows stamped within the same clock tick would not be separable by their time.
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

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, agentID, queries := fixture.srv, fixture.hub, fixture.agentID, fixture.queries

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

	fixture.waitForSession(t, agentID)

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

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentA, queries := fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	connA, connB, agentB := dialSecondTestAgent(t, ctx, fixture, agentA)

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

	connA2 := fixture.dialAgent(t, agentA)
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

	fixture := setupHubServer(t, hubServerOptions{withBus: true})
	agentHub, agentID, bus, queries := fixture.hub, fixture.agentID, fixture.bus, fixture.queries

	sub := bus.Subscribe()
	defer sub.Unsubscribe()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := fixture.dialAgent(t, agentID)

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

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentHub, agentID, queries := fixture.srv, fixture.hub, fixture.agentID, fixture.queries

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

	fixture.waitForSession(t, agentID)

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

	fixture := setupHubServer(t, hubServerOptions{})
	agentHub, agentA, queries := fixture.hub, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := fixture.dialAgent(t, agentA)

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
