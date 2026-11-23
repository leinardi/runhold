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

//! Test doubles of the engine's collaborators (Go's `fakeRegistryClient` and its siblings) and
//! the hook that interposes on reconciliation's list-then-delete window
//! (`refreshOnListQueries`).

use std::collections::HashMap;
use std::sync::atomic::{AtomicBool, AtomicI64, AtomicUsize, Ordering};
use std::sync::{Arc, Mutex, PoisonError};

use clock::Clock;
use futures_util::future::BoxFuture;
use jiff::Timestamp;
use runhold_protocol::image::Ref;
use runhold_protocol::labels::Defaults;
use runhold_protocol::platform::Platform;
use sqlx::SqlitePool;
use tokio::sync::{Notify, Semaphore};

use super::{Engine, Registry, TagLister};
use crate::db::repo::containers::{self, UpsertContainer};
use crate::db::repo::image_checks::{self, ImageCheck, UpsertImageCheck};
use crate::db::repo::nodes::{self, UpsertNode};
use crate::db::repo::services::{self, Service, UpsertService};
use crate::db::repo::tasks::{self, UpsertTask};
use crate::eventbus::Bus;
use crate::image::registry::{self, Kind, RemoteDigest, platform_label};

/// One canned answer.
pub(crate) type Answer = Result<RemoteDigest, registry::Error>;

/// A registry answering the same for every platform, or per platform with a fallback
/// (`fakeRegistryClient`, `perPlatformFakeClient`), counting what it was asked.
#[derive(Debug, Default)]
pub(crate) struct FakeRegistry {
    pub(crate) fallback: Option<Answer>,
    pub(crate) by_platform: HashMap<String, Answer>,
    pub(crate) calls: AtomicUsize,
}

impl FakeRegistry {
    /// Every platform resolves to `remote`.
    pub(crate) fn answering(remote: RemoteDigest) -> Arc<Self> {
        Arc::new(Self {
            fallback: Some(Ok(remote)),
            ..Self::default()
        })
    }

    /// Every platform fails with `kind`.
    pub(crate) fn failing(kind: Kind, text: &str) -> Arc<Self> {
        Arc::new(Self {
            fallback: Some(Err(registry::Error::for_tests(kind, text))),
            ..Self::default()
        })
    }

    /// Answers by platform label, the fallback for the rest.
    pub(crate) fn per_platform(
        by_platform: HashMap<String, Answer>,
        fallback: Answer,
    ) -> Arc<Self> {
        Arc::new(Self {
            fallback: Some(fallback),
            by_platform,
            calls: AtomicUsize::new(0),
        })
    }

    /// How many resolutions were asked for.
    pub(crate) fn calls(&self) -> usize {
        self.calls.load(Ordering::SeqCst)
    }
}

impl Registry for FakeRegistry {
    fn resolve_digest<'call>(
        &'call self,
        _reference: &'call Ref,
        platform: &'call Platform,
    ) -> BoxFuture<'call, Answer> {
        self.calls.fetch_add(1, Ordering::SeqCst);
        let answer = self
            .by_platform
            .get(&platform_label(platform))
            .or(self.fallback.as_ref())
            .cloned()
            .unwrap_or_else(|| Ok(RemoteDigest::default()));
        Box::pin(async move { answer })
    }
}

/// A registry answering per registry host (`perRegistryClient`); a host it was not given is a
/// test setup bug, answered with a failure no check classifies as a registry refusal.
#[derive(Debug, Default)]
pub(crate) struct PerRegistry {
    pub(crate) by_registry: HashMap<String, Answer>,
}

impl PerRegistry {
    /// Answers by registry host.
    pub(crate) fn new(by_registry: HashMap<String, Answer>) -> Arc<Self> {
        Arc::new(Self { by_registry })
    }
}

impl Registry for PerRegistry {
    fn resolve_digest<'call>(
        &'call self,
        reference: &'call Ref,
        _platform: &'call Platform,
    ) -> BoxFuture<'call, Answer> {
        let answer = self
            .by_registry
            .get(&reference.registry)
            .cloned()
            .unwrap_or_else(|| {
                Err(registry::Error::for_tests(
                    Kind::Other,
                    "perRegistryClient: unexpected registry",
                ))
            });
        Box::pin(async move { answer })
    }
}

