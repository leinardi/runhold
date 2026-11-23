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

//! The upsert's size and success rules and the fenced delete (`internal/db`).

use super::{
    UpsertImageCheck, delete_image_check_if_not_refreshed, get_image_check, upsert_image_check,
};
use crate::db::testing::memory;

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
