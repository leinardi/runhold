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
//! What a dispatched Swarm digest refresh reads as: its report line, and how its settlement moves
//! a tracked rollout. One reading for the runner's line and the settlement's stored copy of it, so
//! a run resumed after a restart reports the dispatch as the run that sent it would have.

#[cfg(test)]
mod tests;

use runhold_protocol::go_text::quote;
use runhold_protocol::wire::{ActionResultPayload, ComposeRefreshResult};

use crate::db::repo::ops_workset::RolloutSettled;
use crate::dispatcher::DispatchError;
use crate::maintenance::model::{
    Landing, OUTCOME_PARTIAL, OUTCOME_SKIPPED, OUTCOME_TIMEOUT, landing, needs_attention,
    outcome_of_dispatch,
};
use crate::maintenance::report::{RESULT_FAILED, RESULT_SKIPPED, RESULT_UPDATED, shutdown_result};

/// The sentence of a refresh whose outcome nobody knows: "agent action timed out" does not say
/// the refresh may have landed anyway.
pub const OUTCOME_UNKNOWN_DETAIL: &str =
    "outcome unknown: the refresh may or may not have taken effect";

/// The text of a dispatch's failure, as [`crate::maintenance::refresh::ApplyError`] words it.
#[must_use]
pub fn failure_text(service_id: &str, error: &DispatchError) -> String {
    format!(
        "dispatch digest refresh for service {}: {error}",
        quote(service_id)
    )
}

/// The report line of a dispatched Swarm refresh of `service_id` (`applyEligibleTarget`'s
/// classification), from how its dispatch ended.
#[must_use]
pub fn dispatch_line(
    service_id: &str,
    answer: Result<&ActionResultPayload, &DispatchError>,
) -> (&'static str, String) {
    if let Err(error) = answer {
        // Cut off by the controller's shutdown: never sent, or sent and left unanswered.
        if let Some((result, _)) = shutdown_result(error) {
            return (result, error.to_string());
        }
        // Blocked between resolution and dispatch (a manual action won the lease, or an outcome
        // settled indeterminate): nothing was sent, so a skip, not a failure that pages someone.
        if matches!(
            error,
            DispatchError::TargetBusy { .. } | DispatchError::TargetQuarantined { .. }
        ) {
            return (
                RESULT_SKIPPED,
                format!("skipped: {}", failure_text(service_id, error)),
            );
        }
    }
    let outcome = outcome_of_dispatch(answer);
    let result = answer.ok();
    // A partial or unresolved refresh counts as failed: the buckets answer "did this run need
    // someone". Ahead of the error branch, since a timeout is both, and its error text says
    // least of what an operator needs.
    if needs_attention(outcome) {
        return (RESULT_FAILED, attention_detail(service_id, outcome, answer));
    }
    // Already current, or refused by the agent: the report says which.
    if outcome == OUTCOME_SKIPPED {
        let refusal = result.and_then(|result| result.error.as_ref());
        return (
            RESULT_SKIPPED,
            refusal.map_or_else(
                || compose_skip_detail(result.and_then(|result| result.compose_refresh.as_ref())),
                |refusal| {
                    format!(
                        "skipped: changed since the run checked it: {}",
                        refusal.message
                    )
                },
            ),
        );
    }
    match answer {
        // Unreachable today: every error maps to an outcome above. Kept so a future one cannot
        // fall through to the success branch.
        Err(error) => (RESULT_FAILED, failure_text(service_id, error)),
        Ok(_) => (RESULT_UPDATED, "refreshed to new digest".to_owned()),
    }
}

/// Why a dispatched refresh did nothing (`composeSkipDetail`), from the agent's closed
/// vocabulary: "already current" and "refused" are both skips, and only the first means the
/// deployed digest is what the tag resolves to.
#[must_use]
pub fn compose_skip_detail(compose: Option<&ComposeRefreshResult>) -> String {
    match compose {
        Some(compose) if !compose.refusal.is_empty() => {
            if compose.detail.is_empty() {
                format!("skipped: {}", compose.refusal)
            } else {
                format!("skipped: {}: {}", compose.refusal, compose.detail)
            }
        }
        _ => "no change: the deployed digest is already what the tag resolves to".to_owned(),
    }
}

/// The sentence of an applied refresh that needs looking at (`attentionDetail`): an unresolved
/// outcome in words first.
fn attention_detail(
    service_id: &str,
    outcome: &str,
    answer: Result<&ActionResultPayload, &DispatchError>,
) -> String {
    if outcome == OUTCOME_TIMEOUT {
        return OUTCOME_UNKNOWN_DETAIL.to_owned();
    }
    match answer {
        Ok(result) => {
            if let Some(failure) = result
                .error
                .as_ref()
                .filter(|failure| !failure.message.is_empty())
            {
                return failure.message.clone();
            }
        }
        Err(error) => return failure_text(service_id, error),
    }
    if outcome == OUTCOME_PARTIAL {
        return "partially applied: some instances refreshed and some did not".to_owned();
    }
    "the refresh did not happen".to_owned()
}

/// How the settlement of a tracked refresh of `service_id` moves its rollout: nothing to wait for
/// when nothing landed or the live spec rolls nothing out; otherwise waiting, with what the agent
/// wrote, or with the dispatch's own line when nobody knows whether it landed.
#[must_use]
pub fn settled_rollout(
    service_id: &str,
    answer: Result<&ActionResultPayload, &DispatchError>,
) -> RolloutSettled {
    match landing(answer) {
        Landing::No => RolloutSettled::None,
        Landing::Yes(written) if !written.rolls_out => RolloutSettled::None,
        Landing::Yes(written) => RolloutSettled::Waiting {
            floor: written
                .at_version
                .and_then(|version| i64::try_from(version).ok()),
            old_image: Some(written.old_image).filter(|image| !image.is_empty()),
            new_image: Some(written.new_image).filter(|image| !image.is_empty()),
            ambiguous: None,
        },
        Landing::Maybe => RolloutSettled::Waiting {
            floor: None,
            old_image: None,
            new_image: None,
            ambiguous: Some(ambiguous_line(dispatch_line(service_id, answer))),
        },
    }
}

/// An ambiguous dispatch's line as it is stored: the agent's text is free text from outside the
/// controller.
#[must_use]
pub fn ambiguous_line((result, detail): (&str, String)) -> (String, String) {
    (
        result.to_owned(),
        runhold_protocol::redact::credentials(&detail),
    )
}
