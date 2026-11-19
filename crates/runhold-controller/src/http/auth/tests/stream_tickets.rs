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

//! `POST /api/stream/tickets` and the two upgrade routes behind it, through the router in each
//! auth mode (`internal/server/stream_tickets_test.go`).

use std::net::SocketAddr;

use jiff::{SignedDuration, Timestamp};
use serde_json::Value;
use tokio::net::TcpStream;
use tokio_tungstenite::client_async;
use tokio_tungstenite::tungstenite::client::IntoClientRequest as _;

use super::*;
use crate::api::common::query_value;
use crate::http::server::HttpServer;
use crate::http::server::tests::serve;
use crate::wsticket::{DEFAULT_MAX_PER_IDENTITY, DEFAULT_TTL};

/// The router of `auth`, also served on a socket for the upgrades.
async fn served(auth: &Auth) -> (axum::Router, SocketAddr, HttpServer) {
    let router = loopback_router(auth).await;
    let (addr, server) = serve(router.clone()).await;
    (router, addr, server)
}

/// `POST /api/stream/tickets` with `body` and `headers` (`postTicket`).
async fn post_ticket(router: &axum::Router, body: &str, headers: &[(&str, &str)]) -> Answer {
    let mut builder =
        request("POST", "/api/stream/tickets").header("content-type", "application/json");
    for (name, value) in headers {
        builder = builder.header(*name, *value);
    }
    let request = builder
        .body(Body::from(body.to_owned()))
        .expect("a request");
    send(router, request).await
}

/// A ticket for the socket at `path` (route and terminal target read from it), the request
/// authenticated with `bearer` (`issueTicketFor`).
async fn issue_ticket_for(router: &axum::Router, path: &str, bearer: &str) -> String {
    let (route, query) = path.split_once('?').unwrap_or((path, ""));
    let mut body = serde_json::Map::new();
    if route.ends_with("/stream/terminal") {
        body.insert("route".to_owned(), "terminal".into());
        match query_value(Some(query), "sessionId") {
            Some(session) if !session.is_empty() => {
                body.insert("sessionId".to_owned(), session.into());
            }
            _ => {
                let container = query_value(Some(query), "containerId").unwrap_or_default();
                body.insert("containerId".to_owned(), container.into());
            }
        }
    } else {
        body.insert("route".to_owned(), "events".into());
    }
    let authorization = format!("Bearer {bearer}");
    let headers: &[(&str, &str)] = if bearer.is_empty() {
        &[]
    } else {
        &[("authorization", authorization.as_str())]
    };
    let answer = post_ticket(router, &Value::Object(body).to_string(), headers).await;
    assert_eq!(
        answer.status,
        StatusCode::CREATED,
        "issue ticket for {path}: {}",
        answer.body
    );
    let ticket: Value = serde_json::from_str(&answer.body).expect("a ticket");
    ticket["ticket"].as_str().expect("a ticket").to_owned()
}

/// `path` with a freshly issued ticket appended (`withTicket`).
async fn with_ticket(router: &axum::Router, path: &str, bearer: &str) -> String {
    let separator = if path.contains('?') { '&' } else { '?' };
    let ticket = issue_ticket_for(router, path, bearer).await;
    format!("{path}{separator}ticket={ticket}")
}

/// Dials `path` with `headers`: 101 when it upgraded, else the handshake's status
/// (`dialStatus`).
async fn dial_status(addr: SocketAddr, path: &str, headers: &[(&str, &str)]) -> u16 {
    let stream = TcpStream::connect(addr).await.expect("a connection");
    let mut request = format!("ws://{addr}{path}")
        .into_client_request()
        .expect("a request");
    for (name, value) in headers {
        request.headers_mut().insert(
            http::HeaderName::from_bytes(name.as_bytes()).expect("a name"),
            value.parse().expect("a value"),
        );
    }
    match client_async(request, stream).await {
        Ok(_) => 101,
        Err(tokio_tungstenite::tungstenite::Error::Http(response)) => response.status().as_u16(),
        Err(error) => panic!("dial {path} failed without an HTTP answer: {error}"),
    }
}

