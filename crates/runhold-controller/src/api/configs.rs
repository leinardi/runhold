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
//! The `/api/configs` reads (`api/configs`): metadata only, never the config's payload.
//! Inspect and removal arrive with their phases.

#[cfg(test)]
mod tests;

use runhold_protocol::removal;
use serde::Serialize;
use sqlx::SqlitePool;

use super::common::{self, RawJson, Response};
use crate::db::repo::configs::{self, Config};
use crate::inventory::consumers::{Projection, Projector};
use crate::projections::consumer_view::{self, Fields};

/// One config (`configJSON`).
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct ConfigJson<'row> {
    #[serde(flatten)]
    fields: Fields,
    config_id: &'row str,
    agent_id: Option<&'row str>,
    name: &'row str,
    labels: Option<RawJson<'row>>,
    created_at: Option<&'row str>,
    updated_at: Option<&'row str>,
    collected_at: &'row str,
}

/// The `/api/configs` handlers (`configs.Handler`). A config's consumers are the services
/// declaring it, complete by construction: config objects are Swarm-only.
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

    /// `GET /api/configs`: one page, filtered by agent (`List`).
    pub async fn list(&self, query: Option<&str>) -> Response {
        let agent_id = common::agent_id_param(query);
        let rows = if agent_id.is_empty() {
            configs::list_configs(&self.db).await
        } else {
            configs::list_configs_by_agent(&self.db, &agent_id).await
        };
        let rows = match rows {
            Ok(rows) => rows,
            Err(error) => return common::internal("list configs", &error),
        };
        let projection = match self.projector.project().await {
            Ok(projection) => projection,
            Err(error) => return common::internal("project config consumers", &error),
        };
        common::respond_page(query, "encode configs list", &rows, |row| {
            config_json(row, consumer_fields(&projection, &row.config_id))
        })
    }

    /// `GET /api/configs/{id}` (`Get`).
    pub async fn get(&self, config_id: &str) -> Response {
        let row = match configs::get_config_by_id(&self.db, config_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get config", &error),
        };
        let projection = match self.projector.project().await {
            Ok(projection) => projection,
            Err(error) => return common::internal("project config consumers", &error),
        };
        common::json(
            "encode config",
            &config_json(&row, consumer_fields(&projection, &row.config_id)),
        )
    }
}

/// One config's consumer and removal block (`consumerFields`).
fn consumer_fields(projection: &Projection, config_id: &str) -> Fields {
    let removal = removal::swarm_object();
    projection.configs.get(config_id).map_or_else(
        || consumer_view::missing(&removal),
        |verdict| consumer_view::from(verdict, &removal),
    )
}

/// `configToJSON`.
fn config_json(row: &Config, fields: Fields) -> ConfigJson<'_> {
    ConfigJson {
        fields,
        config_id: &row.config_id,
        agent_id: row.agent_id.as_deref(),
        name: &row.name,
        labels: row.labels.as_deref().map(RawJson),
        created_at: row.created_at.as_deref(),
        updated_at: row.updated_at.as_deref(),
        collected_at: &row.collected_at,
    }
}
