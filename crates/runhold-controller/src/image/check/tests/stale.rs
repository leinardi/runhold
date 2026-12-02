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

//! The end-of-scan staleness notice (`stale_test.go`): what counts as stale, which rows are
//! still tracked, how the set is chunked, and what disables it.

use std::time::Duration;

use jiff::{SignedDuration, Timestamp};
use sqlx::SqlitePool;

use crate::auth::tests::capture_logs;
use crate::db::repo::containers::{self, UpsertContainer};
use crate::db::repo::image_checks::{self, UpsertImageCheck};
use crate::db::repo::services::{self, UpsertService};
use crate::db::testing::memory;
use crate::eventbus::{Bus, Event, EventType, Subscription};
use crate::image::check::{StaleImage, publish_stale_image_checks};

/// The run's end, the `now` every row is judged against.
fn now() -> Timestamp {
    "2026-11-18T10:00:00Z".parse().expect("a timestamp")
}

fn before_now(by: SignedDuration) -> i64 {
    now().checked_sub(by).expect("in range").as_second()
}

const STALE_AFTER: Duration = Duration::from_hours(1);

/// A check of `image_ref` on `platform`, attempted now, last successful at `last_success_at`.
async fn insert_check(
    db: &SqlitePool,
    image_ref: &str,
    platform: &str,
    last_success_at: Option<i64>,
) {
    let check = UpsertImageCheck {
        image_ref: image_ref.to_owned(),
        platform: platform.to_owned(),
        remote_digest: last_success_at.map(|_| "sha256:aaaa".to_owned()),
        last_check_at: now().as_second(),
        last_success_at,
        ..UpsertImageCheck::default()
    };
    image_checks::upsert_image_check(db, &check)
        .await
        .expect("upsert the image check");
}

async fn insert_service(db: &SqlitePool, image_ref: &str, labels: Option<&str>) {
    let service = UpsertService {
        service_id: "svc-1".to_owned(),
        name: "svc-1".to_owned(),
        mode: "replicated".to_owned(),
        image_ref: image_ref.to_owned(),
        labels: labels.map(str::to_owned),
        collected_at: "2026-11-18T10:00:00Z".to_owned(),
        ..UpsertService::default()
    };
    services::upsert_service_rows(db, &service)
        .await
        .expect("upsert the service");
}

/// A database whose one service tracks `image_ref`, so rows under it are not orphaned
/// (`trackingStub`).
async fn tracking(image_ref: &str) -> SqlitePool {
    let db = memory().await;
    insert_service(&db, image_ref, None).await;
    db
}

/// Every event queued so far: the publish waits for the subscriber's queue, so everything is
/// queued once the call returns.
fn drain(subscription: &mut Subscription) -> Vec<Event> {
    std::iter::from_fn(|| subscription.try_recv().ok()).collect()
}

/// The one event's stale entries, failing on anything else.
fn only_stale_payload(events: &[Event]) -> Vec<StaleImage> {
    assert_eq!(events.len(), 1, "want exactly one event, got {events:?}");
    assert_eq!(events[0].event_type, EventType::ImageCheckStale);
    events[0]
        .payload::<Vec<StaleImage>>()
        .expect("the payload is the stale entries")
        .clone()
}

/// Go: `TestPublishStaleImageChecks_NullLastSuccessAtIsStale`
///
/// A row that never succeeded is stale, and its entry names the reference and the platform.
#[tokio::test]
async fn publish_stale_image_checks_null_last_success_at_is_stale() {
    let db = tracking("nginx:latest").await;
    insert_check(&db, "nginx:latest", "linux/amd64", None).await;
    let bus = Bus::new();
    let mut events = bus.subscribe();

    publish_stale_image_checks(&db, Some(&bus), STALE_AFTER, now()).await;

    let payload = only_stale_payload(&drain(&mut events));
    assert_eq!(payload.len(), 1, "payload = {payload:?}");
    assert_eq!(payload[0].image_ref, "nginx:latest");
    assert_eq!(payload[0].platform, "linux/amd64");
    assert_eq!(payload[0].last_success_at, "", "it never succeeded");
}

