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

//! The audit event a manual removal must leave when it overrides `runhold.prune.protect`
//! (`internal/protectoverride`).
//!
//! labels.md lets an admin override the label for a manual action, and the override produces a
//! `prune.protect_override` event: without it the label's only observable effect would be that it
//! can be ignored silently. Scheduled work never overrides; only admin-gated handlers reach this,
//! on a request that asked for it explicitly.

use jiff::Timestamp;

use crate::audit::{
    AuditResult, Auditor, Event, Outcome, ReasonOutcome, ReasonPhase, ReasonSlug, TargetType,
};
use crate::auth::identity::Identity;
use crate::auth::identity::Source;
use crate::dispatcher::op::trigger_of;

/// The audited action, shared with the maintenance runner's prune override so one filter finds
/// every override (`Action`).
pub const ACTION: &str = "prune.protect_override";

const HEADER_OVERRIDE: &str = "x-runhold-override";
const QUERY_OVERRIDE: &str = "override";
const OVERRIDE_TRUE: &str = "true";

/// Whether a request asks to override the protect label (`Requested`): the header the console
/// sends, or the query parameter the maintenance trigger has always taken. Neither grants anything
/// alone; every caller is behind the admin group.
#[must_use]
pub fn requested(headers: &http::HeaderMap, query: Option<&str>) -> bool {
    headers
        .get(HEADER_OVERRIDE)
        .is_some_and(|value| value.as_bytes() == OVERRIDE_TRUE.as_bytes())
        || crate::api::common::query_value(query, QUERY_OVERRIDE).as_deref() == Some(OVERRIDE_TRUE)
}

/// What the override applies to (`Target`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Target {
    /// The kind of resource.
    pub target_type: TargetType,
    /// Its ID.
    pub id: String,
    /// Its name.
    pub name: String,
    /// The node it lives on, where that means something.
    pub node_id: String,
}

/// Why the override could not be recorded; the removal must not proceed.
#[derive(Debug, thiserror::Error)]
pub enum RecordError {
    /// No auditor to record it with (`ErrNoAuditor`).
    #[error("no auditor configured to record the protect override")]
    NoAuditor,
    /// The audit write failed.
    #[error("record protect override: {0}")]
    Record(#[from] crate::audit::RecordError),
}

/// Appends the `prune.protect_override` event, failing closed (`Record`).
///
/// Called immediately before the action it authorizes and never earlier, under the operation's
/// own lifetime: a removal a later gate refused overrode nothing, and a success-marked override
/// for a removal that never happened is worse than none.
///
/// # Errors
///
/// [`RecordError`] when there is no auditor or the write fails.
pub async fn record(
    auditor: Option<&Auditor>,
    identity: Option<&Identity>,
    target: &Target,
    now: Timestamp,
) -> Result<(), RecordError> {
    let auditor = auditor.ok_or(RecordError::NoAuditor)?;
    let mut event = Event {
        operation_id: String::new(),
        run_id: String::new(),
        trigger: trigger_of(identity.map_or(Source::None, |identity| identity.source)),
        actor: identity
            .map(|identity| identity.actor.clone())
            .unwrap_or_default(),
        target_type: target.target_type,
        target_id: target.id.clone(),
        target_name: target.name.clone(),
        node_id: target.node_id.clone(),
        action: ACTION.to_owned(),
        prev_state: String::new(),
        result: AuditResult::Success,
        error_details: String::new(),
        outcome: Some(Outcome::Reason(ReasonOutcome {
            phase: ReasonPhase::Cleared,
            reason: ReasonSlug::ProtectOverridden,
            registry_host: String::new(),
        })),
        started_at: now,
        ended_at: Some(now),
    };
    auditor.record(&mut event).await.map_err(|error| {
        tracing::error!(
            target_type = %target.target_type,
            target_id = %target.id,
            err = %error,
            "record prune protect override audit"
        );
        RecordError::Record(error)
    })
}
