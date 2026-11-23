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

//! The removal sequence every dispatched removal shares (`removedispatch`), and the network,
//! volume, config and secret removals' safety gate, refusal answer and prior state
//! (`resourceremove`).
//!
//! The order is the contract. The operation is detached first, so nothing after it belongs to the
//! request: a client that goes away mid-request cancels neither the removal the agent is
//! performing nor its record. The protect override is recorded next, on the operation, and fails
//! closed: an override nobody recorded is the one outcome a manual removal must never produce.
//! The inventory row is forgotten only once the agent reported success, since a row deleted before
//! the removal was confirmed would hide a resource that is still there.

use std::time::Duration;

use http::StatusCode;
use runhold_protocol::go_json;
use runhold_protocol::labels::KEY_PRUNE_PROTECT;
use runhold_protocol::wire::{ActionResultPayload, ActionStatus, ErrorCode};
use serde::Serialize;
use sqlx::SqlitePool;
use tokio::sync::oneshot;

use super::{Response, dispatch_error};
use crate::audit::{Auditor, LifecycleOp, Outcome};
use crate::auth::identity::Identity;
use crate::db::repo::{configs, containers, networks, nodes, secrets, services, volumes};
use crate::dispatcher::{Caller, DispatchError, Dispatcher, Op, Options, Origin};
use crate::inventory::consumers::Safety;
use crate::inventory::protect_override::{self, Target};
use crate::projections::consumer_view::Fields;

#[cfg(test)]
mod tests;

/// The resource has live consumers (`CodeInUse`).
pub const CODE_IN_USE: &str = "in_use";
/// Runhold could not establish that nothing uses the resource (`CodeSafetyUnknown`).
pub const CODE_SAFETY_UNKNOWN: &str = "safety_unknown";
/// The resource carries the protect label and no override was asked for.
pub const CODE_PROTECTED: &str = "protected";

/// What a resource removal's 202 says (`acceptedMessage`).
const RESOURCE_ACCEPTED: &str = "removal accepted";

/// The inventory row a removal drops once the agent reports success, so a removed resource stops
/// being listed before the next collection.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Forget {
    /// A service's row.
    Service {
        /// The service.
        service_id: String,
    },
    /// A container's row.
    Container {
        /// The container.
        container_id: String,
    },
    /// A network's row, tombstoned against the snapshot in flight.
    Network {
        /// The network.
        network_id: String,
        /// The row's collection time.
        collected_at: String,
    },
    /// A volume's row on its node.
    Volume {
        /// The volume.
        volume_name: String,
        /// Its node's agent.
        agent_id: String,
    },
    /// A config's row, tombstoned.
    Config {
        /// The config.
        config_id: String,
        /// The row's collection time.
        collected_at: String,
    },
    /// A secret's row, tombstoned.
    Secret {
        /// The secret.
        secret_id: String,
        /// The row's collection time.
        collected_at: String,
    },
}

impl Forget {
    async fn run(&self, db: &SqlitePool) -> Result<(), sqlx::Error> {
        match self {
            Self::Service { service_id } => services::delete_service_by_id(db, service_id).await,
            Self::Container { container_id } => {
                containers::delete_container_by_id(db, container_id).await
            }
            Self::Network {
                network_id,
                collected_at,
            } => networks::forget_network(db, network_id, collected_at).await,
            Self::Volume {
                volume_name,
                agent_id,
            } => volumes::delete_volume_by_name_and_agent(db, volume_name, agent_id).await,
            Self::Config {
                config_id,
                collected_at,
            } => configs::forget_config(db, config_id, collected_at).await,
            Self::Secret {
                secret_id,
                collected_at,
            } => secrets::forget_secret(db, secret_id, collected_at).await,
        }
    }
}

/// How an action the agent ran and refused is answered.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Refusal {
    /// As every container and service action (`apierr.WriteActionFailure`).
    Action,
    /// As a resource removal (`writeActionFailure`): the daemon's explained refusal is the
    /// resource's state, a 409, and only an unexplained one is a 502.
    Resource,
}

