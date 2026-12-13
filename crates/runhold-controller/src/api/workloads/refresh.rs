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

//! `POST /api/workloads/{id}/refresh-digest` for a Compose workload (`refresh.go`).
//!
//! The operation is long (a cold pull takes minutes), so the request does not wait for it; what
//! it does is every check the controller's own state can answer, so the operator gets a real
//! answer now. None is trusted by the agent, which makes each again on the node right before the
//! command runs.
//!
//! Infrastructure-as-code safety: the agent re-pulls the reference the service already declares and recreates its
//! running instances; no Compose file, tag or setting is written.

use std::time::Duration;

use http::StatusCode;
use runhold_protocol::wire::{
    ActionResultPayload, ActionType, COMPOSE_REFRESH_REQUEST_VERSION, ComposeRefreshRequest,
};
use serde::Serialize;
use service_kit::tokio_util::sync::CancellationToken;

use super::Handler;
use crate::api::common::{self, Response};
use crate::audit::{
    AuditResult, Event as AuditEvent, Outcome, ReasonOutcome, ReasonPhase, ReasonSlug, TargetType,
};
use crate::auth::identity::Identity;
use crate::compose_plan;
use crate::db::repo::containers::Container;
use crate::dispatcher::{
    COMPOSE_REFRESH_TIMEOUT, Caller, Dispatcher, Options, Origin, OutcomeFn, operation_budget_for,
};
use crate::inventory::workload_id::{self, WorkloadId};
use crate::maintenance::model::{ComposeSettlement, DispatchRecord, TargetRef, compose_outcome_of};
use crate::maintenance::refresh::Refresher;
use crate::maintenance::runner::ACTION_REFRESH_SKIPPED;
use crate::maintenance::self_targets;
use crate::projections::workloads::Snapshot;

#[cfg(test)]
mod tests;

/// The bound of the history write, the last thing the operation does (`historyWriteTimeout`).
const HISTORY_WRITE_TIMEOUT: Duration = Duration::from_secs(10);

/// What the route dispatches and settles through.
#[derive(Debug, Clone)]
pub(super) struct Refresh {
    pub(super) dispatcher: Dispatcher,
    pub(super) refresher: Refresher,
}

/// The whole refresh's budget (`composeRefreshOperationBudget`): the dispatcher's for this
/// action plus the history write after it, still under the intent expiry (14m + 30s + 10s against
/// 15m), so the sweep never settles a refresh that is live.
fn operation_budget() -> Duration {
    operation_budget_for(COMPOSE_REFRESH_TIMEOUT) + HISTORY_WRITE_TIMEOUT
}

/// The 202 body (`refreshAcceptedJSON`): what was accepted, and the command it will run, from the
/// builder the confirmation dialog showed, so the two cannot describe different operations.
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct AcceptedJson<'plan> {
    operation_id: &'plan str,
    status: &'static str,
    message: &'static str,
    #[serde(skip_serializing_if = "<[String]>::is_empty")]
    command: &'plan [String],
}

/// Everything a dispatch needs, from one consistent read (`refreshPlan`).
struct Plan {
    target: TargetRef,
    agent_id: String,
    node_id: String,
    request: ComposeRefreshRequest,
    image_ref: String,
    old_digest: String,
    command: Vec<String>,
    /// One instance the refresh covers, which the re-check after it is built from.
    instance: Container,
    /// Every instance the refresh covers, by container ID.
    instance_ids: Vec<String>,
}

