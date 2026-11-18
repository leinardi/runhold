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

//! The outer middleware: the request ID, panic recovery as chi's `Recoverer`, and the headers.

use http::header::CONTENT_TYPE;

use super::*;

fn request(headers: &[(&str, &str)]) -> Request<Body> {
    let mut builder = Request::builder().uri("/api/x");
    for (name, value) in headers {
        builder = builder.header(*name, *value);
    }
    builder.body(Body::empty()).expect("a request")
}

async fn answer_with_id(request: Request<Body>) -> Response {
    outer(request, |request| async move {
        let id = request
            .extensions()
            .get::<RequestId>()
            .expect("an ID")
            .0
            .clone();
        Response::new(Body::from(id))
    })
    .await
}

async fn body(response: Response) -> String {
    use http_body_util::BodyExt as _;
    let bytes = response
        .into_body()
        .collect()
        .await
        .expect("a body")
        .to_bytes();
    String::from_utf8(bytes.to_vec()).expect("UTF-8")
}

/// chi's `RequestID`: the caller's `X-Request-Id`, else `<host>/<ten characters>-<counter>`.
#[tokio::test]
async fn a_request_carries_its_id() {
    let given = answer_with_id(request(&[("x-request-id", "abc-1")])).await;
    assert_eq!(body(given).await, "abc-1");

    let first = body(answer_with_id(request(&[])).await).await;
    let second = body(answer_with_id(request(&[])).await).await;
    let (prefix, count) = first.rsplit_once('-').expect("prefix-counter");
    let (host, random) = prefix.rsplit_once('/').expect("host/random");
    assert!(!host.is_empty(), "{first}");
    assert_eq!(random.len(), 10, "{first}");
    assert_eq!(count.len(), 6, "{first}");
    assert!(second.starts_with(prefix), "{second}");
    assert_ne!(first, second);
}

/// A handler that panics answers 500 with no body, the security headers still set.
#[tokio::test]
async fn a_panic_is_a_500() {
    let response = outer(request(&[]), |_| async {
        panic!("handler failure");
    })
    .await;
    assert_eq!(response.status(), StatusCode::INTERNAL_SERVER_ERROR);
    assert_eq!(response.headers()[X_CONTENT_TYPE_OPTIONS], "nosniff");
    assert_eq!(response.headers()[X_FRAME_OPTIONS], "DENY");
    assert!(body(response).await.is_empty());
}

/// chi writes no status for a request whose `Connection` is exactly `Upgrade`, so net/http's
/// 200 goes out.
#[tokio::test]
async fn a_panic_on_an_upgrade_writes_nothing() {
    let response = outer(request(&[("connection", "Upgrade")]), |_| async {
        panic!("handler failure");
    })
    .await;
    assert_eq!(response.status(), StatusCode::OK);
}

/// A header the handler set is kept; the others are added.
#[tokio::test]
async fn the_handlers_own_headers_win() {
    let response = outer(request(&[]), |_| async {
        let mut response = Response::new(Body::empty());
        response
            .headers_mut()
            .insert(X_FRAME_OPTIONS, HeaderValue::from_static("SAMEORIGIN"));
        response
            .headers_mut()
            .insert(CONTENT_TYPE, HeaderValue::from_static("text/plain"));
        response
    })
    .await;
    assert_eq!(response.headers()[X_FRAME_OPTIONS], "SAMEORIGIN");
    assert_eq!(response.headers()[REFERRER_POLICY], "same-origin");
    let mut response = response;
    no_store(&mut response);
    assert_eq!(response.headers()[CACHE_CONTROL], "no-store");
}
