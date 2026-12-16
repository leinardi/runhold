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

//! Dispatching and recording a refresh (`refresh.go`'s `Apply`, `RecordDispatch`, `RecordSkip`
//! and `publishOutcome`): one history writer for every refresh, Swarm or Compose, manual or
//! scheduled, so two surfaces never disagree about the same operation.

use std::collections::BTreeMap;

use jiff::Timestamp;
use runhold_protocol::go_text::quote;
use runhold_protocol::image::digest_of;
use runhold_protocol::wire::{
    ActionResultPayload, ActionType, REFRESH_PARAM_DIGEST, REFRESH_PARAM_EXPECTED_OLD_DIGEST,
    REFRESH_PARAM_EXPECTED_REF,
};
use serde::Serialize;
use service_kit::tokio_util::sync::CancellationToken;

use super::{Dispatch, Evaluation, Refresher};
use crate::audit::{DigestChange, Outcome, TargetType};
use crate::db::repo::action_lifecycle::IntentParams;
use crate::db::repo::image_update_history::{ImageUpdateHistory, insert_image_update_run};
use crate::db::repo::ops_workset::RolloutArm;
use crate::db::repo::services::Service;
use crate::dispatcher::{DispatchError, Options, Origin};
use crate::eventbus::{Event, EventType};
use crate::maintenance::model::{
    DispatchRecord, OUTCOME_APPLIED, OUTCOME_SKIPPED, TargetRef, needs_attention,
    outcome_of_dispatch,
};

/// The action a Swarm digest refresh is audited under (`DigestRefreshAction`), named by the route
/// that reports on it so the two cannot drift. It is sent as
/// [`ActionType::ServiceDigestRefreshPinned`], which the dispatcher audits under this name.
pub const DIGEST_REFRESH_ACTION: ActionType = ActionType::ServiceDigestRefresh;
/// A Swarm refresh's parameters, pinned to the spec its evaluation checked: a service redeployed
/// since, under another tag or digest, is refused by the agent rather than re-pinned.
fn pinned_params(service: &Service, remote: &str, old_digest: &str) -> BTreeMap<String, String> {
    BTreeMap::from([
        (REFRESH_PARAM_DIGEST.to_owned(), remote.to_owned()),
        (
            REFRESH_PARAM_EXPECTED_REF.to_owned(),
            runhold_protocol::image::base_ref_of(service.spec_ref()),
        ),
        (
            REFRESH_PARAM_EXPECTED_OLD_DIGEST.to_owned(),
            old_digest.to_owned(),
        ),
    ])
}

/// The failure class of a skip the registry caused (`failureClassNoRemoteDigest`).
const FAILURE_CLASS_NO_REMOTE_DIGEST: &str = "no_remote_digest";
/// The failure class of a refresh that needs attention and names none (`failureClassRefreshError`).
const FAILURE_CLASS_REFRESH_ERROR: &str = "refresh_error";

/// What [`Refresher::apply`] observed (`ApplyResult`).
#[derive(Debug, Clone, Default)]
pub struct ApplyResult {
    /// One of the five durable outcomes.
    pub outcome: &'static str,
    /// The agent's answer; empty when the dispatch ended without one.
    pub result: ActionResultPayload,
    /// The digest the reference now resolves to, only for `applied`: a timeout may well have
    /// landed it, and reporting it would turn "may have" into a record saying it did.
    pub new_digest: String,
}

/// A refresh whose dispatch failed (`dispatch digest refresh for service %q: %w`).
#[derive(Debug, thiserror::Error)]
#[error("dispatch digest refresh for service {}: {source}", quote(.service_id))]
pub struct ApplyError {
    /// The service.
    pub service_id: String,
    /// The dispatcher's own error, which the route classifies.
    #[source]
    pub source: DispatchError,
}

/// How an applied refresh ended: what was observed, and the dispatch's error when there is one
/// (Go's `(ApplyResult, error)`, both read by the run report).
#[derive(Debug)]
pub struct Applied {
    /// What was observed.
    pub result: ApplyResult,
    /// The dispatch's failure, if any.
    pub error: Option<ApplyError>,
}

/// Whether `answer` leaves nothing to record now: never sent, or handed to the next start's
/// reconciliation, which records what it finds.
const fn unrecorded(answer: &Result<ActionResultPayload, DispatchError>) -> bool {
    matches!(
        answer,
        Err(DispatchError::NotSent
            | DispatchError::NotSentUnreleased { .. }
            | DispatchError::HandedOff { .. })
    )
}

