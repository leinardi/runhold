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
//! `outcome_test.go` (`TestOutcomeOfDispatch`, `TestNeedsAttention`) and `composeoutcome_test.go`.

use runhold_protocol::wire::COMPOSE_REFRESH_RESULT_VERSION;

use super::*;
use crate::audit::{DigestOutcome, marshal_outcome};
use crate::dispatcher::StopReason;

/// A digest of the stored shape; a shorter stand-in would be dropped by the constructor.
const LANDED_DIGEST: &str =
    "sha256:1111111111111111111111111111111111111111111111111111111111111111";

fn refresh_result(refresh: ComposeRefreshResult) -> ActionResultPayload {
    ActionResultPayload {
        compose_refresh: Some(ComposeRefreshResult {
            version: COMPOSE_REFRESH_RESULT_VERSION,
            ..refresh
        }),
        ..ActionResultPayload::default()
    }
}

fn outcome_of(refresh: ComposeRefreshResult) -> Option<Outcome> {
    compose_outcome_of(Some(&refresh_result(refresh))).expect("a readable result")
}

fn digest_arm(outcome: Option<Outcome>) -> DigestOutcome {
    match outcome {
        Some(Outcome::Digest(arm)) => arm,
        other => panic!("outcome = {other:?}, want a digest arm"),
    }
}

fn compose_answer(status: ActionStatus, determination: &str) -> ActionResultPayload {
    ActionResultPayload {
        status,
        ..refresh_result(ComposeRefreshResult {
            determination: determination.to_owned(),
            ..ComposeRefreshResult::default()
        })
    }
}

fn answered(status: ActionStatus) -> ActionResultPayload {
    ActionResultPayload {
        status,
        ..ActionResultPayload::default()
    }
}

/// `TestOutcomeOfDispatch`'s rows that end in a dispatcher error.
fn dispatch_error_rows() -> Vec<(&'static str, DispatchError, &'static str)> {
    vec![
        // Nothing was dispatched: a guard working as designed is not the workload's failure.
        (
            "the target was already leased",
            DispatchError::TargetBusy { holder: None },
            OUTCOME_SKIPPED,
        ),
        (
            "the target is quarantined",
            DispatchError::TargetQuarantined {
                operation_id: "op-1".to_owned(),
                reason: "indeterminate".to_owned(),
            },
            OUTCOME_SKIPPED,
        ),
        // The mutation was performed and only its record did not land.
        (
            "the record did not land",
            DispatchError::AuditIncomplete {
                operation_id: "op-1".to_owned(),
            },
            OUTCOME_TIMEOUT,
        ),
        // Go's `errNoAgentSession`, a plain error: any error the table does not name.
        (
            "the send never reached the agent",
            DispatchError::Store("no agent session".to_owned()),
            OUTCOME_FAILED,
        ),
        (
            "the agent stopped answering",
            DispatchError::AgentTimeout,
            OUTCOME_TIMEOUT,
        ),
        (
            "the agent disconnected before replying",
            DispatchError::AgentDisconnected {
                operation_id: Some("op-1".to_owned()),
            },
            OUTCOME_TIMEOUT,
        ),
        // Not a Go row: `ErrDispatchCanceled` is in Go's first case beside the timeout.
        (
            "the caller gave up",
            DispatchError::Canceled(StopReason::Canceled),
            OUTCOME_TIMEOUT,
        ),
    ]
}

