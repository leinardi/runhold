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
//! The `/api/networks` reads, the inspect and the removal (`api/networks`).

#[cfg(test)]
mod tests;

use runhold_protocol::wire::ActionType;
use runhold_protocol::{labels, removal};
use serde::Serialize;
use sqlx::SqlitePool;

use super::common::inspect::Reader;
use super::common::removal::{Forget, Removal, Remover};
use super::common::{self, Mutation, RawJson, Response};
use crate::audit::{Auditor, TargetType};
use crate::db::repo::networks::{self, Network};
use crate::dispatcher::{CallOptions, Options};
use crate::inventory::consumers::{Projection, Projector};
use crate::inventory::protect_override::Target;
use crate::projections::consumer_view::{self, Fields};

/// One network (`networkJSON`): the consumer block first, as Go embeds it.
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct NetworkJson<'row> {
    #[serde(flatten)]
    fields: Fields,
    network_id: &'row str,
    agent_id: Option<&'row str>,
    name: &'row str,
    driver: &'row str,
    scope: &'row str,
    ipam: Option<RawJson<'row>>,
    labels: Option<RawJson<'row>>,
    internal: bool,
    attachable: bool,
    ingress: bool,
    collected_at: &'row str,
}

/// The `/api/networks` handlers (`networks.Handler`).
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

    /// `GET /api/networks`: one page, filtered by agent (`List`). The projection is read per
    /// request: a cached "safe" is the one answer this must never give stale.
    pub async fn list(&self, query: Option<&str>) -> Response {
        let agent_id = common::agent_id_param(query);
        let rows = if agent_id.is_empty() {
            networks::list_networks(&self.db).await
        } else {
            networks::list_networks_by_agent(&self.db, &agent_id).await
        };
        let rows = match rows {
            Ok(rows) => rows,
            Err(error) => return common::internal("list networks", &error),
        };
        let projection = match self.projector.project().await {
            Ok(projection) => projection,
            Err(error) => return common::internal("project network consumers", &error),
        };
        common::respond_page(query, "encode networks list", &rows, |row| {
            network_json(row, consumer_fields(&projection, row))
        })
    }

    /// `GET /api/networks/{id}` (`Get`).
    pub async fn get(&self, network_id: &str) -> Response {
        let row = match networks::get_network_by_id(&self.db, network_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get network", &error),
        };
        let projection = match self.projector.project().await {
            Ok(projection) => projection,
            Err(error) => return common::internal("project network consumers", &error),
        };
        common::json(
            "encode network",
            &network_json(&row, consumer_fields(&projection, &row)),
        )
    }

    /// `GET /api/networks/{id}/inspect` (`Inspect`): the daemon's own document, redacted, read
    /// through the unaudited path, so it takes no lease and records nothing.
    ///
    /// Routed by scope, as a removal is: every node of a Swarm reports the same overlay network,
    /// so the row's agent names whoever collected it last, and a worker would answer with its
    /// local view of an object the managers own. A swarm-scoped network goes to the leader
    /// claimant without waiting for the claim to be confirmed: the worst a stale claim does to a
    /// read is an error from that node.
    pub async fn inspect(&self, network_id: &str) -> Response {
        let row = match networks::get_network_by_id(&self.db, network_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get network", &error),
        };
        let agent_id = match self
            .reader
            .router
            .network_reader(&row.scope, row.agent_id.as_deref().unwrap_or_default())
        {
            Ok(agent_id) => agent_id,
            Err(refused) => return common::route_error(&refused),
        };
        let options = CallOptions {
            agent_id,
            action: ActionType::InspectNetwork,
            target_id: row.network_id,
            ..CallOptions::default()
        };
        common::inspect::write(&self.reader.dispatcher, &options).await
    }
    /// `DELETE /api/networks/{id}` (`Remove`): admin-gated at the router, and everything the
    /// client was told about removability re-checked here against a projection read in this
    /// request, since the page the operator acted on may be minutes old.
    pub async fn remove(&self, mutation: Mutation<'_>, network_id: &str) -> Response {
        let row = match networks::get_network_by_id(&self.db, network_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get network", &error),
        };
        let projection = match self.projector.project().await {
            Ok(projection) => projection,
            Err(error) => return common::internal("project network consumers", &error),
        };
        let node_id = self.network_node_id(&row).await;
        // runhold.prune.protect blocks a removal an admin may override, and the override must
        // leave its event behind; it is recorded only once every gate has passed.
        let mut protect_override = None;
        if labels::is_protected_null_json(row.labels.as_deref()) {
            if !mutation.overrides() {
                return common::removal::protected("network");
            }
            protect_override = Some(Target {
                target_type: TargetType::Network,
                id: row.network_id.clone(),
                name: row.name.clone(),
                node_id: node_id.clone(),
            });
        }
        if let Some(refused) = common::removal::gate_safety(&consumer_fields(&projection, &row)) {
            return refused;
        }
        // Routed by scope, not by the row's agent: every node of a Swarm reports the same overlay
        // network, so that column names whoever collected last, routinely a worker.
        let agent_id = match self
            .reader
            .router
            .network(&row.scope, row.agent_id.as_deref().unwrap_or_default())
        {
            Ok(agent_id) => agent_id,
            Err(refused) => return common::route_error(&refused),
        };
        let options = Options {
            target_name: row.name.clone(),
            node_id,
            prev_state: common::removal::prev_state(&PrevState {
                attachable: row.attachable,
                driver: &row.driver,
                internal: row.internal,
                name: &row.name,
                scope: &row.scope,
            }),
            ..Options::new(
                &agent_id,
                ActionType::NetworkRemove,
                TargetType::Network,
                &row.network_id,
            )
        };
        let forget = Forget::Network {
            network_id: row.network_id,
            collected_at: row.collected_at,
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

    /// The node a network's removal is recorded under (`networkNodeID`): a local network's
    /// owner's, and none for a Swarm-scoped one, which exists on the whole cluster.
    async fn network_node_id(&self, row: &Network) -> String {
        if row.scope != removal::SCOPE_LOCAL {
            return String::new();
        }
        common::removal::node_id_for_agent(&self.db, row.agent_id.as_deref().unwrap_or_default())
            .await
    }
}

/// One network's consumer and removal block (`consumerFields`).
fn consumer_fields(projection: &Projection, row: &Network) -> Fields {
    let removal = removal::network(&row.name, &row.driver, &row.scope, row.ingress);
    projection.networks.get(&row.network_id).map_or_else(
        || consumer_view::missing(&removal),
        |verdict| consumer_view::from(verdict, &removal),
    )
}

/// `networkToJSON`.
fn network_json(row: &Network, fields: Fields) -> NetworkJson<'_> {
    NetworkJson {
        fields,
        network_id: &row.network_id,
        agent_id: row.agent_id.as_deref(),
        name: &row.name,
        driver: &row.driver,
        scope: &row.scope,
        ipam: row.ipam_json.as_deref().map(RawJson),
        labels: row.labels.as_deref().map(RawJson),
        internal: row.internal,
        attachable: row.attachable,
        ingress: row.ingress,
        collected_at: &row.collected_at,
    }
}

/// The fields of a network its audit row records (`buildPrevState`). Go marshals a map, so the
/// keys are sorted.
#[derive(Serialize)]
struct PrevState<'row> {
    attachable: bool,
    driver: &'row str,
    internal: bool,
    name: &'row str,
    scope: &'row str,
}
