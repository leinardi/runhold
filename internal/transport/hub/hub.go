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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/auth/agenttoken"
	"github.com/leinardi/runhold/internal/composecap"
	"github.com/leinardi/runhold/internal/composedecl"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/metrics"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	bearerPrefix       = "Bearer "
	sessionSendBufSize = 64 // per-agent outbound message buffer

	// swarmUpdateStatePaused and swarmUpdateStateRollbackPrefix mirror the identically named
	// constants in internal/notify/notifier.go — Docker's own swarm.UpdateStatus.State values,
	// needed here to decide whether a first-observed service is already in a notable state.
	// swarmUpdateStateUpdating is the state Swarm reports for the entire duration of a rollout
	// that hasn't paused or rolled back — without it, a service whose *first* observed snapshot
	// lands mid-rollout never gets its "service update started" timeline milestone at all.
	swarmUpdateStatePaused         = "paused"
	swarmUpdateStateUpdating       = "updating"
	swarmUpdateStateRollbackPrefix = "rollback_"

	// payloadKeyStatus and payloadKeyPreviousStatus are shared eventbus.Event payload map keys
	// across the various status_changed publishers (agent/node/container/service).
	payloadKeyStatus         = "status"
	payloadKeyPreviousStatus = "previousStatus"
	// payloadKeyName is the shared eventbus.Event payload map key for a resource's human-readable
	// name, and doubles as the Docker actor-attribute allow-list key for the same in
	// docker_events.go.
	payloadKeyName = "name"

	// defaultPingInterval and defaultPingTimeout are the liveness-probe cadence used when a Hub is
	// built without WithPingConfig — the same values config.AgentsConfig defaults to, so a hub
	// constructed in a test behaves like the configured one.
	defaultPingInterval = 30 * time.Second
	defaultPingTimeout  = 10 * time.Second

	// drainPollInterval is how often DrainSessions re-checks whether the connections it closed have
	// finished tearing down. Short, because the wait is the tail of a shutdown that everything else
	// is blocked on, and the check is a map length under a mutex.
	drainPollInterval = 10 * time.Millisecond

	// maxMissedPongs is how many consecutive probes may go unanswered before the socket is closed.
	// Two rather than one: a single miss is routinely just a busy read loop (an agent processing a
	// large inventory write is not reading its socket at that moment), and closing on it would churn
	// sessions on exactly the clusters where reconnects cost the most.
	maxMissedPongs = 2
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
	// errInvalidCollectedAt is returned when an inventory snapshot's collectedAt does not parse
	// as RFC 3339 — see handleInventorySnapshot.
	errInvalidCollectedAt = errors.New("invalid or missing collectedAt")
	// errClusterWideArrayMissing is returned when a snapshot declares a cluster-wide kind
	// authoritative but omits (or nulls) that kind's array — see validateClusterWideArraysPresent.
	errClusterWideArrayMissing = errors.New(
		"declared authoritative kind has a missing or null array",
	)
	// errUnknownInventoryKind is returned when a snapshot's Kinds names a value outside the fixed
	// wire.InventoryKind set — see wire.InventoryKind.Valid.
	errUnknownInventoryKind = errors.New("unknown inventory kind")
)

// Hub manages all connected agent sessions.
type Hub struct {
	queries      *db.Queries
	bus          *eventbus.Bus // may be nil; publishes inventory, log, and status events
	mu           sync.RWMutex
	sessions     map[string]*session
	writeLocksMu sync.Mutex
	// writeLocks serializes handleMessage across a single agent's sessions (see agentWriteLock),
	// so a stale session's in-flight, multi-statement DB write can never commit after a
	// replacement session's newer write. Entries are never removed; the key set is bounded by
	// the number of distinct agents ever seen, mirroring sessions.
	writeLocks map[string]*sync.Mutex
	// conns tracks every accepted connection, from just after websocket.Accept until its handler
	// has fully returned — teardown included. sessions cannot serve this purpose: becomeOnline
	// registers a session only once runSession is already running, so a snapshot of sessions can
	// miss a connection whose handler is mid-flight. Guarded by mu.
	conns map[*session]struct{}
	// draining is set once by DrainSessions and never cleared: a hub that is draining is on its way
	// out, and a connection accepted after the snapshot would not be waited for. Guarded by mu.
	draining  bool
	pendingMu sync.Mutex
	pending   map[string]chan wire.ActionResultPayload
	streamsMu sync.RWMutex
	streams   map[string]*streamEntry // streamID → routing entry for active log streams
	termMu    sync.RWMutex
	termSinks map[string]*terminalSink // sessionID → routing entry for active terminal sessions

	// pingInterval and pingTimeout drive each session's liveness probe (see pingLoop). Set once at
	// construction and never mutated afterwards, so the per-session goroutines read them without
	// synchronization.
	pingInterval time.Duration
	pingTimeout  time.Duration

	// clusterAuthorityMu guards clusterAuthorityAgent/Streak below AND is held for the full
	// decide-then-apply span of every cluster-wide (services/configs/secrets) snapshot step — see
	// decideClusterWideAuthorityLocked and clusterWideStep. Swarm's own raft leader (docker's
	// ManagerStatus.Leader, carried as wire.InventorySnapshotPayload.IsLeader) is the only reliable
	// cluster-wide authority signal the Engine API exposes; a non-leader manager's list can be
	// answered from a stale local store.View() (SwarmKit does not do a linearizable/ReadIndex read
	// for list RPCs). Holding the lock across the actual upsert/prune DB calls — not just the
	// decision — closes the gap a decide-then-release-then-act split would leave open: without it,
	// two different agents' snapshots could each be granted authority based on a decision that the
	// other one's concurrent claim was about to invalidate, and the DB calls would race in whatever
	// order the two goroutines happened to reach them.
	clusterAuthorityMu sync.Mutex
	// clusterAuthorityAgent is the *session* (not agent ID string) currently accumulating or
	// holding cluster-wide authority. Keying by session rather than agent ID means a reconnect —
	// which always creates a new *session — can never inherit a previous connection's accumulated
	// trust; a session that disconnects while holding this is explicitly cleared (see
	// becomeOfflineIfCurrent), and in the meantime its dead connection can't present new claims.
	clusterAuthorityAgent *session
	// clusterAuthorityStreak counts consecutive IsLeader=true reports from clusterAuthorityAgent.
	// Upserts are trusted the moment a session claims leadership (Raft only elects a candidate
	// whose log is already caught up); absence-based pruning waits for
	// clusterAuthorityConfirmThreshold consecutive claims from that *same* session. Any claim from
	// a different session — including one made by a previously-confirmed session's own agent
	// reconnecting, or a competing manager — immediately replaces clusterAuthorityAgent and resets
	// this to a fresh count of 1: there is no separate "already confirmed, stays confirmed forever"
	// state that a single interloping claim can leave undisturbed. This is deliberately
	// conservative — a genuinely still-leading agent that gets momentarily interrupted by a stray
	// competing claim has to re-earn two consecutive reports before pruning resumes — because the
	// alternative (letting a stale, superseded leader keep deleting) is the one that destroys data.
	clusterAuthorityStreak int
	// clusterAuthorityFenced marks sessions that have been displaced by a competing claim (see
	// decideClusterWideAuthorityLocked): once fenced, further IsLeader=true reports from that
	// exact session are ignored outright (treated like IsLeader=false — no upsert, no prune, no
	// streak progression) rather than being allowed to accumulate a fresh streak and regain
	// authority. Without this, two of the displaced session's own snapshots that were already
	// in flight (collected before it learned of its demotion, or simply delayed in transit) could
	// arrive consecutively after the fact: the first would silently re-establish it as a new
	// candidate, and the second would confirm and prune under authority that a genuinely newer
	// leader had already taken over — permanently tombstoning whatever that newer leader had just
	// written, with no way back short of a reconnect.
	//
	// A fence is PERMANENT for that exact session and is never released as a side effect of
	// anything a *different* session does (in particular, the competing claimant that caused the
	// fence later demoting itself or disconnecting from the controller does NOT release it — that
	// event proves nothing about whether the fenced session is still the real Swarm leader, and
	// releasing every fence whenever any active claimant departs was tried and reopens the exact
	// stale-delayed-snapshot race this map exists to close). The only two ways out for a fenced
	// session are its own explicit IsLeader=false report (self-acknowledged demotion) or a
	// reconnect — and decideClusterWideAuthorityLocked forces the latter itself: the moment a
	// session is fenced, its connection is closed right there, so it can never sit fenced
	// indefinitely waiting on some external event — it is pushed to redial immediately, and the
	// new connection is a genuinely new *session (never in this map to begin with) whose next
	// claim re-establishes leadership from scratch via the agent's own isSwarmLeader() re-check.
	clusterAuthorityFenced map[*session]bool
}

// clusterAuthorityConfirmThreshold is the number of consecutive cluster-wide snapshots the same
// session must report before its absence-based prune decisions are trusted — see
// decideClusterWideAuthorityLocked.
const clusterAuthorityConfirmThreshold = 2

// TerminalSinkBufSize is the buffer a terminal sink channel must be created with. The cap belongs
// to the hub rather than to the sink's owner because the hub is what enforces it: routeTerminalFrame
// drops a frame and signals overflow when the channel is full, so how much slack the owner gets
// before that happens is the hub's policy, and an owner that allocated its own smaller buffer would
// trip the policy sooner than the hub documents.
const TerminalSinkBufSize = 64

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

type session struct {
	agentID string
	// sessionID is the controller-assigned identity of this one WebSocket connection — never an
	// agent-generated epoch, which cannot be ordered against a reconnect. Used to fence
	// agent_node_bindings claims and InventorySnapshotPayload.Generation comparisons to this one
	// session; a reconnect gets a fresh sessionID and starts both over. See node_binding.go and
	// docs/features/data-model.md "Inventory completeness".
	sessionID        string
	conn             *websocket.Conn
	sendCh           chan wire.Envelope
	done             chan struct{} // closed when the session's read loop exits
	lastDockerStatus string        // last status written by updateDockerHealth; "" on first call
	// lastGeneration is the highest InventorySnapshotPayload.Generation accepted from this session
	// so far — see handleInventorySnapshot's fencing check. Read/written only from this session's
	// own single-goroutine read loop (runSession), so it needs no synchronization of its own,
	// matching lastDockerStatus above. Starts at 0, so any real agent's first snapshot (Generation
	// >= 1 — see collector.go's Collector.generation) is always accepted.
	lastGeneration int64
	// lastPongAt is the Unix-nanosecond arrival time of the most recent pong on this session, as
	// measured by the controller. Unlike the two fields above it is genuinely cross-goroutine —
	// written by the read loop, read by this session's ping loop — so it is atomic.
	lastPongAt atomic.Int64
	// protocolVersion is what this session's agent advertised in Hello, 0 until one arrives, and
	// helloSeen is whether one arrived at all. Both are read by the ping loop, which needs to tell
	// "this agent said 0" from "this agent has said nothing": the first is a pre-v0.7 peer that must
	// not be probed, the second is a socket that has produced no message since the handshake — which
	// is exactly the condition the probe exists to catch. Atomic for the same reason as lastPongAt.
	protocolVersion atomic.Int64
	helloSeen       atomic.Bool
}

// Option customizes a Hub at construction.
type Option func(*Hub)

// WithPingConfig sets the per-session liveness-probe cadence, ignoring non-positive values so a
// caller holding a zero-valued config keeps the package defaults.
//
// A timeout at or above the interval is clamped rather than accepted: config.Load already rejects
// that combination, and a Hub built directly (tests, embedders) must not be able to arrange a probe
// still awaiting its answer when the next one is already due — the miss counter would then be
// counting overlapping probes rather than consecutive ones.
func WithPingConfig(interval, timeout time.Duration) Option {
	return func(hub *Hub) {
		if interval > 0 {
			hub.pingInterval = interval
		}

		if timeout > 0 {
			hub.pingTimeout = timeout
		}

		if hub.pingTimeout >= hub.pingInterval {
			hub.pingTimeout = hub.pingInterval / 2
		}
	}
}

