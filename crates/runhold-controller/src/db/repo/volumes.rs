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

//! `volumes` (`queries_volumes.go`, `queries/volumes.sql`): node-scoped, keyed by name and agent.
//! `first_seen_at` is stamped once and `last_seen_used_at` only moves forward: together they are
//! what reclaim candidacy is judged from.

use sqlx::SqliteExecutor;

use super::id_list;

#[cfg(test)]
mod tests;

/// One volume row (`db.Volume`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Volume {
    /// The row's key.
    pub id: i64,
    /// The volume's name.
    pub volume_name: String,
    /// The reporting agent; with the name, the volume's identity.
    pub agent_id: Option<String>,
    /// The driver.
    pub driver: String,
    /// The scope.
    pub scope: String,
    /// The mount point on the host.
    pub mountpoint: Option<String>,
    /// The labels, a JSON object.
    pub labels: Option<String>,
    /// The driver options, a JSON object; never served, since a CIFS or NFS mount carries its
    /// credentials there.
    pub options: Option<String>,
    /// When the agent collected it.
    pub collected_at: String,
    /// When the controller first saw it.
    pub first_seen_at: Option<String>,
    /// When a container was last seen mounting it.
    pub last_seen_used_at: Option<String>,
}

/// Every volume, by name (`ListVolumes`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_volumes(db: impl SqliteExecutor<'_>) -> Result<Vec<Volume>, sqlx::Error> {
    sqlx::query_as!(
        Volume,
        r#"SELECT id AS "id!", volume_name, agent_id, driver, scope, mountpoint, labels, options,
                  collected_at, first_seen_at, last_seen_used_at
           FROM volumes ORDER BY volume_name ASC"#,
    )
    .fetch_all(db)
    .await
}

/// The volumes `agent_id` reports, by name (`ListVolumesByAgent`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_volumes_by_agent(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
) -> Result<Vec<Volume>, sqlx::Error> {
    sqlx::query_as!(
        Volume,
        r#"SELECT id AS "id!", volume_name, agent_id, driver, scope, mountpoint, labels, options,
                  collected_at, first_seen_at, last_seen_used_at
           FROM volumes WHERE agent_id = ? ORDER BY volume_name ASC"#,
        agent_id,
    )
    .fetch_all(db)
    .await
}

/// `agent_id`'s volume `volume_name` (`GetVolumeByNameAndAgent`), `None` when there is none.
/// An empty agent is NULL, as Go binds it, and matches nothing.
///
/// # Errors
///
/// What SQLite answers.
pub async fn get_volume_by_name_and_agent(
    db: impl SqliteExecutor<'_>,
    volume_name: &str,
    agent_id: &str,
) -> Result<Option<Volume>, sqlx::Error> {
    let agent_id = (!agent_id.is_empty()).then_some(agent_id);
    sqlx::query_as!(
        Volume,
        r#"SELECT id AS "id!", volume_name, agent_id, driver, scope, mountpoint, labels, options,
                  collected_at, first_seen_at, last_seen_used_at
           FROM volumes WHERE volume_name = ? AND agent_id = ? LIMIT 1"#,
        volume_name,
        agent_id,
    )
    .fetch_optional(db)
    .await
}

/// What [`upsert_volume`] writes (`UpsertVolumeParams`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct UpsertVolume {
    /// The volume's name.
    pub volume_name: String,
    /// The reporting agent.
    pub agent_id: Option<String>,
    /// The driver.
    pub driver: String,
    /// The scope.
    pub scope: String,
    /// The mount point on the host.
    pub mountpoint: Option<String>,
    /// The labels, a JSON object.
    pub labels: Option<String>,
    /// The driver options, a JSON object.
    pub options: Option<String>,
    /// When the agent collected it.
    pub collected_at: String,
    /// When the controller first saw it; applied on insert only.
    pub first_seen_at: Option<String>,
}

/// Inserts or updates a volume (`UpsertVolume`); `first_seen_at` keeps the stored value.
///
/// # Errors
///
/// What SQLite answers.
pub async fn upsert_volume(
    db: impl SqliteExecutor<'_>,
    volume: &UpsertVolume,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "INSERT INTO volumes (
             volume_name, agent_id, driver, scope, mountpoint, labels, options, collected_at,
             first_seen_at
         ) VALUES (
             ?, ?, ?, ?, ?, ?, ?, ?,
             ?
         )
         ON CONFLICT(volume_name, agent_id) DO UPDATE SET
             driver        = excluded.driver,
             scope         = excluded.scope,
             mountpoint    = excluded.mountpoint,
             labels        = excluded.labels,
             options       = excluded.options,
             collected_at  = excluded.collected_at,
             first_seen_at = COALESCE(volumes.first_seen_at, excluded.first_seen_at)",
        volume.volume_name,
        volume.agent_id,
        volume.driver,
        volume.scope,
        volume.mountpoint,
        volume.labels,
        volume.options,
        volume.collected_at,
        volume.first_seen_at,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Deletes `agent_id`'s volume `volume_name` (`DeleteVolumeByNameAndAgent`). An empty agent is
/// NULL, as Go binds it, and matches nothing.
///
/// # Errors
///
/// What SQLite answers.
pub async fn delete_volume_by_name_and_agent(
    db: impl SqliteExecutor<'_>,
    volume_name: &str,
    agent_id: &str,
) -> Result<(), sqlx::Error> {
    let agent_id = (!agent_id.is_empty()).then_some(agent_id);
    sqlx::query!(
        "DELETE FROM volumes WHERE volume_name = ? AND agent_id = ?",
        volume_name,
        agent_id,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Stamps `used_at` as when `agent_id`'s volume `volume_name` was last seen mounted
/// (`MarkVolumeUsed`), only ever moving the stamp forward.
///
/// # Errors
///
/// What SQLite answers.
pub async fn mark_volume_used(
    db: impl SqliteExecutor<'_>,
    volume_name: &str,
    agent_id: &str,
    used_at: &str,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "UPDATE volumes SET last_seen_used_at = ?
         WHERE volume_name = ? AND agent_id = ?
           AND (last_seen_used_at IS NULL OR last_seen_used_at < ?)",
        used_at,
        volume_name,
        agent_id,
        used_at,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Deletes `agent_id`'s volumes whose name is not in `keep` (`PruneVolumesNotIn`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn prune_volumes_not_in(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
    keep: &[String],
) -> Result<(), sqlx::Error> {
    let keep = id_list(keep)?;
    sqlx::query!(
        "DELETE FROM volumes
         WHERE agent_id = ? AND volume_name NOT IN (SELECT value FROM json_each(?))",
        agent_id,
        keep,
    )
    .execute(db)
    .await?;
    Ok(())
}
