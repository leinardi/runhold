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
 * Adapted from bitgauge/src/ratelimit.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! A keyed token bucket whose own state is bounded (`internal/ratelimit`): at most a fixed
//! number of tracked keys, idle keys forgotten, and the least recently seen key evicted when the
//! table is full. A limiter protecting a public endpoint must not itself be a way to exhaust
//! memory: a client spraying source addresses costs at most `max_keys` entries.
//!
//! Also the two limiters in front of the controller's public surface (`internal/server`): the
//! enrollment limiter ([`enroll`]) and the failed-authentication gate ([`failed_auth`]).
//!
//! Time is tokio's monotonic clock, so a wall-clock step never refills or drains a bucket, and a
//! paused test runtime moves it by hand.

use std::collections::{BTreeMap, HashMap};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use tokio::time::Instant;

pub mod enroll;
pub mod failed_auth;

/// The one key every request whose client cannot be determined shares: such requests are
/// throttled together rather than let through unthrottled.
pub const UNKNOWN_CLIENT_KEY: &str = "unknown";

/// A limiter's rate and bound.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Config {
    /// How many requests a key may make at once: the bucket's capacity. Must be positive.
    pub burst: u32,
    /// How long one request takes to earn back. Must be positive.
    pub refill: Duration,
    /// How many keys are tracked at once. Must be positive.
    pub max_keys: usize,
}

#[derive(Debug)]
struct Bucket {
    tokens: f64,
    last_seen: Instant,
    /// This bucket's place in [`Table::order`].
    touch: u64,
}

/// The buckets, and their keys from the least to the most recently seen. A touch is a counter
/// that only grows, so the order is the order of `last_seen` and the idle keys are its head.
#[derive(Debug, Default)]
struct Table {
    buckets: HashMap<String, Bucket>,
    order: BTreeMap<u64, String>,
    touches: u64,
}

#[derive(Debug)]
struct Inner {
    burst: f64,
    refill: Duration,
    max_keys: usize,
    table: Mutex<Table>,
}

impl Inner {
    fn lock(&self) -> MutexGuard<'_, Table> {
        // Every change under the lock is a few map updates that cannot panic, so a poisoned lock
        // still guards a consistent table.
        self.table.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// `key`'s bucket, created full when it is not tracked, with the tokens earned since it was
    /// last seen added, and marked as the most recently seen.
    fn refill<'table>(
        &self,
        table: &'table mut Table,
        key: &str,
        now: Instant,
    ) -> &'table mut Bucket {
        if !table.buckets.contains_key(key) {
            self.make_room(table, now);
        }
        table.touches += 1;
        let touch = table.touches;
        let bucket = table.buckets.entry(key.to_owned()).or_insert(Bucket {
            tokens: self.burst,
            last_seen: now,
            touch,
        });
        table.order.remove(&bucket.touch);
        table.order.insert(touch, key.to_owned());
        bucket.touch = touch;
        let earned = now
            .saturating_duration_since(bucket.last_seen)
            .as_secs_f64()
            / self.refill.as_secs_f64();
        bucket.tokens = self.burst.min(bucket.tokens + earned);
        bucket.last_seen = now;
        bucket
    }

    /// Frees a slot for a new key when the table is full: first every key idle long enough to
    /// have refilled completely, since forgetting it changes nothing, then, if none was, the
    /// least recently seen key.
    fn make_room(&self, table: &mut Table, now: Instant) {
        if table.buckets.len() < self.max_keys {
            return;
        }
        let full_after = self.refill.mul_f64(self.burst);
        while let Some(entry) = table.order.first_entry() {
            let idle = table
                .buckets
                .get(entry.get())
                .is_none_or(|bucket| now.saturating_duration_since(bucket.last_seen) >= full_after);
            if !idle {
                break;
            }
            let key = entry.remove();
            table.buckets.remove(&key);
        }
        if table.buckets.len() >= self.max_keys
            && let Some((_, key)) = table.order.pop_first()
        {
            table.buckets.remove(&key);
        }
    }
}

/// Decides, per key, whether a request may proceed. It is cheap to clone: every clone is the
/// same table.
#[derive(Debug, Clone)]
pub struct Limiter {
    inner: Arc<Inner>,
}

impl Limiter {
    /// An empty limiter.
    #[must_use]
    pub fn new(config: Config) -> Self {
        Self {
            inner: Arc::new(Inner {
                burst: f64::from(config.burst),
                refill: config.refill,
                max_keys: config.max_keys,
                table: Mutex::new(Table::default()),
            }),
        }
    }

    /// Whether `key` may make a request now; if so, it spends a token.
    ///
    /// A key that is not tracked starts with a full bucket, which is also what an evicted key
    /// gets back: the price of bounded state is that under a flood of distinct keys the least
    /// recently seen are forgotten, each costing the flooder a slot of its own.
    #[must_use]
    pub fn allow(&self, key: &str) -> bool {
        self.reserve(key).is_some()
    }

    /// Takes one token from `key`'s bucket, if there is one. It is [`Limiter::allow`] for a
    /// caller that learns only afterwards whether the request should have counted: take the
    /// token before the work, so concurrent callers cannot all see a full bucket and all
    /// proceed, then refund it when the request turns out not to be one the limit is about.
    #[must_use]
    pub fn reserve(&self, key: &str) -> Option<Reservation> {
        let mut table = self.inner.lock();
        let bucket = self.inner.refill(&mut table, key, Instant::now());
        if bucket.tokens < 1.0 {
            return None;
        }
        bucket.tokens -= 1.0;
        Some(Reservation {
            limiter: Arc::clone(&self.inner),
            key: key.to_owned(),
        })
    }

    /// How long a key with an empty bucket waits for its next token: one refill period.
    #[must_use]
    pub fn retry_after(&self) -> Duration {
        self.inner.refill
    }

    /// How many keys are tracked.
    #[must_use]
    pub fn len(&self) -> usize {
        self.inner.lock().buckets.len()
    }

    /// Whether no key is tracked.
    #[must_use]
    pub fn is_empty(&self) -> bool {
        self.len() == 0
    }
}

/// One token [`Limiter::reserve`] took. Dropping it keeps the token spent.
#[derive(Debug)]
#[must_use = "a reservation is refunded or dropped, which keeps it spent"]
pub struct Reservation {
    limiter: Arc<Inner>,
    key: String,
}

impl Reservation {
    /// Gives the token back, never past the burst. A key evicted since is not brought back: it
    /// would start full anyway.
    pub fn refund(self) {
        let mut table = self.limiter.lock();
        if !table.buckets.contains_key(&self.key) {
            return;
        }
        let bucket = self.limiter.refill(&mut table, &self.key, Instant::now());
        bucket.tokens = self.limiter.burst.min(bucket.tokens + 1.0);
    }
}

#[cfg(test)]
mod tests;
