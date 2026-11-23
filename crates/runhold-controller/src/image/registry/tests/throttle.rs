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
//! The per-host 429 backoff and its stores (`throttle_test.go`, `backoffstore_db_test.go`).

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicUsize, Ordering};

use clock::{Clock, FakeClock};
use jiff::{SignedDuration, Timestamp};
use serde_json::json;
use tokio::sync::Notify;

use super::super::testing::{Reply, Seen, handler};
use super::super::{
    BackoffState, BackoffStore, Client, DbBackoffStore, Error, Kind, MemoryBackoffStore, OpClass,
};
use super::{FakeRegistry, Stub, client_with, linux, push_small, reference, start};

/// Answers every tag-list request with 429 until allowed, counting those that reached it (Go's
/// `tagLimitServer`).
#[derive(Debug, Clone, Default)]
struct TagLimit {
    retry_after: String,
    requests: Arc<AtomicUsize>,
    allow: Arc<AtomicBool>,
}

impl TagLimit {
    fn retrying_after(retry_after: &str) -> Self {
        Self {
            retry_after: retry_after.to_owned(),
            ..Self::default()
        }
    }

    fn requests(&self) -> usize {
        self.requests.load(Ordering::SeqCst)
    }

    fn answer(&self, seen: &Seen) -> Reply {
        if seen.path == "/v2/" {
            return Reply::status(200);
        }
        self.requests.fetch_add(1, Ordering::SeqCst);
        if self.allow.load(Ordering::SeqCst) {
            return Reply::json(200, &json!({"name": "test/app", "tags": ["1.0.0"]}));
        }
        let reply = Reply::status(429);
        if self.retry_after.is_empty() {
            reply
        } else {
            reply.header("Retry-After", &self.retry_after)
        }
    }
}

/// A client whose clock and backoff store the test holds, against `server` (Go's
/// `throttleFixture`).
struct Fixture {
    client: Client,
    store: Arc<MemoryBackoffStore>,
    clock: Arc<FakeClock>,
    host: String,
    _stub: Stub,
}

impl Fixture {
    async fn new(server: &TagLimit) -> Self {
        let server = server.clone();
        let stub = Stub::start(handler(move |seen| {
            let reply = server.answer(&seen);
            async move { reply }
        }))
        .await;
        Self::over(stub)
    }

    fn over(stub: Stub) -> Self {
        let store = Arc::new(MemoryBackoffStore::new());
        let clock = Arc::new(FakeClock::new(start()));
        Self {
            client: client_with(&store, &clock),
            store,
            clock,
            host: stub.host(),
            _stub: stub,
        }
    }

    async fn list_tags(&self) -> Result<Vec<String>, Error> {
        self.client
            .list_tags(&reference(&format!("{}/test/app:1.0.0", self.host)))
            .await
    }

    async fn state(&self, class: OpClass) -> Option<BackoffState> {
        self.store.get(&self.host, class).await.unwrap()
    }

    fn now_plus(&self, seconds: i64) -> Timestamp {
        self.clock.now() + SignedDuration::from_secs(seconds)
    }
}

/// Go: `TestThrottle_BacksOffAfter429`
#[tokio::test]
async fn throttle_backs_off_after_429() {
    let server = TagLimit::default();
    let fixture = Fixture::new(&server).await;

    let error = fixture.list_tags().await.unwrap_err();
    assert_eq!(error.kind(), Kind::RateLimited, "{error}");
    assert_eq!(server.requests(), 1);

    let error = fixture.list_tags().await.unwrap_err();
    assert!(error.is_host_backoff(), "{error}");
    assert_eq!(
        error.kind(),
        Kind::RateLimited,
        "backoff keeps the rate_limited class"
    );
    assert_eq!(
        server.requests(),
        1,
        "a backed-off host must not be contacted"
    );

    let state = fixture.state(OpClass::Tags).await.expect("a backoff");
    assert_eq!(state.attempt, 1);
    assert_eq!(state.next_attempt_at, fixture.now_plus(30));
}

/// Go: `TestThrottle_DoublesPerConsecutive429`
#[tokio::test]
async fn throttle_doubles_per_consecutive_429() {
    let server = TagLimit::default();
    let fixture = Fixture::new(&server).await;

    fixture.list_tags().await.unwrap_err();
    let first = fixture.state(OpClass::Tags).await.expect("a backoff");
    assert_eq!(first.next_attempt_at, fixture.now_plus(30));

    fixture.clock.advance(SignedDuration::from_secs(31));
    fixture.list_tags().await.unwrap_err();
    let second = fixture.state(OpClass::Tags).await.expect("a backoff");
    assert_eq!(second.attempt, 2);
    assert_eq!(second.next_attempt_at, fixture.now_plus(60));
    assert_eq!(server.requests(), 2);
}

