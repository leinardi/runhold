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
 * Adapted from bitgauge/src/server/upgrade.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 * Adapted from bitgauge/src/handlers/ws.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 * Adapted from bitgauge/src/handlers/origin.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! The WebSocket upgrade every socket route goes through: coder/websocket's `Accept` checks in its
//! order and with its answers, then the socket's task on hyper's upgraded connection, its read
//! limit given per route (`testenv/fixtures/http/websocket.json` records Go's options, measured
//! per route: no compression and no subprotocol are ever answered, a foreign `Origin` is 403, and
//! a message over the limit closes 1009).
//!
//! The socket's task is spawned on a tracker the route's owner holds (the hub's, the
//! terminals'), not on the server's: Go's `Shutdown` never waits for a hijacked connection, and
//! the shutdown sequence drains the agent sessions after the HTTP shutdown, so an open socket
//! must not hold the HTTP drain until its deadline.

use std::future::Future;

use axum::body::Body;
use base64::Engine as _;
use http::header::{
    CONNECTION, CONTENT_TYPE, HOST, ORIGIN, SEC_WEBSOCKET_ACCEPT, SEC_WEBSOCKET_KEY,
    SEC_WEBSOCKET_VERSION, UPGRADE, X_CONTENT_TYPE_OPTIONS,
};
use http::{HeaderMap, HeaderName, HeaderValue, Method, Request, StatusCode, Version};
use hyper::upgrade::Upgraded;
use hyper_util::rt::TokioIo;
use runhold_protocol::go_text::quote;
use service_kit::tokio_util::task::TaskTracker;
use tokio_tungstenite::WebSocketStream;
use tokio_tungstenite::tungstenite::handshake::derive_accept_key;
use tokio_tungstenite::tungstenite::protocol::frame::CloseFrame;
use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;
use tokio_tungstenite::tungstenite::protocol::{Role, WebSocketConfig};

use crate::api::common::Response;
use crate::http::Rejection;

#[cfg(test)]
mod tests;

/// The read limit of a socket that sets none: coder/websocket's default, the browser event
/// stream's (`defaultReadLimit`).
pub const DEFAULT_READ_LIMIT: usize = 32_768;

/// The upgraded socket a route's code runs on.
pub type Socket = WebSocketStream<TokioIo<Upgraded>>;

/// The decoded length of a valid `Sec-WebSocket-Key`.
const KEY_BYTES: usize = 16;

/// What a route accepts its socket with.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Options {
    /// The largest message, and so the largest frame, the socket reads; a larger one is the
    /// close [`read_limited`] describes.
    pub read_limit: usize,
}

/// The close a message over `limit` ends the socket with, as coder/websocket writes it (1009,
/// naming the limit plus the byte it reads past it).
#[must_use]
pub fn read_limited(limit: usize) -> CloseFrame {
    CloseFrame {
        code: CloseCode::Size,
        reason: format!("read limited at {} bytes", limit + 1).into(),
    }
}

/// Checks the handshake and, when it passes, spawns `run` on `tracker` with the socket once the
/// connection is upgraded, and answers 101. Otherwise the refusal coder/websocket writes: 426,
/// 405, 400 or 403, in plain text. Call it after the route's own checks (ticket, auth, limits),
/// so a refused client never gets a socket.
pub fn accept<F, R>(
    request: &mut Request<Body>,
    options: Options,
    tracker: &TaskTracker,
    run: F,
) -> Response
where
    F: FnOnce(Socket) -> R + Send + 'static,
    R: Future<Output = ()> + Send,
{
    if let Err(refused) = verify(request).and_then(|()| authenticate_origin(request)) {
        return refused.into_response();
    }
    let key = request
        .headers()
        .get(SEC_WEBSOCKET_KEY)
        .map(|key| derive_accept_key(key.as_bytes()));
    let upgrade = hyper::upgrade::on(&mut *request);
    let config = WebSocketConfig::default()
        .max_message_size(Some(options.read_limit))
        .max_frame_size(Some(options.read_limit));
    tracker.spawn(async move {
        let Ok(upgraded) = upgrade.await else {
            return;
        };
        let socket =
            WebSocketStream::from_raw_socket(TokioIo::new(upgraded), Role::Server, Some(config))
                .await;
        run(socket).await;
    });
    let mut response = Response::new(Body::empty());
    *response.status_mut() = StatusCode::SWITCHING_PROTOCOLS;
    let headers = response.headers_mut();
    headers.insert(UPGRADE, HeaderValue::from_static("websocket"));
    headers.insert(CONNECTION, HeaderValue::from_static("Upgrade"));
    if let Some(accept) = key.and_then(|key| HeaderValue::try_from(key).ok()) {
        headers.insert(SEC_WEBSOCKET_ACCEPT, accept);
    }
    response
}

/// net/http's `http.Error`: plain text, the message and a newline.
pub(crate) fn plain(status: StatusCode, message: &str) -> Response {
    let mut response = Response::new(Body::from(format!("{message}\n")));
    *response.status_mut() = status;
    let headers = response.headers_mut();
    headers.insert(
        CONTENT_TYPE,
        HeaderValue::from_static("text/plain; charset=utf-8"),
    );
    headers.insert(X_CONTENT_TYPE_OPTIONS, HeaderValue::from_static("nosniff"));
    response
}

/// The first value of a header as text (Go's `Header.Get`), lossy for bytes that are not UTF-8.
fn first(headers: &HeaderMap, name: &HeaderName) -> String {
    headers
        .get(name)
        .map(|value| String::from_utf8_lossy(value.as_bytes()).into_owned())
        .unwrap_or_default()
}

