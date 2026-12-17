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

//! Runs the controller's actions against the local engine (`internal/agent/executor`).
//!
//! Every action is a runtime intervention the controller authorised and audits; none changes
//! what a service or stack declares. The changes themselves are `runhold_docker`'s reviewed
//! operations, which the executor only selects.

mod operations;
mod prune;

use std::sync::Arc;

use futures_util::future::BoxFuture;
use runhold_docker::{CallContext, ErrorKind, ExpectedImage, Landed, Written};
use runhold_protocol::go_json;
use runhold_protocol::go_text::quote;
use runhold_protocol::wire::{
    ActionRequestPayload, ActionResultPayload, ActionStatus, ActionType, ComposeRefreshRequest,
    ComposeRefreshResult, ErrorCode, ErrorPayload, OutputRef, REFRESH_PARAM_DIGEST,
    REFRESH_PARAM_EXPECTED_OLD_DIGEST, REFRESH_PARAM_EXPECTED_REF, RolloutKind,
    ServiceUpdateResult, UpdateLanded,
};
use tokio::sync::Mutex;

pub use self::operations::{Document, Done, Operations};
use crate::compose::cli::terminal_state_of_result;
use crate::engine::Failure;
use crate::link::Executor;

/// The largest inspect document an action result carries (`inspectSizeCap`).
const INSPECT_SIZE_CAP: usize = 256 * 1024;

/// The `stats.containers` parameter: the containers, comma-separated, so a service's
/// aggregate costs one round trip per agent rather than one per replica.
const STATS_CONTAINER_IDS: &str = "container_ids";

/// Asks the collector for an immediate inventory refresh, without waiting for it.
pub type RefreshTrigger = Arc<dyn Fn() + Send + Sync>;

/// Runs a dispatched Compose digest refresh (`ComposeRefresher`).
///
/// Not an [`Operations`] method, since it is not an engine call: it runs a bounded child process
/// with its own preflight, postcondition and terminal state.
pub trait ComposeRefresher: Send + Sync {
    /// The refresh's terminal state, a refusal included.
    ///
    /// # Errors
    ///
    /// Why the operation could not be carried out at all.
    fn refresh<'call>(
        &'call self,
        cx: &'call CallContext,
        request: Option<&'call ComposeRefreshRequest>,
    ) -> BoxFuture<'call, Result<ComposeRefreshResult, String>>;
}

/// Dispatches `action.request` payloads to the local engine (`executor.Executor`).
pub struct ActionExecutor {
    ops: Arc<dyn Operations>,
    refresh: RefreshTrigger,
    /// `None` refuses the action rather than pretending to have run it.
    compose: Option<Arc<dyn ComposeRefresher>>,
    /// One action at a time reaches the engine (decision 4), except the two
    /// [`serialized`] names.
    serial: Mutex<()>,
}

impl std::fmt::Debug for ActionExecutor {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("ActionExecutor")
            .finish_non_exhaustive()
    }
}

impl ActionExecutor {
    /// An executor over `ops`, refreshing the inventory through `refresh`.
    #[must_use]
    pub fn new(ops: Arc<dyn Operations>, refresh: RefreshTrigger) -> Self {
        Self {
            ops,
            refresh,
            compose: None,
            serial: Mutex::new(()),
        }
    }

    /// Wires the Compose digest refresh (`WithComposeRefresh`). Production wires it on every
    /// agent: whether Compose can run is the refresher's own answer, a missing plugin being a
    /// refusal with that reason.
    #[must_use]
    pub fn with_compose_refresh(mut self, refresher: Arc<dyn ComposeRefresher>) -> Self {
        self.compose = Some(refresher);
        self
    }

    /// Runs `request` and says how it went, its operation ID echoed.
    pub async fn run(
        &self,
        cx: &CallContext,
        request: &ActionRequestPayload,
    ) -> ActionResultPayload {
        let _turn = if serialized(&request.action) {
            Some(self.serial.lock().await)
        } else {
            None
        };
        let mut result = self
            .dispatch(cx, request)
            .await
            .unwrap_or_else(|message| failure(ErrorCode::Internal, message));
        result.operation_id.clone_from(&request.operation_id);
        result
    }

