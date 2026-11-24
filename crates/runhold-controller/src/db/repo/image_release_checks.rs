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
//! `image_release_checks` (`queries_image_release_checks.go`, `queries/image_release_checks.sql`):
//! release detection's latest answer per image reference (`db.ImageReleaseCheck`). Detection
//! writes its half here; the delivery watermarks are the notifier's, and only
//! [`mark_image_release_notified`] writes them.

use std::collections::HashSet;

use sqlx::SqliteExecutor;

#[cfg(test)]
mod tests;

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

/// Detection's half of one row (`UpsertImageReleaseCheckParams`): the watermarks are absent.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct UpsertImageReleaseCheck {
    /// The reference.
    pub image_ref: String,
    /// The repository whose tags were listed.
    pub repository: String,
    /// The running tag.
    pub running_tag: String,
    /// The status.
    pub status: String,
    /// The newest patch release.
    pub latest_patch: Option<String>,
    /// The newest minor release.
    pub latest_minor: Option<String>,
    /// The newest major release.
    pub latest_major: Option<String>,
    /// The candidates, as JSON.
    pub candidates_json: String,
    /// This attempt, Unix seconds.
    pub checked_at: i64,
    /// When the answer reported was fetched; `None` keeps the stored one.
    pub last_success_at: Option<i64>,
    /// The failure class.
    pub failure_class: Option<String>,
    /// Its detail.
    pub failure_detail: Option<String>,
}

/// Records detection's answer (`UpsertImageReleaseCheck`): `latest_*` follow it back to `NULL`,
/// the last success only advances, and the watermarks stay as the notifier left them.
///
/// # Errors
///
/// What SQLite answers.
pub async fn upsert_image_release_check(
    db: impl SqliteExecutor<'_>,
    check: &UpsertImageReleaseCheck,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        r#"INSERT INTO image_release_checks (
               image_ref, repository, running_tag, status,
               latest_patch, latest_minor, latest_major, candidates_json,
               checked_at, last_success_at, failure_class, failure_detail
           ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
           ON CONFLICT(image_ref) DO UPDATE SET
               repository      = excluded.repository,
               running_tag     = excluded.running_tag,
               status          = excluded.status,
               latest_patch    = excluded.latest_patch,
               latest_minor    = excluded.latest_minor,
               latest_major    = excluded.latest_major,
               candidates_json = excluded.candidates_json,
               checked_at      = excluded.checked_at,
               last_success_at = COALESCE(excluded.last_success_at,
                                          image_release_checks.last_success_at),
               failure_class   = excluded.failure_class,
               failure_detail  = excluded.failure_detail"#,
        check.image_ref,
        check.repository,
        check.running_tag,
        check.status,
        check.latest_patch,
        check.latest_minor,
        check.latest_major,
        check.candidates_json,
        check.checked_at,
        check.last_success_at,
        check.failure_class,
        check.failure_detail,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// One reference's row (`GetImageReleaseCheck`); `None` when it has none.
///
/// # Errors
///
/// What SQLite answers.
pub async fn get_image_release_check(
    db: impl SqliteExecutor<'_>,
    image_ref: &str,
) -> Result<Option<ImageReleaseCheck>, sqlx::Error> {
    sqlx::query_as!(
        ImageReleaseCheck,
        r#"SELECT image_ref, repository, running_tag, status, latest_patch, latest_minor,
                  latest_major, candidates_json, checked_at, last_success_at, failure_class,
                  failure_detail, notified_major, notified_minor_patch
           FROM image_release_checks
           WHERE image_ref = ?
           LIMIT 1"#,
        image_ref,
    )
    .fetch_optional(db)
    .await
}

/// Removes the rows of references nothing runs any more (`DeleteImageReleaseChecksNotIn`): every
/// stored reference outside `tracked`, but only a row last checked before `checked_before`, so a
/// targeted check that wrote one while the caller was deciding keeps its answer. The deletes run
/// one by one, in reference order, and the first failure ends them.
///
/// # Errors
///
/// What SQLite answers, with Go's context.
pub async fn delete_image_release_checks_not_in(
    db: &sqlx::SqlitePool,
    tracked: &[String],
    checked_before: i64,
) -> Result<(), ReleaseReconcileError> {
    let stored =
        sqlx::query_scalar!("SELECT image_ref FROM image_release_checks ORDER BY image_ref ASC")
            .fetch_all(db)
            .await
            .map_err(ReleaseReconcileError::List)?;
    let tracked: HashSet<&str> = tracked.iter().map(String::as_str).collect();
    for image_ref in stored {
        if tracked.contains(image_ref.as_str()) {
            continue;
        }
        sqlx::query!(
            "DELETE FROM image_release_checks WHERE image_ref = ? AND checked_at < ?",
            image_ref,
            checked_before,
        )
        .execute(db)
        .await
        .map_err(|source| ReleaseReconcileError::Delete { image_ref, source })?;
    }
    Ok(())
}

/// Why [`delete_image_release_checks_not_in`] stopped, in Go's words.
#[derive(Debug, thiserror::Error)]
pub enum ReleaseReconcileError {
    /// The stored references could not be listed.
    #[error("list image release check refs: {0}")]
    List(#[source] sqlx::Error),
    /// One delete failed.
    #[error("delete untracked image release check {}: {source}", runhold_protocol::go_text::quote(.image_ref))]
    Delete {
        /// The reference.
        image_ref: String,
        /// What SQLite answered.
        #[source]
        source: sqlx::Error,
    },
}

/// Records `version` as delivered for `image_ref`'s `kind` (`major` or `minor_patch`), leaving
/// the other kind's watermark as it is (`MarkImageReleaseNotified`): a major notification says
/// nothing about whether the minor or patch one was delivered. It is the only writer of the two
/// columns; detection rewrites everything else on the row and never these.
///
/// # Errors
///
/// What SQLite answers.
pub async fn mark_image_release_notified(
    db: impl SqliteExecutor<'_>,
    image_ref: &str,
    kind: &str,
    version: &str,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "UPDATE image_release_checks
         SET notified_major = CASE WHEN ?1 = 'major' THEN ?2 ELSE notified_major END,
             notified_minor_patch = CASE
                                        WHEN ?1 = 'minor_patch' THEN ?2
                                        ELSE notified_minor_patch
                                    END
         WHERE image_ref = ?3",
        kind,
        version,
        image_ref
    )
    .execute(db)
    .await?;
    Ok(())
}
