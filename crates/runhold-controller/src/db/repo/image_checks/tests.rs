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

//! The upsert's size, success and failure-onset rules and the fenced delete (`internal/db`).

use super::{
    UpsertImageCheck, delete_image_check_if_not_refreshed, get_image_check, upsert_image_check,
};
use crate::db::migrate;
use crate::db::testing::{at_version, memory};

const IMAGE_REF: &str = "nginx:latest";
const AMD64: &str = "linux/amd64";

fn sized(digest: &str, at: i64, size: Option<i64>) -> UpsertImageCheck {
    UpsertImageCheck {
        image_ref: IMAGE_REF.to_owned(),
        platform: AMD64.to_owned(),
        remote_digest: Some(digest.to_owned()),
        last_check_at: at,
        size_bytes: size,
        ..UpsertImageCheck::default()
    }
}

async fn size_of(db: &sqlx::SqlitePool, platform: &str) -> Option<i64> {
    get_image_check(db, IMAGE_REF, platform)
        .await
        .expect("read the check")
        .expect("a row")
        .size_bytes
}

/// Go: `TestUpsertImageCheck_KeepsTheLastKnownSize`
#[tokio::test]
async fn upsert_image_check_keeps_the_last_known_size() {
    let db = memory().await;
    upsert_image_check(&db, &sized("sha256:aaaa", 1_700_000_000, Some(42_000_000)))
        .await
        .expect("sized check");
    let failed = UpsertImageCheck {
        image_ref: IMAGE_REF.to_owned(),
        platform: AMD64.to_owned(),
        failure_class: Some("transport".to_owned()),
        last_check_at: 1_700_000_100,
        ..UpsertImageCheck::default()
    };
    upsert_image_check(&db, &failed)
        .await
        .expect("failed check");
    assert_eq!(
        size_of(&db, AMD64).await,
        Some(42_000_000),
        "a failure keeps the size"
    );
    upsert_image_check(&db, &sized("sha256:bbbb", 1_700_000_200, Some(51_000_000)))
        .await
        .expect("resized check");
    assert_eq!(size_of(&db, AMD64).await, Some(51_000_000));
}

/// Go: `TestUpsertImageCheck_UnmeasuredPassKeepsTheSameImagesSize`
#[tokio::test]
async fn upsert_image_check_unmeasured_pass_keeps_the_same_images_size() {
    let db = memory().await;
    upsert_image_check(&db, &sized("sha256:aaaa", 1_700_000_000, Some(42_000_000)))
        .await
        .expect("sized check");
    upsert_image_check(&db, &sized("sha256:aaaa", 1_700_000_100, None))
        .await
        .expect("unmeasured check");
    assert_eq!(size_of(&db, AMD64).await, Some(42_000_000));
}

/// Go: `TestUpsertImageCheck_NewDigestWithoutASizeClearsIt`
#[tokio::test]
async fn upsert_image_check_new_digest_without_a_size_clears_it() {
    let db = memory().await;
    upsert_image_check(&db, &sized("sha256:aaaa", 1_700_000_000, Some(42_000_000)))
        .await
        .expect("sized check");
    upsert_image_check(&db, &sized("sha256:bbbb", 1_700_000_100, None))
        .await
        .expect("unmeasured check on a new digest");
    assert_eq!(
        size_of(&db, AMD64).await,
        None,
        "that size belongs to the previous image"
    );
}

/// Go: `TestUpsertImageCheck_SizesArePerPlatform`
#[tokio::test]
async fn upsert_image_check_sizes_are_per_platform() {
    let db = memory().await;
    let sizes = [("linux/amd64", 42_000_000), ("linux/arm64", 39_000_000)];
    for (platform, size) in sizes {
        let check = UpsertImageCheck {
            platform: platform.to_owned(),
            remote_digest: Some(format!("sha256:{platform}")),
            ..sized("", 1_700_000_000, Some(size))
        };
        upsert_image_check(&db, &check).await.expect("upsert");
    }
    for (platform, size) in sizes {
        assert_eq!(size_of(&db, platform).await, Some(size), "{platform}");
    }
}

