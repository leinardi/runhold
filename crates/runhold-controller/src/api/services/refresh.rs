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

//! `POST /api/services/{id}/refresh-digest` (`actions.go`'s `RefreshDigest` and its refusals):
//! the same-reference digest refresh of one Swarm service, through the refresher the scheduled
//! job uses, so both behave alike.
//!
//! Infrastructure-as-code safety: the agent re-pins the service's runtime image to the checked digest of the
//! reference it already declares; the reference, its tag and every other spec field stay.

use std::time::Duration;

use http::StatusCode;
use runhold_protocol::go_text::quote;
use runhold_protocol::wire::ActionStatus;
use tokio::sync::oneshot;

use super::Handler;
use crate::api::common::{self, Mutation, Response};
use crate::db::repo::services::{self, Service};
use crate::dispatcher::{Caller, DispatchError, Origin};
use crate::hub::SendError;
use crate::image::checkmodel::STATE_SEMVER_PINNED;
use crate::maintenance::model::EligibilityClass;
use crate::maintenance::refresh::{DIGEST_REFRESH_ACTION, Evaluation, Refresher};

/// What a digest refresh's 202 says (`actionAcceptedMsgF`).
const REFRESH_ACCEPTED: &str = "service image digest refresh accepted";

impl Handler {
    /// `POST /api/services/{id}/refresh-digest` (`RefreshDigest`): resolves the remote digest,
    /// refuses a service that is not eligible, then dispatches. The override header lifts the
    /// semver-pinned and monitor gates through a forced check, never a registry failure.
    ///
    /// The dispatch, its audit row and the history row run on an operation of their own, on a
    /// task, so a client going away cancels none of them.
    pub async fn refresh_digest(&self, mutation: Mutation<'_>, service_id: &str) -> Response {
        let Some(refresher) = &self.refresher else {
            return common::error(
                StatusCode::SERVICE_UNAVAILABLE,
                "no_dispatcher",
                "this controller cannot dispatch actions",
            );
        };
        let service = match services::get_service_by_id(&self.db, service_id).await {
            Ok(Some(service)) => service,
            Ok(None) => return common::not_found(),
            Err(error) => {
                return common::internal("look up service to refresh its digest", &error);
            }
        };
        if service.agent_id.is_none() {
            return common::error(
                StatusCode::BAD_GATEWAY,
                common::CODE_NO_AGENT,
                "service has no associated agent",
            );
        }
        let evaluation = match refresher.evaluate(&service, mutation.overrides()).await {
            Ok(evaluation) => evaluation,
            Err(error) => {
                return common::internal("evaluate digest refresh eligibility", &error);
            }
        };
        if let Some(refused) = ineligible(&evaluation) {
            return refused;
        }
        let actor = mutation
            .identity
            .map(|identity| identity.actor.clone())
            .filter(|actor| !actor.is_empty())
            .unwrap_or_else(|| "unknown".to_owned());
        // From here the work is the operation's: a browser disconnect must not cancel the
        // dispatch, its audit row or the history row that records it.
        let tracker = self.reader.dispatcher.tracker();
        let op = match tracker.detach(Caller::from_identity(mutation.identity, ""), Duration::ZERO)
        {
            Ok(op) => op,
            Err(refused) => {
                return common::dispatch_error("start operation", &DispatchError::from(refused));
            }
        };
        let (done, on_done) = oneshot::channel();
        let refresher = refresher.clone();
        tracker.spawn(async move {
            let answer = refresh(
                &refresher,
                Origin::Within(&op),
                &service,
                &evaluation,
                &actor,
            )
            .await;
            let _ = done.send(answer);
            drop(op);
        });
        let action = format!("dispatch {DIGEST_REFRESH_ACTION}");
        on_done
            .await
            .unwrap_or_else(|_| common::dispatch_error(&action, &DispatchError::NoResult))
    }
}

/// The 409 code of a refresh whose agent cannot execute a pinned refresh.
const CODE_AGENT_TOO_OLD: &str = "agent_too_old";

/// The refresh within its operation, and its answer.
async fn refresh(
    refresher: &Refresher,
    origin: Origin<'_>,
    service: &Service,
    evaluation: &Evaluation,
    actor: &str,
) -> Response {
    if evaluation.class == EligibilityClass::NoRemoteDigest {
        // The override lifts policy gates, not registry failures: a refresh needs a resolved
        // digest, and a restart is the restart-only operation.
        let _ = refresher.record_skip(service, evaluation, actor).await;
        return common::error(
            StatusCode::CONFLICT,
            "no_remote_digest",
            "registry unreachable; cannot resolve remote digest — use restart for a restart-only \
             operation",
        );
    }
    let applied = refresher.apply(origin, service, evaluation, actor).await;
    let action = format!("dispatch {DIGEST_REFRESH_ACTION}");
    if let Some(error) = &applied.error {
        // Refused before the lease: nothing was sent and nothing recorded, and only an agent
        // upgrade changes the answer.
        if let DispatchError::Send {
            source: SendError::NoPinnedRefresh(_),
            ..
        } = &error.source
        {
            return common::error(
                StatusCode::CONFLICT,
                CODE_AGENT_TOO_OLD,
                "the service's agent predates the pinned digest refresh; upgrade the agent",
            );
        }
        return common::dispatch_error_as(&action, &error.source, error);
    }
    let result = &applied.result.result;
    if result.status == ActionStatus::Failure {
        return common::action_failure(result);
    }
    common::action_accepted(&result.operation_id, REFRESH_ACCEPTED)
}

/// The 409 of a class the route refuses outright (`writeIneligibleResponse`); `None` for an
/// eligible one and for one with no remote digest, which the caller handles.
fn ineligible(evaluation: &Evaluation) -> Option<Response> {
    let state = &evaluation.check.update_state;
    Some(match evaluation.class {
        EligibilityClass::Eligible | EligibilityClass::NoRemoteDigest => return None,
        EligibilityClass::DigestOnlyPinned => common::error(
            StatusCode::CONFLICT,
            "digest_only_pinned",
            "image is digest-pinned with no mutable tag; force refresh has no target",
        ),
        // A semver pin is a gate an override lifts, answered as monitor-only is; a digest pin has
        // no tag to follow at all.
        EligibilityClass::Pinned if state == STATE_SEMVER_PINNED => policy_blocked(state),
        EligibilityClass::Pinned | EligibilityClass::NotEligible => not_eligible(state),
        EligibilityClass::PolicyBlocked => policy_blocked(state),
        // Refused with or without the override: the override lifts policy, and an unknown
        // running digest is not policy but a comparison nobody could make.
        EligibilityClass::RunningDigestUnknown => common::error(
            StatusCode::CONFLICT,
            "running_digest_unknown",
            &format!(
                "service update state is {} ({}); digest refresh refused",
                quote(state),
                evaluation.check.reason
            ),
        ),
        EligibilityClass::RegistryFailure => common::error(
            StatusCode::CONFLICT,
            "not_override_eligible",
            &format!(
                "service update state is {} ({}); resolve the registry issue first",
                quote(state),
                evaluation.check.reason
            ),
        ),
    })
}

fn policy_blocked(state: &str) -> Response {
    common::error(
        StatusCode::CONFLICT,
        "policy_blocked",
        &format!(
            "service update state is {}; pass X-Runhold-Override: true to force refresh",
            quote(state)
        ),
    )
}

fn not_eligible(state: &str) -> Response {
    common::error(
        StatusCode::CONFLICT,
        "not_eligible",
        &format!(
            "service update state is {}; digest refresh not applicable",
            quote(state)
        ),
    )
}
