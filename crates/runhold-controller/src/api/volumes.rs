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
//! The `/api/volumes` reads (`api/volumes`). Inspect and removal arrive with their phases.

#[cfg(test)]
mod tests;

use runhold_protocol::removal;
use serde::Serialize;
use sqlx::SqlitePool;

use super::common::{self, RawJson, Response};
use crate::db::repo::volumes::{self, Volume};
use crate::inventory::consumers::{Projection, Projector};
use crate::inventory::consumers::{VolumeKey, VolumeVerdict};
use crate::projections::consumer_view::{self, Fields};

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
}

impl Handler {
    /// The handlers over `db`, the consumer answers from `projector` (`New`).
    #[must_use]
    pub const fn new(db: SqlitePool, projector: Projector) -> Self {
        Self { db, projector }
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
