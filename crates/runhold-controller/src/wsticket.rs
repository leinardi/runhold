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

//! The short-lived, single-use tickets that authenticate a browser WebSocket upgrade
//! (`internal/wsticket`).
//!
//! A browser cannot set an `Authorization` header on a WebSocket handshake, so the credential has
//! to travel in the URL, where a long-lived one must never go. The client trades its credential
//! for a ticket over an ordinary authenticated request, then presents the ticket once in the
//! upgrade URL. A ticket is still a secret in a URL until it is spent, so it lives seconds, works
//! once, works only for the route and target it was issued for, and is held only as a hash.
//!
//! Tickets live in memory: a restart invalidates every outstanding one, which costs a client one
//! more ticket request on reconnect.

use std::collections::HashMap;
use std::fmt;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use base64::Engine as _;
use clock::Clock;
use jiff::{SignedDuration, Timestamp};
use sha2::{Digest as _, Sha256};
use tokio::time::Instant;

use crate::auth::identity::{Identity, Source};

#[cfg(test)]
mod tests;

/// How long an issued ticket stays redeemable (`DefaultTTL`): the gap between the ticket answer and
/// the upgrade the same client sends next.
pub const DEFAULT_TTL: Duration = Duration::from_secs(30);

/// The most tickets outstanding at once (`DefaultMaxOutstanding`).
pub const DEFAULT_MAX_OUTSTANDING: usize = 4096;

/// The most tickets one identity may hold at once (`DefaultMaxPerIdentity`).
pub const DEFAULT_MAX_PER_IDENTITY: usize = 32;

/// A ticket's entropy, in bytes: 256 bits (`secretBytes`).
const SECRET_BYTES: usize = 32;

/// The WebSocket endpoint a ticket may open (`wsticket.Route`). A request names it as text, so any
/// other text is kept and refused by [`Target::validate`].
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub enum Route {
    /// `events`: `GET /api/stream/events`.
    Events,
    /// `terminal`: `GET /api/stream/terminal`.
    Terminal,
    /// Any other text, which no ticket is issued for.
    Unknown(String),
}

impl Route {
    /// The route `text` names.
    #[must_use]
    pub fn from_text(text: &str) -> Self {
        match text {
            "events" => Self::Events,
            "terminal" => Self::Terminal,
            other => Self::Unknown(other.to_owned()),
        }
    }

    /// The route's text.
    #[must_use]
    pub fn as_str(&self) -> &str {
        match self {
            Self::Events => "events",
            Self::Terminal => "terminal",
            Self::Unknown(text) => text,
        }
    }
}

impl fmt::Display for Route {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.as_str())
    }
}

/// What a ticket is bound to: the route and, for the terminal, the one container it may start a
/// session in or the one session it may attach to (`wsticket.Target`). Empty means none.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub struct Target {
    /// The endpoint.
    pub route: Route,
    /// The container a terminal ticket may start a session in.
    pub container_id: String,
    /// The session a terminal ticket may attach to.
    pub session_id: String,
}

impl Target {
    /// The events stream's target.
    #[must_use]
    pub const fn events() -> Self {
        Self {
            route: Route::Events,
            container_id: String::new(),
            session_id: String::new(),
        }
    }

    /// Whether a ticket can be issued for this target: the events route with neither ID, or the
    /// terminal with exactly one of them.
    ///
    /// # Errors
    ///
    /// [`IssueError::InvalidTarget`] otherwise.
    pub fn validate(&self) -> Result<(), IssueError> {
        let valid = match self.route {
            Route::Events => self.container_id.is_empty() && self.session_id.is_empty(),
            Route::Terminal => self.container_id.is_empty() != self.session_id.is_empty(),
            Route::Unknown(_) => false,
        };
        if valid {
            Ok(())
        } else {
            Err(IssueError::InvalidTarget)
        }
    }
}

/// Why no ticket was issued.
#[derive(Debug, thiserror::Error)]
pub enum IssueError {
    /// A target that names no route, or a terminal one without exactly one ID
    /// (`ErrInvalidTarget`).
    #[error("wsticket: invalid target")]
    InvalidTarget,
    /// The global or the per-identity bound on unspent tickets is reached
    /// (`ErrTooManyOutstanding`).
    #[error("wsticket: too many outstanding tickets")]
    TooManyOutstanding,
    /// The system's random source failed.
    #[error("wsticket: read random bytes: {0}")]
    Random(#[source] getrandom::Error),
}

/// A ticket that is unknown, already spent, expired or issued for another route or target; the
/// cases are not told apart (`ErrInvalidTicket`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, thiserror::Error)]
#[error("wsticket: invalid ticket")]
pub struct InvalidTicket;

/// A newly issued ticket.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Issued {
    /// The ticket, to be presented once in the upgrade URL. Never logged.
    pub ticket: String,
    /// When it stops being redeemable, for the answer.
    pub expires_at: Timestamp,
}

/// The tickets one identity holds are counted under its source and actor (`identityKey`).
type IdentityKey = (Source, String);

fn identity_key(identity: &Identity) -> IdentityKey {
    (identity.source, identity.actor.clone())
}

/// What the store keys on, so the ticket itself is never held (`hashTicket`). A map lookup on it is
/// not constant-time, but the hash of a guess says nothing about the hash of a real ticket.
fn hash_ticket(ticket: &str) -> [u8; 32] {
    Sha256::digest(ticket.as_bytes()).into()
}

#[derive(Debug)]
struct Entry {
    identity: Identity,
    target: Target,
    expires: Instant,
}

