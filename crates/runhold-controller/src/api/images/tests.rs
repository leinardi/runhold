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

//! The image routes' handler tests (`internal/api/images`): the end-of-scan-run diagnostics a
//! manual full sweep owes, and the failed refresh feed's Compose identity.
//!
//! Go's fake checkers become an engine over a database of its own: an empty one is the no-op
//! checker (the sweep finds nothing to check), one without a `services` table is the failing
//! one, and a recording registry stands in for a checker that notes when it ran. The handler's
//! own database, which the diagnostics read, holds the seeded rows either way.

use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use axum::body::Body;
use futures_util::future::BoxFuture;
use http::HeaderMap;
use runhold_protocol::image::Ref;
use runhold_protocol::platform::Platform;
use sqlx::SqlitePool;

use super::{Handler, ScanRunDiagnostics};
use crate::api::testing::{Read, read};
use crate::auth::tests::capture_logs;
use crate::db::repo::image_checks::{self, UpsertImageCheck};
use crate::db::repo::image_update_history::{self, ImageUpdateHistory};
use crate::db::repo::services::{self, UpsertService};
use crate::db::testing::memory;
use crate::eventbus::{Bus, EventType, Subscription};
use crate::hub::testing::test_clock;
use crate::image::check::testing::FakeRegistry;
use crate::image::check::{Engine, Registry};
use crate::image::registry::{self, Kind, RemoteDigest};
use crate::logger::tests::Buffer;

/// The warning a configured host no tracked image uses logs.
const UNMATCHED_HOST: &str = "matches no tracked image";
/// How long a test waits for an event already published.
const WAIT: Duration = Duration::from_secs(2);

/// Seeds a replicated service `service_id` running `image_ref` (`apitest.SeedService`).
async fn seed_service(db: &SqlitePool, service_id: &str, image_ref: &str) {
    services::upsert_service_rows(
        db,
        &UpsertService {
            service_id: service_id.to_owned(),
            name: "app".to_owned(),
            mode: "replicated".to_owned(),
            image_ref: image_ref.to_owned(),
            collected_at: "2026-11-18T10:00:00Z".to_owned(),
            ..UpsertService::default()
        },
    )
    .await
    .expect("seed service");
}

/// A check row of `image_ref` that never succeeded, so it is stale at any threshold.
async fn seed_stale_check(db: &SqlitePool, image_ref: &str) {
    image_checks::upsert_image_check(
        db,
        &UpsertImageCheck {
            image_ref: image_ref.to_owned(),
            platform: "linux/amd64".to_owned(),
            last_check_at: 100,
            ..UpsertImageCheck::default()
        },
    )
    .await
    .expect("upsert image check");
}

/// An engine over `db`, resolving through `registry`.
fn engine(db: &SqlitePool, registry: Arc<dyn Registry>) -> Arc<Engine> {
    Arc::new(Engine::new(
        db.clone(),
        registry,
        None,
        runhold_protocol::labels::Defaults::default(),
        test_clock(),
        Arc::new(crate::metrics::Noop),
    ))
}

/// The no-op checker (`noopChecker`): an engine over a database tracking nothing, so its sweep
/// returns at once and writes nothing the handler's database holds.
async fn noop_engine() -> Arc<Engine> {
    engine(
        &memory().await,
        FakeRegistry::answering(RemoteDigest::default()),
    )
}

/// The handler over `db` checking with `engine`, its diagnostics publishing on `bus` with a
/// one-hour threshold and comparing `hosts`, each under `budget` (`SetScanRunDiagnostics`).
fn handler(
    db: &SqlitePool,
    engine: Arc<Engine>,
    bus: Option<Bus>,
    hosts: &[&str],
    budget: Duration,
) -> Handler {
    Handler::new(
        db.clone(),
        engine,
        ScanRunDiagnostics {
            bus,
            stale_after: Duration::from_hours(1),
            registry_hosts: hosts.iter().map(|host| (*host).to_owned()).collect(),
            budget,
            clock: test_clock(),
        },
        crate::http::body::DEADLINE,
    )
}

/// `POST /api/images/check` with no body: the full-sweep branch.
async fn full_sweep(handler: &Handler) -> Read {
    read(handler.check_all(&HeaderMap::new(), Body::empty()).await).await
}

