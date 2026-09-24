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
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/redact"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// StreamKind is what a log stream reads: a container's logs, a service's, or the agent's own.
type StreamKind string

const (
	StreamKindContainer StreamKind = "container"
	StreamKindService   StreamKind = "service"
	StreamKindAgent     StreamKind = "agent"
)

// MaxAgentLogStreamsPerAgent is how many streams of an agent's own logs the controller keeps open
// to one agent at once, matching the agent ring's own reader cap (logger.DefaultMaxSubscribers):
// past it the agent would refuse anyway, and the controller can say so before dispatching.
const MaxAgentLogStreamsPerAgent = 4

// maxStreamsPerKind bounds the streams of one gated kind across every agent, so a fleet of agents
// cannot be made to hold an unbounded number of followers open through one controller.
const maxStreamsPerKind = 32

// AgentStreamLease is how long a stream of an agent's own logs stays registered without being
// renewed (RenewStream). The streams are capped, and a browser that goes away without stopping its
// stream — a crash, a lost connection — would otherwise hold a slot until the agent reconnects. A
// viewer renews well inside this; an abandoned stream is reclaimed the next time one is asked for.
const AgentStreamLease = 90 * time.Second

// streamEndExpired is the logs.end reason of a stream the controller reclaimed for want of renewal.
const streamEndExpired = "expired"

var (
	// ErrAgentUnsupported is returned when the agent's live session does not speak the protocol
	// version a stream needs — including a session whose Hello has not arrived yet.
	ErrAgentUnsupported = errors.New("agent does not support this stream")
	// ErrTooManyStreams is returned when a gated stream would exceed its per-agent or global cap.
	ErrTooManyStreams = errors.New("too many streams")
)

// streamEntry records which agent serves a log stream, what the stream reads and, so cleanup can be
// scoped to the socket that owns it, which session that agent was on when the stream started. A
// reconnect registers a replacement session; the dead session must reap only its own streams,
// never the replacement's (mirrors terminalSink.owner). The owner is also what the stream's frames
// are checked against: only the session a stream was started on may feed it.
type streamEntry struct {
	agentID string
	owner   *session
	kind    StreamKind
	// leaseUntil is when the stream is reclaimed unless renewed; zero for a stream with no lease.
	leaseUntil time.Time
}

// RegisterStream records that streamID is served by agentID's current session.
func (hub *Hub) RegisterStream(streamID, agentID string, kind StreamKind) {
	owner := hub.currentSession(agentID)

	hub.streamsMu.Lock()
	defer hub.streamsMu.Unlock()

	hub.streams[streamID] = &streamEntry{agentID: agentID, owner: owner, kind: kind}
}

// UnregisterStream removes the stream registry entry for streamID.
func (hub *Hub) UnregisterStream(streamID string) {
	hub.streamsMu.Lock()
	defer hub.streamsMu.Unlock()

	delete(hub.streams, streamID)
}

// SendAndRegisterStream atomically registers a log stream and dispatches its start action on the
// agent's current session, binding the entry's owner to that exact session. Holding hub.mu across
// both steps closes the reconnect race: registering the owner and picking the send session
// separately would let an agent reconnect in between, delivering the action to the replacement
// session while the stream is attributed to the old one — whose teardown would then reap a live
// stream. On any send failure the entry is removed rather than left dangling.
func (hub *Hub) SendAndRegisterStream(
	streamID, agentID string,
	kind StreamKind,
	env *wire.Envelope,
) error {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	sess, ok := hub.sessions[agentID]
	if !ok {
		return fmt.Errorf("send to agent %q: %w", agentID, ErrAgentNotConnected)
	}

	hub.streamsMu.Lock()
	hub.streams[streamID] = &streamEntry{agentID: agentID, owner: sess, kind: kind}
	hub.streamsMu.Unlock()

	return hub.enqueueStreamStart(sess, streamID, env)
}

