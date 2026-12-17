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

//! The answers every handler shares (`internal/api/apierr`): the error envelope with Go's codes,
//! texts and statuses, the JSON writers, the list envelope and its pagination, the query
//! parameter spellings, and the action outcomes.
//!
//! Every body is written as Go's `json.Encoder` writes it (`runhold_protocol::go_json`, then a
//! newline), except [`accepted`]'s, which Go marshals whole without one.
//!
//! `IsCanceled` has no counterpart: a cancelled request has no error of its own in Rust. Its
//! future is dropped, and nothing is answered or logged, so the debug branch `WriteInternal` and
//! `LogDegraded` keep for one has nothing to catch.

use std::fmt::Display;

use axum::body::Body;
use http::header::{CONTENT_TYPE, LOCATION, RETRY_AFTER};
use http::{HeaderMap, HeaderValue, StatusCode};
use runhold_protocol::go_json;
use runhold_protocol::wire::{ActionResultPayload, ActionStatus, ActionType, ErrorCode};
use serde::Serialize;

use crate::auth::identity::Identity;
use crate::dispatcher::{DispatchError, RouteError};

pub mod inspect;
pub mod removal;

#[cfg(test)]
mod tests;

/// The response every handler returns.
pub type Response = http::Response<Body>;

/// The content type of every JSON answer.
pub const CONTENT_TYPE_JSON: &str = "application/json";

/// The page size when the request names none (`defaultLimit`).
const DEFAULT_LIMIT: usize = 100;
/// The largest page a request may ask for (`maxLimit`).
const MAX_LIMIT: usize = 500;

/// A decided non-answer from the agent within the action budget.
pub const CODE_TIMEOUT: &str = "timeout";
/// Another operation holds the target's dispatch lease.
pub const CODE_TARGET_BUSY: &str = "target_busy";
/// The target's last outcome was never resolved and nobody has acknowledged it.
pub const CODE_TARGET_QUARANTINED: &str = "target_quarantined";
/// The mutation was performed but its record did not land.
pub const CODE_AUDIT_RECORD_INCOMPLETE: &str = "audit_record_incomplete";
/// The agent's session ended after the action was sent and before it answered.
pub const CODE_AGENT_DISCONNECTED: &str = "agent_disconnected";
/// The controller has stopped admitting operations.
pub const CODE_SHUTTING_DOWN: &str = "shutting_down";
/// No agent owns the resource (`resourceremove.CodeNoAgent`).
pub const CODE_NO_AGENT: &str = "no_agent";
/// The owning agent is not connected (`CodeAgentOffline`).
pub const CODE_AGENT_OFFLINE: &str = "agent_offline";
/// No Swarm manager is connected to take the action (`CodeNoManager`).
pub const CODE_NO_MANAGER: &str = "no_manager";
/// The resource's scope cannot be routed (`CodeRemovalUnsupported`).
pub const CODE_REMOVAL_UNSUPPORTED: &str = "removal_unsupported";
/// The fallback code of an action the agent refused without saying why.
pub const CODE_ACTION_FAILED: &str = "action_failed";

/// The `Retry-After` of a refused admission, in seconds: long enough for a restarting controller
/// to come back, short enough that a client retrying it is not idle long.
const SHUTTING_DOWN_RETRY_AFTER: HeaderValue = HeaderValue::from_static("5");

/// The `message` of [`agent_disconnected`] (`dispatcher.ErrAgentDisconnected`).
const AGENT_DISCONNECTED: &str = "agent disconnected before replying";

/// The error envelope (`errJSON`).
#[derive(Debug, Serialize)]
struct ErrorJson<'text> {
    code: &'text str,
    message: &'text str,
}

/// The envelope every list endpoint answers with (`ListJSON`): the page of items and the total
/// the page was cut from.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct List<T> {
    /// The page.
    pub items: Vec<T>,
    /// Every row the page was cut from.
    pub total: usize,
}

/// The 207 body of a mutation that happened but could not be fully recorded
/// (`IncompleteRecordResponse`). `mutation_performed` is what tells a client not to retry.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct IncompleteRecord {
    /// The operation whose intent the sweep will settle.
    pub operation_id: String,
    /// Always true: the action took effect.
    pub mutation_performed: bool,
    /// [`CODE_AUDIT_RECORD_INCOMPLETE`].
    pub code: String,
    /// What to do: nothing.
    pub message: String,
}

/// The 202 body of every dispatched action (`ActionAcceptedResponse`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ActionAccepted {
    /// The operation the audit event will settle into.
    pub operation_id: String,
    /// Always `accepted`.
    pub status: String,
    /// What was accepted.
    pub message: String,
}