    /// The action's result, or the text of why it failed, which [`ActionExecutor::run`] reports
    /// as `internal`.
    async fn dispatch(
        &self,
        cx: &CallContext,
        request: &ActionRequestPayload,
    ) -> Result<ActionResultPayload, String> {
        let ops = &*self.ops;
        let target = request.target_id.as_str();
        match &request.action {
            ActionType::ContainerRestart => {
                done(ops.restart_container(cx, target).await, "restart container")
            }
            ActionType::ContainerStop => {
                done(ops.stop_container(cx, target).await, "stop container")
            }
            ActionType::ContainerRemove => {
                done(ops.remove_container(cx, target).await, "remove container")
            }
            ActionType::ServiceRestart => {
                service_update(ops.restart_service(cx, target).await, "restart service")
            }
            ActionType::ServiceRemove => {
                done(ops.remove_service(cx, target).await, "remove service")
            }
            ActionType::ServiceDigestRefresh => {
                let digest = param(request, REFRESH_PARAM_DIGEST);
                Ok(refreshed(
                    ops.refresh_service_image_digest(cx, target, digest, None)
                        .await,
                ))
            }
            ActionType::ServiceDigestRefreshPinned => {
                let expected = ExpectedImage {
                    reference: param(request, REFRESH_PARAM_EXPECTED_REF),
                    digest: param(request, REFRESH_PARAM_EXPECTED_OLD_DIGEST),
                };
                // A pin with no reference could match nothing; refusing it beats re-pinning
                // whatever the service declares now.
                if expected.reference.is_empty() {
                    return Ok(not_landed(failure(
                        ErrorCode::Internal,
                        format!("pinned refresh without {REFRESH_PARAM_EXPECTED_REF}"),
                    )));
                }
                let digest = param(request, REFRESH_PARAM_DIGEST);
                Ok(refreshed(
                    ops.refresh_service_image_digest(cx, target, digest, Some(expected))
                        .await,
                ))
            }
            ActionType::ComposeDigestRefresh => self.compose_refresh(cx, request).await,
            ActionType::NetworkRemove => {
                removal(ops.remove_network(cx, target).await, "remove network")
            }
            ActionType::VolumeRemove => {
                removal(ops.remove_volume(cx, target).await, "remove volume")
            }
            ActionType::ConfigRemove => {
                removal(ops.remove_config(cx, target).await, "remove config")
            }
            ActionType::SecretRemove => {
                removal(ops.remove_secret(cx, target).await, "remove secret")
            }
            ActionType::InventoryRefresh => {
                (self.refresh)();
                Ok(success(None))
            }
            ActionType::NodePrune => self.prune_node(cx, request).await,
            ActionType::InspectContainer => inspect(ops.inspect_container_json(cx, target).await),
            ActionType::InspectService => inspect(ops.inspect_service_json(cx, target).await),
            // The agent describes its own engine rather than asking Swarm: node inspect is
            // manager-only, and a node's inspect is always dispatched to the agent on that node.
            ActionType::InspectNode => inspect(ops.engine_inspect(cx).await),
            ActionType::InspectNetwork => inspect(ops.inspect_network_json(cx, target).await),
            ActionType::InspectVolume => inspect(ops.inspect_volume_json(cx, target).await),
            ActionType::InspectConfig => inspect(ops.inspect_config_json(cx, target).await),
            // The engine never returns a secret's value on any read, so this is metadata only.
            ActionType::InspectSecret => inspect(ops.inspect_secret_json(cx, target).await),
            ActionType::StatsContainers => self.container_stats(cx, request).await,
            // The link serves these before the executor; reaching here is a wiring mistake.
            ActionType::LogsStart
            | ActionType::LogsStop
            | ActionType::AgentLogsStart
            | ActionType::ServiceLogsStart => Ok(failure(
                ErrorCode::Internal,
                "log streaming not yet implemented".to_owned(),
            )),
            ActionType::TerminalStart | ActionType::TerminalStop => Ok(failure(
                ErrorCode::Internal,
                "terminal actions must not reach the executor".to_owned(),
            )),
            ActionType::Unknown(name) => Err(format!("unknown action {}", quote(name))),
        }
    }

