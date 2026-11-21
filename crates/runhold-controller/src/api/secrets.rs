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
//! The `/api/secrets` reads (`api/secrets`): metadata only, never the secret's payload.
//! Inspect and removal arrive with their phases.

#[cfg(test)]
mod tests;

use runhold_protocol::removal;
use serde::Serialize;
use sqlx::SqlitePool;

use super::common::{self, RawJson, Response};
use crate::db::repo::secrets::{self, Secret};
use crate::inventory::consumers::{Projection, Projector};
use crate::projections::consumer_view::{self, Fields};

/// One secret (`secretJSON`).
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct SecretJson<'row> {
    #[serde(flatten)]
    fields: Fields,
    secret_id: &'row str,
    agent_id: Option<&'row str>,
    name: &'row str,
    labels: Option<RawJson<'row>>,
    created_at: Option<&'row str>,
    updated_at: Option<&'row str>,
    collected_at: &'row str,
}

/// The `/api/secrets` handlers (`secrets.Handler`). A secret's consumers are the services
/// declaring it, complete by construction: secret objects are Swarm-only.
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

    /// `GET /api/secrets`: one page, filtered by agent (`List`).
    pub async fn list(&self, query: Option<&str>) -> Response {
        let agent_id = common::agent_id_param(query);
        let rows = if agent_id.is_empty() {
            secrets::list_secrets(&self.db).await
        } else {
            secrets::list_secrets_by_agent(&self.db, &agent_id).await
        };
        let rows = match rows {
            Ok(rows) => rows,
            Err(error) => return common::internal("list secrets", &error),
        };
        let projection = match self.projector.project().await {
            Ok(projection) => projection,
            Err(error) => return common::internal("project secret consumers", &error),
        };
        common::respond_page(query, "encode secrets list", &rows, |row| {
            secret_json(row, consumer_fields(&projection, &row.secret_id))
        })
    }

    /// `GET /api/secrets/{id}` (`Get`).
    pub async fn get(&self, secret_id: &str) -> Response {
        let row = match secrets::get_secret_by_id(&self.db, secret_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get secret", &error),
        };
        let projection = match self.projector.project().await {
            Ok(projection) => projection,
            Err(error) => return common::internal("project secret consumers", &error),
        };
        common::json(
            "encode secret",
            &secret_json(&row, consumer_fields(&projection, &row.secret_id)),
        )
    }
}

/// One secret's consumer and removal block (`consumerFields`).
fn consumer_fields(projection: &Projection, secret_id: &str) -> Fields {
    let removal = removal::swarm_object();
    projection.secrets.get(secret_id).map_or_else(
        || consumer_view::missing(&removal),
        |verdict| consumer_view::from(verdict, &removal),
    )
}

/// `secretToJSON`.
fn secret_json(row: &Secret, fields: Fields) -> SecretJson<'_> {
    SecretJson {
        fields,
        secret_id: &row.secret_id,
        agent_id: row.agent_id.as_deref(),
        name: &row.name,
        labels: row.labels.as_deref().map(RawJson),
        created_at: row.created_at.as_deref(),
        updated_at: row.updated_at.as_deref(),
        collected_at: &row.collected_at,
    }
}
