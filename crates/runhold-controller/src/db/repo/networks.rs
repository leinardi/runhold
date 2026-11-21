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

//! `networks` (`queries_networks.go`, `queries/networks.sql`).
//!
//! A local network belongs to the agent that reports it, and leaves the inventory through that
//! agent's own list or removal report. A swarm-scoped network is one cluster-wide object every node
//! lists while one of its tasks uses it, so it leaves only through the confirmed leader's prune,
//! which tombstones it.

use sqlx::{SqliteExecutor, SqlitePool};

use super::id_list;
use super::resource_tombstones::{self, Candidate, ResourceTombstone};

#[cfg(test)]
mod tests;

/// One network row (`db.Network`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Network {
    /// The row's key.
    pub id: i64,
    /// The engine's network ID.
    pub network_id: String,
    /// The agent that last reported it.
    pub agent_id: Option<String>,
    /// The network's name.
    pub name: String,
    /// The driver.
    pub driver: String,
    /// `local`, `swarm` or `global`.
    pub scope: String,
    /// The IPAM configuration, a JSON object.
    pub ipam_json: Option<String>,
    /// The labels, a JSON object.
    pub labels: Option<String>,
    /// Whether it is internal.
    pub internal: bool,
    /// Whether it is attachable.
    pub attachable: bool,
    /// Whether it is the ingress network.
    pub ingress: bool,
    /// When the agent collected it.
    pub collected_at: String,
}

/// Every network, by name (`ListNetworks`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_networks(db: impl SqliteExecutor<'_>) -> Result<Vec<Network>, sqlx::Error> {
    sqlx::query_as!(
        Network,
        r#"SELECT id AS "id!", network_id, agent_id, name, driver, scope, ipam_json, labels,
                  internal AS "internal: bool", attachable AS "attachable: bool",
                  ingress AS "ingress: bool", collected_at
           FROM networks ORDER BY name ASC"#,
    )
    .fetch_all(db)
    .await
}

/// The networks `agent_id` last reported, by name (`ListNetworksByAgent`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_networks_by_agent(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
) -> Result<Vec<Network>, sqlx::Error> {
    sqlx::query_as!(
        Network,
        r#"SELECT id AS "id!", network_id, agent_id, name, driver, scope, ipam_json, labels,
                  internal AS "internal: bool", attachable AS "attachable: bool",
                  ingress AS "ingress: bool", collected_at
           FROM networks WHERE agent_id = ? ORDER BY name ASC"#,
        agent_id,
    )
    .fetch_all(db)
    .await
}

/// The network `network_id` (`GetNetworkByID`), `None` when there is none.
///
/// # Errors
///
/// What SQLite answers.
pub async fn get_network_by_id(
    db: impl SqliteExecutor<'_>,
    network_id: &str,
) -> Result<Option<Network>, sqlx::Error> {
    sqlx::query_as!(
        Network,
        r#"SELECT id AS "id!", network_id, agent_id, name, driver, scope, ipam_json, labels,
                  internal AS "internal: bool", attachable AS "attachable: bool",
                  ingress AS "ingress: bool", collected_at
           FROM networks WHERE network_id = ? LIMIT 1"#,
        network_id,
    )
    .fetch_optional(db)
    .await
}

/// What [`upsert_network`] writes (`UpsertNetworkParams`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct UpsertNetwork {
    /// The engine's network ID.
    pub network_id: String,
    /// The reporting agent.
    pub agent_id: Option<String>,
    /// The network's name.
    pub name: String,
    /// The driver.
    pub driver: String,
    /// `local`, `swarm` or `global`.
    pub scope: String,
    /// The IPAM configuration, a JSON object.
    pub ipam_json: Option<String>,
    /// The labels, a JSON object.
    pub labels: Option<String>,
    /// Whether it is internal.
    pub internal: bool,
    /// Whether it is attachable.
    pub attachable: bool,
    /// Whether it is the ingress network.
    pub ingress: bool,
    /// When the agent collected it.
    pub collected_at: String,
}

