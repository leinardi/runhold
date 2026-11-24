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

//! `meta_handlers.go`'s `/readyz` with audit sinks (`TestReadyz` covers the bare answer in the
//! router's tests) and `/api/server/info` in each auth mode.

use std::sync::Arc;
use std::time::Duration;

use http::StatusCode;
use http_body_util::BodyExt as _;
use serde_json::Value;

use super::readyz;
use crate::audit::sink::{Sink, WebhookSink};
use crate::audit::{AuditPublisher as _, Auditor, SinkAuditor};
use crate::db::testing::memory;
use crate::hub::testing::{test_clock, wait_for};

/// A webhook endpoint that answers every delivery with `status`.
async fn webhook(status: StatusCode) -> (String, crate::http::server::HttpServer) {
    let router = axum::Router::new().fallback(move || async move { status });
    let (addr, server) = crate::http::server::tests::serve(router).await;
    (format!("http://{addr}/hook"), server)
}

fn sink(url: &str) -> Arc<dyn Sink> {
    Arc::new(WebhookSink::new(url, None).expect("a sink"))
}

async fn ready_body(auditor: &Auditor) -> Value {
    let response = readyz(auditor);
    assert_eq!(response.status(), StatusCode::OK);
    let bytes = response
        .into_body()
        .collect()
        .await
        .expect("a body")
        .to_bytes();
    serde_json::from_slice(&bytes).expect("a JSON body")
}

/// Each sink is listed with its health: a failing one with its last error and attempt, a
/// delivering one healthy with its attempt, and no `dropped` while nothing was.
#[tokio::test]
async fn readyz_lists_each_audit_sink() {
    let (failing_url, _failing) = webhook(StatusCode::INTERNAL_SERVER_ERROR).await;
    let (working_url, _working) = webhook(StatusCode::NO_CONTENT).await;
    let sinks = SinkAuditor::new(
        vec![
            sink(&format!("{failing_url}?token=secret")),
            sink(&working_url),
        ],
        &test_clock(),
    );
    let auditor = Auditor::new(memory().await, None, Some(sinks));
    auditor.publish_audit(&crate::audit::tests::event("container.restart"));
    wait_for(Duration::from_secs(5), "both deliveries", || {
        auditor
            .sink_status()
            .iter()
            .all(|status| status.last_attempt.is_some())
    })
    .await;

    let body = ready_body(&auditor).await;
    assert_eq!(body["status"], "ready");
    let listed = body["auditSinks"].as_array().expect("the sinks");
    assert_eq!(listed.len(), 2, "{body}");
    let failed = &listed[0];
    assert_eq!(failed["type"], "webhook");
    assert_eq!(failed["target"], failing_url, "the query is redacted");
    assert_eq!(failed["healthy"], false);
    assert!(
        failed["lastError"]
            .as_str()
            .is_some_and(|text| text.contains("returned status 500")),
        "{failed}"
    );
    assert!(failed["lastAttempt"].is_string(), "{failed}");
    assert!(failed.get("dropped").is_none(), "{failed}");
    let delivered = &listed[1];
    assert_eq!(delivered["target"], working_url);
    assert_eq!(delivered["healthy"], true, "{delivered}");
    assert!(delivered["lastAttempt"].is_string(), "{delivered}");
    for absent in ["lastError", "dropped"] {
        assert!(delivered.get(absent).is_none(), "{absent} in {delivered}");
    }
}

/// A sink that has not delivered yet is healthy, with nothing else to say.
#[tokio::test]
async fn readyz_lists_an_idle_sink_as_healthy() {
    let sinks = SinkAuditor::new(vec![sink("http://127.0.0.1:9/idle")], &test_clock());
    let auditor = Auditor::new(memory().await, None, Some(sinks));
    let body = ready_body(&auditor).await;
    assert_eq!(
        body,
        serde_json::json!({
            "status": "ready",
            "auditSinks": [{
                "type": "webhook",
                "target": "http://127.0.0.1:9/idle",
                "healthy": true,
            }],
        })
    );
}

