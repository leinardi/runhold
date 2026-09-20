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

package collector

import (
	"testing"
	"time"

	"github.com/docker/docker/api/types/events"

	"github.com/leinardi/runhold/internal/transport/wire"
)

func TestDockerEventPayload_ContainerEventCorrelatesService(t *testing.T) {
	occurred := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)

	msg := &events.Message{
		Type:     events.ContainerEventType,
		Action:   events.ActionDie,
		Scope:    "local",
		TimeNano: occurred.UnixNano(),
		Actor: events.Actor{
			ID: "cnt-1",
			Attributes: map[string]string{
				"name":                        "web.1.abc",
				"image":                       "nginx:1.27",
				"exitCode":                    "137",
				"com.docker.swarm.service.id": "svc-1",
			},
		},
	}

	payload := dockerEventPayload(msg)
	if payload == nil {
		t.Fatal("payload is nil, want a container event")
	}

	if payload.ContainerID != "cnt-1" || payload.ServiceID != "svc-1" {
		t.Errorf("correlation: got container %q service %q, want cnt-1/svc-1",
			payload.ContainerID, payload.ServiceID)
	}

	if payload.ActorName != "web.1.abc" {
		t.Errorf("actor name: got %q, want web.1.abc", payload.ActorName)
	}

	if !payload.OccurredAt.Equal(occurred) {
		t.Errorf("occurred at: got %v, want %v", payload.OccurredAt, occurred)
	}
}

// Docker copies every label of the object into Actor.Attributes. Forwarding them wholesale
// would persist operator-authored values Runhold has no business storing, so the agent keeps
// only the allow-list.
func TestDockerEventPayload_DropsNonAllowlistedAttributes(t *testing.T) {
	msg := &events.Message{
		Type:   events.ServiceEventType,
		Action: events.ActionUpdate,
		Actor: events.Actor{
			ID: "svc-1",
			Attributes: map[string]string{
				"name":            "web",
				"updatestate.new": "rollback_started",
				"com.acme.secret": "hunter2",
			},
		},
	}

	payload := dockerEventPayload(msg)
	if payload == nil {
		t.Fatal("payload is nil, want a service event")
	}

	_, leaked := payload.Attributes["com.acme.secret"]
	if leaked {
		t.Error("non-allow-listed attribute was forwarded")
	}

	if payload.Attributes["updatestate.new"] != "rollback_started" {
		t.Errorf("updatestate.new: got %q, want rollback_started",
			payload.Attributes["updatestate.new"])
	}

	if payload.ServiceID != "svc-1" || payload.ContainerID != "" {
		t.Errorf("correlation: got service %q container %q, want svc-1 and empty",
			payload.ServiceID, payload.ContainerID)
	}
}

func TestDockerEventPayload_IgnoresUntrackedTypes(t *testing.T) {
	msg := &events.Message{
		Type:   events.ImageEventType,
		Action: events.ActionPull,
		Actor:  events.Actor{ID: "nginx:1.27"},
	}

	payload := dockerEventPayload(msg)
	if payload != nil {
		t.Errorf("image event: got %+v, want nil", payload)
	}
}

// A healthcheck probe emits exec_create, exec_start and exec_die every time it runs, and none of
// them changes anything the inventory records. The health status the daemon derives from those
// probes does, and arrives as its own action — so that one keeps the full path.
func TestDockerEventPayload_DropsExecActionsAndKeepsHealthStatus(t *testing.T) {
	cases := []struct {
		name        string
		action      events.Action
		wantForward bool
	}{
		{
			name:        "health status healthy",
			action:      events.Action("health_status: healthy"),
			wantForward: true,
		},
		{
			name:        "health status unhealthy",
			action:      events.Action("health_status: unhealthy"),
			wantForward: true,
		},
		{name: "die", action: events.ActionDie, wantForward: true},
		{name: "start", action: events.ActionStart, wantForward: true},
		{
			name:   "exec create with command",
			action: events.Action("exec_create: /bin/sh -c healthcheck"),
		},
		{
			name:   "exec start with command",
			action: events.Action("exec_start: /bin/sh -c healthcheck"),
		},
		{name: "exec die", action: events.Action("exec_die")},
		{name: "exec detach", action: events.Action("exec_detach")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg := &events.Message{
				Type:   events.ContainerEventType,
				Action: tc.action,
				Actor: events.Actor{
					ID:         "cnt-1",
					Attributes: map[string]string{"name": "web"},
				},
			}

			payload := dockerEventPayload(msg)

			if !tc.wantForward {
				if payload != nil {
					t.Fatalf("action %q: got %+v, want nil", tc.action, payload)
				}

				return
			}

			if payload == nil {
				t.Fatalf("action %q: got nil, want a forwarded payload", tc.action)
			}

			if payload.Action != string(tc.action) {
				t.Errorf("action: got %q, want %q", payload.Action, tc.action)
			}
		})
	}
}

// The Collector is deliberately zero-valued here: its Docker client is nil, so any call into the
// engine would panic. Returning without one is the whole point of the check — no wire message, no
// container list, no task refresh.
//
// The non-exec leg is not tested here. It needs a live client, and there is no interface seam
// under *dockerclient.Client to stand in for one; test/integration/stream_test.go covers it.
func TestHandleEvent_ExecActionsSendNothing(t *testing.T) {
	coll := &Collector{}

	actions := []events.Action{
		events.Action("exec_create: /bin/sh -c healthcheck"),
		events.Action("exec_start: /bin/sh -c healthcheck"),
		events.Action("exec_die"),
		events.Action("exec_detach"),
	}

	for _, action := range actions {
		sent := 0

		sendFn := func(_ wire.MessageType, _ any) error {
			sent++

			return nil
		}

		msg := &events.Message{
			Type:   events.ContainerEventType,
			Action: action,
			Actor:  events.Actor{ID: "cnt-1"},
		}

		coll.handleEvent(t.Context(), msg, sendFn)

		if sent != 0 {
			t.Errorf("action %q: sent %d messages, want none", action, sent)
		}
	}
}
