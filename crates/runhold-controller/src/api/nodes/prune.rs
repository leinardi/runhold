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

//! `POST /api/nodes/{id}/prune/plan` and `POST /api/nodes/{id}/prune` (`handler.go`'s
//! `PrunePlan`, `Prune` and `writeNodePruneError`): the prune job's policy on one node, previewed
//! or run now.

use axum::body::Body;
use http::{HeaderMap, StatusCode};
use serde::Serialize;
use service_kit::tokio_util::sync::CancellationToken;
use tokio::time::Instant;

use super::Handler;
use crate::api::common::{self, Response};
use crate::audit::Trigger;
use crate::auth::identity::Identity;
use crate::dispatcher::Caller;
use crate::http::body::{self, json};
use crate::maintenance::runner::{NodePruneError, RunError, RunOptions};

/// The fields of a node prune's body (`nodePruneRequestJSON`): only the protect override is the
/// request's choice; everything else is the prune job's policy.
const PRUNE_FIELDS: [(&str, json::Kind); 1] = [("override", json::Kind::Bool)];

/// The run a node prune started (`nodePruneAcceptedJSON`), shaped as a job run's acceptance.
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct AcceptedJson<'run> {
    run_id: &'run str,
    status: &'run str,
}

impl Handler {
    /// `POST /api/nodes/{id}/prune/plan` (`PrunePlan`): the node's dry-run preview under the
    /// prune job's policy. It removes nothing; its `node.prune` dispatch is audited by the
    /// dispatcher.
    pub async fn prune_plan(&self, identity: Option<&Identity>, node_id: &str) -> Response {
        let Some(planner) = &self.planner else {
            return common::internal(
                "look up node to plan a prune for",
                &NodePruneError::NoPruneJob,
            );
        };
        match planner
            .plan_node_prune(Caller::from_identity(identity, ""), node_id)
            .await
        {
            Ok(plan) => common::json("encode node prune plan", &plan),
            Err(NodePruneError::NodeNotFound(_)) => common::not_found(),
            Err(error) => common::internal("look up node to plan a prune for", &error),
        }
    }

    /// `POST /api/nodes/{id}/prune` (`Prune`): the node pruned now, recorded in the prune job's
    /// history with the trigger `manual`, answered 202 with the run. An empty body is a prune
    /// without override; the override may also come as the header or query, as a job run's does.
    pub async fn prune(
        &self,
        identity: Option<&Identity>,
        node_id: &str,
        headers: &HeaderMap,
        query: Option<&str>,
        request_body: Body,
    ) -> Response {
        let deadline = Instant::now() + body::DEADLINE;
        let read = json::read_optional_leading_value(request_body, deadline).await;
        let decoded = read.value.and_then(|value| match value {
            Some(value) => json::decode_fields(&value, PRUNE_FIELDS, json::UnknownFields::Skip),
            None => Ok([None]),
        });
        let Ok([field]) = decoded else {
            let refused = common::error(
                StatusCode::BAD_REQUEST,
                "invalid_body",
                "invalid request body",
            );
            return if read.close {
                body::closing(refused)
            } else {
                refused
            };
        };
        let Some(planner) = &self.planner else {
            return node_prune_error(&NodePruneError::NoPruneJob);
        };
        let actor = identity
            .map(|identity| identity.actor.as_str())
            .filter(|actor| !actor.is_empty())
            .unwrap_or("unknown");
        let override_protect = field == Some(json::Scalar::Bool(true))
            || crate::inventory::protect_override::requested(headers, query);
        let options = RunOptions {
            trigger: Trigger::Manual,
            actor: actor.to_owned(),
            dry_run: false,
            persist: true,
            override_protect,
            caller: Caller::from_identity(identity, ""),
            cancel: CancellationToken::new(),
        };
        match planner.run_node_prune(node_id, options).await {
            Ok(report) => common::json_status(
                StatusCode::ACCEPTED,
                "encode node prune acceptance",
                &AcceptedJson {
                    run_id: &report.run_id,
                    status: report.status,
                },
            ),
            Err(error) => node_prune_error(&error),
        }
    }
}

/// A node prune's refusal (`writeNodePruneError`).
pub(super) fn node_prune_error(error: &NodePruneError) -> Response {
    match error {
        NodePruneError::NodeNotFound(_) => common::not_found(),
        // No policy to apply: a 404 on the node would be a lie about the node.
        NodePruneError::NoPruneJob => common::error(
            StatusCode::CONFLICT,
            "no_prune_job",
            "no prune job is configured, so there is no prune policy to apply",
        ),
        NodePruneError::AgentOffline => common::error(
            StatusCode::CONFLICT,
            "agent_offline",
            "the node's agent is offline, so a prune cannot be dispatched to it",
        ),
        NodePruneError::Run(RunError::ShuttingDown) => common::shutting_down(),
        NodePruneError::Run(RunError::Locked(_)) => common::error(
            StatusCode::CONFLICT,
            "job_locked",
            "a conflicting maintenance job is already running",
        ),
        NodePruneError::Node { .. } | NodePruneError::Agents(_) | NodePruneError::Run(_) => {
            common::internal("run node prune", error)
        }
    }
}
