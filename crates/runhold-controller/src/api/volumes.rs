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
 */
//! The `/api/volumes` reads, the inspect and the removal (`api/volumes`).

#[cfg(test)]
mod tests;

use http::StatusCode;
use runhold_protocol::removal;
use runhold_protocol::wire::ActionType;
use serde::Serialize;
use sqlx::SqlitePool;

use super::common::inspect::Reader;
use super::common::removal::{Forget, Removal, Remover};
use super::common::{self, Mutation, RawJson, Response};
use crate::audit::{Auditor, TargetType};
use crate::db::repo::volumes::{self, Volume};
use crate::dispatcher::{CallOptions, Options};
use crate::inventory::consumers::{Projection, Projector};
use crate::inventory::consumers::{VolumeKey, VolumeVerdict};
use crate::inventory::protect_override::Target;
use crate::projections::consumer_view::{self, Fields};

/// The inspect's and the removal's agent parameter, the spec's spelling only (`queryAgentID`):
/// there is no legacy caller of an endpoint that did not exist before.
const QUERY_AGENT_ID: &str = "agentId";

/// The removal's refusal without `agentId`.
const AGENT_ID_REQUIRED: &str =
    "agentId is required: a volume name identifies a volume only together with its node";

/// What joins a volume's agent and name into its audited identity (`volumeTargetSeparator`): a
/// colon, not a slash, since the quarantine acknowledgement's `{targetId}` is one path segment.
const VOLUME_TARGET_SEPARATOR: &str = ":";

/// One volume (`volumeJSON`). The driver options are never served: a CIFS or NFS volume carries
/// its mount credentials in them, and every viewer can list volumes.
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct VolumeJson<'row> {
    #[serde(flatten)]
    fields: Fields,
    volume_name: &'row str,
    agent_id: Option<&'row str>,
    driver: &'row str,
    scope: &'row str,
    mount_point: Option<&'row str>,
    labels: Option<RawJson<'row>>,
    collected_at: &'row str,
    last_seen_used_at: Option<String>,
    protected: bool,
    reclaim_candidate: bool,
}

/// The `/api/volumes` handlers (`volumes.Handler`).
#[derive(Debug, Clone)]
pub struct Handler {
    db: SqlitePool,
    projector: Projector,
    reader: Reader,
    /// The protect override's auditor; `None` refuses every override.
    auditor: Option<Auditor>,
}

impl Handler {
    /// The handlers over `db`, the consumer answers from `projector`, the inspect read through
    /// `reader` (`New`).
    #[must_use]
    pub const fn new(db: SqlitePool, projector: Projector, reader: Reader) -> Self {
        Self {
            db,
            projector,
            reader,
            auditor: None,
        }
    }

    /// The handlers recording protect overrides with `auditor`.
    #[must_use]
    pub fn with_auditor(mut self, auditor: Auditor) -> Self {
        self.auditor = Some(auditor);
        self
    }

    /// `GET /api/volumes`: one page, filtered by agent (`List`).
    pub async fn list(&self, query: Option<&str>) -> Response {
        let agent_id = common::agent_id_param(query);
        let rows = if agent_id.is_empty() {
            volumes::list_volumes(&self.db).await
        } else {
            volumes::list_volumes_by_agent(&self.db, &agent_id).await
        };
        let rows = match rows {
            Ok(rows) => rows,
            Err(error) => return common::internal("list volumes", &error),
        };
        let projection = match self.projector.project().await {
            Ok(projection) => projection,
            Err(error) => return common::internal("project volume consumers", &error),
        };
        common::respond_page(query, "encode volumes list", &rows, |row| {
            volume_json(row, &projection)
        })
    }

    /// `GET /api/volumes/{name}`, the agent from the query (`Get`). A volume's identity is its
    /// name and its agent; without an agent the lookup matches nothing, as Go's binds the empty
    /// agent as NULL.
    pub async fn get(&self, volume_name: &str, query: Option<&str>) -> Response {
        let agent_id = common::agent_id_param(query);
        let row =
            match volumes::get_volume_by_name_and_agent(&self.db, volume_name, &agent_id).await {
                Ok(Some(row)) => row,
                Ok(None) => return common::not_found(),
                Err(error) => return common::internal("get volume", &error),
            };
        let projection = match self.projector.project().await {
            Ok(projection) => projection,
            Err(error) => return common::internal("project volume consumers", &error),
        };
        common::json("encode volume", &volume_json(&row, &projection))
    }

    /// `GET /api/volumes/{name}/inspect` (`Inspect`): the daemon's own document, redacted, read
    /// through the unaudited path, so it takes no lease and records nothing.
    ///
    /// `agentId` is required, as it is for a removal and for the same reason: a volume name
    /// identifies a volume only together with its node, and inspecting whichever row matched
    /// first would describe another machine's data under this one's name.
    pub async fn inspect(&self, volume_name: &str, query: Option<&str>) -> Response {
        let agent_id = common::query_value(query, QUERY_AGENT_ID).unwrap_or_default();
        if agent_id.is_empty() {
            return common::error(
                StatusCode::BAD_REQUEST,
                "agent_id_required",
                AGENT_ID_REQUIRED,
            );
        }
        let row =
            match volumes::get_volume_by_name_and_agent(&self.db, volume_name, &agent_id).await {
                Ok(Some(row)) => row,
                Ok(None) => return common::not_found(),
                Err(error) => return common::internal("get volume", &error),
            };
        let target = match self
            .reader
            .router
            .volume(row.agent_id.as_deref().unwrap_or_default())
        {
            Ok(target) => target,
            Err(refused) => return common::route_error(&refused),
        };
        let options = CallOptions {
            agent_id: target,
            action: ActionType::InspectVolume,
            // The bare name: the node is which agent is asked. The node-qualified identity a
            // removal uses exists only for its lease and audit row, and a read has neither.
            target_id: row.volume_name,
            ..CallOptions::default()
        };
        common::inspect::write(&self.reader.dispatcher, &options).await
    }