// New returns a Hub backed by queries. bus may be nil; when non-nil, the hub publishes
// inventory updates, agent status changes, and log events to it.
func New(queries *db.Queries, bus *eventbus.Bus, opts ...Option) *Hub {
	hub := &Hub{
		queries:                queries,
		bus:                    bus,
		sessions:               make(map[string]*session),
		conns:                  make(map[*session]struct{}),
		writeLocks:             make(map[string]*sync.Mutex),
		pending:                make(map[string]chan wire.ActionResultPayload),
		streams:                make(map[string]*streamEntry),
		termSinks:              make(map[string]*terminalSink),
		clusterAuthorityFenced: make(map[*session]bool),
		pingInterval:           defaultPingInterval,
		pingTimeout:            defaultPingTimeout,
	}

	for _, opt := range opts {
		opt(hub)
	}

	return hub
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
		agentID:   agentID,
		sessionID: uuid.NewString(),
		conn:      conn,
		sendCh:    make(chan wire.Envelope, sessionSendBufSize),
		done:      make(chan struct{}),
	}

	// Track the connection before anything else runs on it, so DrainSessions can wait for this
	// handler's full teardown. The check and the add are one critical section: a connection that
	// finds draining unset is in conns before the drain can snapshot it, and one that finds it set
	// is refused outright rather than accepted into a hub that has stopped waiting.
	hub.mu.Lock()

	if hub.draining {
		hub.mu.Unlock()
		conn.CloseNow() //nolint:errcheck // best-effort close of a connection refused by the drain

		return
	}

	hub.conns[sess] = struct{}{}
	hub.mu.Unlock()

	// Registered after the add, so it runs after conn.CloseNow() below and after runSession's own
	// deferred teardown (offline write, capability clear, stream and terminal cleanup) — which is
	// what makes an empty conns map mean "every teardown has finished".
	defer func() {
		hub.mu.Lock()
		delete(hub.conns, sess)
		hub.mu.Unlock()
	}()

	// Registration (becomeOnline) happens inside runSession, under the same per-agent write lock
	// as its teardown counterpart (becomeOfflineIfCurrent) — see agentWriteLock. Session
	// bookkeeping (unregister, stream/terminal cleanup, offline transition) happens in
	// runSession's teardown, which is the only place that knows whether this session is still
	// the agent's current one.
	hub.runSession(req.Context(), sess)

	conn.CloseNow() //nolint:errcheck // best-effort close on session end
}

