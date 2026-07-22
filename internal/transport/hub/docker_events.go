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

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/transport/wire"
)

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

	if payload.Type == "" || payload.Action == "" {
		return nil
	}

	if payload.OccurredAt.IsZero() {
		payload.OccurredAt = env.TS
	}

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
