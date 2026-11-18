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

//! The Go enroll-limiter tests (`internal/server/enroll_limiter_test.go`), ported.

use std::time::Duration;

use super::*;
use crate::clientip::tests::{forwarded, peer, resolver};

/// One attempt per client, never refilled within a test.
fn limiter(trusted: &[&str]) -> EnrollLimiter {
    EnrollLimiter::with_config(
        resolver(trusted),
        Config {
            burst: 1,
            refill: Duration::from_secs(3600),
            max_keys: 8,
        },
    )
}

fn allow(limiter: &EnrollLimiter, remote_addr: &str, forwarded_for: &str) -> bool {
    let lines: &[&str] = if forwarded_for.is_empty() {
        &[]
    } else {
        &[forwarded_for]
    };
    limiter.allow_enroll(peer(remote_addr), &forwarded(lines))
}

/// Go: `TestEnrollLimiter_SpoofedForwardedHeaderFromUntrustedPeer`
#[test]
fn spoofed_forwarded_header_from_untrusted_peer() {
    let limiter = limiter(&["10.0.0.0/24"]);
    assert!(
        allow(&limiter, "198.51.100.7:1000", "203.0.113.1"),
        "first attempt refused"
    );
    // A different claimed client from the same untrusted peer is still that peer.
    assert!(
        !allow(&limiter, "198.51.100.7:1001", "203.0.113.2"),
        "a spoofed X-Forwarded-For bought an untrusted peer a fresh bucket"
    );
}

/// Go: `TestEnrollLimiter_SharedTrustedProxy`
#[test]
fn shared_trusted_proxy() {
    let limiter = limiter(&["10.0.0.0/24"]);
    assert!(allow(&limiter, "10.0.0.2:1000", "203.0.113.1"));
    // Each forwarded client has its own bucket behind a trusted proxy...
    assert!(
        allow(&limiter, "10.0.0.2:1001", "203.0.113.2"),
        "a second client behind the same proxy was throttled by the first"
    );
    // ...and the same client is counted as itself however it reaches the proxy.
    assert!(
        !allow(&limiter, "10.0.0.2:1002", "203.0.113.1"),
        "the first client was not throttled on its second attempt"
    );
}

/// Go: `TestEnrollLimiter_IPv6CountedPerSlash64`
#[test]
fn ipv6_counted_per_slash64() {
    let limiter = limiter(&[]);
    assert!(allow(&limiter, "[2001:db8:1:2::1]:1000", ""));
    assert!(
        !allow(&limiter, "[2001:db8:1:2:ffff::9]:1000", ""),
        "another address in the same /64 got a fresh bucket"
    );
    assert!(
        allow(&limiter, "[2001:db8:1:3::1]:1000", ""),
        "a different /64 was throttled"
    );
}

/// Go: `TestEnrollLimiter_Eviction`
#[test]
fn eviction() {
    let limiter = limiter(&[]);
    for last in 0..64 {
        let _ = allow(&limiter, &format!("192.0.2.{last}:1000"), "");
    }
    assert!(
        limiter.limiter.len() <= 8,
        "tracking {} clients",
        limiter.limiter.len()
    );
}

/// Go: `TestEnrollLimiter_UnparseablePeerSharesOneBucket`
#[test]
fn unparseable_peer_shares_one_bucket() {
    let limiter = limiter(&[]);
    assert!(allow(&limiter, "garbage", ""), "first attempt refused");
    assert!(
        !allow(&limiter, "more-garbage", ""),
        "an unparseable peer escaped the shared bucket"
    );
}

/// Go: `TestEnrollLimiter_RetryAfterIsTheRefill`
#[test]
fn retry_after_is_the_refill() {
    assert_eq!(limiter(&[]).retry_after(), Duration::from_secs(3600));
    assert_eq!(
        EnrollLimiter::new(Resolver::default()).retry_after(),
        Duration::from_secs(30)
    );
}