/// Go: `TestDeleteImageCheckIfNotRefreshed_KeepsRefreshedRow`
#[tokio::test]
async fn delete_image_check_if_not_refreshed_keeps_refreshed_row() {
    let db = memory().await;
    let platform = "linux/arm64";
    let reconcile_start = 1_800_000_000;
    let row = |at: i64| UpsertImageCheck {
        image_ref: IMAGE_REF.to_owned(),
        platform: platform.to_owned(),
        last_check_at: at,
        ..UpsertImageCheck::default()
    };
    upsert_image_check(&db, &row(reconcile_start - 3600))
        .await
        .expect("stale row");
    delete_image_check_if_not_refreshed(&db, IMAGE_REF, platform, reconcile_start)
        .await
        .expect("delete stale row");
    assert!(
        get_image_check(&db, IMAGE_REF, platform)
            .await
            .expect("read")
            .is_none(),
        "the stale row is deleted"
    );
    upsert_image_check(&db, &row(reconcile_start + 1))
        .await
        .expect("refreshed row");
    delete_image_check_if_not_refreshed(&db, IMAGE_REF, platform, reconcile_start)
        .await
        .expect("delete refreshed row");
    let kept = get_image_check(&db, IMAGE_REF, platform)
        .await
        .expect("read")
        .expect("the refreshed row survives");
    assert_eq!(kept.last_check_at, reconcile_start + 1);
}

/// One attempt on `IMAGE_REF`/`AMD64` at `at`: a failure of `class`, or a success.
fn attempt(class: Option<&str>, at: i64) -> UpsertImageCheck {
    match class {
        Some(class) => UpsertImageCheck {
            image_ref: IMAGE_REF.to_owned(),
            platform: AMD64.to_owned(),
            failure_class: Some(class.to_owned()),
            last_check_at: at,
            ..UpsertImageCheck::default()
        },
        None => UpsertImageCheck {
            last_success_at: Some(at),
            ..sized("sha256:aaaa", at, None)
        },
    }
}

async fn failing_since(db: &sqlx::SqlitePool) -> Option<i64> {
    get_image_check(db, IMAGE_REF, AMD64)
        .await
        .expect("read the check")
        .expect("a row")
        .failing_since
}

/// QA-169: a failure with no row before it starts a run; failures after it, of any class, keep
/// the run's start; a success clears it.
#[tokio::test]
async fn failures_after_a_failure_keep_the_first_onset() {
    let db = memory().await;
    upsert_image_check(&db, &attempt(Some("auth"), 1_000))
        .await
        .expect("first failure");
    assert_eq!(failing_since(&db).await, Some(1_000));
    for (class, at) in [("auth", 2_000), ("transport", 3_000)] {
        upsert_image_check(&db, &attempt(Some(class), at))
            .await
            .expect("another failure");
        assert_eq!(
            failing_since(&db).await,
            Some(1_000),
            "after {class} at {at}"
        );
    }
    upsert_image_check(&db, &attempt(None, 4_000))
        .await
        .expect("a success");
    assert_eq!(failing_since(&db).await, None);
}

/// QA-169: two failures after a success keep the first failure's time; a success, then a failure,
/// starts a new run at that failure.
#[tokio::test]
async fn a_failure_after_a_success_starts_a_new_onset() {
    let db = memory().await;
    for (class, at) in [
        (None, 1_000),
        (Some("auth"), 2_000),
        (Some("auth"), 3_000),
        (None, 4_000),
        (Some("tls"), 5_000),
        (Some("tls"), 6_000),
    ] {
        upsert_image_check(&db, &attempt(class, at))
            .await
            .expect("an attempt");
    }
    assert_eq!(failing_since(&db).await, Some(5_000));
}

/// QA-169: a row already failing when the column is added has no recoverable onset. The
/// migration leaves it unknown, and a failure after it keeps it unknown rather than invent one
/// from the check time; only a success and a new failure date a run.
#[tokio::test]
async fn a_row_failing_before_the_migration_keeps_an_unknown_onset() {
    let db = at_version(
        1,
        "INSERT INTO image_checks (image_ref, platform, failure_class, last_check_at, last_success_at)
         VALUES ('nginx:latest', 'linux/amd64', 'auth', 1000, NULL);",
    )
    .await;
    migrate(&db).await.expect("the migration applies");
    assert_eq!(failing_since(&db).await, None);
    upsert_image_check(&db, &attempt(Some("auth"), 2_000))
        .await
        .expect("another failure");
    assert_eq!(failing_since(&db).await, None);
    upsert_image_check(&db, &attempt(None, 3_000))
        .await
        .expect("a success");
    upsert_image_check(&db, &attempt(Some("auth"), 4_000))
        .await
        .expect("a new failure");
    assert_eq!(failing_since(&db).await, Some(4_000));
}