// DrainSessions closes every accepted agent connection and waits for each one's handler to finish,
// teardown included: the offline status write, the compose-capability clear, log-stream cleanup and
// terminal-sink disconnects all run in the hijacked handler goroutine, so a caller that closes the
// database as soon as the HTTP server stops racks up "database is closed" errors from work that is
// still in flight. Waiting here is what makes that ordering deterministic.
//
// The hub is marked draining first and stays that way: a connection accepted after the snapshot
// would not be waited for, so from here on new ones are refused at accept time. Returns ctx.Err()
// if the connections have not finished by the time ctx expires.
func (hub *Hub) DrainSessions(ctx context.Context) error {
	hub.mu.Lock()
	hub.draining = true

	snapshot := make([]*session, 0, len(hub.conns))
	for sess := range hub.conns {
		snapshot = append(snapshot, sess)
	}

	hub.mu.Unlock()

	for _, sess := range snapshot {
		// CloseNow, not Close: the close handshake waits for the peer to answer, and coder/websocket
		// spends two fixed 5s waits per connection doing so without consulting this ctx. The read
		// loop ends either way, which is all the teardown needs.
		sess.conn.CloseNow() //nolint:errcheck // best-effort close; the wait below is the real signal
	}

	ticker := time.NewTicker(drainPollInterval)
	defer ticker.Stop()

	for {
		hub.mu.RLock()
		remaining := len(hub.conns)
		hub.mu.RUnlock()

		if remaining == 0 {
			return nil
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for agent sessions to drain: %w", ctx.Err())
		case <-ticker.C:
		}
	}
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

	// Two conditions that must beat the buffered-send path, tested one at a time so each wins
	// deterministically — in a combined select, a ready send case is chosen at random against them.
	//
	// A caller that had already gone away before it got here must never have its frame sent: the
	// keystroke of an abandoned terminal session would otherwise reach the agent about half the
	// time. And a closed session must never report a successful send, for the reason enqueue gives:
	// a frame accepted into the buffer of a session whose write loop has exited is one nothing will
	// ever flush.
	//
	// What this cannot decide is a context canceled while this call is already blocked below.
	// Cancellation and the frame entering the queue are then concurrent events with no order
	// between them to preserve — a lock shared with the canceller would only move where the coin is
	// flipped, not remove it — so the guarantee offered is the one a caller can reason about:
	// cancel before the call and nothing is sent.
	select {
	case <-ctx.Done():
		return fmt.Errorf("send to agent %q: %w", agentID, ctx.Err())
	default:
	}

	select {
	case <-sess.done:
		return fmt.Errorf("send to agent %q: %w", agentID, ErrAgentSessionClosed)
	default:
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

// CurrentSessionID returns the controller-assigned session identity of agentID's live connection,
// and false when it has none. It is the read side of the coverage algorithm's session fence (see
// docs/features/data-model.md "Coverage evaluation algorithm", Step 1.3): an inventory_coverage row
// whose session_id does not equal this is from a superseded connection and must not count as
// coverage, however recent its collected_at.
//
// Deliberately not persisted. A session identity is meaningful only while its connection is live,
// and a persisted copy would have to be cleared on every disconnect — including the ones that never
// run cleanly, which is the failure ReconcileAgentLiveness exists to repair. A stale persisted
// session ID would read as current and re-validate coverage the fence had already excluded.
func (hub *Hub) CurrentSessionID(agentID string) (string, bool) {
	sess := hub.currentSession(agentID)
	if sess == nil {
		return "", false
	}

	return sess.sessionID, true
}

// ClusterAuthorityAgentID returns the agent ID of the session that currently holds confirmed
// cluster-wide authority (services/configs/secrets, and therefore node membership), and false when
// no session holds it — nobody has claimed leadership, the holder disconnected, or its claim is not
// yet confirmed past clusterAuthorityConfirmThreshold.
//
// It is the read side of the coverage algorithm's Step 2 for leader-only evidence. Like
// CurrentSessionID this is live hub state by design: leadership is re-decided per snapshot from
// session state, and a persisted copy would be a second answer that can disagree with the one the
// write path actually acted on. "No holder" fails the corresponding coverage clause, which is the
// fail-closed direction.
func (hub *Hub) ClusterAuthorityAgentID() (string, bool) {
	hub.clusterAuthorityMu.Lock()
	defer hub.clusterAuthorityMu.Unlock()

	if hub.clusterAuthorityAgent == nil ||
		hub.clusterAuthorityStreak < clusterAuthorityConfirmThreshold {
		return "", false
	}

	return hub.clusterAuthorityAgent.agentID, true
}

// currentSession returns the agent's current session, or nil when it is not connected. Read
// under hub.mu before taking a registry lock so the two locks are never nested.
func (hub *Hub) currentSession(agentID string) *session {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	return hub.sessions[agentID]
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
		Payload: map[string]string{"agentId": agentID, payloadKeyStatus: status},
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

// becomeOnline installs sess as the agent's current session and marks the agent online, all
// under the agent's write lock — see agentWriteLock and becomeOfflineIfCurrent for why the two
// must never run concurrently for the same agent. If a previous session for the same agent is
// still on record (a reconnect that raced its own teardown), its socket is force-closed so its
// read loop exits and stops ingesting — without this, the superseded connection stays live and
// can keep writing inventory/state to the DB concurrently with the new session, corrupting state
// or duplicating timeline events.
func (hub *Hub) becomeOnline(ctx context.Context, sess *session) {
	log := logger.L().With(slog.String("agent_id", sess.agentID))

	lock := hub.agentWriteLock(sess.agentID)
	lock.Lock()
	defer lock.Unlock()

	hub.mu.Lock()
	previous := hub.sessions[sess.agentID]
	hub.sessions[sess.agentID] = sess
	hub.mu.Unlock()

	if previous != nil {
		_ = previous.conn.CloseNow()
	}

	statusErr := hub.queries.UpdateAgentStatus(ctx, db.UpdateAgentStatusParams{
		AgentID: sess.agentID,
		Status:  "online",
	})
	if statusErr != nil {
		log.Warn("set agent online", slog.String("err", statusErr.Error()))
	}

	// A new connection invalidates whatever the previous one said about Compose capability.
	// Heartbeats are periodic, so without this the console would keep offering a refresh based on
	// facts from a session that no longer exists -- for up to a heartbeat interval, on an agent
	// that may have just been restarted precisely because its Compose tooling changed. Cleared
	// here, inside the same per-agent write lock that installs the session, so no report from the
	// new session can be overwritten by this clear.
	clearErr := hub.queries.ClearAgentComposeCapability(ctx, sess.agentID)
	if clearErr != nil {
		log.Warn("clear compose capability", slog.String("err", clearErr.Error()))
	}

	hub.publishAgentStatus(sess.agentID, "online")
	metrics.SetAgentConnected(sess.agentID, true)
}

// isCurrentSession reports whether sess is still the agent's registered session — false once a
// reconnect has registered a replacement (register() force-closes sess's socket at that point,
// but does not retroactively invalidate a message the old read loop already has in hand).
func (hub *Hub) isCurrentSession(sess *session) bool {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	return hub.sessions[sess.agentID] == sess
}

// agentWriteLock returns the mutex that serializes, for one agent across its sessions: (a)
// handleMessage calls, (b) the becomeOnline/becomeOfflineIfCurrent online/offline transitions,
// creating the mutex on first use. isCurrentSession alone leaves a TOCTOU window: it is checked
// once before handleMessage runs, but a reconnect can register its replacement and start the
// replacement's own handleMessage while the superseded session's multi-statement inventory write
// is still in flight, letting the stale write commit after — and clobber — the newer one. Holding
// this lock for the duration of handleMessage forces the two writes to run strictly one after the
// other, so re-checking isCurrentSession once the lock is held (see runSession) is enough to
// guarantee the older session's write can never land after the newer one's. The same TOCTOU
// applies to the online/offline agent-status transition: without this lock, an old session's
// teardown could read isCurrent=true, then a replacement could register and write "online", then
// the old teardown's own "offline" write would land last and clobber it — see
// becomeOfflineIfCurrent.
func (hub *Hub) agentWriteLock(agentID string) *sync.Mutex {
	hub.writeLocksMu.Lock()
	defer hub.writeLocksMu.Unlock()

	lock, ok := hub.writeLocks[agentID]
	if !ok {
		lock = &sync.Mutex{}
		hub.writeLocks[agentID] = lock
	}

	return lock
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

// becomeOfflineIfCurrent evicts sess from the session map and, only if it was still the agent's
// current session (see unregisterIfCurrent), marks the agent offline. Both steps run under the
// agent's write lock — the same lock becomeOnline holds for the whole of its own registration —
// so a concurrent reconnect can never register its replacement and write "online" in the gap
// between this session's eviction and its offline write; that gap is what would let the offline
// write land after, and clobber, the replacement's online status even though isCurrent was true
// at eviction time.
func (hub *Hub) becomeOfflineIfCurrent(ctx context.Context, sess *session) bool {
	log := logger.L().With(slog.String("agent_id", sess.agentID))

	lock := hub.agentWriteLock(sess.agentID)
	lock.Lock()
	defer lock.Unlock()

	hub.revokeClusterWideAuthorityIfHeldBy(sess)

	isCurrent := hub.unregisterIfCurrent(sess)
	if !isCurrent {
		return false
	}

	statusErr := hub.queries.UpdateAgentStatus(ctx, db.UpdateAgentStatusParams{
		AgentID: sess.agentID,
		Status:  "offline",
	})
	if statusErr != nil {
		log.Warn("set agent offline", slog.String("err", statusErr.Error()))
	}

	// Capability belongs to a session, and this one has ended. Clearing on connect alone would
	// leave a disconnected agent carrying a report stamped with a dead session for as long as it
	// stayed away -- forever, if it never came back -- and a reader that only checked for a
	// non-NULL report would offer a refresh on an agent that is not there.
	clearErr := hub.queries.ClearAgentComposeCapability(ctx, sess.agentID)
	if clearErr != nil {
		log.Warn("clear compose capability", slog.String("err", clearErr.Error()))
	}

	hub.publishAgentStatus(sess.agentID, "offline")
	metrics.SetAgentConnected(sess.agentID, false)

	return true
}

func (hub *Hub) runSession(ctx context.Context, sess *session) {
	log := logger.L().With(slog.String("agent_id", sess.agentID))

	hub.becomeOnline(ctx, sess)

	log.Info("agent connected")

	defer log.Info("agent disconnected")

	defer func() {
		// Evict the session from the map BEFORE the scoped cleanup. SendAndRegister* binds an
		// entry's owner under hub.mu (write-locked here by unregisterIfCurrent, itself called
		// under the agent's write lock — see becomeOfflineIfCurrent), so once this returns, no
		// in-flight helper can still be holding this closing session: any that ran earlier is
		// reaped by the sweep below, and any that runs later fails to find it. Sweep before
		// eviction would leave that window open — a helper could register an entry owned by this
		// session after the sweep had already passed, leaking it until a manual stop.
		//
		// isCurrent is false for a session already superseded by a reconnect (the replacement
		// owns the map entry); its own streams/terminals still belong to this dead socket and
		// are swept regardless, but the agent-level offline transition is not — the agent is
		// still connected on the replacement session.
		isCurrent := hub.becomeOfflineIfCurrent(ctx, sess)

		hub.cleanupAgentStreams(sess)
		hub.cleanupAgentTerminalSessions(sess)

		if !isCurrent {
			log.Info("session superseded by a newer connection; skipping offline transition")
		}
	}()

	go writeLoop(ctx, sess)
	go hub.pingLoop(ctx, sess)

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

		// A reconnect can register its replacement session and force-close this one between
		// this read completing and handleMessage running — the read already has the message in
		// hand, so closing the socket alone does not stop it from being processed. This check
		// alone is not sufficient (see agentWriteLock): it only proves currency at this instant,
		// not for the duration of the write handleMessage is about to perform.
		if !hub.isCurrentSession(sess) {
			log.Info("dropping message from a session superseded by a newer connection",
				slog.String("type", string(env.Type)))

			return
		}

		// A pong is recorded here, before the per-agent write lock and outside handleMessage. It is
		// one atomic store that touches no database, and what the probe asks is whether this socket
		// still carries messages — not how fast the controller can persist an inventory snapshot.
		// Queued behind the write lock it would answer the second question: a run of handler calls
		// each slower than ping_timeout would close a healthy session, whose reconnect resends the
		// very snapshot that caused the delay.
		if env.Type == wire.TypePong {
			sess.lastPongAt.Store(time.Now().UnixNano())

			continue
		}

		// Hold the per-agent write lock for the whole of handleMessage, then re-check currency
		// now that it's held. A replacement session's handleMessage blocks on the same lock, so
		// it cannot start — and therefore cannot finish and commit — until this one has released
		// it, which rules out the older write landing after the newer one.
		writeLock := hub.agentWriteLock(sess.agentID)
		writeLock.Lock()

		if !hub.isCurrentSession(sess) {
			writeLock.Unlock()
			log.Info("dropping message from a session superseded while awaiting the write lock",
				slog.String("type", string(env.Type)))

			return
		}

		err = hub.handleMessage(ctx, sess, &env)
		writeLock.Unlock()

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
		err := hub.handleHeartbeat(ctx, sess, env)
		if err != nil {
			return err
		}
	case wire.TypeInventorySnapshot:
		err := hub.handleInventorySnapshot(ctx, sess, env)
		if err != nil {
			return fmt.Errorf("handle inventory snapshot: %w", err)
		}
	case wire.TypeInventoryDelta:
		err := hub.handleInventoryDelta(ctx, sess, env)
		if err != nil {
			return fmt.Errorf("handle inventory delta: %w", err)
		}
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
		hub.routeTerminalFrame(env)
	case wire.TypeTerminalInput, wire.TypeTerminalResize:
		// controller→agent only; ignore if agent sends it
	case wire.TypeComposeProjectsSnapshot:
		hub.handleComposeDeclarations(ctx, sess, env)
	case wire.TypeHello:
		hub.handleHello(ctx, sess, env)
	case wire.TypePong:
		// Recorded in runSession before the write lock, never here — see the comment there.
	case wire.TypeError, wire.TypePing:
		// not sent by agents in this direction; ignore
	}

	return nil
}

// pingLoop probes one session's liveness for as long as it lives, closing the socket after
// maxMissedPongs consecutive unanswered probes so the ordinary teardown path (runSession's defer →
// becomeOfflineIfCurrent) marks the agent offline.
//
// This exists because the agent's own heartbeat cannot detect a half-open socket: a dropped NAT
// entry or a proxy that quietly stopped forwarding absorbs heartbeats without either side
// erroring, and the controller would keep listing the agent online until something tried to
// dispatch an action to it. A probe the controller sends itself is the only signal whose *absence*
// it is entitled to act on.
//
// Closing the connection is the whole intervention: no status is written here. Ownership of the
// online/offline transition stays with becomeOfflineIfCurrent, which is the only place that knows
// whether this session is still the agent's current one — a reconnect that raced this close must
// not be marked offline by the session it replaced.
func (hub *Hub) pingLoop(ctx context.Context, sess *session) {
	ticker := time.NewTicker(hub.pingInterval)
	defer ticker.Stop()

	missed := 0

	for {
		select {
		case <-ctx.Done():
			return
		case <-sess.done:
			return
		case <-ticker.C:
		}

		// An agent that has said hello and advertised less than ProtocolVersionPingPong is not
		// probed at all. It would discard the ping — which this protocol requires of it — and
		// counting that as a miss would put every not-yet-upgraded agent into a permanent
		// close-and-redial loop for the whole of a controller-first upgrade, sweeping its terminals
		// and log streams on every cycle.
		//
		// A session that has said nothing at all is probed normally, and that is the point of
		// tracking hello arrival separately from the version it carried. Hello is every agent's
		// first message, old builds included, so by the time the first probe is due a real peer has
		// declared itself; a socket that completed the handshake and then went half-open before
		// saying anything would otherwise read as "version 0, leave it alone" and never be closed —
		// the exact failure this loop exists to catch.
		if sess.helloSeen.Load() && sess.protocolVersion.Load() < wire.ProtocolVersionPingPong {
			missed = 0

			continue
		}

		sentAt := time.Now().UTC()

		// A send failure counts as a miss in its own right: an agent whose outbound buffer is full
		// is exactly as unreachable as one that never answers, and treating it as neutral would
		// leave such a session probing forever without a verdict. A session that has already closed
		// is the one exception — it is being torn down through its own path, and manufacturing a
		// miss on the way out would log a liveness failure that never happened.
		sendErr := sendPing(sess, sentAt)
		if errors.Is(sendErr, ErrAgentSessionClosed) {
			return
		}

		answered := sendErr == nil && hub.awaitPong(ctx, sess, sentAt)
		if answered {
			missed = 0

			continue
		}

		missed++
		if missed < maxMissedPongs {
			continue
		}

		logger.L().Warn("agent missed consecutive liveness pongs; closing session",
			slog.String("agent_id", sess.agentID),
			slog.Int("missed", missed),
			slog.Duration("ping_interval", hub.pingInterval),
			slog.Duration("ping_timeout", hub.pingTimeout),
		)

		_ = sess.conn.CloseNow()

		return
	}
}

// sendPing queues one liveness probe. The error is returned rather than collapsed to a boolean so
// the caller can tell "this agent is not taking messages" (a miss) from "this session has already
// closed" (nothing to report).
func sendPing(sess *session, sentAt time.Time) error {
	payload, err := json.Marshal(wire.PingPayload{SentAt: sentAt})
	if err != nil {
		return fmt.Errorf("marshal ping payload: %w", err)
	}

	return enqueue(sess, &wire.Envelope{
		Type:    wire.TypePing,
		ID:      uuid.NewString(),
		TS:      sentAt,
		Payload: payload,
	})
}

// awaitPong waits up to hub.pingTimeout for a pong that arrived after sentAt, reporting whether one
// did. A canceled context or an already-closing session reports "answered": the session is going
// away through its own path, and manufacturing a miss on the way out would close a socket that is
// already closing and log a liveness failure that never happened.
func (hub *Hub) awaitPong(ctx context.Context, sess *session, sentAt time.Time) bool {
	timer := time.NewTimer(hub.pingTimeout)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return true
	case <-sess.done:
		return true
	case <-timer.C:
	}

	return sess.lastPongAt.Load() >= sentAt.UnixNano()
}

// handleHeartbeat processes a heartbeat envelope: refreshes last_seen_at, applies the agent's
// Docker health, and — for a v0.6+ agent (Report.Version gates this, since a pre-v0.6 agent's
// heartbeat decodes Report as its zero value, which must not be read as an explicit "no Swarm node
// ID" claim — see AgentReport's doc and deriveHeartbeatNodeBindingState) — refreshes its node
// binding.
func (hub *Hub) handleHeartbeat(ctx context.Context, sess *session, env *wire.Envelope) error {
	seenAt := time.Now().UTC()

	err := hub.queries.UpdateAgentLastSeen(ctx, db.UpdateAgentLastSeenParams{
		AgentID:    sess.agentID,
		LastSeenAt: seenAt,
	})
	if err != nil {
		return fmt.Errorf("update last_seen_at: %w", err)
	}

	metrics.SetAgentLastSeen(sess.agentID, seenAt)

	var heartbeat wire.HeartbeatPayload

	jsonErr := json.Unmarshal(env.Payload, &heartbeat)
	if jsonErr == nil {
		hub.updateDockerHealth(ctx, sess, heartbeat.DockerAvailable, heartbeat.DockerError)

		if heartbeat.Report.Version >= wire.AgentReportVersionNodeBinding {
			bindState, bindNodeID := deriveHeartbeatNodeBindingState(&heartbeat)
			hub.bindAgentNode(ctx, sess, bindState, bindNodeID)
		}

		hub.acceptComposeCapability(ctx, sess, heartbeat.Report.Compose)
		hub.acceptDiskTelemetry(ctx, sess, heartbeat.Report.Disk)
	}

	return nil
}

// acceptDiskTelemetry persists one host reading against the agent that sent it.
//
// An absent reading is not an absence of disk pressure and is never written as one: it means this
// agent has not sampled yet, was configured not to, or could not -- and the missing row already
// says so. A reading whose Available is false IS written, because "this host's data root cannot be
// seen from the agent" is a fact an operator needs told, and it is a different one from silence.
//
// Errors are logged rather than returned. Losing one sample costs one refresh of one host's disk
// figures, and the next is minutes away; dropping the session over it would cost far more.
func (hub *Hub) acceptDiskTelemetry(ctx context.Context, sess *session, disk *wire.DiskTelemetry) {
	if disk == nil {
		return
	}

	// Same fencing as every other heartbeat-borne fact: a message from a session that has already
	// been replaced must not overwrite what the current one reported.
	if !hub.isCurrentSession(sess) {
		return
	}

	params := &db.UpsertAgentTelemetryParams{
		AgentID:       sess.agentID,
		DiskAvailable: disk.Available,
		// Bounded and stripped like every other agent-reported string that lands in the database and
		// then in an API response -- see acceptComposeCapability below, which does the same for the
		// same reason.
		DockerRootDir: sanitizeReportedPath(disk.DockerRootDir),
		CollectedAt:   telemetryCollectedAt(disk.CollectedAt).Format(time.RFC3339),
	}

	// NULL rather than 0 when the reading could not be taken: 0 total renders as a disk of no size
	// and 0 used as an empty one, and both are claims about a host nobody measured.
	if disk.Available {
		params.DiskTotalBytes = nullInt64(disk.TotalBytes)
		params.DiskUsedBytes = nullInt64(disk.UsedBytes)
	}

	// The two halves are independent: the engine can answer when the mount cannot, and the reverse.
	// An absent answer stays NULL rather than becoming a measured zero, which would claim a prune
	// would free nothing on a host nobody asked.
	if disk.Reclaimable != nil {
		params.ReclaimableBytes = nullInt64(disk.Reclaimable.Total())
		params.ImagesReclaimableBytes = nullInt64(disk.Reclaimable.Images)
		params.ContainersReclaimableBytes = nullInt64(disk.Reclaimable.Containers)
		params.VolumesReclaimableBytes = nullInt64(disk.Reclaimable.Volumes)
		params.BuildCacheReclaimableBytes = nullInt64(disk.Reclaimable.BuildCache)
	}

	err := hub.queries.UpsertAgentTelemetry(ctx, params)
	if err != nil {
		logger.L().Warn("persist agent telemetry",
			slog.String("agent_id", sess.agentID),
			slog.String("err", err.Error()),
		)
	}
}

// nullInt64 wraps a measured figure. Every caller here has a number it actually measured, so the
// value is always valid -- the NULLs in this table come from not calling it at all.
func nullInt64(value int64) sql.NullInt64 {
	return sql.NullInt64{Int64: value, Valid: true}
}

// maxReportedPathBytes bounds a path an agent reports. Long enough for any real filesystem path and
// short enough that a malformed or hostile report cannot bloat the row it lands in.
const maxReportedPathBytes = 512

// sanitizeReportedPath bounds and cleans a path reported by an agent.
//
// The value is operator-controlled input from a separate program that lands in the database and then
// in an API response, which is the same reason composecap.Sanitize exists for capability strings.
// Control characters are dropped rather than escaped: a path is displayed, and a display string with
// an embedded newline or terminal escape is not a path.
func sanitizeReportedPath(path string) string {
	cleaned := strings.Map(func(r rune) rune {
		if r == utf8.RuneError || unicode.IsControl(r) {
			return -1
		}

		return r
	}, path)

	if len(cleaned) > maxReportedPathBytes {
		// Cut on a rune boundary so what is stored is still valid UTF-8.
		cut := maxReportedPathBytes
		for cut > 0 && !utf8.RuneStart(cleaned[cut]) {
			cut--
		}

		cleaned = cleaned[:cut]
	}

	return cleaned
}

// maxTelemetryClockSkew is how far ahead of the controller an agent's sample time may be before it
// is treated as unusable. Clocks in a cluster are never identical, so a small lead is normal.
const maxTelemetryClockSkew = 5 * time.Minute

// telemetryCollectedAt is when the sample was taken, as far as the controller is willing to believe.
//
// A missing timestamp would persist as year 1 and a future-dated one would make the reading look
// permanently fresh -- the reading's whole purpose is that a consumer can tell how old it is, so a
// time that cannot be true is replaced with the moment it arrived rather than stored as given.
func telemetryCollectedAt(reported time.Time) time.Time {
	now := time.Now().UTC()

	if reported.IsZero() || reported.After(now.Add(maxTelemetryClockSkew)) {
		return now
	}

	return reported.UTC()
}

// acceptComposeCapability persists one capability report against the session that sent it.
//
// An absent report is not an absence of capability and is never written as one: it means this agent
// has not reported yet, which the stored NULL already says. Only a report this build understands is
// accepted -- Sanitize refuses a schema version from the future rather than reinterpreting it -- and
// what is stored is the sanitized form, since every string in it is operator-controlled input from
// a separate program and it lands in the database and then in an API response.
func (hub *Hub) acceptComposeCapability(
	ctx context.Context,
	sess *session,
	reported *wire.ComposeCapability,
) {
	if reported == nil {
		return
	}

	capability, ok := composecap.Sanitize(reported)
	if !ok {
		logger.L().Warn("compose capability report rejected",
			slog.String("agent_id", sess.agentID),
			slog.Int("version", reported.Version),
		)

		return
	}

	// A message from a session that has already been replaced must not resurrect capability the
	// reconnect just cleared -- the same fencing the inventory snapshot and node binding paths use.
	if !hub.isCurrentSession(sess) {
		return
	}

	encoded, err := json.Marshal(capability)
	if err != nil {
		logger.L().Warn("encode compose capability",
			slog.String("agent_id", sess.agentID),
			slog.String("err", err.Error()),
		)

		return
	}

	err = hub.queries.UpdateAgentComposeCapability(ctx, &db.UpdateAgentComposeCapabilityParams{
		AgentID:        sess.agentID,
		SessionID:      sess.sessionID,
		CapabilityJSON: string(encoded),
		CLIVersion:     capability.CLIVersion,
		ReportedAt:     time.Now().UTC(),
	})
	if err != nil {
		logger.L().Warn("persist compose capability",
			slog.String("agent_id", sess.agentID),
			slog.String("err", err.Error()),
		)
	}
}

// handleComposeDeclarations records one whole declared project set against the session that sent it.
//
// The envelope carries no agent and no session, and that is deliberate: both are taken from the
// authenticated connection here. An agent that could name either could overwrite another agent's
// declarations, or resurrect a set from a session that has already been replaced.
//
// Errors are logged rather than returned. A malformed or superseded snapshot is not a reason to
// drop a session -- what it costs is one refresh of one agent's declarations, and the next
// publication is minutes away.
func (hub *Hub) handleComposeDeclarations(ctx context.Context, sess *session, env *wire.Envelope) {
	var reported wire.ComposeProjectsSnapshot

	jsonErr := json.Unmarshal(env.Payload, &reported)
	if jsonErr != nil {
		logger.L().Warn("compose declarations unmarshal",
			slog.String("agent_id", sess.agentID),
			slog.String("err", jsonErr.Error()),
		)

		return
	}

	snapshot, ok := composedecl.Sanitize(&reported)
	if !ok {
		// A schema version this build does not understand is refused rather than reinterpreted:
		// guessing at a newer agent's meaning would silently change which resources are reported as
		// in use, which is the one thing this data exists to get right.
		logger.L().Warn("compose declarations rejected",
			slog.String("agent_id", sess.agentID),
			slog.Int("version", reported.Version),
		)

		return
	}

	// Fenced on the live session, like every other agent-reported fact: a message from a connection
	// that has already been replaced must not overwrite what the current one said.
	if !hub.isCurrentSession(sess) {
		return
	}

	projects := make([]db.ComposeProjectDeclaration, 0, len(snapshot.Projects))
	for idx := range snapshot.Projects {
		projects = append(projects, db.ComposeProjectDeclaration{
			AgentID:     sess.agentID,
			Project:     snapshot.Projects[idx].Project,
			Services:    snapshot.Projects[idx].Services,
			NetworkKeys: snapshot.Projects[idx].NetworkKeys,
			VolumeKeys:  snapshot.Projects[idx].VolumeKeys,
		})
	}

	now := time.Now().UTC()

	applied, err := hub.queries.ApplyComposeDeclarations(ctx, &db.ComposeDeclarationSnapshot{
		AgentID:          sess.agentID,
		SessionID:        sess.sessionID,
		Generation:       snapshot.Generation,
		Complete:         snapshot.Complete,
		IncompleteReason: snapshot.IncompleteReason,
		CollectedAt:      snapshot.CollectedAt.UTC().Format(time.RFC3339Nano),
		Projects:         projects,
	}, now.Format(time.RFC3339Nano))
	if err != nil {
		logger.L().Warn("persist compose declarations",
			slog.String("agent_id", sess.agentID),
			slog.String("err", err.Error()),
		)

		return
	}

	if !applied {
		// Superseded within its own session: a snapshot that arrived out of order would otherwise
		// resurrect a project set the agent has already replaced.
		logger.L().Debug("compose declarations superseded",
			slog.String("agent_id", sess.agentID),
			slog.Int64("generation", snapshot.Generation),
		)
	}
}

// handleHello processes a hello envelope: applies the agent's Docker health, refreshes its engine
// metadata, and derives/applies its node binding. Errors are logged and swallowed (matching the
// pre-existing behavior for engine-info updates) rather than propagated, since a malformed or
// partially-processable Hello must not disconnect the session.
func (hub *Hub) handleHello(ctx context.Context, sess *session, env *wire.Envelope) {
	var hello wire.HelloPayload

	jsonErr := json.Unmarshal(env.Payload, &hello)
	if jsonErr != nil {
		return
	}

	hub.updateDockerHealth(ctx, sess, hello.DockerAvailable, hello.DockerError)

	// Kept on the session as well as in the database because the ping loop reads it on every probe
	// and must not go to SQLite to find out whether this peer speaks pong. Order matters: the
	// version must be visible before the session counts as having said hello, or a probe landing
	// between the two stores would read "hello seen, version 0" and skip a v0.7 agent.
	sess.protocolVersion.Store(int64(hello.ProtocolVersion))
	sess.helloSeen.Store(true)

	// What the agent says about itself, not what it omits: an agent that never sends a capability
	// report is unsupported if this says so, and merely not-yet-reported if it does not.
	protocolErr := hub.queries.SetAgentProtocolVersion(ctx, sess.agentID, hello.ProtocolVersion)
	if protocolErr != nil {
		logger.L().Warn("set agent protocol version",
			slog.String("agent_id", sess.agentID),
			slog.String("err", protocolErr.Error()),
		)
	}

	// The name an operator sees, set once from the host's own and never overwritten here: a hello
	// after a rename must not undo a name someone chose. There is no endpoint to choose one yet —
	// the admin CLI that would carry it is out of scope for v0.7 (data-model.md).
	if hello.Hostname != "" {
		nameErr := hub.queries.SetAgentDisplayNameIfEmpty(ctx, sess.agentID, hello.Hostname)
		if nameErr != nil {
			logger.L().Warn("set agent display name",
				slog.String("agent_id", sess.agentID),
				slog.String("err", nameErr.Error()),
			)
		}
	}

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

	bindState, bindNodeID := deriveHelloNodeBindingState(&hello)
	hub.bindAgentNode(ctx, sess, bindState, bindNodeID)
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

	_, parseErr := time.Parse(time.RFC3339, payload.CollectedAt)
	if parseErr != nil {
		return fmt.Errorf(
			"inventory snapshot: collectedAt %q: %w: %w",
			payload.CollectedAt, errInvalidCollectedAt, parseErr,
		)
	}

	// Generation fencing (docs/features/data-model.md "Inventory completeness"): comparable only
	// within this one session (sess.lastGeneration resets to 0 on every reconnect, since session
	// is a fresh struct per connection — see ConnectHandler). A non-increasing generation from the
	// SAME session is a same-session rollback (e.g. a stale, delayed retransmission racing a
	// fresher send) — applying it would let older data overwrite newer inventory and newer
	// inventory_coverage rows with stale ones, so the whole snapshot is dropped rather than
	// partially trusted.
	//
	// Generation 0 is the only value ever exempt, and only while this session has never yet sent a
	// positive one (a pre-2.0 agent that never populates the field stays exempt for its whole
	// session) — once any positive generation has been accepted, every later message (0 included)
	// is fenced normally, so a bug or a compromised agent cannot bypass fencing by simply reporting
	// 0 again. A negative generation is never legitimate and is rejected unconditionally,
	// regardless of session history.
	switch {
	case payload.Generation < 0:
		logger.L().Warn("inventory snapshot: negative generation, rejecting",
			slog.String("agent_id", sess.agentID),
			slog.Int64("generation", payload.Generation),
		)

		return nil
	case sess.lastGeneration > 0 || payload.Generation > 0:
		if payload.Generation <= sess.lastGeneration {
			logger.L().Warn("inventory snapshot: non-increasing generation, ignoring",
				slog.String("agent_id", sess.agentID),
				slog.Int64("generation", payload.Generation),
				slog.Int64("last_generation", sess.lastGeneration),
			)

			return nil
		}
	}

	kinds := make(map[wire.InventoryKind]bool, len(payload.Kinds))
	for _, declaredKind := range payload.Kinds {
		// InventoryKind is string-backed with no database CHECK on inventory_coverage.kind — an
		// unrecognized kind would otherwise let a buggy or compromised agent grow that table
		// without bound by reporting a fresh, never-repeating string on every snapshot. Reject the
		// whole snapshot rather than merely dropping the unrecognized entry, matching how a
		// malformed message is already treated elsewhere in this handler.
		if !declaredKind.Valid() {
			return fmt.Errorf(
				"inventory snapshot: kind %q: %w",
				declaredKind,
				errUnknownInventoryKind,
			)
		}

		kinds[declaredKind] = true
	}

	err = validateClusterWideArraysPresent(env.Payload, kinds)
	if err != nil {
		return err
	}

	if payload.Generation > 0 {
		sess.lastGeneration = payload.Generation
	}

	// Cluster-wide kinds (services/configs/secrets) are gated per-step to the confirmed Swarm
	// leader session — see decideClusterWideAuthorityLocked and clusterWideStep.
	for _, step := range hub.snapshotSteps(&payload, kinds, sess) {
		err = step(ctx, sess.agentID)
		if err != nil {
			return err
		}
	}

	hub.recordInventoryCoverage(ctx, sess, &payload, kinds)

	hub.publishInventoryUpdated()

	return nil
}

// recordInventoryCoverage persists, per kind this snapshot declares, the raw fact that sess's
// agent reported it at this generation — see migration 029 and docs/features/data-model.md
// "Inventory completeness". This records the claim itself, not whether it was cluster-wide
// authoritative (a services/configs/secrets kind from a non-leader or not-yet-confirmed session):
// that distinction belongs to whatever later reads this table alongside the same session/authority
// bookkeeping, not to the write path — recording the raw claim here keeps this step independent of
// clusterWideKindsStep's own decision. Best-effort: a failure here must not undo the inventory
// data the steps above already applied, so it logs and continues rather than returning an error.
func (hub *Hub) recordInventoryCoverage(
	ctx context.Context,
	sess *session,
	payload *wire.InventorySnapshotPayload,
	kinds map[wire.InventoryKind]bool,
) {
	for kind := range kinds {
		// Same resolution the prune/membership gates use — see kindComplete for why a missing
		// entry in a non-nil map is false while a nil map is true.
		complete := kindComplete(payload, kind)

		err := hub.queries.UpsertInventoryCoverage(ctx, &db.UpsertInventoryCoverageParams{
			AgentID:     sess.agentID,
			Kind:        string(kind),
			SessionID:   sess.sessionID,
			Generation:  payload.Generation,
			Complete:    complete,
			CollectedAt: payload.CollectedAt,
		})
		if err != nil {
			logger.L().Warn("record inventory coverage failed",
				slog.String("agent_id", sess.agentID),
				slog.String("kind", string(kind)),
				slog.String("err", err.Error()),
			)
		}
	}
}

// clusterWideArrayKeys maps each cluster-wide InventoryKind to its InventorySnapshotPayload JSON
// field name — see validateClusterWideArraysPresent.
var clusterWideArrayKeys = map[wire.InventoryKind]string{
	wire.KindService: "services",
	wire.KindConfig:  "configs",
	wire.KindSecret:  "secrets",
}

// validateClusterWideArraysPresent rejects a snapshot that declares a cluster-wide kind
// authoritative (kinds[...]) without actually including that kind's array in the raw JSON
// payload. Go's JSON decoding cannot tell an omitted or explicit-null field apart from a
// genuinely empty []: InventorySnapshotPayload.Services (and Configs/Secrets) decode to a nil
// slice either way, and a nil slice applied as an authoritative keep-list prunes — and
// permanently tombstones, see resource_tombstones — every existing row of that kind. A real agent
// never sends this combination (collector.go always includes the array, even empty, for any kind
// it lists in Kinds), so this only ever matters for a malformed or malicious message; rejecting
// the whole snapshot rather than guessing which part to trust is the only safe choice.
func validateClusterWideArraysPresent(rawPayload []byte, kinds map[wire.InventoryKind]bool) error {
	anyDeclared := false

	for kind := range clusterWideArrayKeys {
		if kinds[kind] {
			anyDeclared = true

			break
		}
	}

	if !anyDeclared {
		return nil
	}

	var raw map[string]json.RawMessage

	err := json.Unmarshal(rawPayload, &raw)
	if err != nil {
		return fmt.Errorf("inventory snapshot: re-parse for presence check: %w", err)
	}

	for kind, key := range clusterWideArrayKeys {
		if !kinds[kind] {
			continue
		}

		value, present := raw[key]
		if !present || string(value) == "null" {
			return fmt.Errorf(
				"inventory snapshot: kind %q, field %q: %w",
				kind, key, errClusterWideArrayMissing,
			)
		}
	}

	return nil
}

// handleInventoryDelta applies an incremental inventory.delta message: today agents only ever
// send removals (Upsert is reserved for a future delta-collector path), so this evicts the named
// rows and reports the resource-specific status_changed event alongside inventory.updated.
func (hub *Hub) handleInventoryDelta(ctx context.Context, sess *session, env *wire.Envelope) error {
	var payload wire.InventoryDeltaPayload

	err := json.Unmarshal(env.Payload, &payload)
	if err != nil {
		return fmt.Errorf("unmarshal inventory delta: %w", err)
	}

	for _, item := range payload.Remove {
		switch item.Kind {
		case wire.KindContainer:
			err = hub.queries.DeleteContainerByID(ctx, item.ID)
			if err == nil {
				hub.publishContainerStatusChanged(item.ID, "removed", "")
			}
		case wire.KindNetwork:
			err = hub.queries.DeleteNetworkByID(ctx, item.ID)
		case wire.KindVolume:
			err = hub.queries.DeleteVolumeByNameAndAgent(ctx, &db.DeleteVolumeByNameAndAgentParams{
				VolumeName: item.ID,
				AgentID:    sess.agentID,
			})
		case wire.KindService, wire.KindNode, wire.KindTask, wire.KindConfig, wire.KindSecret:
			// KindService is deliberately not handled here: services are cluster-wide (every
			// manager reports the same ones), so removing one needs the version/tombstone-guarded
			// path (PruneServicesNotIn / ResourceTombstoneBlocks) a delta's unconditional DELETE
			// has no way to participate in -- a delayed snapshot from a different manager could
			// otherwise resurrect it via a plain INSERT once the row is gone. The agent always
			// reports service removal through a full sendServiceUpdate snapshot instead (see
			// collector.go's ServiceEventType handling). The other kinds are simply not sent by
			// the agent's delta path today.
		}

		if err != nil {
			return fmt.Errorf("remove %s %q: %w", item.Kind, item.ID, err)
		}
	}

	if len(payload.Remove) > 0 {
		hub.publishInventoryUpdated()
	}

	return nil
}

// publishInventoryUpdated reports that an inventory collection cycle (snapshot or delta) has
// completed, so browser caches for services/nodes/containers can be invalidated.
func (hub *Hub) publishInventoryUpdated() {
	if hub.bus == nil {
		return
	}

	hub.bus.Publish(eventbus.Event{Type: eventbus.EventInventoryUpdated})
}

// publishContainerStatusChanged mirrors publishServiceUpdateStatus for plain container status
// transitions (running/exited/removed/...), which have no dedicated per-field tracking elsewhere.
func (hub *Hub) publishContainerStatusChanged(containerID, status, previousStatus string) {
	if hub.bus == nil {
		return
	}

	hub.bus.Publish(eventbus.Event{
		Type: eventbus.EventContainerStatusChanged,
		Payload: map[string]string{
			"containerId":            containerID,
			payloadKeyStatus:         status,
			payloadKeyPreviousStatus: previousStatus,
		},
	})
}

// publishServiceStatusChanged reports a service's replica-derived status transition, distinct
// from publishServiceUpdateStatus which tracks the Swarm rollout state machine.
func (hub *Hub) publishServiceStatusChanged(serviceID, name, status, previousStatus string) {
	if hub.bus == nil {
		return
	}

	hub.bus.Publish(eventbus.Event{
		Type: eventbus.EventServiceStatusChanged,
		Payload: map[string]string{
			"serviceId":              serviceID,
			payloadKeyName:           name,
			payloadKeyStatus:         status,
			payloadKeyPreviousStatus: previousStatus,
		},
	})
}

// revokeClusterWideAuthorityIfHeldBy clears cluster-wide authority if sess is the session
// currently holding or accumulating it. Called from a disconnecting session's own teardown
// (becomeOfflineIfCurrent) — sess's pointer identity already stops it from ever presenting a new
// claim once its connection is gone (a reconnect is always a distinct *session, so
// decideClusterWideAuthorityLocked would reset on its first claim regardless), but this makes the
// revocation immediate and explicit rather than merely inert, and keeps clusterAuthorityAgent from
// referencing a session no longer tracked in hub.sessions.
func (hub *Hub) revokeClusterWideAuthorityIfHeldBy(sess *session) {
	hub.clusterAuthorityMu.Lock()
	defer hub.clusterAuthorityMu.Unlock()

	if hub.clusterAuthorityAgent == sess {
		hub.clusterAuthorityAgent = nil
		hub.clusterAuthorityStreak = 0
	}

	// sess's own fence entry (if any) is safe to forget once its connection is gone for good: a
	// dead *session can never present another claim, fenced or not. This is NOT a general
	// amnesty for every other fenced session — see decideClusterWideAuthorityLocked's doc for why
	// a batch release here would reopen the exact race this whole mechanism exists to close (this
	// session disconnecting from the controller says nothing about whether it is still the real
	// Swarm leader out there; a merely-blipped connection must not hand authority back to
	// whichever session it had displaced).
	delete(hub.clusterAuthorityFenced, sess)
}

// decideClusterWideAuthorityLocked implements the cluster-wide authority state machine for one
// manager-only, cluster-wide-kind snapshot (services/configs/secrets) reported by sess with the
// given self-reported isLeader flag — see clusterAuthorityAgent/Streak/Fenced for the rules this
// enforces. Must be called with clusterAuthorityMu held, and the caller must keep holding it for
// as long as it acts on the returned decision (see clusterWideStep): releasing it in between would
// let a concurrent claim from another session invalidate a decision that has already been, or is
// about to be, applied to the database.
func (hub *Hub) decideClusterWideAuthorityLocked(
	sess *session,
	isLeader bool,
) (canUpsert, canPrune bool) {
	if !isLeader {
		// An explicit demotion acknowledgment lifts sess's own fence — this is one of the two
		// ways a fenced session can ever become eligible again (the other is reconnecting; see
		// clusterAuthorityFenced). It is scoped to sess alone: a departure must never release
		// anyone else's fence, since a session's own connection dropping or self-demoting says
		// nothing about whether whoever it had displaced is safe to trust again (see the field
		// doc for the race this would otherwise reopen).
		delete(hub.clusterAuthorityFenced, sess)

		if hub.clusterAuthorityAgent == sess {
			hub.clusterAuthorityAgent = nil
			hub.clusterAuthorityStreak = 0
		}

		return false, false
	}

	if hub.clusterAuthorityFenced[sess] {
		return false, false
	}

	if sess != hub.clusterAuthorityAgent {
		// Displacing a session that was still actively claiming authority fences it PERMANENTLY
		// (until its own explicit demotion or a reconnect — never merely by a competing claimant
		// going away, see the field doc) and forces it to reconnect immediately: closing its
		// connection here, rather than waiting for it to notice on its own, guarantees its next
		// appearance is a genuinely new *session that re-establishes leadership from scratch
		// (the agent's own isSwarmLeader() re-check runs again on that new connection) instead of
		// depending on some other event to ever release it — see clusterAuthorityFenced.
		if hub.clusterAuthorityAgent != nil {
			hub.clusterAuthorityFenced[hub.clusterAuthorityAgent] = true

			if hub.clusterAuthorityAgent.conn != nil {
				_ = hub.clusterAuthorityAgent.conn.CloseNow()
			}
		}

		hub.clusterAuthorityAgent = sess
		hub.clusterAuthorityStreak = 0
	}

	hub.clusterAuthorityStreak++

	return true, hub.clusterAuthorityStreak >= clusterAuthorityConfirmThreshold
}

// applyClusterWideKind upserts (if canUpsert) and prunes (if canPrune && kindPresent) one
// cluster-wide kind, given an authority decision already made by the caller — see
// clusterWideKindsStep, which is the only caller and holds clusterAuthorityMu across all three
// kinds' calls to this. kindPresent mirrors upsertAndPrune's contract for every other kind: it
// gates only pruning, never the upsert — a snapshot that carries items for a kind it didn't
// declare itself authoritative for still upserts them unconditionally (matching
// containers/networks/volumes), it just never prunes on their account.
func applyClusterWideKind[T any](
	ctx context.Context,
	agentID string,
	canUpsert, canPrune, kindPresent bool,
	items []T,
	idFn func(*T) string,
	upsert func(context.Context, string, *T) error,
	prune func(context.Context, []string) error,
	kindName string,
) error {
	applyItems := items
	if !canUpsert {
		applyItems = nil
	}

	ids := make([]string, 0, len(applyItems))

	for idx := range applyItems {
		err := upsert(ctx, agentID, &applyItems[idx])
		if err != nil {
			return err
		}

		ids = append(ids, idFn(&applyItems[idx]))
	}

	if canPrune && kindPresent {
		err := prune(ctx, ids)
		if err != nil {
			return fmt.Errorf("prune %s: %w", kindName, err)
		}
	}

	return nil
}

// clusterWideKindsStep builds the single snapshotStep that applies every cluster-wide kind
// (services, configs, secrets) this envelope carries. Authority is decided exactly ONCE for the
// whole envelope — not once per kind — and clusterAuthorityMu is held across applying that one
// decision to all three kinds, not just across the decision itself. Both of these fix a real bug
// found in an earlier version of this design: deciding (and thus advancing the confirm streak)
// separately per kind meant a single full snapshot carrying all three kinds could reach
// clusterAuthorityConfirmThreshold by its second kind and start pruning within its own first-ever
// message; and releasing the lock between kinds let a genuinely different agent's snapshot
// interleave its own claim mid-envelope, reclaim authority, and have this envelope's later kinds
// prune under credentials that had already been revoked by the time they ran.
//
// knownServiceIDs (pre-allocated by the caller, empty) is filled in-place with the service IDs
// actually persisted after this step — read back from the database, not from payload.Services —
// for the tasks step that follows to scrub FK references against. A non-leader's or a
// not-yet-confirmed candidate's service records are rejected (never upserted), so treating them
// as "known" would let a task referencing one violate the FK and abort the rest of this
// snapshot's processing.
func (hub *Hub) clusterWideKindsStep(
	payload *wire.InventorySnapshotPayload,
	kinds map[wire.InventoryKind]bool,
	sess *session,
	knownServiceIDs map[string]bool,
) snapshotStep {
	// Authority must be decided whenever this envelope carries ANY cluster-wide data, not only
	// when Kinds happens to declare it: a real agent always sets Kinds to match what it
	// populates (collector.go), so Kinds omitting a kind that nonetheless carries records is
	// either a bug or an attempt to bypass leader gating outright — a non-leader could otherwise
	// smuggle service/config/secret upserts simply by never declaring the kind, since the
	// decision would be skipped and canUpsert would default open below. Checking the slices
	// themselves closes that regardless of what Kinds says.
	anyClusterWideKind := kinds[wire.KindService] || kinds[wire.KindConfig] ||
		kinds[wire.KindSecret] ||
		len(payload.Services) > 0 || len(payload.Configs) > 0 || len(payload.Secrets) > 0

	return func(ctx context.Context, agentID string) error {
		return hub.runClusterWideKindsStep(
			ctx,
			agentID,
			payload,
			kinds,
			sess,
			knownServiceIDs,
			anyClusterWideKind,
		)
	}
}

// runClusterWideKindsStep is clusterWideKindsStep's returned snapshotStep body, split out to keep
// clusterWideKindsStep's own cyclomatic complexity down — see its doc for the authority-decision
// and known-service-ID contract this implements.
func (hub *Hub) runClusterWideKindsStep(
	ctx context.Context,
	agentID string,
	payload *wire.InventorySnapshotPayload,
	kinds map[wire.InventoryKind]bool,
	sess *session,
	knownServiceIDs map[string]bool,
	anyClusterWideKind bool,
) error {
	canUpsert, canPrune := true, false

	if anyClusterWideKind {
		hub.clusterAuthorityMu.Lock()
		defer hub.clusterAuthorityMu.Unlock()

		canUpsert, canPrune = hub.decideClusterWideAuthorityLocked(sess, payload.IsLeader)
	}

	err := applyClusterWideKind(
		ctx,
		agentID,
		canUpsert,
		canPrune,
		kinds[wire.KindService] && kindComplete(payload, wire.KindService),
		payload.Services,
		func(rec *wire.ServiceRecord) string { return rec.ServiceID },
		hub.upsertService,
		hub.queries.PruneServicesNotIn,
		"services",
	)
	if err != nil {
		return err
	}

	err = applyClusterWideKind(
		ctx,
		agentID,
		canUpsert,
		canPrune,
		kinds[wire.KindConfig] && kindComplete(payload, wire.KindConfig),
		payload.Configs,
		func(rec *wire.ConfigRecord) string { return rec.ConfigID },
		hub.upsertConfig,
		hub.queries.PruneConfigsNotIn,
		"configs",
	)
	if err != nil {
		return err
	}

	err = applyClusterWideKind(
		ctx,
		agentID,
		canUpsert,
		canPrune,
		kinds[wire.KindSecret] && kindComplete(payload, wire.KindSecret),
		payload.Secrets,
		func(rec *wire.SecretRecord) string { return rec.SecretID },
		hub.upsertSecret,
		hub.queries.PruneSecretsNotIn,
		"secrets",
	)
	if err != nil {
		return err
	}

	err = hub.applyNodeMembershipIfLeaderConfirmed(ctx, canPrune, kinds, payload)
	if err != nil {
		return err
	}

	services, err := hub.queries.ListServices(ctx)
	if err != nil {
		return fmt.Errorf("list services for task FK scrub: %w", err)
	}

	for idx := range services {
		knownServiceIDs[services[idx].ServiceID] = true
	}

	return nil
}

// kindComplete reports whether payload's own report of kind should be trusted to prune or remove
// state (as opposed to merely upsert whatever records it did include) — see
// InventorySnapshotPayload.Completeness, whose contract this implements exactly: "A kind present in
// Kinds but absent (or false) here means the agent attempted to report it but its own collection
// did not fully succeed."
//
// So a missing entry in a map the agent *did* send resolves to false, not true. Only a wholly nil
// map — an agent predating this field, which never reports completeness for anything — defaults to
// true, for backward compatibility. Treating a missing entry in a present map as complete would let
// a malformed or partially-populated map re-enable exactly the destructive prune and
// membership-removal paths this gate exists to suppress.
//
// This is the single resolution used by every consumer, the prune/membership gates and
// recordInventoryCoverage alike: persisting a kind as incomplete coverage while simultaneously
// letting it prune would be the same fact answered two different ways.
func kindComplete(payload *wire.InventorySnapshotPayload, kind wire.InventoryKind) bool {
	if payload.Completeness == nil {
		return true
	}

	return payload.Completeness[kind]
}

// applyNodeMembershipIfLeaderConfirmed marks node membership (removed_at) as a state, under the
// same confirmed-leader gate (canPrune) as services/configs/secrets — never merely per-node
// upserted (that stays unconditional, last-writer-wins, in the node-upsert step above). A worker's
// snapshot always declares KindNode (the base kind every agent advertises) but never
// Service/Config/Secret, so anyClusterWideKind is false for it and canPrune never fires here —
// "workers must not claim node-list authority" per docs/features/data-model.md "Inventory
// completeness" holds without a separate check.
func (hub *Hub) applyNodeMembershipIfLeaderConfirmed(
	ctx context.Context,
	canPrune bool,
	kinds map[wire.InventoryKind]bool,
	payload *wire.InventorySnapshotPayload,
) error {
	if !canPrune || !kinds[wire.KindNode] || !kindComplete(payload, wire.KindNode) {
		return nil
	}

	present := make([]string, 0, len(payload.Nodes))
	for idx := range payload.Nodes {
		present = append(present, payload.Nodes[idx].NodeID)
	}

	err := hub.queries.ApplyNodeMembership(ctx, present, time.Now())
	if err != nil {
		return fmt.Errorf("apply node membership: %w", err)
	}

	return nil
}

type snapshotStep func(ctx context.Context, agentID string) error

// snapshotSteps returns upsert steps in FK-safe order: parent rows must exist
// before referencing rows. tasks.service_id FK requires services before tasks;
// tasks.node_id FK requires nodes before tasks.
//
// sess identifies the reporting connection for the cluster-wide (services/configs/secrets) step —
// see clusterWideKindsStep and decideClusterWideAuthorityLocked; a non-authoritative snapshot's
// items for those three kinds are dropped entirely rather than merely having their prune skipped,
// since Runhold only trusts the confirmed Swarm leader to mutate cluster-wide inventory at all —
// see InventorySnapshotPayload.IsLeader.
func (hub *Hub) snapshotSteps(
	payload *wire.InventorySnapshotPayload,
	kinds map[wire.InventoryKind]bool,
	sess *session,
) []snapshotStep {
	// Populated by the first step below, before the services step upserts anything, and read by
	// the tasks step once it finishes upserting — see captureServiceReplicaSnapshot and
	// publishTaskDrivenServiceReplicaChanges for why a service's replica-count status_changed
	// event can only be correctly detected after this snapshot's own task upserts complete.
	serviceReplicaBefore := make(map[string]*db.Service, len(payload.Services))

	// Populated by the cluster-wide step below (services/configs/secrets) with whichever service
	// IDs actually exist in the database afterward — not merely whichever this payload listed —
	// and read by the tasks step for FK scrubbing. See clusterWideKindsStep's doc for why the
	// distinction matters: a rejected (non-authoritative) service record must not count as known.
	knownServiceIDs := make(map[string]bool, len(payload.Services))

	return []snapshotStep{
		func(ctx context.Context, _ string) error {
			return hub.captureServiceReplicaSnapshot(ctx, payload, serviceReplicaBefore)
		},
		func(ctx context.Context, agentID string) error {
			for idx := range payload.Nodes {
				err := hub.upsertNode(ctx, agentID, &payload.Nodes[idx])
				if err != nil {
					return err
				}
			}

			return nil
		},
		hub.clusterWideKindsStep(payload, kinds, sess, knownServiceIDs),
		func(ctx context.Context, agentID string) error {
			// Checked against every persisted node, not merely this payload's own Nodes list: a
			// node that departed the Swarm node list stays a retained row (removed_at set, never
			// deleted — see docs/features/data-model.md "Inventory completeness" and migration
			// 029), and the tasks.node_id FK only requires the row to exist, not that it's a
			// current member. Membership governs coverage, not existence — scrubbing a
			// departed-but-retained node's ID here would silently lose it from the task even
			// though the FK it exists purely to satisfy is still perfectly satisfiable.
			persistedNodes, err := hub.queries.ListNodes(ctx)
			if err != nil {
				return fmt.Errorf("list nodes for task FK scrub: %w", err)
			}

			knownNodeIDs := make(map[string]bool, len(persistedNodes))
			for idx := range persistedNodes {
				knownNodeIDs[persistedNodes[idx].NodeID] = true
			}

			for idx := range payload.Tasks {
				task := payload.Tasks[idx]

				// A task can reference a service that no longer exists by the time it's collected
				// (Swarm retains a removed service's shutdown tasks briefly, and there's a TOCTOU
				// gap between listing services and tasks). The FK requires the parent row to
				// exist, so scrub dangling references rather than aborting the whole snapshot:
				// losing containers/networks/etc. for one orphan task is worse than recording that
				// task with an unknown parent. Any caller sending Tasks must therefore also send
				// the full current Services alongside them (see collector.go sendTaskUpdate) —
				// otherwise every real reference looks dangling and gets wiped.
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

			return hub.publishTaskDrivenServiceReplicaChanges(ctx, serviceReplicaBefore)
		},
		upsertAndPrune(
			payload.Containers,
			func(rec *wire.ContainerRecord) string { return rec.ContainerID },
			hub.upsertContainer,
			hub.queries.PruneContainersNotIn,
			"containers",
			kinds[wire.KindContainer] && kindComplete(payload, wire.KindContainer),
		),
		upsertAndPrune(
			payload.Networks,
			func(rec *wire.NetworkRecord) string { return rec.NetworkID },
			hub.upsertNetwork,
			hub.queries.PruneNetworksNotIn,
			"networks",
			kinds[wire.KindNetwork] && kindComplete(payload, wire.KindNetwork),
		),
		upsertAndPrune(
			payload.Volumes,
			func(rec *wire.VolumeRecord) string { return rec.VolumeName },
			hub.upsertVolume,
			hub.queries.PruneVolumesNotIn,
			"volumes",
			kinds[wire.KindVolume] && kindComplete(payload, wire.KindVolume),
		),
		func(ctx context.Context, agentID string) error {
			return hub.markMountedVolumesUsed(ctx, agentID, payload)
		},
	}
}

// markMountedVolumesUsed stamps volumes.last_seen_used_at for every named volume this snapshot's
// containers mount — the evidence half of reclaim candidacy (migration 029, internal/consumers).
//
// Last of the snapshot steps on purpose: the volume rows it updates are written by the volumes step
// above, and a stamp aimed at a row that does not exist yet is silently lost. Ordering them this way
// means a volume first reported in the same snapshot as the container mounting it is stamped
// immediately rather than a collection cycle later.
//
// Snapshot-only, not delta: this feeds a threshold measured in days (default 30), so the collector's
// five-minute resync is ample resolution, and doing it per delta would multiply writes for no
// change in any answer. Best-effort per volume — a failed stamp is logged and the rest continue,
// since losing one cycle's "still in use" evidence must not abort applying the inventory itself.
//
// A container's mount is evidence of use whatever its state: a stopped container still holds the
// volume, and removing it out from under one would break it on next start.
func (hub *Hub) markMountedVolumesUsed(
	ctx context.Context,
	agentID string,
	payload *wire.InventorySnapshotPayload,
) error {
	// Controller observation time, deliberately NOT payload.CollectedAt: this feeds the idle half
	// of reclaim candidacy, and a skewed or delayed agent must not be able to backdate a volume it
	// is reporting as mounted right now past the idle threshold. MarkVolumeUsed additionally
	// refuses to move the stored value backwards.
	usedAt := time.Now().UTC().Format(time.RFC3339)

	seen := make(map[string]bool)

	for idx := range payload.Containers {
		for _, mnt := range payload.Containers[idx].Mounts {
			// Only `volume` mounts name a volume; bind and tmpfs mounts have no Name at all.
			if mnt.Name == "" || seen[mnt.Name] {
				continue
			}

			seen[mnt.Name] = true

			err := hub.queries.MarkVolumeUsed(ctx, mnt.Name, agentID, usedAt)
			if err != nil {
				logger.L().Warn("mark volume used failed",
					slog.String("agent_id", agentID),
					slog.String("volume", mnt.Name),
					slog.String("err", err.Error()),
				)
			}
		}
	}

	return nil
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

// marshalRefList marshals one of the v0.6 Phase 2.1 identity-only reference lists
// (wire.ObjectRef / wire.MountRef) to the JSON string its column expects.
//
// A nil list stays SQL NULL, and that distinction is the whole point: an agent predating Phase 2.1
// does not report these fields at all, and its snapshot must not overwrite what a 2.1 agent already
// reported for the same object during a rolling upgrade (the upsert queries COALESCE on exactly
// this). An agent that DOES report them always sends a non-nil slice -- an empty one when nothing
// is attached -- which marshals to "[]" and correctly records "reported, references nothing".
func marshalRefList[T any](refs []T, what string) (sql.NullString, error) {
	if refs == nil {
		return sql.NullString{}, nil
	}

	data, err := json.Marshal(refs)
	if err != nil {
		return sql.NullString{}, fmt.Errorf("marshal %s: %w", what, err)
	}

	return sql.NullString{String: string(data), Valid: true}, nil
}

// serviceRefsJSON holds a ServiceRecord's three sanitized reference lists already marshaled for
// storage -- see marshalServiceRefs.
type serviceRefsJSON struct {
	networks sql.NullString
	configs  sql.NullString
	secrets  sql.NullString
}

// marshalServiceRefs marshals a ServiceRecord's network/config/secret reference lists, grouped into
// one call for the same reason as marshalServiceJSONFields: three separate marshal-and-check pairs
// inline would push upsertService's cyclomatic complexity past the project limit.
func marshalServiceRefs(rec *wire.ServiceRecord) (serviceRefsJSON, error) {
	networks, err := marshalRefList(rec.NetworkRefs, "service network refs")
	if err != nil {
		return serviceRefsJSON{}, err
	}

	configs, err := marshalRefList(rec.ConfigRefs, "service config refs")
	if err != nil {
		return serviceRefsJSON{}, err
	}

	secrets, err := marshalRefList(rec.SecretRefs, "service secret refs")
	if err != nil {
		return serviceRefsJSON{}, err
	}

	return serviceRefsJSON{networks: networks, configs: configs, secrets: secrets}, nil
}

// marshalServiceJSONFields marshals a ServiceRecord's Labels/Ports maps to the JSON strings
// UpsertServiceParams expects, split out of upsertService to keep its cyclomatic complexity down.
func marshalServiceJSONFields(
	rec *wire.ServiceRecord,
) (labelsJSON, portsJSON sql.NullString, err error) {
	if len(rec.Labels) > 0 {
		data, marshalErr := json.Marshal(rec.Labels)
		if marshalErr != nil {
			return sql.NullString{}, sql.NullString{}, fmt.Errorf(
				"marshal service labels: %w",
				marshalErr,
			)
		}

		labelsJSON = sql.NullString{String: string(data), Valid: true}
	}

	if len(rec.Ports) > 0 {
		data, marshalErr := json.Marshal(rec.Ports)
		if marshalErr != nil {
			return sql.NullString{}, sql.NullString{}, fmt.Errorf(
				"marshal service ports: %w",
				marshalErr,
			)
		}

		portsJSON = sql.NullString{String: string(data), Valid: true}
	}

	return labelsJSON, portsJSON, nil
}

func (hub *Hub) upsertService(ctx context.Context, agentID string, rec *wire.ServiceRecord) error {
	labelsJSON, portsJSON, err := marshalServiceJSONFields(rec)
	if err != nil {
		return err
	}

	refs, err := marshalServiceRefs(rec)
	if err != nil {
		return err
	}

	collectedAt := rec.CollectedAt
	if collectedAt == "" {
		collectedAt = time.Now().UTC().Format(time.RFC3339)
	}

	// Every manager-role agent independently collects and reports this same cluster-wide service,
	// so the read-modify-write below (previous state → upsert → transition insert) must be atomic
	// across agents, not just within one: two managers' snapshots processed without this could
	// both read the same previousUpdateState and both insert a transition, or interleave their
	// upsert/transition writes into an inconsistent pair. A real DB transaction is required for
	// crash/error atomicity between the two writes (see recordServiceUpdateTransition); it also
	// closes the cross-agent race because SQLite is configured single-connection (db.Open), so
	// holding this transaction blocks any concurrent agent's snapshot processing until it commits.
	svcTx, qtx, err := hub.queries.BeginTx(ctx)
	if err != nil {
		return fmt.Errorf("begin service upsert transaction %q: %w", rec.ServiceID, err)
	}
	defer func() { _ = svcTx.Rollback() }() // no-op once Commit has succeeded

	blocked, err := serviceTombstoneBlocks(ctx, qtx, rec.ServiceID)
	if err != nil {
		return err
	}

	if blocked {
		err = svcTx.Commit()
		if err != nil {
			return fmt.Errorf("commit tombstoned service upsert %q: %w", rec.ServiceID, err)
		}

		return nil
	}

	previousUpdateState, found, err := previousServiceState(ctx, qtx, rec.ServiceID)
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
		Version:     rec.Version,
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
		NetworkRefsJSON: refs.networks,
		ConfigRefsJSON:  refs.configs,
		SecretRefsJSON:  refs.secrets,
	}

	rowsAffected, err := qtx.UpsertServiceRows(ctx, params)
	if err != nil {
		return fmt.Errorf("upsert service %q: %w", rec.ServiceID, err)
	}

	if rowsAffected == 0 {
		// The query's collected_at guard skipped the update: rec is a stale, out-of-order
		// snapshot from a manager whose write raced a fresher one another manager already
		// committed (services are cluster-wide — every manager reports the same ones). The row
		// is untouched, so treating rec's (stale) state as a real transition or replica-count
		// change would be wrong — commit the no-op and stop here.
		err = svcTx.Commit()
		if err != nil {
			return fmt.Errorf("commit stale service upsert %q: %w", rec.ServiceID, err)
		}

		return nil
	}

	transitioned, err := recordServiceUpdateTransition(ctx, qtx, rec, previousUpdateState, found)
	if err != nil {
		return err
	}

	err = svcTx.Commit()
	if err != nil {
		return fmt.Errorf("commit service upsert %q: %w", rec.ServiceID, err)
	}

	// Published only after Commit succeeds — publishing off the pre-commit read would report a
	// transition that a subsequent rollback (e.g. the commit itself failing) never persisted.
	// Replica-count status_changed events are NOT published here: replicas_running is derived
	// live from the tasks table at read time (see GetServiceByID/ListServices), and this
	// snapshot's task upserts (snapshotSteps, after this step) haven't run yet, so any
	// comparison here would race the very data it's trying to observe. See
	// publishTaskDrivenServiceReplicaChanges for the snapshot-wide comparison that replaces it.
	if transitioned {
		hub.publishServiceUpdateStatus(rec, previousUpdateState)
	}

	return nil
}

// serviceTombstoneBlocks reports whether rec must be rejected because a delayed write from a
// since-superseded source still lists a service that was already, permanently deleted
// (services.sql's prune step tombstones what it removes — see migration 027). Must run inside
// the same transaction as the upsert it gates, so the check can't race a concurrent prune/upsert
// for the same service_id.
func serviceTombstoneBlocks(
	ctx context.Context,
	qtx *db.Queries,
	serviceID string,
) (bool, error) {
	blocked, err := qtx.ResourceTombstoneBlocks(ctx, "service", serviceID)
	if err != nil {
		return false, fmt.Errorf("check service tombstone %q: %w", serviceID, err)
	}

	return blocked, nil
}

// previousServiceState returns the previously collected update state for a service, or
// found=false if the service is new — mirrors containerStatus. Takes qrs explicitly (rather
// than a hub.queries field) so upsertService can bind it to the transaction that also performs
// the upsert and transition insert — see upsertService. Does not return replicas_running: that
// is derived live from the tasks table at read time (see GetServiceByID), so a snapshot's
// replica-count status_changed detection is done separately, after this snapshot's task upserts
// complete — see publishTaskDrivenServiceReplicaChanges.
func previousServiceState(
	ctx context.Context,
	qrs *db.Queries,
	serviceID string,
) (updateState string, found bool, err error) {
	svc, err := qrs.GetServiceByID(ctx, serviceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}

		return "", false, fmt.Errorf("get service %q: %w", serviceID, err)
	}

	return svc.UpdateState.String, true, nil
}

// captureServiceReplicaSnapshot records each service's current, live (task-derived)
// replicas_running before this snapshot's task upserts run, keyed by service_id — see
// publishTaskDrivenServiceReplicaChanges for why. No-op when the payload carries no tasks
// (nothing will change), so a task-less service-only or container-only snapshot doesn't pay for
// a GetServiceByID round trip per service for no reason.
func (hub *Hub) captureServiceReplicaSnapshot(
	ctx context.Context,
	payload *wire.InventorySnapshotPayload,
	before map[string]*db.Service,
) error {
	if len(payload.Tasks) == 0 {
		return nil
	}

	for idx := range payload.Services {
		serviceID := payload.Services[idx].ServiceID

		svc, err := hub.queries.GetServiceByID(ctx, serviceID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}

			return fmt.Errorf("get service %q for replica snapshot: %w", serviceID, err)
		}

		before[serviceID] = svc
	}

	return nil
}

// publishTaskDrivenServiceReplicaChanges compares each service's live (task-derived)
// replicas_running against the pre-task-upsert snapshot captureServiceReplicaSnapshot took, and
// publishes status_changed for any that differ. This is the only reliable point to detect a
// replica-count change caused by tasks transitioning within the same snapshot as their owning
// service: the services step runs before this one (snapshotSteps), so a task going e.g. running
// -> failed in this same payload isn't reflected in replicas_running (derived live from the
// tasks table, not the stale value the agent's own Docker service-status aggregate reported)
// until this tasks step's own upserts commit.
func (hub *Hub) publishTaskDrivenServiceReplicaChanges(
	ctx context.Context,
	before map[string]*db.Service,
) error {
	for serviceID, beforeSvc := range before {
		afterSvc, err := hub.queries.GetServiceByID(ctx, serviceID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue // pruned within this same snapshot cycle; nothing to publish
			}

			return fmt.Errorf("get service %q for replica comparison: %w", serviceID, err)
		}

		if beforeSvc.ReplicasRunning.Int64 == afterSvc.ReplicasRunning.Int64 {
			continue
		}

		hub.publishServiceStatusChanged(
			serviceID,
			afterSvc.Name,
			strconv.FormatInt(
				afterSvc.ReplicasRunning.Int64,
				10,
			)+"/"+strconv.FormatInt(
				afterSvc.ReplicasDesired.Int64,
				10,
			),
			strconv.FormatInt(
				beforeSvc.ReplicasRunning.Int64,
				10,
			)+"/"+strconv.FormatInt(
				beforeSvc.ReplicasDesired.Int64,
				10,
			),
		)
	}

	return nil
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
			payloadKeyName:  rec.Name,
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
		Version:      rec.Version,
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

	networksJSON, err := marshalRefList(rec.Networks, "container networks")
	if err != nil {
		return err
	}

	mountsJSON, err := marshalRefList(rec.Mounts, "container mounts")
	if err != nil {
		return err
	}

	reportsEvidence := rec.ReportsConsumerEvidence()

	previous, err := hub.previousContainer(ctx, rec.ContainerID)
	if err != nil {
		return err
	}

	previousStatus := previous.Status
	health, restarts := containerState(rec, previous)

	params := &db.UpsertContainerParams{
		ContainerID:    rec.ContainerID,
		AgentID:        sql.NullString{String: agentID, Valid: true},
		NodeID:         sql.NullString{String: rec.NodeID, Valid: rec.NodeID != ""},
		Name:           rec.Name,
		ImageRef:       rec.ImageRef,
		ImageID:        sql.NullString{String: rec.ImageID, Valid: rec.ImageID != ""},
		ImageDigest:    sql.NullString{String: rec.ImageDigest, Valid: rec.ImageDigest != ""},
		Status:         rec.Status,
		HealthStatus:   health,
		RestartCount:   restarts,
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
		NetworksJSON:   networksJSON,
		MountsJSON:     mountsJSON,
		// Valid is keyed on whether the agent reports the evidence block at all, NOT on whether it
		// found a platform. An agent that reports the block and found none writes the empty string
		// — a non-NULL value, so the COALESCE in queries/containers.sql overwrites, clearing a
		// platform that has genuinely become unknown (a recreated container on a daemon that no
		// longer populates the manifest descriptor). Keying on the value instead would send NULL
		// for that case, which the same COALESCE reads as "not reported" and preserves the stale
		// platform forever. See wire.ContainerRecord.ReportsConsumerEvidence.
		PlatformOS:   sql.NullString{String: rec.PlatformOS, Valid: reportsEvidence},
		PlatformArch: sql.NullString{String: rec.PlatformArch, Valid: reportsEvidence},
	}

	err = hub.queries.UpsertContainer(ctx, params)
	if err != nil {
		return fmt.Errorf("upsert container %q: %w", rec.ContainerID, err)
	}

	if previousStatus != "" && previousStatus != rec.Status {
		hub.publishContainerStatusChanged(rec.ContainerID, rec.Status, previousStatus)
	}

	return nil
}

