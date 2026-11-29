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
//! `image_checks` (`queries_image_checks.go`, `queries/image_checks.sql`): the latest registry
//! check per resolved reference and platform (`db.ImageCheck`), written by the image-check engine
//! and read by every surface that shows an image's state.

use sqlx::SqliteExecutor;

#[cfg(test)]
mod tests;

/// One platform's latest check of a resolved reference (`db.ImageCheck`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ImageCheck {
    /// The reference the engine resolved, the row's key with `platform`.
    pub image_ref: String,
    /// `os/arch[/variant]`.
    pub platform: String,
    /// The platform manifest's digest, when the check resolved one.
    pub remote_digest: Option<String>,
    /// The manifest list's digest above it, when there is one.
    pub index_digest: Option<String>,
    /// The classified failure of the latest attempt; empty or absent on success.
    pub failure_class: Option<String>,
    /// The failure's redacted detail.
    pub failure_detail: Option<String>,
    /// The latest attempt, Unix seconds.
    pub last_check_at: i64,
    /// The latest success, Unix seconds.
    pub last_success_at: Option<i64>,
    /// Whether the check ran without a credential (0 or 1).
    pub anonymous: i64,
    /// The image's compressed size, when the registry reported it.
    pub size_bytes: Option<i64>,
    /// When the current run of failed attempts began, Unix seconds; `None` on success, and on a
    /// failure whose onset is unknown (a row already failing before the column existed).
    pub failing_since: Option<i64>,
}

/// Every check row, the latest attempt first (`ListImageChecks`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_image_checks(
    db: impl SqliteExecutor<'_>,
) -> Result<Vec<ImageCheck>, sqlx::Error> {
    sqlx::query_as!(
        ImageCheck,
        r#"SELECT image_ref, platform, remote_digest, index_digest, failure_class, failure_detail,
                  last_check_at, last_success_at, anonymous, size_bytes, failing_since
           FROM image_checks
           ORDER BY last_check_at DESC, image_ref ASC, platform ASC"#,
    )
    .fetch_all(db)
    .await
}

/// One check to record (`UpsertImageCheckParams`). The upsert decides what the row keeps of the
/// previous one: a failed check leaves the digests, the last success, `anonymous` and the size as
/// they were; a successful one without a size keeps the stored size only while the digest is the
/// same.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct UpsertImageCheck {
    /// The resolved reference.
    pub image_ref: String,
    /// `os/arch[/variant]`.
    pub platform: String,
    /// The resolved digest; `None` on a failed check.
    pub remote_digest: Option<String>,
    /// The index digest above it.
    pub index_digest: Option<String>,
    /// The failure class, `None` on success.
    pub failure_class: Option<String>,
    /// The failure's detail.
    pub failure_detail: Option<String>,
    /// This attempt, Unix seconds.
    pub last_check_at: i64,
    /// This attempt when it succeeded.
    pub last_success_at: Option<i64>,
    /// Whether a successful resolution matched no credential.
    pub anonymous: bool,
    /// The size the registry declared, when this check established one.
    pub size_bytes: Option<i64>,
}

/// Records one check (`UpsertImageCheck`). `failing_since` follows the previous attempt: a
/// failure after a success, or with no row before it, starts a run at this attempt; a failure
/// after a failure keeps the run's start as it is, an unknown one included, so an onset is never
/// invented; a success clears it.
///
/// # Errors
///
/// What SQLite answers.
pub async fn upsert_image_check(
    db: impl SqliteExecutor<'_>,
    check: &UpsertImageCheck,
) -> Result<(), sqlx::Error> {
    let anonymous = i64::from(check.anonymous);
    sqlx::query!(
        r#"INSERT INTO image_checks (
               image_ref, platform, remote_digest, index_digest,
               failure_class, failure_detail, last_check_at, last_success_at, anonymous, size_bytes,
               failing_since
           ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CASE WHEN COALESCE(?, '') = '' THEN NULL ELSE ? END)
           ON CONFLICT(image_ref, platform) DO UPDATE SET
               remote_digest   = COALESCE(excluded.remote_digest, image_checks.remote_digest),
               index_digest    = COALESCE(excluded.index_digest, image_checks.index_digest),
               size_bytes      = CASE
                                      WHEN excluded.remote_digest IS NULL THEN image_checks.size_bytes
                                      WHEN excluded.size_bytes IS NOT NULL THEN excluded.size_bytes
                                      WHEN excluded.remote_digest IS image_checks.remote_digest
                                          THEN image_checks.size_bytes
                                      ELSE NULL
                                  END,
               failing_since   = CASE
                                      WHEN COALESCE(excluded.failure_class, '') = '' THEN NULL
                                      WHEN COALESCE(image_checks.failure_class, '') = ''
                                          THEN excluded.failing_since
                                      ELSE image_checks.failing_since
                                  END,
               failure_class   = excluded.failure_class,
               failure_detail  = excluded.failure_detail,
               last_check_at   = excluded.last_check_at,
               last_success_at = COALESCE(excluded.last_success_at, image_checks.last_success_at),
               anonymous       = CASE
                                      WHEN excluded.remote_digest IS NOT NULL THEN excluded.anonymous
                                      ELSE image_checks.anonymous
                                  END"#,
        check.image_ref,
        check.platform,
        check.remote_digest,
        check.index_digest,
        check.failure_class,
        check.failure_detail,
        check.last_check_at,
        check.last_success_at,
        anonymous,
        check.size_bytes,
        check.failure_class,
        check.last_check_at,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// One platform's check of a reference (`GetImageCheck`); `None` when there is none.
///
/// # Errors
///
/// What SQLite answers.
pub async fn get_image_check(
    db: impl SqliteExecutor<'_>,
    image_ref: &str,
    platform: &str,
) -> Result<Option<ImageCheck>, sqlx::Error> {
    sqlx::query_as!(
        ImageCheck,
        r#"SELECT image_ref, platform, remote_digest, index_digest, failure_class, failure_detail,
                  last_check_at, last_success_at, anonymous, size_bytes, failing_since
           FROM image_checks
           WHERE image_ref = ? AND platform = ?
           LIMIT 1"#,
        image_ref,
        platform,
    )
    .fetch_optional(db)
    .await
}

/// Every platform's check of one resolved reference (`ListImageChecksForRef`), in no order Go
/// names: the rows as SQLite returns them, by key.
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_image_checks_for_ref(
    db: impl SqliteExecutor<'_>,
    image_ref: &str,
) -> Result<Vec<ImageCheck>, sqlx::Error> {
    sqlx::query_as!(
        ImageCheck,
        r#"SELECT image_ref, platform, remote_digest, index_digest, failure_class, failure_detail,
                  last_check_at, last_success_at, anonymous, size_bytes, failing_since
           FROM image_checks
           WHERE image_ref = ?"#,
        image_ref,
    )
    .fetch_all(db)
    .await
}

/// Deletes one platform's row only when nothing refreshed it at or after `not_refreshed_since`
/// (`DeleteImageCheckIfNotRefreshed`): reconciliation decides from a list read earlier, and the
/// predicate makes that decision atomic with the delete.
///
/// # Errors
///
/// What SQLite answers.
pub async fn delete_image_check_if_not_refreshed(
    db: impl SqliteExecutor<'_>,
    image_ref: &str,
    platform: &str,
    not_refreshed_since: i64,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "DELETE FROM image_checks WHERE image_ref = ? AND platform = ? AND last_check_at < ?",
        image_ref,
        platform,
        not_refreshed_since,
    )
    .execute(db)
    .await?;
    Ok(())
}
