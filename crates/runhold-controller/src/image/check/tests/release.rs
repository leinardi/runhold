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

//! Release detection (`release_test.go`): the tag-list cache and its TTL, the status vocabulary,
//! failure back-off, the delivery-gated announcements, and the D4 separation from digest checks.

use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use clock::Clock;
use futures_util::future::BoxFuture;
use jiff::{SignedDuration, Timestamp};
use runhold_protocol::image::{self, Ref};
use runhold_protocol::labels::Defaults;
use sqlx::SqlitePool;
use tokio::sync::{Notify, Semaphore};

use crate::db::repo::containers::UpsertContainer;
use crate::db::repo::image_checks;
use crate::db::repo::image_release_checks::{self, ImageReleaseCheck, UpsertImageReleaseCheck};
use crate::db::repo::image_tag_lists::{self, ImageTagList};
use crate::db::repo::services::{self, Service, UpsertService};
use crate::db::testing::memory;
use crate::eventbus::{Bus, EventType, Subscription};
use crate::hub::testing::test_clock;
use crate::image::check::release::{RELEASE_KIND_MAJOR, RELEASE_KIND_MINOR_PATCH};
use crate::image::check::testing::{FakeRegistry, FakeTagLister, upsert_container};
use crate::image::check::{Engine, ReleaseEvent, TagLister};
use crate::image::checkmodel;
use crate::image::registry::{self, Kind, RemoteDigest};
use crate::metrics::Noop;

/// The repository key every `nginx` reference lists under.
const NGINX_REPOSITORY: &str = "index.docker.io/library/nginx";

/// An engine over a fresh database, with a registry answering nothing in particular, a bus, and
/// `lister` when there is one (`releaseEngine`).
struct Fixture {
    engine: Engine,
    db: SqlitePool,
    bus: Bus,
    clock: Arc<dyn Clock>,
}

async fn release_engine(lister: Option<Arc<dyn TagLister>>) -> Fixture {
    release_engine_with(lister, Arc::new(FakeRegistry::default())).await
}

async fn release_engine_with(
    lister: Option<Arc<dyn TagLister>>,
    registry: Arc<FakeRegistry>,
) -> Fixture {
    let db = memory().await;
    let bus = Bus::new();
    let clock = test_clock();
    let mut engine = Engine::new(
        db.clone(),
        registry,
        Some(bus.clone()),
        Defaults::default(),
        Arc::clone(&clock),
        Arc::new(Noop),
    );
    if let Some(lister) = lister {
        engine.set_tag_lister(lister);
    }
    Fixture {
        engine,
        db,
        bus,
        clock,
    }
}

/// The fake lister's key for `image_ref`'s repository.
fn lister_key(image_ref: &str) -> String {
    FakeTagLister::key(&image::parse(image_ref).expect("a reference"))
}

/// A lister answering `tags` for the `nginx` repository.
fn nginx_lister(tags: &[&str]) -> Arc<FakeTagLister> {
    let lister = Arc::new(FakeTagLister::default());
    lister.set(
        &lister_key("nginx:1.2.3"),
        Ok(tags.iter().map(|&tag| tag.to_owned()).collect()),
    );
    lister
}

/// A lister failing with `kind` for the `nginx` repository.
fn failing_nginx_lister(kind: Kind, text: &str) -> Arc<FakeTagLister> {
    let lister = Arc::new(FakeTagLister::default());
    lister.set(
        &lister_key("nginx:1.2.3"),
        Err(registry::Error::for_tests(kind, text)),
    );
    lister
}

/// Seeds a replicated service (`insertCheckSvc`).
async fn insert_check_svc(db: &SqlitePool, id: &str, image_ref: &str, digest: &str, labels: &str) {
    let service = UpsertService {
        service_id: id.to_owned(),
        name: id.to_owned(),
        mode: "replicated".to_owned(),
        image_ref: image_ref.to_owned(),
        image_digest: (!digest.is_empty()).then(|| digest.to_owned()),
        labels: (!labels.is_empty()).then(|| labels.to_owned()),
        collected_at: "2026-11-18T10:00:00Z".to_owned(),
        ..UpsertService::default()
    };
    services::upsert_service_rows(db, &service)
        .await
        .expect("upsert the service");
}