/// One removal the handler has decided may proceed (`removedispatch.Request`).
#[derive(Debug)]
pub struct Removal {
    /// The dispatch, built whole by the handler.
    pub options: Options,
    /// The protect override to record before the dispatch, when an admin dropped the label.
    pub protect_override: Option<Target>,
    /// The row to drop once the agent reports success.
    pub forget: Forget,
    /// What the 202 says.
    pub accepted: &'static str,
    /// How the agent's refusal is answered.
    pub refusal: Refusal,
}

impl Removal {
    /// A network, volume, config or secret removal (`resourceremove.Dispatch`): one lifecycle
    /// outcome for the four kinds, which their kind already tells apart and none of which is in a
    /// runtime state to record.
    #[must_use]
    pub fn resource(
        mut options: Options,
        protect_override: Option<Target>,
        forget: Forget,
    ) -> Self {
        options.outcome = Some(Outcome::lifecycle(
            LifecycleOp::Remove,
            options.target_type,
            None,
            None,
        ));
        Self {
            options,
            protect_override,
            forget,
            accepted: RESOURCE_ACCEPTED,
            refusal: Refusal::Resource,
        }
    }
}

/// What a removal runs on: the dispatcher, the inventory it forgets from, and the auditor the
/// override is recorded with.
#[derive(Debug, Clone)]
pub struct Remover {
    /// The dispatcher.
    pub dispatcher: Dispatcher,
    /// The inventory.
    pub db: SqlitePool,
    /// The override's auditor; `None` refuses every override.
    pub auditor: Option<Auditor>,
}

impl Remover {
    /// A remover over `dispatcher` and `db`, recording overrides with `auditor` (`None` refuses
    /// every override).
    #[must_use]
    pub fn new(dispatcher: &Dispatcher, db: &SqlitePool, auditor: Option<&Auditor>) -> Self {
        Self {
            dispatcher: dispatcher.clone(),
            db: db.clone(),
            auditor: auditor.cloned(),
        }
    }

    /// Performs `removal` for `identity` and answers it (`removedispatch.Run`), the whole
    /// sequence on a task of the operation's own, so the request going away stops none of it.
    pub async fn run(&self, identity: Option<&Identity>, removal: Removal) -> Response {
        let tracker = self.dispatcher.tracker();
        let op = match tracker.detach(Caller::from_identity(identity, ""), Duration::ZERO) {
            Ok(op) => op,
            Err(refused) => {
                return dispatch_error("start operation", &DispatchError::from(refused));
            }
        };
        let action = format!("dispatch {}", removal.options.action);
        let (done, on_done) = oneshot::channel();
        let remover = self.clone();
        let identity = identity.cloned();
        tracker.spawn(async move {
            let answer = remover.within(&op, identity.as_ref(), removal).await;
            let _ = done.send(answer);
            // The slot is released after the forget, as Go's deferred Cancel.
            drop(op);
        });
        on_done
            .await
            .unwrap_or_else(|_| dispatch_error(&action, &DispatchError::NoResult))
    }

    /// The sequence, within `op`.
    async fn within(&self, op: &Op, identity: Option<&Identity>, removal: Removal) -> Response {
        let Removal {
            options,
            protect_override,
            forget,
            accepted,
            refusal,
        } = removal;
        if let Some(target) = protect_override {
            let now = self.dispatcher.clock().now();
            if let Err(error) =
                protect_override::record(self.auditor.as_ref(), identity, &target, now).await
            {
                return super::internal("record protect override", &error);
            }
        }
        let action = format!("dispatch {}", options.action);
        let (target_type, target_id) = (options.target_type, options.target_id.clone());
        let result = match self.dispatcher.run(Origin::Within(op), options).await {
            Ok(result) => result,
            Err(error) => return dispatch_error(&action, &error),
        };
        if result.status == ActionStatus::Failure {
            return match refusal {
                Refusal::Action => super::action_failure(&result),
                Refusal::Resource => resource_failure(&result),
            };
        }
        if let Err(error) = forget.run(&self.db).await {
            // A warning, not a degraded read: the resource really is gone, and the next snapshot
            // prunes the row anyway.
            tracing::warn!(
                target_type = %target_type,
                target_id,
                err = %error,
                "forget removed resource"
            );
        }
        super::action_accepted(&result.operation_id, accepted)
    }
}