/// Whether an `image_check.stale` event reaches `subscription` within [`WAIT`].
async fn stale_event_arrives(subscription: &mut Subscription) -> bool {
    tokio::time::timeout(WAIT, async {
        while let Some(event) = subscription.recv().await {
            if event.event_type == EventType::ImageCheckStale {
                return true;
            }
        }
        false
    })
    .await
    .unwrap_or(false)
}

/// Go: `TestCheckAll_FullSweep_PublishesImageCheckStale`
///
/// A manual full sweep is a scan run, so it publishes the stale checks as the scheduled job and
/// the startup sweep do.
#[tokio::test]
async fn check_all_full_sweep_publishes_image_check_stale() {
    const TRACKED: &str = "ghcr.io/acme/app:latest";
    let db = memory().await;
    seed_service(&db, "svc-1", TRACKED).await;
    // The no-op sweep writes nothing, so this row is what the stale checks must find.
    seed_stale_check(&db, TRACKED).await;
    let bus = Bus::new();
    let mut subscription = bus.subscribe();
    let handler = handler(
        &db,
        noop_engine().await,
        Some(bus.clone()),
        &[],
        super::DEFAULT_DIAGNOSTIC_BUDGET,
    );

    let answer = full_sweep(&handler).await;

    assert_eq!(answer.status, 200, "{answer:?}");
    assert!(
        stale_event_arrives(&mut subscription).await,
        "expected an image_check.stale event from the full-sweep branch, none arrived"
    );
}

/// Go: `TestCheckAll_FullSweep_WarnsUnmatchedRegistryHost`
///
/// The manual full sweep also runs the unmatched-registry-host check (images.md §9.10.1).
#[tokio::test]
async fn check_all_full_sweep_warns_unmatched_registry_host() {
    let (logs, _guard) = capture_logs();
    let db = memory().await;
    seed_service(&db, "svc-1", "nginx:latest").await;
    let handler = handler(
        &db,
        noop_engine().await,
        Some(Bus::new()),
        &["ghrc.io"],
        super::DEFAULT_DIAGNOSTIC_BUDGET,
    );

    let answer = full_sweep(&handler).await;

    assert_eq!(answer.status, 200, "{answer:?}");
    let logged = logs.text();
    assert!(
        logged.contains(UNMATCHED_HOST),
        "expected an unmatched-registry-host warning from the full sweep, got: {logged}"
    );
}

/// Go: `TestCheckAll_FullSweep_WarnsUnmatchedRegistryHost_EvenWhenCheckAllFails`
///
/// A sweep that fails outright still runs the unmatched-host check: it depends on nothing the
/// sweep produced, so a registry or infrastructure failure must not suppress it.
#[tokio::test]
async fn check_all_full_sweep_warns_unmatched_registry_host_even_when_check_all_fails() {
    let (logs, _guard) = capture_logs();
    let db = memory().await;
    seed_service(&db, "svc-1", "nginx:latest").await;
    // The failing checker: its database cannot list services, the one failure a sweep returns.
    let broken = memory().await;
    sqlx::query("DROP TABLE services")
        .execute(&broken)
        .await
        .expect("drop services");
    let failing = engine(&broken, FakeRegistry::answering(RemoteDigest::default()));
    let handler = handler(
        &db,
        failing,
        Some(Bus::new()),
        &["ghrc.io"],
        super::DEFAULT_DIAGNOSTIC_BUDGET,
    );

    let answer = full_sweep(&handler).await;

    assert_eq!(answer.status, 500, "{answer:?}");
    let logged = logs.text();
    assert!(
        logged.contains(UNMATCHED_HOST),
        "expected the unmatched-registry-host warning although the sweep failed, got: {logged}"
    );
}

/// A registry noting, at each resolution, whether the unmatched-host warning was logged yet
/// (`orderTrackingChecker` and `orderTrackingHandler` in one): the resolution is the sweep's
/// work, so a `false` here and the warning in the logs afterwards put it after the sweep.
struct OrderRegistry {
    logs: Buffer,
    warned_at_resolve: Mutex<Vec<bool>>,
}

