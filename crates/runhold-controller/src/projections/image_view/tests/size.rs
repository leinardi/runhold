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

//! `size_test.go`: the download size, per row and per node platform.

use std::collections::HashMap;

use serde_json::Value;
use sqlx::SqlitePool;

use super::imageview::{list_images, seed_check, seed_node, seed_service, seed_task};
use crate::db::repo::image_checks::UpsertImageCheck;
use crate::db::repo::services::UpsertService;
use crate::db::testing::memory;

const SIZE_TEST_REF: &str = "nginx:1.2.3";

/// The checks' attempt and success time, Unix seconds.
const CHECKED_AT: i64 = 1_700_000_000;

/// The shape sizes exist to describe: one reference, an amd64 and an arm64 node each running a
/// task of it, and one check row per entry of `sizes` (`seedSizeCluster`).
async fn seed_size_cluster(db: &SqlitePool, sizes: &[(&str, Option<i64>)]) {
    seed_service(
        db,
        UpsertService {
            service_id: "svc-1".to_owned(),
            image_ref: SIZE_TEST_REF.to_owned(),
            ..UpsertService::default()
        },
    )
    .await;
    for (node_id, arch) in [("node-amd", "amd64"), ("node-arm", "arm64")] {
        seed_node(db, node_id, arch).await;
        seed_task(
            db,
            &format!("task-{node_id}"),
            "svc-1",
            node_id,
            SIZE_TEST_REF,
            None,
        )
        .await;
    }
    for (platform, size) in sizes {
        seed_check(
            db,
            UpsertImageCheck {
                image_ref: SIZE_TEST_REF.to_owned(),
                platform: (*platform).to_owned(),
                remote_digest: Some(format!("sha256:{platform}")),
                last_check_at: CHECKED_AT,
                last_success_at: Some(CHECKED_AT),
                size_bytes: *size,
                ..UpsertImageCheck::default()
            },
        )
        .await;
    }
}

/// The only row, failing unless there is exactly one aggregate row.
async fn only_row(db: &SqlitePool) -> Value {
    let mut items = list_images(db).await;
    assert_eq!(items.len(), 1, "want 1 aggregate row: {items:?}");
    items.remove(0)
}

/// Each node entry's size by its platform; `None` for a node without one.
fn node_sizes(row: &Value) -> HashMap<String, Option<i64>> {
    row["nodes"]
        .as_array()
        .expect("nodes is a list")
        .iter()
        .map(|node| {
            (
                node["platform"].as_str().unwrap_or_default().to_owned(),
                node.get("sizeBytes").and_then(Value::as_i64),
            )
        })
        .collect()
}

/// Go: `TestImagesList_SizeIsReportedPerNodePlatform`
/// One reference on two architectures has two sizes, so each node entry carries its own, and
/// the row still carries one.
#[tokio::test]
async fn images_list_size_is_reported_per_node_platform() {
    let db = memory().await;
    seed_size_cluster(
        &db,
        &[
            ("linux/amd64", Some(42_000_000)),
            ("linux/arm64", Some(39_000_000)),
        ],
    )
    .await;
    let row = only_row(&db).await;
    let sizes = node_sizes(&row);
    assert_eq!(sizes.get("linux/amd64"), Some(&Some(42_000_000)), "{row}");
    assert_eq!(sizes.get("linux/arm64"), Some(&Some(39_000_000)), "{row}");
    assert!(
        row.get("sizeBytes").is_some(),
        "the row carries no size: {row}"
    );
}

/// Go: `TestImagesList_NodeSizesComeFromTheWinningService`
/// When two services declare one reference but override to different images, the node sizes
/// come from the service whose check data the row reports, so they agree with the row's size.
#[tokio::test]
async fn images_list_node_sizes_come_from_the_winning_service() {
    let db = memory().await;
    seed_size_cluster(&db, &[("linux/amd64", Some(42_000_000))]).await;
    seed_service(
        &db,
        UpsertService {
            service_id: "svc-2".to_owned(),
            image_ref: SIZE_TEST_REF.to_owned(),
            labels: Some(r#"{"runhold.declared-image":"ghcr.io/org/other:1.0.0"}"#.to_owned()),
            ..UpsertService::default()
        },
    )
    .await;
    seed_check(
        &db,
        UpsertImageCheck {
            image_ref: "ghcr.io/org/other:1.0.0".to_owned(),
            platform: "linux/amd64".to_owned(),
            remote_digest: Some("sha256:other".to_owned()),
            last_check_at: CHECKED_AT,
            last_success_at: Some(CHECKED_AT),
            size_bytes: Some(999_000_000),
            ..UpsertImageCheck::default()
        },
    )
    .await;
    let row = only_row(&db).await;
    let row_size = row
        .get("sizeBytes")
        .and_then(Value::as_i64)
        .expect("the row carries a size, though both candidate services have one");
    assert_eq!(
        node_sizes(&row).get("linux/amd64"),
        Some(&Some(row_size)),
        "the amd64 node and the row came from different services: {row}"
    );
}

/// Go: `TestImagesList_UnsizedPlatformReportsNothing`
/// A platform no check has sized reports no size, which is not zero bytes.
#[tokio::test]
async fn images_list_unsized_platform_reports_nothing() {
    let db = memory().await;
    seed_size_cluster(
        &db,
        &[("linux/amd64", Some(42_000_000)), ("linux/arm64", None)],
    )
    .await;
    let row = only_row(&db).await;
    assert_eq!(node_sizes(&row).get("linux/arm64"), Some(&None), "{row}");
}