// SendAndRegisterStreamIf is SendAndRegisterStream behind a gate, checked in the same critical
// section on the exact session the action will be delivered to: that session's Hello must have
// arrived and advertised at least minProtocol (else ErrAgentUnsupported), and the agent must hold
// fewer than maxPerAgent streams of this kind, and the controller fewer than its global cap (else
// ErrTooManyStreams). Checking the session rather than the stored agent row matters on a downgrade:
// the row still says what the previous build spoke until the new Hello overwrites it.
func (hub *Hub) SendAndRegisterStreamIf(
	streamID, agentID string,
	kind StreamKind,
	env *wire.Envelope,
	minProtocol, maxPerAgent int,
) error {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	sess, err := hub.sessionAtLeastLocked(agentID, minProtocol)
	if err != nil {
		return err
	}

	now := hub.streamNow()

	hub.streamsMu.Lock()

	// Leases are only ever checked here, where a slot is wanted: a stream nobody renewed is
	// reclaimed before it is counted, so an abandoned one can never keep the cap full.
	reclaimed := hub.reclaimExpiredLocked(now)

	perAgent, total := 0, 0

	for _, entry := range hub.streams {
		if entry.kind != kind {
			continue
		}

		total++

		if entry.agentID == agentID {
			perAgent++
		}
	}

	refused := perAgent >= maxPerAgent || total >= maxStreamsPerKind
	if !refused {
		hub.streams[streamID] = &streamEntry{
			agentID: agentID, owner: sess, kind: kind, leaseUntil: now.Add(AgentStreamLease),
		}
	}

	hub.streamsMu.Unlock()

	hub.endReclaimed(reclaimed)

	if refused {
		return fmt.Errorf("agent %q: %w", agentID, ErrTooManyStreams)
	}

	return hub.enqueueStreamStart(sess, streamID, env)
}

// SendAndRegisterStreamAtLeast is SendAndRegisterStream behind only the protocol gate of
// SendAndRegisterStreamIf: the exact session the action is delivered to must have said Hello and
// advertised at least minProtocol, checked in the same critical section, else ErrAgentUnsupported.
// It takes no lease and no cap -- it is for a stream kind whose agent needs a newer build to serve
// it at all, not for one whose readers the agent limits.
func (hub *Hub) SendAndRegisterStreamAtLeast(
	streamID, agentID string,
	kind StreamKind,
	env *wire.Envelope,
	minProtocol int,
) error {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	sess, err := hub.sessionAtLeastLocked(agentID, minProtocol)
	if err != nil {
		return err
	}

	hub.streamsMu.Lock()
	hub.streams[streamID] = &streamEntry{agentID: agentID, owner: sess, kind: kind}
	hub.streamsMu.Unlock()

	return hub.enqueueStreamStart(sess, streamID, env)
}

// sessionAtLeastLocked returns agentID's current session when its Hello has arrived and advertised
// at least minProtocol. Checking the session rather than the stored agent row matters on a
// downgrade: the row still says what the previous build spoke until the new Hello overwrites it.
// Callers hold hub.mu, so the session checked is the one the action is then delivered to.
func (hub *Hub) sessionAtLeastLocked(agentID string, minProtocol int) (*session, error) {
	sess, ok := hub.sessions[agentID]
	if !ok {
		return nil, fmt.Errorf("send to agent %q: %w", agentID, ErrAgentNotConnected)
	}

	if !sess.helloSeen.Load() || sess.protocolVersion.Load() < int64(minProtocol) {
		return nil, fmt.Errorf("agent %q: %w", agentID, ErrAgentUnsupported)
	}

	return sess, nil
}

// RenewStream extends a leased stream's lease and reports whether the stream is still registered.
// A stream with no lease is left as it is.
func (hub *Hub) RenewStream(streamID string) bool {
	now := hub.streamNow()

	hub.streamsMu.Lock()
	defer hub.streamsMu.Unlock()

	entry, ok := hub.streams[streamID]
	if !ok {
		return false
	}

	if !entry.leaseUntil.IsZero() {
		entry.leaseUntil = now.Add(AgentStreamLease)
	}

	return true
}

// reclaimedStream is a stream removed for want of renewal, kept long enough to tell its agent and
// its browser.
type reclaimedStream struct {
	streamID string
	owner    *session
}

// reclaimExpiredLocked removes every leased stream whose lease has run out. Callers hold streamsMu
// and pass the result to endReclaimed once they have released it.
func (hub *Hub) reclaimExpiredLocked(now time.Time) []reclaimedStream {
	var reclaimed []reclaimedStream

	for streamID, entry := range hub.streams {
		if entry.leaseUntil.IsZero() || now.Before(entry.leaseUntil) {
			continue
		}

		delete(hub.streams, streamID)
		reclaimed = append(reclaimed, reclaimedStream{streamID: streamID, owner: entry.owner})
	}

	return reclaimed
}