// recordServiceUpdateTransition persists a service_update_transitions row when rec's UpdateState
// is a genuine transition, returning whether it did so the caller can publish
// service.update_status_changed only once its transaction has actually committed (see
// upsertService — publishing off an uncommitted read would report a transition a subsequent
// rollback never persisted). Fire on every change for a service already on record (found=true).
// For a service seen for the first time (found=false, e.g. a genuinely new service, or one this
// controller has never persisted a row for), also fire if it's *already* in a notable state —
// otherwise a service first observed mid-rollout (updating/paused/rollback_*) never produces the
// required notification, live transition, or timeline "service update started" milestone at all.
// Takes qrs explicitly so it binds to the same transaction as the upsert it derives
// previousUpdateState from — see upsertService.
func recordServiceUpdateTransition(
	ctx context.Context,
	qrs *db.Queries,
	rec *wire.ServiceRecord,
	previousUpdateState string,
	found bool,
) (bool, error) {
	notableFirstSeen := !found &&
		(rec.UpdateState == swarmUpdateStatePaused ||
			rec.UpdateState == swarmUpdateStateUpdating ||
			strings.HasPrefix(rec.UpdateState, swarmUpdateStateRollbackPrefix))

	if previousUpdateState == rec.UpdateState || (!found && !notableFirstSeen) {
		return false, nil
	}

	// Persisted regardless of hub.bus: the services table only ever holds the *current* state,
	// so without this row the intermediate states of a rollout that pauses or rolls back
	// (paused, rollback_started, rollback_paused) are gone the moment the next snapshot
	// overwrites them — the forensics panel and timeline's swarm lane need the full sequence,
	// not just start+current.
	err := qrs.InsertServiceUpdateTransition(ctx, &db.InsertServiceUpdateTransitionParams{
		ServiceID:     rec.ServiceID,
		State:         rec.UpdateState,
		PreviousState: previousUpdateState,
		Message:       rec.UpdateMessage,
		OccurredAt:    time.Now().UTC(),
	})
	if err != nil {
		return false, fmt.Errorf("insert service update transition %q: %w", rec.ServiceID, err)
	}

	return true, nil
}

