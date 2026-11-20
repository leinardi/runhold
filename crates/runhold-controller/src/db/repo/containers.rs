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

//! `containers` (`queries_containers.go`, `queries/containers.sql`): the containers each agent
//! reports from its own engine.
//!
//! The upsert keeps the consumer evidence an older agent does not send (`COALESCE`), and dates a
//! restart: `restart_count_changed_at` is stamped with the collection time only when the count goes
//! up, never on a first insert or a reset.

use std::collections::HashMap;

use sqlx::SqliteExecutor;

use super::id_list;

#[cfg(test)]
mod tests;

/// One container row (`db.Container`). Times are the agent's text, as stored.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Container {
    /// The row's key.
    pub id: i64,
    /// The engine's container ID.
    pub container_id: String,
    /// The reporting agent.
    pub agent_id: Option<String>,
    /// The Swarm node it runs on.
    pub node_id: Option<String>,
    /// The container's name.
    pub name: String,
    /// The image reference.
    pub image_ref: String,
    /// The image's ID.
    pub image_id: Option<String>,
    /// The image's repo digest.
    pub image_digest: Option<String>,
    /// The engine's status.
    pub status: String,
    /// The healthcheck verdict.
    pub health_status: Option<String>,
    /// The engine's running restart total.
    pub restart_count: i64,
    /// The published ports, a JSON array.
    pub ports: Option<String>,
    /// The labels, a JSON object.
    pub labels: Option<String>,
    /// The Compose project.
    pub compose_project: Option<String>,
    /// The Compose service.
    pub compose_service: Option<String>,
    /// The Swarm task.
    pub swarm_task_id: Option<String>,
    /// The Swarm service.
    pub swarm_service_id: Option<String>,
    /// When it was created.
    pub created_at: Option<String>,
    /// When it last started.
    pub started_at: Option<String>,
    /// When it last stopped.
    pub finished_at: Option<String>,
    /// When the agent collected it.
    pub collected_at: String,
    /// The networks it is attached to, identity only, a JSON array.
    pub networks_json: Option<String>,
    /// Its mounts, identity only, a JSON array.
    pub mounts_json: Option<String>,
    /// The image's platform OS.
    pub platform_os: Option<String>,
    /// The image's platform architecture.
    pub platform_arch: Option<String>,
    /// When the restart count last went up.
    pub restart_count_changed_at: Option<String>,
    /// The image's repo digests, a JSON array.
    pub repo_digests_json: Option<String>,
    /// The last exit code.
    pub exit_code: Option<i64>,
    /// Whether the last run was OOM-killed (0 or 1).
    pub oom_killed: Option<i64>,
    /// The engine's error text.
    pub error: Option<String>,
}

/// What [`upsert_container`] writes (`UpsertContainerParams`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct UpsertContainer {
    /// The engine's container ID.
    pub container_id: String,
    /// The reporting agent.
    pub agent_id: Option<String>,
    /// The Swarm node it runs on.
    pub node_id: Option<String>,
    /// The container's name.
    pub name: String,
    /// The image reference.
    pub image_ref: String,
    /// The image's ID.
    pub image_id: Option<String>,
    /// The image's repo digest.
    pub image_digest: Option<String>,
    /// The engine's status.
    pub status: String,
    /// The healthcheck verdict.
    pub health_status: Option<String>,
    /// The restart total.
    pub restart_count: i64,
    /// The published ports, a JSON array.
    pub ports: Option<String>,
    /// The labels, a JSON object.
    pub labels: Option<String>,
    /// The Compose project.
    pub compose_project: Option<String>,
    /// The Compose service.
    pub compose_service: Option<String>,
    /// The Swarm task.
    pub swarm_task_id: Option<String>,
    /// The Swarm service.
    pub swarm_service_id: Option<String>,
    /// When it was created.
    pub created_at: Option<String>,
    /// When it last started.
    pub started_at: Option<String>,
    /// When it last stopped.
    pub finished_at: Option<String>,
    /// When the agent collected it.
    pub collected_at: String,
    /// The network references; `None` keeps the stored ones.
    pub networks_json: Option<String>,
    /// The mounts; `None` keeps the stored ones.
    pub mounts_json: Option<String>,
    /// The platform OS; `None` keeps the stored one.
    pub platform_os: Option<String>,
    /// The platform architecture; `None` keeps the stored one.
    pub platform_arch: Option<String>,
    /// The repo digests, overwritten.
    pub repo_digests_json: Option<String>,
    /// The last exit code.
    pub exit_code: Option<i64>,
    /// Whether the last run was OOM-killed (0 or 1).
    pub oom_killed: Option<i64>,
    /// The engine's error text.
    pub error: Option<String>,
}

