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

//! What a settled row says about an answer (`outcome_test.go`).

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use runhold_protocol::wire::{self, ActionStatus, ActionType, ErrorPayload};

use super::{
    Harness, all_rows, anonymous, answer_with, harness, is_error, reply_with, stored_outcome,
};
use crate::audit::{ErrorCode, LifecycleOp, Outcome, PriorState, TargetType};
use crate::db::repo::audit_events::AuditEvent;
use crate::dispatcher::{Options, OutcomeFn};

/// The builder failure the malformed-payload path is driven with (`errMalformedPayload`).
const MALFORMED: &str = "decode action result";

/// What the fake agent does with the one request.
enum Reply {
    /// Answers with this payload.
    With(Box<wire::ActionResultPayload>),
    /// Holds the socket open and answers nothing.
    Silent,
}

/// Runs one dispatch and returns the single row it produced (`settledEvent`); `build` makes the
/// options for the harness's agent.
async fn settled_row(build: impl FnOnce(&Harness) -> Options, reply: Reply) -> AuditEvent {
    let harness = harness().await;
    let client = harness.dial().await;
    let _held = match reply {
        Reply::With(payload) => reply_with(client, *payload),
        Reply::Silent => tokio::spawn(async move { client }),
    };
    let mut options = build(&harness);
    if options.timeout.is_zero() {
        options.timeout = Duration::from_secs(3);
    }
    let _ = harness.dispatcher.run(anonymous(), options).await;
    let mut rows = all_rows(harness.db()).await;
    assert_eq!(rows.len(), 1, "audit events");
    rows.remove(0)
}

/// A container restart of `target_id`.
fn restart(harness: &Harness, target_id: &str) -> Options {
    harness.options(
        ActionType::ContainerRestart,
        TargetType::Container,
        target_id,
        Duration::ZERO,
    )
}

/// The caller's pre-dispatch lifecycle facts.
fn caller_restart(prior_state: Option<PriorState>) -> Outcome {
    Outcome::lifecycle(
        LifecycleOp::Restart,
        TargetType::Container,
        prior_state,
        None,
    )
}

/// A builder that fails to read the payload.
fn failing_builder() -> OutcomeFn {
    Arc::new(|_| Err(MALFORMED.to_owned()))
}

/// Go: `TestDispatcher_UnrecognizedStatusIsIndeterminate`
#[tokio::test]
async fn unrecognized_status_is_indeterminate() {
    for status in ["", "half-done"] {
        let row = settled_row(
            |harness| {
                let mut options = restart(harness, &format!("ctr-{status}x"));
                // The caller knew something before dispatch; it describes an intention, and the
                // answer that arrived is not evidence for it.
                options.outcome = Some(caller_restart(None));
                options
            },
            Reply::With(Box::new(answer_with(ActionStatus::from_text(status)))),
        )
        .await;
        assert_eq!(row.result, "indeterminate", "status {status:?}");
        assert!(
            is_error(&stored_outcome(&row), ErrorCode::UnrecognizedStatus),
            "status {status:?}: want error/unrecognized_status, got {:?}",
            row.outcome
        );
    }
}

/// Go: `TestDispatcher_UndecidedReadIsFailureNotIndeterminate`
#[tokio::test]
async fn undecided_read_is_failure_not_indeterminate() {
    let cases: [(&str, Option<OutcomeFn>, ActionStatus, ErrorCode); 2] = [
        // A status this build does not know.
        (
            "node-read-unrecognized",
            None,
            ActionStatus::from_text("half-done"),
            ErrorCode::UnrecognizedStatus,
        ),
        // A payload the builder cannot read.
        (
            "node-read-malformed",
            Some(failing_builder()),
            ActionStatus::Success,
            ErrorCode::MalformedPayload,
        ),
    ];
    for (target_id, outcome_fn, status, want) in cases {
        let row = settled_row(
            |harness| {
                let mut options = harness.options(
                    ActionType::NodePrune,
                    TargetType::Node,
                    target_id,
                    Duration::ZERO,
                );
                options
                    .params
                    .insert("dry_run".to_owned(), "true".to_owned());
                options.read_only = true;
                options.outcome_fn = outcome_fn;
                options
            },
            Reply::With(Box::new(answer_with(status))),
        )
        .await;
        assert_eq!(
            row.result, "failure",
            "{target_id}: nothing was mutated, so not indeterminate"
        );
        assert!(
            is_error(&stored_outcome(&row), want),
            "{target_id}: want error/{want}, got {:?}",
            row.outcome
        );
    }
}

