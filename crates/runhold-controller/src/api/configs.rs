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
//! The inspect, the payload redacted, and the removal.

#[cfg(test)]
mod tests;

use runhold_protocol::labels;
use runhold_protocol::wire::ActionType;
use runhold_protocol::{redact, removal};
use serde::Serialize;
use sqlx::SqlitePool;

use super::common::inspect::Reader;
use super::common::removal::{Forget, Removal, Remover};
use super::common::{self, Mutation, RawJson, Response};
use crate::audit::{Auditor, TargetType};
use crate::db::repo::configs::{self, Config};
use crate::dispatcher::{CallOptions, Options};
use crate::inventory::consumers::{Projection, Projector};
use crate::inventory::protect_override::Target;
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

    /// `GET /api/configs/{id}/inspect` (`Inspect`): the daemon's own document, its payload
    /// (`Spec.Data`) redacted, read through the unaudited path, so it takes no lease and records
    /// nothing.
    ///
    /// Routed to a manager: configs live in the Raft store, and the agent that last reported the
    /// row may be any node. Unlike a removal it takes the leader claimant without waiting for the
    /// claim to be confirmed: the worst a stale claim does to a read is an error from that node.
    pub async fn inspect(&self, config_id: &str) -> Response {
        let row = match configs::get_config_by_id(&self.db, config_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get config", &error),
        };
        let agent_id = match self.reader.router.swarm_reader() {
            Ok(agent_id) => agent_id,
            Err(refused) => return common::route_error(&refused),
        };
        let options = CallOptions {
            agent_id,
            action: ActionType::InspectConfig,
            target_id: row.config_id,
            ..CallOptions::default()
        };
        // The agent redacts the payload itself; this second pass covers an agent older than that,
        // so no agent version decides whether a config's content leaves the controller.
        common::inspect::write_redacted(&self.reader.dispatcher, &options, &[redact::config_data])
            .await
    }

    /// `DELETE /api/configs/{id}` (`Remove`): admin-gated at the router and re-validated here
    /// against a projection read in this request. The config's value is never read: the removal
    /// needs its ID and nothing else.
    pub async fn remove(&self, mutation: Mutation<'_>, config_id: &str) -> Response {
        let row = match configs::get_config_by_id(&self.db, config_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get config", &error),
        };
        let projection = match self.projector.project().await {
            Ok(projection) => projection,
            Err(error) => return common::internal("project config consumers", &error),
        };
        // runhold.prune.protect blocks a removal an admin may override, and the override must
        // leave its event behind; it is recorded only once every gate has passed.
        let mut protect_override = None;
        if labels::is_protected_null_json(row.labels.as_deref()) {
            if !mutation.overrides() {
                return common::removal::protected("config");
            }
            protect_override = Some(Target {
                target_type: TargetType::Config,
                id: row.config_id.clone(),
                name: row.name.clone(),
                node_id: String::new(),
            });
        }
        if let Some(refused) =
            common::removal::gate_safety(&consumer_fields(&projection, &row.config_id))
        {
            return refused;
        }
        // Configs live in the Raft store, so the removal runs on a confirmed manager, never on
        // the agent that last reported the row.
        let agent_id = match self.reader.router.swarm_object() {
            Ok(agent_id) => agent_id,
            Err(refused) => return common::route_error(&refused),
        };
        let options = Options {
            target_name: row.name.clone(),
            prev_state: common::removal::identity_prev_state(
                &row.name,
                row.created_at.as_deref().unwrap_or_default(),
            ),
            ..Options::new(
                &agent_id,
                ActionType::ConfigRemove,
                TargetType::Config,
                &row.config_id,
            )
        };
        let forget = Forget::Config {
            config_id: row.config_id,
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
