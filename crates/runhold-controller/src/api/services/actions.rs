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

//! The service's agent-side actions (`actions.go`): the inspect, the restart and the removal.
//! The digest refresh comes with its phase.

use http::StatusCode;
use runhold_protocol::go_text;
use runhold_protocol::labels::{self, KEY_PRUNE_PROTECT};
use runhold_protocol::wire::ActionType;
use serde::Serialize;

use super::Handler;
use crate::api::common::removal::{self, Forget, Refusal, Removal, Remover};
use crate::api::common::{self, Mutation, Response};
use crate::audit::{LifecycleMode, LifecycleOp, Outcome, TargetType};
use crate::db::repo::services::{self, Service};
use crate::dispatcher::{CallOptions, Caller, Options, Origin};
use crate::inventory::protect_override::Target;

/// What a service restart's 202 says (`actionAcceptedMsgR`).
const RESTART_ACCEPTED: &str = "service restart accepted";
/// What a service removal's 202 says (`actionAcceptedMsgD`).
const REMOVE_ACCEPTED: &str = "service remove accepted";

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

    /// `POST /api/services/{id}/restart` (`Restart`): a rolling restart under the service's own
    /// update config, audited through the dispatcher.
    pub async fn restart(&self, mutation: Mutation<'_>, service_id: &str) -> Response {
        let row = match services::get_service_by_id(&self.db, service_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("look up service to restart", &error),
        };
        let Some(agent_id) = row.agent_id.as_deref() else {
            return no_agent();
        };
        let options = Options {
            target_name: row.name.clone(),
            prev_state: prev_state(&row),
            // Rolling is what a service restart is: Swarm replaces the tasks. No task count: the
            // honest one would have to come from the agent.
            outcome: Some(Outcome::lifecycle(
                LifecycleOp::Restart,
                TargetType::Service,
                None,
                Some(LifecycleMode::Rolling),
            )),
            ..Options::new(
                agent_id,
                ActionType::ServiceRestart,
                TargetType::Service,
                service_id,
            )
        };
        let caller = Origin::Caller(Caller::from_identity(mutation.identity, ""));
        let outcome = self.reader.dispatcher.run(caller, options).await;
        common::action_answer(&ActionType::ServiceRestart, &outcome, RESTART_ACCEPTED)
    }

    /// `DELETE /api/services/{id}` (`Remove`): refused for a protected service unless the
    /// admin overrides the label, and that override is recorded before anything is sent.
    pub async fn remove(&self, mutation: Mutation<'_>, service_id: &str) -> Response {
        let row = match services::get_service_by_id(&self.db, service_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("look up service to remove", &error),
        };
        let Some(agent_id) = row.agent_id.as_deref() else {
            return no_agent();
        };
        let mut protect_override = None;
        if labels::is_protected_json(row.labels.as_deref().unwrap_or_default()) {
            if !mutation.overrides() {
                return common::error(
                    StatusCode::CONFLICT,
                    removal::CODE_PROTECTED,
                    &format!(
                        "service {} has label {KEY_PRUNE_PROTECT}=true; pass X-Runhold-Override: \
                         true to proceed",
                        go_text::quote(&row.name)
                    ),
                );
            }
            // An override that leaves no prune.protect_override event would make the label
            // indistinguishable from one nobody honors.
            protect_override = Some(Target {
                target_type: TargetType::Service,
                id: service_id.to_owned(),
                name: row.name.clone(),
                node_id: String::new(),
            });
        }
        let options = Options {
            target_name: row.name.clone(),
            prev_state: prev_state(&row),
            // No prior state: a service is not in one runtime state, its tasks are.
            outcome: Some(Outcome::lifecycle(
                LifecycleOp::Remove,
                TargetType::Service,
                None,
                None,
            )),
            ..Options::new(
                agent_id,
                ActionType::ServiceRemove,
                TargetType::Service,
                service_id,
            )
        };
        let removal = Removal {
            options,
            protect_override,
            forget: Forget::Service {
                service_id: service_id.to_owned(),
            },
            accepted: REMOVE_ACCEPTED,
            refusal: Refusal::Action,
        };
        let remover = Remover {
            dispatcher: self.reader.dispatcher.clone(),
            db: self.db.clone(),
            auditor: self.auditor.clone(),
        };
        remover.run(mutation.identity, removal).await
    }
}

/// A service with no agent to act through.
fn no_agent() -> Response {
    common::error(
        StatusCode::BAD_GATEWAY,
        common::CODE_NO_AGENT,
        "service has no associated agent",
    )
}

/// The fields of a service its audit row records (`buildServicePrevState`); never the spec,
/// which may reference secrets.
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct PrevState<'row> {
    name: &'row str,
    image_ref: &'row str,
    mode: &'row str,
    #[serde(skip_serializing_if = "Option::is_none")]
    replicas_desired: Option<i64>,
}

fn prev_state(row: &Service) -> String {
    removal::prev_state(&PrevState {
        name: &row.name,
        image_ref: &row.image_ref,
        mode: &row.mode,
        replicas_desired: row.replicas_desired,
    })
}
