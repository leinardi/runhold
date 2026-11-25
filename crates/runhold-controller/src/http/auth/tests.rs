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

//! `internal/server`'s `auth_middleware_test.go` and `csrf_test.go`, through the router.
//!
//! Go probes `GET /api/agents`, a protected route M4 phase 5 ports; here the probe is
//! `GET /api/me`, in the same group, so an authorized request answers 200.

use std::collections::BTreeMap;
use std::path::PathBuf;

use axum::body::Body;
use http::{Method, StatusCode};
use tempfile::TempDir;

use super::*;
use crate::api::Services;
use crate::auth::tests::{hash_of, write_file};
use crate::config::{ApiToken, IpPrefix, LocalAdmin, ReverseProxy, Secret};
use crate::db::testing::memory;
use crate::http::router::tests::{Answer, open_router, request, send};
use crate::http::router::{App, TableOptions, route_table};

/// The failed-authentication budget of one client (`failedAuthBurst`).
const FAILED_AUTH_BURST: usize = 10;

fn auth(mode: AuthMode) -> Auth {
    Auth {
        mode,
        bootstrap_token: Secret::default(),
        reverse_proxy: ReverseProxy::default(),
        local_admin: LocalAdmin::default(),
        api_tokens: Vec::new(),
    }
}

/// The router of `mode` with `auth`, trusting `proxies` (Go's test server trusts loopback).
async fn router_with(mode: Option<AuthMode>, auth: &Auth, proxies: &[&str]) -> axum::Router {
    let trusted: Vec<IpPrefix> = proxies
        .iter()
        .map(|proxy| IpPrefix::parse(proxy).expect("a prefix"))
        .collect();
    let options = TableOptions {
        debug_endpoints: false,
        metrics_path: Some("/metrics".to_owned()),
    };
    let services = Services::for_tests(memory().await, crate::http::body::DEADLINE);
    crate::http::router::tests::checked(App::new(
        route_table(&options),
        Authenticator::new(
            mode,
            auth,
            crate::auth::api_token::load(&auth.api_tokens).expect("the token files load"),
            &Resolver::new(&trusted),
        ),
        services,
    ))
}

async fn loopback_router(auth: &Auth) -> axum::Router {
    router_with(Some(auth.mode), auth, &["127.0.0.0/8", "::1/128"]).await
}

/// `GET path` with `headers`.
async fn probe(router: &axum::Router, path: &str, headers: &[(&str, &str)]) -> Answer {
    let mut builder = request("GET", path);
    for (name, value) in headers {
        builder = builder.header(*name, *value);
    }
    send(router, builder.body(Body::empty()).expect("a request")).await
}

fn basic(user: &str, password: &str) -> String {
    use base64::Engine as _;
    let encoded = base64::engine::general_purpose::STANDARD.encode(format!("{user}:{password}"));
    format!("Basic {encoded}")
}

/// A password file holding the hash of `password`.
fn password_file(password: &str) -> (TempDir, PathBuf) {
    write_file(hash_of(password).as_bytes())
}

/// Spends one client's failure budget with `header`'s bad credential, then expects 429 with
/// `Retry-After` (`assertThrottled`). The client is chosen by `X-Forwarded-For`, trusted from
/// loopback, so it has a bucket of its own.
async fn assert_throttled(router: &axum::Router, client: &str, header: (&str, &str)) {
    for attempt in 1..=FAILED_AUTH_BURST {
        let answer = probe(router, "/api/me", &[("x-forwarded-for", client), header]).await;
        assert_eq!(answer.status, StatusCode::UNAUTHORIZED, "attempt {attempt}");
        assert!(
            !answer.header("www-authenticate").is_empty(),
            "attempt {attempt}"
        );
    }
    let answer = probe(router, "/api/me", &[("x-forwarded-for", client), header]).await;
    assert_eq!(answer.status, StatusCode::TOO_MANY_REQUESTS);
    assert!(!answer.header("retry-after").is_empty());
    assert_eq!(answer.code(), "rate_limited");
}

/// Go: `TestAuthMode_None`
#[tokio::test]
async fn mode_none_lets_every_request_in() {
    let answer = probe(
        &loopback_router(&auth(AuthMode::None)).await,
        "/api/me",
        &[],
    )
    .await;
    assert_eq!(answer.status, StatusCode::OK);
    assert_eq!(
        answer.body,
        "{\"subject\":\"anon\",\"displayName\":\"anon\",\"role\":\"admin\",\"source\":\"none\"}\n"
    );
}

