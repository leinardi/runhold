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

//! The Go failed-authentication limiter tests (`internal/server/failed_auth_limiter_test.go`),
//! ported; the ones that went through `localadmin.Middleware` run through the local-admin check.

use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use tempfile::TempDir;

use super::*;
use crate::auth::local_admin::LocalAdmin;
use crate::auth::tests::{TestRequest, capture_logs, hash_of, write_file};
use crate::auth::{Denial, Identity};
use crate::clientip::tests::resolver;

/// A gate that never refills within a test.
fn limiter(
    burst: u32,
    max_keys: usize,
    max_in_flight: usize,
    trusted: &[&str],
) -> FailedAuthLimiter {
    FailedAuthLimiter::with_config(
        resolver(trusted),
        Config {
            burst,
            refill: Duration::from_secs(3600),
            max_keys,
        },
        max_in_flight,
    )
}

fn auth_request(remote_addr: &str, forwarded_for: &str) -> TestRequest {
    let request = TestRequest::from(remote_addr).path("/api/me");
    if forwarded_for.is_empty() {
        request
    } else {
        request.header("x-forwarded-for", forwarded_for)
    }
}

/// Admits one expensive attempt and fails it, reporting whether it was admitted.
fn fail_once(limiter: &FailedAuthLimiter, request: &TestRequest) -> bool {
    match limiter.admit(&request.view(), AuthMode::LocalAdmin, Cost::Expensive) {
        Ok(attempt) => {
            attempt.failed(Reason::BadPassword);
            true
        }
        Err(_) => false,
    }
}

fn hash_file() -> (TempDir, PathBuf) {
    write_file(hash_of("hunter2").as_bytes())
}

fn local_admin(
    path: &Path,
    gate: FailedAuthLimiter,
    compare: impl Fn(&[u8], &[u8]) -> bool + Send + Sync + 'static,
) -> LocalAdmin {
    LocalAdmin::with_compare(path, Arc::new(gate), Arc::new(compare))
}

/// Go: `TestFailedAuthLimiter_SpoofedForwardedHeaderFromUntrustedPeer`
#[test]
fn spoofed_forwarded_header_from_untrusted_peer() {
    let limiter = limiter(1, 8, 4, &["10.0.0.0/24"]);
    assert!(fail_once(
        &limiter,
        &auth_request("198.51.100.7:1000", "203.0.113.1")
    ));
    // A different claimed client from the same untrusted peer is still that peer.
    let refusal = limiter
        .admit(
            &auth_request("198.51.100.7:1001", "203.0.113.2").view(),
            AuthMode::LocalAdmin,
            Cost::Expensive,
        )
        .expect_err("a spoofed X-Forwarded-For bought an untrusted peer a fresh bucket");
    assert_eq!(refusal.reason, Reason::Throttled);
    assert_eq!(refusal.retry_after, Duration::from_secs(3600));
}

/// Go: `TestFailedAuthLimiter_EvictsKeys`
#[test]
fn evicts_keys() {
    let limiter = limiter(1, 2, 4, &[]);
    for last in 1..=5 {
        let _ = fail_once(
            &limiter,
            &auth_request(&format!("198.51.100.{last}:1000"), ""),
        );
    }
    assert!(
        limiter.tracked_clients() <= 2,
        "tracking {}",
        limiter.tracked_clients()
    );
}

/// Go: `TestFailedAuthLimiter_SuccessRefunds`
#[test]
fn success_refunds() {
    let limiter = limiter(1, 8, 4, &[]);
    let request = auth_request("198.51.100.7:1000", "");
    for _ in 0..3 {
        limiter
            .admit(&request.view(), AuthMode::LocalAdmin, Cost::Expensive)
            .expect("refused after successes")
            .succeeded();
    }
}

/// Go: `TestFailedAuthLimiter_GlobalBound`
#[test]
fn global_bound() {
    let limiter = limiter(1, 8, 1, &[]);
    let held = limiter
        .admit(
            &auth_request("198.51.100.1:1000", "").view(),
            AuthMode::LocalAdmin,
            Cost::Expensive,
        )
        .expect("the first attempt");
    let other = auth_request("198.51.100.2:1000", "");
    let refusal = limiter
        .admit(&other.view(), AuthMode::LocalAdmin, Cost::Expensive)
        .expect_err("an attempt past the global bound");
    assert_eq!(
        refusal,
        Refusal {
            reason: Reason::Busy,
            retry_after: BUSY_RETRY_AFTER,
        }
    );
    // The busy refusal gave the token back, so the same client's only token is still there,
    // and a cheap attempt takes no slot.
    let cheap = limiter
        .admit(&other.view(), AuthMode::ApiTokens, Cost::Cheap)
        .expect("a cheap attempt while the bound was full");
    cheap.failed(Reason::UnknownToken);
    held.failed(Reason::BadPassword);
    assert!(
        fail_once(&limiter, &auth_request("198.51.100.3:1000", "")),
        "the slot was not released when the attempt ended"
    );
}

