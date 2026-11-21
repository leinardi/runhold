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
//! `image_release_checks`: release detection's latest answer per image reference
//! (`db.ImageReleaseCheck`). The read the services and workloads handlers make is here; the writes
//! arrive with the release checker (M5 phase 8).

use sqlx::SqliteExecutor;

/// What release detection last found for one reference (`db.ImageReleaseCheck`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ImageReleaseCheck {
    /// The reference, the row's key.
    pub image_ref: String,
    /// The repository whose tags were listed.
    pub repository: String,
    /// The tag the reference runs.
    pub running_tag: String,
    /// One of the `RELEASE_STATUS_*` values but disabled
    /// (`crate::image::checkmodel::RELEASE_STATUS_NONE` and its siblings).
    pub status: String,
    /// The newest patch release, when one exists.
    pub latest_patch: Option<String>,
    /// The newest minor release, when one exists.
    pub latest_minor: Option<String>,
    /// The newest major release, when one exists.
    pub latest_major: Option<String>,
    /// The candidate tags, as JSON.
    pub candidates_json: String,
    /// The latest attempt, Unix seconds.
    pub checked_at: i64,
    /// The latest success, Unix seconds.
    pub last_success_at: Option<i64>,
    /// The classified failure of the latest attempt.
    pub failure_class: Option<String>,
    /// The failure's redacted detail.
    pub failure_detail: Option<String>,
    /// The major release last notified.
    pub notified_major: Option<String>,
    /// The minor or patch release last notified.
    pub notified_minor_patch: Option<String>,
}

/// Every release row, by reference (`ListImageReleaseChecks`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_image_release_checks(
    db: impl SqliteExecutor<'_>,
) -> Result<Vec<ImageReleaseCheck>, sqlx::Error> {
    sqlx::query_as!(
        ImageReleaseCheck,
        r#"SELECT image_ref, repository, running_tag, status, latest_patch, latest_minor,
                  latest_major, candidates_json, checked_at, last_success_at, failure_class,
                  failure_detail, notified_major, notified_minor_patch
           FROM image_release_checks
           ORDER BY image_ref ASC"#,
    )
    .fetch_all(db)
    .await
}
