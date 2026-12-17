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
//! The maintenance vocabulary the read routes serve (`internal/maintenance`'s `refresh.go`,
//! `jobs.go`, `target.go`, `outcome.go`, `composeoutcome.go` and `composesettle.go`): eligibility
//! classes, job types and names, a refresh target's identity, the durable outcome of a refresh, the
//! audited outcome of a Compose refresh, and the records a dispatched refresh settles with.

#[cfg(test)]
mod tests;

use jiff::Timestamp;
use runhold_protocol::compose_outcome::{AuditResult, Determination, terminal_state_of_result};
use runhold_protocol::wire::{
    ActionResultPayload, ActionStatus, ComposeInstanceResult, ComposeRefreshResult, ErrorCode,
    RolloutKind, UpdateLanded,
};

use crate::audit::{
    DigestChange, DigestInstances, Outcome, ReasonOutcome, ReasonPhase, ReasonSlug, TargetType,
};
use crate::db::repo::containers::Container;
use crate::db::repo::nodes::Node;
use crate::db::repo::services::Service;
use crate::dispatcher::DispatchError;
use crate::image::checkmodel::DecisionClass;

/// A target's eligibility for a same-reference digest refresh (`EligibilityClass`,
/// maintenance.md §10.3).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum EligibilityClass {
    /// It can be refreshed now.
    Eligible,
    /// Already current, or a state digest refresh does not act on.
    NotEligible,
    /// Pinned to a digest, or to a semver tag without override.
    Pinned,
    /// Monitor-only, and no override was asked for.
    PolicyBlocked,
    /// The last check failed for a registry reason; never override-eligible.
    RegistryFailure,
    /// Digest-pinned with no mutable tag: a forced refresh has no target.
    DigestOnlyPinned,
    /// Otherwise eligible, but the registry could not resolve a remote digest.
    NoRemoteDigest,
    /// The running digest could not be read, so nothing was compared; never override-eligible,
    /// since a refresh would move the target to a digest nobody compared with what it runs.
    RunningDigestUnknown,
}

impl EligibilityClass {
    /// The wire text.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Eligible => "eligible",
            Self::NotEligible => "not_eligible",
            Self::Pinned => "pinned",
            Self::PolicyBlocked => "policy_blocked",
            Self::RegistryFailure => "registry_failure",
            Self::DigestOnlyPinned => "digest_only_pinned",
            Self::NoRemoteDigest => "no_remote_digest",
            Self::RunningDigestUnknown => "running_digest_unknown",
        }
    }
}

/// The kind of a maintenance job (`JobType`, maintenance.md §10.1).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum JobType {
    /// The same-reference image digest refresh.
    DigestRefresh,
    /// The monitor-only image scan; never mutates runtime state.
    Scan,
    /// The node prune (maintenance.md §10.5).
    Prune,
}

impl JobType {
    /// The wire text, which `ops_history.job_type` enforces.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::DigestRefresh => "digest_refresh",
            Self::Scan => "scan",
            Self::Prune => "prune",
        }
    }
}

/// The digest refresh job's stable name in the API, `ops_history` and the audit log.
pub const JOB_NAME_DIGEST_REFRESH: &str = "digest-refresh";
/// The image scan job's name.
pub const JOB_NAME_IMAGE_SCAN: &str = "image-scan";
/// The prune job's name.
pub const JOB_NAME_PRUNE: &str = "prune";

/// What a refresh or a prune is about (`TargetRef`): the triple the audit log identifies its
/// subject with, so a run report and an audit event match identities.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct TargetRef {
    /// The closed target type.
    pub target_type: TargetType,
    /// Its ID.
    pub id: String,
    /// The name an operator knows it by.
    pub name: String,
}

impl TargetRef {
    /// A Swarm service as a refresh target (`ServiceTarget`).
    #[must_use]
    pub fn service(service: &Service) -> Self {
        Self {
            target_type: TargetType::Service,
            id: service.service_id.clone(),
            name: service.name.clone(),
        }
    }

    /// A node as a prune target (`NodeTarget`).
    #[must_use]
    pub fn node(node: &Node) -> Self {
        Self {
            target_type: TargetType::Node,
            id: node.node_id.clone(),
            name: node.hostname.clone(),
        }
    }

