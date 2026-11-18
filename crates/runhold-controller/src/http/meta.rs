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

//! The probes and the caller's own identity (`meta_handlers.go`): `/healthz` and `/readyz` with
//! Go's fixed bodies, and `/api/me`.
//!
//! `/readyz` gains the audit sinks' state with the sink auditor, in M4 phase 6; until then it is
//! Go's answer without sinks, whose array `omitempty` leaves out.

use axum::body::Body;
use http::header::CONTENT_TYPE;
use http::{HeaderValue, StatusCode};
use serde::Serialize;

use crate::api::common::{self, CONTENT_TYPE_JSON, Response};
use crate::auth::identity::Identity;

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

/// The body of `/readyz` (`readyJSON`).
#[derive(Debug, Serialize)]
struct Ready {
    status: &'static str,
}

/// `GET /readyz`.
pub(super) fn readyz() -> Response {
    common::json("encode readyz response", &Ready { status: "ready" })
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