async fn fetch_check_svc(db: &SqlitePool, id: &str) -> Service {
    services::get_service_by_id(db, id)
        .await
        .expect("read the service")
        .expect("the service exists")
}

/// One persisted release row (`releaseRow`).
async fn release_row(db: &SqlitePool, image_ref: &str) -> ImageReleaseCheck {
    image_release_checks::get_image_release_check(db, image_ref)
        .await
        .expect("read the release check")
        .unwrap_or_else(|| panic!("no release check for {image_ref}"))
}

/// Seeds a release row nothing in this pass would write.
async fn seed_release_row(db: &SqlitePool, image_ref: &str, repository: &str, checked_at: i64) {
    let row = UpsertImageReleaseCheck {
        image_ref: image_ref.to_owned(),
        repository: repository.to_owned(),
        running_tag: "1.0.0".to_owned(),
        status: checkmodel::RELEASE_STATUS_NONE.to_owned(),
        candidates_json: "[]".to_owned(),
        checked_at,
        ..UpsertImageReleaseCheck::default()
    };
    image_release_checks::upsert_image_release_check(db, &row)
        .await
        .expect("seed the release row");
}

/// Rewrites the stored `nginx` listing as fetched two hours ago, past a one-hour TTL.
async fn age_nginx_tag_list(db: &SqlitePool, now: Timestamp) {
    let aged = now
        .checked_sub(SignedDuration::from_hours(2))
        .expect("in range")
        .as_second();
    let row = ImageTagList {
        repository: NGINX_REPOSITORY.to_owned(),
        tags_json: Some(r#"["1.2.3","2.0.0"]"#.to_owned()),
        fetched_at: aged,
        last_success_at: Some(aged),
        ..ImageTagList::default()
    };
    image_tag_lists::upsert_image_tag_list(db, &row)
        .await
        .expect("age the stored tag list");
}

/// Every `release.detected` entry published so far (`collectReleaseEvents`): the engine's
/// publish waits for the subscriber's queue, so everything is queued once the pass returns.
fn drain_release_events(subscription: &mut Subscription) -> Vec<ReleaseEvent> {
    let mut events = Vec::new();
    while let Ok(event) = subscription.try_recv() {
        if event.event_type != EventType::ReleaseDetected {
            continue;
        }
        if let Some(batch) = event.payload::<Vec<ReleaseEvent>>() {
            events.extend(batch.iter().cloned());
        }
    }
    events
}

/// A lister that signals when a listing starts and parks it until released, counting calls.
#[derive(Debug)]
struct BlockingTagLister {
    tags: Vec<String>,
    entered: Notify,
    release: Semaphore,
    calls: AtomicUsize,
}

impl TagLister for BlockingTagLister {
    fn list_tags<'call>(
        &'call self,
        _reference: &'call Ref,
    ) -> BoxFuture<'call, Result<Vec<String>, registry::Error>> {
        Box::pin(async move {
            self.calls.fetch_add(1, Ordering::SeqCst);
            self.entered.notify_one();
            let _permit = self
                .release
                .acquire()
                .await
                .expect("the semaphore stays open");
            Ok(self.tags.clone())
        })
    }
}

