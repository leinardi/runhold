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

//! Action requests and results (`internal/transport/wire/wire_actions.go`).

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};

use super::{ActionStatus, ActionType, ErrorPayload};
use crate::go_enum::go_string_enum;
use crate::go_json::{base64_bytes, is_false};

/// The [`ComposeRefreshRequest`] schema version this build sends.
pub const COMPOSE_REFRESH_REQUEST_VERSION: i64 = 1;
/// The [`ComposeRefreshResult`] schema version this build sends.
pub const COMPOSE_REFRESH_RESULT_VERSION: i64 = 1;

/// The [`super::HelloPayload::capabilities`] entry of an agent that executes
/// [`super::ActionType::ServiceDigestRefreshPinned`]. An older agent answers that action as unknown,
/// so the controller sends it only to a session whose hello lists this.
pub const CAPABILITY_PINNED_REFRESH: &str = "pinned_refresh";
/// A digest refresh's parameter: the digest to re-pin the service's reference to.
pub const REFRESH_PARAM_DIGEST: &str = "digest";
/// A pinned refresh's parameter: the service's spec reference the controller checked, without
/// its digest ([`crate::image::base_ref`]).
pub const REFRESH_PARAM_EXPECTED_REF: &str = "expected_ref";
/// A pinned refresh's parameter: the digest the service's spec pinned when the controller
/// checked it, empty when it pinned none.
pub const REFRESH_PARAM_EXPECTED_OLD_DIGEST: &str = "expected_old_digest";

/// A controller request for an action or a read-only RPC (`wire.ActionRequestPayload`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct ActionRequestPayload {
    /// The audit row this action is recorded under.
    pub operation_id: String,
    /// What to do.
    pub action: ActionType,
    /// What to do it to.
    pub target_id: String,
    /// The action's untyped parameters.
    #[serde(skip_serializing_if = "BTreeMap::is_empty")]
    pub params: BTreeMap<String, String>,
    /// The target and binding of a Compose digest refresh; absent for every other action.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub compose_refresh: Option<ComposeRefreshRequest>,
}

/// What a Compose digest refresh is about (`wire.ComposeRefreshRequest`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct ComposeRefreshRequest {
    /// The schema version.
    pub version: i64,
    /// The Compose project.
    pub project: String,
    /// The Compose service.
    pub service: String,
    /// The facts the controller decided against, re-verified agent-side.
    pub binding: ComposeRefreshBinding,
}

/// The controller's evaluated view of a refresh target (`wire.ComposeRefreshBinding`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct ComposeRefreshBinding {
    /// The reference the controller resolved and checked.
    pub image_ref: String,
    /// The platform's operating system the image was checked for.
    pub platform_os: String,
    /// Its architecture.
    pub platform_arch: String,
    /// The normalized registry the pull will contact.
    pub registry_host: String,
    /// Whether a controller-side check succeeded with no credential; policy input only.
    #[serde(skip_serializing_if = "is_false")]
    pub anonymously_resolved: bool,
}

/// Where an action's output is (`wire.OutputRef`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct OutputRef {
    /// The output itself, as base64.
    #[serde(with = "base64_bytes", skip_serializing_if = "Vec::is_empty")]
    pub inline: Vec<u8>,
    /// Reserved for larger output cached server-side.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub url: String,
}

/// The agent's answer to an action request (`wire.ActionResultPayload`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct ActionResultPayload {
    /// The audit row of the request.
    pub operation_id: String,
    /// The outcome.
    pub status: ActionStatus,
    /// The failure, when there is one.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub error: Option<ErrorPayload>,
    /// The output, when there is one.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub output_ref: Option<OutputRef>,
    /// The terminal state of a Compose digest refresh; absent for every other action.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub compose_refresh: Option<ComposeRefreshResult>,
    /// What a Swarm digest refresh wrote, or whether a failed one may have landed; absent for
    /// every other action and from an agent that predates it.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub service_update: Option<ServiceUpdateResult>,
}

go_string_enum! {
    /// Whether Swarm rolls a written spec out as replacement tasks.
    RolloutKind {
        /// The update replaces running tasks.
        Rolling => "rolling",
        /// A replicated service at zero replicas, or a job: nothing rolls out.
        None => "none",
    }
}

go_string_enum! {
    /// Whether a failed service update may still have changed the service.
    UpdateLanded {
        /// Nothing was written.
        No => "no",
        /// The update was sent and its answer lost: it may have been applied.
        Maybe => "unknown",
    }
}

/// What a Swarm digest refresh wrote, read from the live spec the agent inspected
/// (`serviceUpdate`): the version, images and rollout on success, `landed` on failure.
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct ServiceUpdateResult {
    /// The service version the update was sent at: any later version is the written spec or one
    /// written after it.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub written_at_version: Option<u64>,
    /// The image the spec declared before the update.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub old_image: String,
    /// The image the update wrote; not byte for byte what the engine stores (a library image may
    /// be stored in its familiar form), so it is compared as a parsed reference.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub new_image: String,
    /// Whether the written spec rolls out.
    #[serde(skip_serializing_if = "RolloutKind::is_empty")]
    pub rollout: RolloutKind,
    /// On a failure, whether the update may have been applied anyway.
    #[serde(skip_serializing_if = "UpdateLanded::is_empty")]
    pub landed: UpdateLanded,
}

/// What the agent observed after a Compose digest refresh (`wire.ComposeRefreshResult`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct ComposeRefreshResult {
    /// The schema version.
    pub version: i64,
    /// What happened, as the postcondition check named it.
    pub determination: String,
    /// Why.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub cause: String,
    /// The preflight's reason, set only when the operation never ran.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub refusal: String,
    /// The refusal's sentence.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub detail: String,
    /// The agent asks for the target to be quarantined.
    #[serde(skip_serializing_if = "is_false")]
    pub quarantine: bool,
    /// The command failed but the refresh landed anyway.
    #[serde(skip_serializing_if = "is_false")]
    pub cli_warning: bool,
    /// The command's own status, -1 when it never ran or was killed.
    pub exit_code: i64,
    /// The closed classification of any error text.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub failure: String,
    /// The digest observed afterwards; empty when the instances do not share one.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub digest: String,
    /// The per-instance table.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub instances: Vec<ComposeInstanceResult>,
}

/// One service instance after `up` (`wire.ComposeInstanceResult`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct ComposeInstanceResult {
    /// The container.
    pub container_id: String,
    /// Compose's own container number.
    pub number: i64,
    /// Its image reference.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub image_ref: String,
    /// Its digest.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub digest: String,
    /// Whether its digest moved.
    #[serde(skip_serializing_if = "is_false")]
    pub refreshed: bool,
    /// Whether it came back running, and healthy where a healthcheck exists.
    #[serde(skip_serializing_if = "is_false")]
    pub settled: bool,
    /// Docker's health status, empty without a healthcheck.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub health: String,
}
