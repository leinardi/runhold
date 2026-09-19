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

package wsticket_test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/wsticket"
)

// fakeClock is a settable clock for the store.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.now = c.now.Add(d)
}

var (
	alice  = identity.Identity{Actor: "alice", Role: identity.RoleAdmin, Source: "api_token"}
	bob    = identity.Identity{Actor: "bob", Role: identity.RoleViewer, Source: "api_token"}
	events = wsticket.Target{Route: wsticket.RouteEvents}
)

func issue(
	t *testing.T,
	store *wsticket.Store,
	ident identity.Identity,
	target wsticket.Target,
) string {
	t.Helper()

	ticket, _, err := store.Issue(ident, target)
	if err != nil {
		t.Fatalf("Issue: %v", err)
	}

	return ticket
}

func TestConsume_ReturnsIssuedIdentityOnce(t *testing.T) {
	t.Parallel()

	store := wsticket.New()
	ticket := issue(t, store, alice, events)

	if len(ticket) < 22 { // 128 bits in unpadded base64url
		t.Fatalf("ticket %q is shorter than 128 bits of entropy", ticket)
	}

	got, err := store.Consume(ticket, events)
	if err != nil {
		t.Fatalf("Consume: %v", err)
	}

	if got != alice {
		t.Errorf("Consume identity = %+v, want %+v", got, alice)
	}

	_, err = store.Consume(ticket, events)
	if !errors.Is(err, wsticket.ErrInvalidTicket) {
		t.Errorf("second Consume err = %v, want ErrInvalidTicket", err)
	}
}

func TestIssue_TicketsAreDistinct(t *testing.T) {
	t.Parallel()

	store := wsticket.New(wsticket.WithBounds(1000, 1000))
	seen := map[string]bool{}

	for range 100 {
		ticket := issue(t, store, alice, events)
		if seen[ticket] {
			t.Fatalf("ticket %q issued twice", ticket)
		}

		seen[ticket] = true
	}
}

func TestConsume_Expiry(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	store := wsticket.New(wsticket.WithClock(clock.Now), wsticket.WithTTL(30*time.Second))

	fresh := issue(t, store, alice, events)
	stale := issue(t, store, alice, events)

	clock.Advance(29 * time.Second)

	_, err := store.Consume(fresh, events)
	if err != nil {
		t.Fatalf("Consume before expiry: %v", err)
	}

	clock.Advance(time.Second)

	_, err = store.Consume(stale, events)
	if !errors.Is(err, wsticket.ErrInvalidTicket) {
		t.Errorf("Consume at expiry err = %v, want ErrInvalidTicket", err)
	}
}

// TestIssue_SweepsOnlyExpired pins the store's one sweep: Issue removes every expired ticket and no
// live one.
func TestIssue_SweepsOnlyExpired(t *testing.T) {
	t.Parallel()

	clock := newFakeClock()
	store := wsticket.New(wsticket.WithClock(clock.Now), wsticket.WithTTL(30*time.Second))

	issue(t, store, alice, events)
	issue(t, store, bob, events)
	clock.Advance(20 * time.Second)

	live := issue(t, store, alice, events)

	clock.Advance(10 * time.Second)

	issue(t, store, bob, events) // sweeps the two expired ones

	if got := store.Outstanding(); got != 2 {
		t.Fatalf("Outstanding after the sweeping Issue = %d, want 2 (one live, one new)", got)
	}

	_, err := store.Consume(live, events)
	if err != nil {
		t.Errorf("Consume of the live ticket after sweep: %v", err)
	}
}

func TestConsume_WrongRouteOrTargetIsRejectedAndSpent(t *testing.T) {
	t.Parallel()

	start := wsticket.Target{Route: wsticket.RouteTerminal, ContainerID: "c1"}

	cases := map[string]struct {
		issued, presented wsticket.Target
	}{
		"events_ticket_on_terminal": {events, start},
		"terminal_ticket_on_events": {start, events},
		"other_container": {
			start,
			wsticket.Target{Route: wsticket.RouteTerminal, ContainerID: "c2"},
		},
		"container_ticket_as_attach": {
			start,
			wsticket.Target{Route: wsticket.RouteTerminal, SessionID: "c1"},
		},
		"other_session": {
			wsticket.Target{Route: wsticket.RouteTerminal, SessionID: "s1"},
			wsticket.Target{Route: wsticket.RouteTerminal, SessionID: "s2"},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			store := wsticket.New()
			ticket := issue(t, store, alice, tc.issued)

			_, err := store.Consume(ticket, tc.presented)
			if !errors.Is(err, wsticket.ErrInvalidTicket) {
				t.Fatalf("Consume on the wrong target err = %v, want ErrInvalidTicket", err)
			}

			_, err = store.Consume(ticket, tc.issued)
			if !errors.Is(err, wsticket.ErrInvalidTicket) {
				t.Errorf(
					"Consume on the right target after a wrong try err = %v, want ErrInvalidTicket",
					err,
				)
			}
		})
	}
}

