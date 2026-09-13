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
	"sync"

	"github.com/leinardi/runhold/internal/transport/wire"
)

// TerminalSinkBufSize is the buffer a terminal sink channel must be created with. The cap belongs
// to the hub rather than to the sink's owner because the hub is what enforces it: routeTerminalFrame
// drops a frame and signals overflow when the channel is full, so how much slack the owner gets
// before that happens is the hub's policy, and an owner that allocated its own smaller buffer would
// trip the policy sooner than the hub documents.
const TerminalSinkBufSize = 64

// terminalSink routes agent-origin terminal.output/started/end envelopes for one session to
// the controller-side terminal manager, and records which agent owns the session so
// input/resize/stop can be sent back to the right place. Mirrors the streamID→agentID registry
// used for log streams, plus the receiving channel — terminal output is never broadcast on the
// shared event bus (D2: session content must stay scoped to the browser tab that opened it).
type terminalSink struct {
	agentID string
	ch      chan wire.Envelope
	// owner is the session the agent was on when the sink was registered, so a superseded
	// session reaps only its own terminal sessions and never the replacement's (see streamEntry).
	owner *session
	// disconnect is closed (never sent on) by cleanupAgentTerminalSessions so agent-disconnect
	// notification can never be dropped for lack of buffer room on ch — close() always
	// succeeds regardless of whether the terminal manager's pump is currently draining ch.
	disconnect chan struct{}
	// overflow is closed (never sent on) the first time routeTerminalFrame has to drop a frame
	// because ch is full. It exists because the alternative to dropping is blocking the agent's
	// read loop, which would stall that agent's heartbeats, inventory and every other action
	// behind one browser tab that stopped reading. Dropping loses bytes, so the owner is told:
	// a session whose output has a hole in it must end rather than serve a silent gap.
	overflow chan struct{}
	// overflowOnce keeps the close idempotent — every subsequent dropped frame on the same sink
	// is the same condition, and closing twice would panic in the agent's read loop.
	overflowOnce sync.Once
}

// signalOverflow closes the sink's overflow channel the first time a frame is dropped. Safe to
// call from the agent read loop and from any number of goroutines.
func (sink *terminalSink) signalOverflow() {
	sink.overflowOnce.Do(func() { close(sink.overflow) })
}

// RegisterTerminalSink records that sessionID is routed to agentID, and that ch receives the
// agent's terminal.output/started/end envelopes for that session. Called by the terminal
// manager before dispatching a terminal.start action.
func (hub *Hub) RegisterTerminalSink(
	sessionID, agentID string,
	sinkCh chan wire.Envelope,
) <-chan struct{} {
	owner := hub.currentSession(agentID)

	hub.termMu.Lock()
	defer hub.termMu.Unlock()

	disconnect := make(chan struct{})
	hub.termSinks[sessionID] = &terminalSink{
		agentID:    agentID,
		ch:         sinkCh,
		owner:      owner,
		disconnect: disconnect,
		overflow:   make(chan struct{}),
	}

	return disconnect
}

// UnregisterTerminalSink removes the terminal sink registry entry for sessionID.
// It is a no-op when the entry does not exist (e.g. already removed by agent disconnect
// cleanup).
func (hub *Hub) UnregisterTerminalSink(sessionID string) {
	hub.termMu.Lock()
	defer hub.termMu.Unlock()

	delete(hub.termSinks, sessionID)
}

