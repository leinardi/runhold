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

//! The node's engine document, as its own agent describes it, with what Runhold knows beside it
//! (`Inspect`, `writeDecoratedInspect`).

use std::collections::BTreeMap;

use http::StatusCode;
use runhold_protocol::go_json;
use runhold_protocol::wire::ActionType;
use serde::Serialize;
use serde_json::value::RawValue;

use super::Handler;
use crate::api::common::{self, Response};
use crate::db::repo::nodes::Node;
use crate::db::repo::{agents, nodes};
use crate::db::stamp;
use crate::dispatcher::CallOptions;

/// The top-level key the Runhold block is added under (`inspectRunholdKey`). The Engine API has
/// no field of that name, so it cannot shadow one.
const INSPECT_RUNHOLD_KEY: &str = "Runhold";

/// The only agent status that needs no note beside the document (`agentStatusOnline`).
const AGENT_STATUS_ONLINE: &str = "online";

/// What Runhold knows about the node beside what its engine reported (`inspectRunholdJSON`),
/// under [`INSPECT_RUNHOLD_KEY`] so the two are never confused.
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct InspectRunholdJson {
    agent_status: String,
    /// The bound agent's own heartbeat, not the manager's inventory time for the node: the
    /// engine document came from that agent, so its freshness is what this dates.
    last_seen_at: Option<String>,
    leader: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    note: Option<&'static str>,
}

impl Handler {
    /// `GET /api/nodes/{id}/inspect` (`Inspect`): the engine's document from the node's own
    /// agent, read through the unaudited path, with the Runhold block added.
    pub async fn inspect(&self, node_id: &str) -> Response {
        let row = match nodes::get_node_by_id(&self.db, node_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("look up node to inspect", &error),
        };
        let Some(agent_id) = row.agent_id.clone() else {
            return common::error(
                StatusCode::BAD_GATEWAY,
                "no_agent",
                "node has no associated agent",
            );
        };
        let options = CallOptions {
            agent_id,
            action: ActionType::InspectNode,
            target_id: node_id.to_owned(),
            ..CallOptions::default()
        };
        match common::inspect::fetch(&self.dispatcher, &options).await {
            Ok(document) => self.decorated(&row, &document).await,
            Err(refused) => *refused,
        }
    }

    /// `document` with the Runhold block added at its top level (`writeDecoratedInspect`): a
    /// payload that is not a JSON object is refused rather than wrapped.
    async fn decorated(&self, row: &Node, document: &[u8]) -> Response {
        let Ok(mut fields) = serde_json::from_slice::<BTreeMap<String, Box<RawValue>>>(document)
        else {
            return common::error(
                StatusCode::BAD_GATEWAY,
                "bad_agent_output",
                "agent returned an inspect payload that is not a JSON object",
            );
        };
        let block = match go_json::to_raw_value(&self.inspect_runhold(row).await) {
            Ok(block) => block,
            Err(error) => return common::internal("encode node inspect decoration", &error),
        };
        fields.insert(INSPECT_RUNHOLD_KEY.to_owned(), block);
        common::json_status(StatusCode::OK, "encode node inspect", &fields)
    }

    /// The Runhold block (`inspectRunhold`): the bound agent's status and heartbeat, `unknown`
    /// when the agent cannot be read, whether the node leads the Swarm, and a note unless the
    /// agent is online.
    async fn inspect_runhold(&self, row: &Node) -> InspectRunholdJson {
        let mut block = InspectRunholdJson {
            agent_status: "unknown".to_owned(),
            last_seen_at: None,
            leader: row.manager_status.as_deref() == Some("leader"),
            note: None,
        };
        let agent_id = row.agent_id.as_deref().unwrap_or_default();
        match agents::get_agent_by_id(&self.db, agent_id).await {
            Ok(Some(agent)) => {
                block.agent_status = agent.status;
                block.last_seen_at = agent.last_seen_at.map(stamp::rfc3339);
            }
            Ok(None) => {
                common::log_degraded("get agent for node inspect", &"sql: no rows in result set");
            }
            Err(error) => common::log_degraded("get agent for node inspect", &error),
        }
        if block.agent_status != AGENT_STATUS_ONLINE {
            block.note = Some(
                "the agent on this node is not online; this document is its last answer and may \
                 be stale",
            );
        }
        block
    }
}
