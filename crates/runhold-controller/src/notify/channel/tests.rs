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

//! Go: `webhook_test.go`, `gotify_test.go`, `apprise_test.go`, `channels_test.go`.

use std::sync::{Arc, Mutex};
use std::time::Duration;

use axum::body::Bytes;
use axum::http::{HeaderMap, StatusCode, Uri};
use runhold_protocol::go_json::GoTime;
use service_kit::tokio_util::sync::CancellationToken;

use super::*;
use crate::config::{Apprise, Email, TokenChannel};
use crate::notify::testing::note;
use crate::notify::{EventName, Severity};

/// One request an endpoint received.
#[derive(Debug, Clone)]
struct Received {
    path: String,
    headers: HeaderMap,
    body: Bytes,
}

type Requests = Arc<Mutex<Vec<Received>>>;

/// An endpoint answering `status` to every request, keeping each.
async fn endpoint(status: StatusCode) -> (String, Requests, crate::http::server::HttpServer) {
    let received: Requests = Arc::new(Mutex::new(Vec::new()));
    let sink = Arc::clone(&received);
    let router = axum::Router::new().fallback(move |uri: Uri, headers: HeaderMap, body: Bytes| {
        let sink = Arc::clone(&sink);
        async move {
            sink.lock().expect("lock").push(Received {
                path: uri.path().to_owned(),
                headers,
                body,
            });
            status
        }
    });
    let (addr, server) = crate::http::server::tests::serve(router).await;
    (format!("http://{addr}"), received, server)
}

fn first(received: &Requests) -> Received {
    received
        .lock()
        .expect("lock")
        .first()
        .cloned()
        .expect("a request")
}

fn header<'a>(request: &'a Received, name: &str) -> Option<&'a str> {
    request
        .headers
        .get(name)
        .and_then(|value| value.to_str().ok())
}

fn body(request: &Received) -> &str {
    std::str::from_utf8(&request.body).expect("a UTF-8 body")
}

/// The notification the Go reference bodies were captured from (portgen).
fn reference_note() -> Notification {
    Notification {
        severity: Severity::Warning,
        resource_type: "service".to_owned(),
        resource_id: "svc<1>&".to_owned(),
        summary: "s & <t>".to_owned(),
        link: "/workloads/svc".to_owned(),
        occurred_at: GoTime::utc("2026-11-24T10:00:00.12Z".parse().expect("a timestamp")),
        ..note(EventName::ServiceRolledBack)
    }
}

fn token_file(contents: &str) -> (tempfile::TempDir, std::path::PathBuf) {
    crate::auth::tests::write_file(contents.as_bytes())
}

fn token_channel(url: &str) -> TokenChannel {
    TokenChannel {
        enabled: true,
        url: url.to_owned(),
        token_file: std::path::PathBuf::new(),
    }
}

/// Go: `TestWebhookChannel_SendPostsJSONWithBearerToken`
#[tokio::test]
async fn webhook_send_posts_json_with_bearer_token() {
    let (url, received, _server) = endpoint(StatusCode::OK).await;
    let (_dir, path) = token_file("s3cr3t\n");
    let channel = WebhookChannel::new(
        &TokenChannel {
            token_file: path,
            ..token_channel(&format!("{url}/hook"))
        },
        Duration::from_secs(1),
    )
    .expect("a webhook channel");

    channel
        .send(&CancellationToken::new(), &reference_note())
        .await
        .expect("a delivery");

    let request = first(&received);
    assert_eq!(request.path, "/hook");
    assert_eq!(header(&request, "authorization"), Some("Bearer s3cr3t"));
    assert_eq!(header(&request, "content-type"), Some("application/json"));
    // Byte for byte Go's body (portgen), escapes and time layout included.
    assert_eq!(
        body(&request),
        r#"{"event":"service.rolled_back","severity":"warning","resourceType":"service","resourceId":"svc\u003c1\u003e\u0026","summary":"s \u0026 \u003ct\u003e","link":"/workloads/svc","occurredAt":"2026-11-24T10:00:00.12Z"}"#
    );
}

/// Go: `TestWebhookChannel_SendNoTokenOmitsAuthHeader`
#[tokio::test]
async fn webhook_send_no_token_omits_auth_header() {
    let (url, received, _server) = endpoint(StatusCode::OK).await;
    let channel =
        WebhookChannel::new(&token_channel(&url), Duration::from_secs(1)).expect("a channel");

    channel
        .send(&CancellationToken::new(), &note(EventName::PruneCompleted))
        .await
        .expect("a delivery");

    let request = first(&received);
    assert_eq!(header(&request, "authorization"), None);
    // An empty link is left out, as Go's omitempty.
    assert!(!body(&request).contains("\"link\""), "{}", body(&request));
}