/// Go: `TestThrottle_HonorsRetryAfterSeconds`
#[tokio::test]
async fn throttle_honors_retry_after_seconds() {
    let server = TagLimit::retrying_after("5");
    let fixture = Fixture::new(&server).await;

    fixture.list_tags().await.unwrap_err();
    let state = fixture.state(OpClass::Tags).await.expect("a backoff");
    assert_eq!(state.next_attempt_at, fixture.now_plus(5));

    fixture.clock.advance(SignedDuration::from_secs(4));
    assert!(fixture.list_tags().await.unwrap_err().is_host_backoff());
    assert_eq!(server.requests(), 1);

    fixture.clock.advance(SignedDuration::from_secs(2));
    fixture.list_tags().await.unwrap_err();
    assert_eq!(
        server.requests(),
        2,
        "the host may be contacted once the wait is over"
    );
}

/// Go: `TestThrottle_HonorsRetryAfterHTTPDate`
#[tokio::test]
async fn throttle_honors_retry_after_http_date() {
    // start() plus 90 s in `http.TimeFormat`.
    let server = TagLimit::retrying_after("Thu, 01 Jan 2026 00:01:30 GMT");
    let fixture = Fixture::new(&server).await;

    fixture.list_tags().await.unwrap_err();
    let state = fixture.state(OpClass::Tags).await.expect("a backoff");
    assert_eq!(state.next_attempt_at, fixture.now_plus(90));
}

/// Go: `TestThrottle_SuccessClearsBackoff`
#[tokio::test]
async fn throttle_success_clears_backoff() {
    let server = TagLimit::default();
    let fixture = Fixture::new(&server).await;

    fixture.list_tags().await.unwrap_err();
    fixture.clock.advance(SignedDuration::from_secs(31));
    server.allow.store(true, Ordering::SeqCst);

    fixture.list_tags().await.unwrap();
    assert!(
        fixture.state(OpClass::Tags).await.is_none(),
        "a success must clear the backoff it outlived"
    );
}

/// Go: `TestThrottle_ClassIsolation`
#[tokio::test]
async fn throttle_class_isolation() {
    let registry = FakeRegistry::default();
    let limited = TagLimit::default();
    let manifest_requests = Arc::new(AtomicUsize::new(0));
    let stub = {
        let (registry, limited, counted) = (
            registry.clone(),
            limited.clone(),
            Arc::clone(&manifest_requests),
        );
        Stub::start(handler(move |seen| {
            let reply = if seen.path.ends_with("/tags/list") {
                limited.answer(&seen)
            } else {
                if seen.path.contains("/manifests/") && seen.method == "GET" {
                    counted.fetch_add(1, Ordering::SeqCst);
                }
                registry.answer(&seen)
            };
            async move { reply }
        }))
        .await
    };
    push_small(&registry, "test/app", "1.0.0");
    let fixture = Fixture::over(stub);

    assert_eq!(
        fixture.list_tags().await.unwrap_err().kind(),
        Kind::RateLimited
    );
    assert!(
        fixture.list_tags().await.unwrap_err().is_host_backoff(),
        "tag listing is backed off"
    );

    fixture
        .client
        .resolve_digest(
            &reference(&format!("{}/test/app:1.0.0", fixture.host)),
            &linux("amd64"),
        )
        .await
        .expect("digest resolution must be unaffected by a tag-listing backoff");
    assert_eq!(
        manifest_requests.load(Ordering::SeqCst),
        1,
        "the digest request must reach the registry"
    );
    assert!(fixture.state(OpClass::Manifests).await.is_none());
}

