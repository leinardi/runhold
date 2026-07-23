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

// Package hub manages active agent WebSocket sessions on the controller side.
package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/auth/agenttoken"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/metrics"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	bearerPrefix       = "Bearer "
	sessionSendBufSize = 64 // per-agent outbound message buffer
)

var (
	errMissingBearerPrefix  = errors.New("missing bearer prefix")
	errMalformedBearerToken = errors.New("malformed bearer token")
	// ErrAgentNotConnected is returned when the target agent has no active session.
	ErrAgentNotConnected = errors.New("agent not connected")
	// ErrAgentSessionClosed is returned when the session closed before the message was sent.
	ErrAgentSessionClosed = errors.New("agent session closed")
	// ErrAgentSendBufferFull is returned when the per-agent send buffer is full.
	// Callers should treat this as transient.
	ErrAgentSendBufferFull = errors.New("agent send buffer full")
)

// Hub manages all connected agent sessions.
type Hub struct {
	queries   *db.Queries
	bus       *eventbus.Bus // may be nil; publishes inventory, log, and status events
	mu        sync.RWMutex
	sessions  map[string]*session
	pendingMu sync.Mutex
	pending   map[string]chan wire.ActionResultPayload
	streamsMu sync.RWMutex
	streams   map[string]*streamEntry // streamID → routing entry for active log streams
	termMu    sync.RWMutex
	termSinks map[string]*terminalSink // sessionID → routing entry for active terminal sessions
}

// streamEntry records which agent serves a log stream and, so cleanup can be scoped to the
// socket that owns it, which session that agent was on when the stream started. A reconnect
// registers a replacement session; the dead session must reap only its own streams, never the
// replacement's (mirrors terminalSink.owner).
type streamEntry struct {
	agentID string
	owner   *session
}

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
}

type session struct {
	agentID          string
	conn             *websocket.Conn
	sendCh           chan wire.Envelope
	done             chan struct{} // closed when the session's read loop exits
	lastDockerStatus string        // last status written by updateDockerHealth; "" on first call
}