/// Go's `json.Encoder.Encode`: `json.Marshal`, then a newline.
///
/// # Errors
///
/// What `value`'s `Serialize` refuses.
pub fn encode<T: ?Sized + Serialize>(value: &T) -> Result<Vec<u8>, serde_json::Error> {
    let mut bytes = go_json::to_vec(value)?;
    bytes.push(b'\n');
    Ok(bytes)
}

/// A response of `status` with `body`, typed JSON.
fn json_response(status: StatusCode, body: Vec<u8>) -> Response {
    let mut response = Response::new(Body::from(body));
    *response.status_mut() = status;
    response
        .headers_mut()
        .insert(CONTENT_TYPE, HeaderValue::from_static(CONTENT_TYPE_JSON));
    response
}

/// The error envelope with `status`, `code` and `message` (`WriteError`).
#[must_use]
pub fn error(status: StatusCode, code: &str, message: &str) -> Response {
    json_status(
        status,
        "encode error response",
        &ErrorJson { code, message },
    )
}

/// 401 `unauthenticated` (`WriteUnauthenticated`).
#[must_use]
pub fn unauthenticated() -> Response {
    error(
        StatusCode::UNAUTHORIZED,
        "unauthenticated",
        "authentication required",
    )
}

/// 403 `forbidden` (`WriteForbidden`).
#[must_use]
pub fn forbidden() -> Response {
    error(
        StatusCode::FORBIDDEN,
        "forbidden",
        "insufficient permissions",
    )
}

/// 404 `not_found` (`WriteNotFound`).
#[must_use]
pub fn not_found() -> Response {
    error(StatusCode::NOT_FOUND, "not_found", "resource not found")
}

/// Logs `error` under `action` and answers 500 `internal_error` (`WriteInternal`).
#[must_use]
pub fn internal(action: &str, error: &dyn Display) -> Response {
    log_failure(action, error);
    self::error(
        StatusCode::INTERNAL_SERVER_ERROR,
        "internal_error",
        "internal server error",
    )
}

/// Logs a request-fatal error under `action`, for a handler that writes its own body
/// (`LogFailure`).
pub fn log_failure(action: &str, error: &dyn Display) {
    tracing::error!(err = %error, "{action}");
}

/// Logs a read that failed without failing the request it served (`LogDegraded`): the answer
/// goes out without what the read would have added.
pub fn log_degraded(action: &str, error: &dyn Display) {
    tracing::warn!(err = %error, "{action}");
}

/// A stored JSON document written as it is, compacted and with Go's escapes (Go's
/// `json.RawMessage`). A document that does not parse fails the encoding, as Go's `Marshal` of
/// one does.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct RawJson<'text>(pub &'text str);

impl Serialize for RawJson<'_> {
    fn serialize<S: serde::Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        serde_json::value::RawValue::from_string(self.0.to_owned())
            .map_err(serde::ser::Error::custom)?
            .serialize(serializer)
    }
}

/// Answers `status` with `body` as JSON (`WriteJSONStatus`). Go sends the status before
/// encoding, so an encode failure only logs, under `action`, and the body stays empty.
#[must_use]
pub fn json_status<T: ?Sized + Serialize>(status: StatusCode, action: &str, body: &T) -> Response {
    match encode(body) {
        Ok(bytes) => json_response(status, bytes),
        Err(error) => {
            tracing::error!(err = %error, "{action}");
            json_response(status, Vec::new())
        }
    }
}

/// Answers 200 with `body` as JSON (`WriteJSON`); an encode failure is a 500 logged under
/// `action`.
#[must_use]
pub fn json<T: ?Sized + Serialize>(action: &str, body: &T) -> Response {
    match encode(body) {
        Ok(bytes) => json_response(StatusCode::OK, bytes),
        Err(error) => internal(action, &error),
    }
}

/// Answers 200 with `body` marshaled whole, without the encoder's newline, as a handler that
/// writes `json.Marshal`'s bytes itself does; an encode failure is a 500 logged under `action`.
#[must_use]
pub fn marshaled<T: ?Sized + Serialize>(action: &str, body: &T) -> Response {
    match go_json::to_vec(body) {
        Ok(bytes) => json_response(StatusCode::OK, bytes),
        Err(error) => internal(action, &error),
    }
}

