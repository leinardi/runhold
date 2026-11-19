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
 *
 */

use sqlx::SqlitePool;

use super::{UpsertContainer, get_container_by_id, upsert_container};
use crate::db::testing::memory;

/// Go: `TestUpsertAndListContainers`
///
/// `ListContainers` moves with M5's handlers, so the rows are read back directly.
#[tokio::test]
async fn upsert_and_list_containers() {
    let db = memory().await;
    let row = UpsertContainer {
        container_id: "ctr-001".to_owned(),
        name: "web-1".to_owned(),
        image_ref: "nginx:latest".to_owned(),
        status: "running".to_owned(),
        collected_at: "2026-01-01T00:00:00Z".to_owned(),
        ..UpsertContainer::default()
    };
    upsert_container(&db, &row).await.unwrap();

    let names: Vec<String> = sqlx::query_scalar("SELECT name FROM containers")
        .fetch_all(&db)
        .await
        .unwrap();
    assert_eq!(names, ["web-1"]);
}

async fn upsert_restarts(db: &SqlitePool, restarts: i64, collected_at: &str) {
    let row = UpsertContainer {
        container_id: "ctr-1".to_owned(),
        name: "api".to_owned(),
        image_ref: "api:1".to_owned(),
        status: "running".to_owned(),
        restart_count: restarts,
        collected_at: collected_at.to_owned(),
        ..UpsertContainer::default()
    };
    upsert_container(db, &row).await.unwrap();
}

async fn changed_at(db: &SqlitePool) -> Option<String> {
    get_container_by_id(db, "ctr-1")
        .await
        .unwrap()
        .unwrap()
        .restart_count_changed_at
}

/// Go: `TestUpsertContainer_RestartCountChangedAt`
#[tokio::test]
async fn upsert_container_restart_count_changed_at() {
    const INCREASE: &str = "2026-01-01T00:10:00Z";
    let db = memory().await;

    // Restarts from before anyone was watching are not dated to now.
    upsert_restarts(&db, 3, "2026-01-01T00:00:00Z").await;
    assert_eq!(
        changed_at(&db).await,
        None,
        "a first insert leaves it unset"
    );

    upsert_restarts(&db, 3, "2026-01-01T00:05:00Z").await;
    assert_eq!(
        changed_at(&db).await,
        None,
        "an unchanged count is no restart"
    );

    upsert_restarts(&db, 4, INCREASE).await;
    assert_eq!(changed_at(&db).await.as_deref(), Some(INCREASE));

    upsert_restarts(&db, 4, "2026-01-01T00:15:00Z").await;
    assert_eq!(
        changed_at(&db).await.as_deref(),
        Some(INCREASE),
        "a later cycle at the same count keeps the stamp"
    );

    // Strictly greater: a recreated container counts from 0 again.
    upsert_restarts(&db, 0, "2026-01-01T00:20:00Z").await;
    assert_eq!(
        changed_at(&db).await.as_deref(),
        Some(INCREASE),
        "a reset counter leaves it alone"
    );
}
