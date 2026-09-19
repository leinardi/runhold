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

// Package wsticket issues and redeems the short-lived, single-use tickets that authenticate a
// browser WebSocket upgrade.
//
// A browser cannot set an Authorization header on a WebSocket handshake, so the credential has to
// travel in the URL. A long-lived credential must never do that — URLs end up in proxy access logs
// and browser history — so the client first trades its normal credential for a ticket over an
// ordinary authenticated request, then presents the ticket once in the upgrade URL. A ticket is
// still a secret in a URL until it is consumed, which is why it lives seconds, works once, works
// only for the route and target it was issued for, and is stored only as a hash.
//
// Tickets are held in memory only: a controller restart invalidates every outstanding one, which
// costs a client one extra ticket request on reconnect.
package wsticket

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"sync"
	"time"

	"github.com/leinardi/runhold/internal/auth/identity"
)

// Route names the WebSocket endpoint a ticket may open.
type Route string

const (
	// RouteEvents is GET /api/stream/events.
	RouteEvents Route = "events"
	// RouteTerminal is GET /api/stream/terminal.
	RouteTerminal Route = "terminal"
)

// Defaults for New. The TTL only has to cover the gap between the ticket response and the upgrade
// request the same client sends next; the bounds are far above what one console needs and exist
// so the store itself cannot be grown without limit.
const (
	DefaultTTL            = 30 * time.Second
	DefaultMaxOutstanding = 4096
	DefaultMaxPerIdentity = 32
)

// secretBytes is the ticket's entropy: 256 bits from crypto/rand.
const secretBytes = 32

var (
	// ErrInvalidTarget is returned by Issue for a target that names no route or, for the
	// terminal, not exactly one of container and session.
	ErrInvalidTarget = errors.New("wsticket: invalid target")
	// ErrTooManyOutstanding is returned by Issue when the global or per-identity bound on
	// unconsumed tickets is reached.
	ErrTooManyOutstanding = errors.New("wsticket: too many outstanding tickets")
	// ErrInvalidTicket is returned by Consume for a ticket that is unknown, already used,
	// expired, or issued for a different route or target. The cases are deliberately not told
	// apart to the caller.
	ErrInvalidTicket = errors.New("wsticket: invalid ticket")
)

// Target is what a ticket is bound to: the route, and for the terminal the one container it may
// start a session in or the one session it may attach to.
type Target struct {
	Route       Route
	ContainerID string
	SessionID   string
}

// Validate reports whether the target is one a ticket can be issued for.
func (t Target) Validate() error {
	switch t.Route {
	case RouteEvents:
		if t.ContainerID != "" || t.SessionID != "" {
			return ErrInvalidTarget
		}

		return nil
	case RouteTerminal:
		if (t.ContainerID == "") == (t.SessionID == "") {
			return ErrInvalidTarget
		}

		return nil
	default:
		return ErrInvalidTarget
	}
}

// Option configures a Store.
type Option func(*Store)

// WithClock replaces time.Now, for tests.
func WithClock(now func() time.Time) Option {
	return func(s *Store) { s.now = now }
}

// WithTTL sets how long an issued ticket stays redeemable.
func WithTTL(ttl time.Duration) Option {
	return func(s *Store) { s.ttl = ttl }
}

// WithBounds sets the global and per-identity caps on outstanding tickets.
func WithBounds(maxOutstanding, maxPerIdentity int) Option {
	return func(s *Store) {
		s.maxOutstanding = maxOutstanding
		s.maxPerIdentity = maxPerIdentity
	}
}

type ticketHash [sha256.Size]byte

type entry struct {
	ident     identity.Identity
	target    Target
	expiresAt time.Time
}

// Store holds outstanding tickets. It is safe for concurrent use.
type Store struct {
	now            func() time.Time
	ttl            time.Duration
	maxOutstanding int
	maxPerIdentity int

	mu          sync.Mutex
	entries     map[ticketHash]entry
	perIdentity map[string]int
}