/// Go: `TestWebhookChannel_SendNonSuccessStatusReturnsError`
#[tokio::test]
async fn webhook_send_non_success_status_returns_error() {
    let (url, _received, _server) = endpoint(StatusCode::INTERNAL_SERVER_ERROR).await;
    let channel =
        WebhookChannel::new(&token_channel(&url), Duration::from_secs(1)).expect("a channel");

    let error = channel
        .send(&CancellationToken::new(), &note(EventName::PruneFailed))
        .await
        .expect_err("a rejection");

    assert_eq!(error.class(), ChannelErrorClass::Rejected);
    assert_eq!(
        error.to_string(),
        format!("webhook {url} returned status 500: channel endpoint returned non-success status")
    );
}

/// Go: `TestWebhookChannel_SendUnreachableURLReturnsError`
#[tokio::test]
async fn webhook_send_unreachable_url_returns_error() {
    let channel = WebhookChannel::new(
        &token_channel("http://127.0.0.1:1/hook"),
        Duration::from_millis(100),
    )
    .expect("a channel");

    let error = channel
        .send(&CancellationToken::new(), &note(EventName::PruneFailed))
        .await
        .expect_err("a transport failure");

    assert_eq!(error.class(), ChannelErrorClass::Other);
    assert!(
        error
            .to_string()
            // Go names the URL whole; the path is dropped (difference 36).
            .starts_with("send webhook to http://127.0.0.1:1/…: "),
        "{error}"
    );
}

/// A send past its timeout reads as Go's deadline and is classed `timeout` (portgen).
#[tokio::test]
async fn webhook_send_past_its_timeout_is_a_timeout() {
    let router = axum::Router::new().fallback(|| async {
        tokio::time::sleep(Duration::from_millis(300)).await;
        StatusCode::OK
    });
    let (addr, _server) = crate::http::server::tests::serve(router).await;
    let url = format!("http://{addr}");
    let channel =
        WebhookChannel::new(&token_channel(&url), Duration::from_millis(50)).expect("a channel");

    let error = channel
        .send(&CancellationToken::new(), &note(EventName::PruneFailed))
        .await
        .expect_err("a timeout");

    assert_eq!(error.class(), ChannelErrorClass::Timeout);
    assert_eq!(
        error.to_string(),
        format!("send webhook to {url}: Post \"{url}\": context deadline exceeded")
    );
}

/// A send the notifier's stop ends is cancelled, classed `timeout` as Go's `context.Canceled`.
#[tokio::test]
async fn webhook_send_ends_on_stop() {
    let stop = CancellationToken::new();
    stop.cancel();
    let channel = WebhookChannel::new(
        &token_channel("http://127.0.0.1:1/hook"),
        Duration::from_secs(5),
    )
    .expect("a channel");

    let error = channel
        .send(&stop, &note(EventName::PruneFailed))
        .await
        .expect_err("a cancelled send");

    assert_eq!(error.class(), ChannelErrorClass::Timeout);
    assert!(error.to_string().ends_with(": context canceled"), "{error}");
}

/// The secrets a channel URL can carry: userinfo, a path (Slack's and Discord's webhooks), a
/// query and a fragment.
const SECRETS: [&str; 4] = ["hunter2", "pathsecret", "querysecret", "fragsecret"];

/// `base` with userinfo, a path, a query and a fragment carrying [`SECRETS`].
fn secret_url(base: &str) -> String {
    let rest = base.strip_prefix("http://").expect("an http URL");
    format!("http://user:hunter2@{rest}/hooks/pathsecret?token=querysecret#fragsecret")
}

fn assert_redacted(error: &ChannelError, context: &str) {
    let text = error.to_string();
    for secret in SECRETS {
        assert!(!text.contains(secret), "{context}: {secret} in {text}");
    }
    assert!(!text.contains("user:"), "{context}: the userinfo in {text}");
}

/// The origin keeps the scheme and `host:port`, and marks anything it dropped with one marker.
#[test]
fn origin_keeps_only_the_scheme_and_the_host() {
    assert_eq!(
        origin("https://hooks.slack.com/services/T000/B000/XXXX"),
        "https://hooks.slack.com/…"
    );
    assert_eq!(
        origin("http://user:pw@[::1]:8443/a?token=x#frag"),
        "http://[::1]:8443/…"
    );
    assert_eq!(origin("https://apprise.local"), "https://apprise.local");
    assert_eq!(origin("https://apprise.local/"), "https://apprise.local/…");
    assert_eq!(origin("not a url"), "/…");
}

