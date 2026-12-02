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

//! `release_test.go`: the release answer folded across a row's users, and the major-available
//! overlay on its state.

use serde_json::Value;
use sqlx::SqlitePool;

use super::imageview::{list_images, seed_container, seed_labeled_service};
use crate::db::repo::containers::UpsertContainer;
use crate::db::repo::image_release_checks::{UpsertImageReleaseCheck, upsert_image_release_check};
use crate::db::testing::memory;
use crate::image::checkmodel::{STATE_LOCAL_IMAGE, STATE_MAJOR_AVAILABLE};

/// The one reference every service in these tests runs.
const RELEASE_TEST_REF: &str = "nginx:1.2.3";

/// A stored detection of [`RELEASE_TEST_REF`] that found a newer major (`seedReleaseRow`).
async fn seed_release_row(db: &SqlitePool) {
    upsert_image_release_check(
        db,
        &UpsertImageReleaseCheck {
            image_ref: RELEASE_TEST_REF.to_owned(),
            repository: "index.docker.io/library/nginx".to_owned(),
            running_tag: "1.2.3".to_owned(),
            status: "major-available".to_owned(),
            latest_major: Some("2.0.0".to_owned()),
            candidates_json: r#"[{"tag":"2.0.0","kind":"major"}]"#.to_owned(),
            checked_at: 1_700_000_000,
            last_success_at: Some(1_700_000_000),
            ..UpsertImageReleaseCheck::default()
        },
    )
    .await
    .expect("seed release check");
}

/// A service on [`RELEASE_TEST_REF`] with `labels` (`seedReleaseService`).
async fn seed_release_service(db: &SqlitePool, service_id: &str, labels: Option<&str>) {
    seed_labeled_service(db, service_id, RELEASE_TEST_REF, labels).await;
}

/// The only row, failing unless there is exactly one aggregate row.
async fn only_row(db: &SqlitePool) -> Value {
    let mut items = list_images(db).await;
    assert_eq!(items.len(), 1, "want 1 aggregate row: {items:?}");
    items.remove(0)
}

/// Go: `TestImagesList_ReleaseFoldsAcrossUsers`
/// Three users, three policies: the detection stands while one still asks, and the source is
/// mixed because the ones asking reached their policy from different places.
#[tokio::test]
async fn images_list_release_folds_across_users() {
    let db = memory().await;
    seed_release_service(&db, "svc-off", Some(r#"{"runhold.release-check":"off"}"#)).await;
    seed_release_service(
        &db,
        "svc-labeled",
        Some(r#"{"runhold.release-check":"semver"}"#),
    )
    .await;
    seed_release_service(&db, "svc-default", None).await;
    seed_release_row(&db).await;
    let row = only_row(&db).await;
    let release = row
        .get("release")
        .expect("the aggregate carries a release object");
    assert_eq!(
        release["status"], "major-available",
        "a user is still asking"
    );
    assert_eq!(release["policySource"], "mixed");
}

/// Go: `TestImagesList_ReleaseDisabledWhenEveryUserOptedOut`
/// When every user turned detection off the answer is disabled, and the source is mixed because
/// one did it through `runhold.release-check` and the other through `runhold.update`.
#[tokio::test]
async fn images_list_release_disabled_when_every_user_opted_out() {
    let db = memory().await;
    seed_release_service(&db, "svc-off-a", Some(r#"{"runhold.release-check":"off"}"#)).await;
    seed_release_service(&db, "svc-off-b", Some(r#"{"runhold.update":"disabled"}"#)).await;
    seed_release_row(&db).await;
    let row = only_row(&db).await;
    let release = row
        .get("release")
        .expect("the aggregate carries a release object");
    assert_eq!(release["status"], "disabled");
    assert_eq!(release["policySource"], "mixed");
}

/// Go: `TestImagesList_MajorAvailableMatchesTheOtherSurfaces`
/// The Images tab applies the major-available overlay too, so it agrees with Workloads.
#[tokio::test]
async fn images_list_major_available_matches_the_other_surfaces() {
    let db = memory().await;
    seed_release_service(&db, "svc-default", None).await;
    seed_release_row(&db).await;
    let row = only_row(&db).await;
    assert_eq!(row["updateState"], STATE_MAJOR_AVAILABLE);
}

/// Go: `TestImagesList_MajorAvailableRespectsAnOptedOutUser`
/// The overlay reads the contributor's own policy: a service that declined detection is not
/// raised to major-available.
#[tokio::test]
async fn images_list_major_available_respects_an_opted_out_user() {
    let db = memory().await;
    seed_release_service(&db, "svc-off", Some(r#"{"runhold.release-check":"off"}"#)).await;
    seed_release_row(&db).await;
    let row = only_row(&db).await;
    assert_ne!(row["updateState"], STATE_MAJOR_AVAILABLE);
}

/// Go: `TestImagesList_ReleaseAbsentWithoutARow`
/// A reference detection never answered for carries no release object: no answer is not
/// "nothing newer".
#[tokio::test]
async fn images_list_release_absent_without_a_row() {
    let db = memory().await;
    seed_release_service(&db, "svc-unchecked", None).await;
    let row = only_row(&db).await;
    assert_eq!(row.get("release"), None, "{row}");
}

/// A container on [`RELEASE_TEST_REF`] built locally: the inspect answered no repo digest.
async fn seed_local_container(db: &SqlitePool) {
    seed_container(
        db,
        UpsertContainer {
            container_id: "ctr-local".to_owned(),
            name: "local".to_owned(),
            image_ref: RELEASE_TEST_REF.to_owned(),
            status: "running".to_owned(),
            repo_digests_json: Some("[]".to_owned()),
            ..UpsertContainer::default()
        },
    )
    .await;
}

/// A release row written for another user of the reference says nothing about a local build:
/// a row only a local image uses carries no release and is not raised to major-available.
#[tokio::test]
async fn images_list_local_image_takes_no_release() {
    let db = memory().await;
    seed_local_container(&db).await;
    seed_release_row(&db).await;
    let row = only_row(&db).await;
    assert_eq!(row.get("release"), None, "{row}");
    assert_eq!(row["updateState"], STATE_LOCAL_IMAGE, "{row}");
}

/// A local build sharing the reference with a service neither hides the service's release nor
/// casts a vote of its own in the fold.
#[tokio::test]
async fn images_list_local_image_leaves_the_release_to_the_other_users() {
    let db = memory().await;
    seed_local_container(&db).await;
    seed_release_service(&db, "svc-default", None).await;
    seed_release_row(&db).await;
    let rows = list_images(&db).await;
    let released: Vec<&Value> = rows
        .iter()
        .filter(|row| row.get("release").is_some())
        .collect();
    assert_eq!(released.len(), 1, "{rows:?}");
    assert_eq!(released[0]["release"]["status"], "major-available");
    assert_eq!(
        released[0]["release"]["policySource"], "default",
        "{rows:?}"
    );
}
