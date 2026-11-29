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

//! `services` (`queries_services.go`, `queries/services.sql`): the cluster-wide Swarm services every
//! manager agent reports.
//!
//! The upsert is guarded: Swarm's own object version orders two writes, the collection time only
//! breaks a tie on equal version, and a version of 0 (an agent that predates reporting it) falls
//! back to the collection time alone. Every read counts `replicas_running` live from `tasks`: the
//! stored column comes from a figure that does not move the service's version, so the guard cannot
//! reject a stale one.

use std::collections::HashMap;

use sqlx::{SqliteExecutor, SqlitePool};

use super::id_list;
use super::resource_tombstones::{self, Candidate};

#[cfg(test)]
mod tests;

/// One service row (`db.Service`). Times are the text the agent reported, as stored.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Service {
    /// The row's key.
    pub id: i64,
    /// Swarm's service ID.
    pub service_id: String,
    /// The agent that last reported it.
    pub agent_id: Option<String>,
    /// The service's name.
    pub name: String,
    /// `replicated`, `global`, `replicated-job` or `global-job`.
    pub mode: String,
    /// The desired replica count.
    pub replicas_desired: Option<i64>,
    /// The tasks currently running, counted live from `tasks`.
    pub replicas_running: Option<i64>,
    /// A job's current-run completed tasks, the daemon's count; `None` before it was collected.
    pub completed_tasks: Option<i64>,
    /// The image reference as deployed.
    pub image_ref: String,
    /// The image's repo digest.
    pub image_digest: Option<String>,
    /// The raw spec image (`nginx:1.27@sha256:…`).
    pub declared_image_ref: Option<String>,
    /// The stack namespace.
    pub stack: Option<String>,
    /// The published ports, a JSON array.
    pub ports: Option<String>,
    /// The labels, a JSON object.
    pub labels: Option<String>,
    /// The non-secret spec fields, a JSON object.
    pub spec_json: Option<String>,
    /// When the agent collected it (RFC 3339 UTC).
    pub collected_at: String,
    /// Swarm's raft object version; 0 when unknown.
    pub version: i64,
    /// Swarm's creation time; never overwritten by a write that lacks it.
    pub created_at: Option<String>,
    /// The update or rollback state.
    pub update_state: Option<String>,
    /// The update status message.
    pub update_msg: Option<String>,
    /// When the update started.
    pub update_started_at: Option<String>,
    /// When the update completed.
    pub update_completed_at: Option<String>,
    /// The image before the update.
    pub previous_image: Option<String>,
    /// The networks it references, identity only, a JSON array.
    pub network_refs_json: Option<String>,
    /// The configs it references, identity only, a JSON array.
    pub config_refs_json: Option<String>,
    /// The secrets it references, identity only, a JSON array.
    pub secret_refs_json: Option<String>,
}

/// What [`upsert_service_rows`] writes (`UpsertServiceParams`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct UpsertService {
    /// Swarm's service ID.
    pub service_id: String,
    /// The reporting agent.
    pub agent_id: Option<String>,
    /// The service's name.
    pub name: String,
    /// The mode, in the API's spelling.
    pub mode: String,
    /// The desired replica count.
    pub replicas_desired: Option<i64>,
    /// The running replica count the agent saw (stored, never read back).
    pub replicas_running: Option<i64>,
    /// A job's current-run completed tasks, the daemon's count.
    pub completed_tasks: Option<i64>,
    /// The image reference.
    pub image_ref: String,
    /// The image's repo digest.
    pub image_digest: Option<String>,
    /// The raw spec image.
    pub declared_image_ref: Option<String>,
    /// The stack namespace.
    pub stack: Option<String>,
    /// The published ports, a JSON array.
    pub ports: Option<String>,
    /// The labels, a JSON object.
    pub labels: Option<String>,
    /// The non-secret spec fields, a JSON object.
    pub spec_json: Option<String>,
    /// When the agent collected it (RFC 3339 UTC).
    pub collected_at: String,
    /// Swarm's creation time; `None` keeps the stored one.
    pub created_at: Option<String>,
    /// Swarm's raft object version.
    pub version: i64,
    /// The update or rollback state.
    pub update_state: Option<String>,
    /// The update status message.
    pub update_msg: Option<String>,
    /// When the update started.
    pub update_started_at: Option<String>,
    /// When the update completed.
    pub update_completed_at: Option<String>,
    /// The image before the update.
    pub previous_image: Option<String>,
    /// The network references; `None` keeps the stored ones.
    pub network_refs_json: Option<String>,
    /// The config references; `None` keeps the stored ones.
    pub config_refs_json: Option<String>,
    /// The secret references; `None` keeps the stored ones.
    pub secret_refs_json: Option<String>,
}

