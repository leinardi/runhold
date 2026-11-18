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
 * Adapted from bitgauge/src/server/middleware.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! The middleware every request passes, in `buildRouter`'s order: the request ID, panic
//! recovery, the security headers; and the `/api` mount's `Cache-Control: no-store`
//! (`http_surface.go`).
//!
//! A Rust handler returns its whole response, so what Go's middleware set on the header map
//! before calling the handler is set here after it, without replacing a value the handler chose.

use std::future::Future;
use std::panic::AssertUnwindSafe;
use std::sync::OnceLock;
use std::sync::atomic::{AtomicU64, Ordering};

use axum::body::Body;
use base64::Engine as _;
use futures_util::FutureExt as _;
use http::header::{
    CACHE_CONTROL, CONNECTION, REFERRER_POLICY, X_CONTENT_TYPE_OPTIONS, X_FRAME_OPTIONS,
};
use http::{HeaderName, HeaderValue, Request, StatusCode};

use crate::api::common::Response;

#[cfg(test)]
mod tests;

/// The header a caller may name its request with (chi's `RequestIDHeader`).
pub const REQUEST_ID_HEADER: HeaderName = HeaderName::from_static("x-request-id");

/// The request's ID, in its extensions (chi's `RequestID`): the caller's `X-Request-Id`, else
/// `<host>/<random>-<counter>`. Nothing answers or logs it yet; it is there for whatever logs a
/// request.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RequestId(pub String);

/// The process's request counter.
static COUNTER: AtomicU64 = AtomicU64::new(0);

/// The prefix of a generated ID: the host name (`localhost` when it is unknown) and ten random
/// base64 characters, `+` and `/` removed, as chi builds it once per process.
fn prefix() -> &'static str {
    static PREFIX: OnceLock<String> = OnceLock::new();
    PREFIX.get_or_init(|| {
        let host = std::fs::read_to_string("/proc/sys/kernel/hostname")
            .map(|name| name.trim().to_owned())
            .ok()
            .filter(|name| !name.is_empty())
            .unwrap_or_else(|| "localhost".to_owned());
        let mut random = String::new();
        while random.len() < 10 {
            let mut buffer = [0_u8; 12];
            if getrandom::fill(&mut buffer).is_err() {
                break;
            }
            random = base64::engine::general_purpose::STANDARD
                .encode(buffer)
                .replace(['+', '/'], "");
        }
        format!("{host}/{}", random.get(..10).unwrap_or(&random))
    })
}

/// The ID of `request`.
fn request_id(request: &Request<Body>) -> RequestId {
    let given = request
        .headers()
        .get(REQUEST_ID_HEADER)
        .and_then(|value| value.to_str().ok())
        .filter(|value| !value.is_empty());
    RequestId(given.map_or_else(
        || {
            let count = COUNTER.fetch_add(1, Ordering::Relaxed) + 1;
            format!("{}-{count:06}", prefix())
        },
        str::to_owned,
    ))
}

/// The outer middleware around `inner`: the request ID, then panic recovery, then the security
/// headers on whatever answers.
pub async fn outer<F, Fut>(mut request: Request<Body>, inner: F) -> Response
where
    F: FnOnce(Request<Body>) -> Fut,
    Fut: Future<Output = Response>,
{
    let id = request_id(&request);
    request.extensions_mut().insert(id);
    let upgrade = request
        .headers()
        .get(CONNECTION)
        .is_some_and(|value| value.as_bytes() == b"Upgrade");
    let mut response = AssertUnwindSafe(inner(request))
        .catch_unwind()
        .await
        .unwrap_or_else(|_| recovered(upgrade));
    security_headers(&mut response);
    response
}

/// chi's `Recoverer` after a handler panicked (the panic's message is already on stderr): 500
/// with no body, except on a request whose `Connection` is exactly `Upgrade`, where it writes
/// nothing and net/http answers 200.
fn recovered(upgrade: bool) -> Response {
    let mut response = Response::new(Body::empty());
    if !upgrade {
        *response.status_mut() = StatusCode::INTERNAL_SERVER_ERROR;
    }
    response
}

/// The headers every answer carries (`securityHeaders`): no MIME sniffing, no referrer to
/// another origin, no framing.
pub fn security_headers(response: &mut Response) {
    let headers = response.headers_mut();
    headers
        .entry(X_CONTENT_TYPE_OPTIONS)
        .or_insert(HeaderValue::from_static("nosniff"));
    headers
        .entry(REFERRER_POLICY)
        .or_insert(HeaderValue::from_static("same-origin"));
    headers
        .entry(X_FRAME_OPTIONS)
        .or_insert(HeaderValue::from_static("DENY"));
}

/// Marks an API answer uncacheable (`noStore`).
pub fn no_store(response: &mut Response) {
    response
        .headers_mut()
        .entry(CACHE_CONTROL)
        .or_insert(HeaderValue::from_static("no-store"));
}
