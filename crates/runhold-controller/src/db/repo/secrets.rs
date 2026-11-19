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

//! `secrets` (`queries_secrets.go`, `queries/secrets.sql`): the cluster-wide Swarm secrets, as
//! [`configs`](super::configs) are kept. Metadata only: a secret's value never reaches the
//! controller.

use sqlx::{SqliteExecutor, SqlitePool};

use super::configs::UpsertSwarmObject;
use super::id_list;
use super::resource_tombstones::{self, Candidate};

#[cfg(test)]
mod tests;

/// Inserts or updates a secret (`UpsertSecret`); the guard skips a stale write.
///
/// # Errors
///
/// What SQLite answers.
pub async fn upsert_secret(
    db: impl SqliteExecutor<'_>,
    secret: &UpsertSwarmObject,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "INSERT INTO secrets (
             secret_id, agent_id, name, labels, created_at, updated_at, collected_at, version
         ) VALUES (
             ?, ?, ?, ?, ?, ?, ?, ?
         )
         ON CONFLICT(secret_id) DO UPDATE SET
             agent_id     = excluded.agent_id,
             name         = excluded.name,
             labels       = excluded.labels,
             created_at   = excluded.created_at,
             updated_at   = excluded.updated_at,
             collected_at = excluded.collected_at,
             version      = excluded.version
         WHERE (
                 (excluded.version = 0 OR secrets.version = 0)
                 AND excluded.collected_at >= secrets.collected_at
               )
            OR (
                 excluded.version > 0 AND secrets.version > 0
                 AND (
                       excluded.version > secrets.version
                    OR (excluded.version = secrets.version
                        AND excluded.collected_at >= secrets.collected_at)
                 )
               )",
        secret.id,
        secret.agent_id,
        secret.name,
        secret.labels,
        secret.created_at,
        secret.updated_at,
        secret.collected_at,
        secret.version,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Deletes every secret not in `keep` and tombstones each one, in one transaction
/// (`PruneSecretsNotIn`); called only with a confirmed leader's complete list.
///
/// # Errors
///
/// What SQLite answers; on any error nothing is deleted.
pub async fn prune_secrets_not_in(pool: &SqlitePool, keep: &[String]) -> Result<(), sqlx::Error> {
    let keep = id_list(keep)?;
    let mut tx = pool.begin().await?;
    let candidates = sqlx::query_as!(
        Candidate,
        r#"SELECT secret_id AS "id!", version, collected_at FROM secrets
           WHERE secret_id NOT IN (SELECT value FROM json_each(?))"#,
        keep,
    )
    .fetch_all(&mut *tx)
    .await?;
    if !candidates.is_empty() {
        let ids = resource_tombstones::candidate_ids(&candidates)?;
        sqlx::query!(
            "DELETE FROM secrets WHERE secret_id IN (SELECT value FROM json_each(?))",
            ids,
        )
        .execute(&mut *tx)
        .await?;
        resource_tombstones::tombstone_all(&mut tx, "secret", candidates).await?;
    }
    tx.commit().await
}