    /// The service ID when the target is a Swarm service, empty otherwise (`ServiceID`): the API
    /// keeps emitting `serviceId` for the targets that have one, and a Compose target's ID is no
    /// service ID.
    #[must_use]
    pub fn service_id(&self) -> &str {
        if self.target_type == TargetType::Service {
            &self.id
        } else {
            ""
        }
    }
}

/// A new digest landed.
pub const OUTCOME_APPLIED: &str = "applied";
/// Nothing needed to change, or nothing ran.
pub const OUTCOME_SKIPPED: &str = "skipped";
/// The refresh failed.
pub const OUTCOME_FAILED: &str = "failed";
/// Some instances moved and some did not: an observation.
pub const OUTCOME_PARTIAL: &str = "partial";
/// The outcome could not be observed: the absence of an observation.
pub const OUTCOME_TIMEOUT: &str = "timeout";

/// Whether a run summary counts an outcome as failed, a notification is raised for it and the
/// failed-runs feed lists it (`NeedsAttention`): a half-landed refresh or one nobody can account
/// for needs looking at as much as a clean failure.
#[must_use]
pub fn needs_attention(outcome: &str) -> bool {
    matches!(outcome, OUTCOME_FAILED | OUTCOME_PARTIAL | OUTCOME_TIMEOUT)
}

/// The durable outcome of a dispatched refresh (`OutcomeOfDispatch`), from how the dispatch ended:
/// the agent's answer, or the dispatcher's error when there is none.
///
/// An unanswered dispatch (a timeout, a cancellation, an agent that disconnected after the send)
/// and a mutation whose record did not land are `timeout`, as their audit event is
/// `indeterminate`; nothing dispatched (a held lease, a quarantine) is `skipped`. A Compose answer
/// is read ahead of its status, and a status this build does not name is `failed`.
#[must_use]
pub fn outcome_of_dispatch(answer: Result<&ActionResultPayload, &DispatchError>) -> &'static str {
    let result = match answer {
        Ok(result) => result,
        Err(
            DispatchError::AgentTimeout
            | DispatchError::Canceled(_)
            | DispatchError::AgentDisconnected { .. }
            | DispatchError::AuditIncomplete { .. }
            | DispatchError::HandedOff { .. }
            | DispatchError::Abandoned { .. },
        ) => return OUTCOME_TIMEOUT,
        Err(
            DispatchError::TargetBusy { .. }
            | DispatchError::TargetQuarantined { .. }
            | DispatchError::NotSent
            | DispatchError::NotSentUnreleased { .. },
        ) => {
            return OUTCOME_SKIPPED;
        }
        Err(
            DispatchError::ShuttingDown
            | DispatchError::Send { .. }
            | DispatchError::Encode { .. }
            | DispatchError::Store(_)
            | DispatchError::NoResult,
        ) => return OUTCOME_FAILED,
    };
    if let Some(refresh) = &result.compose_refresh {
        // Consulted ahead of the status: a Compose refresh that changed nothing reports success.
        return outcome_of_compose_result(refresh);
    }
    // The service was redeployed since the run checked it: nothing was sent, and the next run
    // checks what it declares now.
    if result
        .error
        .as_ref()
        .is_some_and(|error| error.code == ErrorCode::SpecChanged)
    {
        return OUTCOME_SKIPPED;
    }
    match result.status {
        ActionStatus::Success => OUTCOME_APPLIED,
        ActionStatus::Partial => OUTCOME_PARTIAL,
        ActionStatus::Failure | ActionStatus::Unknown(_) => OUTCOME_FAILED,
    }
}

/// Whether a dispatched Swarm digest refresh may have changed the service, the one reading both
/// the dispatcher's settlement and the runner use to decide whether its rollout is waited on.
/// Tracking only: what the run report says of the dispatch is [`outcome_of_dispatch`]'s.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Landing {
    /// Nothing was written: never sent, or refused before or by the engine.
    No,
    /// The agent wrote the update.
    Yes(Written),
    /// The update may have been written, and nobody can say: the answer was lost or unclear.
    Maybe,
}

/// What a landed refresh wrote, as the agent read it from the live spec. An agent that predates
/// `serviceUpdate` reports none of it: no floor, no images, and a rollout assumed.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Written {
    /// The service version the update was sent at; only a later version shows the rollout.
    pub at_version: Option<u64>,
    /// The image the spec declared before the update; empty when unreported.
    pub old_image: String,
    /// The image the update wrote; empty when unreported.
    pub new_image: String,
    /// Whether the written spec rolls out, so there is something to wait for. Only the agent's
    /// own reading of the live spec says it does not.
    pub rolls_out: bool,
}