func TestConsume_UnknownTicket(t *testing.T) {
	t.Parallel()

	store := wsticket.New()

	for _, ticket := range []string{"", "not-a-ticket"} {
		_, err := store.Consume(ticket, events)
		if !errors.Is(err, wsticket.ErrInvalidTicket) {
			t.Errorf("Consume(%q) err = %v, want ErrInvalidTicket", ticket, err)
		}
	}
}

func TestConsume_ConcurrentDoubleConsumeExactlyOneWins(t *testing.T) {
	t.Parallel()

	const attempts = 64

	store := wsticket.New()

	for range 50 {
		ticket := issue(t, store, alice, events)

		var (
			wins  atomic.Int32
			start sync.WaitGroup
			done  sync.WaitGroup
		)

		start.Add(1)

		for range attempts {
			done.Go(func() {
				start.Wait()

				_, err := store.Consume(ticket, events)
				if err == nil {
					wins.Add(1)
				}
			})
		}

		start.Done()
		done.Wait()

		if got := wins.Load(); got != 1 {
			t.Fatalf("%d concurrent consumers succeeded, want exactly 1", got)
		}
	}
}

func TestIssue_Bounds(t *testing.T) {
	t.Parallel()

	t.Run("per_identity", func(t *testing.T) {
		t.Parallel()

		store := wsticket.New(wsticket.WithBounds(10, 2))
		issue(t, store, alice, events)
		issue(t, store, alice, events)

		_, _, err := store.Issue(alice, events)
		if !errors.Is(err, wsticket.ErrTooManyOutstanding) {
			t.Fatalf("third ticket for one identity err = %v, want ErrTooManyOutstanding", err)
		}

		// Another identity is not affected.
		issue(t, store, bob, events)
	})

	t.Run("global", func(t *testing.T) {
		t.Parallel()

		store := wsticket.New(wsticket.WithBounds(2, 2))
		issue(t, store, alice, events)
		issue(t, store, bob, events)

		_, _, err := store.Issue(identity.Identity{Actor: "carol", Source: "api_token"}, events)
		if !errors.Is(err, wsticket.ErrTooManyOutstanding) {
			t.Fatalf("ticket over the global bound err = %v, want ErrTooManyOutstanding", err)
		}
	})

	t.Run("consumed_and_expired_free_their_slot", func(t *testing.T) {
		t.Parallel()

		clock := newFakeClock()
		store := wsticket.New(
			wsticket.WithClock(clock.Now),
			wsticket.WithTTL(30*time.Second),
			wsticket.WithBounds(10, 2),
		)

		used := issue(t, store, alice, events)
		issue(t, store, alice, events)

		_, err := store.Consume(used, events)
		if err != nil {
			t.Fatalf("Consume: %v", err)
		}

		issue(t, store, alice, events) // the consumed ticket's slot

		clock.Advance(30 * time.Second)

		issue(t, store, alice, events) // both outstanding tickets have expired
		issue(t, store, alice, events)
	})
}

func TestIssue_InvalidTarget(t *testing.T) {
	t.Parallel()

	store := wsticket.New()

	for name, target := range map[string]wsticket.Target{
		"no_route":           {},
		"unknown_route":      {Route: "logs"},
		"events_with_target": {Route: wsticket.RouteEvents, ContainerID: "c1"},
		"terminal_neither":   {Route: wsticket.RouteTerminal},
		"terminal_both":      {Route: wsticket.RouteTerminal, ContainerID: "c1", SessionID: "s1"},
	} {
		_, _, err := store.Issue(alice, target)
		if !errors.Is(err, wsticket.ErrInvalidTarget) {
			t.Errorf("%s: Issue err = %v, want ErrInvalidTarget", name, err)
		}
	}
}