// endReclaimed stops each reclaimed stream on its agent, which frees the agent's own reader slot,
// and ends it for any browser still listening. A stop that cannot be queued is dropped: the stream
// is already gone here, and the agent ends it anyway when its session does.
func (hub *Hub) endReclaimed(reclaimed []reclaimedStream) {
	for _, stream := range reclaimed {
		if stream.owner != nil {
			env, err := logsStopEnvelope(stream.streamID)
			if err == nil {
				_ = enqueue(stream.owner, &env)
			}
		}

		if hub.bus != nil {
			hub.bus.Publish(eventbus.Event{
				Type:    eventbus.EventLogsEnd,
				Payload: wire.LogsEndPayload{StreamID: stream.streamID, Reason: streamEndExpired},
			})
		}
	}
}

// logsStopEnvelope is the logs.stop action for streamID.
func logsStopEnvelope(streamID string) (wire.Envelope, error) {
	payload, err := json.Marshal(wire.ActionRequestPayload{
		Action: wire.ActionLogsStop,
		Params: map[string]string{"stream_id": streamID},
	})
	if err != nil {
		return wire.Envelope{}, fmt.Errorf("marshal logs stop: %w", err)
	}

	return wire.Envelope{
		Type:    wire.TypeActionRequest,
		ID:      uuid.NewString(),
		TS:      time.Now().UTC(),
		Payload: payload,
	}, nil
}

func (hub *Hub) streamNow() time.Time {
	if hub.streamClock != nil {
		return hub.streamClock()
	}

	return time.Now()
}

// enqueueStreamStart queues a registered stream's start action, removing the entry if it cannot be
// queued.
func (hub *Hub) enqueueStreamStart(sess *session, streamID string, env *wire.Envelope) error {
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

// StreamKind returns what streamID reads, if registered.
func (hub *Hub) StreamKind(streamID string) (StreamKind, bool) {
	hub.streamsMu.RLock()
	defer hub.streamsMu.RUnlock()

	entry, ok := hub.streams[streamID]
	if !ok {
		return "", false
	}

	return entry.kind, true
}

// ownedStream returns the entry for streamID when sess is the session that stream was started on,
// and nil otherwise: a stream nobody started, one another agent serves, or one bound to a session
// that has since been replaced. A frame that fails this check is dropped — an agent must not be
// able to feed, or end, a stream it was never asked for.
func (hub *Hub) ownedStream(sess *session, streamID string) *streamEntry {
	hub.streamsMu.RLock()
	defer hub.streamsMu.RUnlock()

	entry, ok := hub.streams[streamID]
	if !ok || entry.agentID != sess.agentID || entry.owner != sess {
		return nil
	}

	return entry
}

func (hub *Hub) handleLogsChunk(sess *session, payload json.RawMessage) {
	if hub.bus == nil {
		return
	}

	var chunk wire.LogsChunkPayload

	chunkErr := json.Unmarshal(payload, &chunk)
	if chunkErr != nil {
		return
	}

	entry := hub.ownedStream(sess, chunk.StreamID)
	if entry == nil {
		return
	}

	// The agent redacts its own log output before it is retained; this is the second line, for an
	// agent build that did not. Container and service logs are the workload's own output and are
	// passed through as the workload wrote them.
	if entry.kind == StreamKindAgent {
		for i := range chunk.Lines {
			chunk.Lines[i].Line = redact.Credentials(chunk.Lines[i].Line)
		}
	}

	for i := range chunk.Lines {
		sanitizeAttribution(&chunk.Lines[i], entry.kind)
	}

	hub.bus.Publish(eventbus.Event{Type: eventbus.EventLogsChunk, Payload: chunk})
}

// sanitizeAttribution keeps a line's task, slot and node only on a service stream, and there only
// in the shape the agent was meant to send. The agent validates them too; this does not rely on
// it, because the fields end up in a browser and an agent is not trusted to shape what a browser
// shows. Only a service stream aggregates tasks, so on any other the fields mean nothing.
func sanitizeAttribution(line *wire.LogLine, kind StreamKind) {
	if kind != StreamKindService {
		line.Task, line.Slot, line.Node = "", 0, ""

		return
	}

	if !wire.ValidSwarmObjectID(line.Task) {
		line.Task, line.Slot = "", 0
	}

	if line.Slot < 0 || line.Task == "" {
		line.Slot = 0
	}

	if !wire.ValidLogNode(line.Node) {
		line.Node = ""
	}
}

func (hub *Hub) handleLogsEnd(sess *session, payload json.RawMessage) {
	var endPayload wire.LogsEndPayload

	endErr := json.Unmarshal(payload, &endPayload)
	if endErr != nil {
		return
	}

	if hub.ownedStream(sess, endPayload.StreamID) == nil {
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