/// Go: `TestFailedAuth_ConcurrentGuessesOnOneKeyCompareAtMostBurst`
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn concurrent_guesses_on_one_key_compare_at_most_burst() {
    const BURST: u32 = 3;
    const CALLERS: usize = 50;
    let (_dir, path) = hash_file();
    let compares = Arc::new(AtomicUsize::new(0));
    let counted = Arc::clone(&compares);
    let check = local_admin(&path, limiter(BURST, 8, CALLERS, &[]), move |_, _| {
        counted.fetch_add(1, Ordering::SeqCst);
        false
    });
    let answers = guess_concurrently(&check, CALLERS, |_| "198.51.100.7:1000".to_owned()).await;
    let ran = compares.load(Ordering::SeqCst);
    assert!(ran <= BURST as usize, "{ran} comparisons for one client");
    let denied = answers
        .iter()
        .filter(|answer| matches!(answer, Err(Denial::Unauthenticated { .. })))
        .count();
    let refused = answers
        .iter()
        .filter(|answer| matches!(answer, Err(Denial::Refused(_))))
        .count();
    assert_eq!(
        (denied, refused),
        (ran, CALLERS - ran),
        "one 401 per comparison, 429 for the rest"
    );
}

/// Go: `TestFailedAuth_SprayedKeysNeverExceedTheGlobalBound`
#[tokio::test(flavor = "multi_thread", worker_threads = 4)]
async fn sprayed_keys_never_exceed_the_global_bound() {
    const BOUND: usize = 4;
    const CALLERS: usize = 40;
    let (_dir, path) = hash_file();
    let active = Arc::new(AtomicUsize::new(0));
    let peak = Arc::new(AtomicUsize::new(0));
    let release = Arc::new(tokio::sync::Semaphore::new(0));
    let check = {
        let (active, peak, release) =
            (Arc::clone(&active), Arc::clone(&peak), Arc::clone(&release));
        local_admin(&path, limiter(10, CALLERS, BOUND, &[]), move |_, _| {
            let now = active.fetch_add(1, Ordering::SeqCst) + 1;
            peak.fetch_max(now, Ordering::SeqCst);
            let permit = tokio::runtime::Handle::current().block_on(release.acquire());
            drop(permit);
            active.fetch_sub(1, Ordering::SeqCst);
            false
        })
    };
    let returned = Arc::new(AtomicUsize::new(0));
    let guesses = {
        let (check, returned) = (check.clone(), Arc::clone(&returned));
        tokio::spawn(async move {
            guess_concurrently_counting(
                &check,
                CALLERS,
                |index| format!("198.51.{}.{}:1000", index / 250, index % 250 + 1),
                &returned,
            )
            .await
        })
    };
    let mut settled = false;
    for _ in 0..2000 {
        if returned.load(Ordering::SeqCst) + active.load(Ordering::SeqCst) == CALLERS {
            settled = true;
            break;
        }
        tokio::time::sleep(Duration::from_millis(5)).await;
    }
    assert!(settled, "every guess refused or held in a comparison");
    let peaked = peak.load(Ordering::SeqCst);
    assert!(
        peaked <= BOUND,
        "{peaked} comparisons at once across sprayed keys"
    );
    release.add_permits(CALLERS);
    let answers = guesses.await.expect("the guesses");
    let refused = answers
        .iter()
        .filter(|answer| matches!(answer, Err(Denial::Refused(_))))
        .count();
    assert_eq!(
        refused,
        CALLERS - peaked,
        "429 for every guess past the bound"
    );
}

async fn guess_concurrently(
    check: &LocalAdmin,
    callers: usize,
    peer: impl Fn(usize) -> String,
) -> Vec<Result<Identity, Denial>> {
    guess_concurrently_counting(check, callers, peer, &Arc::new(AtomicUsize::new(0))).await
}

