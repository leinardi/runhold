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

//! What `net/http`'s server answers itself, before any handler, and hyper does not: a request's
//! `Host` checks (`readRequest` in `server.go`) and `OPTIONS *` (`globalOptionsHandler`). The
//! answers are Go 1.26's, taken from a Go run over raw TCP: the reason phrase names the problem,
//! the body repeats the status line's text, and the connection closes after a refusal.

use axum::body::Body;
use axum::extract::Request;
use axum::middleware::Next;
use http::header::{CONNECTION, CONTENT_LENGTH, CONTENT_TYPE, HOST};
use http::{HeaderValue, Method, StatusCode, Version};
use hyper::ext::ReasonPhrase;

use crate::api::common::Response;

/// Answers what `net/http` answers before routing, and passes any other request on.
pub async fn layer(request: Request, next: Next) -> Response {
    match answer(&request) {
        Some(response) => response,
        None => next.run(request).await,
    }
}

/// `net/http`'s own answer to `request`, if it gives one: a 400 for an HTTP/1.1 request with no
/// `Host` (a CONNECT excepted), with several, or with one that is not a valid host; and 200 with
/// an empty body for `OPTIONS *`.
#[must_use]
pub fn answer<B>(request: &http::Request<B>) -> Option<Response> {
    let mut hosts = request.headers().get_all(HOST).iter();
    match (hosts.next(), hosts.next()) {
        (None, _)
            if request.version() >= Version::HTTP_11 && request.method() != Method::CONNECT =>
        {
            return Some(refused("400 Bad Request: missing required Host header"));
        }
        (Some(_), Some(_)) => return Some(refused("400 Bad Request")),
        (Some(host), None) if !host.as_bytes().iter().copied().all(is_host_byte) => {
            return Some(refused("400 Bad Request: malformed Host header"));
        }
        _ => {}
    }
    (request.method() == Method::OPTIONS && request.uri() == "*").then(|| {
        let mut response = Response::new(Body::empty());
        response
            .headers_mut()
            .insert(CONTENT_LENGTH, HeaderValue::from_static("0"));
        response
    })
}

/// Go's `badRequestError` answer, `text` being `400 Bad Request` and, when Go names why, `: <why>`:
/// the status line's text and the plain-text body, and the connection closed.
fn refused(text: &'static str) -> Response {
    let mut response = Response::new(Body::from(text));
    *response.status_mut() = StatusCode::BAD_REQUEST;
    if let Some(reason) = text.strip_prefix("400 ") {
        response
            .extensions_mut()
            .insert(ReasonPhrase::from_static(reason.as_bytes()));
    }
    let headers = response.headers_mut();
    headers.insert(
        CONTENT_TYPE,
        HeaderValue::from_static("text/plain; charset=utf-8"),
    );
    headers.insert(CONNECTION, HeaderValue::from_static("close"));
    response
}

/// The bytes `httpguts.ValidHostHeader` accepts: letters, digits and `!$%&'()*+,-.:;=[]_~`.
const fn is_host_byte(byte: u8) -> bool {
    byte.is_ascii_alphanumeric()
        || matches!(
            byte,
            b'!' | b'$'
                | b'%'
                | b'&'
                | b'\''
                | b'('
                | b')'
                | b'*'
                | b'+'
                | b','
                | b'-'
                | b'.'
                | b':'
                | b';'
                | b'='
                | b'['
                | b']'
                | b'_'
                | b'~'
        )
}
