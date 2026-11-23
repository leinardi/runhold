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

//! The tag-list cache's upsert (`internal/db`).

use super::{ImageTagList, get_image_tag_list, upsert_image_tag_list};
use crate::db::testing::memory;

const TEST_REPO: &str = "docker.io/library/nginx";

/// Go: `TestUpsertImageTagList_KeepsTheLastGoodList`
#[tokio::test]
async fn upsert_image_tag_list_keeps_the_last_good_list() {
    let db = memory().await;
    let good = ImageTagList {
        repository: TEST_REPO.to_owned(),
        tags_json: Some(r#"["1.2.3","2.0.0"]"#.to_owned()),
        fetched_at: 1_700_000_000,
        last_success_at: Some(1_700_000_000),
        ..ImageTagList::default()
    };
    upsert_image_tag_list(&db, &good)
        .await
        .expect("successful fetch");
    let failed = ImageTagList {
        repository: TEST_REPO.to_owned(),
        fetched_at: 1_700_000_100,
        failure_class: Some("rate_limited".to_owned()),
        failure_detail: Some("registry returned 429".to_owned()),
        next_attempt_at: Some(1_700_000_400),
        ..ImageTagList::default()
    };
    upsert_image_tag_list(&db, &failed)
        .await
        .expect("failed fetch");
    let list = get_image_tag_list(&db, TEST_REPO)
        .await
        .expect("get")
        .expect("a row");
    assert_eq!(list.tags_json.as_deref(), Some(r#"["1.2.3","2.0.0"]"#));
    assert_eq!(list.failure_class.as_deref(), Some("rate_limited"));
    assert_eq!(list.last_success_at, Some(1_700_000_000));
    assert_eq!(list.fetched_at, 1_700_000_100);
}