/// `dispatch`'s answer, or `context canceled` once `cancel` fires (Go's dispatch on a cancelled
/// context). Checked first, so a run cancelled before it dispatches sends nothing; a dispatch
/// already sent goes on settling in the dispatcher's own operation, which a dropped wait never
/// abandons.
pub(crate) async fn run_until(
    dispatch: &dyn Dispatch,
    origin: Origin<'_>,
    options: Options,
    cancel: &CancellationToken,
) -> Result<ActionResultPayload, DispatchError> {
    // A request that never left answers NotSent, which records nothing as if it had timed out.
    dispatch.run_until(origin, options, cancel).await
}

/// The dispatch of a Swarm refresh of `service` to `remote`, pinned to the spec its evaluation
/// checked, its rollout armed when `track_rollout`.
fn refresh_options(
    service: &Service,
    remote: &str,
    old_digest: &str,
    track_rollout: bool,
) -> Options {
    let expected_ref = runhold_protocol::image::base_ref_of(service.spec_ref());
    Options {
        target_name: service.name.clone(),
        prev_state: refresh_prev_state(service),
        params: pinned_params(service, remote, old_digest),
        // Kept with the lease, so a controller restart that loses the answer can still
        // confirm the refresh from the service's spec (maintenance.md §10.14).
        intent_params: Some(IntentParams {
            digest: remote.to_owned(),
            expected_ref: expected_ref.clone(),
        }),
        // A Swarm refresh answers with a bare success, so what it did is what was asked: the
        // reference now resolves to the checked digest. The dispatcher discards it on a timeout
        // or a failure, where the move can no longer be claimed.
        outcome: Some(Outcome::digest_refresh(
            DigestChange::Refreshed,
            old_digest,
            remote,
            None,
        )),
        // What the spec declares now and what the refresh writes, so a rollout can be attributed
        // even when the agent's answer is lost.
        rollout: track_rollout.then(|| RolloutArm {
            old_image: service.spec_ref().to_owned(),
            new_image: format!("{expected_ref}@{remote}"),
        }),
        ..Options::new(
            service.agent_id.as_deref().unwrap_or_default(),
            ActionType::ServiceDigestRefreshPinned,
            TargetType::Service,
            &service.service_id,
        )
    }
}

/// The fields of a service a refresh's audit row records (`buildRefreshPrevState`).
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct PrevState<'row> {
    name: &'row str,
    image_ref: &'row str,
    #[serde(skip_serializing_if = "str::is_empty")]
    image_digest: &'row str,
}

impl Refresher {
    /// Dispatches the same-reference digest refresh of an eligible `service` to its agent and
    /// records the attempt (`Apply`): the history row, the counters and the announcement. Only
    /// for [`crate::maintenance::model::EligibilityClass::Eligible`], whose remote digest is
    /// never empty.
    pub async fn apply(
        &self,
        origin: Origin<'_>,
        service: &Service,
        evaluation: &Evaluation,
        actor: &str,
    ) -> Applied {
        self.apply_until(
            origin,
            service,
            evaluation,
            actor,
            &CancellationToken::new(),
            false,
        )
        .await
    }