    async fn container_stats(
        &self,
        cx: &CallContext,
        request: &ActionRequestPayload,
    ) -> Result<ActionResultPayload, String> {
        let ids: Vec<String> = match request.params.get(STATS_CONTAINER_IDS) {
            Some(raw) if !raw.is_empty() => raw.split(',').map(str::to_owned).collect(),
            _ => Vec::new(),
        };
        let samples = self
            .ops
            .container_stats(cx, &ids)
            .await
            .map_err(|error| format!("container stats: {error}"))?;
        // Go's client answers no IDs with a nil slice, which encodes as `null`.
        let encoded = if samples.is_empty() {
            b"null".to_vec()
        } else {
            go_json::to_vec(&samples)
                .map_err(|error| format!("marshal container stats: {error}"))?
        };
        Ok(success(Some(encoded)))
    }

    /// A real run computes its plan first, and runs only if that succeeded.
    async fn prune_node(
        &self,
        cx: &CallContext,
        request: &ActionRequestPayload,
    ) -> Result<ActionResultPayload, String> {
        let policy = prune::policy(&request.params)
            .map_err(|error| format!("parse prune policy: {error}"))?;
        let plan = if policy.dry_run {
            None
        } else {
            let plan_policy = runhold_docker::PrunePolicy {
                dry_run: true,
                ..policy
            };
            let plan = self
                .ops
                .prune_node(cx, plan_policy)
                .await
                .map_err(|error| format!("compute prune plan: {error}"))?;
            Some(plan)
        };
        let result = self
            .ops
            .prune_node(cx, policy)
            .await
            .map_err(|error| format!("prune node: {error}"))?;
        let encoded = go_json::to_vec(&prune::Envelope { plan, result })
            .map_err(|error| format!("marshal prune result: {error}"))?;
        Ok(success(Some(encoded)))
    }
}

impl ActionExecutor {
    /// Runs a Compose digest refresh (`dispatchComposeRefresh`). The status is read from the
    /// result rather than decided here: `partial` is both "some instances refreshed" and "the
    /// agent could not tell", and only the result can say which.
    async fn compose_refresh(
        &self,
        cx: &CallContext,
        request: &ActionRequestPayload,
    ) -> Result<ActionResultPayload, String> {
        let Some(compose) = &self.compose else {
            return Ok(failure(
                ErrorCode::Internal,
                "this agent cannot run Compose refreshes".to_owned(),
            ));
        };
        let result = compose
            .refresh(cx, request.compose_refresh.as_ref())
            .await
            .map_err(|error| format!("compose digest refresh: {error}"))?;
        // A determination this build cannot resolve is not a success: the controller records it
        // as indeterminate, and `partial` claims no more than that.
        let status =
            terminal_state_of_result(&result).map_or(ActionStatus::Partial, |state| state.status);
        Ok(ActionResultPayload {
            status,
            compose_refresh: Some(result),
            ..ActionResultPayload::default()
        })
    }
}

impl Executor for ActionExecutor {
    fn execute<'call>(
        &'call self,
        cx: &'call CallContext,
        request: ActionRequestPayload,
    ) -> BoxFuture<'call, ActionResultPayload> {
        Box::pin(async move { self.run(cx, &request).await })
    }
}

/// Whether the action takes the executor's mutex. Stats is a read, and deliberately slow (the
/// engine answers after a second collection cycle); a Compose refresh can run for minutes and
/// refuses a duplicate of itself outright. Holding the mutex for either would park every restart
/// and removal on the node behind it.
fn serialized(action: &ActionType) -> bool {
    !matches!(
        action,
        ActionType::StatsContainers | ActionType::ComposeDigestRefresh
    )
}

fn success(inline: Option<Vec<u8>>) -> ActionResultPayload {
    ActionResultPayload {
        status: ActionStatus::Success,
        output_ref: inline.map(|inline| OutputRef {
            inline,
            ..OutputRef::default()
        }),
        ..ActionResultPayload::default()
    }
}

fn failure(code: ErrorCode, message: String) -> ActionResultPayload {
    ActionResultPayload {
        status: ActionStatus::Failure,
        error: Some(ErrorPayload { code, message }),
        ..ActionResultPayload::default()
    }
}