/// Whether some comma-separated token of any `name` line is `token`, case-insensitively
/// (`headerContainsTokenIgnoreCase`).
fn has_token(headers: &HeaderMap, name: &HeaderName, token: &str) -> bool {
    headers.get_all(name).iter().any(|value| {
        value
            .as_bytes()
            .split(|byte| *byte == b',')
            .any(|part| crate::auth::trim_space(part).eq_ignore_ascii_case(token.as_bytes()))
    })
}

/// coder/websocket's `verifyClientRequest`, in its order.
fn verify(request: &Request<Body>) -> Result<(), Rejection> {
    let headers = request.headers();
    if request.version() < Version::HTTP_11 {
        return Err(plain(
            StatusCode::UPGRADE_REQUIRED,
            &format!(
                "WebSocket protocol violation: handshake request must be at least HTTP/1.1: {}",
                quote(&format!("{:?}", request.version()))
            ),
        )
        .into());
    }
    let upgrade_required = |message: String| {
        let mut response = plain(StatusCode::UPGRADE_REQUIRED, &message);
        let headers = response.headers_mut();
        headers.insert(CONNECTION, HeaderValue::from_static("Upgrade"));
        headers.insert(UPGRADE, HeaderValue::from_static("websocket"));
        response
    };
    if !has_token(headers, &CONNECTION, "Upgrade") {
        return Err(upgrade_required(format!(
            "WebSocket protocol violation: Connection header {} does not contain Upgrade",
            quote(&first(headers, &CONNECTION))
        ))
        .into());
    }
    if !has_token(headers, &UPGRADE, "websocket") {
        return Err(upgrade_required(format!(
            "WebSocket protocol violation: Upgrade header {} does not contain websocket",
            quote(&first(headers, &UPGRADE))
        ))
        .into());
    }
    if request.method() != Method::GET {
        return Err(plain(
            StatusCode::METHOD_NOT_ALLOWED,
            &format!(
                "WebSocket protocol violation: handshake request method is not GET but {}",
                quote(request.method().as_str())
            ),
        )
        .into());
    }
    let version = first(headers, &SEC_WEBSOCKET_VERSION);
    if version != "13" {
        let mut response = plain(
            StatusCode::BAD_REQUEST,
            &format!(
                "unsupported WebSocket protocol version (only 13 is supported): {}",
                quote(&version)
            ),
        );
        response
            .headers_mut()
            .insert(SEC_WEBSOCKET_VERSION, HeaderValue::from_static("13"));
        return Err(response.into());
    }
    let keys: Vec<&HeaderValue> = headers.get_all(SEC_WEBSOCKET_KEY).iter().collect();
    let key = match keys.as_slice() {
        [] => {
            return Err(plain(
                StatusCode::BAD_REQUEST,
                "WebSocket protocol violation: missing Sec-WebSocket-Key",
            )
            .into());
        }
        [key] => String::from_utf8_lossy(crate::auth::trim_space(key.as_bytes())).into_owned(),
        _ => {
            return Err(plain(
                StatusCode::BAD_REQUEST,
                "WebSocket protocol violation: multiple Sec-WebSocket-Key headers",
            )
            .into());
        }
    };
    let decoded = base64::engine::general_purpose::STANDARD.decode(&key);
    if decoded.map_or(true, |bytes| bytes.len() != KEY_BYTES) {
        return Err(plain(
            StatusCode::BAD_REQUEST,
            &format!(
                "WebSocket protocol violation: invalid Sec-WebSocket-Key {}, must be a 16 byte \
                 base64 encoded string",
                quote(&key)
            ),
        )
        .into());
    }
    Ok(())
}

/// The request's host as Go's `r.Host` holds it: the URI's authority, else the `Host` header.
fn request_host(request: &Request<Body>) -> String {
    request.uri().authority().map_or_else(
        || first(request.headers(), &HOST),
        |authority| authority.as_str().to_owned(),
    )
}

/// The host of an `Origin` as Go's `url.Parse` reads it: the authority after `scheme://`, without
/// its user information; empty for an origin without one.
fn origin_host(origin: &str) -> &str {
    let Some((scheme, rest)) = origin.split_once(':') else {
        return "";
    };
    let valid_scheme = scheme
        .chars()
        .next()
        .is_some_and(|first| first.is_ascii_alphabetic())
        && scheme
            .chars()
            .all(|character| character.is_ascii_alphanumeric() || "+-.".contains(character));
    let Some(authority) = rest.strip_prefix("//").filter(|_| valid_scheme) else {
        return "";
    };
    let authority = authority.split(['/', '?', '#']).next().unwrap_or_default();
    authority
        .rsplit_once('@')
        .map_or(authority, |(_, host)| host)
}

/// coder/websocket's `authenticateOrigin` without patterns: no `Origin`, or one whose host is the
/// request's host, case-insensitively.
fn authenticate_origin(request: &Request<Body>) -> Result<(), Rejection> {
    let origin = first(request.headers(), &ORIGIN);
    if origin.is_empty() {
        return Ok(());
    }
    let host = origin_host(&origin);
    let request_host = request_host(request);
    if request_host.eq_ignore_ascii_case(host) {
        return Ok(());
    }
    let message = if host.is_empty() {
        format!(
            "request Origin {} is not a valid URL with a host",
            quote(&origin)
        )
    } else {
        format!(
            "request Origin {} is not authorized for Host {}",
            quote(host),
            quote(&request_host)
        )
    };
    Err(plain(StatusCode::FORBIDDEN, &message).into())
}
