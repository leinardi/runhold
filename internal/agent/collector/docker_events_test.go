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