#[derive(Debug, Default)]
struct Tickets {
    entries: HashMap<[u8; 32], Entry>,
    per_identity: HashMap<IdentityKey, usize>,
}

impl Tickets {
    fn delete(&mut self, hash: &[u8; 32]) -> Option<Entry> {
        let entry = self.entries.remove(hash)?;
        let key = identity_key(&entry.identity);
        if let Some(count) = self.per_identity.get_mut(&key) {
            *count = count.saturating_sub(1);
            if *count == 0 {
                self.per_identity.remove(&key);
            }
        }
        Some(entry)
    }

    /// Drops every expired ticket: the store's only sweep, run by each issue. The store grows only
    /// there, so it never holds more than the live tickets plus those expired since the last issue.
    fn sweep(&mut self, now: Instant) {
        let expired: Vec<[u8; 32]> = self
            .entries
            .iter()
            .filter(|(_, entry)| now >= entry.expires)
            .map(|(hash, _)| *hash)
            .collect();
        for hash in expired {
            self.delete(&hash);
        }
    }
}

fn lock(tickets: &Mutex<Tickets>) -> MutexGuard<'_, Tickets> {
    // Every change under the lock is a few map updates that cannot panic, so a poisoned lock still
    // guards consistent maps.
    tickets.lock().unwrap_or_else(PoisonError::into_inner)
}

/// The outstanding tickets (`wsticket.Store`). Clones share them.
#[derive(Clone)]
pub struct Store {
    clock: Arc<dyn Clock>,
    ttl: Duration,
    max_outstanding: usize,
    max_per_identity: usize,
    tickets: Arc<Mutex<Tickets>>,
}

impl fmt::Debug for Store {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("Store")
            .field("ttl", &self.ttl)
            .field("max_outstanding", &self.max_outstanding)
            .field("max_per_identity", &self.max_per_identity)
            .finish_non_exhaustive()
    }
}

impl Store {
    /// An empty store with the default lifetime and bounds. `clock` dates the answer's expiry; the
    /// expiry itself is kept on tokio's monotonic clock.
    #[must_use]
    pub fn new(clock: Arc<dyn Clock>) -> Self {
        Self {
            clock,
            ttl: DEFAULT_TTL,
            max_outstanding: DEFAULT_MAX_OUTSTANDING,
            max_per_identity: DEFAULT_MAX_PER_IDENTITY,
            tickets: Arc::default(),
        }
    }

    /// The store with tickets living `ttl` (`WithTTL`).
    #[must_use]
    pub const fn with_ttl(mut self, ttl: Duration) -> Self {
        self.ttl = ttl;
        self
    }

    /// The store with other bounds on outstanding tickets, in all and per identity (`WithBounds`).
    #[must_use]
    pub const fn with_bounds(mut self, max_outstanding: usize, max_per_identity: usize) -> Self {
        self.max_outstanding = max_outstanding;
        self.max_per_identity = max_per_identity;
        self
    }

    /// A new ticket for `identity`, redeemable once for `target` until it expires. Every issue
    /// first sweeps the expired tickets, so only live ones count against the bounds.
    ///
    /// # Errors
    ///
    /// [`IssueError`]: an invalid target, a bound reached, or no random bytes.
    pub fn issue(&self, identity: &Identity, target: &Target) -> Result<Issued, IssueError> {
        target.validate()?;
        let mut secret = [0_u8; SECRET_BYTES];
        getrandom::fill(&mut secret).map_err(IssueError::Random)?;
        let ticket = base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(secret);
        let key = identity_key(identity);

        let mut tickets = lock(&self.tickets);
        let now = Instant::now();
        tickets.sweep(now);
        let held = tickets.per_identity.get(&key).copied().unwrap_or(0);
        if tickets.entries.len() >= self.max_outstanding || held >= self.max_per_identity {
            return Err(IssueError::TooManyOutstanding);
        }
        tickets.entries.insert(
            hash_ticket(&ticket),
            Entry {
                identity: identity.clone(),
                target: target.clone(),
                expires: now + self.ttl,
            },
        );
        *tickets.per_identity.entry(key).or_insert(0) += 1;
        drop(tickets);

        let ttl = SignedDuration::try_from(self.ttl).unwrap_or(SignedDuration::MAX);
        let issued_at = self.clock.now();
        Ok(Issued {
            ticket,
            expires_at: issued_at.checked_add(ttl).unwrap_or(Timestamp::MAX),
        })
    }

    /// Redeems `ticket` for `target`, returning the identity it was issued to. Lookup and deletion
    /// are one critical section, so of any number of attempts at one ticket at most one succeeds;
    /// a ticket presented is spent whether or not it matches.
    ///
    /// # Errors
    ///
    /// [`InvalidTicket`] for an unknown, spent, expired or mismatched ticket.
    pub fn consume(&self, ticket: &str, target: &Target) -> Result<Identity, InvalidTicket> {
        if ticket.is_empty() {
            return Err(InvalidTicket);
        }
        let hash = hash_ticket(ticket);
        let mut tickets = lock(&self.tickets);
        let entry = tickets.delete(&hash).ok_or(InvalidTicket)?;
        if Instant::now() >= entry.expires || entry.target != *target {
            return Err(InvalidTicket);
        }
        Ok(entry.identity)
    }

    /// How many tickets the store holds, expired or not.
    #[must_use]
    pub fn outstanding(&self) -> usize {
        lock(&self.tickets).entries.len()
    }
}
