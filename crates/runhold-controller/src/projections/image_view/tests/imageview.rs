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

//! `imageview_test.go`: the aggregate's state, check data and users, read through the JSON the
//! endpoint serves so the assertions see its field names and its absent-versus-null semantics.

use runhold_protocol::labels::Defaults;
use serde_json::{Value, json};
use sqlx::SqlitePool;

use crate::db::repo::containers::{UpsertContainer, upsert_container};
use crate::db::repo::image_checks::{UpsertImageCheck, upsert_image_check};
use crate::db::repo::nodes::{UpsertNode, upsert_node_rows};
use crate::db::repo::services::{UpsertService, upsert_service_rows};
use crate::db::repo::tasks::{UpsertTask, upsert_task_rows};
use crate::db::testing::memory;
use crate::image::checkmodel::{
    STATE_CURRENT, STATE_MONITOR, STATE_NO_CREDENTIAL, STATE_PINNED, STATE_SEMVER_PINNED,
    STATE_UPDATE_AVAILABLE,
};
use crate::projections::image_view::list;

/// The collection time every seeded row carries; nothing here reads it.
pub(super) const COLLECTED_AT: &str = "2026-10-23T12:00:00Z";

/// The rows `list` builds with no configured label defaults, through their JSON encoding
/// (`listImages`).
pub(super) async fn list_images(db: &SqlitePool) -> Vec<Value> {
    let items = list(db, &Defaults::default()).await.expect("list images");
    let Value::Array(items) = serde_json::to_value(items).expect("encode images") else {
        panic!("the images encode as an array");
    };
    items
}

/// A service row with `apitest.SeedService`'s defaults: replicated, collected now.
pub(super) async fn seed_service(db: &SqlitePool, service: UpsertService) {
    let service = UpsertService {
        name: if service.name.is_empty() {
            service.service_id.clone()
        } else {
            service.name
        },
        mode: "replicated".to_owned(),
        collected_at: COLLECTED_AT.to_owned(),
        ..service
    };
    upsert_service_rows(db, &service)
        .await
        .expect("seed service");
}

/// A service running `image_ref`, with `labels` when given.
pub(super) async fn seed_labeled_service(
    db: &SqlitePool,
    service_id: &str,
    image_ref: &str,
    labels: Option<&str>,
) {
    seed_service(
        db,
        UpsertService {
            service_id: service_id.to_owned(),
            name: "app".to_owned(),
            image_ref: image_ref.to_owned(),
            labels: labels.map(str::to_owned),
            ..UpsertService::default()
        },
    )
    .await;
}

/// A container row with `apitest.SeedContainer`'s defaults: collected now.
pub(super) async fn seed_container(db: &SqlitePool, container: UpsertContainer) {
    let container = UpsertContainer {
        collected_at: COLLECTED_AT.to_owned(),
        ..container
    };
    upsert_container(db, &container)
        .await
        .expect("seed container");
}

/// A node row with `apitest.SeedNode`'s defaults: a ready, active linux worker.
pub(super) async fn seed_node(db: &SqlitePool, node_id: &str, arch: &str) {
    upsert_node_rows(
        db,
        &UpsertNode {
            node_id: node_id.to_owned(),
            hostname: node_id.to_owned(),
            role: "worker".to_owned(),
            availability: "active".to_owned(),
            status: "ready".to_owned(),
            engine_version: "27.0.0".to_owned(),
            os: "linux".to_owned(),
            arch: arch.to_owned(),
            collected_at: COLLECTED_AT.to_owned(),
            ..UpsertNode::default()
        },
    )
    .await
    .expect("seed node");
}

/// A running task of `service_id` on `node_id`.
pub(super) async fn seed_task(
    db: &SqlitePool,
    task_id: &str,
    service_id: &str,
    node_id: &str,
    image_ref: &str,
    digest: Option<&str>,
) {
    upsert_task_rows(
        db,
        &UpsertTask {
            task_id: task_id.to_owned(),
            service_id: Some(service_id.to_owned()),
            node_id: Some(node_id.to_owned()),
            image_ref: image_ref.to_owned(),
            image_digest: digest.map(str::to_owned),
            current_state: "running".to_owned(),
            desired_state: "running".to_owned(),
            collected_at: COLLECTED_AT.to_owned(),
            ..UpsertTask::default()
        },
    )
    .await
    .expect("seed task");
}