/// Go: `TestCheckReleases_DetectsNewerRelease`
///
/// The happy path: one listing, the highest kind decides the status, the row is written without
/// touching the delivery watermark, and the detection is published with its targets.
#[tokio::test]
async fn check_releases_detects_newer_release() {
    let lister = nginx_lister(&["1.2.3", "1.2.4", "1.3.0", "2.0.0", "latest"]);
    let fixture = release_engine(Some(lister)).await;
    insert_check_svc(&fixture.db, "svc-a", "nginx:1.2.3", "", "").await;
    let mut events = fixture.bus.subscribe();

    let summary = fixture
        .engine
        .check_releases()
        .await
        .expect("check releases");
    assert_eq!(
        (summary.checked, summary.major_available),
        (1, 1),
        "summary = {summary:?}"
    );

    let row = release_row(&fixture.db, "nginx:1.2.3").await;
    assert_eq!(row.status, checkmodel::RELEASE_STATUS_MAJOR_AVAILABLE);
    assert_eq!(row.latest_major.as_deref(), Some("2.0.0"));
    assert_eq!(row.latest_minor.as_deref(), Some("1.3.0"));
    assert_eq!(row.latest_patch.as_deref(), Some("1.2.4"));
    assert_eq!(row.repository, NGINX_REPOSITORY, "the canonical host form");
    let candidates: Vec<serde_json::Value> =
        serde_json::from_str(&row.candidates_json).expect("decode candidates");
    assert_eq!(candidates.len(), 3, "candidates = {candidates:?}");
    assert_eq!(candidates[0]["tag"], "2.0.0", "newest first");
    assert_eq!(
        row.notified_major, None,
        "detection never advances the delivery watermark"
    );

    let published = drain_release_events(&mut events);
    assert!(!published.is_empty(), "a release event is published");
    assert_eq!(published[0].kind, RELEASE_KIND_MAJOR);
    assert_eq!(published[0].latest_tag, "2.0.0");
    assert_eq!(
        published[0].targets.len(),
        1,
        "targets = {:?}",
        published[0].targets
    );
    assert_eq!(published[0].targets[0].id, "svc-a");
}

/// Go: `TestCheckReleases_ReusesTheTagListWithinTheTTL`
///
/// One listing serves every reference into a repository, and a second pass inside the TTL asks
/// the registry nothing.
#[tokio::test]
async fn check_releases_reuses_the_tag_list_within_the_ttl() {
    let lister = nginx_lister(&["1.2.3", "2.0.0"]);
    let fixture = release_engine(Some(Arc::clone(&lister) as Arc<dyn TagLister>)).await;
    insert_check_svc(&fixture.db, "svc-a", "nginx:1.2.3", "", "").await;
    insert_check_svc(&fixture.db, "svc-b", "nginx:2.0.0", "", "").await;

    fixture.engine.check_releases().await.expect("first pass");
    assert_eq!(
        lister.total_calls(),
        1,
        "two references share one repository"
    );

    fixture.engine.check_releases().await.expect("second pass");
    assert_eq!(lister.total_calls(), 1, "still inside the TTL");
}

/// Go: `TestCheckReleases_RefetchesOnceTheTTLExpires`
///
/// A stored listing older than the TTL is fetched again.
#[tokio::test]
async fn check_releases_refetches_once_the_ttl_expires() {
    let lister = nginx_lister(&["1.2.3", "2.0.0"]);
    let mut fixture = release_engine(Some(Arc::clone(&lister) as Arc<dyn TagLister>)).await;
    fixture
        .engine
        .set_release_check_interval(Duration::from_hours(1));
    insert_check_svc(&fixture.db, "svc-a", "nginx:1.2.3", "", "").await;

    fixture.engine.check_releases().await.expect("first pass");
    age_nginx_tag_list(&fixture.db, fixture.clock.now()).await;
    fixture.engine.check_releases().await.expect("second pass");

    assert_eq!(lister.total_calls(), 2, "an expired list is refetched");
}

/// Go: `TestCheckReleasesForRefs_ForceBypassesTheTTL`
///
/// The targeted form serves the cached list unless forced, and a forced check lists again.
#[tokio::test]
async fn check_releases_for_refs_force_bypasses_the_ttl() {
    let lister = nginx_lister(&["1.2.3", "2.0.0"]);
    let fixture = release_engine(Some(Arc::clone(&lister) as Arc<dyn TagLister>)).await;
    insert_check_svc(&fixture.db, "svc-a", "nginx:1.2.3", "", "").await;
    fixture.engine.check_releases().await.expect("seed pass");
    let refs = ["nginx:1.2.3".to_owned()];

    let cached = fixture
        .engine
        .check_releases_for_refs(&refs, false)
        .await
        .expect("cached targeted check");
    assert_eq!(cached.len(), 1, "targeted results = {cached:?}");
    assert_eq!(cached[0].status, checkmodel::RELEASE_STATUS_MAJOR_AVAILABLE);
    assert_eq!(lister.total_calls(), 1, "no fetch without force");

    fixture
        .engine
        .check_releases_for_refs(&refs, true)
        .await
        .expect("forced targeted check");
    assert_eq!(lister.total_calls(), 2, "force fetches");
}

