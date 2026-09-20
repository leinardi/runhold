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
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

func TestHandleDockerEvent_PersistsAndPublishes(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{withBus: true})
	srv, agentID, bus, queries := fixture.srv, fixture.agentID, fixture.bus, fixture.queries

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

	fixture := setupHubServer(t, hubServerOptions{withBus: true})
	srv, agentID, bus, queries := fixture.srv, fixture.agentID, fixture.bus, fixture.queries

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

	fixture := setupHubServer(t, hubServerOptions{withBus: true})
	srv, agentID, bus, queries := fixture.srv, fixture.agentID, fixture.bus, fixture.queries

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

	fixture := setupHubServer(t, hubServerOptions{withBus: true})
	srv, agentID, bus, queries := fixture.srv, fixture.agentID, fixture.bus, fixture.queries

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
