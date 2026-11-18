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
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/auth/agenttoken"
	"github.com/leinardi/runhold/internal/auth/bearer"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/metrics"
	"github.com/leinardi/runhold/internal/transport/wire"
)

type session struct {
	agentID string
	// sessionID is the controller-assigned identity of this one WebSocket connection — never an
	// agent-generated epoch, which cannot be ordered against a reconnect. Used to fence
	// agent_node_bindings claims and InventorySnapshotPayload.Generation comparisons to this one
	// session; a reconnect gets a fresh sessionID and starts both over. See node_binding.go and
	// docs/features/data-model.md "Inventory completeness".
	sessionID string
	// tokenHash is the agent's stored credential hash as it read at authentication time. Kept so
	// registration can re-check, under the per-agent write lock, that the credential this socket
	// was accepted on is still the agent's current one: a revoke (sentinel hash) or a re-enrollment
	// (fresh hash) that commits between the handshake and becomeOnline must not end with the old
	// connection registered as the live session. Never the token itself — a hash the database
	// already holds, compared for equality.
	tokenHash        string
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
	// lastCapability, lastTelemetry and lastBinding are what this session last wrote for the three
	// facts every heartbeat repeats, so an unchanged repeat costs no write. Read/written only from
	// the read loop, like lastGeneration. Each is set only after its write succeeded, so it always
	// equals what is persisted, and a fresh session starts with none of them, so a reconnect writes
	// all three once. lastCapability is the sanitized report as marshaled; lastTelemetry the
	// complete upsert row, collected_at included -- the agent's timestamp is when the sample was
	// read, not an identity for it, so it alone cannot say the row is unchanged.
	lastCapability []byte
	lastTelemetry  *db.UpsertAgentTelemetryParams
	lastBinding    appliedBinding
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
	// revoked marks a session whose agent's credential has been withdrawn. Set by RevokeAgent
	// while it holds the agent's write lock, and checked under that same lock before anything this
	// session says is acted on — so a message that was already blocked on the lock when the
	// revocation committed observes it and is dropped rather than writing after the fact. Atomic
	// because the setter is the revoking request's goroutine and the readers are the session's own
	// read loop.
	revoked atomic.Bool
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

	// A revoked agent never authenticates. The sentinel hash revocation writes cannot verify
	// either; checking revoked_at as well means the refusal does not rest on that alone.
	if agentRec.RevokedAt.Valid || !agenttoken.Verify(rawToken, agentRec.TokenHash) {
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
		tokenHash: agentRec.TokenHash,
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

// currentSession returns the agent's current session, or nil when it is not connected. Read
// under hub.mu before taking a registry lock so the two locks are never nested.
func (hub *Hub) currentSession(agentID string) *session {
	hub.mu.RLock()
	defer hub.mu.RUnlock()

	return hub.sessions[agentID]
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

// becomeOnline installs sess as the agent's current session and marks the agent online, all
// under the agent's write lock — see agentWriteLock and becomeOfflineIfCurrent for why the two
// must never run concurrently for the same agent. If a previous session for the same agent is
// still on record (a reconnect that raced its own teardown), its socket is force-closed so its
// read loop exits and stops ingesting — without this, the superseded connection stays live and
// can keep writing inventory/state to the DB concurrently with the new session, corrupting state
// or duplicating timeline events.
//
// It reports whether the session was registered. The credential is re-read here, under the lock,
// because authentication happened before it: a revocation that commits in that window holds the
// same lock (see RevokeAgent), so by the time it is released the row either still carries the hash
// this socket authenticated against or it does not, and a session that authenticated on a
// withdrawn credential must never become the agent's live session.
func (hub *Hub) becomeOnline(ctx context.Context, sess *session) bool {
	log := logger.L().With(slog.String("agent_id", sess.agentID))

	lock := hub.agentWriteLock(sess.agentID)
	lock.Lock()
	defer lock.Unlock()

	if !hub.credentialStillValid(ctx, sess) {
		return false
	}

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

	return true
}

// credentialStillValid reports whether the credential sess authenticated on is still the agent's
// current one. Callers must hold the agent's write lock: that is what makes the answer good for
// the span in which the caller acts on it.
//
// A read failure answers "no". The alternative is registering a session whose standing could not
// be established, and an agent whose row cannot be read has nothing useful to report anyway —
// every handler this session would run needs the same database.
func (hub *Hub) credentialStillValid(ctx context.Context, sess *session) bool {
	log := logger.L().With(slog.String("agent_id", sess.agentID))

	current, err := hub.queries.GetAgentByID(ctx, sess.agentID)
	if err != nil {
		log.Warn("re-read agent credential", slog.String("err", err.Error()))

		return false
	}

	if current.RevokedAt.Valid {
		log.Info("refusing a session for a revoked agent")

		return false
	}

	// Compared by equality rather than re-verified: a bcrypt verification proves the presented
	// token matches this hash, and the token is not kept. What has to be ruled out here is the row
	// having moved on — a re-enrollment issuing a new hash for the same agent_id — and that is
	// exactly what an inequality says.
	if current.TokenHash != sess.tokenHash {
		log.Info("refusing a session whose credential has been replaced")

		return false
	}

	return true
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

	// Refused registration means this socket never became the agent's session: there is nothing to
	// tear down, nothing to mark offline, and nothing it says may be read. The caller closes the
	// connection when this returns.
	if !hub.becomeOnline(ctx, sess) {
		return
	}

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

		// After done has closed (the deferred close below runs first), so a send that races this
		// sweep fails its enqueue instead of registering an entry the sweep has already passed.
		// Each action this session carried was sent and never answered, so its waiter learns at
		// once that the agent went away rather than waiting out its budget.
		hub.finishSessionEntries(sess)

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

		// Revocation commits under this same lock and sets the flag before releasing it, so a
		// message that was already waiting here when an admin revoked the agent sees it and is
		// dropped — including an action result the controller is still waiting on. Checked
		// separately from currency because a revoked session is not superseded by anything: no
		// replacement exists, and none can be opened.
		if sess.revoked.Load() {
			writeLock.Unlock()
			log.Info("dropping message from a revoked session",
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
	// The fence, restated where the writes actually are: callers hold the agent's write lock, and
	// the flag is set under it, so nothing a revoked agent sent can reach a state write or be
	// accepted as an action result from here on. In the live path a revoked session has also been
	// evicted, so runSession usually turns such a message away as superseded before reaching here
	// (see tearDownRevokedSession); this check is what makes the guarantee a property of the
	// handler rather than of that eviction.
	if sess.revoked.Load() {
		return errSessionRevoked
	}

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

		hub.completePending(sess, env.ID, result)
	case wire.TypeLogsChunk:
		hub.handleLogsChunk(sess, env.Payload)
	case wire.TypeLogsEnd:
		hub.handleLogsEnd(sess, env.Payload)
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
	token, ok := bearer.Token(authorization)
	if !ok {
		return "", "", errMissingBearerPrefix
	}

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
