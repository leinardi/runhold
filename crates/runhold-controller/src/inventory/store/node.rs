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

//! Swarm nodes (`node.go`).

use runhold_protocol::wire::NodeRecord;

use super::{Store, StoreError, labels, text};
use crate::db::repo::nodes::{self, UpsertNode};

/// What [`Store::upsert_node`] changed, for the caller to publish (`NodeResult`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct NodeResult {
    /// False when the collection-time guard skipped the write as stale.
    pub written: bool,
    /// The status stored before this write; empty for a new node.
    pub previous_status: String,
}

impl Store {
    /// Writes a Swarm node record (`UpsertNode`). It takes no reporting agent: the node's agent
    /// comes from the binding, inside the statement, never from whichever manager listed it.
    ///
    /// # Errors
    ///
    /// [`StoreError`] when the previous status or the write fails.
    pub async fn upsert_node(&self, record: &NodeRecord) -> Result<NodeResult, StoreError> {
        let labels = labels(record.labels.as_ref(), "node")?;
        let previous_status = self.node_status(&record.node_id).await?;
        let now = self.now();
        let row = UpsertNode {
            node_id: record.node_id.clone(),
            hostname: record.hostname.clone(),
            role: record.role.clone(),
            availability: record.availability.clone(),
            status: record.status.clone(),
            manager_status: text(&record.manager_status),
            engine_version: record.engine_version.clone(),
            os: record.os.clone(),
            arch: record.arch.clone(),
            addr: text(&record.addr),
            labels,
            cpu_count: (record.cpu_count > 0).then_some(record.cpu_count),
            mem_bytes: (record.mem_bytes > 0).then_some(record.mem_bytes),
            collected_at: if record.collected_at.is_empty() {
                now.clone()
            } else {
                record.collected_at.clone()
            },
            last_seen_at: Some(now),
            version: record.version,
        };
        let written = nodes::upsert_node_rows(&self.pool, &row)
            .await
            .map_err(StoreError::db("upsert node", &record.node_id))?;
        // The guard skipped a stale write from a manager whose snapshot was collected before a
        // fresher one landed: the stored state is already newer, so nothing is published.
        if written == 0 {
            return Ok(NodeResult::default());
        }
        Ok(NodeResult {
            written: true,
            previous_status,
        })
    }

    /// The node's stored Swarm status, empty for a node not seen before (`NodeStatus`): a new
    /// node's first snapshot is not a transition.
    ///
    /// # Errors
    ///
    /// [`StoreError`] when the read fails.
    pub async fn node_status(&self, node_id: &str) -> Result<String, StoreError> {
        let node = nodes::get_node_by_id(&self.pool, node_id)
            .await
            .map_err(StoreError::db("get node", node_id))?;
        Ok(node.map(|node| node.status).unwrap_or_default())
    }
}
