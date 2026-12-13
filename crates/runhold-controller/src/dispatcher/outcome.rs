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
//! What an exchange's end means for the audit row (`classifyOutcome` and its helpers): the result,
//! the error detail and the outcome. An outcome nobody can know is `indeterminate` for a mutation
//! and a plain failure for a read, which changes nothing.

use std::panic::{self, AssertUnwindSafe};

use runhold_protocol::wire::{ActionResultPayload, ActionStatus, ComposeRefreshResult};

use super::{Options, OutcomeFn, exchange};
use crate::audit::{AuditResult, ErrorCode, Outcome};

#[cfg(test)]
mod tests;

/// A cancelled exchange's detail (`canceledDetail`).
const CANCELED_DETAIL: &str = "canceled";
/// A lost session's detail (`disconnectedDetail`): never a timeout or a cancellation.
pub(super) const DISCONNECTED_DETAIL: &str = "agent disconnected before replying";
/// An answer with a status this build does not know (`unrecognizedStatusDetail`).
const UNRECOGNIZED_STATUS_DETAIL: &str = "agent reported an unrecognized action status";
/// An answer its outcome builder could not read (`malformedPayloadDetail`).
const MALFORMED_PAYLOAD_DETAIL: &str = "agent payload could not be read";

/// The detail of an operation the shutdown cut off before its send.
const NOT_SENT_DETAIL: &str = "not performed: the controller stopped before sending it";

/// The verdict on an operation the shutdown cut off before its send: a failure, since nothing
/// happened, and never indeterminate, so nothing is quarantined.
pub(super) fn not_sent() -> ActionOutcome {
    ActionOutcome {
        result: AuditResult::Failure,
        error_details: NOT_SENT_DETAIL.to_owned(),
        outcome: Some(Outcome::error(ErrorCode::Canceled)),
    }
}

/// The audit row's verdict on one exchange (`actionOutcome`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct ActionOutcome {
    pub(super) result: AuditResult,
    pub(super) error_details: String,
    pub(super) outcome: Option<Outcome>,
}

/// The verdict on an exchange's end (`classifyOutcome`).
pub(super) fn classify(
    exchanged: Result<&ActionResultPayload, &exchange::Error>,
    options: &Options,
) -> ActionOutcome {
    match exchanged {
        Err(exchange::Error::Timeout) => {
            undecided(options.read_only, "timeout", ErrorCode::Timeout)
        }
        Err(exchange::Error::Canceled(_)) => {
            undecided(options.read_only, CANCELED_DETAIL, ErrorCode::Canceled)
        }
        Err(exchange::Error::Disconnected) => undecided(
            options.read_only,
            DISCONNECTED_DETAIL,
            ErrorCode::AgentDisconnected,
        ),
        Err(error @ (exchange::Error::Send(_) | exchange::Error::Encode(_))) => ActionOutcome {
            result: AuditResult::Failure,
            error_details: format!("send to agent: {}", error.send_text()),
            outcome: Some(Outcome::error(ErrorCode::SendFailed)),
        },
        // Released before any classification; the same verdict if one were asked for.
        Err(exchange::Error::NotSent) => not_sent(),
        Ok(result) => settled(result, options),
    }
}

/// The verdict on an answer (`settledOutcome`).
fn settled(result: &ActionResultPayload, options: &Options) -> ActionOutcome {
    if !recognized_status(result) {
        return undecided(
            options.read_only,
            UNRECOGNIZED_STATUS_DETAIL,
            ErrorCode::UnrecognizedStatus,
        );
    }
    let (verdict, error_details) = audit_result(result);
    match derived(result, options, verdict) {
        Ok(outcome) => ActionOutcome {
            result: verdict,
            error_details,
            outcome,
        },
        Err(error) => undecided(
            options.read_only,
            &format!("{MALFORMED_PAYLOAD_DETAIL}: {error}"),
            ErrorCode::MalformedPayload,
        ),
    }
}