/// A registry that signals when a resolution starts and parks until released
/// (`blockingRegistryClient`).
#[derive(Debug)]
pub(crate) struct BlockingRegistry {
    pub(crate) remote: RemoteDigest,
    pub(crate) entered: Arc<Notify>,
    pub(crate) release: Arc<Semaphore>,
    pub(crate) first: AtomicBool,
}

impl BlockingRegistry {
    pub(crate) fn new(remote: RemoteDigest) -> Arc<Self> {
        Arc::new(Self {
            remote,
            entered: Arc::new(Notify::new()),
            release: Arc::new(Semaphore::new(0)),
            first: AtomicBool::new(true),
        })
    }
}

impl Registry for BlockingRegistry {
    fn resolve_digest<'call>(
        &'call self,
        _reference: &'call Ref,
        _platform: &'call Platform,
    ) -> BoxFuture<'call, Answer> {
        Box::pin(async move {
            if self.first.swap(false, Ordering::SeqCst) {
                self.entered.notify_one();
            }
            let _permit = self
                .release
                .acquire()
                .await
                .expect("the semaphore stays open");
            Ok(self.remote.clone())
        })
    }
}

/// A tag lister answering per repository (`fakeTagLister`), counting its calls per repository.
#[derive(Debug, Default)]
pub(crate) struct FakeTagLister {
    pub(crate) tags: Mutex<HashMap<String, Result<Vec<String>, registry::Error>>>,
    pub(crate) calls: Mutex<HashMap<String, usize>>,
}

impl FakeTagLister {
    /// The repository key of `reference` as the fake files it: `<registry>/<repository>`.
    pub(crate) fn key(reference: &Ref) -> String {
        format!("{}/{}", reference.registry, reference.repository)
    }

    /// Answers `answer` for the repository `key`.
    pub(crate) fn set(&self, key: &str, answer: Result<Vec<String>, registry::Error>) {
        self.tags
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .insert(key.to_owned(), answer);
    }

    /// Every listing asked for.
    pub(crate) fn total_calls(&self) -> usize {
        self.calls
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .values()
            .sum()
    }
}

impl TagLister for FakeTagLister {
    fn list_tags<'call>(
        &'call self,
        reference: &'call Ref,
    ) -> BoxFuture<'call, Result<Vec<String>, registry::Error>> {
        let key = Self::key(reference);
        *self
            .calls
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .entry(key.clone())
            .or_default() += 1;
        let answer = self
            .tags
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .get(&key)
            .cloned()
            .unwrap_or_else(|| Ok(Vec::new()));
        Box::pin(async move { answer })
    }
}

/// A row refreshed right after reconciliation lists a reference's rows, before it deletes.
#[derive(Debug, Clone)]
pub(crate) struct RefreshOnList {
    pub(crate) image_ref: String,
    pub(crate) platform: String,
    /// The refresh's `last_check_at`.
    pub(crate) at: i64,
    pub(crate) refreshed: Arc<AtomicBool>,
}

/// The engine's test hooks.
#[derive(Debug, Default)]
pub(crate) struct Hooks {
    refresh_on_list: Mutex<Option<RefreshOnList>>,
}

impl Hooks {
    /// Arms one refresh after the next listing of its reference.
    pub(crate) fn refresh_on_list(&self, refresh: RefreshOnList) {
        *self
            .refresh_on_list
            .lock()
            .unwrap_or_else(PoisonError::into_inner) = Some(refresh);
    }

    /// Runs the armed refresh when reconciliation just listed its reference.
    pub(super) async fn after_list(&self, db: &SqlitePool, resolved_ref: &str) {
        let armed = {
            let mut slot = self
                .refresh_on_list
                .lock()
                .unwrap_or_else(PoisonError::into_inner);
            if slot
                .as_ref()
                .is_some_and(|refresh| refresh.image_ref == resolved_ref)
            {
                slot.take()
            } else {
                None
            }
        };
        let Some(refresh) = armed else {
            return;
        };
        let row = UpsertImageCheck {
            image_ref: refresh.image_ref.clone(),
            platform: refresh.platform.clone(),
            remote_digest: Some("sha256:refreshedconcurrently".to_owned()),
            last_check_at: refresh.at,
            ..UpsertImageCheck::default()
        };
        if image_checks::upsert_image_check(db, &row).await.is_ok() {
            refresh.refreshed.store(true, Ordering::SeqCst);
        }
    }
}

impl Engine {
    /// The engine's test hooks.
    pub(crate) const fn hooks(&self) -> &Hooks {
        &self.hooks
    }
}