/// Go: `TestCheckReleasesForRefs_LeavesUntrackedRowsAlone`
///
/// The targeted form saw only what it was asked about, so it deletes no other row.
#[tokio::test]
async fn check_releases_for_refs_leaves_untracked_rows_alone() {
    let fixture = release_engine(Some(nginx_lister(&["1.2.3", "2.0.0"]))).await;
    insert_check_svc(&fixture.db, "svc-a", "nginx:1.2.3", "", "").await;
    seed_release_row(
        &fixture.db,
        "other:1.0.0",
        "index.docker.io/library/other",
        fixture.clock.now().as_second(),
    )
    .await;

    fixture
        .engine
        .check_releases_for_refs(&["nginx:1.2.3".to_owned()], false)
        .await
        .expect("targeted check");

    release_row(&fixture.db, "other:1.0.0").await;
}

/// Go: `TestCheckReleases_ReconcilesUntrackedRefs`
///
/// A full pass knows what is tracked, so a reference nothing runs any more loses its row.
#[tokio::test]
async fn check_releases_reconciles_untracked_refs() {
    let fixture = release_engine(Some(nginx_lister(&["1.2.3"]))).await;
    insert_check_svc(&fixture.db, "svc-a", "nginx:1.2.3", "", "").await;
    let an_hour_ago = fixture
        .clock
        .now()
        .checked_sub(SignedDuration::from_hours(1))
        .expect("in range");
    seed_release_row(
        &fixture.db,
        "gone:1.0.0",
        "index.docker.io/library/gone",
        an_hour_ago.as_second(),
    )
    .await;

    fixture
        .engine
        .check_releases()
        .await
        .expect("check releases");

    let departed = image_release_checks::get_image_release_check(&fixture.db, "gone:1.0.0")
        .await
        .expect("read the departed row");
    assert_eq!(departed, None, "the departed row is removed");
}

/// Go: `TestCheckReleases_StatusVocabulary`
///
/// The answers that are facts about the reference or the repository rather than a comparison,
/// and that only a versioned reference has its repository listed.
#[tokio::test]
async fn check_releases_status_vocabulary() {
    const DIGEST: &str = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
    let digest_only = format!("nginx@{DIGEST}");
    let cases = [
        // No version question, so no listing: the answer is the same whatever the registry has.
        (
            "a floating tag is not a version this scheme reads",
            "nginx:latest",
            checkmodel::RELEASE_STATUS_SCHEME_NOT_UNDERSTOOD,
            false,
        ),
        (
            "a digest-only reference has no version to compare",
            digest_only.as_str(),
            checkmodel::RELEASE_STATUS_DIGEST_PINNED,
            false,
        ),
        (
            "a repository with nothing newer",
            "nginx:2.0.0",
            checkmodel::RELEASE_STATUS_NONE,
            true,
        ),
    ];
    for (name, image_ref, want, want_lister) in cases {
        let lister = nginx_lister(&["1.2.3", "2.0.0"]);
        let fixture = release_engine(Some(Arc::clone(&lister) as Arc<dyn TagLister>)).await;
        insert_check_svc(&fixture.db, "svc-a", image_ref, "", "").await;

        let summary = fixture
            .engine
            .check_releases()
            .await
            .expect("check releases");

        assert_eq!(
            summary.results.len(),
            1,
            "{name}: results = {:?}",
            summary.results
        );
        assert_eq!(summary.results[0].status, want, "{name}");
        assert_eq!(
            lister.total_calls() > 0,
            want_lister,
            "{name}: tag list fetched"
        );
    }
}