/// Without sinks the array is left out (`omitempty`).
#[tokio::test]
async fn readyz_without_sinks_lists_none() {
    let auditor = Auditor::new(memory().await, None, None);
    let body = ready_body(&auditor).await;
    assert_eq!(body, serde_json::json!({ "status": "ready" }));
}

fn auth(mode: crate::config::AuthMode) -> crate::config::Auth {
    let mut auth = crate::config::ControllerConfig::default().auth;
    auth.mode = mode;
    auth.reverse_proxy.role_map = std::collections::BTreeMap::from([
        ("bob".to_owned(), "viewer".to_owned()),
        ("Alice<&>".to_owned(), "admin".to_owned()),
    ]);
    auth.api_tokens = vec![
        crate::config::ApiToken {
            name: "ci-viewer".to_owned(),
            role: "viewer".to_owned(),
            token_file: "/run/secrets/viewer".into(),
        },
        crate::config::ApiToken {
            name: "ci-admin".to_owned(),
            role: "admin".to_owned(),
            token_file: "/run/secrets/admin".into(),
        },
    ];
    auth
}

async fn server_info_body(info: &super::ServerInfo) -> String {
    let response = super::server_info(info);
    assert_eq!(response.status(), StatusCode::OK);
    assert_eq!(response.headers()["content-type"], "application/json");
    let bytes = response
        .into_body()
        .collect()
        .await
        .expect("a body")
        .to_bytes();
    String::from_utf8(bytes.to_vec()).expect("UTF-8")
}

/// `handleServerInfo` in the reverse-proxy mode: the role map, sorted and with Go's escapes, and
/// no token list; the update policy and the registry hosts as configured.
#[tokio::test]
async fn server_info_lists_the_role_map_in_the_reverse_proxy_mode() {
    let info = super::ServerInfo::new(
        &auth(crate::config::AuthMode::ReverseProxy),
        Some(crate::config::UpdatePolicy::MonitorOnly),
        vec!["registry.example.com".to_owned(), "ghcr.io".to_owned()],
    );
    assert_eq!(
        server_info_body(&info).await,
        concat!(
            r#"{"authMode":"reverse_proxy","#,
            r#""roleMap":{"Alice\u003c\u0026\u003e":"admin","bob":"viewer"},"#,
            r#""imagePolicyDefault":"monitor-only","#,
            r#""registryHosts":["registry.example.com","ghcr.io"]}"#,
            "\n"
        )
    );
}

/// `handleServerInfo` in the API-token mode: each token's name and role, never its file, and
/// no role map.
#[tokio::test]
async fn server_info_lists_the_tokens_in_the_api_token_mode() {
    let info = super::ServerInfo::new(
        &auth(crate::config::AuthMode::ApiTokens),
        Some(crate::config::UpdatePolicy::DigestRefresh),
        Vec::new(),
    );
    let body = server_info_body(&info).await;
    assert_eq!(
        body,
        concat!(
            r#"{"authMode":"api_tokens","apiTokens":[{"name":"ci-viewer","role":"viewer"},"#,
            r#"{"name":"ci-admin","role":"admin"}],"imagePolicyDefault":"digest-refresh","#,
            r#""registryHosts":[]}"#,
            "\n"
        )
    );
    assert!(!body.contains("secrets"), "{body}");
}

/// `handleServerInfo` in the other modes: neither list, an unset policy written empty and no
/// registry written `[]` rather than `null`.
#[tokio::test]
async fn server_info_lists_neither_in_the_other_modes() {
    for (mode, text) in [
        (crate::config::AuthMode::None, "none"),
        (crate::config::AuthMode::LocalAdmin, "local_admin"),
    ] {
        let info = super::ServerInfo::new(&auth(mode), None, Vec::new());
        assert_eq!(
            server_info_body(&info).await,
            format!(r#"{{"authMode":"{text}","imagePolicyDefault":"","registryHosts":[]}}"#) + "\n"
        );
    }
    let mut empty = auth(crate::config::AuthMode::ApiTokens);
    empty.api_tokens.clear();
    let info = super::ServerInfo::new(&empty, None, Vec::new());
    assert!(
        !server_info_body(&info).await.contains("apiTokens"),
        "an empty token list is omitted"
    );
}
