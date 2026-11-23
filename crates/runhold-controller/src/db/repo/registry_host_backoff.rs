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
//! `registry_host_backoff` (`registry_host_backoff.sql`): the per-host, per-class 429 backoff the
//! registry client keeps, so a backoff a registry asked for outlives the process told about it.
//! Instants are Unix nanoseconds, as Go writes them.

use sqlx::SqliteExecutor;

/// One row (`RegistryHostBackoff`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RegistryHostBackoff {
    /// The canonical host.
    pub host: String,
    /// `manifests` or `tags`.
    pub class: String,
    /// Consecutive 429s.
    pub attempt: i64,
    /// When the host may be asked again.
    pub next_attempt_at: i64,
    /// When the backoff was recorded.
    pub set_at: i64,
    /// A fixed description, or none.
    pub last_error: Option<String>,
    /// When the row was written.
    pub updated_at: i64,
}

/// Records or replaces a backoff (`UpsertRegistryHostBackoff`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn upsert_registry_host_backoff(
    db: impl SqliteExecutor<'_>,
    row: &RegistryHostBackoff,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "INSERT INTO registry_host_backoff (
             host, class, attempt, next_attempt_at, set_at, last_error, updated_at
         ) VALUES (?, ?, ?, ?, ?, ?, ?)
         ON CONFLICT(host, class) DO UPDATE SET
             attempt         = excluded.attempt,
             next_attempt_at = excluded.next_attempt_at,
             set_at          = excluded.set_at,
             last_error      = excluded.last_error,
             updated_at      = excluded.updated_at",
        row.host,
        row.class,
        row.attempt,
        row.next_attempt_at,
        row.set_at,
        row.last_error,
        row.updated_at,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// The backoff of `host` and `class` (`GetRegistryHostBackoff`), `None` when there is none.
///
/// # Errors
///
/// What SQLite answers.
pub async fn get_registry_host_backoff(
    db: impl SqliteExecutor<'_>,
    host: &str,
    class: &str,
) -> Result<Option<RegistryHostBackoff>, sqlx::Error> {
    sqlx::query_as!(
        RegistryHostBackoff,
        "SELECT host, class, attempt, next_attempt_at, set_at, last_error, updated_at
         FROM registry_host_backoff WHERE host = ? AND class = ? LIMIT 1",
        host,
        class,
    )
    .fetch_optional(db)
    .await
}

/// Clears the backoff of `host` and `class` only when it was recorded before `started_at`
/// (`DeleteRegistryHostBackoffOlderThan`). The table's only delete, deliberately: a success clears
/// the backoff it outlived and no other, and an unconditional per-key delete would make the race
/// with a concurrent 429 a one-word mistake.
///
/// # Errors
///
/// What SQLite answers.
pub async fn delete_registry_host_backoff_older_than(
    db: impl SqliteExecutor<'_>,
    host: &str,
    class: &str,
    started_at: i64,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "DELETE FROM registry_host_backoff WHERE host = ? AND class = ? AND set_at < ?",
        host,
        class,
        started_at,
    )
    .execute(db)
    .await?;
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::db::testing::memory;

    const HOST: &str = "registry.example.com";

    /// Go: `TestDeleteRegistryHostBackoffOlderThan_IsOrdered` (`internal/db/release_detection_test.go`)
    #[tokio::test]
    async fn delete_registry_host_backoff_older_than_is_ordered() {
        let db = memory().await;
        let (started_first, set_at, started_later) = (1_000, 2_000, 3_000);
        let record = RegistryHostBackoff {
            host: HOST.to_owned(),
            class: "tags".to_owned(),
            attempt: 1,
            next_attempt_at: set_at + 30_000,
            set_at,
            last_error: Some("registry returned 429".to_owned()),
            updated_at: set_at,
        };
        upsert_registry_host_backoff(&db, &record).await.unwrap();

        delete_registry_host_backoff_older_than(&db, HOST, "tags", started_first)
            .await
            .unwrap();
        let kept = get_registry_host_backoff(&db, HOST, "tags").await.unwrap();
        assert_eq!(
            kept.map(|row| row.attempt),
            Some(1),
            "the backoff must survive a stale success"
        );

        delete_registry_host_backoff_older_than(&db, HOST, "manifests", started_later)
            .await
            .unwrap();
        assert!(
            get_registry_host_backoff(&db, HOST, "tags")
                .await
                .unwrap()
                .is_some(),
            "a clear for the other class must not touch this row"
        );

        delete_registry_host_backoff_older_than(&db, HOST, "tags", started_later)
            .await
            .unwrap();
        assert_eq!(
            get_registry_host_backoff(&db, HOST, "tags").await.unwrap(),
            None,
            "a success that started after the 429 clears it"
        );
    }
}