// SendAndRegisterTerminalSink atomically registers a terminal sink and dispatches its
// terminal.start action on the agent's current session, binding the sink's owner to that exact
// session. It is the terminal counterpart of SendAndRegisterStream and closes the same reconnect
// race (see that method). On send failure the sink is removed and neither channel is returned.
//
// sinkCh must be buffered with TerminalSinkBufSize.
//
// Two channels come back. disconnect closes when the agent's socket goes away; overflow closes the
// first time a frame is dropped because sinkCh was full. Both are closed, never sent on, so
// neither notification can be lost.
//
// Lock order: this method takes hub.mu then hub.termMu, and never calls out into the terminal
// manager — not here, and not from routeTerminalFrame or cleanupAgentTerminalSessions, which only
// enqueue on channels the manager owns. A caller may therefore hold its own lock across this call
// without risking a cycle. Any future hub→manager callback must keep that property, or the
// manager's lock and hub.mu become orderable in both directions.
func (hub *Hub) SendAndRegisterTerminalSink(
	sessionID, agentID string,
	sinkCh chan wire.Envelope,
	env *wire.Envelope,
) (disconnect, overflow <-chan struct{}, err error) {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	sess, ok := hub.sessions[agentID]
	if !ok {
		return nil, nil, fmt.Errorf("send to agent %q: %w", agentID, ErrAgentNotConnected)
	}

	disconnectCh := make(chan struct{})
	overflowCh := make(chan struct{})

	hub.termMu.Lock()
	hub.termSinks[sessionID] = &terminalSink{
		agentID:    agentID,
		ch:         sinkCh,
		owner:      sess,
		disconnect: disconnectCh,
		overflow:   overflowCh,
	}
	hub.termMu.Unlock()

	sendErr := enqueue(sess, env)
	if sendErr != nil {
		hub.UnregisterTerminalSink(sessionID)

		return nil, nil, sendErr
	}

	return disconnectCh, overflowCh, nil
}

// TerminalSessionAgentID returns the agentID associated with sessionID, if registered.
func (hub *Hub) TerminalSessionAgentID(sessionID string) (string, bool) {
	hub.termMu.RLock()
	defer hub.termMu.RUnlock()

	sink, ok := hub.termSinks[sessionID]
	if !ok {
		return "", false
	}

	return sink.agentID, true
}

// routeTerminalFrame forwards an agent-origin terminal.output/started/end envelope to the
// registered sink for its session. It is a no-op when no sink is registered for the session —
// e.g. the browser tab already disconnected.
//
// The send never blocks. It runs on the agent's read loop, which is the single goroutine that also
// dispatches that agent's heartbeats, inventory deltas, Docker events and action results, so
// waiting for one terminal sink to drain would stall everything else the node reports. A frame
// that does not fit is dropped and the sink's overflow channel is signaled; the owner ends the
// session rather than serving output with an unannounced hole in it.
func (hub *Hub) routeTerminalFrame(env *wire.Envelope) {
	var ident struct {
		SessionID string `json:"sessionId"`
	}

	err := json.Unmarshal(env.Payload, &ident)
	if err != nil || ident.SessionID == "" {
		return
	}

	hub.termMu.RLock()
	sink, ok := hub.termSinks[ident.SessionID]
	hub.termMu.RUnlock()

	if !ok {
		return
	}

	select {
	case sink.ch <- *env:
	default:
		sink.signalOverflow()
	}
}

// cleanupAgentTerminalSessions ends every terminal session owned by sess when its socket goes
// away, mirroring cleanupAgentStreams for log streams. Scoping by owning session (not just
// agentID) means a session superseded by a reconnect reaps only the terminals it opened, never
// the replacement session's. Each affected sink's disconnect channel is closed (never sent on,
// so it can never be dropped for lack of buffer room) so the terminal manager's pump goroutine
// runs its normal end-of-session bookkeeping (audit record, gauge, sink cleanup) exactly as it
// would for an agent-reported end.
func (hub *Hub) cleanupAgentTerminalSessions(sess *session) {
	hub.termMu.Lock()

	var orphaned []*terminalSink

	for sessionID, sink := range hub.termSinks {
		if sink.owner != sess {
			continue
		}

		orphaned = append(orphaned, sink)

		delete(hub.termSinks, sessionID)
	}

	hub.termMu.Unlock()

	for _, sink := range orphaned {
		close(sink.disconnect)
	}
}
