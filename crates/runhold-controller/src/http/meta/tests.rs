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
//! router's tests).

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