/// Go: `TestOutcomeOfDispatch`
#[test]
fn outcome_of_dispatch_cases() {
    for (name, error, want) in &dispatch_error_rows() {
        assert_eq!(outcome_of_dispatch(Err(error)), *want, "{name}");
    }
    let answers = [
        (
            "the agent answered success",
            answered(ActionStatus::Success),
            OUTCOME_APPLIED,
        ),
        (
            "the agent answered failure",
            answered(ActionStatus::Failure),
            OUTCOME_FAILED,
        ),
        (
            "a partial from an action carrying no terminal state",
            answered(ActionStatus::Partial),
            OUTCOME_PARTIAL,
        ),
        (
            "a status this build does not recognize",
            answered(ActionStatus::Unknown("newer".to_owned())),
            OUTCOME_FAILED,
        ),
        (
            "a Compose refresh that landed",
            compose_answer(ActionStatus::Success, "refreshed"),
            OUTCOME_APPLIED,
        ),
        // Success on the wire, and nothing changed.
        (
            "a Compose refresh with nothing to do",
            compose_answer(ActionStatus::Success, "unchanged"),
            OUTCOME_SKIPPED,
        ),
        (
            "a Compose refresh Runhold saw end in a mixed state",
            compose_answer(ActionStatus::Partial, "mixed"),
            OUTCOME_PARTIAL,
        ),
        (
            "a Compose refresh Runhold could not evaluate",
            compose_answer(ActionStatus::Partial, "unevaluated"),
            OUTCOME_TIMEOUT,
        ),
        (
            "a Compose refresh that was force-killed",
            compose_answer(ActionStatus::Partial, "unknown"),
            OUTCOME_TIMEOUT,
        ),
        (
            "a Compose refusal, which never ran",
            compose_answer(ActionStatus::Failure, "refused"),
            OUTCOME_SKIPPED,
        ),
        // A result this build cannot read is a result it does not have.
        (
            "a determination from a newer agent",
            compose_answer(ActionStatus::Partial, "something-newer"),
            OUTCOME_TIMEOUT,
        ),
    ];
    for (name, answer, want) in &answers {
        assert_eq!(outcome_of_dispatch(Ok(answer)), *want, "{name}");
    }
}

/// Go: `TestNeedsAttention`
#[test]
fn needs_attention_cases() {
    for (outcome, want) in [
        (OUTCOME_APPLIED, false),
        (OUTCOME_SKIPPED, false),
        (OUTCOME_FAILED, true),
        (OUTCOME_PARTIAL, true),
        (OUTCOME_TIMEOUT, true),
    ] {
        assert_eq!(needs_attention(outcome), want, "{outcome}");
    }
}

/// No Go test covers `DecisionOfOutcome`; this pins its switch.
#[test]
fn decision_of_outcome_cases() {
    for (outcome, want) in [
        (OUTCOME_APPLIED, "applied"),
        (OUTCOME_FAILED, "unknown"),
        (OUTCOME_PARTIAL, "unknown"),
        (OUTCOME_TIMEOUT, "unknown"),
        (OUTCOME_SKIPPED, "skipped"),
        ("", "skipped"),
    ] {
        assert_eq!(decision_of_outcome(outcome), want, "{outcome:?}");
    }
}

/// The whole vocabulary: a determination is never answered with a phrase claiming a refresh it
/// does not understand.
/// Go: `TestComposeOutcomeOf_EveryDetermination`
#[test]
fn compose_outcome_of_every_determination() {
    let cases = [
        (Determination::Refreshed, Some(DigestChange::Refreshed)),
        (Determination::Unchanged, Some(DigestChange::Unchanged)),
        (Determination::Mixed, Some(DigestChange::Mixed)),
        (Determination::Unevaluated, None),
        (Determination::Unauthorized, None),
        (Determination::Unknown, None),
        (Determination::Refused, None),
    ];
    for (determination, want) in cases {
        let outcome = outcome_of(ComposeRefreshResult {
            determination: determination.as_str().to_owned(),
            digest: LANDED_DIGEST.to_owned(),
            ..ComposeRefreshResult::default()
        });
        let Some(want) = want else {
            assert_eq!(outcome, None, "{determination:?}");
            continue;
        };
        let outcome = outcome.unwrap_or_else(|| panic!("no outcome for {determination:?}"));
        assert!(
            outcome.is_valid(),
            "{determination:?}: the outcome must validate"
        );
        let arm = digest_arm(Some(outcome));
        assert_eq!(arm.change, want, "{determination:?}");
        assert_eq!(arm.to, LANDED_DIGEST, "{determination:?}");
    }
}