/// Inserts or updates a container (`UpsertContainer`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn upsert_container(
    db: impl SqliteExecutor<'_>,
    container: &UpsertContainer,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "INSERT INTO containers (
             container_id, agent_id, node_id, name, image_ref, image_id, image_digest,
             status, health_status, restart_count, ports, labels,
             compose_project, compose_service, swarm_task_id, swarm_service_id,
             created_at, started_at, finished_at, collected_at,
             networks_json, mounts_json, platform_os, platform_arch, repo_digests_json,
             exit_code, oom_killed, error
         ) VALUES (
             ?, ?, ?, ?, ?, ?, ?,
             ?, ?, ?, ?, ?,
             ?, ?, ?, ?,
             ?, ?, ?, ?,
             ?, ?, ?, ?, ?,
             ?, ?, ?
         )
         ON CONFLICT(container_id) DO UPDATE SET
             agent_id          = excluded.agent_id,
             node_id           = excluded.node_id,
             name              = excluded.name,
             image_ref         = excluded.image_ref,
             image_id          = excluded.image_id,
             image_digest      = excluded.image_digest,
             status            = excluded.status,
             health_status     = excluded.health_status,
             restart_count     = excluded.restart_count,
             ports             = excluded.ports,
             labels            = excluded.labels,
             compose_project   = excluded.compose_project,
             compose_service   = excluded.compose_service,
             swarm_task_id     = excluded.swarm_task_id,
             swarm_service_id  = excluded.swarm_service_id,
             created_at        = excluded.created_at,
             started_at        = excluded.started_at,
             finished_at       = excluded.finished_at,
             collected_at      = excluded.collected_at,
             networks_json     = COALESCE(excluded.networks_json, containers.networks_json),
             mounts_json       = COALESCE(excluded.mounts_json, containers.mounts_json),
             platform_os       = COALESCE(excluded.platform_os, containers.platform_os),
             platform_arch     = COALESCE(excluded.platform_arch, containers.platform_arch),
             repo_digests_json = excluded.repo_digests_json,
             exit_code         = excluded.exit_code,
             oom_killed        = excluded.oom_killed,
             error             = excluded.error,
             restart_count_changed_at = CASE
                 WHEN excluded.restart_count > containers.restart_count THEN excluded.collected_at
                 ELSE containers.restart_count_changed_at
             END",
        container.container_id,
        container.agent_id,
        container.node_id,
        container.name,
        container.image_ref,
        container.image_id,
        container.image_digest,
        container.status,
        container.health_status,
        container.restart_count,
        container.ports,
        container.labels,
        container.compose_project,
        container.compose_service,
        container.swarm_task_id,
        container.swarm_service_id,
        container.created_at,
        container.started_at,
        container.finished_at,
        container.collected_at,
        container.networks_json,
        container.mounts_json,
        container.platform_os,
        container.platform_arch,
        container.repo_digests_json,
        container.exit_code,
        container.oom_killed,
        container.error,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// The container `container_id` (`GetContainerByID`), `None` when there is none.
///
/// # Errors
///
/// What SQLite answers.
pub async fn get_container_by_id(
    db: impl SqliteExecutor<'_>,
    container_id: &str,
) -> Result<Option<Container>, sqlx::Error> {
    sqlx::query_as!(
        Container,
        r#"SELECT id AS "id!", container_id, agent_id, node_id, name, image_ref, image_id,
                  image_digest, status, health_status, restart_count, ports, labels,
                  compose_project, compose_service, swarm_task_id, swarm_service_id, created_at,
                  started_at, finished_at, collected_at, networks_json, mounts_json, platform_os,
                  platform_arch, restart_count_changed_at, repo_digests_json, exit_code,
                  oom_killed, error
           FROM containers WHERE container_id = ? LIMIT 1"#,
        container_id,
    )
    .fetch_optional(db)
    .await
}

