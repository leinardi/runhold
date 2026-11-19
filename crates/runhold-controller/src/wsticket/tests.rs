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
 *
 */

use std::collections::HashSet;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Barrier};
use std::time::Duration;

use clock::TokioClock;
use jiff::Timestamp;
use tokio::time::advance;

use super::{InvalidTicket, IssueError, Route, Store, Target};
use crate::auth::identity::{Identity, Role, Source};

fn identity(actor: &str, role: Role) -> Identity {
    Identity {
        actor: actor.to_owned(),
        role,
        source: Source::ApiToken,
    }
}

fn alice() -> Identity {
    identity("alice", Role::Admin)
}

fn bob() -> Identity {
    identity("bob", Role::Viewer)
}

fn base() -> Timestamp {
    "2026-01-01T12:00:00Z".parse().unwrap()
}

fn store() -> Store {
    Store::new(Arc::new(TokioClock::new(base())))
}

fn terminal(container_id: &str, session_id: &str) -> Target {
    Target {
        route: Route::Terminal,
        container_id: container_id.to_owned(),
        session_id: session_id.to_owned(),
    }
}

fn issue(store: &Store, identity: &Identity, target: &Target) -> String {
    store
        .issue(identity, target)
        .expect("a ticket is issued")
        .ticket
}

/// Go: `TestConsume_ReturnsIssuedIdentityOnce`
#[tokio::test(start_paused = true)]
async fn consume_returns_issued_identity_once() {
    let store = store();
    let issued = store.issue(&alice(), &Target::events()).unwrap();
    // 256 bits in unpadded base64url; Go checks at least 128.
    assert_eq!(issued.ticket.len(), 43, "{}", issued.ticket);
    assert_eq!(
        issued.expires_at,
        "2026-01-01T12:00:30Z".parse::<Timestamp>().unwrap()
    );

    assert_eq!(
        store.consume(&issued.ticket, &Target::events()),
        Ok(alice())
    );
    assert_eq!(
        store.consume(&issued.ticket, &Target::events()),
        Err(InvalidTicket)
    );
}

/// Go: `TestIssue_TicketsAreDistinct`
#[tokio::test(start_paused = true)]
async fn issue_tickets_are_distinct() {
    let store = store().with_bounds(1000, 1000);
    let mut seen = HashSet::new();
    for _ in 0..100 {
        let ticket = issue(&store, &alice(), &Target::events());
        assert!(seen.insert(ticket.clone()), "ticket {ticket} issued twice");
    }
}

/// Go: `TestConsume_Expiry`
#[tokio::test(start_paused = true)]
async fn consume_expiry() {
    let store = store().with_ttl(Duration::from_secs(30));
    let fresh = issue(&store, &alice(), &Target::events());
    let stale = issue(&store, &alice(), &Target::events());

    advance(Duration::from_secs(29)).await;
    assert!(store.consume(&fresh, &Target::events()).is_ok());

    advance(Duration::from_secs(1)).await;
    assert_eq!(store.consume(&stale, &Target::events()), Err(InvalidTicket));
}

/// Go: `TestIssue_SweepsOnlyExpired`
#[tokio::test(start_paused = true)]
async fn issue_sweeps_only_expired() {
    let store = store().with_ttl(Duration::from_secs(30));
    issue(&store, &alice(), &Target::events());
    issue(&store, &bob(), &Target::events());
    advance(Duration::from_secs(20)).await;
    let live = issue(&store, &alice(), &Target::events());
    advance(Duration::from_secs(10)).await;

    issue(&store, &bob(), &Target::events()); // sweeps the two expired ones

    assert_eq!(store.outstanding(), 2, "one live, one new");
    assert!(store.consume(&live, &Target::events()).is_ok());
}

/// Go: `TestConsume_WrongRouteOrTargetIsRejectedAndSpent`
#[tokio::test(start_paused = true)]
async fn consume_wrong_route_or_target_is_rejected_and_spent() {
    let start = terminal("c1", "");
    let cases = [
        ("events_ticket_on_terminal", Target::events(), start.clone()),
        ("terminal_ticket_on_events", start.clone(), Target::events()),
        ("other_container", start.clone(), terminal("c2", "")),
        (
            "container_ticket_as_attach",
            start.clone(),
            terminal("", "c1"),
        ),
        ("other_session", terminal("", "s1"), terminal("", "s2")),
    ];
    for (name, issued, presented) in cases {
        let store = store();
        let ticket = issue(&store, &alice(), &issued);
        assert_eq!(
            store.consume(&ticket, &presented),
            Err(InvalidTicket),
            "{name}: the wrong target"
        );
        assert_eq!(
            store.consume(&ticket, &issued),
            Err(InvalidTicket),
            "{name}: the right target after a wrong try"
        );
    }
}