impl std::fmt::Debug for OrderRegistry {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("OrderRegistry")
            .finish_non_exhaustive()
    }
}

impl Registry for OrderRegistry {
    fn resolve_digest<'call>(
        &'call self,
        _reference: &'call Ref,
        _platform: &'call Platform,
    ) -> BoxFuture<'call, Result<RemoteDigest, registry::Error>> {
        let warned = self.logs.text().contains(UNMATCHED_HOST);
        self.warned_at_resolve
            .lock()
            .expect("the lock")
            .push(warned);
        Box::pin(async {
            Ok(RemoteDigest {
                digest: "sha256:aaaa".to_owned(),
                ..RemoteDigest::default()
            })
        })
    }
}

/// Go: `TestCheckAll_FullSweep_WarnsUnmatchedRegistryHost_AfterCheckAll`
///
/// The unmatched-host warning fires after the sweep returns, not before it: "a scan run" means
/// this attempt's outcome, not a snapshot taken before it started.
#[tokio::test]
async fn check_all_full_sweep_warns_unmatched_registry_host_after_check_all() {
    let (logs, _guard) = capture_logs();
    let db = memory().await;
    seed_service(&db, "svc-1", "nginx:latest").await;
    let registry = Arc::new(OrderRegistry {
        logs: logs.clone(),
        warned_at_resolve: Mutex::new(Vec::new()),
    });
    let handler = handler(
        &db,
        engine(&db, Arc::clone(&registry) as Arc<dyn Registry>),
        Some(Bus::new()),
        &["ghrc.io"],
        super::DEFAULT_DIAGNOSTIC_BUDGET,
    );

    let answer = full_sweep(&handler).await;

    assert_eq!(answer.status, 200, "{answer:?}");
    let resolves = registry.warned_at_resolve.lock().expect("the lock").clone();
    let logged = logs.text();
    assert!(
        !resolves.is_empty() && logged.contains(UNMATCHED_HOST),
        "expected both the sweep's registry work and the warning: resolves {resolves:?}, \
         logged {logged}"
    );
    assert!(
        !resolves.contains(&true),
        "the unmatched-host warning fired before the sweep's registry work: {resolves:?}"
    );
}

/// How long the slow sweep takes, against one diagnostic's budget (`slowSweep`,
/// `slowSweepBudget`): nearly three budgets.
const SLOW_SWEEP: Duration = Duration::from_millis(700);
/// See [`SLOW_SWEEP`].
const SLOW_SWEEP_BUDGET: Duration = Duration::from_millis(250);

/// A registry whose first resolution moves tokio's clock past [`SLOW_SWEEP`] before it fails
/// (`slowSweepChecker`). Pausing and advancing fires every timer a slow sweep would have
/// outlived without the test sleeping; time resumes before the diagnostics run, because their
/// reads wait on SQLite's worker thread, and a paused clock would jump to their budget then.
#[derive(Debug, Default)]
struct SlowRegistry {
    advanced: AtomicBool,
}

impl Registry for SlowRegistry {
    fn resolve_digest<'call>(
        &'call self,
        _reference: &'call Ref,
        _platform: &'call Platform,
    ) -> BoxFuture<'call, Result<RemoteDigest, registry::Error>> {
        Box::pin(async {
            if !self.advanced.swap(true, Ordering::SeqCst) {
                tokio::time::pause();
                tokio::time::advance(SLOW_SWEEP).await;
                tokio::time::resume();
            }
            // A failure leaves the row never succeeded, so the stale checks have one to find.
            Err(registry::Error::for_tests(Kind::Transport, "unreachable"))
        })
    }
}