/// The answer's outcome (`derivedOutcome`): the builder's when it names one, else the agent's
/// reported failure code, else none for an indeterminate verdict, else the caller's.
fn derived(
    result: &ActionResultPayload,
    options: &Options,
    verdict: AuditResult,
) -> Result<Option<Outcome>, String> {
    if let Some(build) = &options.outcome_fn
        && let Some(outcome) = call_outcome_fn(build, result)?
    {
        return Ok(Some(outcome));
    }
    if result.status == ActionStatus::Failure {
        return Ok(reported_error_outcome(result));
    }
    if verdict == AuditResult::Indeterminate {
        return Ok(None);
    }
    Ok(options.outcome.clone())
}

/// Runs the caller's outcome builder (`callOutcomeFn`). A panic in it is the builder's bug, but
/// the operation was already sent: it must still settle, so the panic is caught and recorded as an
/// unreadable payload rather than leaving the intent for the sweep, as Go's `recover` does.
fn call_outcome_fn(
    build: &OutcomeFn,
    result: &ActionResultPayload,
) -> Result<Option<Outcome>, String> {
    panic::catch_unwind(AssertUnwindSafe(|| build(result))).unwrap_or_else(|panicked| {
        let value = panicked
            .downcast_ref::<&str>()
            .map(|text| (*text).to_owned())
            .or_else(|| panicked.downcast_ref::<String>().cloned())
            .unwrap_or_default();
        Err(format!("outcome builder panicked: {value}"))
    })
}

/// Whether the answer's status is one this build reads (`recognizedStatus`); a Compose refresh's
/// verdict is in its terminal state instead.
fn recognized_status(result: &ActionResultPayload) -> bool {
    result.compose_refresh.is_some()
        || [
            ActionStatus::Success,
            ActionStatus::Partial,
            ActionStatus::Failure,
        ]
        .contains(&result.status)
}

/// The agent's own failure code as the outcome (`reportedErrorOutcome`); none without one, or
/// for a code the audit log does not name.
fn reported_error_outcome(result: &ActionResultPayload) -> Option<Outcome> {
    let error = result.error.as_ref()?;
    ErrorCode::from_wire(&error.code).map(Outcome::error)
}

/// An outcome nobody can know (`undecidedOutcome`).
pub(super) fn undecided(read_only: bool, details: &str, code: ErrorCode) -> ActionOutcome {
    ActionOutcome {
        result: if read_only {
            AuditResult::Failure
        } else {
            AuditResult::Indeterminate
        },
        error_details: details.to_owned(),
        outcome: Some(Outcome::error(code)),
    }
}

/// The verdict and detail an answer reports (`auditOutcome`).
fn audit_result(result: &ActionResultPayload) -> (AuditResult, String) {
    if let Some(refresh) = &result.compose_refresh {
        return compose_audit_result(refresh);
    }
    if result.status == ActionStatus::Failure {
        let message = result
            .error
            .as_ref()
            .map(|error| error.message.clone())
            .unwrap_or_default();
        (AuditResult::Failure, message)
    } else if result.status == ActionStatus::Partial {
        (AuditResult::Partial, String::new())
    } else if result.status == ActionStatus::Success {
        (AuditResult::Success, String::new())
    } else {
        (
            AuditResult::Indeterminate,
            UNRECOGNIZED_STATUS_DETAIL.to_owned(),
        )
    }
}

/// A Compose refresh's verdict, read from its terminal state (`composeAuditResult`): the audit
/// column of `composecli`'s determination table, with its one override, an unchanged
/// determination after a failed command; an unknown determination is indeterminate. The detail
/// is the refusal when there is one, else the cause.
fn compose_audit_result(refresh: &ComposeRefreshResult) -> (AuditResult, String) {
    let details = if refresh.refusal.is_empty() {
        refresh.cause.clone()
    } else {
        refresh.refusal.clone()
    };
    let verdict = match (refresh.determination.as_str(), refresh.exit_code) {
        ("refreshed", _) | ("unchanged", 0) => AuditResult::Success,
        ("mixed", _) => AuditResult::Partial,
        ("refused" | "unchanged", _) => AuditResult::Failure,
        // unevaluated, unauthorized-change, unknown and any determination this build does not
        // know: something may have happened and nothing can say what.
        _ => AuditResult::Indeterminate,
    };
    (verdict, details)
}