/// How a dispatched Swarm digest refresh ended, read for tracking (§1 of the rollout wait): from
/// the agent's answer, the answer an incomplete record carries, or the dispatcher's error.
#[must_use]
pub fn landing(answer: Result<&ActionResultPayload, &DispatchError>) -> Landing {
    let result = match answer {
        Ok(result) => result,
        Err(DispatchError::AuditIncomplete {
            answer: Some(result),
            ..
        }) => result,
        Err(
            DispatchError::TargetBusy { .. }
            | DispatchError::TargetQuarantined { .. }
            | DispatchError::NotSent
            | DispatchError::NotSentUnreleased { .. }
            | DispatchError::ShuttingDown
            | DispatchError::Send { .. }
            | DispatchError::Encode { .. }
            | DispatchError::Store(_),
        ) => return Landing::No,
        Err(
            DispatchError::AgentTimeout
            | DispatchError::Canceled(_)
            | DispatchError::AgentDisconnected { .. }
            | DispatchError::AuditIncomplete { answer: None, .. }
            | DispatchError::HandedOff { .. }
            | DispatchError::Abandoned { .. }
            | DispatchError::NoResult,
        ) => return Landing::Maybe,
    };
    landing_of_answer(result)
}

/// [`landing`] of an answer the agent sent.
fn landing_of_answer(result: &ActionResultPayload) -> Landing {
    let update = result.service_update.as_ref();
    match result.status {
        ActionStatus::Success => Landing::Yes(update.map_or_else(
            || Written {
                at_version: None,
                old_image: String::new(),
                new_image: String::new(),
                rolls_out: true,
            },
            |update| Written {
                at_version: update.written_at_version,
                old_image: update.old_image.clone(),
                new_image: update.new_image.clone(),
                rolls_out: update.rollout != RolloutKind::None,
            },
        )),
        ActionStatus::Failure => match update.map(|update| &update.landed) {
            Some(UpdateLanded::No) => Landing::No,
            Some(UpdateLanded::Maybe | UpdateLanded::Unknown(_)) => Landing::Maybe,
            // An agent that predates `serviceUpdate` names the refusals that sent nothing; any
            // other failure of it may have come after the update was sent.
            None => {
                let code = result.error.as_ref().map(|error| &error.code);
                if code == Some(&ErrorCode::SpecChanged)
                    || code == Some(&ErrorCode::ServiceUpdateUnsupported)
                {
                    Landing::No
                } else {
                    Landing::Maybe
                }
            }
        },
        ActionStatus::Partial | ActionStatus::Unknown(_) => Landing::Maybe,
    }
}

/// The terminal state the agent reported for a Compose refresh (`outcomeOfComposeResult`); a
/// result this build cannot interpret is `timeout`, since it is a result it does not have.
fn outcome_of_compose_result(refresh: &ComposeRefreshResult) -> &'static str {
    terminal_state_of_result(refresh).map_or(OUTCOME_TIMEOUT, |state| state.history.as_str())
}

/// One dispatched refresh, as its caller observed it (`DispatchRecord`), so a caller that
/// dispatches its own action still records the attempt as every other refresh is recorded.
#[derive(Debug)]
pub struct DispatchRecord {
    /// What was refreshed.
    pub target: TargetRef,
    /// The reference the target ran before the dispatch.
    pub image_ref: String,
    /// The digest the target ran before the dispatch.
    pub old_digest: String,
    /// Who asked.
    pub actor: String,
    /// When the dispatch began, captured by the caller before it: this is read after the
    /// operation ends, and a start read then would record a minutes-long refresh as instantaneous.
    pub started_at: Timestamp,
    /// How the dispatch ended: the agent's answer, or the dispatcher's error.
    pub answer: Result<ActionResultPayload, DispatchError>,
}

/// One finished Compose refresh, as its caller observed it (`ComposeSettlement`).
#[derive(Debug)]
pub struct ComposeSettlement {
    /// The dispatch, as the history write takes it.
    pub record: DispatchRecord,
    /// One container the refresh covered, as the inventory held it before the dispatch; only its
    /// identity, reference, labels and platform are read, never its digest, which the refresh
    /// replaced. `None` when there is none to re-check.
    pub instance: Option<Container>,
}

