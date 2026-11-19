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

//! The `inventory_coverage` table (`internal/db/queries/inventory_coverage.sql`,
//! `internal/db/queries_inventory_coverage.go`): the latest snapshot each agent reported for each
//! inventory kind.

use sqlx::SqliteExecutor;

#[cfg(test)]
mod tests;

/// One `(agent, kind)` coverage row (`UpsertInventoryCoverageParams`, `db.InventoryCoverage`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct InventoryCoverage {
    /// The reporting agent.
    pub agent_id: String,
    /// The inventory kind (`node`, `service`, `task`, `container`, …).
    pub kind: String,
    /// The hub session that sent the snapshot.
    pub session_id: String,
    /// The snapshot's generation within that session.
    pub generation: i64,
    /// Whether the agent listed the kind completely.
    pub complete: bool,
    /// When the snapshot was collected, RFC 3339 UTC.
    pub collected_at: String,
}

/// Records the latest snapshot `coverage.agent_id` reported for `coverage.kind`.
///
/// # Errors
///
/// When the statement fails.
pub async fn upsert_inventory_coverage(
    db: impl SqliteExecutor<'_>,
    coverage: &InventoryCoverage,
) -> Result<(), sqlx::Error> {
    let complete = i64::from(coverage.complete);
    sqlx::query!(
        "INSERT INTO inventory_coverage (agent_id, kind, session_id, generation, complete,
                                         collected_at)
         VALUES (?, ?, ?, ?, ?, ?)
         ON CONFLICT(agent_id, kind) DO UPDATE SET
             session_id   = excluded.session_id,
             generation   = excluded.generation,
             complete     = excluded.complete,
             collected_at = excluded.collected_at",
        coverage.agent_id,
        coverage.kind,
        coverage.session_id,
        coverage.generation,
        complete,
        coverage.collected_at,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Every coverage row, by agent then kind.
///
/// # Errors
///
/// When the query fails.
pub async fn list_inventory_coverage(
    db: impl SqliteExecutor<'_>,
) -> Result<Vec<InventoryCoverage>, sqlx::Error> {
    let rows = sqlx::query!(
        r#"SELECT agent_id AS "agent_id!", kind AS "kind!", session_id, generation, complete,
                  collected_at
           FROM inventory_coverage
           ORDER BY agent_id ASC, kind ASC"#,
    )
    .fetch_all(db)
    .await?;
    Ok(rows
        .into_iter()
        .map(|row| InventoryCoverage {
            agent_id: row.agent_id,
            kind: row.kind,
            session_id: row.session_id,
            generation: row.generation,
            complete: row.complete != 0,
            collected_at: row.collected_at,
        })
        .collect())
}

/// The coverage row for `(agent_id, kind)`; `None` when the agent never reported that kind.
///
/// # Errors
///
/// When the query fails.
pub async fn get_inventory_coverage(
    db: impl SqliteExecutor<'_>,
    agent_id: &str,
    kind: &str,
) -> Result<Option<InventoryCoverage>, sqlx::Error> {
    let row = sqlx::query!(
        r#"SELECT agent_id AS "agent_id!", kind AS "kind!", session_id, generation, complete,
                  collected_at
           FROM inventory_coverage
           WHERE agent_id = ? AND kind = ?"#,
        agent_id,
        kind,
    )
    .fetch_optional(db)
    .await?;
    Ok(row.map(|row| InventoryCoverage {
        agent_id: row.agent_id,
        kind: row.kind,
        session_id: row.session_id,
        generation: row.generation,
        complete: row.complete != 0,
        collected_at: row.collected_at,
    }))
}