/// One check row, as the engine records it.
pub(super) async fn seed_check(db: &SqlitePool, check: UpsertImageCheck) {
    upsert_image_check(db, &check)
        .await
        .expect("upsert image check");
}

/// A failed `linux/amd64` check of `image_ref` that matched no credential for ghcr.io.
async fn seed_no_credential(db: &SqlitePool, image_ref: &str) {
    seed_check(
        db,
        UpsertImageCheck {
            image_ref: image_ref.to_owned(),
            platform: "linux/amd64".to_owned(),
            failure_class: Some("no_credential".to_owned()),
            failure_detail: Some(r#"no credential configured for "ghcr.io""#.to_owned()),
            last_check_at: 1,
            ..UpsertImageCheck::default()
        },
    )
    .await;
}

/// The only row, failing unless there is exactly one.
fn only(items: &[Value]) -> &Value {
    assert_eq!(items.len(), 1, "items: {items:?}");
    &items[0]
}

/// Go: `TestImagesList_SemverPinnedState`
/// A semver-pinned reference reads semver-pinned and blocked, not the historical pinned mismap.
#[tokio::test]
async fn images_list_semver_pinned_state() {
    let db = memory().await;
    seed_labeled_service(&db, "svc-img-semver", "nginx:1.27.3", None).await;
    let items = list_images(&db).await;
    let row = only(&items);
    assert_eq!(row["updateState"], STATE_SEMVER_PINNED);
    assert_eq!(row["decision"], "blocked");
}

/// Go: `TestImagesList_DisabledOutranksASemverPin`
/// `runhold.update=disabled` on a semver-looking tag reads as the label in force, monitor and
/// skipped, not as a pin the operator did not choose.
#[tokio::test]
async fn images_list_disabled_outranks_a_semver_pin() {
    let db = memory().await;
    seed_labeled_service(
        &db,
        "svc-img-disabled",
        "busybox:1.36",
        Some(r#"{"runhold.update":"disabled"}"#),
    )
    .await;
    let items = list_images(&db).await;
    let row = only(&items);
    assert_eq!(row["updateState"], STATE_MONITOR);
    assert_eq!(row["decision"], "skipped");
}

/// Go: `TestImagesList_DigestPinnedState`
/// A digest-only reference reads pinned and unsafe, never semver-pinned.
#[tokio::test]
async fn images_list_digest_pinned_state() {
    let db = memory().await;
    seed_labeled_service(
        &db,
        "svc-img-digest",
        "nginx@sha256:aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111",
        None,
    )
    .await;
    let items = list_images(&db).await;
    let row = only(&items);
    assert_eq!(row["updateState"], STATE_PINNED);
    assert_eq!(row["decision"], "unsafe");
}

/// Go: `TestImagesList_ConcurrentServicesSameDeclaredRef_DifferentOverrides_NoCrossContamination`
/// Two services sharing one declared reference but overriding to different registries do not
/// blend: the failing one's state wins, and the other's success leaks no digest or credential
/// state onto the row.
#[tokio::test]
async fn images_list_shared_declared_ref_different_overrides_no_cross_contamination() {
    let db = memory().await;
    seed_labeled_service(
        &db,
        "svc-img-a",
        "nginx:latest",
        Some(r#"{"runhold.declared-image":"ghcr.io/org/app-a:latest"}"#),
    )
    .await;
    seed_labeled_service(
        &db,
        "svc-img-b",
        "nginx:latest",
        Some(r#"{"runhold.declared-image":"ghcr.io/org/app-b:latest"}"#),
    )
    .await;
    seed_no_credential(&db, "ghcr.io/org/app-a:latest").await;
    seed_check(
        &db,
        UpsertImageCheck {
            image_ref: "ghcr.io/org/app-b:latest".to_owned(),
            platform: "linux/amd64".to_owned(),
            remote_digest: Some("sha256:credentialedsuccess0000000000000000000000".to_owned()),
            last_check_at: 1,
            last_success_at: Some(1),
            anonymous: false,
            ..UpsertImageCheck::default()
        },
    )
    .await;
    let items = list_images(&db).await;
    let row = only(&items);
    assert_eq!(row["updateState"], STATE_NO_CREDENTIAL);
    assert_ne!(
        row.get("anonymous"),
        Some(&Value::Bool(true)),
        "anonymous must reflect A's failed check, never B's credentialed success"
    );
    assert_ne!(
        row["remoteDigest"], "sha256:credentialedsuccess0000000000000000000000",
        "B's digest leaked onto A's failure-state row"
    );
}

/// Go: `TestImagesList_PinnedBaseWithFloatingOverride_ChecksOverride`
/// Pin classification reads the resolved override, so a digest-pinned base with a floating
/// override surfaces the override's recorded failure instead of hiding it behind pinned.
#[tokio::test]
async fn images_list_pinned_base_with_floating_override_checks_override() {
    let db = memory().await;
    seed_labeled_service(
        &db,
        "svc-img-pinned-override",
        "nginx@sha256:aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111aaaa1111",
        Some(r#"{"runhold.declared-image":"ghcr.io/org/app:latest"}"#),
    )
    .await;
    seed_no_credential(&db, "ghcr.io/org/app:latest").await;
    let items = list_images(&db).await;
    assert_eq!(only(&items)["updateState"], STATE_NO_CREDENTIAL);
}

/// Go: `TestImagesList_FloatingBaseWithPinnedOverride_ClassifiesPinned`
/// A floating base whose declared-image override is digest-pinned classifies as pinned.
#[tokio::test]
async fn images_list_floating_base_with_pinned_override_classifies_pinned() {
    let db = memory().await;
    let labels = concat!(
        r#"{"runhold.declared-image":"ghcr.io/org/app@sha256:"#,
        r#"bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222bbbb2222"}"#,
    );
    seed_labeled_service(
        &db,
        "svc-img-floating-pinned-override",
        "nginx:latest",
        Some(labels),
    )
    .await;
    let items = list_images(&db).await;
    assert_eq!(only(&items)["updateState"], STATE_PINNED);
}

/// Go: `TestImagesList_AnonymousFlag`
/// A successful check that matched no credential surfaces `anonymous: true`.
#[tokio::test]
async fn images_list_anonymous_flag() {
    let db = memory().await;
    seed_labeled_service(&db, "svc-img-anon", "nginx:latest", None).await;
    seed_check(
        &db,
        UpsertImageCheck {
            image_ref: "nginx:latest".to_owned(),
            platform: "linux/amd64".to_owned(),
            remote_digest: Some("sha256:anon1111".to_owned()),
            last_check_at: 1,
            last_success_at: Some(1),
            anonymous: true,
            ..UpsertImageCheck::default()
        },
    )
    .await;
    let items = list_images(&db).await;
    assert_eq!(only(&items)["anonymous"], true);
}

/// Go: `TestImagesList_LastSuccessAt`
/// `lastSuccessAt` surfaces the successful check's time.
#[tokio::test]
async fn images_list_last_success_at() {
    let db = memory().await;
    seed_labeled_service(&db, "svc-img-last-success", "nginx:latest", None).await;
    seed_check(
        &db,
        UpsertImageCheck {
            image_ref: "nginx:latest".to_owned(),
            platform: "linux/amd64".to_owned(),
            remote_digest: Some("sha256:success1111".to_owned()),
            last_check_at: 100,
            last_success_at: Some(100),
            ..UpsertImageCheck::default()
        },
    )
    .await;
    let items = list_images(&db).await;
    assert_eq!(only(&items)["lastSuccessAt"], "1970-01-01T00:01:40Z");
}

/// Go: `TestImagesList_LastSuccessAt_NeverSucceeded`
/// A check that only ever failed reports `lastCheckAt` and leaves `lastSuccessAt` absent.
#[tokio::test]
async fn images_list_last_success_at_never_succeeded() {
    let db = memory().await;
    seed_labeled_service(&db, "svc-img-never-success", "nginx:latest", None).await;
    seed_check(
        &db,
        UpsertImageCheck {
            image_ref: "nginx:latest".to_owned(),
            platform: "linux/amd64".to_owned(),
            failure_class: Some("auth".to_owned()),
            last_check_at: 100,
            ..UpsertImageCheck::default()
        },
    )
    .await;
    let items = list_images(&db).await;
    let row = only(&items);
    assert_eq!(row.get("lastSuccessAt"), None, "never succeeded: {row}");
    assert_eq!(row["lastCheckAt"], "1970-01-01T00:01:40Z");
}

/// Go: `TestImagesList_NoCredentialState`
/// A `no_credential` failure reads no-credential with a reason naming the host, not the 401
/// wording of auth-failed.
#[tokio::test]
async fn images_list_no_credential_state() {
    let db = memory().await;
    seed_labeled_service(&db, "svc-img-no-cred", "ghcr.io/org/app:latest", None).await;
    seed_no_credential(&db, "ghcr.io/org/app:latest").await;
    let items = list_images(&db).await;
    let row = only(&items);
    assert_eq!(row["updateState"], STATE_NO_CREDENTIAL);
    let reason = row["reason"].as_str().unwrap_or_default();
    assert!(
        !reason.is_empty() && reason != "registry auth failed (401)",
        "reason = {reason:?}, want a host-naming no-credential message"
    );
}

/// Go: `TestImagesList_MonitorOnlyWithFailure_SurfacesFailureNotMonitor`
/// A recorded registry failure is not masked behind monitor for a monitor-only service.
#[tokio::test]
async fn images_list_monitor_only_with_failure_surfaces_failure_not_monitor() {
    let db = memory().await;
    seed_labeled_service(
        &db,
        "svc-img-monitor-fail",
        "ghcr.io/org/app:latest",
        Some(r#"{"runhold.update":"monitor-only"}"#),
    )
    .await;
    seed_no_credential(&db, "ghcr.io/org/app:latest").await;
    let items = list_images(&db).await;
    assert_eq!(only(&items)["updateState"], STATE_NO_CREDENTIAL);
}

/// Go: `TestImagesList_DeclaredImageLabelOverride_ReasonNamesOverrideHost`
/// The reason names the registry the override resolved against, not the base reference's host.
#[tokio::test]
async fn images_list_declared_image_label_override_reason_names_override_host() {
    let db = memory().await;
    seed_labeled_service(
        &db,
        "svc-img-declared-override",
        "nginx:latest",
        Some(r#"{"runhold.declared-image":"ghcr.io/org/app:stable"}"#),
    )
    .await;
    seed_no_credential(&db, "ghcr.io/org/app:stable").await;
    let items = list_images(&db).await;
    let reason = only(&items)["reason"]
        .as_str()
        .unwrap_or_default()
        .to_owned();
    assert!(reason.contains("ghcr.io"), "reason = {reason:?}");
    assert!(!reason.contains(r#""docker.io""#), "reason = {reason:?}");
}

/// Go: `TestImagesList_MultiPlatformAnonymous_UsesLatestSuccess`
/// The digest and `anonymous` come from the platform that succeeded last, not the one checked
/// last: amd64's stale anonymous success loses to arm64's later credentialed one.
#[tokio::test]
async fn images_list_multi_platform_anonymous_uses_latest_success() {
    let db = memory().await;
    seed_labeled_service(&db, "svc-img-multi-anon", "nginx:latest", None).await;
    let check = |platform: &str, at: i64| UpsertImageCheck {
        image_ref: "nginx:latest".to_owned(),
        platform: platform.to_owned(),
        last_check_at: at,
        ..UpsertImageCheck::default()
    };
    seed_check(
        &db,
        UpsertImageCheck {
            remote_digest: Some("sha256:amd64old0000000000000000000000".to_owned()),
            last_success_at: Some(1),
            anonymous: true,
            ..check("linux/amd64", 1)
        },
    )
    .await;
    seed_check(
        &db,
        UpsertImageCheck {
            remote_digest: Some("sha256:arm64new0000000000000000000000".to_owned()),
            last_success_at: Some(2),
            anonymous: false,
            ..check("linux/arm64", 2)
        },
    )
    .await;
    seed_check(
        &db,
        UpsertImageCheck {
            failure_class: Some("transport".to_owned()),
            ..check("linux/amd64", 3)
        },
    )
    .await;
    let items = list_images(&db).await;
    let row = only(&items);
    assert_eq!(row["remoteDigest"], "sha256:arm64new0000000000000000000000");
    assert_eq!(row.get("anonymous"), Some(&Value::Bool(false)));
}

/// Go: `TestImagesList_ContainerOnlyRow_GetsCheckData`
/// A row only a container tracks still shows the check's times, not just its users.
#[tokio::test]
async fn images_list_container_only_row_gets_check_data() {
    let db = memory().await;
    let tracked = "ghcr.io/acme/orphaned-service-app:latest";
    seed_container(
        &db,
        UpsertContainer {
            container_id: "c1".to_owned(),
            name: "orphaned-app".to_owned(),
            image_ref: tracked.to_owned(),
            status: "running".to_owned(),
            ..UpsertContainer::default()
        },
    )
    .await;
    seed_check(
        &db,
        UpsertImageCheck {
            image_ref: tracked.to_owned(),
            platform: "linux/amd64".to_owned(),
            remote_digest: Some("sha256:containeronly000000000000000000000".to_owned()),
            last_check_at: 100,
            last_success_at: Some(100),
            ..UpsertImageCheck::default()
        },
    )
    .await;
    let items = list_images(&db).await;
    let row = only(&items);
    assert!(
        row.get("lastCheckAt").is_some(),
        "lastCheckAt missing: {row}"
    );
    assert!(
        row.get("lastSuccessAt").is_some(),
        "lastSuccessAt missing: {row}"
    );
}

const ROW_REF: &str = "ghcr.io/acme/app:stable";
const PLATFORM_DIG: &str =
    "sha256:aaaa000000000000000000000000000000000000000000000000000000000000";
const INDEX_DIG: &str = "sha256:bbbb000000000000000000000000000000000000000000000000000000000000";
const STALE_DIG: &str = "sha256:cccc000000000000000000000000000000000000000000000000000000000000";

/// One successful check of [`ROW_REF`], answering both of its digests (`seedRowCheck`).
async fn seed_row_check(db: &SqlitePool, size: Option<i64>) {
    seed_check(
        db,
        UpsertImageCheck {
            image_ref: ROW_REF.to_owned(),
            platform: "linux/amd64".to_owned(),
            remote_digest: Some(PLATFORM_DIG.to_owned()),
            index_digest: Some(INDEX_DIG.to_owned()),
            last_check_at: 100,
            last_success_at: Some(100),
            size_bytes: size,
            ..UpsertImageCheck::default()
        },
    )
    .await;
}

/// A service named after its ID running `image_ref` at `digest` (`seedRowService`).
async fn seed_row_service(db: &SqlitePool, service_id: &str, image_ref: &str, digest: &str) {
    seed_service(
        db,
        UpsertService {
            service_id: service_id.to_owned(),
            image_ref: image_ref.to_owned(),
            image_digest: (!digest.is_empty()).then(|| digest.to_owned()),
            ..UpsertService::default()
        },
    )
    .await;
}

/// A running container on [`ROW_REF`] whose repo digest is `digest`.
fn row_container(container_id: &str, digest: &str) -> UpsertContainer {
    UpsertContainer {
        container_id: container_id.to_owned(),
        name: "app".to_owned(),
        image_ref: ROW_REF.to_owned(),
        image_digest: Some(format!("ghcr.io/acme/app@{digest}")),
        status: "running".to_owned(),
        ..UpsertContainer::default()
    }
}

/// Go: `TestImagesList_MixedContributorsFoldToStale`
/// Each workload's state is derived from its own running digest, and one stale workload makes
/// the row stale whichever is listed first.
#[tokio::test]
async fn images_list_mixed_contributors_fold_to_stale() {
    let db = memory().await;
    seed_row_check(&db, None).await;
    seed_row_service(&db, "svc-a-current", ROW_REF, INDEX_DIG).await;
    seed_row_service(&db, "svc-b-stale", ROW_REF, STALE_DIG).await;
    let items = list_images(&db).await;
    assert_eq!(only(&items)["updateState"], STATE_UPDATE_AVAILABLE);
}

/// Go: `TestImagesList_IndexDigestMatchReadsCurrent`
/// A service running the index digest Swarm resolved is current against a check that answers
/// the platform digest beside it.
#[tokio::test]
async fn images_list_index_digest_match_reads_current() {
    let db = memory().await;
    seed_row_check(&db, None).await;
    seed_row_service(&db, "svc-index", ROW_REF, INDEX_DIG).await;
    let items = list_images(&db).await;
    let row = only(&items);
    assert_eq!(row["updateState"], STATE_CURRENT);
    assert_eq!(row["indexDigest"], INDEX_DIG);
}

/// Go: `TestImagesList_RunningDigestIsTheWinners`
/// The row's running digest is the one its state was derived from, the stale winner's, even
/// when a current workload is listed first; a container's repo digest is shown bare.
#[tokio::test]
async fn images_list_running_digest_is_the_winners() {
    for case in ["service", "container"] {
        let db = memory().await;
        seed_row_check(&db, None).await;
        seed_row_service(&db, "svc-a-current", ROW_REF, INDEX_DIG).await;
        if case == "service" {
            seed_row_service(&db, "svc-b-stale", ROW_REF, STALE_DIG).await;
        } else {
            seed_container(&db, row_container("ctr-stale", STALE_DIG)).await;
        }
        let items = list_images(&db).await;
        let row = only(&items);
        assert_eq!(row["updateState"], STATE_UPDATE_AVAILABLE, "{case}");
        assert_eq!(row["runningDigest"], STALE_DIG, "{case}");
    }
}

/// Go: `TestImagesList_KernelArchNodeSharesTheCheckPlatform`
/// A node reporting `x86_64` runs `linux/amd64`, the platform its check is stored under, so
/// the node entry names that platform and finds the size the check measured.
#[tokio::test]
async fn images_list_kernel_arch_node_shares_the_check_platform() {
    let db = memory().await;
    seed_row_service(&db, "svc-kernel", ROW_REF, INDEX_DIG).await;
    seed_row_check(&db, Some(4096)).await;
    seed_node(&db, "node-kernel", "x86_64").await;
    seed_task(
        &db,
        "task-kernel",
        "svc-kernel",
        "node-kernel",
        ROW_REF,
        Some(INDEX_DIG),
    )
    .await;
    let items = list_images(&db).await;
    assert_eq!(
        only(&items)["nodes"],
        json!([{
            "nodeId": "node-kernel",
            "platform": "linux/amd64",
            "digest": INDEX_DIG,
            "sizeBytes": 4096,
        }])
    );
}

/// Go: `TestImagesList_DigestQualifiedSpellingSharesTheRow`
/// A `tag@digest` service spelling shares the base reference's row with a container on the tag,
/// and a row only digest-qualified services back is still listed under its base reference.
#[tokio::test]
async fn images_list_digest_qualified_spelling_shares_the_row() {
    let db = memory().await;
    seed_row_check(&db, None).await;
    seed_row_service(
        &db,
        "svc-stack",
        &format!("{ROW_REF}@{INDEX_DIG}"),
        INDEX_DIG,
    )
    .await;
    seed_row_service(
        &db,
        "svc-other-stack",
        &format!("nginx:1.27@{INDEX_DIG}"),
        INDEX_DIG,
    )
    .await;
    seed_container(&db, row_container("ctr-tag", INDEX_DIG)).await;
    let items = list_images(&db).await;
    let refs: Vec<&str> = items
        .iter()
        .map(|item| item["imageRef"].as_str().unwrap_or_default())
        .collect();
    assert_eq!(refs, ["docker.io/library/nginx:1.27", ROW_REF]);
    let shared = &items[1];
    assert_eq!(shared["usedByServices"], json!(["svc-stack"]));
    assert_eq!(shared["usedByContainers"], json!(["ctr-tag"]));
}

/// Go: `TestImagesList_ContainerOnlyRowGetsAState`
/// A container's image has a state of its own, derived the way a service's is.
#[tokio::test]
async fn images_list_container_only_row_gets_a_state() {
    let db = memory().await;
    seed_row_check(&db, None).await;
    seed_container(&db, row_container("ctr-stale", STALE_DIG)).await;
    let items = list_images(&db).await;
    assert_eq!(only(&items)["updateState"], STATE_UPDATE_AVAILABLE);
}

/// Go: `TestImagesList_OneOffOnlyRowStillShowsItsCheck`
/// A row only a `compose run` one-off backs has no state, but still shows the check the engine
/// stored for its image.
#[tokio::test]
async fn images_list_one_off_only_row_still_shows_its_check() {
    let db = memory().await;
    seed_row_check(&db, None).await;
    seed_container(
        &db,
        UpsertContainer {
            container_id: "ctr-run".to_owned(),
            name: "app-run-1".to_owned(),
            image_ref: ROW_REF.to_owned(),
            status: "exited".to_owned(),
            compose_project: Some("app".to_owned()),
            compose_service: Some("app".to_owned()),
            labels: Some(r#"{"com.docker.compose.oneoff":"True"}"#.to_owned()),
            ..UpsertContainer::default()
        },
    )
    .await;
    let items = list_images(&db).await;
    let row = only(&items);
    assert_eq!(
        row.get("updateState"),
        None,
        "no workload backs the row: {row}"
    );
    assert!(
        row.get("lastCheckAt").is_some(),
        "lastCheckAt missing: {row}"
    );
}

/// Go: `TestImagesList_ImageIDReferenceAddsNoRow`
/// A container whose reference is its image ID, full or short, adds no
/// `docker.io/library/sha256` row; a container on the same image under its name still has one.
#[tokio::test]
async fn images_list_image_id_reference_adds_no_row() {
    const IMAGE_ID: &str =
        "sha256:3333333333333333333333333333333333333333333333333333333333333333";
    let db = memory().await;
    seed_row_check(&db, None).await;
    for (container_id, image_ref) in [
        ("ctr-full-id", IMAGE_ID),
        (
            "ctr-short-id",
            &IMAGE_ID["sha256:".len().."sha256:".len() + 12],
        ),
    ] {
        seed_container(
            &db,
            UpsertContainer {
                container_id: container_id.to_owned(),
                name: "by-id".to_owned(),
                image_ref: image_ref.to_owned(),
                image_id: Some(IMAGE_ID.to_owned()),
                status: "running".to_owned(),
                ..UpsertContainer::default()
            },
        )
        .await;
    }
    seed_container(
        &db,
        UpsertContainer {
            container_id: "ctr-named".to_owned(),
            image_id: Some(IMAGE_ID.to_owned()),
            ..row_container("ctr-named", STALE_DIG)
        },
    )
    .await;
    let items = list_images(&db).await;
    assert_eq!(only(&items)["usedByContainers"], json!(["ctr-named"]));
}

/// Go: `TestImagesList_UsedByNamesEachWorkloadOnce`
/// A Swarm task's container is not listed again beside its service, consumers are named, and a
/// task container whose service is not listed, or a standalone one, stays a container; the
/// left-out task container still supplies the running digest its service's spec lacks.
#[tokio::test]
async fn images_list_used_by_names_each_workload_once() {
    let db = memory().await;
    seed_service(
        &db,
        UpsertService {
            service_id: "svc-bash".to_owned(),
            name: "rhlab_bash".to_owned(),
            image_ref: "bash:5.2".to_owned(),
            ..UpsertService::default()
        },
    )
    .await;
    for (id, name, service, digest) in [
        (
            "ctr-task",
            "rhlab_bash.1.abc",
            Some("svc-bash"),
            Some("bash@sha256:aaaa"),
        ),
        ("ctr-orphan-task", "gone.1.def", Some("svc-gone"), None),
        ("ctr-solo", "solo-bash", None, None),
    ] {
        seed_container(
            &db,
            UpsertContainer {
                container_id: id.to_owned(),
                name: name.to_owned(),
                image_ref: "bash:5.2".to_owned(),
                status: "running".to_owned(),
                swarm_service_id: service.map(str::to_owned),
                image_digest: digest.map(str::to_owned),
                ..UpsertContainer::default()
            },
        )
        .await;
    }
    let items = list_images(&db).await;
    let row = only(&items);
    assert_eq!(row["usedByServices"], json!(["svc-bash"]));
    assert_eq!(
        row["usedByContainers"],
        json!(["ctr-orphan-task", "ctr-solo"]),
        "the task of the listed service is left out"
    );
    assert_eq!(
        row["usedBy"],
        json!([
            {"type": "service", "id": "svc-bash", "name": "rhlab_bash"},
            {"type": "container", "id": "ctr-orphan-task", "name": "gone.1.def"},
            {"type": "container", "id": "ctr-solo", "name": "solo-bash"},
        ])
    );
    assert_eq!(row["runningDigest"], "sha256:aaaa");
}