/// Go: `TestAuthMode_EmptyOrUnknownIsRejected`
#[tokio::test]
async fn an_empty_or_unknown_mode_refuses_everything() {
    for mode in ["", "oidc", "None"] {
        let parsed = AuthMode::parse(mode);
        assert_eq!(parsed, None, "{mode:?}");
        let router = router_with(parsed, &auth(AuthMode::None), &["127.0.0.0/8"]).await;
        for (name, headers) in [
            ("no_credentials", &[][..]),
            ("proxy_header", &[("x-forwarded-user", "alice")][..]),
            ("bearer", &[("authorization", "Bearer anything")][..]),
        ] {
            let answer = probe(&router, "/api/me", headers).await;
            assert_eq!(
                answer.status,
                StatusCode::UNAUTHORIZED,
                "mode {mode:?}, {name}"
            );
        }
    }
}

fn reverse_proxy_auth() -> Auth {
    let mut auth = auth(AuthMode::ReverseProxy);
    auth.reverse_proxy = ReverseProxy {
        trusted_header_user: "X-Forwarded-User".to_owned(),
        role_map: BTreeMap::from([("alice".to_owned(), "admin".to_owned())]),
    };
    auth
}

/// Go: `TestAuthMode_ReverseProxy`
#[tokio::test]
async fn reverse_proxy_reads_the_user_header() {
    let router = loopback_router(&reverse_proxy_auth()).await;
    assert_eq!(
        probe(&router, "/api/me", &[]).await.status,
        StatusCode::UNAUTHORIZED
    );
    let answer = probe(&router, "/api/me", &[("x-forwarded-user", "alice")]).await;
    assert_eq!(answer.status, StatusCode::OK);
    assert!(
        answer.body.contains("\"role\":\"admin\""),
        "{}",
        answer.body
    );
}

/// Go: `TestAuthMode_ReverseProxyUntrustedPeer`
#[tokio::test]
async fn reverse_proxy_ignores_an_untrusted_peer() {
    let mut auth = reverse_proxy_auth();
    auth.reverse_proxy.trusted_header_user.clear();
    let router = router_with(Some(AuthMode::ReverseProxy), &auth, &["10.0.0.0/8"]).await;
    let answer = probe(&router, "/api/me", &[("x-forwarded-user", "alice")]).await;
    assert_eq!(answer.status, StatusCode::UNAUTHORIZED);
}

/// Go: `TestAuthMode_LocalAdmin`
#[tokio::test]
async fn local_admin_checks_the_password() {
    let (_dir, file) = password_file("s3cr3t!");
    let mut auth = auth(AuthMode::LocalAdmin);
    auth.local_admin.password_file = file;
    let router = loopback_router(&auth).await;

    let answer = probe(&router, "/api/me", &[]).await;
    assert_eq!(answer.status, StatusCode::UNAUTHORIZED);
    assert_eq!(
        answer.header("www-authenticate"),
        r#"Basic realm="runhold""#
    );

    let wrong = basic("admin", "wrongpassword");
    let answer = probe(&router, "/api/me", &[("authorization", &wrong)]).await;
    assert_eq!(answer.status, StatusCode::UNAUTHORIZED);

    assert_throttled(
        &router,
        "203.0.113.50",
        ("authorization", &basic("admin", "guess")),
    )
    .await;

    let right = basic("admin", "s3cr3t!");
    let answer = probe(&router, "/api/me", &[("authorization", &right)]).await;
    assert_eq!(answer.status, StatusCode::OK);
    assert!(
        answer.body.contains("\"source\":\"local_admin\""),
        "{}",
        answer.body
    );
}

/// API tokens in files of their own.
fn tokens(entries: &[(&str, &str, &str)]) -> (Vec<TempDir>, Auth) {
    let mut auth = auth(AuthMode::ApiTokens);
    let mut dirs = Vec::new();
    for (name, role, token) in entries {
        let (dir, file) = write_file(token.as_bytes());
        dirs.push(dir);
        auth.api_tokens.push(ApiToken {
            name: (*name).to_owned(),
            role: (*role).to_owned(),
            token_file: file,
        });
    }
    (dirs, auth)
}

/// Go: `TestAuthMode_APITokens`
#[tokio::test]
async fn api_tokens_check_the_bearer() {
    let (_dirs, auth) = tokens(&[("ci-viewer", "viewer", "my-viewer-token-abc123")]);
    let router = loopback_router(&auth).await;

    assert_eq!(
        probe(&router, "/api/me", &[]).await.status,
        StatusCode::UNAUTHORIZED
    );
    let answer = probe(
        &router,
        "/api/me",
        &[("authorization", "Bearer wrong-token-value")],
    )
    .await;
    assert_eq!(answer.status, StatusCode::UNAUTHORIZED);

    assert_throttled(
        &router,
        "203.0.113.51",
        ("authorization", "Bearer guessed-token"),
    )
    .await;

    let answer = probe(
        &router,
        "/api/me",
        &[("authorization", "Bearer my-viewer-token-abc123")],
    )
    .await;
    assert_eq!(answer.status, StatusCode::OK);
    assert!(
        answer.body.contains("\"role\":\"viewer\""),
        "{}",
        answer.body
    );

    // REST never accepts a credential in the query string.
    let answer = probe(&router, "/api/me?token=my-viewer-token-abc123", &[]).await;
    assert_eq!(answer.status, StatusCode::UNAUTHORIZED);
}