/// A refusal names its gate, and the agent's prose never reaches the stored outcome.
/// Go: `TestComposeOutcomeOf_Refusal`
#[test]
fn compose_outcome_of_refusal() {
    let outcome = outcome_of(ComposeRefreshResult {
        determination: Determination::Refused.as_str().to_owned(),
        refusal: "no-registry-credential".to_owned(),
        detail: "no credential configured for registry.example.internal".to_owned(),
        exit_code: -1,
        ..ComposeRefreshResult::default()
    })
    .expect("a reason arm");
    let Outcome::Reason(arm) = &outcome else {
        panic!("outcome = {outcome:?}, want a reason arm");
    };
    assert_eq!(arm.phase, ReasonPhase::Preflight);
    assert_eq!(arm.reason, ReasonSlug::NoCredential);
    assert!(outcome.is_valid());
    let stored = marshal_outcome(Some(&outcome)).expect("stored");
    assert!(!stored.contains("registry.example.internal"), "{stored}");
}

/// A slug from a newer agent falls through rather than being stored as NULL.
/// Go: `TestComposeOutcomeOf_RefusalSlugUnknown`
#[test]
fn compose_outcome_of_refusal_slug_unknown() {
    let outcome = outcome_of(ComposeRefreshResult {
        determination: Determination::Refused.as_str().to_owned(),
        refusal: "a-gate-this-build-has-never-heard-of".to_owned(),
        exit_code: -1,
        ..ComposeRefreshResult::default()
    });
    assert_eq!(outcome, None);
}

/// Unchanged after a failed command is a failure, and no digest phrase contradicts it.
/// Go: `TestComposeOutcomeOf_UnchangedAfterFailure`
#[test]
fn compose_outcome_of_unchanged_after_failure() {
    let outcome = outcome_of(ComposeRefreshResult {
        determination: Determination::Unchanged.as_str().to_owned(),
        exit_code: 1,
        digest: LANDED_DIGEST.to_owned(),
        ..ComposeRefreshResult::default()
    });
    assert_eq!(outcome, None);
}

/// Go: `TestComposeOutcomeOf_Instances`
#[test]
fn compose_outcome_of_instances() {
    let instance = |number, refreshed, settled| ComposeInstanceResult {
        number,
        refreshed,
        settled,
        ..ComposeInstanceResult::default()
    };
    let arm = digest_arm(outcome_of(ComposeRefreshResult {
        determination: Determination::Mixed.as_str().to_owned(),
        instances: vec![
            instance(1, true, true),
            instance(2, true, false),
            instance(3, false, false),
        ],
        ..ComposeRefreshResult::default()
    }));
    assert_eq!(
        arm.instances,
        Some(DigestInstances {
            total: 3,
            refreshed: 2,
            settled: 1,
        })
    );
    assert_eq!(arm.to, "", "no shared digest, none recorded");
}

/// Go: `TestComposeOutcomeOf_RepoDigestIsRecordedBare`
#[test]
fn compose_outcome_of_repo_digest_is_recorded_bare() {
    let arm = digest_arm(outcome_of(ComposeRefreshResult {
        determination: Determination::Refreshed.as_str().to_owned(),
        digest: format!("localhost:5000/team/app@{LANDED_DIGEST}"),
        ..ComposeRefreshResult::default()
    }));
    assert_eq!(arm.to, LANDED_DIGEST);
}

/// Go: `TestComposeOutcomeOf_Unreadable`
#[test]
fn compose_outcome_of_unreadable() {
    let err = compose_outcome_of(Some(&refresh_result(ComposeRefreshResult {
        determination: "recreated-everything-twice".to_owned(),
        ..ComposeRefreshResult::default()
    })))
    .expect_err("an unreadable determination");
    assert_eq!(
        err.to_string(),
        "compose refresh result cannot be read: determination \"recreated-everything-twice\""
    );
}

/// Go: `TestComposeOutcomeOf_NoPayload`
#[test]
fn compose_outcome_of_no_payload() {
    assert_eq!(
        compose_outcome_of(Some(&ActionResultPayload::default())),
        Ok(None)
    );
    assert_eq!(compose_outcome_of(None), Ok(None));
}