// containerFacts is what the previous snapshot of a container still says about it: the status a
// transition is measured against, and the two inspect-only fields a snapshot that could not read
// them must not overwrite.
type containerFacts struct {
	Status       string
	HealthStatus sql.NullString
	RestartCount int64
}

// previousContainer returns the previously collected facts for a container, all zero if the
// container is new — mirrors serviceUpdateState.
func (hub *Hub) previousContainer(ctx context.Context, containerID string) (containerFacts, error) {
	cont, err := hub.queries.GetContainerByID(ctx, containerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return containerFacts{}, nil
		}

		return containerFacts{}, fmt.Errorf("get container %q: %w", containerID, err)
	}

	return containerFacts{
		Status:       cont.Status,
		HealthStatus: cont.HealthStatus,
		RestartCount: cont.RestartCount,
	}, nil
}

// containerState picks the health verdict and restart count to store for this snapshot.
//
// Both come from a per-container inspect that can fail on its own, and both have a zero value that
// is also a real reading — no healthcheck configured, and never restarted — so a snapshot that did
// not manage the inspect carries no reading at all rather than a zero one. Storing the zero would
// do real damage in both columns: restart_count is compared against its own previous value to
// stamp restart_count_changed_at, so a 0 written over a 7 makes the next successful reading look
// like a restart that never happened, and a blanked health_status flaps a genuinely unhealthy
// container's danger row off and back. Keeping what is already stored says the same thing the
// snapshot does — nothing new was learned about these two fields.
//
// A pre-2.2 agent never populated either field, so its silence lands here too.
func containerState(
	rec *wire.ContainerRecord,
	previous containerFacts,
) (health sql.NullString, restartCount int64) {
	if !rec.StateKnown {
		return previous.HealthStatus, previous.RestartCount
	}

	return sql.NullString{String: rec.HealthStatus, Valid: rec.HealthStatus != ""}, rec.RestartCount
}