impl Handler {
    /// `POST /api/workloads/{id}/refresh-digest` (`RefreshDigest`). The claim (the quarantine
    /// and the lease) is taken before answering, since "accepted" for an operation refused before
    /// it started would be worse than nothing; only the agent round trip runs after the answer.
    pub async fn refresh_digest(&self, identity: Option<&Identity>, id: &str) -> Response {
        // A Swarm service has its own route and operation; a standalone container has no
        // declared image to refresh against.
        let Ok(wanted @ WorkloadId::Compose { .. }) = workload_id::parse(id) else {
            return common::error(
                StatusCode::BAD_REQUEST,
                "unsupported_target",
                "digest refresh through this endpoint is for Compose workloads only",
            );
        };
        let Some(refresh) = &self.refresh else {
            return common::error(
                StatusCode::SERVICE_UNAVAILABLE,
                "no_dispatcher",
                "this controller cannot dispatch actions",
            );
        };
        let plan = match self.plan_refresh(&wanted).await {
            Ok(plan) => plan,
            Err(refused) => return *refused,
        };
        if let Err(refused) = self.refuse_self(identity, &plan).await {
            return *refused;
        }
        let actor = identity
            .map(|identity| identity.actor.clone())
            .filter(|actor| !actor.is_empty())
            .unwrap_or_else(|| "unknown".to_owned());
        // One operation owns the whole refresh: the claim, the wait and the history row, which
        // is written after the dispatcher returns.
        let tracker = refresh.dispatcher.tracker();
        let op = match tracker.detach(Caller::from_identity(identity, ""), operation_budget()) {
            Ok(op) => op,
            Err(refused) => {
                return common::dispatch_error("start operation", &refused.into());
            }
        };
        let action = format!("dispatch {}", ActionType::ComposeDigestRefresh);
        let pending = match refresh
            .dispatcher
            .begin(Origin::Within(&op), dispatch_options(&plan))
            .await
        {
            Ok(pending) => pending,
            // Nothing was claimed: the operation ends here.
            Err(error) => return common::dispatch_error(&action, &error),
        };
        let operation_id = pending.operation_id.clone();
        let response = common::accepted(
            &operation_id,
            &AcceptedJson {
                operation_id: &operation_id,
                status: "accepted",
                message: "compose digest refresh accepted",
                command: &plan.command,
            },
        );
        let refresher = refresh.refresher.clone();
        let started_at = refresh.dispatcher.clock().now();
        tracker.spawn(async move {
            // The operation ends after the history row, the one write nothing retries.
            let answer = pending.wait().await;
            if let Err(error) = &answer {
                // The request is gone: this line is the only place a refusal that never reached
                // the node is visible as it happens; the history row records it durably.
                tracing::warn!(target_id = %plan.target.id, err = %error, "compose refresh dispatch");
            }
            let settlement = ComposeSettlement {
                record: DispatchRecord {
                    target: plan.target.clone(),
                    image_ref: plan.image_ref.clone(),
                    old_digest: plan.old_digest.clone(),
                    actor,
                    started_at,
                    answer,
                },
                instance: Some(plan.instance.clone()),
            };
            // Nothing cuts a refresh from the API short: the shutdown waits for its operation.
            let never = CancellationToken::new();
            if let Err(error) = refresher.settle_compose_refresh(&settlement, &never).await {
                tracing::warn!(
                    target_id = %plan.target.id,
                    err = %error,
                    "record compose refresh history"
                );
            }
            drop(op);
        });
        response
    }

    /// The workload and everything the dispatch needs, from the snapshot the list reads, or why
    /// not (`planRefresh` and `buildPlan`): the instances, their image, the agent and its
    /// capability are four facts about one moment.
    async fn plan_refresh(&self, wanted: &WorkloadId) -> Result<Plan, Box<Response>> {
        let WorkloadId::Compose {
            agent_id,
            project,
            service,
        } = wanted
        else {
            return Err(Box::new(common::not_found()));
        };
        let snapshot = Snapshot::read(&self.db).await.map_err(|error| {
            common::log_failure("read workloads for compose refresh", &error);
            Box::new(common::error(
                StatusCode::INTERNAL_SERVER_ERROR,
                "internal_error",
                "read workloads",
            ))
        })?;
        let all = self.project(&snapshot);
        let found = all
            .iter()
            .find(|workload| workload_id::parse(&workload.id).is_ok_and(|id| &id == wanted))
            .ok_or_else(|| {
                Box::new(common::error(
                    StatusCode::NOT_FOUND,
                    "not_found",
                    "workload not found",
                ))
            })?;
        if !found.refresh_blocked_reason.is_empty() {
            // The sentence the workload carries, so the API and the UI agree on why.
            return Err(Box::new(common::error(
                StatusCode::CONFLICT,
                "refresh_blocked",
                &found.refresh_blocked_reason,
            )));
        }
        let instances = compose_plan::instances(snapshot.containers(), agent_id, project, service);
        let Some(&instance) = instances.first() else {
            return Err(Box::new(common::error(
                StatusCode::NOT_FOUND,
                "not_found",
                "workload has no instances",
            )));
        };
        let facts = found.registry_facts();
        if found.platform().is_empty() || facts.registry_host.is_empty() {
            return Err(Box::new(common::error(
                StatusCode::CONFLICT,
                "platform_unknown",
                "the engine did not report one platform and registry for this workload, so the \
                 image check it was made against cannot be tied to what is running",
            )));
        }
        // The facts the availability decision was made from, carried rather than re-derived.
        let binding = compose_plan::binding(instance, &facts);
        let capabilities = compose_plan::capabilities(&snapshot.compose_rows.agents);
        let command = compose_plan::command(
            compose_plan::project_invocation(capabilities.get(agent_id), project),
            project,
            service,
            instances.len(),
        )
        .unwrap_or_default();
        Ok(Plan {
            target: TargetRef {
                target_type: TargetType::ComposeService,
                id: found.id.clone(),
                name: format!("{project}/{service}"),
            },
            agent_id: agent_id.clone(),
            node_id: instance.node_id.clone().unwrap_or_default(),
            request: ComposeRefreshRequest {
                version: COMPOSE_REFRESH_REQUEST_VERSION,
                project: project.clone(),
                service: service.clone(),
                binding,
            },
            image_ref: instance.image_ref.clone(),
            old_digest: instance.image_digest.clone().unwrap_or_default(),
            command,
            instance: instance.clone(),
            instance_ids: instances
                .iter()
                .map(|cont| cont.container_id.clone())
                .collect(),
        })
    }
}

