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

//! Swarm services (`service.go`): the tombstone check, the previous state, the upsert and the
//! transition row, in one transaction.

use runhold_protocol::wire::ServiceRecord;
use sqlx::SqliteConnection;

use super::{Store, StoreError, labels, non_empty_list, ref_list, text};
use crate::db::repo::resource_tombstones;
use crate::db::repo::service_update_transitions::{self, InsertServiceUpdateTransition};
use crate::db::repo::services::{self, UpsertService};

/// Swarm's `UpdateStatus.State` values that make a service notable when first seen.
const UPDATE_STATE_PAUSED: &str = "paused";
const UPDATE_STATE_UPDATING: &str = "updating";
const UPDATE_STATE_ROLLBACK_PREFIX: &str = "rollback_";

/// What [`Store::upsert_service`] changed, for the caller to publish once it committed
/// (`ServiceResult`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ServiceResult {
    /// A transition row was recorded: the update state genuinely changed.
    pub transitioned: bool,
    /// The update state stored before this write; empty for a new service.
    pub previous_update_state: String,
}

/// The mode in the API's spelling (`canonicalServiceMode`): an older agent reports
/// `replicated_job`, and every reader compares against `replicated-job`.
fn canonical_service_mode(mode: &str) -> String {
    mode.replace("_job", "-job")
}

impl Store {
    /// Writes a cluster-wide service record reported by `agent_id` (`UpsertService`).
    ///
    /// Every manager reports the same services, so the read-modify-write runs in one transaction:
    /// the database's single connection then holds every other agent's snapshot until it commits,
    /// and the result is returned only once it has, so nothing is published off a write a
    /// rollback undid.
    ///
    /// # Errors
    ///
    /// [`StoreError`] when a field cannot be encoded or a statement fails; nothing is written.
    pub async fn upsert_service(
        &self,
        agent_id: &str,
        record: &ServiceRecord,
    ) -> Result<ServiceResult, StoreError> {
        let labels = labels(record.labels.as_ref(), "service")?;
        let ports = non_empty_list(record.ports.as_deref(), "service ports")?;
        let network_refs = ref_list(record.network_refs.as_deref(), "service network refs")?;
        let config_refs = ref_list(record.config_refs.as_deref(), "service config refs")?;
        let secret_refs = ref_list(record.secret_refs.as_deref(), "service secret refs")?;
        let collected_at = self.collected_at(&record.collected_at);
        let id = record.service_id.as_str();

        let mut tx = self
            .pool
            .begin()
            .await
            .map_err(StoreError::db("begin service upsert transaction", id))?;
        if service_tombstone_blocks(&mut tx, id).await? {
            tx.commit()
                .await
                .map_err(StoreError::db("commit tombstoned service upsert", id))?;
            return Ok(ServiceResult::default());
        }
        let previous = services::get_service_by_id(&mut *tx, id)
            .await
            .map_err(StoreError::db("get service", id))?;
        let found = previous.is_some();
        let previous_update_state = previous
            .and_then(|service| service.update_state)
            .unwrap_or_default();

        let row = UpsertService {
            service_id: record.service_id.clone(),
            agent_id: Some(agent_id.to_owned()),
            name: record.name.clone(),
            mode: canonical_service_mode(&record.mode),
            replicas_desired: Some(record.replicas_desired),
            replicas_running: Some(record.replicas_running),
            completed_tasks: Some(record.completed_tasks),
            image_ref: record.image_ref.clone(),
            image_digest: text(&record.image_digest),
            declared_image_ref: text(&record.declared_image_ref),
            stack: text(&record.stack),
            ports,
            labels,
            spec_json: None,
            collected_at,
            created_at: text(&record.created_at),
            version: record.version,
            update_state: text(&record.update_state),
            update_msg: text(&record.update_message),
            update_started_at: text(&record.update_started_at),
            update_completed_at: text(&record.update_completed_at),
            previous_image: text(&record.previous_image_ref),
            network_refs_json: network_refs,
            config_refs_json: config_refs,
            secret_refs_json: secret_refs,
        };
        let written = services::upsert_service_rows(&mut *tx, &row)
            .await
            .map_err(StoreError::db("upsert service", id))?;
        if written == 0 {
            // A stale snapshot another manager's fresher write already superseded: commit the
            // no-op and report nothing, since its state is no transition.
            tx.commit()
                .await
                .map_err(StoreError::db("commit stale service upsert", id))?;
            return Ok(ServiceResult::default());
        }
        let transitioned = self
            .record_update_transition(&mut tx, record, &previous_update_state, found)
            .await?;
        tx.commit()
            .await
            .map_err(StoreError::db("commit service upsert", id))?;
        Ok(ServiceResult {
            transitioned,
            previous_update_state,
        })
    }

    /// Records a transition row when the update state genuinely changed
    /// (`recordServiceUpdateTransition`): every change of a known service, and a service first
    /// seen already updating, paused or rolling back, which would otherwise never get its
    /// "update started" milestone.
    async fn record_update_transition(
        &self,
        conn: &mut SqliteConnection,
        record: &ServiceRecord,
        previous_update_state: &str,
        found: bool,
    ) -> Result<bool, StoreError> {
        let state = record.update_state.as_str();
        let notable_first_seen = !found
            && (state == UPDATE_STATE_PAUSED
                || state == UPDATE_STATE_UPDATING
                || state.starts_with(UPDATE_STATE_ROLLBACK_PREFIX));
        if previous_update_state == state || (!found && !notable_first_seen) {
            return Ok(false);
        }
        service_update_transitions::insert_service_update_transition(
            conn,
            &InsertServiceUpdateTransition {
                service_id: record.service_id.clone(),
                state: state.to_owned(),
                previous_state: previous_update_state.to_owned(),
                message: record.update_message.clone(),
                occurred_at: self.clock.now(),
            },
        )
        .await
        .map_err(StoreError::db(
            "insert service update transition",
            &record.service_id,
        ))?;
        Ok(true)
    }
}

/// Whether a write for `service_id` must be refused because the service was tombstoned
/// (`ServiceTombstoneBlocks`). It must run in the transaction of the write it gates.
///
/// # Errors
///
/// [`StoreError`] when the read fails.
pub async fn service_tombstone_blocks(
    conn: &mut SqliteConnection,
    service_id: &str,
) -> Result<bool, StoreError> {
    resource_tombstones::resource_tombstone_blocks(conn, "service", service_id)
        .await
        .map_err(StoreError::db("check service tombstone", service_id))
}
