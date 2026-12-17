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
//! The dispatch's line, and how a tracked refresh's settlement reads its answer.

use runhold_protocol::wire::{
    ActionStatus, ErrorCode, ErrorPayload, RolloutKind, ServiceUpdateResult, UpdateLanded,
};

use super::*;
use crate::maintenance::refresh::ApplyError;
use crate::maintenance::report::RESULT_UNRESOLVED;

fn wrote(rollout: RolloutKind) -> ActionResultPayload {
    ActionResultPayload {
        status: ActionStatus::Success,
        service_update: Some(ServiceUpdateResult {
            written_at_version: Some(42),
            old_image: "app:1@sha256:old".to_owned(),
            new_image: "app:1@sha256:new".to_owned(),
            rollout,
            ..ServiceUpdateResult::default()
        }),
        ..ActionResultPayload::default()
    }
}

/// The failure text is the one the runner's `ApplyError` displays, so the stored line and the
/// in-run line say the same.
#[test]
fn the_failure_text_is_the_apply_error_s() {
    let error = ApplyError {
        service_id: "svc-1".to_owned(),
        source: DispatchError::AgentTimeout,
    };
    assert_eq!(
        failure_text("svc-1", &DispatchError::AgentTimeout),
        error.to_string()
    );
}

/// The dispatch's line for each way a refresh can end.
#[test]
fn dispatch_lines() {
    assert_eq!(
        dispatch_line("svc-1", Ok(&wrote(RolloutKind::Rolling))),
        (RESULT_UPDATED, "refreshed to new digest".to_owned())
    );
    assert_eq!(
        dispatch_line("svc-1", Err(&DispatchError::AgentTimeout)),
        (RESULT_FAILED, OUTCOME_UNKNOWN_DETAIL.to_owned())
    );
    let handed_off = DispatchError::HandedOff {
        operation_id: "op-1".to_owned(),
    };
    assert_eq!(
        dispatch_line("svc-1", Err(&handed_off)),
        (RESULT_UNRESOLVED, handed_off.to_string())
    );
    let busy = DispatchError::TargetBusy { holder: None };
    assert_eq!(dispatch_line("svc-1", Err(&busy)).0, RESULT_SKIPPED);
    let refused = ActionResultPayload {
        status: ActionStatus::Failure,
        error: Some(ErrorPayload {
            code: ErrorCode::Internal,
            message: "refresh service image digest: boom".to_owned(),
        }),
        ..ActionResultPayload::default()
    };
    assert_eq!(
        dispatch_line("svc-1", Ok(&refused)),
        (
            RESULT_FAILED,
            "refresh service image digest: boom".to_owned()
        )
    );
}

/// A landed refresh waits with what the agent wrote; one that rolls nothing out or landed
/// nothing does not wait; an ambiguous one waits with its own line, redacted before it is stored.
#[test]
fn settled_rollouts() {
    assert_eq!(
        settled_rollout("svc-1", Ok(&wrote(RolloutKind::Rolling))),
        RolloutSettled::Waiting {
            floor: Some(42),
            old_image: Some("app:1@sha256:old".to_owned()),
            new_image: Some("app:1@sha256:new".to_owned()),
            ambiguous: None,
        }
    );
    assert_eq!(
        settled_rollout("svc-1", Ok(&wrote(RolloutKind::None))),
        RolloutSettled::None
    );
    assert_eq!(
        settled_rollout("svc-1", Err(&DispatchError::NotSent)),
        RolloutSettled::None
    );
    // An old agent's bare success: landed, with nothing reported.
    assert_eq!(
        settled_rollout(
            "svc-1",
            Ok(&ActionResultPayload {
                status: ActionStatus::Success,
                ..ActionResultPayload::default()
            })
        ),
        RolloutSettled::Waiting {
            floor: None,
            old_image: None,
            new_image: None,
            ambiguous: None,
        }
    );
    let lost = ActionResultPayload {
        status: ActionStatus::Failure,
        error: Some(ErrorPayload {
            code: ErrorCode::Internal,
            message: "refresh service image digest: Post https://user:hunter2@registry: EOF"
                .to_owned(),
        }),
        service_update: Some(ServiceUpdateResult {
            landed: UpdateLanded::Maybe,
            ..ServiceUpdateResult::default()
        }),
        ..ActionResultPayload::default()
    };
    let RolloutSettled::Waiting {
        floor,
        ambiguous: Some((result, detail)),
        ..
    } = settled_rollout("svc-1", Ok(&lost))
    else {
        panic!("an ambiguous answer is waited on with its line");
    };
    assert_eq!(floor, None);
    assert_eq!(result, RESULT_FAILED);
    assert!(!detail.contains("hunter2"), "{detail}");
}
