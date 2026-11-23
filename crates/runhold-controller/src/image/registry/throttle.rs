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
//! The per-host 429 backoff (`throttle.go`): a host that rate-limited Runhold is not asked again,
//! for that operation class, until it said it may be (`Retry-After`) or a doubling wait has
//! passed. A backoff is a per-image outcome, never a run abort: the refusal travels back as one
//! image's failure.

use std::collections::HashMap;
use std::fmt;
use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use clock::Clock;
use futures_util::future::BoxFuture;
use jiff::{SignedDuration, Timestamp};
use runhold_protocol::registry::hostnorm;

use super::error::Failure;
use crate::dispatcher::retry_after;

/// The first wait after a 429 without `Retry-After`; each further 429 doubles it.
const BACKOFF_BASE: Duration = Duration::from_secs(30);
/// The cap on the doubling and on any `Retry-After`, so one strange header cannot silence a
/// registry for days.
const MAX_BACKOFF: Duration = Duration::from_mins(30);
/// Where doubling stops mattering (30 s << 6 is past the cap).
const MAX_BACKOFF_SHIFT: i64 = 6;
/// The fixed description a backoff records; a registry's body is never stored.
const LAST_ERROR: &str = "registry returned 429";

/// What a registry request was for (`OpClass`). Backoff is keyed by it as well as by host: a
/// registry that rate-limits tag listing has said nothing about digest resolution, which a
/// same-reference refresh depends on.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum OpClass {
    /// `manifests`: digest resolution.
    Manifests,
    /// `tags`: release detection's tag listing.
    Tags,
}

impl OpClass {
    /// The stored word.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Manifests => "manifests",
            Self::Tags => "tags",
        }
    }

    /// The path fragment of the request that answers the class (`endpoint`): only a success
    /// there is evidence the limit lifted, not one from `/v2/` or the token exchange.
    const fn endpoint(self) -> &'static str {
        match self {
            Self::Manifests => "/manifests/",
            Self::Tags => "/tags/list",
        }
    }
}

impl fmt::Display for OpClass {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.as_str())
    }
}

/// What is remembered about one host and class (`BackoffState`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct BackoffState {
    /// Consecutive 429s, which the doubling is computed from.
    pub attempt: i64,
    /// When a request may be made again.
    pub next_attempt_at: Timestamp,
    /// When this backoff was recorded: a later success clears only one recorded before the
    /// successful request started.
    pub set_at: Timestamp,
    /// A short fixed description, never a registry's body.
    pub last_error: String,
}

/// A backoff store that could not answer.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct StoreError(pub String);

impl fmt::Display for StoreError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(&self.0)
    }
}

impl std::error::Error for StoreError {}

/// Where backoff is kept (`BackoffStore`): in memory, or in the database so it outlives a
/// restart.
pub trait BackoffStore: Send + Sync + fmt::Debug {
    /// The state of `host` and `class`, if any.
    fn get<'store>(
        &'store self,
        host: &'store str,
        class: OpClass,
    ) -> BoxFuture<'store, Result<Option<BackoffState>, StoreError>>;

    /// Records or replaces the state of `host` and `class`.
    fn set<'store>(
        &'store self,
        host: &'store str,
        class: OpClass,
        state: BackoffState,
    ) -> BoxFuture<'store, Result<(), StoreError>>;

    /// Removes the state of `host` and `class` only when it was recorded before
    /// `started_at` (`ClearOlderThan`): a request that started before a concurrent 429 describes
    /// an earlier moment and must not erase the newer backoff, across a restart too.
    fn clear_older_than<'store>(
        &'store self,
        host: &'store str,
        class: OpClass,
        started_at: Timestamp,
    ) -> BoxFuture<'store, Result<(), StoreError>>;
}

/// A [`BackoffStore`] for the life of the process (`NewMemoryBackoffStore`).
#[derive(Debug, Default)]
pub struct MemoryBackoffStore {
    states: Mutex<HashMap<(String, OpClass), BackoffState>>,
}

impl MemoryBackoffStore {
    /// An empty store.
    #[must_use]
    pub fn new() -> Self {
        Self::default()
    }

    fn states(&self) -> std::sync::MutexGuard<'_, HashMap<(String, OpClass), BackoffState>> {
        self.states.lock().unwrap_or_else(PoisonError::into_inner)
    }
}

