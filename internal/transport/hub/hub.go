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
	"errors"
	"sync"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/inventorystore"
)

const (
	sessionSendBufSize = 64 // per-agent outbound message buffer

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
	// errSessionRevoked is returned by handleMessage when the session's agent has had its
	// credential withdrawn — see RevokeAgent and session.revoked.
	errSessionRevoked = errors.New("session revoked")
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
	store        *inventorystore.Store // writes the inventory records snapshots carry
	bus          *eventbus.Bus         // may be nil; publishes inventory, log, and status events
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
	pending   map[string]*PendingEntry
	// beforeEnqueue runs inside RegisterAndSend between registering the entry and enqueueing its
	// frame, with the hub lock held. A test seam, nil in production.
	beforeEnqueue func()
	streamsMu     sync.RWMutex
	streams       map[string]*streamEntry // streamID → routing entry for active log streams
	// streamClock reads the time stream leases are measured against; nil means time.Now. A field so
	// a test can age a lease without waiting for it.
	streamClock func() time.Time
	termMu      sync.RWMutex
	termSinks   map[string]*terminalSink // sessionID → routing entry for active terminal sessions

	// pingInterval and pingTimeout drive each session's liveness probe (see pingLoop). Set once at
	// construction and never mutated afterwards, so the per-session goroutines read them without
	// synchronization.
	pingInterval time.Duration
	pingTimeout  time.Duration

	// clusterAuthorityMu guards clusterAuthorityAgent/Streak below AND is held for the full
	// decide-then-apply span of every cluster-wide (services/configs/secrets, swarm-network prune)
	// snapshot step — see decideClusterWideAuthorityLocked and clusterWideKindsStep. Swarm's own raft leader (docker's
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

// Option customizes a Hub at construction.
type Option func(*Hub)

// WithStreamClock sets the clock stream leases are measured against, so a test can age a lease
// instead of waiting AgentStreamLease out. A nil clock keeps time.Now.
func WithStreamClock(clock func() time.Time) Option {
	return func(hub *Hub) {
		hub.streamClock = clock
	}
}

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
		store:                  inventorystore.New(queries),
		bus:                    bus,
		sessions:               make(map[string]*session),
		conns:                  make(map[*session]struct{}),
		writeLocks:             make(map[string]*sync.Mutex),
		pending:                make(map[string]*PendingEntry),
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