/// Go: `TestAuthMode_ViewerCannotReadSettings`
#[tokio::test]
async fn a_viewer_cannot_read_the_settings() {
    let (_dirs, auth) = tokens(&[
        ("ci-viewer", "viewer", "settings-viewer-token"),
        ("ci-admin", "admin", "settings-admin-token"),
    ]);
    let router = loopback_router(&auth).await;
    for (name, path, token, want) in [
        (
            "viewer_server_info_403",
            "/api/server/info",
            "settings-viewer-token",
            StatusCode::FORBIDDEN,
        ),
        (
            "admin_server_info_200",
            "/api/server/info",
            "settings-admin-token",
            StatusCode::OK,
        ),
        (
            "viewer_agents_200",
            "/api/agents",
            "settings-viewer-token",
            StatusCode::OK,
        ),
        (
            "viewer_controller_status_200",
            "/api/controller/status",
            "settings-viewer-token",
            StatusCode::OK,
        ),
        (
            "viewer_me_200",
            "/api/me",
            "settings-viewer-token",
            StatusCode::OK,
        ),
        (
            "viewer_readyz_200",
            "/readyz",
            "settings-viewer-token",
            StatusCode::OK,
        ),
    ] {
        let bearer = format!("Bearer {token}");
        let answer = probe(&router, path, &[("authorization", &bearer)]).await;
        assert_eq!(answer.status, want, "{name}");
    }
}

/// Every removal is admin-only, refused to a viewer by the router before the resource is looked
/// up, and asking to override the protect label changes nothing: the role is checked first.
/// Go: `TestRemovalRBAC_ViewerIsRefused`
#[tokio::test]
async fn a_viewer_cannot_remove_anything() {
    let (_dirs, auth) = tokens(&[("viewer", "viewer", "removal-viewer-token")]);
    let router = loopback_router(&auth).await;
    for path in [
        "/api/networks/net-1",
        "/api/volumes/vol-1?agentId=agent-1",
        "/api/configs/cfg-1",
        "/api/secrets/sec-1",
        "/api/containers/ctr-1",
        "/api/services/svc-1",
    ] {
        let answer = send(
            &router,
            request("DELETE", path)
                .header("authorization", "Bearer removal-viewer-token")
                .header("x-runhold-override", "true")
                .body(Body::empty())
                .expect("a request"),
        )
        .await;
        assert_eq!(answer.status, StatusCode::FORBIDDEN, "DELETE {path}");
    }
}

/// Go: `TestPublicEndpoints`
/// Enrollment is public too: with the bootstrap token and no body it reaches its handler's own
/// body check.
#[tokio::test]
async fn the_public_endpoints_need_no_credential() {
    let (_dirs, auth) = tokens(&[("t", "viewer", "tok")]);
    let router = loopback_router(&auth).await;
    for (path, want) in [
        ("/healthz", StatusCode::OK),
        ("/readyz", StatusCode::OK),
        ("/metrics", StatusCode::OK),
    ] {
        assert_eq!(probe(&router, path, &[]).await.status, want, "{path}");
    }
    let enroll = send(
        &router,
        request("POST", "/api/agents/enroll")
            .header(
                "authorization",
                format!("Bearer {}", Services::TEST_BOOTSTRAP),
            )
            .body(Body::empty())
            .expect("a request"),
    )
    .await;
    assert_eq!(enroll.status, StatusCode::BAD_REQUEST, "public");
    assert_eq!(enroll.code(), "invalid_body", "public");
}