/// Sends `callers` distinct wrong passwords at once, released together; `returned` counts the
/// answers that were not a comparison's.
async fn guess_concurrently_counting(
    check: &LocalAdmin,
    callers: usize,
    peer: impl Fn(usize) -> String,
    returned: &Arc<AtomicUsize>,
) -> Vec<Result<Identity, Denial>> {
    let start = Arc::new(tokio::sync::Barrier::new(callers));
    let mut guesses = tokio::task::JoinSet::new();
    for index in 0..callers {
        // Each guess is distinct: identical concurrent requests share one comparison.
        let request = auth_request(&peer(index), "").basic("admin", &format!("guess-{index}"));
        let (check, start, returned) = (check.clone(), Arc::clone(&start), Arc::clone(returned));
        guesses.spawn(async move {
            start.wait().await;
            let answer = check.authenticate(&request.view()).await;
            if !matches!(answer, Err(Denial::Unauthenticated { .. })) {
                returned.fetch_add(1, Ordering::SeqCst);
            }
            answer
        });
    }
    let mut answers = Vec::with_capacity(callers);
    while let Some(answer) = guesses.join_next().await {
        answers.push(answer.expect("a guess"));
    }
    answers
}

/// Go: `TestFailedAuth_VerifiedPasswordIsServedWhileItsKeyIsExhausted`
#[tokio::test]
async fn verified_password_is_served_while_its_key_is_exhausted() {
    let (_dir, path) = hash_file();
    let compares = Arc::new(AtomicUsize::new(0));
    let counted = Arc::clone(&compares);
    let check = local_admin(&path, limiter(2, 8, 4, &[]), move |hash, password| {
        counted.fetch_add(1, Ordering::SeqCst);
        crate::auth::local_admin::bcrypt_matches(hash, password)
    });
    let send = |password: &'static str| {
        let check = check.clone();
        async move {
            check
                .authenticate(
                    &auth_request("198.51.100.7:1000", "")
                        .basic("admin", password)
                        .view(),
                )
                .await
        }
    };
    assert!(send("hunter2").await.is_ok(), "the first login");
    for _ in 0..2 {
        let _ = send("typo").await;
    }
    assert!(
        matches!(send("typo").await, Err(Denial::Refused(_))),
        "the key is not exhausted"
    );
    for _ in 0..10 {
        assert!(
            send("hunter2").await.is_ok(),
            "a poll with the verified password"
        );
    }
    assert_eq!(compares.load(Ordering::SeqCst), 3, "one login, two typos");
}

/// Go: `TestFailedAuthLimiter_LogsFailuresWithoutTheCredential`
#[tokio::test]
async fn logs_failures_without_the_credential() {
    let (logs, _guard) = capture_logs();
    let (_dir, path) = hash_file();
    let check = LocalAdmin::new(&path, Arc::new(limiter(2, 8, 4, &[])));
    for _ in 0..6 {
        let request = auth_request("198.51.100.7:1000", "").basic("operator", "s3cret-guess");
        let _ = check.authenticate(&request.view()).await;
    }
    let text = logs.text();
    let lines: Vec<&str> = text.lines().collect();
    assert_eq!(lines.len(), 3, "{lines:?}");
    assert!(
        lines[0].ends_with(
            "authentication failed mode=local_admin client=198.51.100.7 method=GET path=/api/me reason=bad_password"
        ),
        "{:?}",
        lines[0]
    );
    assert!(lines[2].ends_with("reason=throttled"), "{:?}", lines[2]);
    for line in lines {
        assert!(
            !line.contains("operator") && !line.contains("s3cret"),
            "{line:?}"
        );
    }
}

/// Go's limits: ten failures, then one every six seconds, for 4096 clients; four comparisons at
/// once; a busy refusal retried after a second.
#[test]
fn the_limits_are_gos() {
    assert_eq!(
        CONFIG,
        Config {
            burst: 10,
            refill: Duration::from_secs(6),
            max_keys: 4096,
        }
    );
    assert_eq!(MAX_IN_FLIGHT, 4);
    assert_eq!(BUSY_RETRY_AFTER, Duration::from_secs(1));
    let limiter = FailedAuthLimiter::new(Resolver::default());
    let refusal = (0..=10)
        .find_map(|_| {
            limiter
                .admit(
                    &auth_request("198.51.100.7:1000", "").view(),
                    AuthMode::ApiTokens,
                    Cost::Cheap,
                )
                .map(|attempt| attempt.failed(Reason::UnknownToken))
                .err()
        })
        .expect("the eleventh failure is refused");
    assert_eq!(refusal.retry_after, Duration::from_secs(6));
}
