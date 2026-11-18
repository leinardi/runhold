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
 * Adapted from bitgauge/src/ratelimit/tests.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! The Go limiter tests, ported on tokio's paused clock; each names the Go test it maps to.
//! Nothing here sleeps: time moves only by `tokio::time::advance`.

use std::sync::{Arc, Barrier, Mutex};
use std::thread;
use std::time::Duration;

use tokio::time::advance;

use super::*;

fn limiter(burst: u32, max_keys: usize) -> Limiter {
    Limiter::new(Config {
        burst,
        refill: Duration::from_secs(10),
        max_keys,
    })
}

/// How many tokens `key` has left: it reserves until refused.
fn count_reserved(limiter: &Limiter, key: &str) -> usize {
    std::iter::from_fn(|| limiter.reserve(key)).count()
}

/// Go: `TestAllow_BurstThenRefill`
#[tokio::test(start_paused = true)]
async fn allow_burst_then_refill() {
    let limiter = limiter(3, 10);
    for request in 1..=3 {
        assert!(
            limiter.allow("a"),
            "request {request} within the burst refused"
        );
    }
    assert!(!limiter.allow("a"), "request over the burst allowed");
    assert!(
        limiter.allow("b"),
        "another key was throttled by the first key's spending"
    );
    advance(Duration::from_secs(9)).await;
    assert!(!limiter.allow("a"), "allowed before a full refill interval");
    advance(Duration::from_secs(1)).await;
    assert!(limiter.allow("a"), "refused after a refill interval");
}

/// Go: `TestAllow_StateIsBounded`
#[tokio::test(start_paused = true)]
async fn allow_state_is_bounded() {
    let limiter = limiter(1, 3);
    for index in 0..100 {
        advance(Duration::from_millis(1)).await;
        let _ = limiter.allow(&format!("spray-{index}"));
        assert!(
            limiter.len() <= 3,
            "tracking {} keys, want at most 3",
            limiter.len()
        );
    }
}

/// Go: `TestAllow_EvictsTheLeastRecentlySeenKey`
#[tokio::test(start_paused = true)]
async fn allow_evicts_the_least_recently_seen_key() {
    let limiter = limiter(1, 2);
    let _ = limiter.allow("old");
    advance(Duration::from_secs(1)).await;
    let _ = limiter.allow("recent");
    advance(Duration::from_secs(1)).await;
    // The table is full: "old", the least recently seen, goes.
    let _ = limiter.allow("new");
    assert!(
        !limiter.allow("recent"),
        "the recently seen key was evicted; its spent bucket should still throttle it"
    );
}

/// Go: `TestAllow_ForgetsIdleKeysBeforeEvictingActiveOnes`
#[tokio::test(start_paused = true)]
async fn allow_forgets_idle_keys_before_evicting_active_ones() {
    let limiter = limiter(1, 2);
    let _ = limiter.allow("idle");
    advance(Duration::from_secs(60)).await;
    let _ = limiter.allow("active");
    // Frees idle's slot, not active's.
    let _ = limiter.allow("newcomer");
    assert!(
        !limiter.allow("active"),
        "the active key's spent bucket was dropped instead of the idle key"
    );
    assert_eq!(limiter.len(), 2);
}

/// Go: `TestReserve_IsAtomicUnderConcurrency`. Of many concurrent reservations on one key,
/// exactly the burst succeed, and refunding them all puts back exactly the burst. A
/// reservation is refunded by value, so the Go test's second refund of each cannot be written.
#[test]
fn reserve_is_atomic_under_concurrency() {
    const BURST: u32 = 5;
    const CALLERS: usize = 64;
    let limiter = limiter(BURST, 10);
    let granted = Arc::new(Mutex::new(Vec::new()));
    let start = Arc::new(Barrier::new(CALLERS));
    let callers: Vec<_> = (0..CALLERS)
        .map(|_| {
            let (limiter, granted, start) =
                (limiter.clone(), Arc::clone(&granted), Arc::clone(&start));
            thread::spawn(move || {
                start.wait();
                if let Some(reservation) = limiter.reserve("k") {
                    granted.lock().expect("lock").push(reservation);
                }
            })
        })
        .collect();
    for caller in callers {
        caller.join().expect("a caller");
    }
    let granted = std::mem::take(&mut *granted.lock().expect("lock"));
    assert_eq!(granted.len(), BURST as usize);
    let refunds: Vec<_> = granted
        .into_iter()
        .map(|reservation| thread::spawn(move || reservation.refund()))
        .collect();
    for refund in refunds {
        refund.join().expect("a refund");
    }
    assert_eq!(count_reserved(&limiter, "k"), BURST as usize);
}

/// Go: `TestRefund_NeverRaisesTheBucketAboveBurst`
#[tokio::test(start_paused = true)]
async fn refund_never_raises_the_bucket_above_burst() {
    let limiter = limiter(3, 10);
    let reservation = limiter.reserve("k").expect("the first reservation");
    advance(Duration::from_secs(60)).await;
    reservation.refund();
    assert_eq!(count_reserved(&limiter, "k"), 3);
}

/// Go: `TestRefund_SkipsAnEvictedKey`
#[tokio::test(start_paused = true)]
async fn refund_skips_an_evicted_key() {
    let limiter = limiter(3, 1);
    let reservation = limiter.reserve("a").expect("a reservation");
    advance(Duration::from_secs(1)).await;
    let _ = limiter.allow("b");
    reservation.refund();
    assert_eq!(limiter.len(), 1);
}

/// The retry is one refill.
#[test]
fn retry_after_is_the_refill() {
    assert_eq!(limiter(1, 1).retry_after(), Duration::from_secs(10));
}