// upsertNode's agentID parameter is unused (see the boundAgentID lookup below for why) but kept to
// match the shared upsert func(context.Context, string, *T) error shape every other upsert* method
// in this file implements — see snapshotSteps.
func (hub *Hub) upsertNode(ctx context.Context, _ string, nodeRec *wire.NodeRecord) error {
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

	collectedAt := nodeRec.CollectedAt
	if collectedAt == "" {
		collectedAt = now
	}

	// nodes.agent_id is not set from here at all: it comes from the agent_node_bindings mapping,
	// derived inside the upsert statement itself (see queries/nodes.sql's UpsertNode). Every
	// manager-role agent independently lists the whole cluster's nodes, so stamping the reporter's
	// own ID would make the controller unable to tell a Swarm node apart from the agent actually
	// running on it — see docs/features/data-model.md "Inventory completeness" and
	// node_binding.go. Reading the binding here and passing it in would be equally wrong for a
	// different reason: a concurrent ApplyAgentNodeBinding handoff committing between that read
	// and this write would then be silently reverted to the previous owner.
	params := &db.UpsertNodeParams{
		NodeID:       nodeRec.NodeID,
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
		CollectedAt:   collectedAt,
		Version:       nodeRec.Version,
	}

	rowsAffected, err := hub.queries.UpsertNodeRows(ctx, params)
	if err != nil {
		return fmt.Errorf("upsert node %q: %w", nodeRec.NodeID, err)
	}

	// The query's collected_at guard skipped the update: this is a stale, out-of-order write
	// from a manager whose snapshot was collected before a fresher one already landed. Publish
	// nothing — the persisted state already reflects the newer snapshot.
	if rowsAffected == 0 {
		return nil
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
			"nodeId": nodeID, payloadKeyStatus: status, payloadKeyPreviousStatus: previousStatus,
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

	// Same tombstone guard as the cluster-wide kinds, and for the same reason: a swarm-scope
	// overlay network is reported identically by every node, so a snapshot collected before a
	// removal — but delivered after it — would otherwise INSERT the network straight back.
	netTx, qtx, err := hub.queries.BeginTx(ctx)
	if err != nil {
		return fmt.Errorf("begin network upsert transaction %q: %w", rec.NetworkID, err)
	}

	defer func() { _ = netTx.Rollback() }() // no-op once Commit has succeeded

	blocked, err := qtx.ResourceTombstoneBlocks(ctx, "network", rec.NetworkID)
	if err != nil {
		return fmt.Errorf("check network tombstone %q: %w", rec.NetworkID, err)
	}

	if blocked {
		return netTx.Commit() //nolint:wrapcheck // nothing was written; the commit closes the read
	}

	err = qtx.UpsertNetwork(ctx, &db.UpsertNetworkParams{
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

	err = netTx.Commit()
	if err != nil {
		return fmt.Errorf("commit network upsert %q: %w", rec.NetworkID, err)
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
		// Only ever applied on insert -- the query COALESCEs it against the stored value, so this
		// is "when Runhold first saw the volume", not "when it was last reported". See migration
		// 029: reclaim-candidacy needs the age of the observation, not of the report.
		//
		// Controller receipt time, deliberately NOT rec.CollectedAt: the agent's clock is not
		// trusted for this. A skewed or long-delayed agent could otherwise backdate a volume the
		// controller is seeing for the very first time past the reclaim threshold, defeating the
		// observation-age gate the column exists to provide.
		FirstSeenAt: sql.NullString{
			String: time.Now().UTC().Format(time.RFC3339),
			Valid:  true,
		},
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

	// See upsertService's tombstone check for why this must run in the same transaction as the
	// upsert it gates.
	cfgTx, qtx, err := hub.queries.BeginTx(ctx)
	if err != nil {
		return fmt.Errorf("begin config upsert transaction %q: %w", rec.ConfigID, err)
	}
	defer func() { _ = cfgTx.Rollback() }() // no-op once Commit has succeeded

	blocked, err := qtx.ResourceTombstoneBlocks(ctx, "config", rec.ConfigID)
	if err != nil {
		return fmt.Errorf("check config tombstone %q: %w", rec.ConfigID, err)
	}

	if !blocked {
		err = qtx.UpsertConfig(ctx, &db.UpsertConfigParams{
			ConfigID:    rec.ConfigID,
			AgentID:     sql.NullString{String: agentID, Valid: true},
			Name:        rec.Name,
			Labels:      labelsJSON,
			CreatedAt:   sql.NullString{String: rec.CreatedAt, Valid: rec.CreatedAt != ""},
			UpdatedAt:   sql.NullString{String: rec.UpdatedAt, Valid: rec.UpdatedAt != ""},
			CollectedAt: collectedAt,
			Version:     rec.Version,
		})
		if err != nil {
			return fmt.Errorf("upsert config %q: %w", rec.ConfigID, err)
		}
	}

	err = cfgTx.Commit()
	if err != nil {
		return fmt.Errorf("commit config upsert %q: %w", rec.ConfigID, err)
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

	// See upsertService's tombstone check for why this must run in the same transaction as the
	// upsert it gates.
	secTx, qtx, err := hub.queries.BeginTx(ctx)
	if err != nil {
		return fmt.Errorf("begin secret upsert transaction %q: %w", rec.SecretID, err)
	}
	defer func() { _ = secTx.Rollback() }() // no-op once Commit has succeeded

	blocked, err := qtx.ResourceTombstoneBlocks(ctx, "secret", rec.SecretID)
	if err != nil {
		return fmt.Errorf("check secret tombstone %q: %w", rec.SecretID, err)
	}

	if !blocked {
		err = qtx.UpsertSecret(ctx, &db.UpsertSecretParams{
			SecretID:    rec.SecretID,
			AgentID:     sql.NullString{String: agentID, Valid: true},
			Name:        rec.Name,
			Labels:      labelsJSON,
			CreatedAt:   sql.NullString{String: rec.CreatedAt, Valid: rec.CreatedAt != ""},
			UpdatedAt:   sql.NullString{String: rec.UpdatedAt, Valid: rec.UpdatedAt != ""},
			CollectedAt: collectedAt,
			Version:     rec.Version,
		})
		if err != nil {
			return fmt.Errorf("upsert secret %q: %w", rec.SecretID, err)
		}
	}

	err = secTx.Commit()
	if err != nil {
		return fmt.Errorf("commit secret upsert %q: %w", rec.SecretID, err)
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
