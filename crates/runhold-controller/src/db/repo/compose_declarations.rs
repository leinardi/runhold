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

//! The Compose declaration tables (`internal/db/queries/compose_declarations.sql`,
//! `internal/db/queries_compose_declarations.go`): each agent's whole declared project set, and
//! whether it was complete.

use runhold_protocol::go_json;
use sqlx::{SqliteConnection, SqliteExecutor, SqlitePool};

#[cfg(test)]
mod tests;

/// One project's declarations (`db.ComposeProjectDeclaration`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ProjectDeclaration {
    /// The declaring agent.
    pub agent_id: String,
    /// The Compose project.
    pub project: String,
    /// Its services.
    pub services: Vec<String>,
    /// The networks it declares, by key.
    pub network_keys: Vec<String>,
    /// The volumes it declares, by key.
    pub volume_keys: Vec<String>,
    /// When the agent collected it, RFC 3339 UTC; only filled by [`list_project_declarations`].
    pub collected_at: String,
}

/// One agent's whole project set, as applied (`db.ComposeDeclarationSnapshot`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Snapshot {
    /// The agent, from the authenticated connection.
    pub agent_id: String,
    /// The hub session, from the authenticated connection.
    pub session_id: String,
    /// Monotonic within the session.
    pub generation: i64,
    /// Whether the agent enumerated every project.
    pub complete: bool,
    /// Why not, when not.
    pub incomplete_reason: String,
    /// When the agent collected it, RFC 3339 UTC.
    pub collected_at: String,
    /// The projects it carries.
    pub projects: Vec<ProjectDeclaration>,
}

/// One agent's declaration coverage (`db.ComposeDeclarationCoverage`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Coverage {
    /// The agent.
    pub agent_id: String,
    /// The session of the last snapshot applied.
    pub session_id: String,
    /// Its generation.
    pub generation: i64,
    /// Whether it was complete.
    pub complete: bool,
    /// Why not; empty when complete.
    pub incomplete_reason: String,
    /// When the agent collected it.
    pub collected_at: String,
    /// When the controller applied it.
    pub updated_at: String,
}

/// Why a snapshot could not be applied or the declarations read.
#[derive(Debug, thiserror::Error)]
pub enum DeclarationError {
    /// A statement failed.
    #[error(transparent)]
    Query(#[from] sqlx::Error),
    /// A name list could not be encoded or a stored one decoded.
    #[error("decode compose declaration names: {0}")]
    Names(#[from] serde_json::Error),
}

/// Records one snapshot whole, in one transaction, and returns whether it was applied: `false`
/// when a later generation of the same session already was (a generation means nothing across
/// sessions). A complete snapshot retracts every project it does not name; an incomplete one
/// deletes nothing.
///
/// # Errors
///
/// [`DeclarationError`]; nothing is written then.
pub async fn apply_compose_declarations(
    pool: &SqlitePool,
    snapshot: &Snapshot,
    updated_at: &str,
) -> Result<bool, DeclarationError> {
    let mut tx = pool.begin().await?;
    if stale_generation(&mut tx, snapshot).await? {
        return Ok(false);
    }
    write_projects(&mut tx, snapshot).await?;
    if snapshot.complete {
        sqlx::query!(
            "DELETE FROM compose_project_declarations
             WHERE agent_id = ? AND (session_id <> ? OR generation <> ?)",
            snapshot.agent_id,
            snapshot.session_id,
            snapshot.generation,
        )
        .execute(&mut *tx)
        .await?;
    }
    let complete = i64::from(snapshot.complete);
    let reason = (!snapshot.incomplete_reason.is_empty()).then_some(&snapshot.incomplete_reason);
    sqlx::query!(
        "INSERT INTO compose_declaration_coverage (
             agent_id, session_id, generation, complete, incomplete_reason, collected_at,
             updated_at
         )
         VALUES (?, ?, ?, ?, ?, ?, ?)
         ON CONFLICT(agent_id) DO UPDATE SET
             session_id        = excluded.session_id,
             generation        = excluded.generation,
             complete          = excluded.complete,
             incomplete_reason = excluded.incomplete_reason,
             collected_at      = excluded.collected_at,
             updated_at        = excluded.updated_at",
        snapshot.agent_id,
        snapshot.session_id,
        snapshot.generation,
        complete,
        reason,
        snapshot.collected_at,
        updated_at,
    )
    .execute(&mut *tx)
    .await?;
    tx.commit().await?;
    Ok(true)
}

/// Whether the snapshot was already superseded within its own session.
async fn stale_generation(
    conn: &mut SqliteConnection,
    snapshot: &Snapshot,
) -> Result<bool, sqlx::Error> {
    let current = sqlx::query!(
        "SELECT session_id, generation FROM compose_declaration_coverage WHERE agent_id = ?",
        snapshot.agent_id,
    )
    .fetch_optional(conn)
    .await?;
    Ok(current.is_some_and(|current| {
        current.session_id == snapshot.session_id && snapshot.generation <= current.generation
    }))
}

async fn write_projects(
    conn: &mut SqliteConnection,
    snapshot: &Snapshot,
) -> Result<(), DeclarationError> {
    for project in &snapshot.projects {
        let services = encode_names(&project.services)?;
        let networks = encode_names(&project.network_keys)?;
        let volumes = encode_names(&project.volume_keys)?;
        sqlx::query!(
            "INSERT INTO compose_project_declarations (
                 agent_id, project, services, network_keys, volume_keys, collected_at, session_id,
                 generation
             )
             VALUES (?, ?, ?, ?, ?, ?, ?, ?)
             ON CONFLICT(agent_id, project) DO UPDATE SET
                 services     = excluded.services,
                 network_keys = excluded.network_keys,
                 volume_keys  = excluded.volume_keys,
                 collected_at = excluded.collected_at,
                 session_id   = excluded.session_id,
                 generation   = excluded.generation",
            snapshot.agent_id,
            project.project,
            services,
            networks,
            volumes,
            snapshot.collected_at,
            snapshot.session_id,
            snapshot.generation,
        )
        .execute(&mut *conn)
        .await?;
    }
    Ok(())
}