/// Go: `TestCheckAll_SlowSweepStillDeliversTheDiagnostics`
///
/// Both end-of-scan-run diagnostics get their budget from the moment they start, not from the
/// moment the sweep did: after a sweep outlasting one budget, the unmatched-host warning is
/// logged and the stale checks read and publish, with none of their failure lines.
#[tokio::test]
async fn check_all_slow_sweep_still_delivers_the_diagnostics() {
    let (logs, _guard) = capture_logs();
    let db = memory().await;
    seed_service(&db, "svc-slow", "nginx:latest").await;
    let bus = Bus::new();
    let mut subscription = bus.subscribe();
    let handler = handler(
        &db,
        engine(&db, Arc::new(SlowRegistry::default())),
        Some(bus.clone()),
        &["ghcr.io"],
        SLOW_SWEEP_BUDGET,
    );

    let answer = full_sweep(&handler).await;

    assert_eq!(answer.status, 200, "{answer:?}");
    let logged = logs.text();
    assert!(
        logged.contains("configured registry host matches no tracked image"),
        "the unmatched-host warning never arrived; logged {logged}"
    );
    for unwanted in [
        "check configured registry hosts against tracked images failed",
        "list image checks for staleness detection failed",
        "list tracked images for staleness detection failed",
    ] {
        assert!(
            !logged.contains(unwanted),
            "a diagnostic failed instead of running ({unwanted:?}): its budget was spent by the \
             sweep; logged {logged}"
        );
    }
    // The stale checks ran all the way through: read the checks, the tracked images, published.
    assert!(
        stale_event_arrives(&mut subscription).await,
        "the stale checks published nothing after the slow sweep; logged {logged}"
    );
}

/// Go: `TestRefreshHistoryFailed_ComposeTargetOmitsServiceID`
///
/// A Compose run in the failed feed carries its generic identity and no `serviceId`, which a
/// client would resolve as a Swarm service; the Swarm run beside it keeps `serviceId`.
#[tokio::test]
async fn refresh_history_failed_compose_target_omits_service_id() {
    let db = memory().await;
    let started_at = test_clock().now().as_second();
    for (id, target_type, target_id, target_name, image_ref, outcome) in [
        (
            "run-compose",
            "compose_service",
            "cmp_media_web",
            "media/web",
            "registry.example/web:1",
            "timeout",
        ),
        (
            "run-service",
            "service",
            "svc-1",
            "api",
            "registry.example/api:1",
            "failed",
        ),
    ] {
        image_update_history::insert_image_update_run(
            &db,
            &ImageUpdateHistory {
                id: id.to_owned(),
                target_type: target_type.to_owned(),
                target_id: target_id.to_owned(),
                target_name: Some(target_name.to_owned()),
                image_ref: image_ref.to_owned(),
                outcome: outcome.to_owned(),
                actor: "scheduler".to_owned(),
                started_at,
                ..ImageUpdateHistory::default()
            },
        )
        .await
        .unwrap_or_else(|error| panic!("insert {id}: {error}"));
    }
    let handler = handler(
        &db,
        noop_engine().await,
        None,
        &[],
        super::DEFAULT_DIAGNOSTIC_BUDGET,
    );

    let answer = read(handler.refresh_history_failed().await).await;

    assert_eq!(answer.status, 200, "{answer:?}");
    let body = answer.json();
    let items = body["items"].as_array().expect("items");
    let by_id = |id: &str| {
        items
            .iter()
            .find(|item| item["id"] == id)
            .unwrap_or_else(|| panic!("{id} is missing from the feed: {items:?}"))
    };
    let compose = by_id("run-compose");
    assert_eq!(compose["targetType"], "compose_service", "{compose}");
    assert_eq!(compose["targetId"], "cmp_media_web", "{compose}");
    assert!(
        compose.get("serviceId").is_none(),
        "serviceId must be absent: a Compose workload has none: {compose}"
    );
    assert_eq!(compose["targetName"], "media/web", "{compose}");
    // The Swarm row alongside it still carries the field every existing client reads.
    let service = by_id("run-service");
    assert_eq!(service["serviceId"], "svc-1", "{service}");
}

