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

//! `resourceremove`'s own tests, and the answers its gate and refusal give.

use runhold_protocol::wire::{ActionResultPayload, ActionStatus, ErrorCode, ErrorPayload};

use super::*;
use crate::api::common::route_error;
use crate::api::testing::read;
use crate::dispatcher::RouteError;

/// A config's or a secret's prior state carries its name and creation time, and only those: a
/// third key would be the resource's content reaching an audit event.
/// Go: `TestIdentityPrevState`
#[test]
fn identity_prev_state_is_the_name_and_creation_time() {
    let state: serde_json::Value =
        serde_json::from_str(&identity_prev_state("db-password", "2026-09-20T10:00:00Z"))
            .expect("JSON");
    assert_eq!(
        state,
        serde_json::json!({"name": "db-password", "createdAt": "2026-09-20T10:00:00Z"})
    );
    // Go marshals a map: the keys come sorted, and its escapes apply.
    assert_eq!(
        identity_prev_state("<a&b>", ""),
        r#"{"createdAt":"","name":"\u003ca\u0026b\u003e"}"#
    );
}

/// A NULL creation time reads as empty and still gives a usable state.
/// Go: `TestIdentityPrevState_MissingCreationTime`
#[test]
fn identity_prev_state_missing_creation_time() {
    assert_eq!(
        identity_prev_state("tls-cert", ""),
        r#"{"createdAt":"","name":"tls-cert"}"#
    );
}

/// An agent that is not connected is a 502 about the cluster, not a 500 about Runhold. Go's
/// test also asserts no log line; `route_error` writes none on any path, having no default
/// branch to log in.
/// Go: `TestWriteRouteError_RecognizedFailureIsNotAControllerFault`
#[tokio::test]
async fn route_error_recognized_failure_is_not_a_controller_fault() {
    let answer = read(route_error(&RouteError::OwnerOffline("agent-1".to_owned()))).await;
    assert_eq!(
        (answer.status, answer.code()),
        (502, "agent_offline".to_owned())
    );
}

fn fields(eligible: bool, safety: &'static str) -> Fields {
    Fields {
        used_by: Vec::new(),
        safe_to_remove: safety,
        unknown_reason: None,
        removal_eligible: eligible,
        removal_blocked_reason: None,
    }
}

/// The gate's answers: an unsupported kind first, then the consumer answer, and an answer it does
/// not know is a refusal, never a permission.
#[tokio::test]
async fn the_safety_gate_refuses_all_but_safe() {
    assert!(gate_safety(&fields(true, "safe")).is_none());
    for (fields, code, message) in [
        (
            fields(false, "safe"),
            "removal_unsupported",
            "Runhold does not support removing this resource",
        ),
        (
            Fields {
                removal_blocked_reason: Some("a reason".to_owned()),
                ..fields(false, "safe")
            },
            "removal_unsupported",
            "a reason",
        ),
        (
            fields(true, "in-use"),
            "in_use",
            "the resource is still in use; remove or detach its consumers first",
        ),
        (
            fields(true, "unknown"),
            "safety_unknown",
            "Runhold cannot currently establish whether anything is using this resource",
        ),
        (
            Fields {
                unknown_reason: Some("stale".to_owned()),
                ..fields(true, "unknown")
            },
            "safety_unknown",
            "stale",
        ),
        (
            fields(true, "maybe"),
            "safety_unknown",
            "the removal-safety answer for this resource is not one Runhold understands",
        ),
    ] {
        let refused = read(gate_safety(&fields).expect("refused")).await;
        assert_eq!(refused.status, 409);
        let body = refused.json();
        assert_eq!(
            (body["code"].as_str(), body["message"].as_str()),
            (Some(code), Some(message))
        );
    }
}

/// A resource removal the agent refused answers with the agent's code: 409 for an explained
/// refusal, 502 for an unexplained one (`writeActionFailure`).
#[tokio::test]
async fn a_resource_refusal_keeps_the_agent_s_code() {
    let failed = |error: Option<ErrorPayload>| ActionResultPayload {
        status: ActionStatus::Failure,
        error,
        ..ActionResultPayload::default()
    };
    for (result, status, code, message) in [
        (
            failed(Some(ErrorPayload {
                code: ErrorCode::Conflict,
                message: "network has active endpoints".to_owned(),
            })),
            409,
            "conflict",
            "network has active endpoints",
        ),
        (
            failed(Some(ErrorPayload {
                code: ErrorCode::Internal,
                message: "boom".to_owned(),
            })),
            502,
            "internal",
            "boom",
        ),
        (
            failed(Some(ErrorPayload::default())),
            502,
            "internal",
            "the agent could not remove the resource",
        ),
        (
            failed(None),
            502,
            "internal",
            "the agent could not remove the resource",
        ),
    ] {
        let answer = read(resource_failure(&result)).await;
        assert_eq!(answer.status, status);
        let body = answer.json();
        assert_eq!(
            (body["code"].as_str(), body["message"].as_str()),
            (Some(code), Some(message))
        );
    }
}