/// Go: `TestThrottle_StaleSuccessDoesNotClearNewerBackoff`
#[tokio::test]
async fn throttle_stale_success_does_not_clear_newer_backoff() {
    let (entered, release) = (Arc::new(Notify::new()), Arc::new(Notify::new()));
    let limited = TagLimit::default();
    let stub = {
        let (entered, release, limited) =
            (Arc::clone(&entered), Arc::clone(&release), limited.clone());
        Stub::start(handler(move |seen| {
            let (entered, release, limited) =
                (Arc::clone(&entered), Arc::clone(&release), limited.clone());
            async move {
                if seen.path == "/v2/" {
                    return Reply::status(200);
                }
                if seen.path.starts_with("/v2/slow/") {
                    entered.notify_one();
                    release.notified().await;
                    return Reply::json(200, &json!({"name": "slow/app", "tags": ["1.0.0"]}));
                }
                limited.answer(&seen)
            }
        }))
        .await
    };
    let fixture = Fixture::over(stub);
    let slow = reference(&format!("{}/slow/app:1.0.0", fixture.host));
    let fast = reference(&format!("{}/fast/app:1.0.0", fixture.host));

    let slow_listing = fixture.client.list_tags(&slow);
    let racing = async {
        entered.notified().await;
        // The 429 comes after the slow request started, so it is the newer fact.
        fixture.clock.advance(SignedDuration::from_secs(1));
        let error = fixture.client.list_tags(&fast).await.unwrap_err();
        assert_eq!(error.kind(), Kind::RateLimited, "{error}");
        let before = fixture.state(OpClass::Tags).await.expect("a backoff");
        release.notify_one();
        before
    };
    let (slow_result, before) = tokio::join!(slow_listing, racing);
    slow_result.expect("the slow listing succeeds");

    let after = fixture
        .state(OpClass::Tags)
        .await
        .expect("a success that started before the 429 must not clear it");
    assert_eq!(before, after);
}

/// The store contract both stores answer (`TestBackoffStore_ClearOlderThan`): a request that
/// started at the instant the backoff was set is not older, and classes are separate keys.
async fn clear_older_than_contract(store: &dyn BackoffStore) {
    let base = start();
    let state = BackoffState {
        attempt: 1,
        next_attempt_at: base + SignedDuration::from_mins(1),
        set_at: base,
        last_error: "registry returned 429".to_owned(),
    };
    store
        .set("example.com", OpClass::Tags, state)
        .await
        .unwrap();

    store
        .clear_older_than("example.com", OpClass::Tags, base)
        .await
        .unwrap();
    assert!(
        store
            .get("example.com", OpClass::Tags)
            .await
            .unwrap()
            .is_some(),
        "a request that started at the same instant is not older"
    );

    let later = base + SignedDuration::from_hours(1);
    store
        .clear_older_than("example.com", OpClass::Manifests, later)
        .await
        .unwrap();
    assert!(
        store
            .get("example.com", OpClass::Tags)
            .await
            .unwrap()
            .is_some(),
        "clearing one class must not touch another"
    );

    store
        .clear_older_than("example.com", OpClass::Tags, later)
        .await
        .unwrap();
    assert!(
        store
            .get("example.com", OpClass::Tags)
            .await
            .unwrap()
            .is_none(),
        "a request that started after the backoff was set clears it"
    );
}

/// Go: `TestBackoffStore_ClearOlderThan`
#[tokio::test]
async fn backoff_store_clear_older_than() {
    clear_older_than_contract(&MemoryBackoffStore::new()).await;
    clear_older_than_contract(&DbBackoffStore::new(crate::db::testing::memory().await)).await;
}

/// Go: `TestDBBackoffStore_RoundTrip`
#[tokio::test]
async fn db_backoff_store_round_trip() {
    let store = DbBackoffStore::new(crate::db::testing::memory().await);
    assert!(
        store
            .get("docker.io", OpClass::Tags)
            .await
            .unwrap()
            .is_none(),
        "an unknown host is not backed off, and that is not an error"
    );

    let set_at: Timestamp = "2026-01-01T00:00:00.5Z".parse().unwrap();
    let state = BackoffState {
        attempt: 2,
        next_attempt_at: set_at + SignedDuration::from_mins(1),
        set_at,
        last_error: "registry returned 429".to_owned(),
    };
    store
        .set("docker.io", OpClass::Tags, state.clone())
        .await
        .unwrap();
    let got = store
        .get("docker.io", OpClass::Tags)
        .await
        .unwrap()
        .expect("the backoff");
    assert_eq!(
        got, state,
        "sub-second precision must survive the round trip"
    );
    assert!(
        store
            .get("docker.io", OpClass::Manifests)
            .await
            .unwrap()
            .is_none()
    );

    store
        .clear_older_than(
            "docker.io",
            OpClass::Tags,
            set_at - SignedDuration::from_millis(500),
        )
        .await
        .unwrap();
    assert!(
        store
            .get("docker.io", OpClass::Tags)
            .await
            .unwrap()
            .is_some(),
        "a stale success must not clear a newer backoff"
    );
    store
        .clear_older_than(
            "docker.io",
            OpClass::Tags,
            set_at + SignedDuration::from_millis(1),
        )
        .await
        .unwrap();
    assert!(
        store
            .get("docker.io", OpClass::Tags)
            .await
            .unwrap()
            .is_none(),
        "a success that started after the 429 clears it"
    );
}
