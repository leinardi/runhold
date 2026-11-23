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

//! `nodes` (`queries_nodes.go`, `queries/nodes.sql`): the Swarm nodes every manager agent lists.
//!
//! A node's `agent_id` is never the reporter's: the upsert derives it, inside the one statement,
//! from `agent_node_bindings`, so a binding handoff committing between a read and this write can
//! never be reverted by it. Membership is a state, never a deletion, and only
//! [`apply_node_membership`] (a confirmed leader's complete list) writes it.

use jiff::Timestamp;
use sqlx::{SqliteExecutor, SqlitePool};

use super::id_list;
use crate::db::stamp;

#[cfg(test)]
mod tests;

/// One node row (`db.Node`). Times are stored text.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Node {
    /// The row's key.
    pub id: i64,
    /// Swarm's node ID.
    pub node_id: String,
    /// The agent bound to this node, from `agent_node_bindings`.
    pub agent_id: Option<String>,
    /// The node's hostname.
    pub hostname: String,
    /// `manager` or `worker`.
    pub role: String,
    /// `active`, `pause` or `drain`.
    pub availability: String,
    /// Swarm's node status.
    pub status: String,
    /// The manager's reachability, for a manager.
    pub manager_status: Option<String>,
    /// The engine's version.
    pub engine_version: String,
    /// The operating system.
    pub os: String,
    /// The architecture.
    pub arch: String,
    /// The node's address.
    pub addr: Option<String>,
    /// The labels, a JSON object.
    pub labels: Option<String>,
    /// The CPUs.
    pub cpu_count: Option<i64>,
    /// The memory, in bytes.
    pub mem_bytes: Option<i64>,
    /// When the controller last wrote it (RFC 3339 UTC).
    pub last_seen_at: Option<String>,
    /// When it was last pruned.
    pub last_prune_at: Option<String>,
    /// The last prune's result.
    pub last_prune_result: Option<String>,
    /// When the agent collected it.
    pub collected_at: String,
    /// Swarm's raft object version.
    pub version: i64,
    /// When a confirmed leader's list first omitted it; `None` while a member.
    pub removed_at: Option<String>,
    /// When a confirmed leader's list last named it; `None` while unconfirmed.
    pub membership_confirmed_at: Option<String>,
}

/// What [`upsert_node_rows`] writes (`UpsertNodeParams`). There is no agent: the statement derives
/// it from the binding.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct UpsertNode {
    /// Swarm's node ID.
    pub node_id: String,
    /// The node's hostname.
    pub hostname: String,
    /// `manager` or `worker`.
    pub role: String,
    /// The availability.
    pub availability: String,
    /// The status.
    pub status: String,
    /// The manager's reachability.
    pub manager_status: Option<String>,
    /// The engine's version.
    pub engine_version: String,
    /// The operating system.
    pub os: String,
    /// The architecture.
    pub arch: String,
    /// The node's address.
    pub addr: Option<String>,
    /// The labels, a JSON object.
    pub labels: Option<String>,
    /// The CPUs.
    pub cpu_count: Option<i64>,
    /// The memory, in bytes.
    pub mem_bytes: Option<i64>,
    /// When the controller wrote it (RFC 3339 UTC).
    pub last_seen_at: Option<String>,
    /// When the agent collected it (RFC 3339 UTC).
    pub collected_at: String,
    /// Swarm's raft object version.
    pub version: i64,
}

/// Inserts or updates a node (`UpsertNodeRows`), returning the rows affected: 0 when the guard
/// skipped a stale write.
///
/// # Errors
///
/// What SQLite answers.
pub async fn upsert_node_rows(
    db: impl SqliteExecutor<'_>,
    node: &UpsertNode,
) -> Result<u64, sqlx::Error> {
    let done = sqlx::query!(
        "INSERT INTO nodes (
             node_id, agent_id, hostname, role, availability, status, manager_status,
             engine_version, os, arch, addr, labels, cpu_count, mem_bytes, last_seen_at,
             collected_at, version
         ) VALUES (
             ?,
             (SELECT b.agent_id FROM agent_node_bindings b
               WHERE b.node_id = ? AND b.state = 'swarm_node'),
             ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
         )
         ON CONFLICT(node_id) DO UPDATE SET
             agent_id       = (SELECT b.agent_id FROM agent_node_bindings b
                                WHERE b.node_id = excluded.node_id AND b.state = 'swarm_node'),
             hostname       = excluded.hostname,
             role           = excluded.role,
             availability   = excluded.availability,
             status         = excluded.status,
             manager_status = excluded.manager_status,
             engine_version = excluded.engine_version,
             os             = excluded.os,
             arch           = excluded.arch,
             addr           = excluded.addr,
             labels         = excluded.labels,
             cpu_count      = excluded.cpu_count,
             mem_bytes      = excluded.mem_bytes,
             last_seen_at   = excluded.last_seen_at,
             collected_at   = excluded.collected_at,
             version        = excluded.version
         WHERE (
                 (excluded.version = 0 OR nodes.version = 0)
                 AND excluded.collected_at >= nodes.collected_at
               )
            OR (
                 excluded.version > 0 AND nodes.version > 0
                 AND (
                       excluded.version > nodes.version
                    OR (excluded.version = nodes.version
                        AND excluded.collected_at >= nodes.collected_at)
                 )
               )",
        node.node_id,
        node.node_id,
        node.hostname,
        node.role,
        node.availability,
        node.status,
        node.manager_status,
        node.engine_version,
        node.os,
        node.arch,
        node.addr,
        node.labels,
        node.cpu_count,
        node.mem_bytes,
        node.last_seen_at,
        node.collected_at,
        node.version,
    )
    .execute(db)
    .await?;
    Ok(done.rows_affected())
}