/// The second every fixture clock starts at (2026-11-18T10:00:00Z).
pub(crate) const NOW: i64 = 1_794_996_000;

/// What every seeded row says it was collected at: the agent's text, never compared here.
const COLLECTED_AT: &str = "2026-11-18T10:00:00Z";

/// `linux/amd64`, the default platform.
pub(crate) const AMD64: &str = "linux/amd64";
/// `linux/arm64`.
pub(crate) const ARM64: &str = "linux/arm64";

/// A clock standing still at whole seconds until a test moves it, so a test decides whether two
/// writes share a second rather than the wall clock (Go's scans are minutes apart).
#[derive(Debug)]
pub(crate) struct StepClock {
    second: AtomicI64,
}

impl StepClock {
    /// A clock at [`NOW`].
    pub(crate) fn new() -> Arc<Self> {
        Arc::new(Self {
            second: AtomicI64::new(NOW),
        })
    }

    /// The current second.
    pub(crate) fn second(&self) -> i64 {
        self.second.load(Ordering::SeqCst)
    }

    /// Moves the clock `seconds` forward.
    pub(crate) fn advance(&self, seconds: i64) {
        self.second.fetch_add(seconds, Ordering::SeqCst);
    }
}

impl Clock for StepClock {
    fn now(&self) -> Timestamp {
        Timestamp::from_second(self.second()).expect("the fixture second is in range")
    }
}

/// An engine over `db` with no label defaults (`New(queries, client, eventbus.New(), …)`).
pub(crate) fn new_engine(
    db: &SqlitePool,
    registry: Arc<dyn Registry>,
    clock: &Arc<StepClock>,
) -> Engine {
    new_engine_with(db, registry, clock, Defaults::default())
}

/// [`new_engine`] with controller-wide label `defaults`.
pub(crate) fn new_engine_with(
    db: &SqlitePool,
    registry: Arc<dyn Registry>,
    clock: &Arc<StepClock>,
    defaults: Defaults,
) -> Engine {
    let clock: Arc<dyn Clock> = Arc::clone(clock) as Arc<dyn Clock>;
    Engine::new(
        db.clone(),
        registry,
        Some(Bus::new()),
        defaults,
        clock,
        Arc::new(crate::metrics::Noop),
    )
}

/// `Some` for a non-empty text, Go's `sql.NullString{Valid: s != ""}`.
fn non_empty(text: &str) -> Option<String> {
    (!text.is_empty()).then(|| text.to_owned())
}

/// A replicated service with an optional running digest and label JSON (`insertCheckSvc`).
pub(crate) async fn insert_service(
    db: &SqlitePool,
    service_id: &str,
    image_ref: &str,
    running_digest: &str,
    labels: &str,
) {
    insert_service_declared(db, service_id, image_ref, "", running_digest, labels).await;
}

/// [`insert_service`] with the spec's declared reference (`insertCheckSvcWithDeclared`).
pub(crate) async fn insert_service_declared(
    db: &SqlitePool,
    service_id: &str,
    image_ref: &str,
    declared_image_ref: &str,
    running_digest: &str,
    labels: &str,
) {
    let row = UpsertService {
        service_id: service_id.to_owned(),
        name: service_id.to_owned(),
        mode: "replicated".to_owned(),
        image_ref: image_ref.to_owned(),
        declared_image_ref: non_empty(declared_image_ref),
        image_digest: non_empty(running_digest),
        labels: non_empty(labels),
        collected_at: COLLECTED_AT.to_owned(),
        ..UpsertService::default()
    };
    services::upsert_service_rows(db, &row)
        .await
        .unwrap_or_else(|error| panic!("upsert service {service_id}: {error}"));
}

/// The service row `service_id` (`fetchCheckSvc`).
pub(crate) async fn fetch_service(db: &SqlitePool, service_id: &str) -> Service {
    services::get_service_by_id(db, service_id)
        .await
        .unwrap_or_else(|error| panic!("get service {service_id}: {error}"))
        .unwrap_or_else(|| panic!("service {service_id} exists"))
}

/// A ready worker node reporting `os`/`arch`, either possibly empty (not collected yet).
pub(crate) async fn insert_node(db: &SqlitePool, node_id: &str, os: &str, arch: &str) {
    let row = UpsertNode {
        node_id: node_id.to_owned(),
        hostname: node_id.to_owned(),
        role: "worker".to_owned(),
        availability: "active".to_owned(),
        status: "ready".to_owned(),
        engine_version: "27.0.0".to_owned(),
        os: os.to_owned(),
        arch: arch.to_owned(),
        collected_at: COLLECTED_AT.to_owned(),
        ..UpsertNode::default()
    };
    nodes::upsert_node_rows(db, &row)
        .await
        .unwrap_or_else(|error| panic!("upsert node {node_id}: {error}"));
}