/// Go's `json.Marshal` of the names, `[]` for none.
fn encode_names(names: &[String]) -> Result<String, serde_json::Error> {
    if names.is_empty() {
        return Ok("[]".to_owned());
    }
    go_json::to_string(names)
}

/// A stored name list; an empty column is no names.
fn decode_names(encoded: &str) -> Result<Vec<String>, serde_json::Error> {
    if encoded.is_empty() {
        return Ok(Vec::new());
    }
    // A stored `null` (never written) reads as no names, as Go's nil slice.
    Ok(serde_json::from_str::<Option<Vec<String>>>(encoded)?.unwrap_or_default())
}

/// Every agent's declared projects, by agent then project.
///
/// # Errors
///
/// [`DeclarationError`] when the query fails or a stored list does not decode.
pub async fn list_project_declarations(
    db: impl SqliteExecutor<'_>,
) -> Result<Vec<ProjectDeclaration>, DeclarationError> {
    let rows = sqlx::query!(
        r#"SELECT agent_id, project, services, network_keys, volume_keys, collected_at
           FROM compose_project_declarations
           ORDER BY agent_id ASC, project ASC"#,
    )
    .fetch_all(db)
    .await?;
    rows.into_iter()
        .map(|row| {
            Ok(ProjectDeclaration {
                agent_id: row.agent_id,
                project: row.project,
                services: decode_names(&row.services)?,
                network_keys: decode_names(&row.network_keys)?,
                volume_keys: decode_names(&row.volume_keys)?,
                collected_at: row.collected_at,
            })
        })
        .collect()
}

/// Every agent's declaration coverage, by agent.
///
/// # Errors
///
/// When the query fails.
pub async fn list_coverage(db: impl SqliteExecutor<'_>) -> Result<Vec<Coverage>, sqlx::Error> {
    let rows = sqlx::query!(
        r#"SELECT agent_id AS "agent_id!", session_id, generation, complete, incomplete_reason,
                  collected_at, updated_at
           FROM compose_declaration_coverage
           ORDER BY agent_id ASC"#,
    )
    .fetch_all(db)
    .await?;
    Ok(rows
        .into_iter()
        .map(|row| Coverage {
            agent_id: row.agent_id,
            session_id: row.session_id,
            generation: row.generation,
            complete: row.complete != 0,
            incomplete_reason: row.incomplete_reason.unwrap_or_default(),
            collected_at: row.collected_at,
            updated_at: row.updated_at,
        })
        .collect())
}