/// A change that either happened or failed.
fn done(outcome: Result<(), Failure>, action: &str) -> Result<ActionResultPayload, String> {
    outcome
        .map(|()| success(None))
        .map_err(|error| format!("{action}: {error}"))
}

/// A removal: one Runhold does not support is its own code (`removalResult`). Nothing was
/// attempted and retrying cannot change it, so it is a policy answer the operator reads verbatim,
/// not an internal error. A daemon refusing a removal (still in use) is an ordinary failure.
fn removal(outcome: Result<(), Failure>, action: &str) -> Result<ActionResultPayload, String> {
    refusable(
        outcome,
        action,
        ErrorKind::RemovalUnsupported,
        ErrorCode::RemovalUnsupported,
    )
}

/// A service restart or digest refresh: one refused before it reached the engine is its own code
/// (`serviceUpdateResult`), for the reasons [`removal`] gives.
fn service_update(
    outcome: Result<(), Failure>,
    action: &str,
) -> Result<ActionResultPayload, String> {
    refusable(
        outcome,
        action,
        ErrorKind::ServiceUpdateUnsupported,
        ErrorCode::ServiceUpdateUnsupported,
    )
}

/// A digest refresh, plain or pinned: on success what it wrote, so the controller can wait for
/// the rollout or know there is none; on failure whether the update may have landed anyway. A
/// spec redeployed since the controller checked it, and one Runhold cannot update, keep their own
/// codes, which the controller reads as a skip rather than a failure.
fn refreshed(outcome: Result<Written, Failure>) -> ActionResultPayload {
    let error = match outcome {
        Ok(written) => {
            return ActionResultPayload {
                service_update: Some(ServiceUpdateResult {
                    written_at_version: Some(written.at_version),
                    old_image: written.old_image,
                    new_image: written.new_image,
                    rollout: match written.rollout {
                        runhold_docker::RolloutKind::Rolling => RolloutKind::Rolling,
                        runhold_docker::RolloutKind::None => RolloutKind::None,
                    },
                    ..ServiceUpdateResult::default()
                }),
                ..success(None)
            };
        }
        Err(error) => error,
    };
    let landed = match error.landed() {
        Landed::No => UpdateLanded::No,
        Landed::Unknown => UpdateLanded::Maybe,
    };
    let result = if error.kind() == ErrorKind::SpecChanged {
        failure(ErrorCode::SpecChanged, error.to_string())
    } else if error.kind() == ErrorKind::ServiceUpdateUnsupported {
        failure(ErrorCode::ServiceUpdateUnsupported, error.to_string())
    } else {
        failure(
            ErrorCode::Internal,
            format!("refresh service image digest: {error}"),
        )
    };
    ActionResultPayload {
        service_update: Some(ServiceUpdateResult {
            landed,
            ..ServiceUpdateResult::default()
        }),
        ..result
    }
}

/// A refresh refused before anything was sent.
fn not_landed(result: ActionResultPayload) -> ActionResultPayload {
    ActionResultPayload {
        service_update: Some(ServiceUpdateResult {
            landed: UpdateLanded::No,
            ..ServiceUpdateResult::default()
        }),
        ..result
    }
}

/// A request parameter, empty when absent.
fn param<'request>(request: &'request ActionRequestPayload, key: &str) -> &'request str {
    request.params.get(key).map_or("", String::as_str)
}

fn refusable(
    outcome: Result<(), Failure>,
    action: &str,
    refused: ErrorKind,
    code: ErrorCode,
) -> Result<ActionResultPayload, String> {
    match outcome {
        Err(error) if error.kind() == refused => Ok(failure(code, error.to_string())),
        outcome => done(outcome, action),
    }
}

/// An inspect document inline, or `too_large` past [`INSPECT_SIZE_CAP`] (`inspectJSON`).
fn inspect(outcome: Result<Vec<u8>, Failure>) -> Result<ActionResultPayload, String> {
    let document = outcome.map_err(|error| format!("inspect: {error}"))?;
    if document.len() > INSPECT_SIZE_CAP {
        return Ok(failure(
            ErrorCode::TooLarge,
            format!(
                "inspect payload {} bytes exceeds {INSPECT_SIZE_CAP} byte cap",
                document.len()
            ),
        ));
    }
    Ok(success(Some(document)))
}

#[cfg(test)]
mod tests;
