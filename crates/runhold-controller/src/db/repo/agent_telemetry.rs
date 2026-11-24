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

//! The `agent_telemetry` table (`internal/db/queries/agent_telemetry.sql`,
//! `internal/db/queries_agent_telemetry.go`): one current host reading per agent, replaced
//! wholesale by each sample.

use jiff::{SignedDuration, Timestamp};
use sqlx::SqliteExecutor;

use crate::db::stamp;

/// One host reading from one agent (`UpsertAgentTelemetryParams`, `db.AgentTelemetry`).
///
/// The byte figures are `None` where the reading could not be taken: an unmeasured disk is not
/// a disk of zero bytes. Compared whole by the hub, so an unchanged repeat costs no write.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct AgentTelemetry {
    /// The reporting agent.
    pub agent_id: String,
    /// Whether the data root could be read.
    pub disk_available: bool,
    /// The path the reading was taken at; empty when there was none.
    pub docker_root_dir: String,
    /// The filesystem's size.
    pub disk_total_bytes: Option<i64>,
    /// What is used on it.
    pub disk_used_bytes: Option<i64>,
    /// The sum of the four reclaimable figures.
    pub reclaimable_bytes: Option<i64>,
    /// Reclaimable by an image prune.
    pub images_reclaimable_bytes: Option<i64>,
    /// Reclaimable by a container prune.
    pub containers_reclaimable_bytes: Option<i64>,
    /// Reclaimable by a volume prune.
    pub volumes_reclaimable_bytes: Option<i64>,
    /// Reclaimable by a build-cache prune.
    pub build_cache_reclaimable_bytes: Option<i64>,
    /// When the sample was taken, RFC 3339 UTC.
    pub collected_at: String,
}

impl AgentTelemetry {
    /// Whether the reading is still current at `now` (`FreshAt`): never with a non-positive
    /// window, nor when the stamp does not parse; a stamp in the future is current.
    #[must_use]
    pub fn fresh_at(&self, now: Timestamp, stale_after: SignedDuration) -> bool {
        if stale_after <= SignedDuration::ZERO {
            return false;
        }
        let Ok(collected_at) = stamp::parse(&self.collected_at) else {
            return false;
        };
        now.duration_since(collected_at) <= stale_after
    }
}

/// Replaces the agent's current reading.
///
/// # Errors
///
/// When the statement fails.
pub async fn upsert_agent_telemetry(
    db: impl SqliteExecutor<'_>,
    reading: &AgentTelemetry,
) -> Result<(), sqlx::Error> {
    let available = i64::from(reading.disk_available);
    sqlx::query!(
        "INSERT INTO agent_telemetry (
             agent_id, disk_available, docker_root_dir, disk_total_bytes, disk_used_bytes,
             reclaimable_bytes, images_reclaimable_bytes, containers_reclaimable_bytes,
             volumes_reclaimable_bytes, build_cache_reclaimable_bytes, collected_at
         ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
         ON CONFLICT(agent_id) DO UPDATE SET
             disk_available                = excluded.disk_available,
             docker_root_dir               = excluded.docker_root_dir,
             disk_total_bytes              = excluded.disk_total_bytes,
             disk_used_bytes               = excluded.disk_used_bytes,
             reclaimable_bytes             = excluded.reclaimable_bytes,
             images_reclaimable_bytes      = excluded.images_reclaimable_bytes,
             containers_reclaimable_bytes  = excluded.containers_reclaimable_bytes,
             volumes_reclaimable_bytes     = excluded.volumes_reclaimable_bytes,
             build_cache_reclaimable_bytes = excluded.build_cache_reclaimable_bytes,
             collected_at                  = excluded.collected_at",
        reading.agent_id,
        available,
        reading.docker_root_dir,
        reading.disk_total_bytes,
        reading.disk_used_bytes,
        reading.reclaimable_bytes,
        reading.images_reclaimable_bytes,
        reading.containers_reclaimable_bytes,
        reading.volumes_reclaimable_bytes,
        reading.build_cache_reclaimable_bytes,
        reading.collected_at,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Every agent's current reading, by agent ID. An agent with none has never reported, which is
/// another fact than a reading it could not take.
///
/// # Errors
///
/// When the query fails.
pub async fn list_agent_telemetry(
    db: impl SqliteExecutor<'_>,
) -> Result<Vec<AgentTelemetry>, sqlx::Error> {
    let rows = sqlx::query!(
        r#"SELECT agent_id AS "agent_id!", disk_available, docker_root_dir, disk_total_bytes,
                  disk_used_bytes, reclaimable_bytes, images_reclaimable_bytes,
                  containers_reclaimable_bytes, volumes_reclaimable_bytes,
                  build_cache_reclaimable_bytes, collected_at
           FROM agent_telemetry
           ORDER BY agent_id ASC"#,
    )
    .fetch_all(db)
    .await?;
    Ok(rows
        .into_iter()
        .map(|row| AgentTelemetry {
            agent_id: row.agent_id,
            disk_available: row.disk_available != 0,
            docker_root_dir: row.docker_root_dir,
            disk_total_bytes: row.disk_total_bytes,
            disk_used_bytes: row.disk_used_bytes,
            reclaimable_bytes: row.reclaimable_bytes,
            images_reclaimable_bytes: row.images_reclaimable_bytes,
            containers_reclaimable_bytes: row.containers_reclaimable_bytes,
            volumes_reclaimable_bytes: row.volumes_reclaimable_bytes,
            build_cache_reclaimable_bytes: row.build_cache_reclaimable_bytes,
            collected_at: row.collected_at,
        })
        .collect())
}

/// One agent's reading (`GetAgentTelemetry`), `None` when it has never reported one.
///
/// # Errors
///
/// What SQLite answers.
pub async fn get_agent_telemetry(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
) -> Result<Option<AgentTelemetry>, sqlx::Error> {
    let row = sqlx::query!(
        r#"SELECT agent_id AS "agent_id!", disk_available, docker_root_dir, disk_total_bytes,
                  disk_used_bytes, reclaimable_bytes, images_reclaimable_bytes,
                  containers_reclaimable_bytes, volumes_reclaimable_bytes,
                  build_cache_reclaimable_bytes, collected_at
           FROM agent_telemetry
           WHERE agent_id = ?"#,
        agent_id,
    )
    .fetch_optional(db)
    .await?;
    Ok(row.map(|row| AgentTelemetry {
        agent_id: row.agent_id,
        disk_available: row.disk_available != 0,
        docker_root_dir: row.docker_root_dir,
        disk_total_bytes: row.disk_total_bytes,
        disk_used_bytes: row.disk_used_bytes,
        reclaimable_bytes: row.reclaimable_bytes,
        images_reclaimable_bytes: row.images_reclaimable_bytes,
        containers_reclaimable_bytes: row.containers_reclaimable_bytes,
        volumes_reclaimable_bytes: row.volumes_reclaimable_bytes,
        build_cache_reclaimable_bytes: row.build_cache_reclaimable_bytes,
        collected_at: row.collected_at,
    }))
}
