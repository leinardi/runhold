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

package wire

import "time"

// DockerEventPayload carries a single raw Docker daemon event forwarded by the agent
// (roadmap §16.5, "live Docker event stream"). It is independent of inventory.delta:
// the delta message re-collects the affected resource kind, whereas this message
// preserves the individual daemon event for the persisted service timeline.
//
// Attributes carry only the allow-listed keys the agent extracts from
// events.Message.Actor.Attributes — arbitrary user labels and environment values are
// never forwarded or persisted.
type DockerEventPayload struct {
	// Type is the Docker event type: container, service, network or volume.
	Type string `json:"type"`
	// Action is the Docker event action, e.g. "start", "die", "update".
	Action string `json:"action"`
	// ActorID is the ID of the object the event is about (container ID, service ID, ...).
	ActorID string `json:"actorId"`
	// ActorName is the human-readable name of the actor, when the daemon reports one.
	ActorName string `json:"actorName,omitempty"`
	// ServiceID correlates the event to a Swarm service: the actor itself for service
	// events, or the owning service for a Swarm task's container.
	ServiceID string `json:"serviceId,omitempty"`
	// ContainerID correlates the event to a container; empty for non-container events.
	ContainerID string `json:"containerId,omitempty"`
	// Scope is the daemon-reported event scope ("local" or "swarm").
	Scope string `json:"scope,omitempty"`
	// Attributes holds the allow-listed subset of the daemon's actor attributes.
	Attributes map[string]string `json:"attributes,omitempty"`
	// OccurredAt is the daemon-reported event time.
	OccurredAt time.Time `json:"occurredAt"`
}