/// The answer to a route no agent can take (`resourceremove.WriteRouteError`): 502 with the
/// missing owner or manager named, 409 for a scope that cannot be routed. A removal waits for a
/// confirmed manager and a read only for a leader claimant, but either way the missing piece is
/// a manager, so both answer `no_manager`. Go's fallback to `WriteInternal` under the route's
/// action has no case here: every [`RouteError`] has its own answer.
#[must_use]
pub fn route_error(error: &RouteError) -> Response {
    let (status, code) = match error {
        RouteError::OwnerUnknown => (StatusCode::BAD_GATEWAY, CODE_NO_AGENT),
        RouteError::OwnerOffline(_) => (StatusCode::BAD_GATEWAY, CODE_AGENT_OFFLINE),
        RouteError::NoConfirmedManager | RouteError::NoManager => {
            (StatusCode::BAD_GATEWAY, CODE_NO_MANAGER)
        }
        RouteError::UnroutableScope(_) => (StatusCode::CONFLICT, CODE_REMOVAL_UNSUPPORTED),
    };
    self::error(status, code, &error.to_string())
}

/// 204 with no body, as a handler that only writes the status answers.
#[must_use]
pub fn no_content() -> Response {
    let mut response = Response::new(Body::empty());
    *response.status_mut() = StatusCode::NO_CONTENT;
    response
}

/// Answers 200 with the list envelope (`WriteList`).
#[must_use]
pub fn list<T: Serialize>(action: &str, items: Vec<T>, total: usize) -> Response {
    json(action, &List { items, total })
}

/// Whether a query found no row (`IsNotFound`, Go's `sql.ErrNoRows`).
#[must_use]
pub fn is_not_found(error: &sqlx::Error) -> bool {
    matches!(error, sqlx::Error::RowNotFound)
}

/// The value of `name` in a raw query string, as Go's `url.Values.Get` reads it: the first
/// occurrence, `+` and escapes decoded; a pair with a `;` or a bad escape is skipped, as
/// `url.ParseQuery` skips it. `None` when it is absent.
#[must_use]
pub fn query_value(query: Option<&str>, name: &str) -> Option<String> {
    query?.split('&').find_map(|pair| {
        if pair.is_empty() || pair.contains(';') {
            return None;
        }
        let (key, value) = pair.split_once('=').unwrap_or((pair, ""));
        (query_unescape(key)? == name)
            .then(|| query_unescape(value))
            .flatten()
    })
}

/// Go's `url.QueryUnescape`: `+` is a space, `%XX` a byte; a malformed escape or a result that is
/// not UTF-8 is refused.
fn query_unescape(text: &str) -> Option<String> {
    let bytes = text.as_bytes();
    let mut decoded = Vec::with_capacity(bytes.len());
    let mut index = 0;
    while let Some(&byte) = bytes.get(index) {
        match byte {
            b'+' => decoded.push(b' '),
            b'%' => {
                let high = hex_value(*bytes.get(index + 1)?)?;
                let low = hex_value(*bytes.get(index + 2)?)?;
                decoded.push(high << 4 | low);
                index += 2;
            }
            other => decoded.push(other),
        }
        index += 1;
    }
    String::from_utf8(decoded).ok()
}

fn hex_value(digit: u8) -> Option<u8> {
    char::from(digit)
        .to_digit(16)
        .and_then(|value| u8::try_from(value).ok())
}

/// The limit and offset of a list request (`ParsePagination`): the limit 100 by default and at
/// most 500, the offset 0 by default; a value that is not a number in range is the default.
#[must_use]
pub fn parse_pagination(query: Option<&str>) -> (usize, usize) {
    let number = |name| query_value(query, name).and_then(|raw| raw.parse::<i64>().ok());
    let limit = number("limit")
        .filter(|limit| *limit > 0)
        .and_then(|limit| usize::try_from(limit).ok())
        .map_or(DEFAULT_LIMIT, |limit| limit.min(MAX_LIMIT));
    let offset = number("offset")
        .filter(|offset| *offset >= 0)
        .and_then(|offset| usize::try_from(offset).ok())
        .unwrap_or(0);
    (limit, offset)
}

/// The page of `items` at `offset`, at most `limit` long (`Paginate`); empty past the end.
#[must_use]
pub fn paginate<T>(items: &[T], offset: usize, limit: usize) -> &[T] {
    let Some(rest) = items.get(offset..) else {
        return &[];
    };
    rest.get(..limit).unwrap_or(rest)
}

/// Answers a list request with one page of `rows` (`RespondPage`): the limit and offset from the
/// query, the total over every row, and only the page's rows mapped to their JSON shape.
#[must_use]
pub fn respond_page<'rows, R, J: Serialize>(
    query: Option<&str>,
    action: &str,
    rows: &'rows [R],
    map: impl Fn(&'rows R) -> J,
) -> Response {
    let (limit, offset) = parse_pagination(query);
    let items = paginate(rows, offset, limit).iter().map(map).collect();
    list(action, items, rows.len())
}