/// Go: `TestStreamTickets_Issue`
#[tokio::test]
async fn stream_tickets_issue() {
    let router = loopback_router(&auth(AuthMode::None)).await;
    let now: Timestamp = "2026-11-18T10:00:00Z"
        .parse()
        .expect("the test clock's start");
    let longest =
        SignedDuration::try_from(DEFAULT_TTL).expect("a TTL") + SignedDuration::from_secs(1);
    for (name, body) in [
        ("events", r#"{"route":"events"}"#),
        (
            "terminal_start",
            r#"{"route":"terminal","containerId":"c1"}"#,
        ),
        (
            "terminal_attach",
            r#"{"route":"terminal","sessionId":"s1"}"#,
        ),
    ] {
        let answer = post_ticket(&router, body, &[]).await;
        assert_eq!(answer.status, StatusCode::CREATED, "{name}");
        assert_eq!(answer.header("cache-control"), "no-store", "{name}");
        let ticket: Value = serde_json::from_str(&answer.body).expect("a ticket");
        let text = ticket["ticket"].as_str().expect("a ticket");
        assert!(
            text.len() >= 22,
            "{name}: {text:?} is shorter than 128 bits of entropy"
        );
        let requested: Value = serde_json::from_str(body).expect("JSON");
        assert_eq!(ticket["route"], requested["route"], "{name}");
        let expires: Timestamp = ticket["expiresAt"]
            .as_str()
            .expect("an expiry")
            .parse()
            .expect("RFC 3339");
        let ttl = expires.duration_since(now);
        assert!(
            ttl > SignedDuration::ZERO && ttl <= longest,
            "{name}: expiresAt is {ttl:?} from now"
        );
    }
}

/// Go: `TestStreamTickets_RejectsInvalidRequests`
#[tokio::test]
async fn stream_tickets_rejects_invalid_requests() {
    let router = loopback_router(&auth(AuthMode::None)).await;
    let oversized = format!(
        r#"{{"route":"events","containerId":"{}"}}"#,
        "x".repeat(8 << 10)
    );
    for (name, body) in [
        ("empty", ""),
        ("not_json", "route=events"),
        ("unknown_field", r#"{"route":"events","token":"x"}"#),
        ("trailing_data", r#"{"route":"events"}{"route":"events"}"#),
        ("unknown_route", r#"{"route":"logs"}"#),
        (
            "events_with_target",
            r#"{"route":"events","containerId":"c1"}"#,
        ),
        ("terminal_no_target", r#"{"route":"terminal"}"#),
        (
            "terminal_two_target",
            r#"{"route":"terminal","containerId":"c1","sessionId":"s1"}"#,
        ),
        ("oversized", oversized.as_str()),
    ] {
        let answer = post_ticket(&router, body, &[]).await;
        assert_eq!(answer.status, StatusCode::BAD_REQUEST, "{name}");
        assert_eq!(
            answer.header("cache-control"),
            "no-store",
            "{name}: on errors too"
        );
    }
}

/// Go: `TestStreamTickets_PerIdentityBound`
#[tokio::test]
async fn stream_tickets_per_identity_bound() {
    let router = loopback_router(&auth(AuthMode::None)).await;
    for issued in 0..DEFAULT_MAX_PER_IDENTITY {
        let answer = post_ticket(&router, r#"{"route":"events"}"#, &[]).await;
        assert_eq!(answer.status, StatusCode::CREATED, "ticket {issued}");
    }
    let answer = post_ticket(&router, r#"{"route":"events"}"#, &[]).await;
    assert_eq!(answer.status, StatusCode::TOO_MANY_REQUESTS);
    assert_eq!(answer.code(), "too_many_tickets");
}

/// Go: `TestStreamTickets_BehindAuthAndCSRF`
#[tokio::test]
async fn stream_tickets_behind_auth_and_csrf() {
    let mut auth = reverse_proxy_auth();
    auth.reverse_proxy.role_map = BTreeMap::from([("alice".to_owned(), "viewer".to_owned())]);
    let router = loopback_router(&auth).await;
    let answer = post_ticket(&router, r#"{"route":"events"}"#, &[]).await;
    assert_eq!(answer.status, StatusCode::UNAUTHORIZED, "no credential");
    let alice = [("x-forwarded-user", "alice")];
    let answer = post_ticket(&router, r#"{"route":"events"}"#, &alice).await;
    assert_eq!(
        (answer.status, answer.code().as_str()),
        (StatusCode::FORBIDDEN, "csrf_header_required"),
        "no CSRF header"
    );
    let with_header = [
        ("x-forwarded-user", "alice"),
        (CSRF_HEADER, CSRF_HEADER_VALUE),
    ];
    let answer = post_ticket(&router, r#"{"route":"events"}"#, &with_header).await;
    assert_eq!(
        answer.status,
        StatusCode::CREATED,
        "viewer with CSRF header"
    );
}

/// The `api_tokens` configuration with one viewer and one admin token (`ticketTokens`).
fn ticket_tokens() -> (Vec<TempDir>, Auth) {
    tokens(&[
        ("viewer", "viewer", "viewer-tok"),
        ("admin", "admin", "admin-tok"),
    ])
}

/// Go: `TestStreamTickets_UpgradeRoutes`
#[tokio::test]
async fn stream_tickets_upgrade_routes() {
    let (_dirs, auth) = ticket_tokens();
    let (router, addr, _server) = served(&auth).await;
    let events = "/api/stream/events";
    let terminal = "/api/stream/terminal?containerId=c1";

    // viewer_ticket_upgrades_event_stream
    let path = with_ticket(&router, events, "viewer-tok").await;
    assert_eq!(dial_status(addr, &path, &[]).await, 101, "viewer events");

    // admin_ticket_upgrades_terminal
    let path = with_ticket(&router, terminal, "admin-tok").await;
    assert_eq!(dial_status(addr, &path, &[]).await, 101, "admin terminal");

    // viewer_ticket_rejected_on_terminal
    let path = with_ticket(&router, terminal, "viewer-tok").await;
    assert_eq!(dial_status(addr, &path, &[]).await, 403, "viewer terminal");

    // ticket_is_single_use
    let path = with_ticket(&router, events, "viewer-tok").await;
    assert_eq!(dial_status(addr, &path, &[]).await, 101, "first use");
    assert_eq!(dial_status(addr, &path, &[]).await, 401, "reuse");

    // wrong_route_or_target_rejected
    let events_ticket = issue_ticket_for(&router, events, "admin-tok").await;
    let path = format!("{terminal}&ticket={events_ticket}");
    assert_eq!(
        dial_status(addr, &path, &[]).await,
        401,
        "events ticket on the terminal"
    );
    let start_ticket = issue_ticket_for(&router, terminal, "admin-tok").await;
    let path = format!("/api/stream/terminal?containerId=c2&ticket={start_ticket}");
    assert_eq!(
        dial_status(addr, &path, &[]).await,
        401,
        "ticket for c1 on c2"
    );

    // no_or_bogus_ticket_rejected
    for path in [events, "/api/stream/events?ticket=bogus", terminal] {
        assert_eq!(dial_status(addr, path, &[]).await, 401, "{path}");
    }

    // normal_credentials_do_not_open_the_stream
    let bearer = [("authorization", "Bearer admin-tok")];
    assert_eq!(
        dial_status(addr, events, &bearer).await,
        401,
        "a bearer header opened the event stream without a ticket"
    );
    assert_eq!(
        dial_status(addr, "/api/stream/events?token=admin-tok", &[]).await,
        401,
        "?token= on the event stream"
    );

    // non_upgrade_request_does_not_consume
    let path = with_ticket(&router, events, "viewer-tok").await;
    let plain = probe(&router, &path, &[]).await;
    assert_eq!(plain.status, StatusCode::UPGRADE_REQUIRED, "plain GET");
    assert_eq!(
        dial_status(addr, &path, &[]).await,
        101,
        "upgrade after the plain GET"
    );

    // rest_never_accepts_a_ticket
    let ticket = issue_ticket_for(&router, events, "admin-tok").await;
    let rest = probe(&router, &format!("/api/agents?ticket={ticket}"), &[]).await;
    assert_eq!(rest.status, StatusCode::UNAUTHORIZED, "REST with ?ticket=");
}

/// Go: `TestStreamTickets_RestartInvalidatesTickets`
#[tokio::test]
async fn stream_tickets_restart_invalidates_tickets() {
    let (_dirs, auth) = ticket_tokens();
    let before = loopback_router(&auth).await;
    let (_after, addr, _server) = served(&auth).await;
    let ticket = issue_ticket_for(&before, "/api/stream/events", "viewer-tok").await;
    let path = format!("/api/stream/events?ticket={ticket}");
    assert_eq!(
        dial_status(addr, &path, &[]).await,
        401,
        "a ticket from the previous process"
    );
}

/// Go: `TestStreamTickets_CSRFPerAuthMode`
#[tokio::test]
async fn stream_tickets_csrf_per_auth_mode() {
    let (_dirs, modes) = csrf_modes();
    for mode in modes {
        let router = loopback_router(&mode.auth).await;
        for with_header in [false, true] {
            let mut headers: Vec<(&str, &str)> = Vec::new();
            if let Some((name, value)) = &mode.credential {
                headers.push((name, value.as_str()));
            }
            if with_header {
                headers.push((CSRF_HEADER, CSRF_HEADER_VALUE));
            }
            let answer = post_ticket(&router, r#"{"route":"events"}"#, &headers).await;
            let want = if mode.ambient && !with_header {
                StatusCode::FORBIDDEN
            } else {
                StatusCode::CREATED
            };
            assert_eq!(
                answer.status, want,
                "{} with header {with_header}",
                mode.name
            );
        }
    }
}

/// A viewer may hold a terminal ticket, roles being checked at the upgrade on its identity, and
/// the upgrade is then refused by the admin gate before any socket exists.
/// Go: `TestTerminalStream_ViewerForbidden`
#[tokio::test]
async fn terminal_stream_viewer_forbidden() {
    let (_dirs, auth) = ticket_tokens();
    let (router, addr, _server) = served(&auth).await;
    let path = with_ticket(
        &router,
        "/api/stream/terminal?containerId=whatever",
        "viewer-tok",
    )
    .await;
    assert_eq!(dial_status(addr, &path, &[]).await, 403);
}