/// A running task of `service_id`, on `node_id` when given, running `running_digest`.
pub(crate) async fn insert_task(
    db: &SqlitePool,
    task_id: &str,
    service_id: &str,
    node_id: Option<&str>,
    running_digest: &str,
) {
    let row = UpsertTask {
        task_id: task_id.to_owned(),
        service_id: Some(service_id.to_owned()),
        node_id: node_id.map(str::to_owned),
        image_ref: "nginx:latest".to_owned(),
        image_digest: non_empty(running_digest),
        current_state: "running".to_owned(),
        desired_state: "running".to_owned(),
        collected_at: COLLECTED_AT.to_owned(),
        ..UpsertTask::default()
    };
    tasks::upsert_task_rows(db, &row)
        .await
        .unwrap_or_else(|error| panic!("upsert task {task_id}: {error}"));
}

/// A `linux/<arch>` node and a running task linking it to `service_id`, the data platform
/// inference reads (`insertTestNodeAndTask`).
pub(crate) async fn insert_node_and_task(
    db: &SqlitePool,
    node_id: &str,
    task_id: &str,
    service_id: &str,
    arch: &str,
    running_digest: &str,
) {
    insert_node(db, node_id, "linux", arch).await;
    insert_task(db, task_id, service_id, Some(node_id), running_digest).await;
}

/// A running container of the Compose service `media/web`, with its platform when given and
/// its labels when not empty (`insertComposeContainerWithLabels`). No agent: these fixtures are
/// about what the engine does with a container row, and an agent would only add a foreign key.
pub(crate) async fn insert_compose_container(
    db: &SqlitePool,
    container_id: &str,
    image_ref: &str,
    platform_os: &str,
    platform_arch: &str,
    labels: &str,
) {
    let row = UpsertContainer {
        container_id: container_id.to_owned(),
        name: container_id.to_owned(),
        image_ref: image_ref.to_owned(),
        status: "running".to_owned(),
        labels: non_empty(labels),
        compose_project: Some("media".to_owned()),
        compose_service: Some("web".to_owned()),
        platform_os: non_empty(platform_os),
        platform_arch: non_empty(platform_arch),
        collected_at: COLLECTED_AT.to_owned(),
        ..UpsertContainer::default()
    };
    upsert_container(db, &row).await;
}

/// Records `row` as collected now.
pub(crate) async fn upsert_container(db: &SqlitePool, row: &UpsertContainer) {
    let row = UpsertContainer {
        collected_at: COLLECTED_AT.to_owned(),
        ..row.clone()
    };
    containers::upsert_container(db, &row)
        .await
        .unwrap_or_else(|error| panic!("upsert container {}: {error}", row.container_id));
}

/// Records `check`.
pub(crate) async fn upsert_check(db: &SqlitePool, check: &UpsertImageCheck) {
    image_checks::upsert_image_check(db, check)
        .await
        .unwrap_or_else(|error| panic!("seed image check {}: {error}", check.platform));
}

/// A row for `platform` of `image_ref` last checked at `at`, carrying nothing else.
pub(crate) async fn seed_check(db: &SqlitePool, image_ref: &str, platform: &str, at: i64) {
    let check = UpsertImageCheck {
        image_ref: image_ref.to_owned(),
        platform: platform.to_owned(),
        last_check_at: at,
        ..UpsertImageCheck::default()
    };
    upsert_check(db, &check).await;
}

/// The row for `platform` of `image_ref`, if any.
pub(crate) async fn check_row(
    db: &SqlitePool,
    image_ref: &str,
    platform: &str,
) -> Option<ImageCheck> {
    image_checks::get_image_check(db, image_ref, platform)
        .await
        .unwrap_or_else(|error| panic!("get image check {image_ref} {platform}: {error}"))
}

/// Every row of `image_ref`.
pub(crate) async fn check_rows(db: &SqlitePool, image_ref: &str) -> Vec<ImageCheck> {
    image_checks::list_image_checks_for_ref(db, image_ref)
        .await
        .unwrap_or_else(|error| panic!("list image checks {image_ref}: {error}"))
}