/// Difference 36: no error text of the webhook, Gotify or Apprise channel, which the notifier
/// logs at warn, carries the URL's userinfo, path, query or fragment: not the send's, the
/// status's, the timeout's or the cancel's. Each names the scheme and `host:port` only.
#[tokio::test]
async fn channel_errors_never_carry_the_url_secrets() {
    let (rejecting, _received, _server) = endpoint(StatusCode::INTERNAL_SERVER_ERROR).await;
    let hanging = axum::Router::new().fallback(|| async {
        tokio::time::sleep(Duration::from_millis(300)).await;
        StatusCode::OK
    });
    let (hanging_addr, _hanging_server) = crate::http::server::tests::serve(hanging).await;
    let stopped = CancellationToken::new();
    stopped.cancel();
    let cases = [
        (
            "refused",
            "http://127.0.0.1:1".to_owned(),
            CancellationToken::new(),
        ),
        ("status", rejecting, CancellationToken::new()),
        (
            "timeout",
            format!("http://{hanging_addr}"),
            CancellationToken::new(),
        ),
        ("cancel", format!("http://{hanging_addr}"), stopped),
    ];
    for (case, base, stop) in cases {
        let url = secret_url(&base);
        let webhook = WebhookChannel::new(&token_channel(&url), Duration::from_millis(100))
            .expect("a channel");
        let error = webhook
            .send(&stop, &note(EventName::PruneFailed))
            .await
            .expect_err("a failed send");
        assert_redacted(&error, &format!("webhook {case}"));
        let origin = format!("{}{ELIDED}", base.trim_end_matches('/'));
        assert!(
            error.to_string().contains(&origin),
            "webhook {case}: the target is named by {origin}: {error}"
        );
        let gotify = GotifyChannel::new(&token_channel(&url), Duration::from_millis(100))
            .expect("a channel");
        let error = gotify
            .send(&stop, &note(EventName::PruneFailed))
            .await
            .expect_err("a failed send");
        assert_redacted(&error, &format!("gotify {case}"));
        let apprise = AppriseChannel::new(
            &Apprise {
                enabled: true,
                url: url.clone(),
            },
            Duration::from_millis(100),
        );
        let error = apprise
            .send(&stop, &note(EventName::PruneFailed))
            .await
            .expect_err("a failed send");
        assert_redacted(&error, &format!("apprise {case}"));
    }
}

/// Go: `TestWebhookChannel_Name`, `TestGotifyChannel_Name`, `TestAppriseChannel_Name`
#[test]
fn every_http_channel_is_named_for_its_routes() {
    let token = token_channel("http://example.invalid");
    let webhook = WebhookChannel::new(&token, Duration::from_secs(1)).expect("a channel");
    let gotify = GotifyChannel::new(&token, Duration::from_secs(1)).expect("a channel");
    let apprise = AppriseChannel::new(
        &Apprise {
            enabled: true,
            url: token.url.clone(),
        },
        Duration::from_secs(1),
    );
    assert_eq!(
        [webhook.name(), gotify.name(), apprise.name()],
        ["webhook", "gotify", "apprise"]
    );
}

/// Go: `TestGotifyChannel_SendPostsMessageWithTokenHeader`
#[tokio::test]
async fn gotify_send_posts_message_with_token_header() {
    let (url, received, _server) = endpoint(StatusCode::OK).await;
    let (_dir, path) = token_file("gotify-token\n");
    let channel = GotifyChannel::new(
        &TokenChannel {
            token_file: path,
            ..token_channel(&format!("{url}/"))
        },
        Duration::from_secs(1),
    )
    .expect("a gotify channel");

    channel
        .send(&CancellationToken::new(), &reference_note())
        .await
        .expect("a delivery");

    let request = first(&received);
    assert_eq!(header(&request, "x-gotify-key"), Some("gotify-token"));
    assert_eq!(request.path, "/message");
    assert_eq!(
        body(&request),
        r#"{"title":"service: service.rolled_back","message":"s \u0026 \u003ct\u003e\n\n/workloads/svc","priority":5}"#
    );
}