/// Every node, by hostname (`ListNodes`).
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_nodes(db: impl SqliteExecutor<'_>) -> Result<Vec<Node>, sqlx::Error> {
    sqlx::query_as!(
        Node,
        r#"SELECT id AS "id!", node_id, agent_id, hostname, role, availability, status,
                  manager_status, engine_version, os, arch, addr, labels, cpu_count, mem_bytes,
                  last_seen_at, last_prune_at, last_prune_result, collected_at, version,
                  removed_at, membership_confirmed_at
           FROM nodes
           ORDER BY hostname ASC"#,
    )
    .fetch_all(db)
    .await
}

/// The node `node_id` (`GetNodeByID`), `None` when there is none.
///
/// # Errors
///
/// What SQLite answers.
pub async fn get_node_by_id(
    db: impl SqliteExecutor<'_>,
    node_id: &str,
) -> Result<Option<Node>, sqlx::Error> {
    sqlx::query_as!(
        Node,
        r#"SELECT id AS "id!", node_id, agent_id, hostname, role, availability, status,
                  manager_status, engine_version, os, arch, addr, labels, cpu_count, mem_bytes,
                  last_seen_at, last_prune_at, last_prune_result, collected_at, version,
                  removed_at, membership_confirmed_at
           FROM nodes
           WHERE node_id = ?"#,
        node_id,
    )
    .fetch_optional(db)
    .await
}

/// The node `agent_id` is bound to (`GetNodeByAgentID`), if any.
///
/// # Errors
///
/// What SQLite answers.
pub async fn get_node_by_agent_id(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
) -> Result<Option<Node>, sqlx::Error> {
    sqlx::query_as!(
        Node,
        r#"SELECT id AS "id!", node_id, agent_id, hostname, role, availability, status,
                  manager_status, engine_version, os, arch, addr, labels, cpu_count, mem_bytes,
                  last_seen_at, last_prune_at, last_prune_result, collected_at, version,
                  removed_at, membership_confirmed_at
           FROM nodes
           WHERE agent_id = ?
           LIMIT 1"#,
        agent_id,
    )
    .fetch_optional(db)
    .await
}

/// Records Swarm membership as a state, in one transaction (`ApplyNodeMembership`): every node in
/// `present` is a confirmed member (`removed_at` cleared, `membership_confirmed_at` stamped), and
/// every other node not already removed is removed as of `removed_at`. A node that rejoins keeps
/// its row. The caller calls it only with a confirmed leader's complete list; nothing else writes
/// `membership_confirmed_at`.
///
/// # Errors
///
/// What SQLite answers; on any error nothing changes.
pub async fn apply_node_membership(
    pool: &SqlitePool,
    present: &[String],
    removed_at: Timestamp,
) -> Result<(), sqlx::Error> {
    let stamp = stamp::rfc3339(removed_at);
    let present = id_list(present)?;
    let mut tx = pool.begin().await?;
    sqlx::query!(
        "UPDATE nodes SET removed_at = NULL, membership_confirmed_at = ?
         WHERE node_id IN (SELECT value FROM json_each(?))",
        stamp,
        present,
    )
    .execute(&mut *tx)
    .await?;
    sqlx::query!(
        "UPDATE nodes SET removed_at = ?
         WHERE removed_at IS NULL AND node_id NOT IN (SELECT value FROM json_each(?))",
        stamp,
        present,
    )
    .execute(&mut *tx)
    .await?;
    tx.commit().await
}