/// Go: `TestCheckReleases_FailureIsRecordedAndBacksOff`
///
/// A repository that could not be listed is check-failed with no success, gets a future retry
/// time, and is not asked again by the next pass.
#[tokio::test]
async fn check_releases_failure_is_recorded_and_backs_off() {
    let lister = failing_nginx_lister(Kind::Other, "registry says no");
    let fixture = release_engine(Some(Arc::clone(&lister) as Arc<dyn TagLister>)).await;
    insert_check_svc(&fixture.db, "svc-a", "nginx:1.2.3", "", "").await;

    fixture.engine.check_releases().await.expect("first pass");

    let row = release_row(&fixture.db, "nginx:1.2.3").await;
    assert_eq!(row.status, checkmodel::RELEASE_STATUS_CHECK_FAILED);
    assert_eq!(
        row.last_success_at, None,
        "a failed check records no success"
    );
    let list = image_tag_lists::get_image_tag_list(&fixture.db, NGINX_REPOSITORY)
        .await
        .expect("read the tag list")
        .expect("the failure is stored");
    let now = fixture.clock.now().as_second();
    assert!(
        list.next_attempt_at.is_some_and(|next| next > now),
        "next_attempt_at = {:?}, want a future retry time",
        list.next_attempt_at
    );

    fixture.engine.check_releases().await.expect("second pass");
    assert_eq!(
        lister.total_calls(),
        1,
        "a failing repository is left alone until its retry"
    );
}