impl Handler {
    /// Refuses a refresh of a workload that holds Runhold itself, or whose agent never said what
    /// it runs as (maintenance.md §10.14): the agent would refuse the first too, and the
    /// controller's own container is one only it can name. The refusal is recorded as the
    /// runner's `refresh.skipped` row, so an attempt leaves a trace though nothing was claimed. A
    /// failed resolution refuses rather than risk replacing the process that would settle it.
    async fn refuse_self(
        &self,
        identity: Option<&Identity>,
        plan: &Plan,
    ) -> Result<(), Box<Response>> {
        let resolved =
            self_targets::resolve(&self.db, self.presence.as_deref(), &self.self_identity)
                .await
                .map_err(|error| {
                    common::log_failure("resolve Runhold's own services", &error);
                    Box::new(common::error(
                        StatusCode::INTERNAL_SERVER_ERROR,
                        "internal_error",
                        "resolve Runhold's own services",
                    ))
                })?;
        let message = if resolved.holds_compose_self(plan.instance_ids.iter().map(String::as_str)) {
            "this workload runs Runhold itself, and a refresh must not replace the process \
             carrying it out"
        } else if resolved.controller_unidentified {
            self_targets::CONTROLLER_UNIDENTIFIED
        } else if !resolved.known_agents.contains(&plan.agent_id) {
            "agent too old to prove it is not refreshing itself"
        } else {
            return Ok(());
        };
        self.record_self_refusal(identity, plan, message).await;
        Err(Box::new(common::error(
            StatusCode::CONFLICT,
            "self_refresh",
            message,
        )))
    }

    /// The `refresh.skipped` row of a refused self-refresh. A failed write is logged: the
    /// refusal stands either way, and nothing was claimed or dispatched.
    async fn record_self_refusal(&self, identity: Option<&Identity>, plan: &Plan, message: &str) {
        let Some(auditor) = &self.auditor else {
            return;
        };
        let caller = Caller::from_identity(identity, "");
        let now = self.clock.now();
        let mut event = AuditEvent {
            operation_id: String::new(),
            run_id: String::new(),
            trigger: caller.trigger,
            actor: caller.actor,
            target_type: plan.target.target_type,
            target_id: plan.target.id.clone(),
            target_name: plan.target.name.clone(),
            node_id: plan.node_id.clone(),
            action: ACTION_REFRESH_SKIPPED.to_owned(),
            prev_state: String::new(),
            result: AuditResult::Success,
            error_details: message.to_owned(),
            started_at: now,
            ended_at: Some(now),
            outcome: Some(Outcome::Reason(ReasonOutcome {
                phase: ReasonPhase::Preflight,
                reason: ReasonSlug::SelfRefresh,
                registry_host: String::new(),
            })),
        };
        if let Err(error) = auditor.record(&mut event).await {
            tracing::warn!(target_id = %plan.target.id, err = %error, "record refused self-refresh");
        }
    }
}

/// How a Compose refresh is dispatched (`dispatchOptions`): its own action and target type, an
/// action budget well above the agent's own, so the agent decides when it is over, and a
/// quarantine for an outcome nobody can account for, since `up` creates and recreates.
fn dispatch_options(plan: &Plan) -> Options {
    let outcome_fn: OutcomeFn = std::sync::Arc::new(|result: &ActionResultPayload| {
        compose_outcome_of(Some(result)).map_err(|error| error.to_string())
    });
    Options {
        target_name: plan.target.name.clone(),
        node_id: plan.node_id.clone(),
        compose_refresh: Some(plan.request.clone()),
        timeout: COMPOSE_REFRESH_TIMEOUT,
        quarantine_on_indeterminate: true,
        outcome_fn: Some(outcome_fn),
        ..Options::new(
            &plan.agent_id,
            ActionType::ComposeDigestRefresh,
            TargetType::ComposeService,
            &plan.target.id,
        )
    }
}
