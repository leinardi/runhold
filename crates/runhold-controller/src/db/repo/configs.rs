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

//! `configs` (`queries_configs.go`, `queries/configs.sql`): the cluster-wide Swarm configs, with
//! the services' version guard on the upsert and a tombstoning prune. Metadata only: a config's
//! data never reaches the controller.

use sqlx::{SqliteExecutor, SqlitePool};

use super::id_list;
use super::resource_tombstones::{self, Candidate};

#[cfg(test)]
mod tests;

/// One config row (`db.Config`): metadata only.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Config {
    /// The row's key.
    pub id: i64,
    /// Swarm's object ID.
    pub config_id: String,
    /// The agent that last reported it.
    pub agent_id: Option<String>,
    /// The object's name.
    pub name: String,
    /// The labels, a JSON object.
    pub labels: Option<String>,
    /// When it was created.
    pub created_at: Option<String>,
    /// When it was last updated.
    pub updated_at: Option<String>,
    /// When the agent collected it.
    pub collected_at: String,
    /// Swarm's raft object version.
    pub version: i64,
}

/// Every config, by name (`ListConfigs`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_configs(db: impl SqliteExecutor<'_>) -> Result<Vec<Config>, sqlx::Error> {
    sqlx::query_as!(
        Config,
        r#"SELECT id AS "id!", config_id, agent_id, name, labels, created_at, updated_at,
                  collected_at, version
           FROM configs ORDER BY name ASC"#,
    )
    .fetch_all(db)
    .await
}

/// The configs `agent_id` last reported, by name (`ListConfigsByAgent`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_configs_by_agent(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
) -> Result<Vec<Config>, sqlx::Error> {
    sqlx::query_as!(
        Config,
        r#"SELECT id AS "id!", config_id, agent_id, name, labels, created_at, updated_at,
                  collected_at, version
           FROM configs WHERE agent_id = ? ORDER BY name ASC"#,
        agent_id,
    )
    .fetch_all(db)
    .await
}

/// The config `config_id` (`GetConfigByID`), `None` when there is none.
///
/// # Errors
///
/// What SQLite answers.
pub async fn get_config_by_id(
    db: impl SqliteExecutor<'_>,
    config_id: &str,
) -> Result<Option<Config>, sqlx::Error> {
    sqlx::query_as!(
        Config,
        r#"SELECT id AS "id!", config_id, agent_id, name, labels, created_at, updated_at,
                  collected_at, version
           FROM configs WHERE config_id = ? LIMIT 1"#,
        config_id,
    )
    .fetch_optional(db)
    .await
}

/// What [`upsert_config`] writes (`UpsertConfigParams`); a secret's is the same shape.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct UpsertSwarmObject {
    /// Swarm's object ID.
    pub id: String,
    /// The reporting agent.
    pub agent_id: Option<String>,
    /// The object's name.
    pub name: String,
    /// The labels, a JSON object.
    pub labels: Option<String>,
    /// When it was created.
    pub created_at: Option<String>,
    /// When it was last updated.
    pub updated_at: Option<String>,
    /// When the agent collected it.
    pub collected_at: String,
    /// Swarm's raft object version.
    pub version: i64,
}

/// Inserts or updates a config (`UpsertConfig`); the guard skips a stale write.
///
/// # Errors
///
/// What SQLite answers.
pub async fn upsert_config(
    db: impl SqliteExecutor<'_>,
    config: &UpsertSwarmObject,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "INSERT INTO configs (
             config_id, agent_id, name, labels, created_at, updated_at, collected_at, version
         ) VALUES (
             ?, ?, ?, ?, ?, ?, ?, ?
         )
         ON CONFLICT(config_id) DO UPDATE SET
             agent_id     = excluded.agent_id,
             name         = excluded.name,
             labels       = excluded.labels,
             created_at   = excluded.created_at,
             updated_at   = excluded.updated_at,
             collected_at = excluded.collected_at,
             version      = excluded.version
         WHERE (
                 (excluded.version = 0 OR configs.version = 0)
                 AND excluded.collected_at >= configs.collected_at
               )
            OR (
                 excluded.version > 0 AND configs.version > 0
                 AND (
                       excluded.version > configs.version
                    OR (excluded.version = configs.version
                        AND excluded.collected_at >= configs.collected_at)
                 )
               )",
        config.id,
        config.agent_id,
        config.name,
        config.labels,
        config.created_at,
        config.updated_at,
        config.collected_at,
        config.version,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Deletes a config and tombstones it, in one transaction (`ForgetConfig`), so a manager snapshot
/// collected before the removal and delivered after it cannot insert it back.
///
/// # Errors
///
/// What SQLite answers; on any error nothing changes.
pub async fn forget_config(
    pool: &SqlitePool,
    config_id: &str,
    collected_at: &str,
) -> Result<(), sqlx::Error> {
    let mut tx = pool.begin().await?;
    sqlx::query!("DELETE FROM configs WHERE config_id = ?", config_id)
        .execute(&mut *tx)
        .await?;
    resource_tombstones::upsert_resource_tombstone(
        &mut *tx,
        &resource_tombstones::ResourceTombstone {
            kind: "config".to_owned(),
            resource_id: config_id.to_owned(),
            // A permanent per-ID block: Swarm never reuses an ID.
            version: 0,
            collected_at: collected_at.to_owned(),
        },
    )
    .await?;
    tx.commit().await
}

/// Deletes every config not in `keep` and tombstones each one, in one transaction
/// (`PruneConfigsNotIn`); called only with a confirmed leader's complete list.
///
/// # Errors
///
/// What SQLite answers; on any error nothing is deleted.
pub async fn prune_configs_not_in(pool: &SqlitePool, keep: &[String]) -> Result<(), sqlx::Error> {
    let keep = id_list(keep)?;
    let mut tx = pool.begin().await?;
    let candidates = sqlx::query_as!(
        Candidate,
        r#"SELECT config_id AS "id!", version, collected_at FROM configs
           WHERE config_id NOT IN (SELECT value FROM json_each(?))"#,
        keep,
    )
    .fetch_all(&mut *tx)
    .await?;
    if !candidates.is_empty() {
        let ids = resource_tombstones::candidate_ids(&candidates)?;
        sqlx::query!(
            "DELETE FROM configs WHERE config_id IN (SELECT value FROM json_each(?))",
            ids,
        )
        .execute(&mut *tx)
        .await?;
        resource_tombstones::tombstone_all(&mut tx, "config", candidates).await?;
    }
    tx.commit().await
}