/// The agent filter of a query (`AgentIDParam`): the spec's `agentId`, else the older `agent_id`.
#[must_use]
pub fn agent_id_param(query: Option<&str>) -> String {
    first_param(query, &["agentId", "agent_id"])
}

/// The first of several spellings of a query parameter that is present and not empty
/// (`FirstParam`); empty when none is.
#[must_use]
pub fn first_param(query: Option<&str>, names: &[&str]) -> String {
    names
        .iter()
        .find_map(|name| query_value(query, name).filter(|value| !value.is_empty()))
        .unwrap_or_default()
}

/// Answers 202 with `Location` at the audit event the operation settles into (`WriteAccepted`).
/// The body is marshaled whole, without a newline; one that cannot be leaves the 202 empty.
#[must_use]
pub fn accepted<T: ?Sized + Serialize>(operation_id: &str, body: &T) -> Response {
    let mut response = json_response(
        StatusCode::ACCEPTED,
        go_json::to_vec(body).unwrap_or_default(),
    );
    if let Ok(location) = HeaderValue::try_from(format!("/api/audit/{operation_id}")) {
        response.headers_mut().insert(LOCATION, location);
    }
    response
}

/// Answers 202 for an action handed to an agent (`WriteActionAccepted`).
#[must_use]
pub fn action_accepted(operation_id: &str, message: &str) -> Response {
    accepted(
        operation_id,
        &ActionAccepted {
            operation_id: operation_id.to_owned(),
            status: "accepted".to_owned(),
            message: message.to_owned(),
        },
    )
}

/// Reports an action the agent ran and refused, with the agent's own code and message
/// (`WriteActionFailure`): 409 for a service update refused before the engine was touched, or a
/// pinned refresh of a service redeployed since its check, 500 for anything else, and
/// `action_failed` when the agent said nothing.
#[must_use]
pub fn action_failure(result: &ActionResultPayload) -> Response {
    match &result.error {
        Some(failure) => {
            let status = if matches!(
                failure.code,
                ErrorCode::ServiceUpdateUnsupported | ErrorCode::SpecChanged
            ) {
                StatusCode::CONFLICT
            } else {
                StatusCode::INTERNAL_SERVER_ERROR
            };
            error(status, failure.code.as_str(), &failure.message)
        }
        None => error(
            StatusCode::INTERNAL_SERVER_ERROR,
            CODE_ACTION_FAILED,
            "action failed",
        ),
    }
}

/// The answer to an action dispatched for its client (`Run`'s callers): the dispatch's refusal
/// (`WriteDispatchError` under `dispatch <action>`), the agent's (`WriteActionFailure`), or
/// 202 with `accepted` (`WriteActionAccepted`). Only a failure is a refusal: a partial
/// outcome is accepted, as Go's handlers compare with `failure` alone.
#[must_use]
pub fn action_answer(
    action: &ActionType,
    outcome: &Result<ActionResultPayload, DispatchError>,
    accepted: &str,
) -> Response {
    match outcome {
        Ok(result) if result.status == ActionStatus::Failure => action_failure(result),
        Ok(result) => action_accepted(&result.operation_id, accepted),
        Err(error) => dispatch_error(&format!("dispatch {action}"), error),
    }
}

/// What a mutating route reads off its request besides its path: who asks, and whether they
/// override the protect label (`protectoverride.Requested`).
#[derive(Debug, Clone, Copy)]
pub struct Mutation<'req> {
    /// The caller.
    pub identity: Option<&'req Identity>,
    /// Whether the caller drops the protect label for this action.
    pub protect: ProtectLabel,
}

impl<'req> Mutation<'req> {
    /// The mutation `identity` asks for with `headers` and `query`.
    #[must_use]
    pub fn of(identity: Option<&'req Identity>, headers: &HeaderMap, query: Option<&str>) -> Self {
        let protect = if crate::inventory::protect_override::requested(headers, query) {
            ProtectLabel::Override
        } else {
            ProtectLabel::Honor
        };
        Self { identity, protect }
    }

    /// Whether the caller overrides the protect label.
    #[must_use]
    pub fn overrides(&self) -> bool {
        self.protect == ProtectLabel::Override
    }
}

/// Whether an admin's action honors `runhold.prune.protect` or overrides it.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ProtectLabel {
    /// The label blocks the action.
    Honor,
    /// The admin drops the label for this action (`X-Runhold-Override: true`).
    Override,
}

