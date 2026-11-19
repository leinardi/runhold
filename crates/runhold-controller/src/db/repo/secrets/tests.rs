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

use super::upsert_secret;
use crate::db::repo::configs::UpsertSwarmObject;
use crate::db::testing::memory;

/// Go: `TestUpsertAndListSecrets`
///
/// `ListSecrets` moves with M5's handlers, so the rows are read back directly.
#[tokio::test]
async fn upsert_and_list_secrets() {
    let db = memory().await;
    let row = UpsertSwarmObject {
        id: "sec-001".to_owned(),
        name: "db-password".to_owned(),
        collected_at: "2026-01-01T00:00:00Z".to_owned(),
        ..UpsertSwarmObject::default()
    };
    upsert_secret(&db, &row).await.unwrap();

    let names: Vec<String> = sqlx::query_scalar("SELECT name FROM secrets")
        .fetch_all(&db)
        .await
        .unwrap();
    assert_eq!(names, ["db-password"]);
}
