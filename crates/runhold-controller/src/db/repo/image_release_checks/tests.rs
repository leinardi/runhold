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

//! Detection's half of the row and the fenced reconciliation (`internal/db`). The watermark is
//! the notifier's (M5 phase 11), so the test sets it with plain SQL.

use super::{
    UpsertImageReleaseCheck, delete_image_release_checks_not_in, get_image_release_check,
    list_image_release_checks, upsert_image_release_check,
};
use crate::db::testing::memory;

const TEST_REF: &str = "docker.io/library/nginx:1.2.3";
const TEST_REPO: &str = "docker.io/library/nginx";

/// Go: `TestUpsertImageReleaseCheck_LeavesTheWatermarkAlone`
#[tokio::test]
async fn upsert_image_release_check_leaves_the_watermark_alone() {
    let db = memory().await;
    let detect = |status: &str, latest_major: &str, checked_at: i64| UpsertImageReleaseCheck {
        image_ref: TEST_REF.to_owned(),
        repository: TEST_REPO.to_owned(),
        running_tag: "1.2.3".to_owned(),
        status: status.to_owned(),
        latest_major: (!latest_major.is_empty()).then(|| latest_major.to_owned()),
        candidates_json: r#"[{"tag":"2.0.0","kind":"major"}]"#.to_owned(),
        checked_at,
        last_success_at: (status != "check-failed").then_some(checked_at),
        ..UpsertImageReleaseCheck::default()
    };
    upsert_image_release_check(&db, &detect("major-available", "2.0.0", 1_700_000_000))
        .await
        .expect("upsert");
    let row = get_image_release_check(&db, TEST_REF)
        .await
        .expect("get")
        .expect("a row");
    assert_eq!(
        row.notified_major, None,
        "detection set the delivery watermark"
    );
    sqlx::query("UPDATE image_release_checks SET notified_major = '2.0.0' WHERE image_ref = ?")
        .bind(TEST_REF)
        .execute(&db)
        .await
        .expect("mark notified");
    upsert_image_release_check(&db, &detect("check-failed", "", 1_700_000_100))
        .await
        .expect("upsert the failed pass");
    let row = get_image_release_check(&db, TEST_REF)
        .await
        .expect("get")
        .expect("a row");
    assert_eq!(row.notified_major.as_deref(), Some("2.0.0"));
    assert_eq!(row.notified_minor_patch, None);
    assert_eq!(
        row.latest_major, None,
        "a failed pass keeps no latest major"
    );
    assert_eq!(row.last_success_at, Some(1_700_000_000));
    assert_eq!(row.checked_at, 1_700_000_100);
}

/// Go: `TestDeleteImageReleaseChecksNotIn_KeepsFreshRows`
#[tokio::test]
async fn delete_image_release_checks_not_in_keeps_fresh_rows() {
    let db = memory().await;
    let reconciled_at = 1_700_000_000;
    for (image_ref, checked_at) in [
        ("tracked", reconciled_at - 10),
        ("untracked", reconciled_at - 10),
        ("written-during-reconciliation", reconciled_at + 10),
    ] {
        let row = UpsertImageReleaseCheck {
            image_ref: image_ref.to_owned(),
            repository: TEST_REPO.to_owned(),
            running_tag: "1.2.3".to_owned(),
            status: "none".to_owned(),
            candidates_json: "[]".to_owned(),
            checked_at,
            ..UpsertImageReleaseCheck::default()
        };
        upsert_image_release_check(&db, &row).await.expect("seed");
    }
    delete_image_release_checks_not_in(&db, &["tracked".to_owned()], reconciled_at)
        .await
        .expect("reconcile");
    let kept: Vec<String> = list_image_release_checks(&db)
        .await
        .expect("list")
        .into_iter()
        .map(|row| row.image_ref)
        .collect();
    assert_eq!(kept, ["tracked", "written-during-reconciliation"]);
}