/// Go: `TestDispatcher_OutcomeFnPanicSettles`
#[tokio::test]
async fn outcome_fn_panic_settles() {
    let row = settled_row(
        |harness| {
            let mut options = restart(harness, "ctr-panic");
            options.outcome_fn = Some(Arc::new(|_| panic!("builder bug")));
            options
        },
        Reply::With(Box::new(answer_with(ActionStatus::Success))),
    )
    .await;
    assert_eq!(row.result, "indeterminate");
    assert!(
        is_error(&stored_outcome(&row), ErrorCode::MalformedPayload),
        "want error/malformed_payload, got {:?}",
        row.outcome
    );
}

/// Go: `TestDispatcher_CallerOutcomeRecordedOnSuccess`
#[tokio::test]
async fn caller_outcome_recorded_on_success() {
    let row = settled_row(
        |harness| {
            let mut options = restart(harness, "ctr-success");
            options.outcome = Some(caller_restart(Some(PriorState::Running)));
            options
        },
        Reply::With(Box::new(answer_with(ActionStatus::Success))),
    )
    .await;
    assert_eq!(row.result, "success");
    assert!(
        matches!(
            stored_outcome(&row),
            Outcome::Lifecycle(arm) if arm.prior_state == Some(PriorState::Running)
        ),
        "want the caller's lifecycle facts, got {:?}",
        row.outcome
    );
}

/// Go: `TestDispatcher_OutcomeFnErrorSettlesIndeterminate`
#[tokio::test]
async fn outcome_fn_error_settles_indeterminate() {
    let row = settled_row(
        |harness| {
            let mut options = restart(harness, "ctr-malformed");
            options.outcome_fn = Some(failing_builder());
            options
        },
        Reply::With(Box::new(answer_with(ActionStatus::Success))),
    )
    .await;
    assert_eq!(row.result, "indeterminate");
    assert!(
        is_error(&stored_outcome(&row), ErrorCode::MalformedPayload),
        "want error/malformed_payload, got {:?}",
        row.outcome
    );
}

/// Go: `TestDispatcher_TimeoutDiscardsTheCallerOutcome`
#[tokio::test]
async fn timeout_discards_the_caller_outcome() {
    let ran = Arc::new(AtomicBool::new(false));
    let builder_ran = Arc::clone(&ran);
    let row = settled_row(
        move |harness| {
            let mut options = restart(harness, "ctr-timeout");
            options.timeout = Duration::from_millis(50);
            options.outcome = Some(caller_restart(None));
            options.outcome_fn = Some(Arc::new(move |_| {
                builder_ran.store(true, Ordering::SeqCst);
                Ok(None)
            }));
            options
        },
        Reply::Silent,
    )
    .await;
    assert!(
        !ran.load(Ordering::SeqCst),
        "the builder ran for an exchange that produced no answer"
    );
    assert_eq!(row.result, "indeterminate");
    assert!(
        is_error(&stored_outcome(&row), ErrorCode::Timeout),
        "want error/timeout, got {:?}",
        row.outcome
    );
}

/// Go: `TestDispatcher_ReportedErrorCodeBecomesTheOutcome`
#[tokio::test]
async fn reported_error_code_becomes_the_outcome() {
    let describes_nothing: OutcomeFn = Arc::new(|_| Ok(None));
    let cases: [(&str, Option<OutcomeFn>); 2] = [
        // No builder.
        ("ctr-failure", None),
        // A builder that describes nothing, as it does with a bare failure.
        ("ctr-failure-builder", Some(describes_nothing)),
    ];
    for (target_id, outcome_fn) in cases {
        let mut payload = answer_with(ActionStatus::Failure);
        payload.error = Some(ErrorPayload {
            code: wire::ErrorCode::Conflict,
            message: "container is not running".to_owned(),
        });
        let row = settled_row(
            |harness| {
                let mut options = restart(harness, target_id);
                options.outcome_fn = outcome_fn;
                options
            },
            Reply::With(Box::new(payload)),
        )
        .await;
        assert_eq!(row.result, "failure", "{target_id}");
        assert!(
            is_error(&stored_outcome(&row), ErrorCode::Conflict),
            "{target_id}: want error/conflict, got {:?}",
            row.outcome
        );
    }
}