/// A check by reference answers a local build sharing the reference with a pulled service: the
/// release pass answers for the service, and the local build's line carries no release object.
#[tokio::test]
async fn check_by_ref_lends_no_release_to_a_local_image() {
    use crate::db::repo::containers::UpsertContainer;
    use crate::image::check::TagLister;
    use crate::image::check::testing::{FakeTagLister, upsert_container};

    let db = memory().await;
    seed_service(&db, "svc-pulled", "nginx:1.2.3").await;
    upsert_container(
        &db,
        &UpsertContainer {
            container_id: "ctr-local".to_owned(),
            name: "local".to_owned(),
            image_ref: "nginx:1.2.3".to_owned(),
            status: "running".to_owned(),
            repo_digests_json: Some("[]".to_owned()),
            ..UpsertContainer::default()
        },
    )
    .await;
    let lister = Arc::new(FakeTagLister::default());
    lister.set(
        &FakeTagLister::key(&runhold_protocol::image::parse("nginx:1.2.3").expect("a reference")),
        Ok(vec!["1.2.3".to_owned(), "2.0.0".to_owned()]),
    );
    let mut checker = Engine::new(
        db.clone(),
        FakeRegistry::answering(RemoteDigest::default()),
        None,
        runhold_protocol::labels::Defaults::default(),
        test_clock(),
        Arc::new(crate::metrics::Noop),
    );
    checker.set_tag_lister(lister as Arc<dyn TagLister>);
    let handler = handler(&db, Arc::new(checker), None, &[], Duration::from_secs(5));

    let body = r#"{"ref":"nginx:1.2.3"}"#;
    let mut headers = HeaderMap::new();
    headers.insert(http::header::CONTENT_LENGTH, body.len().into());
    let read = read(handler.check_all(&headers, Body::from(body)).await).await;
    assert_eq!(read.status, 200, "{}", read.body);
    let items = read.json();
    let items = items.as_array().expect("a list of results");
    let local = items
        .iter()
        .find(|item| item["updateState"] == "local-image")
        .unwrap_or_else(|| panic!("no local line: {items:?}"));
    assert_eq!(local.get("release"), None, "{local}");
    let pulled = items
        .iter()
        .find(|item| item["serviceId"] == "svc-pulled")
        .unwrap_or_else(|| panic!("no service line: {items:?}"));
    assert_eq!(pulled["release"]["status"], "major-available", "{pulled}");
}

/// A check of a local image alone starts no release pass, even when its `runhold.declared-image`
/// names a reference a pulled service the check left out uses.
#[tokio::test]
async fn a_local_only_check_starts_no_release_pass() {
    use crate::db::repo::containers::UpsertContainer;
    use crate::image::check::TagLister;
    use crate::image::check::testing::{FakeTagLister, upsert_container};

    let db = memory().await;
    seed_service(&db, "svc-pulled", "nginx:1.2.3").await;
    upsert_container(
        &db,
        &UpsertContainer {
            container_id: "ctr-local".to_owned(),
            name: "local".to_owned(),
            image_ref: "herdquay:local".to_owned(),
            status: "running".to_owned(),
            repo_digests_json: Some("[]".to_owned()),
            labels: Some(r#"{"runhold.declared-image":"nginx:1.2.3"}"#.to_owned()),
            ..UpsertContainer::default()
        },
    )
    .await;
    let lister = Arc::new(FakeTagLister::default());
    lister.set(
        &FakeTagLister::key(&runhold_protocol::image::parse("nginx:1.2.3").expect("a reference")),
        Ok(vec!["1.2.3".to_owned(), "2.0.0".to_owned()]),
    );
    let mut checker = Engine::new(
        db.clone(),
        FakeRegistry::answering(RemoteDigest::default()),
        None,
        runhold_protocol::labels::Defaults::default(),
        test_clock(),
        Arc::new(crate::metrics::Noop),
    );
    checker.set_tag_lister(Arc::clone(&lister) as Arc<dyn TagLister>);
    let handler = handler(&db, Arc::new(checker), None, &[], Duration::from_secs(5));

    let body = r#"{"ref":"herdquay:local"}"#;
    let mut headers = HeaderMap::new();
    headers.insert(http::header::CONTENT_LENGTH, body.len().into());
    let read = read(handler.check_all(&headers, Body::from(body)).await).await;
    assert_eq!(read.status, 200, "{}", read.body);
    let items = read.json();
    let items = items.as_array().expect("a list of results");
    assert_eq!(items.len(), 1, "{items:?}");
    assert_eq!(items[0]["updateState"], "local-image", "{items:?}");
    assert_eq!(items[0].get("release"), None, "{items:?}");
    assert_eq!(lister.total_calls(), 0, "the release pass ran");
}
