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

//! The startup sweep (`internal/server/startup_sweep_test.go`), driven through
//! [`StartupSweep::run_now`] as Go drives `RunStartupSweepNow`.

use std::sync::{Arc, Mutex};
use std::time::Duration;

use futures_util::future::BoxFuture;
use runhold_protocol::image::Ref;
use runhold_protocol::platform::Platform;
use sqlx::SqlitePool;

use super::StartupSweep;
use crate::auth::tests::capture_logs;
use crate::db::repo::image_release_checks;
use crate::db::repo::services::{self, UpsertService};
use crate::db::testing::memory;
use crate::eventbus::{Bus, EventType};
use crate::hub::testing::test_clock;
use crate::image::check::testing::{FakeRegistry, FakeTagLister};
use crate::image::check::{Engine, Registry, StaleImage};
use crate::image::registry::{self, Kind, RemoteDigest};
use crate::logger::tests::Buffer;

/// The warning a configured host no tracked image uses logs.
const UNMATCHED_HOST: &str = "matches no tracked image";

/// Seeds the replicated service `svc-1` running `image_ref`.
async fn seed_service(db: &SqlitePool, image_ref: &str) {
    services::upsert_service_rows(
        db,
        &UpsertService {
            service_id: "svc-1".to_owned(),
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

/// An engine over `db` resolving through `registry`, announcing on `bus`.
fn engine(db: &SqlitePool, registry: Arc<dyn Registry>, bus: Option<Bus>) -> Engine {
    Engine::new(
        db.clone(),
        registry,
        bus,
        runhold_protocol::labels::Defaults::default(),
        test_clock(),
        Arc::new(crate::metrics::Noop),
    )
}

/// The sweep over `db` with `engine`, comparing `hosts` and publishing stale checks one hour old
/// on `bus`.
fn sweep(db: &SqlitePool, engine: Engine, bus: Option<Bus>, hosts: &[&str]) -> StartupSweep {
    StartupSweep {
        engine: Arc::new(engine),
        database: db.clone(),
        bus,
        hosts: hosts.iter().map(|host| (*host).to_owned()).collect(),
        stale_after: Duration::from_hours(1),
        clock: test_clock(),
    }
}

/// Go: `TestStartupSweep_PublishesImageCheckStale_AfterNotificationsStarted`
///
/// The startup sweep, the only scan run of an install that leaves the scheduled scan disabled,
/// publishes `image_check.stale` for a check the registry failed. Go's other half, the webhook
/// delivered because notifications start before the sweep, waits for the notifier's port: here
/// a subscriber present before the sweep receives the event, which is what that ordering buys.
#[tokio::test]
async fn startup_sweep_publishes_image_check_stale_after_notifications_started() {
    const TRACKED: &str = "ghcr.io/acme/app:latest";
    let db = memory().await;
    seed_service(&db, TRACKED).await;
    let bus = Bus::new();
    // Subscribed first: the bus keeps no history for a late subscriber.
    let mut subscription = bus.subscribe();
    // A failed check leaves the row without a success, stale at once (images.md §9.10.4).
    let registry = FakeRegistry::failing(Kind::Transport, "fake registry: unreachable");
    let startup = sweep(
        &db,
        engine(&db, registry, Some(bus.clone())),
        Some(bus.clone()),
        &[],
    );

    startup.run_now().await;

    let published = tokio::time::timeout(Duration::from_secs(10), async {
        while let Some(event) = subscription.recv().await {
            if event.event_type != EventType::ImageCheckStale {
                continue;
            }
            let stale = event.payload::<Vec<StaleImage>>().expect("stale images");
            if stale.iter().any(|image| image.image_ref.contains(TRACKED)) {
                return true;
            }
        }
        false
    })
    .await
    .unwrap_or(false);
    assert!(published, "no image_check.stale event for {TRACKED}");
}

/// A registry noting, at each resolution, how many unmatched-host warnings were logged so far,
/// then failing it (`orderTrackingRegistryClient` and `orderTrackingHandler` in one).
struct OrderRegistry {
    logs: Buffer,
    warnings_at_resolve: Mutex<Vec<usize>>,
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
        let warnings = self.logs.text().matches(UNMATCHED_HOST).count();
        self.warnings_at_resolve
            .lock()
            .expect("the lock")
            .push(warnings);
        Box::pin(async {
            Err(registry::Error::for_tests(
                Kind::Transport,
                "fake registry: unreachable",
            ))
        })
    }
}

/// Go: `TestStartupSweep_WarnsUnmatchedRegistryHost_BeforeAndAfterCheckAll`
///
/// The startup sweep warns about a configured host no tracked image uses once before the
/// sweep's registry work, which a stalled registry must not be able to delay, and again after
/// it, the startup sweep being a scan run too.
#[tokio::test]
async fn startup_sweep_warns_unmatched_registry_host_before_and_after_check_all() {
    let (logs, _guard) = capture_logs();
    let db = memory().await;
    seed_service(&db, "ghcr.io/acme/app:latest").await;
    let registry = Arc::new(OrderRegistry {
        logs: logs.clone(),
        warnings_at_resolve: Mutex::new(Vec::new()),
    });
    // A typo'd host that matches no tracked image.
    let startup = sweep(
        &db,
        engine(&db, Arc::clone(&registry) as Arc<dyn Registry>, None),
        None,
        &["ghrc.io"],
    );

    startup.run_now().await;

    let resolves = registry
        .warnings_at_resolve
        .lock()
        .expect("the lock")
        .clone();
    let warnings = logs.text().matches(UNMATCHED_HOST).count();
    assert!(
        !resolves.is_empty(),
        "the sweep never reached the registry; logged {}",
        logs.text()
    );
    assert_eq!(
        warnings,
        2,
        "expected the warning before and after the sweep; logged {}",
        logs.text()
    );
    assert!(
        resolves.iter().all(|&before| before == 1),
        "expected exactly the first warning before the sweep's registry work, got {resolves:?}"
    );
}

/// Go: `TestStartupSweep_RunsTheReleasePass`
///
/// The startup sweep answers the release question too: on an install that never enables the
/// scheduled scan it is the only scan run, and release detection would otherwise never run.
#[tokio::test]
async fn startup_sweep_runs_the_release_pass() {
    let db = memory().await;
    seed_service(&db, "ghcr.io/acme/app:1.2.3").await;
    let lister = Arc::new(FakeTagLister::default());
    lister.set(
        "ghcr.io/acme/app",
        Ok(vec![
            "1.2.3".to_owned(),
            "1.2.4".to_owned(),
            "2.0.0".to_owned(),
        ]),
    );
    let mut engine = engine(
        &db,
        FakeRegistry::answering(RemoteDigest {
            digest: "sha256:aaaa".to_owned(),
            ..RemoteDigest::default()
        }),
        None,
    );
    engine.set_tag_lister(Arc::clone(&lister) as Arc<dyn crate::image::check::TagLister>);
    engine.set_release_check_interval(Duration::from_hours(6));
    let startup = sweep(&db, engine, None, &[]);

    startup.run_now().await;

    assert!(
        lister.total_calls() > 0,
        "the startup sweep never listed any tags"
    );
    let row = image_release_checks::get_image_release_check(&db, "ghcr.io/acme/app:1.2.3")
        .await
        .expect("read the release row")
        .expect("the sweep persisted no release row");
    assert_eq!(row.status, "major-available", "{row:?}");
    assert_eq!(row.latest_major.as_deref(), Some("2.0.0"), "{row:?}");
    assert_eq!(row.latest_patch.as_deref(), Some("1.2.4"), "{row:?}");
}
