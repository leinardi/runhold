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

//! `image_tag_lists` (`queries_image_tag_lists.go`, `queries/image_tag_lists.sql`): each
//! repository's last tag listing, the cache release detection reads within its TTL. A failed fetch
//! records the failure without discarding the last list that did arrive.

use sqlx::SqliteExecutor;

#[cfg(test)]
mod tests;

/// One repository's listing (`db.ImageTagList`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ImageTagList {
    /// `<canonical host>/<repository>`, the row's key.
    pub repository: String,
    /// The last good list, as a JSON array.
    pub tags_json: Option<String>,
    /// The latest attempt, Unix seconds.
    pub fetched_at: i64,
    /// The latest success.
    pub last_success_at: Option<i64>,
    /// The latest attempt's failure class.
    pub failure_class: Option<String>,
    /// Its detail.
    pub failure_detail: Option<String>,
    /// When a failed repository may be asked again.
    pub next_attempt_at: Option<i64>,
}

/// Records one fetch (`UpsertImageTagList`): the list and its success only ever advance; the
/// failure and the retry follow this attempt.
///
/// # Errors
///
/// What SQLite answers.
pub async fn upsert_image_tag_list(
    db: impl SqliteExecutor<'_>,
    list: &ImageTagList,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        r#"INSERT INTO image_tag_lists (
               repository, tags_json, fetched_at, last_success_at,
               failure_class, failure_detail, next_attempt_at
           ) VALUES (?, ?, ?, ?, ?, ?, ?)
           ON CONFLICT(repository) DO UPDATE SET
               tags_json       = COALESCE(excluded.tags_json, image_tag_lists.tags_json),
               fetched_at      = excluded.fetched_at,
               last_success_at = COALESCE(excluded.last_success_at, image_tag_lists.last_success_at),
               failure_class   = excluded.failure_class,
               failure_detail  = excluded.failure_detail,
               next_attempt_at = excluded.next_attempt_at"#,
        list.repository,
        list.tags_json,
        list.fetched_at,
        list.last_success_at,
        list.failure_class,
        list.failure_detail,
        list.next_attempt_at,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// One repository's listing (`GetImageTagList`); `None` when it was never listed.
///
/// # Errors
///
/// What SQLite answers.
pub async fn get_image_tag_list(
    db: impl SqliteExecutor<'_>,
    repository: &str,
) -> Result<Option<ImageTagList>, sqlx::Error> {
    sqlx::query_as!(
        ImageTagList,
        r#"SELECT repository AS "repository!", tags_json, fetched_at, last_success_at,
                  failure_class, failure_detail, next_attempt_at
           FROM image_tag_lists
           WHERE repository = ?
           LIMIT 1"#,
        repository,
    )
    .fetch_optional(db)
    .await
}