/// Inserts or updates a service (`UpsertServiceRows`), returning the rows affected: 0 when the
/// guard skipped a stale write.
///
/// # Errors
///
/// What SQLite answers.
pub async fn upsert_service_rows(
    db: impl SqliteExecutor<'_>,
    service: &UpsertService,
) -> Result<u64, sqlx::Error> {
    let done = sqlx::query!(
        "INSERT INTO services (
             service_id, agent_id, name, mode, replicas_desired, replicas_running, completed_tasks,
             image_ref, image_digest, declared_image_ref, stack, ports, labels, spec_json,
             collected_at, version, update_state, update_msg, update_started_at,
             update_completed_at, previous_image, network_refs_json, config_refs_json,
             secret_refs_json, created_at
         ) VALUES (
             ?, ?, ?, ?, ?, ?, ?,
             ?, ?, ?, ?, ?, ?, ?, ?,
             ?, ?, ?, ?, ?, ?,
             ?, ?, ?, ?
         )
         ON CONFLICT(service_id) DO UPDATE SET
             agent_id            = excluded.agent_id,
             name                = excluded.name,
             mode                = excluded.mode,
             replicas_desired    = excluded.replicas_desired,
             replicas_running    = excluded.replicas_running,
             completed_tasks     = excluded.completed_tasks,
             image_ref           = excluded.image_ref,
             image_digest        = excluded.image_digest,
             declared_image_ref  = excluded.declared_image_ref,
             stack               = excluded.stack,
             ports               = excluded.ports,
             labels              = excluded.labels,
             spec_json           = excluded.spec_json,
             collected_at        = excluded.collected_at,
             version             = excluded.version,
             update_state        = excluded.update_state,
             update_msg          = excluded.update_msg,
             update_started_at   = excluded.update_started_at,
             update_completed_at = excluded.update_completed_at,
             previous_image      = excluded.previous_image,
             network_refs_json   = COALESCE(excluded.network_refs_json, services.network_refs_json),
             config_refs_json    = COALESCE(excluded.config_refs_json, services.config_refs_json),
             secret_refs_json    = COALESCE(excluded.secret_refs_json, services.secret_refs_json),
             created_at          = COALESCE(excluded.created_at, services.created_at)
         WHERE (
                 (excluded.version = 0 OR services.version = 0)
                 AND excluded.collected_at >= services.collected_at
               )
            OR (
                 excluded.version > 0 AND services.version > 0
                 AND (
                       excluded.version > services.version
                    OR (excluded.version = services.version
                        AND excluded.collected_at >= services.collected_at)
                 )
               )",
        service.service_id,
        service.agent_id,
        service.name,
        service.mode,
        service.replicas_desired,
        service.replicas_running,
        service.completed_tasks,
        service.image_ref,
        service.image_digest,
        service.declared_image_ref,
        service.stack,
        service.ports,
        service.labels,
        service.spec_json,
        service.collected_at,
        service.version,
        service.update_state,
        service.update_msg,
        service.update_started_at,
        service.update_completed_at,
        service.previous_image,
        service.network_refs_json,
        service.config_refs_json,
        service.secret_refs_json,
        service.created_at,
    )
    .execute(db)
    .await?;
    Ok(done.rows_affected())
}

/// The service `service_id` (`GetServiceByID`), `None` when there is none.
///
/// # Errors
///
/// What SQLite answers.
pub async fn get_service_by_id(
    db: impl SqliteExecutor<'_>,
    service_id: &str,
) -> Result<Option<Service>, sqlx::Error> {
    sqlx::query_as!(
        Service,
        r#"SELECT
               services.id AS "id!", services.service_id, services.agent_id, services.name,
               services.mode, services.replicas_desired,
               (SELECT COUNT(*) FROM tasks
                  WHERE tasks.service_id = services.service_id
                    AND tasks.current_state = 'running'
               ) AS "replicas_running: i64",
               services.completed_tasks, services.image_ref, services.image_digest, services.stack, services.ports,
               services.labels, services.spec_json, services.collected_at,
               services.declared_image_ref, services.update_state, services.update_msg,
               services.update_started_at, services.update_completed_at, services.previous_image,
               services.version, services.network_refs_json, services.config_refs_json,
               services.secret_refs_json, services.created_at
           FROM services WHERE services.service_id = ? LIMIT 1"#,
        service_id,
    )
    .fetch_optional(db)
    .await
}

