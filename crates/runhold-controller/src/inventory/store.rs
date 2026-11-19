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

//! The inventory store (`internal/inventorystore`): one row per record an agent reports, with the
//! per-record guards (tombstones, collection-time ordering, fields a partial reading must not
//! overwrite) and the transactions those guards share with their writes.
//!
//! It holds no session, authority or coverage state. Which records an envelope may apply, in what
//! order, and whether a kind may be pruned are the hub's decisions, made before it calls in here
//! (Go's `UpsertAndPrune` step is the hub's loop over these methods and the repo's prunes); what
//! changed is reported back, so the hub publishes it once the write has committed.

use std::collections::BTreeMap;
use std::sync::Arc;

use clock::Clock;
use runhold_protocol::go_json;
use runhold_protocol::go_text::quote;
use serde::Serialize;
use sqlx::SqlitePool;

use crate::db::stamp;

mod container;
mod node;
mod resource;
mod service;

#[cfg(test)]
mod tests;

pub use container::{
    ContainerFacts, ContainerResult, RunState, container_run_state, container_state,
};
pub use node::NodeResult;
pub use service::{ServiceResult, service_tombstone_blocks};

/// Why a record could not be written: the step and its subject in Go's wording, then the cause.
#[derive(Debug, thiserror::Error)]
#[non_exhaustive]
pub enum StoreError {
    /// A statement or the transaction failed.
    #[error("{context}: {source}")]
    Db {
        /// What was being done, as Go words it (`upsert service "svc-1"`).
        context: String,
        /// What SQLite answered.
        #[source]
        source: sqlx::Error,
    },
    /// A record's field could not be encoded for its column.
    #[error("{context}: {source}")]
    Encode {
        /// What was being encoded (`marshal service labels`).
        context: String,
        /// The encoder's error.
        #[source]
        source: serde_json::Error,
    },
}

impl StoreError {
    /// `context` with the quoted subject Go's `%q` writes: `upsert node "node-1"`.
    fn db(step: &str, subject: &str) -> impl FnOnce(sqlx::Error) -> Self {
        let context = format!("{step} {}", quote(subject));
        move |source| Self::Db { context, source }
    }
}

/// Writes inventory records to the database.
#[derive(Clone)]
pub struct Store {
    pool: SqlitePool,
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for Store {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.debug_struct("Store").finish_non_exhaustive()
    }
}

impl Store {
    /// A store over `pool`, stamping its writes from `clock`.
    #[must_use]
    pub fn new(pool: SqlitePool, clock: Arc<dyn Clock>) -> Self {
        Self { pool, clock }
    }

    /// Now, as Go's `time.Now().UTC().Format(time.RFC3339)` writes it.
    fn now(&self) -> String {
        stamp::rfc3339(self.clock.now())
    }

    /// `reported`, or now when the agent sent none.
    fn collected_at(&self, reported: &str) -> String {
        if reported.is_empty() {
            self.now()
        } else {
            reported.to_owned()
        }
    }
}

/// `value` as Go's `json.Marshal` writes it, failing as `marshal <what>`.
fn marshal<T: Serialize + ?Sized>(value: &T, what: &str) -> Result<String, StoreError> {
    go_json::to_string(value).map_err(|source| StoreError::Encode {
        context: format!("marshal {what}"),
        source,
    })
}

/// A label map as stored: NULL when there are none (`marshalLabels`).
fn labels(
    labels: Option<&BTreeMap<String, String>>,
    kind: &str,
) -> Result<Option<String>, StoreError> {
    match labels {
        Some(map) if !map.is_empty() => marshal(map, &format!("{kind} labels")).map(Some),
        Some(_) | None => Ok(None),
    }
}

/// One of the identity-only reference lists (`marshalRefList`): absent stays NULL, so an agent
/// that does not report the list never erases what another reported; an empty one is `[]`.
fn ref_list<T: Serialize>(refs: Option<&[T]>, what: &str) -> Result<Option<String>, StoreError> {
    refs.map(|refs| marshal(refs, what)).transpose()
}

/// A list stored as a JSON array, NULL when empty (the ports, the repo digests).
fn non_empty_list(items: Option<&[String]>, what: &str) -> Result<Option<String>, StoreError> {
    match items {
        Some(items) if !items.is_empty() => marshal(items, what).map(Some),
        Some(_) | None => Ok(None),
    }
}

/// A text column that is NULL when the agent reported nothing (`sql.NullString{Valid: s != ""}`).
fn text(value: &str) -> Option<String> {
    (!value.is_empty()).then(|| value.to_owned())
}
