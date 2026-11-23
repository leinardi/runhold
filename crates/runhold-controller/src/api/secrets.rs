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
//! The inspect, and the removal.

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
use crate::db::repo::secrets::{self, Secret};
use crate::dispatcher::{CallOptions, Options};
use crate::inventory::consumers::{Projection, Projector};
use crate::inventory::protect_override::Target;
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

    /// `GET /api/secrets/{id}/inspect` (`Inspect`): the daemon's own document, metadata only
    /// (the daemon never returns a secret's value on any read path, so nothing is filtered
    /// here), read through the unaudited path, so it takes no lease and records nothing.
    ///
    /// Routed to a manager: secrets live in the Raft store, and the agent that last reported the
    /// row may be any node. Unlike a removal it takes the leader claimant without waiting for the
    /// claim to be confirmed: the worst a stale claim does to a read is an error from that node.
    pub async fn inspect(&self, secret_id: &str) -> Response {
        let row = match secrets::get_secret_by_id(&self.db, secret_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get secret", &error),
        };
        let agent_id = match self.reader.router.swarm_reader() {
            Ok(agent_id) => agent_id,
            Err(refused) => return common::route_error(&refused),
        };
        let options = CallOptions {
            agent_id,
            action: ActionType::InspectSecret,
            target_id: row.secret_id,
            ..CallOptions::default()
        };
        common::inspect::write(&self.reader.dispatcher, &options).await
    }

    /// `DELETE /api/secrets/{id}` (`Remove`): admin-gated at the router and re-validated here
    /// against a projection read in this request. The secret's value is never read: the removal
    /// needs its ID and nothing else.
    pub async fn remove(&self, mutation: Mutation<'_>, secret_id: &str) -> Response {
        let row = match secrets::get_secret_by_id(&self.db, secret_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get secret", &error),
        };
        let projection = match self.projector.project().await {
            Ok(projection) => projection,
            Err(error) => return common::internal("project secret consumers", &error),
        };
        // runhold.prune.protect blocks a removal an admin may override, and the override must
        // leave its event behind; it is recorded only once every gate has passed.
        let mut protect_override = None;
        if labels::is_protected_null_json(row.labels.as_deref()) {
            if !mutation.overrides() {
                return common::removal::protected("secret");
            }
            protect_override = Some(Target {
                target_type: TargetType::Secret,
                id: row.secret_id.clone(),
                name: row.name.clone(),
                node_id: String::new(),
            });
        }
        if let Some(refused) =
            common::removal::gate_safety(&consumer_fields(&projection, &row.secret_id))
        {
            return refused;
        }
        // Secrets live in the Raft store, so the removal runs on a confirmed manager, never on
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
                ActionType::SecretRemove,
                TargetType::Secret,
                &row.secret_id,
            )
        };
        let forget = Forget::Secret {
            secret_id: row.secret_id,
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