/// Deletes the service `service_id` (`DeleteServiceByID`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn delete_service_by_id(
    db: impl SqliteExecutor<'_>,
    service_id: &str,
) -> Result<(), sqlx::Error> {
    sqlx::query!("DELETE FROM services WHERE service_id = ?", service_id)
        .execute(db)
        .await?;
    Ok(())
}

/// Every service, by name (`ListServices`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_services(db: impl SqliteExecutor<'_>) -> Result<Vec<Service>, sqlx::Error> {
    sqlx::query_as!(
        Service,
        r#"SELECT
               services.id AS "id!", services.service_id, services.agent_id, services.name,
               services.mode, services.replicas_desired,
               (SELECT COUNT(*) FROM tasks
                  WHERE tasks.service_id = services.service_id
                    AND tasks.current_state = 'running'
               ) AS "replicas_running: i64",
               services.completed_tasks, services.image_ref, services.image_digest, services.stack, services.ports,
               services.labels, services.spec_json, services.collected_at,
               services.declared_image_ref, services.update_state, services.update_msg,
               services.update_started_at, services.update_completed_at, services.previous_image,
               services.version, services.network_refs_json, services.config_refs_json,
               services.secret_refs_json, services.created_at
           FROM services ORDER BY services.name ASC"#,
    )
    .fetch_all(db)
    .await
}

/// The services of one stack, by name (`ListServicesByStack`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_services_by_stack(
    db: impl SqliteExecutor<'_>,
    stack: &str,
) -> Result<Vec<Service>, sqlx::Error> {
    sqlx::query_as!(
        Service,
        r#"SELECT
               services.id AS "id!", services.service_id, services.agent_id, services.name,
               services.mode, services.replicas_desired,
               (SELECT COUNT(*) FROM tasks
                  WHERE tasks.service_id = services.service_id
                    AND tasks.current_state = 'running'
               ) AS "replicas_running: i64",
               services.completed_tasks, services.image_ref, services.image_digest, services.stack, services.ports,
               services.labels, services.spec_json, services.collected_at,
               services.declared_image_ref, services.update_state, services.update_msg,
               services.update_started_at, services.update_completed_at, services.previous_image,
               services.version, services.network_refs_json, services.config_refs_json,
               services.secret_refs_json, services.created_at
           FROM services WHERE services.stack = ? ORDER BY services.name ASC"#,
        stack,
    )
    .fetch_all(db)
    .await
}

/// Deletes every service whose ID is not in `keep` and tombstones each one, in one transaction
/// (`PruneServicesNotIn`). Services are cluster-wide, so this is not scoped by agent: the caller
/// calls it only with a confirmed leader's complete list.
///
/// # Errors
///
/// What SQLite answers; on any error nothing is deleted.
pub async fn prune_services_not_in(pool: &SqlitePool, keep: &[String]) -> Result<(), sqlx::Error> {
    let keep = id_list(keep)?;
    let mut tx = pool.begin().await?;
    let candidates = sqlx::query_as!(
        Candidate,
        r#"SELECT service_id AS "id!", version, collected_at FROM services
           WHERE service_id NOT IN (SELECT value FROM json_each(?))"#,
        keep,
    )
    .fetch_all(&mut *tx)
    .await?;
    if !candidates.is_empty() {
        let ids = resource_tombstones::candidate_ids(&candidates)?;
        sqlx::query!(
            "DELETE FROM services WHERE service_id IN (SELECT value FROM json_each(?))",
            ids,
        )
        .execute(&mut *tx)
        .await?;
        resource_tombstones::tombstone_all(&mut tx, "service", candidates).await?;
    }
    tx.commit().await
}

/// Every service's stored label blob by service ID (`ServiceLabelsByID`, `ListServiceLabels`),
/// without the specs [`list_services`] carries.
///
/// # Errors
///
/// What SQLite answers.
pub async fn service_labels_by_id(
    db: impl SqliteExecutor<'_>,
) -> Result<HashMap<String, Option<String>>, sqlx::Error> {
    let rows = sqlx::query!("SELECT services.service_id, services.labels FROM services")
        .fetch_all(db)
        .await?;
    Ok(rows
        .into_iter()
        .map(|row| (row.service_id, row.labels))
        .collect())
}