/// The 409 for a protected `kind` (a network, volume, config or secret) removed without the
/// override.
#[must_use]
pub fn protected(kind: &str) -> Response {
    super::error(
        StatusCode::CONFLICT,
        CODE_PROTECTED,
        &format!(
            "the {kind} carries the {KEY_PRUNE_PROTECT} label; pass X-Runhold-Override: true to \
             proceed"
        ),
    )
}

/// Re-validates a resource's removability against the projection read in this request
/// (`GateSafety`): the refusal to answer when it may not be removed.
///
/// The client's check is advisory, computed from a page that may be minutes old. `unknown`
/// blocks: it means the evidence that nothing uses the resource was stale or incomplete.
///
/// `None` lets the removal proceed; a refusal is the 409 to answer: `removal_unsupported`,
/// [`CODE_IN_USE`] or [`CODE_SAFETY_UNKNOWN`].
#[must_use]
pub fn gate_safety(fields: &Fields) -> Option<Response> {
    if !fields.removal_eligible {
        let reason = fields
            .removal_blocked_reason
            .as_deref()
            .unwrap_or("Runhold does not support removing this resource");
        return Some(super::error(
            StatusCode::CONFLICT,
            super::CODE_REMOVAL_UNSUPPORTED,
            reason,
        ));
    }
    match fields.safe_to_remove {
        safe if safe == Safety::Safe.as_str() => None,
        in_use if in_use == Safety::InUse.as_str() => Some(super::error(
            StatusCode::CONFLICT,
            CODE_IN_USE,
            "the resource is still in use; remove or detach its consumers first",
        )),
        unknown if unknown == Safety::Unknown.as_str() => Some(super::error(
            StatusCode::CONFLICT,
            CODE_SAFETY_UNKNOWN,
            fields.unknown_reason.as_deref().unwrap_or(
                "Runhold cannot currently establish whether anything is using this resource",
            ),
        )),
        // An unrecognized answer is not a permission to remove anything.
        _ => Some(super::error(
            StatusCode::CONFLICT,
            CODE_SAFETY_UNKNOWN,
            "the removal-safety answer for this resource is not one Runhold understands",
        )),
    }
}

/// The node `agent_id` is bound to (`NodeIDForAgent`), for the audit row of a node-scoped
/// removal. Best-effort: an unknown agent or node leaves it empty rather than failing a removal
/// that is otherwise authorized.
pub async fn node_id_for_agent(db: &SqlitePool, agent_id: &str) -> String {
    if agent_id.is_empty() {
        return String::new();
    }
    nodes::get_node_by_agent_id(db, agent_id)
        .await
        .ok()
        .flatten()
        .map(|node| node.node_id)
        .unwrap_or_default()
}

/// A config's or a secret's prior state (`IdentityPrevState`): its name and creation time and
/// nothing else, since its content must never reach an audit event. Go marshals a map, so the
/// keys are sorted.
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct IdentityState<'row> {
    created_at: &'row str,
    name: &'row str,
}

/// A config's or a secret's name and creation time as the audit's prior state, keys sorted
/// (`IdentityPrevState`); one that cannot be built is the empty "nothing known", which must not
/// take the removal down with it.
#[must_use]
pub fn identity_prev_state(name: &str, created_at: &str) -> String {
    prev_state(&IdentityState { created_at, name })
}

/// `state` marshaled as Go's `json.Marshal` writes it, or empty when it cannot be.
#[must_use]
pub fn prev_state<T: Serialize>(state: &T) -> String {
    go_json::to_vec(state)
        .ok()
        .and_then(|bytes| String::from_utf8(bytes).ok())
        .unwrap_or_default()
}

/// An agent's refusal of a resource removal, with its own code (`writeActionFailure`): 409 for
/// a refusal the daemon explained, which is the resource's state, and 502 for an unexplained one.
fn resource_failure(result: &ActionResultPayload) -> Response {
    let failure = result.error.as_ref();
    let code = failure
        .map(|failure| &failure.code)
        .filter(|code| !code.is_empty())
        .map_or(ErrorCode::Internal.as_str(), ErrorCode::as_str);
    let message = failure
        .map(|failure| failure.message.as_str())
        .filter(|message| !message.is_empty())
        .unwrap_or("the agent could not remove the resource");
    let status = if code == ErrorCode::Internal.as_str() {
        StatusCode::BAD_GATEWAY
    } else {
        StatusCode::CONFLICT
    };
    super::error(status, code, message)
}