    /// [`Refresher::apply`] for a run that `cancel` can end (Go's context): a dispatch the
    /// cancellation cuts short reads as `context canceled`, an unresolved outcome, and its history
    /// row is not written, as Go's insert fails on the cancelled context, but its counters and its
    /// announcement are, as Go's are. `track_rollout` arms the lease's rollout tracking: the
    /// image the spec declares now and the one the refresh writes.
    pub async fn apply_until(
        &self,
        origin: Origin<'_>,
        service: &Service,
        evaluation: &Evaluation,
        actor: &str,
        cancel: &CancellationToken,
        track_rollout: bool,
    ) -> Applied {
        let old_digest = service.image_digest.clone().unwrap_or_default();
        let remote = &evaluation.check.remote_digest;
        let started_at = self.inner.clock.now();
        let options = refresh_options(service, remote, &old_digest, track_rollout);
        let answer = run_until(self.inner.dispatch.as_ref(), origin, options, cancel).await;
        // Never sent, or handed to the next start's reconciliation, which records what it finds:
        // a row or an event now would report an outcome nobody knows yet.
        let unrecorded = unrecorded(&answer);
        let outcome = outcome_of_dispatch(answer.as_ref());
        let attention = needs_attention(outcome);
        let failure_detail = if outcome == OUTCOME_APPLIED {
            String::new()
        } else {
            match &answer {
                Err(error) => error.to_string(),
                Ok(result) => result
                    .error
                    .as_ref()
                    .map(|failure| failure.message.clone())
                    .unwrap_or_default(),
            }
        };
        if !unrecorded {
            self.inner.metrics.record_digest_refresh(attention);
        }
        let failure_class = attention.then(|| {
            if evaluation.check.failure_class.is_empty() {
                FAILURE_CLASS_REFRESH_ERROR.to_owned()
            } else {
                evaluation.check.failure_class.clone()
            }
        });
        let target = TargetRef::service(service);
        // A history failure is logged and never fails the request: the refresh succeeded or
        // failed whether or not its record was kept.
        let row = ImageUpdateHistory {
            id: uuid::Uuid::new_v4().to_string(),
            target_type: target.target_type.as_str().to_owned(),
            target_id: target.id.clone(),
            target_name: some(&target.name),
            image_ref: service.image_ref.clone(),
            old_digest: service.image_digest.clone(),
            // Only when the refresh is known to have landed it: a timeout may have, and writing it
            // would turn "may have" into a record saying it did.
            new_digest: (outcome == OUTCOME_APPLIED).then(|| remote.clone()),
            outcome: outcome.to_owned(),
            failure_class,
            failure_detail: some(&failure_detail),
            actor: actor.to_owned(),
            started_at: started_at.as_second(),
            finished_at: Some(self.inner.clock.now().as_second()),
        };
        // Recorded even when the run was cancelled, once the refresh was sent: its history row is
        // how the next run and an operator learn what it did.
        if !unrecorded {
            if let Err(error) = insert_image_update_run(&self.inner.db, &row).await {
                tracing::warn!(service = %service.service_id, err = %error, "record refresh history");
            }
            self.publish_outcome(&target, &service.image_ref, outcome, actor);
        }
        let (result, error) = match answer {
            Ok(result) => (result, None),
            Err(source) => (
                ActionResultPayload::default(),
                Some(ApplyError {
                    service_id: service.service_id.clone(),
                    source,
                }),
            ),
        };
        Applied {
            result: ApplyResult {
                outcome,
                result,
                new_digest: if outcome == OUTCOME_APPLIED {
                    remote.clone()
                } else {
                    String::new()
                },
            },
            error,
        }
    }

    /// Writes the history row and the announcement of a refresh someone else dispatched
    /// (`RecordDispatch`): the outcome from the mapping the Swarm path uses, so an unresolved one
    /// is `timeout` here too, and the digest only when the agent observed one. Both digests are
    /// stored bare, as every other refresh records them.
    ///
    /// # Errors
    ///
    /// The history insert's failure.
    pub async fn record_dispatch(&self, record: &DispatchRecord) -> Result<(), sqlx::Error> {
        let outcome = outcome_of_dispatch(record.answer.as_ref());
        let compose = record
            .answer
            .as_ref()
            .ok()
            .and_then(|result| result.compose_refresh.as_ref());
        let new_digest = compose
            .map(|compose| digest_of(&compose.digest))
            .filter(|digest| !digest.is_empty())
            .map(str::to_owned);
        let old_digest = digest_of(&record.old_digest);
        let detail = dispatch_detail(record);
        let started_at = if record.started_at == Timestamp::UNIX_EPOCH {
            self.inner.clock.now()
        } else {
            record.started_at
        };
        let attention = needs_attention(outcome);
        self.inner.metrics.record_digest_refresh(attention);
        let failure_class = attention.then(|| {
            compose
                .map(|compose| compose.failure.clone())
                .filter(|failure| !failure.is_empty())
                .unwrap_or_else(|| FAILURE_CLASS_REFRESH_ERROR.to_owned())
        });
        let row = ImageUpdateHistory {
            id: uuid::Uuid::new_v4().to_string(),
            target_type: record.target.target_type.as_str().to_owned(),
            target_id: record.target.id.clone(),
            target_name: some(&record.target.name),
            image_ref: record.image_ref.clone(),
            old_digest: some(old_digest),
            new_digest,
            outcome: outcome.to_owned(),
            failure_class,
            failure_detail: some(&detail),
            actor: record.actor.clone(),
            started_at: started_at.as_second(),
            finished_at: Some(self.inner.clock.now().as_second()),
        };
        insert_image_update_run(&self.inner.db, &row).await?;
        self.publish_outcome(&record.target, &record.image_ref, outcome, &record.actor);
        Ok(())
    }