/// A history row's outcome in the decision vocabulary the badges are drawn from
/// (`DecisionOfOutcome`); anything but applied, failed, partial and timeout reads skipped.
#[must_use]
pub fn decision_of_outcome(outcome: &str) -> &'static str {
    match outcome {
        OUTCOME_APPLIED => DecisionClass::Applied.as_str(),
        OUTCOME_FAILED | OUTCOME_PARTIAL | OUTCOME_TIMEOUT => DecisionClass::Unknown.as_str(),
        _ => DecisionClass::Skipped.as_str(),
    }
}

/// A Compose refresh answer this build cannot name (`ErrUnreadableRefresh`); the dispatcher
/// records it as a malformed payload, since an answer nobody can read says nothing about whether
/// the refresh landed.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error(
    "compose refresh result cannot be read: determination {}",
    runhold_protocol::go_text::quote(.determination)
)]
pub struct UnreadableRefresh {
    /// The determination outside the vocabulary.
    pub determination: String,
}

/// The audited outcome of a Compose digest refresh, from the agent's own answer
/// (`ComposeOutcomeOf`, every Compose refresh's outcome builder). `None` with no error when there
/// is no Compose answer to read, or when nothing is known; the agent's `detail` prose is never
/// copied.
///
/// # Errors
///
/// [`UnreadableRefresh`] for a determination outside the vocabulary.
pub fn compose_outcome_of(
    result: Option<&ActionResultPayload>,
) -> Result<Option<Outcome>, UnreadableRefresh> {
    let Some(refresh) = result.and_then(|result| result.compose_refresh.as_ref()) else {
        return Ok(None);
    };
    let state = terminal_state_of_result(refresh).ok_or_else(|| UnreadableRefresh {
        determination: refresh.determination.clone(),
    })?;
    Ok(match state.audit {
        // Nothing is known, and an outcome would claim what the indeterminate result exists to
        // say is unknown.
        AuditResult::Indeterminate => None,
        // Includes unchanged after a non-zero exit: the dispatcher records the agent's error code.
        AuditResult::Failure => refusal_outcome(refresh),
        AuditResult::Success | AuditResult::Partial => Some(digest_outcome(refresh)),
    })
}

/// A refresh the preflight refused, in the agent's closed slug (`refusalOutcome`); a slug this
/// build does not render falls through to the dispatcher's error code.
fn refusal_outcome(refresh: &ComposeRefreshResult) -> Option<Outcome> {
    let reason: ReasonSlug = refresh.refusal.parse().ok()?;
    let outcome = Outcome::Reason(ReasonOutcome {
        phase: ReasonPhase::Preflight,
        reason,
        registry_host: String::new(),
    });
    outcome.is_valid().then_some(outcome)
}

/// A refresh that ran and was observed (`digestOutcome`): the digest recorded is the one the
/// agent saw afterwards, never the one the controller expected.
fn digest_outcome(refresh: &ComposeRefreshResult) -> Outcome {
    let change = match Determination::from_text(&refresh.determination) {
        Some(Determination::Refreshed) => DigestChange::Refreshed,
        Some(Determination::Unchanged) => DigestChange::Unchanged,
        Some(Determination::Mixed) => DigestChange::Mixed,
        // Each of the others resolves to indeterminate or failure above; answered unknown so a
        // table change can never make this claim a refresh happened.
        _ => DigestChange::Unknown,
    };
    Outcome::digest_refresh(
        change,
        "",
        &refresh.digest,
        instance_counts(&refresh.instances),
    )
}

/// The tally a mixed outcome is rendered from, `None` when the agent reported no instances
/// (`instanceCounts`).
fn instance_counts(instances: &[ComposeInstanceResult]) -> Option<DigestInstances> {
    if instances.is_empty() {
        return None;
    }
    let count = |keep: fn(&ComposeInstanceResult) -> bool| {
        i64::try_from(instances.iter().filter(|instance| keep(instance)).count())
            .unwrap_or(i64::MAX)
    };
    Some(DigestInstances {
        total: count(|_| true),
        refreshed: count(|instance| instance.refreshed),
        settled: count(|instance| instance.settled),
    })
}
