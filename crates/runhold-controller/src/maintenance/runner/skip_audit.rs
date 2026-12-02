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

//! The `refresh.skipped` row a run writes when it decides, before dispatching anything, not to
//! refresh a target (`skipaudit.go`), on a change of state only.

use super::{ActiveRun, Runner};
use crate::audit::{
    AuditResult, Event as AuditEvent, Outcome, ReasonOutcome, ReasonPhase, ReasonSlug,
    parse_outcome,
};
use crate::db::repo::audit_events::get_last_audit_event_for_target;
use crate::dispatcher::DispatchError;
use crate::image::checkmodel::{
    STATE_AUTH_FAILED, STATE_CURRENT, STATE_FORBIDDEN, STATE_LOCAL_IMAGE, STATE_MAJOR_AVAILABLE,
    STATE_MANIFEST_MISMATCH, STATE_MONITOR, STATE_NO_CREDENTIAL, STATE_PINNED,
    STATE_REGISTRY_ERROR, STATE_SEMVER_PINNED, STATE_UNKNOWN, STATE_UPDATE_AVAILABLE,
};
use crate::maintenance::model::TargetRef;

/// The action of a skip decided before any dispatch (`skipAuditAction`).
pub(crate) const ACTION_REFRESH_SKIPPED: &str = "refresh.skipped";

/// One target's decision not to refresh, in the closed vocabulary the console phrases
/// (`refreshSkip`). `detail` is the report's sentence, which goes to `error_details`, where free
/// text belongs and is redacted.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct RefreshSkip {
    pub phase: ReasonPhase,
    pub reason: ReasonSlug,
    pub detail: String,
}

impl RefreshSkip {
    /// A skip with no detail.
    pub(crate) const fn new(phase: ReasonPhase, reason: ReasonSlug) -> Self {
        Self {
            phase,
            reason,
            detail: String::new(),
        }
    }
}

impl Runner {
    /// Records a skip when it is new information about the target, and stays silent when it is
    /// not (`noteRefreshSkip`).
    ///
    /// The rule is state change, not occurrence: a registry that keeps answering 401 is decided
    /// again on every scan tick, and a row per tick would bury the log. A row is written only when
    /// the newest event about the target is not already this same skip, so once it refreshes, the
    /// next skip is news again. A dry run writes nothing: a preview is not an event.
    pub(super) async fn note_refresh_skip(
        &self,
        run: &ActiveRun<'_>,
        target: &TargetRef,
        node_id: &str,
        skip: RefreshSkip,
    ) {
        // Go's write fails on a cancelled context.
        if run.dry_run || run.options.cancel.is_cancelled() {
            return;
        }
        let outcome = Outcome::Reason(ReasonOutcome {
            phase: skip.phase,
            reason: skip.reason,
            registry_host: String::new(),
        });
        // Checked before the row is written: an outcome that does not validate is stored as none,
        // and the deduper, comparing against the last recorded skip, would then write it again on
        // every tick. The trigger is a closed enum here, which Go's CHECK guards at insert.
        if !outcome.is_valid() {
            tracing::warn!(
                target_id = %target.id,
                phase = %skip.phase,
                reason = %skip.reason,
                trigger = %run.options.trigger,
                "skip refresh skip audit: event would not validate"
            );
            return;
        }
        if self.skip_already_recorded(target, &skip).await {
            return;
        }
        let now = self.inner.clock.now();
        let mut event = AuditEvent {
            operation_id: String::new(),
            run_id: run.run_id.to_owned(),
            trigger: run.options.trigger,
            actor: run.options.actor.clone(),
            target_type: target.target_type,
            target_id: target.id.clone(),
            target_name: target.name.clone(),
            node_id: node_id.to_owned(),
            action: ACTION_REFRESH_SKIPPED.to_owned(),
            prev_state: String::new(),
            // The run reached a decision and carried it out: not refreshing is what happened.
            result: AuditResult::Success,
            error_details: skip.detail,
            started_at: now,
            ended_at: Some(now),
            outcome: Some(outcome),
        };
        if let Err(error) = self.inner.auditor.record(&mut event).await {
            tracing::warn!(
                target_id = %target.id,
                reason = %skip.reason,
                err = %error,
                "record refresh skip audit"
            );
        }
    }

    /// Whether the newest event about the target is already this skip, phase and reason both
    /// (`skipAlreadyRecorded`). A failed read answers no: a duplicate row is a smaller loss than
    /// a skip nobody recorded.
    async fn skip_already_recorded(&self, target: &TargetRef, skip: &RefreshSkip) -> bool {
        let last = match get_last_audit_event_for_target(
            &self.inner.db,
            target.target_type.as_str(),
            &target.id,
        )
        .await
        {
            Ok(Some(last)) => last,
            Ok(None) => return false,
            Err(error) => {
                tracing::warn!(
                    target_id = %target.id,
                    err = %error,
                    "read last audit event for refresh skip"
                );
                return false;
            }
        };
        let (action, Some(stored)) = last else {
            return false;
        };
        if action != ACTION_REFRESH_SKIPPED {
            return false;
        }
        // The phase as well as the reason: one slug can be decided in more than one phase, and a
        // target that moved between them changed what the log has to say.
        matches!(
            parse_outcome(stored.as_bytes()),
            Some(Outcome::Reason(reason)) if reason.reason == skip.reason && reason.phase == skip.phase
        )
    }
}

/// Which of the two lease refusals happened (`busySkipReason`).
pub(crate) const fn busy_skip_reason(error: &DispatchError) -> ReasonSlug {
    if matches!(error, DispatchError::TargetQuarantined { .. }) {
        ReasonSlug::Quarantined
    } else {
        ReasonSlug::TargetBusy
    }
}

/// An image-check state in the closed reason vocabulary (`reasonForImageState`): the state slug,
/// never the report's sentence, which for a missing credential is the engine's own text.
pub(crate) fn reason_for_image_state(state: &str) -> ReasonSlug {
    match state {
        STATE_CURRENT => ReasonSlug::Current,
        STATE_UPDATE_AVAILABLE => ReasonSlug::UpdateAvailable,
        STATE_PINNED => ReasonSlug::Pinned,
        STATE_SEMVER_PINNED => ReasonSlug::SemverPinned,
        STATE_MONITOR => ReasonSlug::Monitor,
        STATE_AUTH_FAILED => ReasonSlug::AuthFailed,
        STATE_FORBIDDEN => ReasonSlug::Forbidden,
        STATE_REGISTRY_ERROR => ReasonSlug::RegistryError,
        STATE_MANIFEST_MISMATCH => ReasonSlug::ManifestMismatch,
        STATE_MAJOR_AVAILABLE => ReasonSlug::MajorAvailable,
        STATE_NO_CREDENTIAL => ReasonSlug::NoCredentialSet,
        STATE_UNKNOWN => ReasonSlug::RunningDigestUnknown,
        STATE_LOCAL_IMAGE => ReasonSlug::LocalImage,
        // No check has resolved this image yet.
        "" => ReasonSlug::NoImageCheck,
        // A state this build has no name for: saying so is honest, "no check yet" would not be.
        _ => ReasonSlug::UnknownImageState,
    }
}