impl BackoffStore for MemoryBackoffStore {
    fn get<'store>(
        &'store self,
        host: &'store str,
        class: OpClass,
    ) -> BoxFuture<'store, Result<Option<BackoffState>, StoreError>> {
        let state = self.states().get(&(host.to_owned(), class)).cloned();
        Box::pin(async move { Ok(state) })
    }

    fn set<'store>(
        &'store self,
        host: &'store str,
        class: OpClass,
        state: BackoffState,
    ) -> BoxFuture<'store, Result<(), StoreError>> {
        self.states().insert((host.to_owned(), class), state);
        Box::pin(async { Ok(()) })
    }

    fn clear_older_than<'store>(
        &'store self,
        host: &'store str,
        class: OpClass,
        started_at: Timestamp,
    ) -> BoxFuture<'store, Result<(), StoreError>> {
        let mut states = self.states();
        let key = (host.to_owned(), class);
        if states
            .get(&key)
            .is_some_and(|state| state.set_at < started_at)
        {
            states.remove(&key);
        }
        drop(states);
        Box::pin(async { Ok(()) })
    }
}

/// The throttle of one host and class (`throttleTransport`), bound to the host the caller named
/// rather than to each request's URL: a request can touch the registry and its token endpoint,
/// and both belong to the registry's budget.
#[derive(Clone)]
pub(super) struct Throttle {
    pub(super) store: Arc<dyn BackoffStore>,
    pub(super) clock: Arc<dyn Clock>,
    pub(super) host: String,
    pub(super) class: OpClass,
}

impl fmt::Debug for Throttle {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("Throttle")
            .field("host", &self.host)
            .field("class", &self.class)
            .finish_non_exhaustive()
    }
}

impl Throttle {
    /// The instant a request starts, or the refusal when the host is backed off.
    pub(super) async fn admit(&self) -> Result<Timestamp, Failure> {
        let started = self.clock.now();
        if let Some(until) = self.blocked_until().await {
            return Err(Failure::Backoff {
                host: self.host.clone(),
                class: self.class.as_str(),
                until: until.strftime("%Y-%m-%dT%H:%M:%SZ").to_string(),
            });
        }
        Ok(started)
    }

    /// Learns from one answer: any 429 records a backoff; a success on the class's own
    /// endpoint clears one recorded before `started`. A store that fails is ignored: a backoff
    /// that could not be recorded costs another 429, and one that could not be cleared expires.
    pub(super) async fn observe(
        &self,
        started: Timestamp,
        status: u16,
        path: &str,
        retry_after: &str,
    ) {
        if status == 429 {
            self.record(retry_after).await;
        } else if (200..300).contains(&status) && path.contains(self.class.endpoint()) {
            let _ = self
                .store
                .clear_older_than(&self.key(), self.class, started)
                .await;
        }
    }

    /// When the host is backed off until, if it is (`blockedUntil`). A store that cannot answer
    /// reads as "not backed off": it exists to slow Runhold down, not to stop it.
    async fn blocked_until(&self) -> Option<Timestamp> {
        let state = self.store.get(&self.key(), self.class).await.ok()??;
        (self.clock.now() < state.next_attempt_at).then_some(state.next_attempt_at)
    }

    /// Records a 429 (`recordRateLimit`): `Retry-After` when usable, else doubling from the
    /// last attempt, capped.
    async fn record(&self, retry_after: &str) {
        let now = self.clock.now();
        let key = self.key();
        let attempt = match self.store.get(&key, self.class).await {
            Ok(Some(previous)) => previous.attempt,
            _ => 0,
        };
        let mut delay = retry_after::parse(retry_after, now);
        if delay.is_zero() {
            delay = doubling_delay(attempt);
        }
        let delay = SignedDuration::try_from(delay.min(MAX_BACKOFF)).unwrap_or(SignedDuration::MAX);
        let state = BackoffState {
            attempt: attempt.saturating_add(1),
            next_attempt_at: now.saturating_add(delay).unwrap_or(Timestamp::MAX),
            set_at: now,
            last_error: LAST_ERROR.to_owned(),
        };
        let _ = self.store.set(&key, self.class, state).await;
    }

    /// The canonical host, so every spelling of one registry shares one backoff (`key`).
    fn key(&self) -> String {
        hostnorm::normalize(&self.host).unwrap_or_else(|_| self.host.clone())
    }
}

/// 30 s doubled per consecutive 429 (`doublingDelay`).
pub(super) fn doubling_delay(attempt: i64) -> Duration {
    let shift = u32::try_from(attempt.clamp(0, MAX_BACKOFF_SHIFT)).unwrap_or(0);
    BACKOFF_BASE * (1_u32 << shift)
}
