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

//! `resource_tombstones` (`queries_resource_tombstones.go`): the permanent record of a cluster-wide
//! resource Runhold pruned or removed, which keeps a delayed snapshot from inserting it back.
//!
//! A tombstone is permanent: Swarm never reuses an object ID, so no later write for that ID can be a
//! legitimate revival, only a stale write from a superseded source (migration 027).

use sqlx::{SqliteConnection, SqliteExecutor, SqlitePool};

/// One tombstone (`ResourceTombstone`). `version` and `collected_at` are the deleted row's own last
/// known values, kept for forensics only.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ResourceTombstone {
    /// `service`, `config`, `secret`, `network` or `task`.
    pub kind: String,
    /// The resource's ID.
    pub resource_id: String,
    /// The deleted row's Swarm version; 0 for a removal or a network.
    pub version: i64,
    /// The deleted row's `collected_at`.
    pub collected_at: String,
}

/// Records a tombstone (`UpsertResourceTombstone`); a second one for the same resource changes
/// nothing.
///
/// # Errors
///
/// What SQLite answers.
pub async fn upsert_resource_tombstone(
    db: impl SqliteExecutor<'_>,
    tombstone: &ResourceTombstone,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "INSERT INTO resource_tombstones (kind, resource_id, version, collected_at)
         VALUES (?, ?, ?, ?)
         ON CONFLICT(kind, resource_id) DO NOTHING",
        tombstone.kind,
        tombstone.resource_id,
        tombstone.version,
        tombstone.collected_at,
    )
    .execute(db)
    .await?;
    Ok(())
}

/// Every tombstoned resource ID of `kind` (`ListResourceTombstonesByKind`), read as a set once per
/// consumer projection: a consumer the controller has concluded no longer exists must not
/// sustain an "in use" answer.
///
/// # Errors
///
/// What SQLite answers.
pub async fn list_resource_tombstones_by_kind(
    db: impl SqliteExecutor<'_>,
    kind: &str,
) -> Result<std::collections::HashSet<String>, sqlx::Error> {
    sqlx::query_scalar!(
        "SELECT resource_id FROM resource_tombstones WHERE kind = ?",
        kind,
    )
    .fetch_all(db)
    .await
    .map(|ids| ids.into_iter().collect())
}

/// The tombstone of `kind`/`resource_id` (`GetResourceTombstone`), `None` when there is none.
///
/// # Errors
///
/// What SQLite answers.
pub async fn get_resource_tombstone(
    db: impl SqliteExecutor<'_>,
    kind: &str,
    resource_id: &str,
) -> Result<Option<ResourceTombstone>, sqlx::Error> {
    sqlx::query_as!(
        ResourceTombstone,
        "SELECT kind, resource_id, version, collected_at FROM resource_tombstones
         WHERE kind = ? AND resource_id = ?",
        kind,
        resource_id,
    )
    .fetch_optional(db)
    .await
}

/// Whether a write for `kind`/`resource_id` must be refused because the resource was tombstoned
/// (`ResourceTombstoneBlocks`). It never clears the tombstone.
///
/// # Errors
///
/// What SQLite answers.
pub async fn resource_tombstone_blocks(
    db: impl SqliteExecutor<'_>,
    kind: &str,
    resource_id: &str,
) -> Result<bool, sqlx::Error> {
    Ok(get_resource_tombstone(db, kind, resource_id)
        .await?
        .is_some())
}

/// A resource whose removal leaves a tombstone (the `kind` Go's `forgetAndTombstone` takes).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum Forgotten {
    /// A row of `networks`.
    Network,
    /// A row of `configs`.
    Config,
    /// A row of `secrets`.
    Secret,
}

impl Forgotten {
    /// The tombstone's `kind`.
    const fn kind(self) -> &'static str {
        match self {
            Self::Network => "network",
            Self::Config => "config",
            Self::Secret => "secret",
        }
    }
}

/// Deletes one resource row and tombstones it, in one transaction (`forgetAndTombstone`). Both
/// halves land together: the tombstone is what keeps a snapshot collected before the removal, and
/// delivered after it, from inserting the resource back (migration 027).
pub(crate) async fn forget_and_tombstone(
    pool: &SqlitePool,
    resource: Forgotten,
    resource_id: &str,
    collected_at: &str,
) -> Result<(), sqlx::Error> {
    let mut tx = pool.begin().await?;
    match resource {
        Forgotten::Network => {
            sqlx::query!("DELETE FROM networks WHERE network_id = ?", resource_id)
                .execute(&mut *tx)
                .await?
        }
        Forgotten::Config => {
            sqlx::query!("DELETE FROM configs WHERE config_id = ?", resource_id)
                .execute(&mut *tx)
                .await?
        }
        Forgotten::Secret => {
            sqlx::query!("DELETE FROM secrets WHERE secret_id = ?", resource_id)
                .execute(&mut *tx)
                .await?
        }
    };
    upsert_resource_tombstone(
        &mut *tx,
        &ResourceTombstone {
            kind: resource.kind().to_owned(),
            resource_id: resource_id.to_owned(),
            // A permanent per-ID block (Swarm never reuses an ID, and a network carries no Swarm
            // version), never a version race.
            version: 0,
            collected_at: collected_at.to_owned(),
        },
    )
    .await?;
    tx.commit().await
}

/// One row a prune deletes, with the values its tombstone records (`pruneCandidate`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Candidate {
    pub(crate) id: String,
    pub(crate) version: i64,
    pub(crate) collected_at: String,
}

/// Tombstones every candidate as `kind`, inside the caller's transaction, after it deleted them
/// (the tombstone half of Go's `deleteAndTombstone`).
pub(crate) async fn tombstone_all(
    conn: &mut SqliteConnection,
    kind: &str,
    candidates: Vec<Candidate>,
) -> Result<(), sqlx::Error> {
    for candidate in candidates {
        upsert_resource_tombstone(
            &mut *conn,
            &ResourceTombstone {
                kind: kind.to_owned(),
                resource_id: candidate.id,
                version: candidate.version,
                collected_at: candidate.collected_at,
            },
        )
        .await?;
    }
    Ok(())
}

/// Lifts the tombstones of `kind` for every ID in `ids`, a `json_each` list, inside the caller's
/// transaction: for a kind whose authoritative list can say an ID exists again after a wrong
/// prune, which only tasks need.
pub(crate) async fn lift_tombstones(
    conn: &mut SqliteConnection,
    kind: &str,
    ids: &str,
) -> Result<(), sqlx::Error> {
    sqlx::query!(
        "DELETE FROM resource_tombstones
         WHERE kind = ? AND resource_id IN (SELECT value FROM json_each(?))",
        kind,
        ids,
    )
    .execute(conn)
    .await?;
    Ok(())
}

/// The candidates' IDs as one `json_each` list.
pub(crate) fn candidate_ids(candidates: &[Candidate]) -> Result<String, sqlx::Error> {
    let ids: Vec<String> = candidates
        .iter()
        .map(|candidate| candidate.id.clone())
        .collect();
    super::id_list(&ids)
}
