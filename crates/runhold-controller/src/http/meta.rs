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

//! The probes, the caller's own identity and the debug audit write (`meta_handlers.go`):
//! `/healthz` with Go's fixed body, `/readyz` with each audit sink's state, `/api/me`, and the
//! test-only `POST /api/_debug/audit`.

use axum::body::Body;
use http::header::CONTENT_TYPE;
use http::{HeaderValue, StatusCode};
use jiff::Timestamp;
use runhold_protocol::go_json::GoTime;
use serde::Serialize;

use crate::api::common::{self, CONTENT_TYPE_JSON, Response};
use crate::audit::{self, AuditResult, Auditor, TargetType, Trigger};
use crate::auth::identity::Identity;
use crate::http::upgrade;

#[cfg(test)]
mod tests;

/// The body of `/healthz`, written as is, without a newline.
const HEALTHZ: &str = r#"{"status":"ok"}"#;

/// `GET /healthz`.
pub(super) fn healthz() -> Response {
    let mut response = Response::new(Body::from(HEALTHZ));
    *response.status_mut() = StatusCode::OK;
    response
        .headers_mut()
        .insert(CONTENT_TYPE, HeaderValue::from_static(CONTENT_TYPE_JSON));
    response
}

/// The body of `/readyz` (`readyJSON`): the sinks are left out when there are none.
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct Ready<'sinks> {
    status: &'static str,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    audit_sinks: Vec<SinkJson<'sinks>>,
}

/// One audit sink's state (`auditSinkJSON`), each optional field `omitempty`.
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct SinkJson<'status> {
    #[serde(rename = "type")]
    kind: &'status str,
    target: &'status str,
    healthy: bool,
    #[serde(skip_serializing_if = "str::is_empty")]
    last_error: &'status str,
    #[serde(skip_serializing_if = "Option::is_none")]
    last_attempt: Option<GoTime>,
    #[serde(skip_serializing_if = "is_zero")]
    dropped: i64,
}

#[expect(
    clippy::trivially_copy_pass_by_ref,
    reason = "serde's skip_serializing_if passes the field by reference"
)]
const fn is_zero(count: &i64) -> bool {
    *count == 0
}

/// `GET /readyz`: ready, with each configured audit sink's health.
pub(super) fn readyz(auditor: &Auditor) -> Response {
    let statuses = auditor.sink_status();
    let audit_sinks = statuses
        .iter()
        .map(|status| SinkJson {
            kind: &status.kind,
            target: &status.target,
            healthy: status.healthy,
            last_error: &status.last_error,
            last_attempt: status.last_attempt.map(GoTime::utc),
            dropped: status.dropped,
        })
        .collect();
    common::json(
        "encode readyz response",
        &Ready {
            status: "ready",
            audit_sinks,
        },
    )
}

/// The body of a debug audit write, written as is, without a newline.
const DEBUG_AUDIT_OK: &str = r#"{"status":"ok"}"#;

/// `POST /api/_debug/audit`: records one fixed event through the full auditor, so a black-box
/// test can watch it reach the log, the sinks and the stream (`handleDebugAudit`). The body is
/// never read.
pub(super) async fn debug_audit(auditor: &Auditor, now: Timestamp) -> Response {
    let mut event = audit::Event {
        operation_id: String::new(),
        run_id: String::new(),
        trigger: Trigger::Manual,
        actor: "debug".to_owned(),
        target_type: TargetType::Service,
        target_id: "debug-target".to_owned(),
        target_name: String::new(),
        node_id: String::new(),
        action: "debug_write".to_owned(),
        prev_state: String::new(),
        result: AuditResult::Success,
        error_details: String::new(),
        started_at: now,
        ended_at: Some(now),
        outcome: None,
    };
    if auditor.record(&mut event).await.is_err() {
        return upgrade::plain(
            StatusCode::INTERNAL_SERVER_ERROR,
            "failed to record audit event",
        );
    }
    let mut response = Response::new(Body::from(DEBUG_AUDIT_OK));
    *response.status_mut() = StatusCode::CREATED;
    response
        .headers_mut()
        .insert(CONTENT_TYPE, HeaderValue::from_static(CONTENT_TYPE_JSON));
    response
}

/// The body of `/api/me` (`meJSON`): the actor is both the subject and the display name.
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct Me<'identity> {
    subject: &'identity str,
    display_name: &'identity str,
    role: &'identity str,
    source: &'identity str,
}

/// `GET /api/me`: who the request authenticated as. Without an identity, which the protected
/// group never lets through, every field is empty, as Go's zero identity.
pub(super) fn me(identity: Option<&Identity>) -> Response {
    let (actor, role, source) = identity.map_or(("", "", ""), |identity| {
        (
            identity.actor.as_str(),
            identity.role.as_str(),
            identity.source.as_str(),
        )
    });
    common::json(
        "encode me response",
        &Me {
            subject: actor,
            display_name: actor,
            role,
            source,
        },
    )
}
