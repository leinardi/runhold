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
//! The `/api/networks` reads (`api/networks`). Inspect and removal arrive with their phases.

#[cfg(test)]
mod tests;

use runhold_protocol::removal;
use serde::Serialize;
use sqlx::SqlitePool;

use super::common::{self, RawJson, Response};
use crate::db::repo::networks::{self, Network};
use crate::inventory::consumers::{Projection, Projector};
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
}

impl Handler {
    /// The handlers over `db`, the consumer answers from `projector` (`New`).
    #[must_use]
    pub const fn new(db: SqlitePool, projector: Projector) -> Self {
        Self { db, projector }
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