/// Deletes the container `container_id` (`DeleteContainerByID`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn delete_container_by_id(
    db: impl SqliteExecutor<'_>,
    container_id: &str,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "DELETE FROM containers WHERE container_id = ?",
        container_id
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Deletes `agent_id`'s containers whose ID is not in `keep` (`PruneContainersNotIn`); an empty
/// `keep` deletes all of them.
///
/// # Errors
///
/// What SQLite answers.
pub async fn prune_containers_not_in(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
    keep: &[String],
) -> Result<(), sqlx::Error> {
    let keep = id_list(keep)?;
    sqlx::query!(
        "DELETE FROM containers
         WHERE agent_id = ? AND container_id NOT IN (SELECT value FROM json_each(?))",
        agent_id,
        keep,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Which containers [`list_containers`] reads, each one of Go's queries.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ListFilter<'a> {
    /// Every container (`ListContainers`).
    All,
    /// The containers `agent_id` reports (`ListContainersByAgent`).
    Agent(&'a str),
    /// The containers on the node `node_id` (`ListContainersByNode`).
    Node(&'a str),
    /// The task containers of the Swarm service `service_id` (`ListContainersBySwarmService`).
    SwarmService(&'a str),
    /// The containers in the engine status `status` (`ListContainersByStatus`).
    Status(&'a str),
}

/// The containers `filter` selects, by name.
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_containers(
    db: impl SqliteExecutor<'_>,
    filter: ListFilter<'_>,
) -> Result<Vec<Container>, sqlx::Error> {
    // One statement per filter, each Go's own text, so SQLite plans and orders ties as for Go.
    match filter {
        ListFilter::All => {
            sqlx::query_as!(
                Container,
                r#"SELECT id AS "id!", container_id, agent_id, node_id, name, image_ref, image_id,
                  image_digest, status, health_status, restart_count, ports, labels,
                  compose_project, compose_service, swarm_task_id, swarm_service_id, created_at,
                  started_at, finished_at, collected_at, networks_json, mounts_json, platform_os,
                  platform_arch, restart_count_changed_at, repo_digests_json, exit_code,
                  oom_killed, error
           FROM containers ORDER BY name ASC"#,
            )
            .fetch_all(db)
            .await
        }
        ListFilter::Agent(agent_id) => {
            sqlx::query_as!(
                Container,
                r#"SELECT id AS "id!", container_id, agent_id, node_id, name, image_ref, image_id,
                  image_digest, status, health_status, restart_count, ports, labels,
                  compose_project, compose_service, swarm_task_id, swarm_service_id, created_at,
                  started_at, finished_at, collected_at, networks_json, mounts_json, platform_os,
                  platform_arch, restart_count_changed_at, repo_digests_json, exit_code,
                  oom_killed, error
           FROM containers WHERE agent_id = ? ORDER BY name ASC"#,
                agent_id,
            )
            .fetch_all(db)
            .await
        }
        ListFilter::Node(node_id) => {
            sqlx::query_as!(
                Container,
                r#"SELECT id AS "id!", container_id, agent_id, node_id, name, image_ref, image_id,
                  image_digest, status, health_status, restart_count, ports, labels,
                  compose_project, compose_service, swarm_task_id, swarm_service_id, created_at,
                  started_at, finished_at, collected_at, networks_json, mounts_json, platform_os,
                  platform_arch, restart_count_changed_at, repo_digests_json, exit_code,
                  oom_killed, error
           FROM containers WHERE node_id = ? ORDER BY name ASC"#,
                node_id,
            )
            .fetch_all(db)
            .await
        }
        ListFilter::SwarmService(service_id) => {
            sqlx::query_as!(
                Container,
                r#"SELECT id AS "id!", container_id, agent_id, node_id, name, image_ref, image_id,
                  image_digest, status, health_status, restart_count, ports, labels,
                  compose_project, compose_service, swarm_task_id, swarm_service_id, created_at,
                  started_at, finished_at, collected_at, networks_json, mounts_json, platform_os,
                  platform_arch, restart_count_changed_at, repo_digests_json, exit_code,
                  oom_killed, error
           FROM containers WHERE swarm_service_id = ? ORDER BY name ASC"#,
                service_id,
            )
            .fetch_all(db)
            .await
        }
        ListFilter::Status(status) => {
            sqlx::query_as!(
                Container,
                r#"SELECT id AS "id!", container_id, agent_id, node_id, name, image_ref, image_id,
                  image_digest, status, health_status, restart_count, ports, labels,
                  compose_project, compose_service, swarm_task_id, swarm_service_id, created_at,
                  started_at, finished_at, collected_at, networks_json, mounts_json, platform_os,
                  platform_arch, restart_count_changed_at, repo_digests_json, exit_code,
                  oom_killed, error
           FROM containers WHERE status = ? ORDER BY name ASC"#,
                status,
            )
            .fetch_all(db)
            .await
        }
    }
}

/// How many containers the inventory holds on each Swarm node, by node ID
/// (`CountContainersByNode`); a container with no node is not counted.
///
/// # Errors
///
/// What SQLite answers.
pub async fn count_containers_by_node(
    db: impl SqliteExecutor<'_>,
) -> Result<HashMap<String, i64>, sqlx::Error> {
    let rows = sqlx::query!(
        r#"SELECT node_id, COUNT(*) AS "container_count!: i64"
           FROM containers
           WHERE node_id IS NOT NULL AND node_id != ''
           GROUP BY node_id"#,
    )
    .fetch_all(db)
    .await?;
    Ok(rows
        .into_iter()
        .map(|row| (row.node_id.unwrap_or_default(), row.container_count))
        .collect())
}
