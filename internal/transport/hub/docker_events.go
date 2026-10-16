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

package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/leinardi/runhold/internal/composelabels"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/stacklabels"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// dockerEventFutureSkew is how far ahead of server time a daemon-reported OccurredAt is trusted
// as-is (clock drift between an agent's host and the controller). Anything further ahead is
// clamped to server time rather than trusted verbatim: a malformed or compromised agent could
// otherwise inject an event with a far-future timestamp that never ages out of the retention
// window (docker_events.occurred_at is the cutoff column).
const dockerEventFutureSkew = 5 * time.Minute

// allowedDockerEventTypes mirrors the type filter the agent itself applies when subscribing to
// the local daemon (dockerclient.Subscribe) — a legitimate agent never forwards anything outside
// this set. The controller cannot verify a forwarded event actually came from a daemon, so it
// re-applies the same allow-list rather than trusting whatever "type" string arrives on the wire.
var allowedDockerEventTypes = map[string]bool{
	"container": true,
	"service":   true,
	"network":   true,
	"volume":    true,
}

// allowedDockerEventAttributes mirrors eventAttributeAllowlist in
// internal/agent/collector/docker_events.go — the exact set of Docker actor attributes the
// controller will persist and forward to browsers. The controller cannot verify that a
// forwarded event actually passed through a legitimate agent's own filtering, so it re-applies
// the same allow-list at the trust boundary rather than persisting whatever "attributes" map
// arrives on the wire (wire-protocol.md: operator labels and environment values must never be
// forwarded or persisted).
var allowedDockerEventAttributes = map[string]bool{
	payloadKeyName:                true,
	"image":                       true,
	"exitCode":                    true,
	"signal":                      true,
	"driver":                      true,
	"type":                        true,
	"container":                   true,
	"replicas.new":                true,
	"replicas.old":                true,
	"updatestate.new":             true,
	"updatestate.old":             true,
	stacklabels.Namespace:         true,
	composelabels.Project:         true,
	composelabels.Service:         true,
	"com.docker.swarm.service.id": true,
	"com.docker.swarm.task.id":    true,
}

// filterDockerEventAttributes returns the subset of raw restricted to
// allowedDockerEventAttributes.
func filterDockerEventAttributes(raw map[string]string) map[string]string {
	filtered := make(map[string]string, len(raw))

	for key, value := range raw {
		if allowedDockerEventAttributes[key] {
			filtered[key] = value
		}
	}

	return filtered
}

// DockerEventBusPayload is the browser-facing shape of a forwarded Docker daemon event: the
// agent's wire payload plus the agent that observed it. Published on the event bus as
// eventbus.EventDockerEvent after the event has been persisted.
type DockerEventBusPayload struct {
	wire.DockerEventPayload

	AgentID string `json:"agentId"`
}

// handleDockerEvent persists a forwarded daemon event and republishes it to browsers.
// Persistence comes first so a browser reacting to the live event never reads a timeline
// that is missing the event it just saw.
func (hub *Hub) handleDockerEvent(ctx context.Context, sess *session, env *wire.Envelope) error {
	var payload wire.DockerEventPayload

	err := json.Unmarshal(env.Payload, &payload)
	if err != nil {
		return fmt.Errorf("unmarshal docker event: %w", err)
	}

	if payload.Action == "" || !allowedDockerEventTypes[payload.Type] {
		return nil
	}

	if payload.OccurredAt.IsZero() {
		payload.OccurredAt = env.TS
	}

	if payload.OccurredAt.After(time.Now().UTC().Add(dockerEventFutureSkew)) {
		payload.OccurredAt = time.Now().UTC()
	}

	payload.Attributes = filterDockerEventAttributes(payload.Attributes)

	err = hub.queries.InsertDockerEvent(ctx, &db.InsertDockerEventParams{
		AgentID:     sess.agentID,
		Type:        payload.Type,
		Action:      payload.Action,
		ActorID:     payload.ActorID,
		ActorName:   payload.ActorName,
		ServiceID:   payload.ServiceID,
		ContainerID: payload.ContainerID,
		Scope:       payload.Scope,
		Attributes:  payload.Attributes,
		OccurredAt:  payload.OccurredAt,
		ReceivedAt:  time.Now().UTC(),
	})
	if err != nil {
		return fmt.Errorf("persist docker event: %w", err)
	}

	if hub.bus == nil {
		return nil
	}

	hub.bus.Publish(eventbus.Event{
		Type: eventbus.EventDockerEvent,
		Payload: DockerEventBusPayload{
			DockerEventPayload: payload,
			AgentID:            sess.agentID,
		},
	})

	return nil
}
