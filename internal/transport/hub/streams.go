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
	"encoding/json"
	"fmt"

	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// streamEntry records which agent serves a log stream and, so cleanup can be scoped to the
// socket that owns it, which session that agent was on when the stream started. A reconnect
// registers a replacement session; the dead session must reap only its own streams, never the
// replacement's (mirrors terminalSink.owner).
type streamEntry struct {
	agentID string
	owner   *session
}

// RegisterStream records that streamID is served by agentID.
// Called by the logs API handler before sending a logs.start action.
func (hub *Hub) RegisterStream(streamID, agentID string) {
	owner := hub.currentSession(agentID)

	hub.streamsMu.Lock()
	defer hub.streamsMu.Unlock()

	hub.streams[streamID] = &streamEntry{agentID: agentID, owner: owner}
}

// UnregisterStream removes the stream registry entry for streamID.
func (hub *Hub) UnregisterStream(streamID string) {
	hub.streamsMu.Lock()
	defer hub.streamsMu.Unlock()

	delete(hub.streams, streamID)
}

// SendAndRegisterStream atomically registers a log stream and dispatches its logs.start action
// on the agent's current session, binding the entry's owner to that exact session. Holding
// hub.mu across both steps closes the reconnect race: registering the owner and picking the
// send session separately would let an agent reconnect in between, delivering the action to the
// replacement session while the stream is attributed to the old one — whose teardown would then
// reap a live stream. On any send failure the entry is removed rather than left dangling.
func (hub *Hub) SendAndRegisterStream(streamID, agentID string, env *wire.Envelope) error {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	sess, ok := hub.sessions[agentID]
	if !ok {
		return fmt.Errorf("send to agent %q: %w", agentID, ErrAgentNotConnected)
	}

	hub.streamsMu.Lock()
	hub.streams[streamID] = &streamEntry{agentID: agentID, owner: sess}
	hub.streamsMu.Unlock()

	err := enqueue(sess, env)
	if err != nil {
		hub.UnregisterStream(streamID)

		return err
	}

	return nil
}

// StreamAgentID returns the agentID associated with streamID, if registered.
func (hub *Hub) StreamAgentID(streamID string) (string, bool) {
	hub.streamsMu.RLock()
	defer hub.streamsMu.RUnlock()

	entry, ok := hub.streams[streamID]
	if !ok {
		return "", false
	}

	return entry.agentID, true
}

func (hub *Hub) handleLogsChunk(payload json.RawMessage) {
	if hub.bus == nil {
		return
	}

	var chunk wire.LogsChunkPayload

	chunkErr := json.Unmarshal(payload, &chunk)
	if chunkErr != nil {
		return
	}

	hub.bus.Publish(eventbus.Event{Type: eventbus.EventLogsChunk, Payload: chunk})
}

func (hub *Hub) handleLogsEnd(payload json.RawMessage) {
	var endPayload wire.LogsEndPayload

	endErr := json.Unmarshal(payload, &endPayload)
	if endErr != nil {
		return
	}

	hub.UnregisterStream(endPayload.StreamID)

	if hub.bus == nil {
		return
	}

	hub.bus.Publish(eventbus.Event{Type: eventbus.EventLogsEnd, Payload: endPayload})
}

// cleanupAgentStreams ends every log stream owned by sess when its socket goes away. Like
// cleanupAgentTerminalSessions it is scoped by owning session, so a session superseded by a
// reconnect reaps only its own streams and never the replacement session's.
func (hub *Hub) cleanupAgentStreams(sess *session) {
	hub.streamsMu.Lock()

	var orphaned []string

	for streamID, entry := range hub.streams {
		if entry.owner == sess {
			orphaned = append(orphaned, streamID)
		}
	}

	for _, streamID := range orphaned {
		delete(hub.streams, streamID)
	}

	hub.streamsMu.Unlock()

	if hub.bus == nil {
		return
	}

	for _, streamID := range orphaned {
		hub.bus.Publish(eventbus.Event{
			Type:    eventbus.EventLogsEnd,
			Payload: wire.LogsEndPayload{StreamID: streamID, Reason: "agent_disconnected"},
		})
	}
}
