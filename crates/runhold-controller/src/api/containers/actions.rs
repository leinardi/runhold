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
 *
 */

//! The container actions (`actions.go`): the restart, the stop and the removal, each audited
//! through the dispatcher.

use http::StatusCode;
use runhold_protocol::go_text;
use runhold_protocol::labels::{self, KEY_PRUNE_PROTECT};
use runhold_protocol::wire::ActionType;
use serde::Serialize;

use super::Handler;
use crate::api::common::removal::{self, Forget, Refusal, Removal, Remover};
use crate::api::common::{self, Mutation, Response};
use crate::audit::{LifecycleOp, Outcome, TargetType, prior_state_of};
use crate::db::repo::containers::{self, Container};
use crate::dispatcher::{Caller, Options, Origin};
use crate::inventory::protect_override::Target;

/// The label a Swarm task container carries its service in (`swarmServiceLabel`).
const SWARM_SERVICE_LABEL: &str = "com.docker.swarm.service.id";
/// What a container restart's 202 says (`msgRestartAccepted`).
const RESTART_ACCEPTED: &str = "container restart accepted";
/// What a container stop's 202 says (`msgStopAccepted`).
const STOP_ACCEPTED: &str = "container stop accepted";
/// What a container removal's 202 says (`msgRemoveAccepted`).
const REMOVE_ACCEPTED: &str = "container remove accepted";

impl Handler {
    /// `POST /api/containers/{id}/restart` (`Restart`).
    pub async fn restart(&self, mutation: Mutation<'_>, container_id: &str) -> Response {
        let row = match self
            .acted_on(container_id, "look up container to restart")
            .await
        {
            Ok(row) => row,
            Err(refused) => return *refused,
        };
        let options = options(&row, ActionType::ContainerRestart, LifecycleOp::Restart);
        self.dispatch(mutation, options, RESTART_ACCEPTED).await
    }

    /// `POST /api/containers/{id}/stop` (`Stop`): a Swarm task container is its service's to
    /// stop, unless the admin overrides.
    pub async fn stop(&self, mutation: Mutation<'_>, container_id: &str) -> Response {
        let row = match self
            .acted_on(container_id, "look up container to stop")
            .await
        {
            Ok(row) => row,
            Err(refused) => return *refused,
        };
        if let Some(refused) = swarm_managed(&row, mutation) {
            return refused;
        }
        let options = options(&row, ActionType::ContainerStop, LifecycleOp::Stop);
        self.dispatch(mutation, options, STOP_ACCEPTED).await
    }

    /// `DELETE /api/containers/{id}` (`Remove`): refused for a Swarm task container and for a
    /// protected one unless the admin overrides, and that override is recorded before anything
    /// is sent.
    pub async fn remove(&self, mutation: Mutation<'_>, container_id: &str) -> Response {
        let row = match self
            .acted_on(container_id, "look up container to remove")
            .await
        {
            Ok(row) => row,
            Err(refused) => return *refused,
        };
        if let Some(refused) = swarm_managed(&row, mutation) {
            return refused;
        }
        let node_id = row.node_id.clone().unwrap_or_default();
        let mut protect_override = None;
        if labels::is_protected_json(row.labels.as_deref().unwrap_or_default()) {
            if !mutation.overrides() {
                return common::error(
                    StatusCode::CONFLICT,
                    removal::CODE_PROTECTED,
                    &format!(
                        "container {} has label {KEY_PRUNE_PROTECT}=true; pass \
                         X-Runhold-Override: true to proceed",
                        go_text::quote(&row.name)
                    ),
                );
            }
            // labels.md requires the override to leave a prune.protect_override event: without
            // it the only trace of a protected container's removal is the removal itself.
            protect_override = Some(Target {
                target_type: TargetType::Container,
                id: container_id.to_owned(),
                name: row.name.clone(),
                node_id: node_id.clone(),
            });
        }
        let removal = Removal {
            options: options(&row, ActionType::ContainerRemove, LifecycleOp::Remove),
            protect_override,
            forget: Forget::Container {
                container_id: container_id.to_owned(),
            },
            accepted: REMOVE_ACCEPTED,
            refusal: Refusal::Action,
        };
        let remover = Remover {
            dispatcher: self.dispatcher.clone(),
            db: self.db.clone(),
            auditor: self.auditor.clone(),
        };
        remover.run(mutation.identity, removal).await
    }

    /// The row an action names, refused as Go refuses it: 404 for an unknown container, 502 for
    /// one no agent reports.
    async fn acted_on(&self, container_id: &str, action: &str) -> Result<Container, Box<Response>> {
        let row = match containers::get_container_by_id(&self.db, container_id).await {
            Ok(Some(row)) => row,
            Ok(None) => return Err(Box::new(common::not_found())),
            Err(error) => return Err(Box::new(common::internal(action, &error))),
        };
        if row.agent_id.is_none() {
            return Err(Box::new(common::error(
                StatusCode::BAD_GATEWAY,
                common::CODE_NO_AGENT,
                "container has no associated agent",
            )));
        }
        Ok(row)
    }

    /// A restart or a stop, dispatched for the caller and answered.
    async fn dispatch(&self, mutation: Mutation<'_>, options: Options, accepted: &str) -> Response {
        let action = options.action.clone();
        let caller = Origin::Caller(Caller::from_identity(mutation.identity, ""));
        let outcome = self.dispatcher.run(caller, options).await;
        common::action_answer(&action, &outcome, accepted)
    }
}

/// The dispatch of `action` on `row`: the state it was in is read here, before the action,
/// since "removed a stopped container" is a different record from "removed a running one".
fn options(row: &Container, action: ActionType, op: LifecycleOp) -> Options {
    Options {
        target_name: row.name.clone(),
        node_id: row.node_id.clone().unwrap_or_default(),
        prev_state: removal::prev_state(&PrevState {
            name: &row.name,
            image_ref: &row.image_ref,
            status: &row.status,
        }),
        outcome: Some(Outcome::lifecycle(
            op,
            TargetType::Container,
            Some(prior_state_of(&row.status)),
            None,
        )),
        ..Options::new(
            row.agent_id.as_deref().unwrap_or_default(),
            action,
            TargetType::Container,
            &row.container_id,
        )
    }
}

/// The 409 for a Swarm task container acted on as a standalone one, unless the admin overrides
/// (`isSwarmManaged`).
fn swarm_managed(row: &Container, mutation: Mutation<'_>) -> Option<Response> {
    let managed = labels::decode_json_strict(row.labels.as_deref().unwrap_or_default())
        .and_then(|labels| labels.get(SWARM_SERVICE_LABEL).cloned())
        .is_some_and(|service| !service.is_empty());
    (managed && !mutation.overrides()).then(|| {
        common::error(
            StatusCode::CONFLICT,
            "swarm_managed",
            &format!(
                "container {} is Swarm-managed; use service.* action instead",
                go_text::quote(&row.name)
            ),
        )
    })
}

/// The fields of a container its audit row records (`buildContainerPrevState`); no volume data.
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct PrevState<'row> {
    name: &'row str,
    image_ref: &'row str,
    status: &'row str,
}