// New returns a Hub backed by queries. bus may be nil; when non-nil, the hub publishes
// inventory updates, agent status changes, and log events to it.
func New(queries *db.Queries, bus *eventbus.Bus) *Hub {
	return &Hub{
		queries:   queries,
		bus:       bus,
		sessions:  make(map[string]*session),
		pending:   make(map[string]chan wire.ActionResultPayload),
		streams:   make(map[string]*streamEntry),
		termSinks: make(map[string]*terminalSink),
	}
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

// AnyConnectedAgentID returns the ID of any currently connected agent.
// Used for service log streams where a specific agent cannot be determined.
func (hub *Hub) AnyConnectedAgentID() (string, bool) {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	for agentID := range hub.sessions {
		return agentID, true
	}

	return "", false
}

// RegisterPending registers a channel that will receive the action.result for envelopeID.
// The caller must call UnregisterPending when done (e.g. on timeout).
func (hub *Hub) RegisterPending(envelopeID string, resultCh chan wire.ActionResultPayload) {
	hub.pendingMu.Lock()
	defer hub.pendingMu.Unlock()

	hub.pending[envelopeID] = resultCh
}

// UnregisterPending removes the pending channel for envelopeID.
func (hub *Hub) UnregisterPending(envelopeID string) {
	hub.pendingMu.Lock()
	defer hub.pendingMu.Unlock()

	delete(hub.pending, envelopeID)
}

// ConnectHandler handles WebSocket upgrade requests from agents.
func (hub *Hub) ConnectHandler(resp http.ResponseWriter, req *http.Request) {
	agentID, rawToken, err := parseBearerToken(req.Header.Get("Authorization"))
	if err != nil {
		http.Error(resp, "unauthorized", http.StatusUnauthorized)

		return
	}

	agentRec, err := hub.queries.GetAgentByID(req.Context(), agentID)
	if err != nil {
		http.Error(resp, "unauthorized", http.StatusUnauthorized)

		return
	}

	if !agenttoken.Verify(rawToken, agentRec.TokenHash) {
		http.Error(resp, "unauthorized", http.StatusUnauthorized)

		return
	}

	conn, wsErr := websocket.Accept(resp, req, nil)
	if wsErr != nil {
		logger.L().Error("websocket accept failed",
			slog.String("agent_id", agentID),
			slog.String("err", wsErr.Error()),
		)

		return
	}

	conn.SetReadLimit(wire.MaxMessageBytes)

	sess := &session{
		agentID: agentID,
		conn:    conn,
		sendCh:  make(chan wire.Envelope, sessionSendBufSize),
		done:    make(chan struct{}),
	}

	hub.register(sess)

	// Session bookkeeping (unregister, stream/terminal cleanup, offline transition) happens in
	// runSession's teardown, which is the only place that knows whether this session is still
	// the agent's current one.
	hub.runSession(req.Context(), sess)

	conn.CloseNow() //nolint:errcheck // best-effort close on session end
}

// Send queues an envelope for delivery to the given agent.
// Returns an error if the agent is not connected or the send buffer is full.
// Messages are dropped (not buffered to disk) when the buffer is full; callers
// should treat ErrAgentSendBufferFull as transient.
func (hub *Hub) Send(agentID string, env *wire.Envelope) error {
	hub.mu.RLock()
	sess, ok := hub.sessions[agentID]
	hub.mu.RUnlock()

	if !ok {
		return fmt.Errorf("send to agent %q: %w", agentID, ErrAgentNotConnected)
	}

	return enqueue(sess, env)
}

// enqueue performs Send's non-blocking hand-off to a specific session's write loop. Taking the
// session explicitly (rather than resolving it from agentID) lets the register-and-send helpers
// bind an entry's owner to the exact session they dispatch on.
func enqueue(sess *session, env *wire.Envelope) error {
	// A closed session must never report a successful send: once the write loop has exited, a
	// frame accepted into the buffered sendCh is one nothing will ever flush. Testing done in
	// its own select first makes "session closed" win deterministically over the buffered-send
	// path, which a combined select would otherwise pick at random when both are ready.
	select {
	case <-sess.done:
		return fmt.Errorf("send to agent %q: %w", sess.agentID, ErrAgentSessionClosed)
	default:
	}

	select {
	case sess.sendCh <- *env:
		return nil
	case <-sess.done:
		return fmt.Errorf("send to agent %q: %w", sess.agentID, ErrAgentSessionClosed)
	default:
		return fmt.Errorf("send to agent %q: %w", sess.agentID, ErrAgentSendBufferFull)
	}
}

// SendWait queues an envelope for delivery to the given agent, blocking until the session's
// send buffer has room, the agent session closes, or ctx is canceled. Unlike Send, it never
// drops a message on a full buffer: used for terminal.input/resize (D2), where losing a
// keystroke or resize is worse than the caller waiting briefly.
func (hub *Hub) SendWait(ctx context.Context, agentID string, env *wire.Envelope) error {
	hub.mu.RLock()
	sess, ok := hub.sessions[agentID]
	hub.mu.RUnlock()

	if !ok {
		return fmt.Errorf("send to agent %q: %w", agentID, ErrAgentNotConnected)
	}

	select {
	case sess.sendCh <- *env:
		return nil
	case <-sess.done:
		return fmt.Errorf("send to agent %q: %w", agentID, ErrAgentSessionClosed)
	case <-ctx.Done():
		return fmt.Errorf("send to agent %q: %w", agentID, ctx.Err())
	}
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
// race (see that method). On send failure the sink is removed and no disconnect channel is
// returned.
func (hub *Hub) SendAndRegisterTerminalSink(
	sessionID, agentID string,
	sinkCh chan wire.Envelope,
	env *wire.Envelope,
) (<-chan struct{}, error) {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	sess, ok := hub.sessions[agentID]
	if !ok {
		return nil, fmt.Errorf("send to agent %q: %w", agentID, ErrAgentNotConnected)
	}

	disconnect := make(chan struct{})

	hub.termMu.Lock()
	hub.termSinks[sessionID] = &terminalSink{
		agentID:    agentID,
		ch:         sinkCh,
		owner:      sess,
		disconnect: disconnect,
	}
	hub.termMu.Unlock()

	err := enqueue(sess, env)
	if err != nil {
		hub.UnregisterTerminalSink(sessionID)

		return nil, err
	}

	return disconnect, nil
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

// currentSession returns the agent's current session, or nil when it is not connected. Read
// under hub.mu before taking a registry lock so the two locks are never nested.
func (hub *Hub) currentSession(agentID string) *session {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	return hub.sessions[agentID]
}

// routeTerminalFrame forwards an agent-origin terminal.output/started/end envelope to the
// registered sink for its session, blocking until the sink accepts it or ctx is canceled
// (mirrors SendWait: terminal output must never be silently dropped). It is a no-op when no
// sink is registered for the session — e.g. the browser tab already disconnected.
func (hub *Hub) routeTerminalFrame(ctx context.Context, env *wire.Envelope) {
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
	case <-ctx.Done():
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

func (hub *Hub) publishAgentStatus(agentID, status string) {
	if hub.bus == nil {
		return
	}

	hub.bus.Publish(eventbus.Event{
		Type:    eventbus.EventAgentStatusChanged,
		Payload: map[string]string{"agentId": agentID, "status": status},
	})
}

func (hub *Hub) completePending(envelopeID string, result wire.ActionResultPayload) {
	hub.pendingMu.Lock()
	resultCh, ok := hub.pending[envelopeID]
	hub.pendingMu.Unlock()

	if !ok {
		return
	}

	select {
	case resultCh <- result:
	default:
	}
}

func (hub *Hub) register(sess *session) {
	hub.mu.Lock()
	defer hub.mu.Unlock()

	hub.sessions[sess.agentID] = sess
}

// unregisterIfCurrent drops sess from the session map only while it is still the agent's
// current session, reporting whether it was. An agent that redials before its previous socket's
// read loop notices the disconnect registers a replacement session first; without this check the
// dead session's teardown would delete the live one, mark a connected agent offline, and tear
// down the replacement's log/terminal streams.
func (hub *Hub) unregisterIfCurrent(sess *session) bool {
	hub.mu.Lock()
	defer hub.mu.Unlock()

	if hub.sessions[sess.agentID] != sess {
		return false
	}

	delete(hub.sessions, sess.agentID)

	return true
}

func (hub *Hub) runSession(ctx context.Context, sess *session) {
	log := logger.L().With(slog.String("agent_id", sess.agentID))
	log.Info("agent connected")

	defer log.Info("agent disconnected")

	statusErr := hub.queries.UpdateAgentStatus(ctx, db.UpdateAgentStatusParams{
		AgentID: sess.agentID,
		Status:  "online",
	})
	if statusErr != nil {
		log.Warn("set agent online", slog.String("err", statusErr.Error()))
	}

	hub.publishAgentStatus(sess.agentID, "online")
	metrics.SetAgentConnected(sess.agentID, true)

	defer func() {
		// Evict the session from the map BEFORE the scoped cleanup. SendAndRegister* binds an
		// entry's owner under hub.mu (write-locked here by unregisterIfCurrent), so once this
		// returns, no in-flight helper can still be holding this closing session: any that ran
		// earlier is reaped by the sweep below, and any that runs later fails to find it. Sweep
		// before eviction would leave that window open — a helper could register an entry owned
		// by this session after the sweep had already passed, leaking it until a manual stop.
		//
		// isCurrent is false for a session already superseded by a reconnect (the replacement
		// owns the map entry); its own streams/terminals still belong to this dead socket and
		// are swept regardless, but the agent-level offline transition is not — the agent is
		// still connected on the replacement session.
		isCurrent := hub.unregisterIfCurrent(sess)

		hub.cleanupAgentStreams(sess)
		hub.cleanupAgentTerminalSessions(sess)

		if !isCurrent {
			log.Info("session superseded by a newer connection; skipping offline transition")

			return
		}

		statusErr := hub.queries.UpdateAgentStatus(ctx, db.UpdateAgentStatusParams{
			AgentID: sess.agentID,
			Status:  "offline",
		})
		if statusErr != nil {
			log.Warn("set agent offline", slog.String("err", statusErr.Error()))
		}

		hub.publishAgentStatus(sess.agentID, "offline")
		metrics.SetAgentConnected(sess.agentID, false)
	}()

	go writeLoop(ctx, sess)

	defer close(sess.done)

	for {
		var env wire.Envelope

		err := wsjson.Read(ctx, sess.conn, &env)
		if err != nil {
			if ctx.Err() != nil || isClosedError(err) {
				return
			}

			log.Warn("read message error", slog.String("err", err.Error()))

			return
		}

		err = hub.handleMessage(ctx, sess, &env)
		if err != nil {
			log.Warn("handle message error",
				slog.String("type", string(env.Type)),
				slog.String("err", err.Error()),
			)
		}
	}
}

//nolint:gocyclo,cyclop // inherent: dispatches over all wire message types
func (hub *Hub) handleMessage(ctx context.Context, sess *session, env *wire.Envelope) error {
	switch env.Type {
	case wire.TypeHeartbeat:
		seenAt := time.Now().UTC()

		err := hub.queries.UpdateAgentLastSeen(ctx, db.UpdateAgentLastSeenParams{
			AgentID:    sess.agentID,
			LastSeenAt: seenAt,
		})
		if err != nil {
			return fmt.Errorf("update last_seen_at: %w", err)
		}

		metrics.SetAgentLastSeen(sess.agentID, seenAt)

		var hb wire.HeartbeatPayload

		jsonErr := json.Unmarshal(env.Payload, &hb)
		if jsonErr == nil {
			hub.updateDockerHealth(ctx, sess, hb.DockerAvailable, hb.DockerError)
		}
	case wire.TypeInventorySnapshot:
		err := hub.handleInventorySnapshot(ctx, sess, env)
		if err != nil {
			return fmt.Errorf("handle inventory snapshot: %w", err)
		}
	case wire.TypeInventoryDelta:
		// wired in WP 4: agent-side delta collectors
	case wire.TypeDockerEvent:
		err := hub.handleDockerEvent(ctx, sess, env)
		if err != nil {
			return fmt.Errorf("handle docker event: %w", err)
		}
	case wire.TypeActionRequest:
		// controller→agent only; ignore if agent sends it
	case wire.TypeActionResult:
		var result wire.ActionResultPayload

		err := json.Unmarshal(env.Payload, &result)
		if err != nil {
			return fmt.Errorf("unmarshal action result: %w", err)
		}

		hub.completePending(env.ID, result)
	case wire.TypeLogsChunk:
		hub.handleLogsChunk(env.Payload)
	case wire.TypeLogsEnd:
		hub.handleLogsEnd(env.Payload)
	case wire.TypeTerminalOutput, wire.TypeTerminalStarted, wire.TypeTerminalEnd:
		hub.routeTerminalFrame(ctx, env)
	case wire.TypeTerminalInput, wire.TypeTerminalResize:
		// controller→agent only; ignore if agent sends it
	case wire.TypeHello:
		var hello wire.HelloPayload

		jsonErr := json.Unmarshal(env.Payload, &hello)
		if jsonErr == nil {
			hub.updateDockerHealth(ctx, sess, hello.DockerAvailable, hello.DockerError)

			if hello.DockerAvailable && hello.EngineVersion != "" {
				infoErr := hub.queries.UpdateAgentEngineInfo(ctx, &db.UpdateAgentEngineInfoParams{
					AgentID:       sess.agentID,
					Hostname:      hello.Hostname,
					OS:            hello.OS,
					Arch:          hello.Arch,
					EngineVersion: hello.EngineVersion,
					SwarmRole:     hello.SwarmRole,
				})
				if infoErr != nil {
					logger.L().Warn("update agent engine info",
						slog.String("agent_id", sess.agentID),
						slog.String("err", infoErr.Error()),
					)
				}
			}
		}
	case wire.TypeError, wire.TypePing:
		// not sent by agents in this direction; ignore
	}

	return nil
}

// updateDockerHealth flips the agent status between "online" and "degraded" based
// on whether the agent's local Docker daemon is reachable. The status change is
// persisted to the DB and published on the event bus so the frontend banner updates.
// It is a no-op when the derived status has not changed since the last call for
// this session, preventing redundant DB writes and SSE events on each heartbeat.
func (hub *Hub) updateDockerHealth(
	ctx context.Context,
	sess *session,
	available bool,
	dockerErr string,
) {
	status := "online"
	if !available {
		status = "degraded"
	}

	if sess.lastDockerStatus == status {
		return
	}

	sess.lastDockerStatus = status

	err := hub.queries.UpdateAgentStatus(ctx, db.UpdateAgentStatusParams{
		AgentID:   sess.agentID,
		Status:    status,
		LastError: dockerErr,
	})
	if err != nil {
		logger.L().Warn("update agent docker health",
			slog.String("agent_id", sess.agentID),
			slog.String("status", status),
			slog.String("err", err.Error()),
		)
	}

	hub.publishAgentStatus(sess.agentID, status)
}

func (hub *Hub) handleInventorySnapshot(
	ctx context.Context,
	sess *session,
	env *wire.Envelope,
) error {
	var payload wire.InventorySnapshotPayload

	err := json.Unmarshal(env.Payload, &payload)
	if err != nil {
		return fmt.Errorf("unmarshal inventory snapshot: %w", err)
	}

	kinds := make(map[wire.InventoryKind]bool, len(payload.Kinds))
	for _, k := range payload.Kinds {
		kinds[k] = true
	}

	for _, step := range hub.snapshotSteps(&payload, kinds) {
		err = step(ctx, sess.agentID)
		if err != nil {
			return err
		}
	}

	return nil
}

type snapshotStep func(ctx context.Context, agentID string) error

// snapshotSteps returns upsert steps in FK-safe order: parent rows must exist
// before referencing rows. tasks.service_id FK requires services before tasks;
// tasks.node_id FK requires nodes before tasks.
func (hub *Hub) snapshotSteps(
	payload *wire.InventorySnapshotPayload,
	kinds map[wire.InventoryKind]bool,
) []snapshotStep {
	return []snapshotStep{
		func(ctx context.Context, agentID string) error {
			for idx := range payload.Nodes {
				err := hub.upsertNode(ctx, agentID, &payload.Nodes[idx])
				if err != nil {
					return err
				}
			}

			return nil
		},
		upsertAndPrune(
			payload.Services,
			func(rec *wire.ServiceRecord) string { return rec.ServiceID },
			hub.upsertService,
			hub.queries.PruneServicesNotIn,
			"services",
			kinds[wire.KindService],
		),
		func(ctx context.Context, agentID string) error {
			knownServiceIDs := make(map[string]bool, len(payload.Services))
			for idx := range payload.Services {
				knownServiceIDs[payload.Services[idx].ServiceID] = true
			}

			knownNodeIDs := make(map[string]bool, len(payload.Nodes))
			for idx := range payload.Nodes {
				knownNodeIDs[payload.Nodes[idx].NodeID] = true
			}

			for idx := range payload.Tasks {
				task := payload.Tasks[idx]

				// A task can reference a service/node that no longer exists by the time it's
				// collected (Swarm retains a removed service's shutdown tasks briefly, and
				// there's a TOCTOU gap between listing services and tasks). The FK requires
				// the parent row to exist, so scrub dangling references rather than aborting
				// the whole snapshot: losing containers/networks/etc. for one orphan task is
				// worse than recording that task with an unknown parent.
				if task.ServiceID != "" && !knownServiceIDs[task.ServiceID] {
					task.ServiceID = ""
				}

				if task.NodeID != "" && !knownNodeIDs[task.NodeID] {
					task.NodeID = ""
				}

				err := hub.upsertTask(ctx, agentID, &task)
				if err != nil {
					return err
				}
			}

			return nil
		},
		upsertAndPrune(
			payload.Containers,
			func(rec *wire.ContainerRecord) string { return rec.ContainerID },
			hub.upsertContainer,
			hub.queries.PruneContainersNotIn,
			"containers",
			kinds[wire.KindContainer],
		),
		upsertAndPrune(
			payload.Networks,
			func(rec *wire.NetworkRecord) string { return rec.NetworkID },
			hub.upsertNetwork,
			hub.queries.PruneNetworksNotIn,
			"networks",
			kinds[wire.KindNetwork],
		),
		upsertAndPrune(
			payload.Volumes,
			func(rec *wire.VolumeRecord) string { return rec.VolumeName },
			hub.upsertVolume,
			hub.queries.PruneVolumesNotIn,
			"volumes",
			kinds[wire.KindVolume],
		),
		upsertAndPrune(
			payload.Configs,
			func(rec *wire.ConfigRecord) string { return rec.ConfigID },
			hub.upsertConfig,
			hub.queries.PruneConfigsNotIn,
			"configs",
			kinds[wire.KindConfig],
		),
		upsertAndPrune(
			payload.Secrets,
			func(rec *wire.SecretRecord) string { return rec.SecretID },
			hub.upsertSecret,
			hub.queries.PruneSecretsNotIn,
			"secrets",
			kinds[wire.KindSecret],
		),
	}
}

func upsertAndPrune[T any](
	items []T,
	idFn func(*T) string,
	upsert func(context.Context, string, *T) error,
	prune func(context.Context, string, []string) error,
	kindName string,
	pruneAuthoritative bool,
) snapshotStep {
	return func(ctx context.Context, agentID string) error {
		ids := make([]string, 0, len(items))

		for idx := range items {
			err := upsert(ctx, agentID, &items[idx])
			if err != nil {
				return err
			}

			ids = append(ids, idFn(&items[idx]))
		}

		if pruneAuthoritative {
			err := prune(ctx, agentID, ids)
			if err != nil {
				return fmt.Errorf("prune %s: %w", kindName, err)
			}
		}

		return nil
	}
}

func (hub *Hub) upsertService(ctx context.Context, agentID string, rec *wire.ServiceRecord) error {
	var labelsJSON sql.NullString

	if len(rec.Labels) > 0 {
		data, marshalErr := json.Marshal(rec.Labels)
		if marshalErr != nil {
			return fmt.Errorf("marshal service labels: %w", marshalErr)
		}

		labelsJSON = sql.NullString{String: string(data), Valid: true}
	}

	var portsJSON sql.NullString

	if len(rec.Ports) > 0 {
		data, marshalErr := json.Marshal(rec.Ports)
		if marshalErr != nil {
			return fmt.Errorf("marshal service ports: %w", marshalErr)
		}

		portsJSON = sql.NullString{String: string(data), Valid: true}
	}

	collectedAt := rec.CollectedAt
	if collectedAt == "" {
		collectedAt = time.Now().UTC().Format(time.RFC3339)
	}

	previousUpdateState, err := hub.serviceUpdateState(ctx, rec.ServiceID)
	if err != nil {
		return err
	}

	params := &db.UpsertServiceParams{
		ServiceID:       rec.ServiceID,
		AgentID:         sql.NullString{String: agentID, Valid: true},
		Name:            rec.Name,
		Mode:            rec.Mode,
		ReplicasDesired: sql.NullInt64{Int64: rec.ReplicasDesired, Valid: true},
		ReplicasRunning: sql.NullInt64{Int64: rec.ReplicasRunning, Valid: true},
		ImageRef:        rec.ImageRef,
		ImageDigest:     sql.NullString{String: rec.ImageDigest, Valid: rec.ImageDigest != ""},
		DeclaredImageRef: sql.NullString{
			String: rec.DeclaredImageRef,
			Valid:  rec.DeclaredImageRef != "",
		},
		Stack:       sql.NullString{String: rec.Stack, Valid: rec.Stack != ""},
		Ports:       portsJSON,
		Labels:      labelsJSON,
		CollectedAt: collectedAt,
		UpdateState: sql.NullString{String: rec.UpdateState, Valid: rec.UpdateState != ""},
		UpdateMsg: sql.NullString{
			String: rec.UpdateMessage,
			Valid:  rec.UpdateMessage != "",
		},
		UpdateStartedAt: sql.NullString{
			String: rec.UpdateStartedAt,
			Valid:  rec.UpdateStartedAt != "",
		},
		UpdateCompletedAt: sql.NullString{
			String: rec.UpdateCompletedAt,
			Valid:  rec.UpdateCompletedAt != "",
		},
		PreviousImage: sql.NullString{
			String: rec.PreviousImageRef,
			Valid:  rec.PreviousImageRef != "",
		},
	}

	err = hub.queries.UpsertService(ctx, params)
	if err != nil {
		return fmt.Errorf("upsert service %q: %w", rec.ServiceID, err)
	}

	if previousUpdateState != "" && previousUpdateState != rec.UpdateState {
		hub.publishServiceUpdateStatus(rec, previousUpdateState)
	}

	return nil
}

// serviceUpdateState returns the previously collected swarm.UpdateStatus.State for a service, or
// "" if the service is new or has never had an update in progress — mirrors nodeStatus.
func (hub *Hub) serviceUpdateState(ctx context.Context, serviceID string) (string, error) {
	svc, err := hub.queries.GetServiceByID(ctx, serviceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}

		return "", fmt.Errorf("get service %q: %w", serviceID, err)
	}

	return svc.UpdateState.String, nil
}

// publishServiceUpdateStatus reports a service's swarm.UpdateStatus.State transition so the
// notifier can detect update.failed/rolled_back (notifications.md); mirrors publishNodeStatus.
func (hub *Hub) publishServiceUpdateStatus(rec *wire.ServiceRecord, previousState string) {
	if hub.bus == nil {
		return
	}

	hub.bus.Publish(eventbus.Event{
		Type: eventbus.EventServiceUpdateStatusChanged,
		Payload: map[string]string{
			"serviceId":     rec.ServiceID,
			"name":          rec.Name,
			"state":         rec.UpdateState,
			"previousState": previousState,
			"message":       rec.UpdateMessage,
		},
	})
}

func (hub *Hub) upsertTask(ctx context.Context, agentID string, rec *wire.TaskRecord) error {
	collectedAt := rec.CollectedAt
	if collectedAt == "" {
		collectedAt = time.Now().UTC().Format(time.RFC3339)
	}

	var exitCode sql.NullInt64
	if rec.ExitCode != nil {
		exitCode = sql.NullInt64{Int64: *rec.ExitCode, Valid: true}
	}

	params := &db.UpsertTaskParams{
		TaskID:       rec.TaskID,
		ServiceID:    sql.NullString{String: rec.ServiceID, Valid: rec.ServiceID != ""},
		NodeID:       sql.NullString{String: rec.NodeID, Valid: rec.NodeID != ""},
		AgentID:      sql.NullString{String: agentID, Valid: true},
		Slot:         sql.NullInt64{Int64: rec.Slot, Valid: rec.Slot > 0},
		ImageRef:     rec.ImageRef,
		ImageDigest:  sql.NullString{String: rec.ImageDigest, Valid: rec.ImageDigest != ""},
		CurrentState: rec.CurrentState,
		DesiredState: rec.DesiredState,
		Error:        sql.NullString{String: rec.Error, Valid: rec.Error != ""},
		ExitCode:     exitCode,
		ContainerID:  sql.NullString{String: rec.ContainerID, Valid: rec.ContainerID != ""},
		CollectedAt:  collectedAt,
		CreatedAt:    sql.NullString{String: rec.CreatedAt, Valid: rec.CreatedAt != ""},
		StartedAt:    sql.NullString{String: rec.StartedAt, Valid: rec.StartedAt != ""},
		FinishedAt:   sql.NullString{String: rec.FinishedAt, Valid: rec.FinishedAt != ""},
	}

	err := hub.queries.UpsertTask(ctx, params)
	if err != nil {
		return fmt.Errorf("upsert task %q: %w", rec.TaskID, err)
	}

	return nil
}

func (hub *Hub) upsertContainer(
	ctx context.Context,
	agentID string,
	rec *wire.ContainerRecord,
) error {
	var labelsJSON sql.NullString

	if len(rec.Labels) > 0 {
		data, marshalErr := json.Marshal(rec.Labels)
		if marshalErr != nil {
			return fmt.Errorf("marshal container labels: %w", marshalErr)
		}

		labelsJSON = sql.NullString{String: string(data), Valid: true}
	}

	var portsJSON sql.NullString

	if len(rec.Ports) > 0 {
		data, marshalErr := json.Marshal(rec.Ports)
		if marshalErr != nil {
			return fmt.Errorf("marshal container ports: %w", marshalErr)
		}

		portsJSON = sql.NullString{String: string(data), Valid: true}
	}

	collectedAt := rec.CollectedAt
	if collectedAt == "" {
		collectedAt = time.Now().UTC().Format(time.RFC3339)
	}

	params := &db.UpsertContainerParams{
		ContainerID:    rec.ContainerID,
		AgentID:        sql.NullString{String: agentID, Valid: true},
		NodeID:         sql.NullString{String: rec.NodeID, Valid: rec.NodeID != ""},
		Name:           rec.Name,
		ImageRef:       rec.ImageRef,
		ImageID:        sql.NullString{String: rec.ImageID, Valid: rec.ImageID != ""},
		ImageDigest:    sql.NullString{String: rec.ImageDigest, Valid: rec.ImageDigest != ""},
		Status:         rec.Status,
		HealthStatus:   sql.NullString{String: rec.HealthStatus, Valid: rec.HealthStatus != ""},
		RestartCount:   rec.RestartCount,
		Ports:          portsJSON,
		Labels:         labelsJSON,
		ComposeProject: sql.NullString{String: rec.ComposeProject, Valid: rec.ComposeProject != ""},
		ComposeService: sql.NullString{String: rec.ComposeService, Valid: rec.ComposeService != ""},
		SwarmTaskID:    sql.NullString{String: rec.SwarmTaskID, Valid: rec.SwarmTaskID != ""},
		SwarmServiceID: sql.NullString{String: rec.SwarmServiceID, Valid: rec.SwarmServiceID != ""},
		CreatedAt:      sql.NullString{String: rec.CreatedAt, Valid: rec.CreatedAt != ""},
		StartedAt:      sql.NullString{String: rec.StartedAt, Valid: rec.StartedAt != ""},
		FinishedAt:     sql.NullString{String: rec.FinishedAt, Valid: rec.FinishedAt != ""},
		CollectedAt:    collectedAt,
	}

	err := hub.queries.UpsertContainer(ctx, params)
	if err != nil {
		return fmt.Errorf("upsert container %q: %w", rec.ContainerID, err)
	}

	return nil
}

func (hub *Hub) upsertNode(ctx context.Context, agentID string, nodeRec *wire.NodeRecord) error {
	labelsJSON := sql.NullString{}

	if len(nodeRec.Labels) > 0 {
		data, marshalErr := json.Marshal(nodeRec.Labels)
		if marshalErr != nil {
			return fmt.Errorf("marshal node labels: %w", marshalErr)
		}

		labelsJSON = sql.NullString{String: string(data), Valid: true}
	}

	previousStatus, err := hub.nodeStatus(ctx, nodeRec.NodeID)
	if err != nil {
		return err
	}

	now := time.Now().UTC().Format(time.RFC3339)

	params := &db.UpsertNodeParams{
		NodeID:       nodeRec.NodeID,
		AgentID:      sql.NullString{String: agentID, Valid: true},
		Hostname:     nodeRec.Hostname,
		Role:         nodeRec.Role,
		Availability: nodeRec.Availability,
		Status:       nodeRec.Status,
		ManagerStatus: sql.NullString{
			String: nodeRec.ManagerStatus,
			Valid:  nodeRec.ManagerStatus != "",
		},
		EngineVersion: nodeRec.EngineVersion,
		OS:            nodeRec.OS,
		Arch:          nodeRec.Arch,
		Addr:          sql.NullString{String: nodeRec.Addr, Valid: nodeRec.Addr != ""},
		Labels:        labelsJSON,
		CPUCount:      sql.NullInt64{Int64: nodeRec.CPUCount, Valid: nodeRec.CPUCount > 0},
		MemBytes:      sql.NullInt64{Int64: nodeRec.MemBytes, Valid: nodeRec.MemBytes > 0},
		LastSeenAt:    sql.NullString{String: now, Valid: true},
	}

	err = hub.queries.UpsertNode(ctx, params)
	if err != nil {
		return fmt.Errorf("upsert node %q: %w", nodeRec.NodeID, err)
	}

	if previousStatus != "" && previousStatus != nodeRec.Status {
		hub.publishNodeStatus(nodeRec.NodeID, previousStatus, nodeRec.Status)
	}

	return nil
}

// nodeStatus returns nodeID's currently persisted Swarm status, or "" if the node has not been
// seen before (a brand-new node's first snapshot is not a "transition" worth notifying on).
func (hub *Hub) nodeStatus(ctx context.Context, nodeID string) (string, error) {
	node, err := hub.queries.GetNodeByID(ctx, nodeID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}

		return "", fmt.Errorf("get node %q: %w", nodeID, err)
	}

	return node.Status, nil
}

// publishNodeStatus announces a Swarm node status transition (ready/down/disconnected/unknown —
// Docker's own NodeState, collected from inventory) so internal/notify can raise node.unhealthy.
// This is distinct from publishAgentStatus, which reports the agent WS connection / local Docker
// daemon health, not Swarm's view of the node (notifications.md "node.unhealthy").
func (hub *Hub) publishNodeStatus(nodeID, previousStatus, status string) {
	if hub.bus == nil {
		return
	}

	hub.bus.Publish(eventbus.Event{
		Type: eventbus.EventNodeStatusChanged,
		Payload: map[string]string{
			"nodeId": nodeID, "status": status, "previousStatus": previousStatus,
		},
	})
}

// writeLoop drains the session's send channel and writes envelopes to the WebSocket.
// It terminates when the session's done channel is closed or the context is canceled.
func writeLoop(ctx context.Context, sess *session) {
	log := logger.L().With(slog.String("agent_id", sess.agentID))

	for {
		select {
		case env, ok := <-sess.sendCh:
			if !ok {
				return
			}

			err := wsjson.Write(ctx, sess.conn, env)
			if err != nil {
				log.Warn("write message error", slog.String("err", err.Error()))

				return
			}
		case <-sess.done:
			return
		case <-ctx.Done():
			return
		}
	}
}

func parseBearerToken(authorization string) (agentID, rawToken string, err error) {
	if !strings.HasPrefix(authorization, bearerPrefix) {
		return "", "", errMissingBearerPrefix
	}

	token := strings.TrimPrefix(authorization, bearerPrefix)

	parts := strings.SplitN(
		token,
		":",
		2,
	)
	if len(parts) != 2 || parts[0] == "" ||
		parts[1] == "" {
		return "", "", errMalformedBearerToken
	}

	return parts[0], parts[1], nil
}

func isClosedError(err error) bool {
	return websocket.CloseStatus(err) != -1
}

func (hub *Hub) upsertNetwork(ctx context.Context, agentID string, rec *wire.NetworkRecord) error {
	labelsJSON, err := marshalLabels(rec.Labels, "network")
	if err != nil {
		return err
	}

	var ipamJSON sql.NullString

	if len(rec.IPAM) > 0 {
		data, mErr := json.Marshal(rec.IPAM)
		if mErr != nil {
			return fmt.Errorf("marshal network ipam: %w", mErr)
		}

		ipamJSON = sql.NullString{String: string(data), Valid: true}
	}

	collectedAt := rec.CollectedAt
	if collectedAt == "" {
		collectedAt = time.Now().UTC().Format(time.RFC3339)
	}

	err = hub.queries.UpsertNetwork(ctx, &db.UpsertNetworkParams{
		NetworkID:   rec.NetworkID,
		AgentID:     sql.NullString{String: agentID, Valid: true},
		Name:        rec.Name,
		Driver:      rec.Driver,
		Scope:       rec.Scope,
		IPAMJson:    ipamJSON,
		Labels:      labelsJSON,
		Internal:    rec.Internal,
		Attachable:  rec.Attachable,
		Ingress:     rec.Ingress,
		CollectedAt: collectedAt,
	})
	if err != nil {
		return fmt.Errorf("upsert network %q: %w", rec.NetworkID, err)
	}

	return nil
}

func (hub *Hub) upsertVolume(ctx context.Context, agentID string, rec *wire.VolumeRecord) error {
	labelsJSON, err := marshalLabels(rec.Labels, "volume")
	if err != nil {
		return err
	}

	var optsJSON sql.NullString

	if len(rec.Options) > 0 {
		data, mErr := json.Marshal(rec.Options)
		if mErr != nil {
			return fmt.Errorf("marshal volume options: %w", mErr)
		}

		optsJSON = sql.NullString{String: string(data), Valid: true}
	}

	collectedAt := rec.CollectedAt
	if collectedAt == "" {
		collectedAt = time.Now().UTC().Format(time.RFC3339)
	}

	err = hub.queries.UpsertVolume(ctx, &db.UpsertVolumeParams{
		VolumeName:  rec.VolumeName,
		AgentID:     sql.NullString{String: agentID, Valid: true},
		Driver:      rec.Driver,
		Scope:       rec.Scope,
		Mountpoint:  sql.NullString{String: rec.Mountpoint, Valid: rec.Mountpoint != ""},
		Labels:      labelsJSON,
		Options:     optsJSON,
		CollectedAt: collectedAt,
	})
	if err != nil {
		return fmt.Errorf("upsert volume %q: %w", rec.VolumeName, err)
	}

	return nil
}

//nolint:dupl // upsertConfig and upsertSecret are deliberately separate per-kind functions
func (hub *Hub) upsertConfig(ctx context.Context, agentID string, rec *wire.ConfigRecord) error {
	labelsJSON, err := marshalLabels(rec.Labels, "config")
	if err != nil {
		return err
	}

	collectedAt := rec.CollectedAt
	if collectedAt == "" {
		collectedAt = time.Now().UTC().Format(time.RFC3339)
	}

	err = hub.queries.UpsertConfig(ctx, &db.UpsertConfigParams{
		ConfigID:    rec.ConfigID,
		AgentID:     sql.NullString{String: agentID, Valid: true},
		Name:        rec.Name,
		Labels:      labelsJSON,
		CreatedAt:   sql.NullString{String: rec.CreatedAt, Valid: rec.CreatedAt != ""},
		UpdatedAt:   sql.NullString{String: rec.UpdatedAt, Valid: rec.UpdatedAt != ""},
		CollectedAt: collectedAt,
	})
	if err != nil {
		return fmt.Errorf("upsert config %q: %w", rec.ConfigID, err)
	}

	return nil
}

//nolint:dupl // upsertConfig and upsertSecret are deliberately separate per-kind functions
func (hub *Hub) upsertSecret(ctx context.Context, agentID string, rec *wire.SecretRecord) error {
	labelsJSON, err := marshalLabels(rec.Labels, "secret")
	if err != nil {
		return err
	}

	collectedAt := rec.CollectedAt
	if collectedAt == "" {
		collectedAt = time.Now().UTC().Format(time.RFC3339)
	}

	err = hub.queries.UpsertSecret(ctx, &db.UpsertSecretParams{
		SecretID:    rec.SecretID,
		AgentID:     sql.NullString{String: agentID, Valid: true},
		Name:        rec.Name,
		Labels:      labelsJSON,
		CreatedAt:   sql.NullString{String: rec.CreatedAt, Valid: rec.CreatedAt != ""},
		UpdatedAt:   sql.NullString{String: rec.UpdatedAt, Valid: rec.UpdatedAt != ""},
		CollectedAt: collectedAt,
	})
	if err != nil {
		return fmt.Errorf("upsert secret %q: %w", rec.SecretID, err)
	}

	return nil
}

func marshalLabels(labels map[string]string, kind string) (sql.NullString, error) {
	if len(labels) == 0 {
		return sql.NullString{}, nil
	}

	data, err := json.Marshal(labels)
	if err != nil {
		return sql.NullString{}, fmt.Errorf("marshal %s labels: %w", kind, err)
	}

	return sql.NullString{String: string(data), Valid: true}, nil
}