/// One auth mode of the CSRF matrix: its config, the header that authenticates an admin, and
/// whether its credential is ambient.
struct CsrfMode {
    name: &'static str,
    auth: Auth,
    credential: Option<(&'static str, String)>,
    ambient: bool,
}

fn csrf_modes() -> (Vec<TempDir>, Vec<CsrfMode>) {
    let (password_dir, file) = password_file("s3cr3t!");
    let (mut dirs, api_tokens) = tokens(&[("ci", "admin", "csrf-test-token")]);
    dirs.push(password_dir);
    let mut local_admin = auth(AuthMode::LocalAdmin);
    local_admin.local_admin.password_file = file;
    let modes = vec![
        CsrfMode {
            name: "none",
            auth: auth(AuthMode::None),
            credential: None,
            ambient: false,
        },
        CsrfMode {
            name: "api_tokens",
            auth: api_tokens,
            credential: Some(("authorization", "Bearer csrf-test-token".to_owned())),
            ambient: false,
        },
        CsrfMode {
            name: "local_admin",
            auth: local_admin,
            credential: Some(("authorization", basic("admin", "s3cr3t!"))),
            ambient: true,
        },
        CsrfMode {
            name: "reverse_proxy",
            auth: reverse_proxy_auth(),
            credential: Some(("x-forwarded-user", "alice".to_owned())),
            ambient: true,
        },
    ];
    (dirs, modes)
}

/// Go: `TestCSRF_AuthModeMethodMatrix`
#[tokio::test]
async fn csrf_is_required_of_ambient_credentials_on_unsafe_methods() {
    let routes = [
        ("GET", "/api/agents"),
        ("HEAD", "/api/agents"),
        ("POST", "/api/streams/no-such-stream/keepalive"),
        ("DELETE", "/api/streams/no-such-stream"),
        ("POST", "/api/containers/c1/logs"),
        ("POST", "/api/containers/c1/restart"),
        ("DELETE", "/api/terminal/sessions/no-such-session"),
    ];
    let (_dirs, modes) = csrf_modes();
    for mode in modes {
        let app = loopback_router(&mode.auth).await;
        for (method, path) in routes {
            for with_header in [false, true] {
                let mut builder = request(method, path);
                if let Some((name, value)) = &mode.credential {
                    builder = builder.header(*name, value.as_str());
                }
                if with_header {
                    builder = builder.header(CSRF_HEADER, CSRF_HEADER_VALUE);
                }
                let answer = send(&app, builder.body(Body::empty()).expect("a request")).await;
                let context = format!("{}/{method}{path}/header={with_header}", mode.name);
                let unsafe_method = method != "GET" && method != "HEAD";
                let want_refused = mode.ambient && unsafe_method && !with_header;
                let refused = answer.status == StatusCode::FORBIDDEN
                    && answer.code() == "csrf_header_required";
                assert_eq!(refused, want_refused, "{context}: {answer:?}");
                assert_ne!(answer.status, StatusCode::UNAUTHORIZED, "{context}");
            }
        }
    }
}

/// Go: `TestCSRF_Middleware`
#[test]
fn csrf_covers_every_method_and_source() {
    let methods = [
        "GET", "HEAD", "OPTIONS", "TRACE", "POST", "PUT", "PATCH", "DELETE", "PROPFIND",
    ];
    let safe = ["GET", "HEAD", "OPTIONS", "TRACE"];
    for (source, ambient) in [
        (Source::None, false),
        (Source::ApiToken, false),
        (Source::LocalAdmin, true),
        (Source::ReverseProxy, true),
    ] {
        let identity = Identity {
            actor: "a".to_owned(),
            role: Role::Admin,
            source,
        };
        for method in methods {
            let method: Method = method.parse().expect("a method");
            for (name, value) in [
                ("absent", None),
                ("wrong", Some("true")),
                ("valid", Some("1")),
            ] {
                let mut headers = HeaderMap::new();
                if let Some(value) = value {
                    headers.insert(CSRF_HEADER, HeaderValue::from_static(value));
                }
                let reached = require_csrf_header(&method, &headers, &identity).is_ok();
                let want = !ambient || safe.contains(&method.as_str()) || value == Some("1");
                assert_eq!(reached, want, "{source:?}/{method}/{name}");
            }
        }
    }
}

/// The ticket routes answer 426 to anything but an upgrade, and, with no ticket store before
/// M4 phase 5, 401 to every upgrade.
#[tokio::test]
async fn a_ticket_route_wants_an_upgrade_then_a_ticket() {
    let router = open_router(&TableOptions::default());
    for path in ["/api/stream/events", "/api/stream/terminal"] {
        let answer = send(
            &router,
            request("GET", path).body(Body::empty()).expect("a request"),
        )
        .await;
        assert_eq!(answer.status, StatusCode::UPGRADE_REQUIRED, "{path}");
        assert_eq!(answer.code(), "websocket_upgrade_required", "{path}");
        let upgrade = request("GET", &format!("{path}?ticket=t"))
            .header("connection", "keep-alive, Upgrade")
            .header("upgrade", "WebSocket")
            .body(Body::empty())
            .expect("a request");
        let answer = send(&router, upgrade).await;
        assert_eq!(answer.status, StatusCode::UNAUTHORIZED, "{path}");
        assert_eq!(answer.header("www-authenticate"), "", "{path}");
    }
}

mod stream_tickets;