/// Inserts or updates a network (`UpsertNetwork`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn upsert_network(
    db: impl SqliteExecutor<'_>,
    network: &UpsertNetwork,
) -> Result<(), sqlx::Error> {
    let internal = i64::from(network.internal);
    let attachable = i64::from(network.attachable);
    let ingress = i64::from(network.ingress);
    sqlx::query!(
        "INSERT INTO networks (
             network_id, agent_id, name, driver, scope,
             ipam_json, labels, internal, attachable, ingress, collected_at
         ) VALUES (
             ?, ?, ?, ?, ?,
             ?, ?, ?, ?, ?, ?
         )
         ON CONFLICT(network_id) DO UPDATE SET
             agent_id     = excluded.agent_id,
             name         = excluded.name,
             driver       = excluded.driver,
             scope        = excluded.scope,
             ipam_json    = excluded.ipam_json,
             labels       = excluded.labels,
             internal     = excluded.internal,
             attachable   = excluded.attachable,
             ingress      = excluded.ingress,
             collected_at = excluded.collected_at",
        network.network_id,
        network.agent_id,
        network.name,
        network.driver,
        network.scope,
        network.ipam_json,
        network.labels,
        internal,
        attachable,
        ingress,
        network.collected_at,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Deletes `network_id` only when `agent_id` owns it and it is not swarm-scoped
/// (`DeleteLocalNetwork`): a node-local destroy says nothing about a cluster-wide network.
///
/// # Errors
///
/// What SQLite answers.
pub async fn delete_local_network(
    db: impl SqliteExecutor<'_>,
    network_id: &str,
    agent_id: &str,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "DELETE FROM networks WHERE network_id = ? AND agent_id = ? AND scope <> 'swarm'",
        network_id,
        agent_id,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Deletes a network and tombstones it, in one transaction (`ForgetNetwork`), so a snapshot
/// collected before the removal and delivered after it cannot insert it back.
///
/// # Errors
///
/// What SQLite answers; on any error nothing changes.
pub async fn forget_network(
    pool: &SqlitePool,
    network_id: &str,
    collected_at: &str,
) -> Result<(), sqlx::Error> {
    let mut tx = pool.begin().await?;
    sqlx::query!("DELETE FROM networks WHERE network_id = ?", network_id)
        .execute(&mut *tx)
        .await?;
    resource_tombstones::upsert_resource_tombstone(
        &mut *tx,
        &ResourceTombstone {
            kind: "network".to_owned(),
            resource_id: network_id.to_owned(),
            // A permanent per-ID block, never a version race.
            version: 0,
            collected_at: collected_at.to_owned(),
        },
    )
    .await?;
    tx.commit().await
}

/// Deletes `agent_id`'s local networks whose ID is not in `keep` (`PruneLocalNetworksNotIn`); a
/// swarm-scoped row is never this prune's to delete.
///
/// # Errors
///
/// What SQLite answers.
pub async fn prune_local_networks_not_in(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
    keep: &[String],
) -> Result<(), sqlx::Error> {
    let keep = id_list(keep)?;
    sqlx::query!(
        "DELETE FROM networks
         WHERE agent_id = ? AND scope <> 'swarm'
           AND network_id NOT IN (SELECT value FROM json_each(?))",
        agent_id,
        keep,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Deletes every swarm-scoped network not in `keep`, whichever agent last reported it, and
/// tombstones each one, in one transaction (`PruneSwarmNetworksNotIn`). The caller calls it only
/// with a confirmed leader's complete list.
///
/// # Errors
///
/// What SQLite answers; on any error, a tombstone that cannot be written included, nothing is
/// deleted.
pub async fn prune_swarm_networks_not_in(
    pool: &SqlitePool,
    keep: &[String],
) -> Result<(), sqlx::Error> {
    let keep = id_list(keep)?;
    let mut tx = pool.begin().await?;
    let candidates = sqlx::query_as!(
        Candidate,
        r#"SELECT network_id AS "id!", 0 AS "version!: i64", collected_at FROM networks
           WHERE scope = 'swarm' AND network_id NOT IN (SELECT value FROM json_each(?))"#,
        keep,
    )
    .fetch_all(&mut *tx)
    .await?;
    if !candidates.is_empty() {
        let ids = resource_tombstones::candidate_ids(&candidates)?;
        sqlx::query!(
            "DELETE FROM networks WHERE network_id IN (SELECT value FROM json_each(?))",
            ids,
        )
        .execute(&mut *tx)
        .await?;
        resource_tombstones::tombstone_all(&mut tx, "network", candidates).await?;
    }
    tx.commit().await
}