    /// `DELETE /api/volumes/{name}` (`Remove`): `agentId` is required, since a volume name
    /// identifies a volume only together with its node, and the same name routinely holds
    /// different data on several nodes; guessing would destroy the wrong machine's data.
    pub async fn remove(
        &self,
        mutation: Mutation<'_>,
        volume_name: &str,
        query: Option<&str>,
    ) -> Response {
        let agent_id = common::query_value(query, QUERY_AGENT_ID).unwrap_or_default();
        if agent_id.is_empty() {
            return common::error(
                StatusCode::BAD_REQUEST,
                "agent_id_required",
                AGENT_ID_REQUIRED,
            );
        }
        let row =
            match volumes::get_volume_by_name_and_agent(&self.db, volume_name, &agent_id).await {
                Ok(Some(row)) => row,
                Ok(None) => return common::not_found(),
                Err(error) => return common::internal("get volume", &error),
            };
        let projection = match self.projector.project().await {
            Ok(projection) => projection,
            Err(error) => return common::internal("project volume consumers", &error),
        };
        let verdict = volume_verdict(&projection, &row);
        let owner = row.agent_id.clone().unwrap_or_default();
        // The leased and audited identity is node-qualified: the lease and the quarantine are
        // keyed on it, and two nodes' volumes called "data" must not be one target.
        let target_id = volume_target_id(&owner, &row.volume_name);
        let node_id = common::removal::node_id_for_agent(&self.db, &owner).await;
        let mut protect_override = None;
        if verdict.protected {
            if !mutation.overrides() {
                return common::removal::protected("volume");
            }
            protect_override = Some(Target {
                target_type: TargetType::Volume,
                id: target_id.clone(),
                name: row.volume_name.clone(),
                node_id: node_id.clone(),
            });
        }
        let fields =
            consumer_view::from(&verdict.verdict, &removal::volume(&row.driver, &row.scope));
        if let Some(refused) = common::removal::gate_safety(&fields) {
            return refused;
        }
        // Volumes are node-qualified, so there is no scope decision: the removal runs on the
        // owning agent the caller named.
        let target = match self.reader.router.volume(&owner) {
            Ok(target) => target,
            Err(refused) => return common::route_error(&refused),
        };
        let options = Options {
            // The agent is asked for the bare name.
            wire_target_id: row.volume_name.clone(),
            target_name: row.volume_name.clone(),
            node_id,
            prev_state: common::removal::prev_state(&PrevState {
                agent_id: &owner,
                driver: &row.driver,
                mount_point: row.mountpoint.as_deref().unwrap_or_default(),
                scope: &row.scope,
                volume_name: &row.volume_name,
            }),
            ..Options::new(
                &target,
                ActionType::VolumeRemove,
                TargetType::Volume,
                &target_id,
            )
        };
        let forget = Forget::Volume {
            volume_name: row.volume_name,
            agent_id: owner,
        };
        let remover = Remover {
            dispatcher: self.reader.dispatcher.clone(),
            db: self.db.clone(),
            auditor: self.auditor.clone(),
        };
        remover
            .run(
                mutation.identity,
                Removal::resource(options, protect_override, forget),
            )
            .await
    }
}

/// One volume's answer by its identity (`volumeVerdict`), unknown when none was computed.
fn volume_verdict(projection: &Projection, row: &Volume) -> VolumeVerdict {
    let key = VolumeKey {
        volume_name: row.volume_name.clone(),
        agent_id: row.agent_id.clone().unwrap_or_default(),
    };
    projection
        .volumes
        .get(&key)
        .cloned()
        .unwrap_or_else(|| VolumeVerdict {
            verdict: consumer_view::missing_verdict(),
            last_seen_used_at: String::new(),
            protected: false,
            reclaim_candidate: false,
        })
}

/// `volumeToJSON`.
fn volume_json<'row>(row: &'row Volume, projection: &Projection) -> VolumeJson<'row> {
    let verdict = volume_verdict(projection, row);
    let removal = removal::volume(&row.driver, &row.scope);
    VolumeJson {
        fields: consumer_view::from(&verdict.verdict, &removal),
        volume_name: &row.volume_name,
        agent_id: row.agent_id.as_deref(),
        driver: &row.driver,
        scope: &row.scope,
        mount_point: row.mountpoint.as_deref(),
        labels: row.labels.as_deref().map(RawJson),
        collected_at: &row.collected_at,
        last_seen_used_at: (!verdict.last_seen_used_at.is_empty())
            .then_some(verdict.last_seen_used_at),
        protected: verdict.protected,
        reclaim_candidate: verdict.reclaim_candidate,
    }
}

/// A volume's node-qualified identity (`volumeTargetID`).
fn volume_target_id(agent_id: &str, volume_name: &str) -> String {
    format!("{agent_id}{VOLUME_TARGET_SEPARATOR}{volume_name}")
}

/// The fields of a volume its audit row records (`buildPrevState`). Go marshals a map, so the
/// keys are sorted.
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct PrevState<'row> {
    agent_id: &'row str,
    driver: &'row str,
    mount_point: &'row str,
    scope: &'row str,
    volume_name: &'row str,
}