/// Go: `TestConsume_UnknownTicket`
#[tokio::test(start_paused = true)]
async fn consume_unknown_ticket() {
    let store = store();
    for ticket in ["", "not-a-ticket"] {
        assert_eq!(
            store.consume(ticket, &Target::events()),
            Err(InvalidTicket),
            "{ticket:?}"
        );
    }
}

/// Go: `TestConsume_ConcurrentDoubleConsumeExactlyOneWins`
///
/// On plain threads, outside a runtime: the store's clock is then the real one throughout.
#[test]
fn consume_concurrent_double_consume_exactly_one_wins() {
    const ATTEMPTS: usize = 64;
    let store = store();
    for _ in 0..50 {
        let ticket = issue(&store, &alice(), &Target::events());
        let wins = Arc::new(AtomicUsize::new(0));
        let start = Arc::new(Barrier::new(ATTEMPTS));
        let threads: Vec<_> = (0..ATTEMPTS)
            .map(|_| {
                let (store, ticket) = (store.clone(), ticket.clone());
                let (wins, start) = (Arc::clone(&wins), Arc::clone(&start));
                std::thread::spawn(move || {
                    start.wait();
                    if store.consume(&ticket, &Target::events()).is_ok() {
                        wins.fetch_add(1, Ordering::SeqCst);
                    }
                })
            })
            .collect();
        for thread in threads {
            thread.join().unwrap();
        }
        assert_eq!(wins.load(Ordering::SeqCst), 1, "exactly one consumer wins");
    }
}

/// Go: `TestIssue_Bounds`
#[tokio::test(start_paused = true)]
async fn issue_bounds() {
    // per_identity
    let store = store().with_bounds(10, 2);
    issue(&store, &alice(), &Target::events());
    issue(&store, &alice(), &Target::events());
    assert!(matches!(
        store.issue(&alice(), &Target::events()),
        Err(IssueError::TooManyOutstanding)
    ));
    issue(&store, &bob(), &Target::events());

    // global
    let store = super::Store::new(Arc::new(TokioClock::new(base()))).with_bounds(2, 2);
    issue(&store, &alice(), &Target::events());
    issue(&store, &bob(), &Target::events());
    assert!(matches!(
        store.issue(&identity("carol", Role::Viewer), &Target::events()),
        Err(IssueError::TooManyOutstanding)
    ));

    // consumed_and_expired_free_their_slot
    let store = super::Store::new(Arc::new(TokioClock::new(base())))
        .with_ttl(Duration::from_secs(30))
        .with_bounds(10, 2);
    let used = issue(&store, &alice(), &Target::events());
    issue(&store, &alice(), &Target::events());
    assert!(store.consume(&used, &Target::events()).is_ok());
    issue(&store, &alice(), &Target::events()); // the consumed ticket's slot
    advance(Duration::from_secs(30)).await;
    issue(&store, &alice(), &Target::events()); // both outstanding tickets have expired
    issue(&store, &alice(), &Target::events());
}

/// Go: `TestIssue_InvalidTarget`
#[tokio::test(start_paused = true)]
async fn issue_invalid_target() {
    let store = store();
    let cases = [
        (
            "no_route",
            Target {
                route: Route::from_text(""),
                ..Target::events()
            },
        ),
        (
            "unknown_route",
            Target {
                route: Route::from_text("logs"),
                ..Target::events()
            },
        ),
        (
            "events_with_target",
            Target {
                container_id: "c1".to_owned(),
                ..Target::events()
            },
        ),
        ("terminal_neither", terminal("", "")),
        ("terminal_both", terminal("c1", "s1")),
    ];
    for (name, target) in cases {
        assert!(
            matches!(
                store.issue(&alice(), &target),
                Err(IssueError::InvalidTarget)
            ),
            "{name}"
        );
    }
}
