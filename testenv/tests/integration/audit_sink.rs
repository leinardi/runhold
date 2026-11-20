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
 */

//! The controller's audit export (`test/integration/audit_sink_test.go`): an audited operation is
//! persisted, exported to a webhook with its operation ID, and the sink's delivery health is
//! shown on `/readyz`.
//!
//! Go builds the sink auditor in process from an `AuditConfig`; here the controller binary reads
//! the same sink from its config's `audit.sinks`, which is how a deployment configures it.

use std::time::Duration;

use reqwest::Method;
use serde::Deserialize;
use serde_json::json;
use testenv::webhook::WebhookReceiver;

use crate::processes::{ControllerOpts, start_controller};
use crate::testing::{OrFatal as _, TestHandle, TestResult};

/// How long the webhook gets to receive the exported event, Go's `time.After(5 * time.Second)`.
const DELIVERY_WAIT: Duration = Duration::from_secs(5);

/// `/readyz`'s body, as far as Go's test reads it.
#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct Ready {
    #[serde(default)]
    audit_sinks: Vec<SinkStatus>,
}

/// One entry of `auditSinks`.
#[derive(Debug, Deserialize)]
struct SinkStatus {
    #[serde(rename = "type")]
    kind: String,
    healthy: bool,
}

/// Go: `TestAudit_WebhookSink`.
pub async fn webhook_sink(test: TestHandle) -> TestResult {
    let mut hook = WebhookReceiver::start().await.or_fatal(&test)?;
    let api = start_controller(
        &test,
        &ControllerOpts {
            // `/api/_debug/audit` writes an audit row without a real mutating action.
            debug_endpoints: true,
            extra_config: format!(
                "audit:\n  sinks:\n    - type: webhook\n      url: \"{}\"\n",
                hook.url()
            ),
            ..ControllerOpts::default()
        },
    )
    .await?;

    // The debug write records an event with an empty operation ID, as the terminal and
    // maintenance callers do: the controller generates one and the sink exports it.
    let (status, body) = api
        .call(
            test.ctx(),
            Method::POST,
            "/api/_debug/audit",
            Some(&json!({})),
        )
        .await
        .or_fatal(&test)?;
    if status != 201 {
        return Err(test.fatal(format!("debug audit write: {status}, want 201: {body}")));
    }

    let payload = hook
        .next(test.ctx(), DELIVERY_WAIT)
        .await
        .map_err(|error| test.fatal(format!("webhook did not receive the audit event: {error}")))?;
    if payload["operationId"].as_str().is_none_or(str::is_empty) {
        return Err(test.fatal(format!(
            "exported audit event must carry a non-empty operationId: {payload}"
        )));
    }
    if payload["action"] != "debug_write" {
        return Err(test.fatal(format!(
            "exported action {}, want \"debug_write\"",
            payload["action"]
        )));
    }

    let ready: Ready = api.get_json(test.ctx(), "/readyz").await.or_fatal(&test)?;
    let [sink] = ready.audit_sinks.as_slice() else {
        return Err(test.fatal(format!(
            "readyz must surface the configured sink, got {:?}",
            ready.audit_sinks
        )));
    };
    if sink.kind != "webhook" {
        return Err(test.fatal(format!("sink type {:?}, want \"webhook\"", sink.kind)));
    }
    if !sink.healthy {
        return Err(test.fatal("webhook sink should be healthy after a 200 delivery"));
    }
    Ok(())
}