/// Go: `TestPublishStaleImageChecks_RecentSuccessNotStale`
///
/// A success younger than the threshold is not stale.
#[tokio::test]
async fn publish_stale_image_checks_recent_success_not_stale() {
    let db = tracking("nginx:latest").await;
    insert_check(
        &db,
        "nginx:latest",
        "linux/amd64",
        Some(before_now(SignedDuration::from_mins(1))),
    )
    .await;
    let bus = Bus::new();
    let mut events = bus.subscribe();

    publish_stale_image_checks(&db, Some(&bus), STALE_AFTER, now()).await;

    let events = drain(&mut events);
    assert!(
        events.is_empty(),
        "no stale event for a recent success: {events:?}"
    );
}

/// Go: `TestPublishStaleImageChecks_OldSuccessIsStale`
///
/// A success older than the threshold is stale, and its entry carries that last success.
#[tokio::test]
async fn publish_stale_image_checks_old_success_is_stale() {
    let db = tracking("ghcr.io/acme/app:latest").await;
    insert_check(
        &db,
        "ghcr.io/acme/app:latest",
        "linux/arm64",
        Some(before_now(SignedDuration::from_hours(2))),
    )
    .await;
    let bus = Bus::new();
    let mut events = bus.subscribe();

    publish_stale_image_checks(&db, Some(&bus), STALE_AFTER, now()).await;

    let payload = only_stale_payload(&drain(&mut events));
    assert_eq!(payload.len(), 1, "payload = {payload:?}");
    assert_eq!(payload[0].last_success_at, "2026-11-18T08:00:00Z");
}

/// Go: `TestPublishStaleImageChecks_OrphanedRowNeverTrackedIsSkipped`
///
/// A row no service or container tracks any more never produces a notice.
#[tokio::test]
async fn publish_stale_image_checks_orphaned_row_never_tracked_is_skipped() {
    let db = memory().await;
    insert_check(&db, "ghcr.io/acme/removed-app:latest", "linux/amd64", None).await;
    let bus = Bus::new();
    let mut events = bus.subscribe();

    publish_stale_image_checks(&db, Some(&bus), STALE_AFTER, now()).await;

    let events = drain(&mut events);
    assert!(
        events.is_empty(),
        "no stale event for an orphaned row: {events:?}"
    );
}

/// Go: `TestPublishStaleImageChecks_TrackedByContainerNotSkipped`
///
/// A row tracked only by a standalone or Compose container is still evaluated.
#[tokio::test]
async fn publish_stale_image_checks_tracked_by_container_not_skipped() {
    let db = memory().await;
    let container = UpsertContainer {
        container_id: "c1".to_owned(),
        name: "c1".to_owned(),
        image_ref: "ghcr.io/acme/app:latest".to_owned(),
        status: "running".to_owned(),
        collected_at: "2026-11-18T10:00:00Z".to_owned(),
        ..UpsertContainer::default()
    };
    containers::upsert_container(&db, &container)
        .await
        .expect("upsert the container");
    insert_check(&db, "ghcr.io/acme/app:latest", "linux/amd64", None).await;
    let bus = Bus::new();
    let mut events = bus.subscribe();

    publish_stale_image_checks(&db, Some(&bus), STALE_AFTER, now()).await;

    assert_eq!(only_stale_payload(&drain(&mut events)).len(), 1);
}