// New returns an empty Store.
func New(opts ...Option) *Store {
	store := &Store{
		now:            time.Now,
		ttl:            DefaultTTL,
		maxOutstanding: DefaultMaxOutstanding,
		maxPerIdentity: DefaultMaxPerIdentity,
		entries:        make(map[ticketHash]entry),
		perIdentity:    make(map[string]int),
	}

	for _, opt := range opts {
		opt(store)
	}

	return store
}

// Issue returns a new ticket for ident, redeemable once for target until expiresAt.
//
// Every Issue first sweeps all expired tickets. That is the store's only sweep, and it is enough:
// the store grows only through Issue, so sweeping there keeps it at the live tickets plus whatever
// expired since the last issue, never above the global bound, and only live tickets count against
// the bounds. An idle store keeps its last few expired hashes until the next Issue, which costs a
// few bytes and exposes nothing — Consume rejects an expired entry and deletes it.
func (s *Store) Issue(ident identity.Identity, target Target) (string, time.Time, error) {
	err := target.Validate()
	if err != nil {
		return "", time.Time{}, err
	}

	raw := make([]byte, secretBytes)

	_, err = rand.Read(raw)
	if err != nil {
		return "", time.Time{}, err //nolint:wrapcheck // crypto/rand never fails on supported platforms
	}

	ticket := base64.RawURLEncoding.EncodeToString(raw)
	key := identityKey(ident)

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	s.sweepLocked(now)

	if len(s.entries) >= s.maxOutstanding || s.perIdentity[key] >= s.maxPerIdentity {
		return "", time.Time{}, ErrTooManyOutstanding
	}

	expiresAt := now.Add(s.ttl)
	s.entries[hashTicket(ticket)] = entry{ident: ident, target: target, expiresAt: expiresAt}
	s.perIdentity[key]++

	return ticket, expiresAt, nil
}

// Consume redeems ticket for target and returns the identity it was issued to. Lookup and
// deletion happen under one lock, so of any number of concurrent attempts at the same ticket at
// most one succeeds. A presented ticket is spent whether or not it matches: one tried against the
// wrong route or target, or after expiry, is deleted and cannot be retried.
func (s *Store) Consume(ticket string, target Target) (identity.Identity, error) {
	if ticket == "" {
		return identity.Identity{}, ErrInvalidTicket
	}

	hash := hashTicket(ticket)

	s.mu.Lock()
	defer s.mu.Unlock()

	found, ok := s.entries[hash]
	if !ok {
		return identity.Identity{}, ErrInvalidTicket
	}

	s.deleteLocked(hash, identityKey(found.ident))

	if !s.now().Before(found.expiresAt) || found.target != target {
		return identity.Identity{}, ErrInvalidTicket
	}

	return found.ident, nil
}

// Outstanding returns the number of tickets currently held, expired or not.
func (s *Store) Outstanding() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	return len(s.entries)
}

func (s *Store) sweepLocked(now time.Time) {
	for hash, found := range s.entries {
		if !now.Before(found.expiresAt) {
			s.deleteLocked(hash, identityKey(found.ident))
		}
	}
}

func (s *Store) deleteLocked(hash ticketHash, key string) {
	delete(s.entries, hash)

	s.perIdentity[key]--
	if s.perIdentity[key] <= 0 {
		delete(s.perIdentity, key)
	}
}

// hashTicket is what the store keys on, so the ticket itself is never held. A map lookup on the
// hash is not constant-time, but the hash of a guess reveals nothing about the hash of a real
// ticket, so timing cannot be used to converge on one.
func hashTicket(ticket string) ticketHash {
	return sha256.Sum256([]byte(ticket))
}

// identityKey groups tickets per identity for the per-identity bound.
func identityKey(ident identity.Identity) string {
	return ident.Source + "\x00" + ident.Actor
}
