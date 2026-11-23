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

//! The service's agent-side reads (`actions.go`'s `Inspect`). The restart and the removal come
//! with their phase.

use runhold_protocol::wire::ActionType;

use super::Handler;
use crate::api::common::{self, Response};
use crate::db::repo::services;
use crate::dispatcher::CallOptions;

impl Handler {
    /// `GET /api/services/{id}/inspect` (`Inspect`): the daemon's own document, redacted, read
    /// through the unaudited path, so it takes no lease and records nothing.
    ///
    /// A service inspect is manager-only, so the row's agent is not the answer: it names the
    /// leader session whose snapshot last upserted the row, which after a leader change or an
    /// agent going offline is a node that can no longer serve it. The read goes to the leader
    /// claimant without waiting for the claim to be confirmed, since the worst a stale claim does
    /// to a read is an error from that node. The row lookup stays, so an unknown service is a 404.
    pub async fn inspect(&self, service_id: &str) -> Response {
        let row = match services::get_service_by_id(&self.db, service_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("look up service to inspect", &error),
        };
        let agent_id = match self.reader.router.swarm_reader() {
            Ok(agent_id) => agent_id,
            Err(refused) => return common::route_error(&refused),
        };
        let options = CallOptions {
            agent_id,
            action: ActionType::InspectService,
            target_id: row.service_id,
            ..CallOptions::default()
        };
        common::inspect::write(&self.reader.dispatcher, &options).await
    }
}