/// A row only local images resolve to is not tracked: no check writes it again, so it would read
/// stale forever. Keys resolve as the engine resolves them, `runhold.declared-image` included, and
/// a pulled container resolving to the key keeps it tracked.
#[tokio::test]
async fn publish_stale_image_checks_skips_a_reference_only_local_images_use() {
    const LOCAL: Option<&str> = Some("[]");
    const PULLED: Option<&str> = Some(r#"["herdquay@sha256:aaa"]"#);
    const OVERRIDE: &str = r#"{"runhold.declared-image":"ghcr.io/acme/app:dev"}"#;
    let cases = [
        (
            "local only",
            vec![("local", LOCAL, None)],
            "herdquay:local",
            0,
        ),
        (
            "shared with a pulled container",
            vec![("local", LOCAL, None), ("pulled", PULLED, None)],
            "herdquay:local",
            1,
        ),
        (
            "a local override",
            vec![("local", LOCAL, Some(OVERRIDE))],
            "ghcr.io/acme/app:dev",
            0,
        ),
        (
            "a pulled override",
            vec![("local", LOCAL, None), ("pulled", PULLED, Some(OVERRIDE))],
            "ghcr.io/acme/app:dev",
            1,
        ),
        (
            "the raw tag a pulled override left",
            vec![("local", LOCAL, None), ("pulled", PULLED, Some(OVERRIDE))],
            "herdquay:local",
            0,
        ),
    ];
    for (name, rows, key, want) in cases {
        let db = memory().await;
        for (id, digests, labels) in rows {
            let container = UpsertContainer {
                container_id: id.to_owned(),
                name: id.to_owned(),
                image_ref: "herdquay:local".to_owned(),
                status: "running".to_owned(),
                repo_digests_json: digests.map(str::to_owned),
                labels: labels.map(str::to_owned),
                collected_at: "2026-11-18T10:00:00Z".to_owned(),
                ..UpsertContainer::default()
            };
            containers::upsert_container(&db, &container)
                .await
                .expect("upsert the container");
        }
        insert_check(&db, key, "linux/amd64", None).await;
        let bus = Bus::new();
        let mut events = bus.subscribe();

        publish_stale_image_checks(&db, Some(&bus), STALE_AFTER, now()).await;

        let stale = drain(&mut events);
        let got = if stale.is_empty() {
            0
        } else {
            only_stale_payload(&stale).len()
        };
        assert_eq!(got, want, "{name}");
    }
}

/// Go: `TestPublishStaleImageChecks_TrackedByDeclaredImageOverrideNotSkipped`
///
/// A row keyed by the `runhold.declared-image` reference, not the raw one, is tracked: the same
/// key the check persists under.
#[tokio::test]
async fn publish_stale_image_checks_tracked_by_declared_image_override_not_skipped() {
    let db = memory().await;
    insert_service(
        &db,
        "nginx:latest",
        Some(r#"{"runhold.declared-image":"ghcr.io/acme/app:latest"}"#),
    )
    .await;
    insert_check(&db, "ghcr.io/acme/app:latest", "linux/amd64", None).await;
    let bus = Bus::new();
    let mut events = bus.subscribe();

    publish_stale_image_checks(&db, Some(&bus), STALE_AFTER, now()).await;

    assert_eq!(only_stale_payload(&drain(&mut events)).len(), 1);
}

/// Go: `TestPublishStaleImageChecks_OldRawRefRowSkippedAfterOverrideAdded`
///
/// Once an override is in effect, a row under the old raw reference is never written again, so
/// it counts as orphaned.
#[tokio::test]
async fn publish_stale_image_checks_old_raw_ref_row_skipped_after_override_added() {
    let db = memory().await;
    insert_service(
        &db,
        "nginx:latest",
        Some(r#"{"runhold.declared-image":"ghcr.io/acme/app:latest"}"#),
    )
    .await;
    insert_check(&db, "nginx:latest", "linux/amd64", None).await;
    let bus = Bus::new();
    let mut events = bus.subscribe();

    publish_stale_image_checks(&db, Some(&bus), STALE_AFTER, now()).await;

    let events = drain(&mut events);
    assert!(
        events.is_empty(),
        "no stale event for the raw-reference row an override retired: {events:?}"
    );
}

/// Go: `TestPublishStaleImageChecks_SmallSetBatchesIntoOneEvent`
///
/// A stale set within the per-event cap is one event carrying all of it.
#[tokio::test]
async fn publish_stale_image_checks_small_set_batches_into_one_event() {
    const ROWS: usize = 10;
    let db = tracking("nginx:latest").await;
    for index in 0..ROWS {
        insert_check(&db, "nginx:latest", &format!("linux/plat{index}"), None).await;
    }
    let bus = Bus::new();
    let mut events = bus.subscribe();

    publish_stale_image_checks(&db, Some(&bus), STALE_AFTER, now()).await;

    assert_eq!(only_stale_payload(&drain(&mut events)).len(), ROWS);
}

/// Go: `TestPublishStaleImageChecks_LargeSetChunksAcrossBoundedEvents`
///
/// A set larger than the cap spans several events of at most a hundred entries each, and
/// together they carry every row.
#[tokio::test]
async fn publish_stale_image_checks_large_set_chunks_across_bounded_events() {
    // Two and a half times the cap: a partial final chunk.
    const ROWS: usize = 250;
    let db = tracking("nginx:latest").await;
    for index in 0..ROWS {
        insert_check(&db, "nginx:latest", &format!("linux/plat{index}"), None).await;
    }
    let bus = Bus::new();
    let mut events = bus.subscribe();

    publish_stale_image_checks(&db, Some(&bus), STALE_AFTER, now()).await;

    let events = drain(&mut events);
    let mut total = 0;
    for event in &events {
        assert_eq!(event.event_type, EventType::ImageCheckStale);
        let payload = event
            .payload::<Vec<StaleImage>>()
            .expect("the payload is the stale entries");
        assert!(
            (1..=100).contains(&payload.len()),
            "chunk has {} entries, want 1..=100",
            payload.len()
        );
        total += payload.len();
    }
    assert_eq!(total, ROWS, "across {} events", events.len());
    assert!(events.len() >= 2, "got {} events", events.len());
}

/// Go: `TestPublishStaleImageChecks_ZeroStaleAfterDisables`
///
/// A zero threshold disables the notice entirely.
#[tokio::test]
async fn publish_stale_image_checks_zero_stale_after_disables() {
    let db = tracking("nginx:latest").await;
    insert_check(&db, "nginx:latest", "linux/amd64", None).await;
    let bus = Bus::new();
    let mut events = bus.subscribe();

    publish_stale_image_checks(&db, Some(&bus), Duration::ZERO, now()).await;

    let events = drain(&mut events);
    assert!(
        events.is_empty(),
        "stale_after 0 disables the check: {events:?}"
    );
}

/// Go: `TestPublishStaleImageChecks_NilBusNoop`
///
/// Without a bus the call does nothing, and does not panic.
#[tokio::test]
async fn publish_stale_image_checks_nil_bus_noop() {
    let db = tracking("nginx:latest").await;
    insert_check(&db, "nginx:latest", "linux/amd64", None).await;

    publish_stale_image_checks(&db, None, STALE_AFTER, now()).await;
}

/// Go: `TestPublishStaleImageChecks_ListImageChecksErrorIsNonFatal`
///
/// A failing read of the checks is logged and publishes nothing.
#[tokio::test]
async fn publish_stale_image_checks_list_image_checks_error_is_non_fatal() {
    let db = tracking("nginx:latest").await;
    sqlx::query("DROP TABLE image_checks")
        .execute(&db)
        .await
        .expect("drop the checks so listing them fails");
    let bus = Bus::new();
    let mut events = bus.subscribe();
    let (logs, _guard) = capture_logs();

    publish_stale_image_checks(&db, Some(&bus), STALE_AFTER, now()).await;

    let events = drain(&mut events);
    assert!(events.is_empty(), "no event when listing fails: {events:?}");
    assert!(
        logs.text()
            .contains("list image checks for staleness detection failed"),
        "logs = {}",
        logs.text()
    );
}