/// The 207 for a performed but unrecorded mutation (`WriteIncompleteRecord`).
#[must_use]
pub fn incomplete_record(operation_id: &str) -> Response {
    json_status(
        StatusCode::MULTI_STATUS,
        "encode incomplete-record response",
        &IncompleteRecord {
            operation_id: operation_id.to_owned(),
            mutation_performed: true,
            code: CODE_AUDIT_RECORD_INCOMPLETE.to_owned(),
            message: "the action was performed but its audit record could not be written; \
                      do not retry \u{2014} the pending intent will be settled automatically"
                .to_owned(),
        },
    )
}

/// 503 for an operation refused because the controller is shutting down, with `Retry-After: 5`
/// (`WriteShuttingDown`). Nothing was started, so it is safe to retry.
#[must_use]
pub fn shutting_down() -> Response {
    let mut response = error(
        StatusCode::SERVICE_UNAVAILABLE,
        CODE_SHUTTING_DOWN,
        "the controller is shutting down; retry shortly",
    );
    response
        .headers_mut()
        .insert(RETRY_AFTER, SHUTTING_DOWN_RETRY_AFTER);
    response
}

/// 502 for an exchange whose agent went away before replying (`writeAgentDisconnected`); a
/// mutation names its operation, whose audit row is indeterminate.
#[must_use]
pub fn agent_disconnected(operation_id: Option<&str>) -> Response {
    let message = match operation_id {
        Some(operation_id) => format!(
            "{AGENT_DISCONNECTED}; the action may have taken effect (operation {operation_id})"
        ),
        None => AGENT_DISCONNECTED.to_owned(),
    };
    error(StatusCode::BAD_GATEWAY, CODE_AGENT_DISCONNECTED, &message)
}

/// The answer to a dispatch that returned no result (`WriteDispatchError`): each outcome the
/// dispatcher decided maps to its own status and code, and only an unrecognized failure reaches
/// [`internal`], logged under `action`. A busy target is an answer, not a fault, so it logs
/// nothing.
#[must_use]
pub fn dispatch_error(action: &str, error: &DispatchError) -> Response {
    dispatch_error_as(action, error, error)
}

/// [`dispatch_error`] for a dispatch error a caller wrapped (the refresher's `ApplyError`): the
/// same mapping, with the busy and quarantined refusals and the logged failure carrying
/// `wrapped`'s text, as Go's `WriteDispatchError` writes `err.Error()` of whatever it is handed.
#[must_use]
pub fn dispatch_error_as(action: &str, error: &DispatchError, wrapped: &dyn Display) -> Response {
    match error {
        DispatchError::AgentTimeout => self::error(
            StatusCode::GATEWAY_TIMEOUT,
            CODE_TIMEOUT,
            "agent did not respond in time",
        ),
        // 409, not 429: the caller is not being rate limited, it is being told that this target
        // already has work in flight. The message names the holding operation.
        DispatchError::TargetBusy { .. } => {
            self::error(StatusCode::CONFLICT, CODE_TARGET_BUSY, &wrapped.to_string())
        }
        DispatchError::TargetQuarantined { .. } => self::error(
            StatusCode::CONFLICT,
            CODE_TARGET_QUARANTINED,
            &wrapped.to_string(),
        ),
        DispatchError::AuditIncomplete { operation_id, .. } => incomplete_record(operation_id),
        DispatchError::AgentDisconnected { operation_id } => {
            agent_disconnected(operation_id.as_deref())
        }
        // Cut off before anything was sent: safe to retry.
        DispatchError::ShuttingDown | DispatchError::NotSent => shutting_down(),
        // Nothing was sent either, but the lease is still held until the sweep settles it.
        DispatchError::NotSentUnreleased { .. } => {
            let mut response = self::error(
                StatusCode::SERVICE_UNAVAILABLE,
                CODE_SHUTTING_DOWN,
                &wrapped.to_string(),
            );
            response
                .headers_mut()
                .insert(RETRY_AFTER, SHUTTING_DOWN_RETRY_AFTER);
            response
        }
        // Sent, then cut off before the agent replied: it may have taken effect, so the answer
        // names the operation and promises nothing about a retry.
        DispatchError::HandedOff { operation_id } | DispatchError::Abandoned { operation_id } => {
            agent_disconnected(Some(operation_id))
        }
        DispatchError::Canceled(_)
        | DispatchError::Send { .. }
        | DispatchError::Encode { .. }
        | DispatchError::Store(_)
        | DispatchError::NoResult => internal(action, wrapped),
    }
}
