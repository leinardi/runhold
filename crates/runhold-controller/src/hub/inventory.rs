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

//! Inventory snapshots and deltas (`inventory.go`): a snapshot checked and fenced by its
//! generation, then applied kind by kind in foreign-key order (`steps`), its coverage recorded
//! and `inventory.updated` published; a delta's removals applied at once.
//!
//! Which cluster-wide records a snapshot may write or prune is the cluster-wide authority's
//! decision ([`super::authority`]).

use std::collections::{BTreeSet, HashMap};
use std::sync::Arc;

use runhold_protocol::go_json::{GoTime, ParseTimeError};
use runhold_protocol::go_text::quote;
use runhold_protocol::wire::{
    Envelope, InventoryDeltaPayload, InventoryKind, InventorySnapshotPayload, PayloadError,
};
use serde_json::value::RawValue;

use super::Hub;
use super::session::Session;
use crate::db::repo::inventory_coverage::{self, InventoryCoverage};
use crate::db::repo::{containers, networks, volumes};
use crate::inventory::store::{Store, StoreError};

mod events;
mod steps;

#[cfg(test)]
pub(crate) mod test_support;
#[cfg(test)]
mod tests;

/// Why an inventory message was not applied; logged by the read loop, never fatal to the session.
#[derive(Debug, thiserror::Error)]
#[non_exhaustive]
pub enum InventoryError {
    /// The snapshot is not the JSON its type needs.
    #[error("unmarshal inventory snapshot: {0}")]
    DecodeSnapshot(#[source] PayloadError),
    /// The delta is not the JSON its type needs.
    #[error("unmarshal inventory delta: {0}")]
    DecodeDelta(#[source] PayloadError),
    /// The snapshot's `collectedAt` is not RFC 3339 (`errInvalidCollectedAt`).
    #[error(
        "inventory snapshot: collectedAt {}: invalid or missing collectedAt: {source}",
        quote(.collected_at)
    )]
    InvalidCollectedAt {
        /// What the agent sent.
        collected_at: String,
        /// Why it does not parse.
        source: ParseTimeError,
    },
    /// A declared kind outside the fixed set (`errUnknownInventoryKind`).
    #[error("inventory snapshot: kind {}: unknown inventory kind", quote(.0))]
    UnknownKind(String),
    /// A declared kind whose prune would read its array, without the array
    /// (`errClusterWideArrayMissing`).
    #[error(
        "inventory snapshot: kind {}, field {}: declared authoritative kind has a missing or null \
         array",
        quote(.kind),
        quote(.field)
    )]
    ArrayMissing {
        /// The kind.
        kind: String,
        /// Its payload field.
        field: &'static str,
    },
    /// The payload could not be read again as an object for the presence check.
    #[error("inventory snapshot: re-parse for presence check: {0}")]
    Reparse(#[source] serde_json::Error),
    /// A record could not be written.
    #[error(transparent)]
    Store(#[from] StoreError),
    /// A read, a prune or a removal failed: Go's wrapping text, then SQLite's.
    #[error("{context}: {source}")]
    Db {
        /// What was being done (`prune containers`, `remove container "c1"`).
        context: String,
        /// What SQLite answered.
        #[source]
        source: sqlx::Error,
    },
}

impl InventoryError {
    /// A database error under Go's wrapping `context`.
    pub(crate) fn db(context: impl Into<String>) -> impl FnOnce(sqlx::Error) -> Self {
        let context = context.into();
        move |source| Self::Db { context, source }
    }
}

/// The kinds whose prune reads their array as a keep list, and that array's payload field
/// (`clusterWideArrayKeys`). Networks are here for their swarm-scoped half: a confirmed leader's
/// list prunes and tombstones every swarm-scoped network it omits; tasks for the unfinished ones
/// its task list omits. Checked in this order, where Go's map order picked the kind a doubly
/// malformed snapshot names.
const CLUSTER_WIDE_ARRAY_KEYS: [(InventoryKind, &str); 5] = [
    (InventoryKind::Service, "services"),
    (InventoryKind::Config, "configs"),
    (InventoryKind::Secret, "secrets"),
    (InventoryKind::Network, "networks"),
    (InventoryKind::Task, "tasks"),
];

/// A snapshot that passed its checks: the payload, the kinds it declares, and whether it carried
/// a completeness map at all.
pub(super) struct Snapshot {
    pub(super) payload: InventorySnapshotPayload,
    kinds: BTreeSet<InventoryKind>,
    /// Go's non-nil `Completeness`: the field was present and not `null`, even when empty.
    completeness_sent: bool,
}

impl Snapshot {
    /// Whether the snapshot declares `kind` (`kinds[kind]`).
    pub(super) fn declares(&self, kind: &InventoryKind) -> bool {
        self.kinds.contains(kind)
    }

    /// Whether the agent's own collection of `kind` succeeded (`kindComplete`): a missing entry
    /// in a map the agent did send is incomplete; only an agent that sent no map at all, one
    /// predating the field, is trusted as complete. The prune gates and the recorded coverage
    /// read this one answer.
    pub(super) fn complete(&self, kind: &InventoryKind) -> bool {
        if !self.completeness_sent {
            return true;
        }
        self.payload
            .completeness
            .get(kind)
            .copied()
            .unwrap_or(false)
    }

    /// Whether the snapshot's list of `kind` may prune what it omits: declared and complete.
    pub(super) fn prunes(&self, kind: &InventoryKind) -> bool {
        self.declares(kind) && self.complete(kind)
    }
}

/// The payload's top-level fields as raw JSON (`map[string]json.RawMessage`).
fn raw_fields(raw: &str) -> Result<HashMap<String, Box<RawValue>>, serde_json::Error> {
    serde_json::from_str(raw)
}

/// Whether the raw payload carries a non-null `completeness`: a decoded empty map cannot tell
/// `{}` (every kind incomplete) from an absent field (every kind complete).
fn completeness_sent(payload: &InventorySnapshotPayload, raw: &str) -> bool {
    if !payload.completeness.is_empty() {
        return true;
    }
    raw_fields(raw)
        .ok()
        .and_then(|fields| {
            fields
                .get("completeness")
                .map(|value| value.get() != "null")
        })
        .unwrap_or(false)
}

/// Refuses a snapshot that declares a kind from [`CLUSTER_WIDE_ARRAY_KEYS`] without that kind's
/// array (`validateClusterWideArraysPresent`). A decoded absent array and an explicit `null` are
/// both "none", and "none" applied as a keep list would prune and tombstone every row of the
/// kind. A real agent always sends the array, even empty, for a kind it declares.
fn validate_cluster_wide_arrays_present(
    raw: &str,
    kinds: &BTreeSet<InventoryKind>,
) -> Result<(), InventoryError> {
    if !CLUSTER_WIDE_ARRAY_KEYS
        .iter()
        .any(|(kind, _)| kinds.contains(kind))
    {
        return Ok(());
    }
    let fields = raw_fields(raw).map_err(InventoryError::Reparse)?;
    for (kind, field) in &CLUSTER_WIDE_ARRAY_KEYS {
        if !kinds.contains(kind) {
            continue;
        }
        if fields.get(*field).is_none_or(|value| value.get() == "null") {
            return Err(InventoryError::ArrayMissing {
                kind: kind.as_str().to_owned(),
                field,
            });
        }
    }
    Ok(())
}

impl Hub {
    /// The inventory store over the hub's database and clock.
    pub(super) fn store(&self) -> Store {
        Store::new(self.db().clone(), Arc::clone(&self.inner.clock))
    }

    /// Applies an `inventory.snapshot` (`handleInventorySnapshot`). Callers hold the agent's
    /// write lock.
    ///
    /// Generations are compared within this one session only (a reconnect starts again at none).
    /// A non-increasing generation is a same-session rollback and the whole snapshot is dropped.
    /// Generation 0 is exempt only while the session has never sent a positive one, so an older
    /// agent that never fills the field stays exempt; a negative one is never legitimate.
    ///
    /// # Errors
    ///
    /// [`InventoryError`] for a malformed snapshot, refused before anything is written, or for a
    /// write that failed, which stops the snapshot at that step.
    pub(crate) async fn handle_inventory_snapshot(
        &self,
        session: &Arc<Session>,
        envelope: &Envelope,
    ) -> Result<(), InventoryError> {
        let payload: InventorySnapshotPayload =
            envelope.payload().map_err(InventoryError::DecodeSnapshot)?;
        let raw = envelope.payload.as_deref().map_or("null", RawValue::get);
        if let Err(source) = GoTime::parse_rfc3339(&payload.collected_at) {
            return Err(InventoryError::InvalidCollectedAt {
                collected_at: payload.collected_at,
                source,
            });
        }
        let agent_id = session.agent_id();
        let last_generation = session.state().last_generation;
        if payload.generation < 0 {
            tracing::warn!(
                agent_id,
                generation = payload.generation,
                "inventory snapshot: negative generation, rejecting"
            );
            return Ok(());
        }
        if (last_generation > 0 || payload.generation > 0) && payload.generation <= last_generation
        {
            tracing::warn!(
                agent_id,
                generation = payload.generation,
                last_generation,
                "inventory snapshot: non-increasing generation, ignoring"
            );
            return Ok(());
        }
        let mut kinds = BTreeSet::new();
        // No CHECK bounds inventory_coverage.kind: an unknown kind would let an agent grow that
        // table without bound, so the whole snapshot is refused.
        for kind in payload.kinds.iter().flatten() {
            if !kind.valid() {
                return Err(InventoryError::UnknownKind(kind.as_str().to_owned()));
            }
            kinds.insert(kind.clone());
        }
        validate_cluster_wide_arrays_present(raw, &kinds)?;
        if payload.generation > 0 {
            session.state().last_generation = payload.generation;
        }
        let snapshot = Snapshot {
            completeness_sent: completeness_sent(&payload, raw),
            payload,
            kinds,
        };
        self.apply_snapshot_steps(session, &snapshot).await?;
        self.record_inventory_coverage(session, &snapshot).await;
        self.publish_inventory_updated();
        Ok(())
    }

    /// Records, per declared kind, that the session's agent reported it at this generation
    /// (`recordInventoryCoverage`): the raw claim, whether or not it was authoritative. A failure
    /// is logged and the rest go on, since the inventory the steps applied must stand.
    async fn record_inventory_coverage(&self, session: &Session, snapshot: &Snapshot) {
        for kind in &snapshot.kinds {
            let coverage = InventoryCoverage {
                agent_id: session.agent_id().to_owned(),
                kind: kind.as_str().to_owned(),
                session_id: session.session_id().to_owned(),
                generation: snapshot.payload.generation,
                complete: snapshot.complete(kind),
                collected_at: snapshot.payload.collected_at.clone(),
            };
            if let Err(error) =
                inventory_coverage::upsert_inventory_coverage(self.db(), &coverage).await
            {
                tracing::warn!(
                    agent_id = session.agent_id(),
                    kind = kind.as_str(),
                    err = %error,
                    "record inventory coverage failed"
                );
            }
        }
    }

    /// Applies an `inventory.delta` (`handleInventoryDelta`): agents send removals only. A
    /// container goes with its `status_changed`; a network only when it is this agent's and not
    /// swarm-scoped (a swarm network's destroy on one node means its last task left that node; it
    /// leaves through the confirmed leader's prune); a volume only this agent's. A service is never
    /// removed here: it is cluster-wide and leaves only through the version and tombstone guarded
    /// prune, or a delayed snapshot could insert it back.
    ///
    /// # Errors
    ///
    /// [`InventoryError`] for a malformed delta or a removal that failed, which stops the rest.
    pub(crate) async fn handle_inventory_delta(
        &self,
        session: &Arc<Session>,
        envelope: &Envelope,
    ) -> Result<(), InventoryError> {
        let payload: InventoryDeltaPayload =
            envelope.payload().map_err(InventoryError::DecodeDelta)?;
        let removals = payload.remove.unwrap_or_default();
        let agent_id = session.agent_id();
        for item in &removals {
            let removed = match &item.kind {
                InventoryKind::Container => {
                    let removed = containers::delete_container_by_id(self.db(), &item.id).await;
                    if removed.is_ok() {
                        self.publish_container_status_changed(&item.id, "removed", "");
                    }
                    removed
                }
                InventoryKind::Network => {
                    networks::delete_local_network(self.db(), &item.id, agent_id).await
                }
                InventoryKind::Volume => {
                    volumes::delete_volume_by_name_and_agent(self.db(), &item.id, agent_id).await
                }
                InventoryKind::Service
                | InventoryKind::Node
                | InventoryKind::Task
                | InventoryKind::Config
                | InventoryKind::Secret
                | InventoryKind::Unknown(_) => Ok(()),
            };
            removed.map_err(InventoryError::db(format!(
                "remove {} {}",
                item.kind.as_str(),
                quote(&item.id)
            )))?;
        }
        if !removals.is_empty() {
            self.publish_inventory_updated();
        }
        Ok(())
    }
}