    /// Records a refresh that could not proceed because the registry could not resolve a remote
    /// digest (`RecordSkip`); it never dispatches.
    ///
    /// # Errors
    ///
    /// The history insert's failure.
    pub async fn record_skip(
        &self,
        service: &Service,
        evaluation: &Evaluation,
        actor: &str,
    ) -> Result<(), sqlx::Error> {
        let started_at = self.inner.clock.now();
        let failure_class = if evaluation.check.failure_class.is_empty() {
            FAILURE_CLASS_NO_REMOTE_DIGEST.to_owned()
        } else {
            evaluation.check.failure_class.clone()
        };
        let target = TargetRef::service(service);
        let row = ImageUpdateHistory {
            id: uuid::Uuid::new_v4().to_string(),
            target_type: target.target_type.as_str().to_owned(),
            target_id: target.id.clone(),
            target_name: some(&target.name),
            image_ref: service.image_ref.clone(),
            old_digest: service.image_digest.clone(),
            new_digest: None,
            outcome: OUTCOME_SKIPPED.to_owned(),
            failure_class: Some(failure_class),
            failure_detail: Some(
                "registry unreachable; remote digest could not be resolved".to_owned(),
            ),
            actor: actor.to_owned(),
            started_at: started_at.as_second(),
            finished_at: Some(self.inner.clock.now().as_second()),
        };
        insert_image_update_run(&self.inner.db, &row).await
    }

    /// One announcement per outcome family (`publishOutcome`): anything that needs attention is
    /// a failure, with the outcome in the payload; `serviceId` only for a target that has one.
    fn publish_outcome(&self, target: &TargetRef, image_ref: &str, outcome: &str, actor: &str) {
        let Some(bus) = &self.inner.bus else {
            return;
        };
        let event_type = if needs_attention(outcome) {
            EventType::DigestRefreshFailed
        } else if outcome == OUTCOME_SKIPPED {
            EventType::DigestRefreshSkipped
        } else {
            EventType::DigestRefreshApplied
        };
        let mut payload = BTreeMap::from([
            ("targetType", target.target_type.as_str().to_owned()),
            ("targetId", target.id.clone()),
            ("targetName", target.name.clone()),
            ("imageRef", image_ref.to_owned()),
            ("outcome", outcome.to_owned()),
            ("actor", actor.to_owned()),
        ]);
        let service_id = target.service_id();
        if !service_id.is_empty() {
            payload.insert("serviceId", service_id.to_owned());
        }
        bus.publish(&Event::new(event_type, payload));
    }
}

/// The sentence a history row carries (`dispatchDetail`), from closed vocabularies and
/// Runhold's own error text only, never the Compose CLI's output.
fn dispatch_detail(record: &DispatchRecord) -> String {
    let result = match &record.answer {
        Ok(result) => result,
        Err(error) => {
            return error.to_string();
        }
    };
    if let Some(compose) = &result.compose_refresh {
        if !compose.refusal.is_empty() && !compose.detail.is_empty() {
            return format!("{}: {}", compose.refusal, compose.detail);
        }
        if !compose.refusal.is_empty() {
            return compose.refusal.clone();
        }
        if !compose.cause.is_empty() {
            return compose.cause.clone();
        }
    }
    result
        .error
        .as_ref()
        .map(|failure| failure.message.clone())
        .unwrap_or_default()
}

/// A service's image fields for the refresh's audit row (`buildRefreshPrevState`).
fn refresh_prev_state(service: &Service) -> String {
    runhold_protocol::go_json::to_string(&PrevState {
        name: &service.name,
        image_ref: &service.image_ref,
        image_digest: service.image_digest.as_deref().unwrap_or_default(),
    })
    .unwrap_or_default()
}

/// Go's `sql.NullString{String: s, Valid: s != ""}`.
fn some(text: &str) -> Option<String> {
    (!text.is_empty()).then(|| text.to_owned())
}