/// Go: `TestGotifyChannel_SendNonSuccessStatusReturnsError`
#[tokio::test]
async fn gotify_send_non_success_status_returns_error() {
    let (url, _received, _server) = endpoint(StatusCode::UNAUTHORIZED).await;
    let channel =
        GotifyChannel::new(&token_channel(&url), Duration::from_secs(1)).expect("a channel");

    let error = channel
        .send(&CancellationToken::new(), &note(EventName::PruneFailed))
        .await
        .expect_err("a rejection");

    assert_eq!(error.class(), ChannelErrorClass::Rejected);
}

/// Go: `TestAppriseChannel_SendPostsNotifyWithTypeMapping`
#[tokio::test]
async fn apprise_send_posts_notify_with_type_mapping() {
    let (url, received, _server) = endpoint(StatusCode::OK).await;
    let channel = AppriseChannel::new(
        &Apprise {
            enabled: true,
            url: format!("{url}/"),
        },
        Duration::from_secs(1),
    );

    channel
        .send(&CancellationToken::new(), &reference_note())
        .await
        .expect("a delivery");
    channel
        .send(
            &CancellationToken::new(),
            &Notification {
                severity: Severity::Critical,
                ..note(EventName::DigestRefreshFailed)
            },
        )
        .await
        .expect("a delivery");

    let requests = received.lock().expect("lock").clone();
    assert_eq!(requests[0].path, "/notify");
    assert_eq!(
        body(&requests[0]),
        r#"{"title":"service: service.rolled_back","body":"s \u0026 \u003ct\u003e\n\n/workloads/svc","type":"warning","tag":"runhold"}"#
    );
    let critical: serde_json::Value =
        serde_json::from_slice(&requests[1].body).expect("a JSON body");
    assert_eq!(critical["type"], "failure");
    assert_eq!(critical["tag"], "runhold");
}

/// Go: `TestAppriseChannel_SendNonSuccessStatusReturnsError`
#[tokio::test]
async fn apprise_send_non_success_status_returns_error() {
    let (url, _received, _server) = endpoint(StatusCode::BAD_GATEWAY).await;
    let channel = AppriseChannel::new(&Apprise { enabled: true, url }, Duration::from_secs(1));

    let error = channel
        .send(&CancellationToken::new(), &note(EventName::PruneFailed))
        .await
        .expect_err("a rejection");

    assert_eq!(error.class(), ChannelErrorClass::Rejected);
}

/// Go: `TestBuildChannels_NoneEnabledReturnsEmptyMap`
#[test]
fn build_channels_none_enabled_returns_empty_map() {
    assert!(build_channels(&Channels::default()).is_empty());
}

/// Go: `TestBuildChannels_EachEnabledChannelIsKeyedByItsName`
#[test]
fn build_channels_each_enabled_channel_is_keyed_by_its_name() {
    let channels = build_channels(&Channels {
        email: Email {
            enabled: true,
            smtp_host: "smtp.example.com".to_owned(),
            ..Email::default()
        },
        webhook: token_channel("https://example.local/hook"),
        gotify: token_channel("https://gotify.example.local"),
        apprise: Apprise {
            enabled: true,
            url: "https://apprise.example.local".to_owned(),
        },
    });

    let mut names: Vec<&str> = channels.keys().map(String::as_str).collect();
    names.sort_unstable();
    assert_eq!(names, ["apprise", "email", "gotify", "webhook"]);
}

/// Go: `TestBuildChannels_UnreadableSecretFileOmitsChannelWithoutPanicking`
#[test]
fn build_channels_unreadable_secret_file_omits_channel_without_panicking() {
    let channels = build_channels(&Channels {
        webhook: TokenChannel {
            token_file: "/nonexistent/path/to/token".into(),
            ..token_channel("https://example.local/hook")
        },
        ..Channels::default()
    });

    assert!(!channels.contains_key("webhook"));
}

/// The secret read's refusal names the file as Go's `%q` does (portgen; the cause is Rust's
/// text).
#[test]
fn an_unreadable_secret_names_its_file() {
    let error = WebhookChannel::new(
        &TokenChannel {
            token_file: "/nonexistent/tok".into(),
            ..token_channel("x")
        },
        Duration::ZERO,
    )
    .expect_err("an unreadable token file");

    assert!(
        error
            .to_string()
            .starts_with("webhook channel: read secret file \"/nonexistent/tok\": "),
        "{error}"
    );
    assert_eq!(
        error.secret().map(SecretFileError::kind),
        Some(std::io::ErrorKind::NotFound)
    );
}