/// Go: `TestCheckReleases_SkipsDisabledTargets`
///
/// A target whose release policy is off, or whose update policy is disabled, is neither answered
/// nor listed.
#[tokio::test]
async fn check_releases_skips_disabled_targets() {
    let cases = [
        ("release checks off", r#"{"runhold.release-check":"off"}"#),
        ("updates disabled", r#"{"runhold.update":"disabled"}"#),
    ];
    for (name, labels) in cases {
        let lister = nginx_lister(&["1.2.3", "2.0.0"]);
        let fixture = release_engine(Some(Arc::clone(&lister) as Arc<dyn TagLister>)).await;
        insert_check_svc(&fixture.db, "svc-a", "nginx:1.2.3", "", labels).await;

        let summary = fixture
            .engine
            .check_releases()
            .await
            .expect("check releases");

        assert_eq!(summary.checked, 0, "{name}");
        assert_eq!(lister.total_calls(), 0, "{name}: tag-list fetches");
    }
}

/// A local image's tag names nothing in the registry its reference points at, so its releases are
/// never listed.
#[tokio::test]
async fn check_releases_skips_local_images() {
    let lister = nginx_lister(&["1.2.3", "2.0.0"]);
    let fixture = release_engine(Some(Arc::clone(&lister) as Arc<dyn TagLister>)).await;
    upsert_container(
        &fixture.db,
        &UpsertContainer {
            container_id: "local".to_owned(),
            name: "local".to_owned(),
            image_ref: "nginx:1.2.3".to_owned(),
            status: "running".to_owned(),
            repo_digests_json: Some("[]".to_owned()),
            ..UpsertContainer::default()
        },
    )
    .await;

    let summary = fixture
        .engine
        .check_releases()
        .await
        .expect("check releases");

    assert_eq!(summary.checked, 0);
    assert_eq!(lister.total_calls(), 0, "tag-list fetches");
}

/// Go: `TestCheckReleases_PublishesUntilTheWatermarkMoves`
///
/// The same detection is published on every pass until the notifier records a delivery, and a
/// higher release is published again after one was.
#[tokio::test]
async fn check_releases_publishes_until_the_watermark_moves() {
    let lister = nginx_lister(&["1.2.3", "2.0.0"]);
    let fixture = release_engine(Some(Arc::clone(&lister) as Arc<dyn TagLister>)).await;
    insert_check_svc(&fixture.db, "svc-a", "nginx:1.2.3", "", "").await;
    let mut events = fixture.bus.subscribe();
    let image_ref = "nginx:1.2.3";
    let mut published = Vec::new();

    fixture.engine.check_releases().await.expect("first pass");
    published.extend(drain_release_events(&mut events));
    assert_eq!(published.len(), 1, "the first release event");

    // Nobody delivered anything, so the detection is still outstanding.
    fixture.engine.check_releases().await.expect("second pass");
    published.extend(drain_release_events(&mut events));
    assert_eq!(published.len(), 2, "the second release event");

    // The notifier's mark is what stops it (`MarkImageReleaseNotified` for the major kind).
    sqlx::query("UPDATE image_release_checks SET notified_major = ? WHERE image_ref = ?")
        .bind("2.0.0")
        .bind(image_ref)
        .execute(&fixture.db)
        .await
        .expect("mark notified");
    fixture.engine.check_releases().await.expect("third pass");
    published.extend(drain_release_events(&mut events));
    assert_eq!(published.len(), 2, "nothing after the watermark moved");

    // A higher major is a new fact, published although 2.0.0 was already delivered.
    lister.set(
        &lister_key(image_ref),
        Ok(vec![
            "1.2.3".to_owned(),
            "2.0.0".to_owned(),
            "3.0.0".to_owned(),
        ]),
    );
    fixture
        .engine
        .check_releases_for_refs(&[image_ref.to_owned()], true)
        .await
        .expect("forced targeted check");
    published.extend(drain_release_events(&mut events));
    assert_eq!(published.len(), 3, "the third release event");
    assert_eq!(published[2].latest_tag, "3.0.0");
    assert_eq!(published[2].kind, RELEASE_KIND_MAJOR);
    assert!(
        published
            .iter()
            .all(|event| event.kind != RELEASE_KIND_MINOR_PATCH),
        "no minor or patch release exists: {published:?}"
    );
}

/// Go: `TestReleaseChecksNeverBlockDigestChecks`
///
/// The D4 invariant: a tag listing that hangs delays neither the digest check nor the forced one,
/// and changes neither answer.
#[tokio::test]
async fn release_checks_never_block_digest_checks() {
    let lister = Arc::new(BlockingTagLister {
        tags: vec!["1.2.3".to_owned(), "2.0.0".to_owned()],
        entered: Notify::new(),
        release: Semaphore::new(0),
        calls: AtomicUsize::new(0),
    });
    let registry = FakeRegistry::answering(RemoteDigest {
        digest: "sha256:bbbb".to_owned(),
        ..RemoteDigest::default()
    });
    let fixture =
        release_engine_with(Some(Arc::clone(&lister) as Arc<dyn TagLister>), registry).await;
    // A floating tag, so the digest check really reaches the registry rather than stopping at
    // the semver-pinned gate.
    insert_check_svc(&fixture.db, "svc-a", "nginx:stable", "sha256:aaaa", "").await;
    let svc = fetch_check_svc(&fixture.db, "svc-a").await;
    // A versioned reference beside it is what makes the release pass list, and so block.
    insert_check_svc(&fixture.db, "svc-b", "other:1.2.3", "", "").await;

    let release_pass = fixture.engine.check_releases();
    let digest_checks = async {
        // The listing is parked before the digest check runs, so any coupling shows as a hang.
        lister.entered.notified().await;
        let checked = tokio::time::timeout(Duration::from_secs(1), fixture.engine.check(&svc))
            .await
            .expect("Check returns while a tag listing is blocked");
        let forced = tokio::time::timeout(Duration::from_secs(1), fixture.engine.check_force(&svc))
            .await
            .expect("CheckForce returns while a tag listing is blocked");
        lister.release.add_permits(1);
        (checked, forced)
    };
    let (released, (checked, forced)) = tokio::join!(release_pass, digest_checks);

    released.expect("the release pass ends once released");
    assert_eq!(lister.calls.load(Ordering::SeqCst), 1);
    assert!(checked.error.is_none(), "Check: {:?}", checked.error);
    assert_eq!(
        checked.result.remote_digest, "sha256:bbbb",
        "{:?}",
        checked.result
    );
    assert_eq!(checked.result.failure_class, "", "{:?}", checked.result);
    assert!(forced.error.is_none(), "CheckForce: {:?}", forced.error);
    assert_eq!(
        forced.result.remote_digest, "sha256:bbbb",
        "{:?}",
        forced.result
    );
}

/// Go: `TestReleasePersistenceFailureLeavesDigestChecksAlone`
///
/// The persistence limb of D4: a release pass whose every write fails still answers, and the
/// digest check still answers and persists its own row.
#[tokio::test]
async fn release_persistence_failure_leaves_digest_checks_alone() {
    let registry = FakeRegistry::answering(RemoteDigest {
        digest: "sha256:bbbb".to_owned(),
        ..RemoteDigest::default()
    });
    let fixture = release_engine_with(
        Some(nginx_lister(&["1.2.3", "2.0.0"]) as Arc<dyn TagLister>),
        registry,
    )
    .await;
    insert_check_svc(&fixture.db, "svc-a", "nginx:stable", "sha256:aaaa", "").await;
    let svc = fetch_check_svc(&fixture.db, "svc-a").await;
    // Every write release detection makes fails; the digest half of the database still works.
    for statement in [
        "CREATE TRIGGER fail_tag_list_insert BEFORE INSERT ON image_tag_lists \
         BEGIN SELECT RAISE(ABORT, 'release persistence unavailable'); END",
        "CREATE TRIGGER fail_tag_list_update BEFORE UPDATE ON image_tag_lists \
         BEGIN SELECT RAISE(ABORT, 'release persistence unavailable'); END",
        "CREATE TRIGGER fail_release_insert BEFORE INSERT ON image_release_checks \
         BEGIN SELECT RAISE(ABORT, 'release persistence unavailable'); END",
        "CREATE TRIGGER fail_release_update BEFORE UPDATE ON image_release_checks \
         BEGIN SELECT RAISE(ABORT, 'release persistence unavailable'); END",
        "CREATE TRIGGER fail_release_delete BEFORE DELETE ON image_release_checks \
         BEGIN SELECT RAISE(ABORT, 'release persistence unavailable'); END",
    ] {
        sqlx::query(statement)
            .execute(&fixture.db)
            .await
            .expect("install the failing trigger");
    }

    let summary = fixture
        .engine
        .check_releases()
        .await
        .expect("the pass answers despite failing persistence");
    assert_eq!(summary.checked, 1, "the pass still answers");
    let stored = image_release_checks::get_image_release_check(&fixture.db, "nginx:stable")
        .await
        .expect("reads still work");
    assert_eq!(
        stored, None,
        "the failing triggers refused the release write"
    );

    let checked = fixture.engine.check(&svc).await;
    assert!(checked.error.is_none(), "Check: {:?}", checked.error);
    assert_eq!(
        checked.result.remote_digest, "sha256:bbbb",
        "{:?}",
        checked.result
    );
    assert_eq!(checked.result.failure_class, "", "{:?}", checked.result);
    let rows = image_checks::list_image_checks_for_ref(&fixture.db, "nginx:stable")
        .await
        .expect("list image checks");
    assert!(
        !rows.is_empty(),
        "the digest check persisted nothing while release persistence was failing"
    );
}

/// Go: `TestCheckReleases_FloatingTagIsNotAFailure`
///
/// Whether a tag is a version is a fact about the tag: a failing registry leaves `latest`
/// scheme-not-understood with no failure, and its repository is never listed.
#[tokio::test]
async fn check_releases_floating_tag_is_not_a_failure() {
    let lister = failing_nginx_lister(Kind::Other, "registry says no");
    let fixture = release_engine(Some(Arc::clone(&lister) as Arc<dyn TagLister>)).await;
    insert_check_svc(&fixture.db, "svc-a", "nginx:latest", "", "").await;

    let summary = fixture
        .engine
        .check_releases()
        .await
        .expect("check releases");

    assert_eq!(summary.results.len(), 1, "results = {:?}", summary.results);
    assert_eq!(
        summary.results[0].status,
        checkmodel::RELEASE_STATUS_SCHEME_NOT_UNDERSTOOD
    );
    assert_eq!(
        summary.results[0].failure_class, "",
        "the registry did nothing wrong"
    );
    assert_eq!(
        lister.total_calls(),
        0,
        "there is no version question to answer"
    );
}

/// Go: `TestCheckReleases_DeferredFailureKeepsItsClass`
///
/// A pass inside the retry window serves the stored failure class (`rate_limited`), never one
/// re-derived from text.
#[tokio::test]
async fn check_releases_deferred_failure_keeps_its_class() {
    let lister = failing_nginx_lister(Kind::RateLimited, "rate limited");
    let fixture = release_engine(Some(lister)).await;
    insert_check_svc(&fixture.db, "svc-a", "nginx:1.2.3", "", "").await;

    fixture.engine.check_releases().await.expect("first pass");
    let first = release_row(&fixture.db, "nginx:1.2.3").await;
    assert_eq!(
        first.failure_class.as_deref(),
        Some(checkmodel::FAILURE_CLASS_RATE_LIMITED)
    );

    // Inside the retry window: the recorded failure is served again.
    fixture.engine.check_releases().await.expect("second pass");
    let second = release_row(&fixture.db, "nginx:1.2.3").await;
    assert_eq!(
        second.failure_class.as_deref(),
        Some(checkmodel::FAILURE_CLASS_RATE_LIMITED),
        "the class survives a deferred pass"
    );
    assert_eq!(second.status, checkmodel::RELEASE_STATUS_CHECK_FAILED);
}

/// Go: `TestCheckReleases_StaleListStillAnswers`
///
/// A repository that fails after a successful listing is still compared against the stored list,
/// the failure travels with the answer, and its last success is not moved.
#[tokio::test]
async fn check_releases_stale_list_still_answers() {
    let lister = nginx_lister(&["1.2.3", "2.0.0"]);
    let mut fixture = release_engine(Some(Arc::clone(&lister) as Arc<dyn TagLister>)).await;
    fixture
        .engine
        .set_release_check_interval(Duration::from_hours(1));
    insert_check_svc(&fixture.db, "svc-a", "nginx:1.2.3", "", "").await;

    fixture.engine.check_releases().await.expect("first pass");
    let answered = release_row(&fixture.db, "nginx:1.2.3")
        .await
        .last_success_at;
    assert!(answered.is_some(), "the first pass succeeded");
    age_nginx_tag_list(&fixture.db, fixture.clock.now()).await;
    lister.set(
        &lister_key("nginx:1.2.3"),
        Err(registry::Error::for_tests(
            Kind::RateLimited,
            "rate limited",
        )),
    );

    fixture.engine.check_releases().await.expect("second pass");

    let row = release_row(&fixture.db, "nginx:1.2.3").await;
    assert_eq!(
        row.status,
        checkmodel::RELEASE_STATUS_MAJOR_AVAILABLE,
        "the release the stale list still shows"
    );
    assert_eq!(
        row.failure_class.as_deref(),
        Some(checkmodel::FAILURE_CLASS_RATE_LIMITED),
        "the failure travels with the stale answer"
    );
    assert_eq!(
        row.last_success_at, answered,
        "nothing succeeded in this pass"
    );
}

/// Go: `TestCheckReleases_WithoutATagListerIsANoop`
///
/// Release detection is optional: without a lister a pass answers nothing.
#[tokio::test]
async fn check_releases_without_a_tag_lister_is_a_noop() {
    let fixture = release_engine(None).await;
    insert_check_svc(&fixture.db, "svc-a", "nginx:1.2.3", "", "").await;

    let summary = fixture
        .engine
        .check_releases()
        .await
        .expect("check releases");

    assert_eq!(summary.checked, 0);
}

/// Go: `TestReleaseExceedsWatermark`
///
/// Versions are compared as versions, an unreadable watermark counts as never notified, and an
/// unreadable version is newer than nothing.
#[test]
fn release_exceeds_watermark() {
    let cases = [
        ("nothing detected", "", "2.0.0", false),
        ("never notified", "2.0.0", "", true),
        ("same version", "2.0.0", "2.0.0", false),
        ("older version", "1.9.9", "2.0.0", false),
        ("single-digit rollover is numeric", "10", "9", true),
        ("minor rollover is numeric", "1.10.0", "1.9.9", true),
        (
            "v prefix does not change the comparison",
            "v2.0.1",
            "v2.0.0",
            true,
        ),
        (
            "a stable release outranks its prerelease",
            "2.0.0",
            "2.0.0-rc1",
            true,
        ),
        (
            "an unreadable watermark counts as never notified",
            "2.0.0",
            "garbage",
            true,
        ),
        (
            "an unreadable version is not newer than anything",
            "garbage",
            "1.0.0",
            false,
        ),
    ];
    for (name, version, watermark, want) in cases {
        assert_eq!(
            crate::image::check::release_exceeds_watermark(version, watermark),
            want,
            "{name}: release_exceeds_watermark({version:?}, {watermark:?})"
        );
    }
}
