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

//! What a mutating action did, read back through the API.
//!
//! The controller answers 202 once the agent has answered and the audit row is written, so for
//! most actions [`Api::audit_outcome`] reads the outcome right away. Two answer 202 before they
//! finish: `compose.image_digest_refresh`, whose audit row appears when it ends
//! ([`Api::wait_audit_outcome`]), and `node.prune`, whose maintenance run leaves `running` when
//! it ends ([`Api::wait_run_settled`]). Every wait is bounded and names what it waited for.

use std::time::Duration;

use serde::Deserialize;
use serde::de::DeserializeOwned;
use serde_json::Value;
use testenv_core::context::Context;

use super::Api;
use crate::wait::{Attempt, poll_for};

/// How long a test waits for an action that answered 202 before it finished: a Compose refresh
/// pulls and recreates, a prune walks a node's images and volumes.
pub const COMPLETION_WAIT: Duration = Duration::from_mins(3);

/// What `202 Accepted` carries for a dispatched action (`ActionAccepted`).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Accepted {
    /// The operation, which names its audit row.
    pub operation_id: String,
    /// Always `accepted`.
    pub status: String,
}

/// What `202 Accepted` carries for a maintenance run (`JobRunAccepted`).
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct RunAccepted {
    /// The run.
    pub run_id: String,
    /// Always `running`.
    pub status: String,
}

/// `AuditEvent.result`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum AuditResult {
    /// It took effect.
    Success,
    /// It did not.
    Failure,
    /// Some of it did.
    Partial,
    /// It may or may not have.
    Indeterminate,
}

/// An audit row as `GET /api/audit/{operationId}` returns it; `raw` is the whole body, for the
/// fields a test reads that are not typed here.
#[derive(Debug, Clone, PartialEq, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct AuditEvent {
    /// The operation.
    pub operation_id: String,
    /// The maintenance run it belongs to, if any.
    pub run_id: Option<String>,
    /// Who did it.
    pub actor: String,
    /// What kind of object it acted on.
    pub target_type: String,
    /// The object.
    pub target_id: String,
    /// The node, where it has one.
    pub node_id: Option<String>,
    /// The action (`service.restart`, …).
    pub action: String,
    /// How it ended.
    pub result: AuditResult,
    /// Free-text detail, redacted.
    pub error_details: Option<String>,
    /// The structured outcome (`AuditOutcome`), absent where the event carries none.
    pub outcome: Option<Value>,
    #[serde(skip)]
    /// The body as served.
    pub raw: Value,
}

impl AuditEvent {
    /// `outcome.kind`.
    #[must_use]
    pub fn outcome_kind(&self) -> Option<&str> {
        self.outcome.as_ref()?.get("kind")?.as_str()
    }

    /// `outcome.error.code`, on a refusal or a failure.
    #[must_use]
    pub fn error_code(&self) -> Option<&str> {
        self.outcome.as_ref()?.get("error")?.get("code")?.as_str()
    }
}

/// `MaintenanceRun.status`.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum RunStatus {
    /// Still going.
    Running,
    /// Every target done.
    Completed,
    /// It failed.
    Failed,
    /// Some targets failed.
    Partial,
    /// It did not run (a lock held it off).
    Skipped,
    /// A controller shutdown cut it short.
    Interrupted,
}

/// A maintenance run as `GET /api/maintenance/runs/{runId}` returns it; `raw` is the whole body
/// (its `summary` and `targets`).
#[derive(Debug, Clone, PartialEq, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct MaintenanceRun {
    /// The run.
    pub run_id: String,
    /// The job (`prune` for a node prune).
    pub job_name: String,
    /// Where it is.
    pub status: RunStatus,
    /// Whether it only previewed.
    pub dry_run: bool,
    #[serde(skip)]
    /// The body as served.
    pub raw: Value,
}

/// Decodes `body` as `T`, keeping the whole body in `raw` through `set_raw`.
fn decode_with_raw<T: DeserializeOwned>(
    what: &str,
    body: &str,
    set_raw: impl FnOnce(&mut T, Value),
) -> Result<T, String> {
    let raw: Value =
        serde_json::from_str(body).map_err(|error| format!("{what}: decode {body:?}: {error}"))?;
    let mut typed: T = serde_json::from_value(raw.clone())
        .map_err(|error| format!("{what}: decode {body:?}: {error}"))?;
    set_raw(&mut typed, raw);
    Ok(typed)
}

impl Api {
    /// `POST path` with `body` as JSON and `headers`, which must answer `want`; the answer
    /// decoded as `T` ([`Accepted`] or [`RunAccepted`] for a 202).
    ///
    /// # Errors
    ///
    /// The request failed, answered another status (with its body), or did not decode.
    pub async fn post_json<T: DeserializeOwned>(
        &self,
        ctx: &Context,
        path: &str,
        body: Option<&Value>,
        headers: &[(&str, &str)],
        want: u16,
    ) -> Result<T, String> {
        let (status, text) = self
            .call_with(ctx, reqwest::Method::POST, path, body, headers)
            .await?;
        if status != want {
            return Err(format!(
                "POST {path}: answered {status}, want {want}: {text}"
            ));
        }
        serde_json::from_str(&text)
            .map_err(|error| format!("POST {path}: decode {text:?}: {error}"))
    }

    /// `GET /api/audit/{operation_id}`: the row, or `None` while there is none (404).
    ///
    /// # Errors
    ///
    /// The request failed, answered other than 200 or 404, or did not decode.
    pub async fn audit_event(
        &self,
        ctx: &Context,
        operation_id: &str,
    ) -> Result<Option<AuditEvent>, String> {
        let path = format!("/api/audit/{operation_id}");
        let (status, body) = self.call(ctx, reqwest::Method::GET, &path, None).await?;
        match status {
            200 => decode_with_raw(
                &format!("GET {path}"),
                &body,
                |event: &mut AuditEvent, raw| {
                    event.raw = raw;
                },
            )
            .map(Some),
            404 => Ok(None),
            other => Err(format!("GET {path}: answered {other}: {body}")),
        }
    }

    /// The outcome of an action that finished before its 202: its audit row, which must exist.
    ///
    /// # Errors
    ///
    /// No row for `operation_id`, or see [`Api::audit_event`].
    pub async fn audit_outcome(
        &self,
        ctx: &Context,
        operation_id: &str,
    ) -> Result<AuditEvent, String> {
        self.audit_event(ctx, operation_id).await?.ok_or_else(|| {
            format!("GET /api/audit/{operation_id}: no audit row (404) after the 202")
        })
    }

    /// The outcome of an action that answers 202 before it finishes
    /// (`compose.image_digest_refresh`): polls its audit row until it exists, up to `timeout`.
    ///
    /// # Errors
    ///
    /// No row within `timeout`, an answer other than 200 or 404, or `ctx` ended.
    pub async fn wait_audit_outcome(
        &self,
        ctx: &Context,
        operation_id: &str,
        timeout: Duration,
    ) -> Result<AuditEvent, String> {
        poll_for(
            ctx,
            timeout,
            &format!("audit row of operation {operation_id}"),
            async || match self.audit_event(ctx, operation_id).await {
                Ok(Some(event)) => Attempt::Done(event),
                Ok(None) => Attempt::Retry("404: not written yet".to_owned()),
                Err(error) => Attempt::Fail(error),
            },
        )
        .await
    }

    /// `GET /api/maintenance/runs/{run_id}`.
    ///
    /// # Errors
    ///
    /// The request failed, answered other than 200, or did not decode.
    pub async fn maintenance_run(
        &self,
        ctx: &Context,
        run_id: &str,
    ) -> Result<MaintenanceRun, String> {
        let path = format!("/api/maintenance/runs/{run_id}");
        let (status, body) = self.call(ctx, reqwest::Method::GET, &path, None).await?;
        if status != 200 {
            return Err(format!("GET {path}: answered {status}: {body}"));
        }
        decode_with_raw(
            &format!("GET {path}"),
            &body,
            |run: &mut MaintenanceRun, raw| {
                run.raw = raw;
            },
        )
    }

    /// The outcome of a maintenance run that answered 202 while `running` (`node.prune`): polls
    /// the run until its status is anything else, up to `timeout`.
    ///
    /// # Errors
    ///
    /// Still running after `timeout`, a read that failed, or `ctx` ended.
    pub async fn wait_run_settled(
        &self,
        ctx: &Context,
        run_id: &str,
        timeout: Duration,
    ) -> Result<MaintenanceRun, String> {
        poll_for(
            ctx,
            timeout,
            &format!("maintenance run {run_id} settled"),
            async || match self.maintenance_run(ctx, run_id).await {
                Ok(run) if run.status == RunStatus::Running => {
                    Attempt::Retry("still running".to_owned())
                }
                Ok(run) => Attempt::Done(run),
                Err(error) => Attempt::Fail(error),
            },
        )
        .await
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::time::Duration;

    use serde_json::json;
    use testenv_core::context::Context;

    use super::{Accepted, AuditResult, RunStatus};
    use crate::api::Api;
    use crate::http_stub::{Response, StubServer};

    const OP: &str = "0b9c1f4e-1111-4222-8333-444455556666";
    const RUN: &str = "7d3e2a10-aaaa-4bbb-8ccc-dddddddddddd";

    /// Answers `/api/audit/OP` 404 for the first `pending` reads, then the row; and
    /// `/api/maintenance/runs/RUN` `running` for the first `pending` reads, then `completed`.
    async fn controller(pending: usize) -> (StubServer, Api) {
        let reads = Arc::new(AtomicUsize::new(0));
        let server = StubServer::start(move |request| {
            let read = reads.fetch_add(1, Ordering::SeqCst);
            match (request.method.as_str(), request.path()) {
                ("POST", "/api/services/s1/restart") => {
                    assert_eq!(request.header("x-runhold-override"), Some("true"));
                    Response::json(202, &json!({"operationId": OP, "status": "accepted"}))
                }
                ("GET", path) if path == format!("/api/audit/{OP}") => {
                    if read < pending {
                        Response::json(
                            404,
                            &json!({"code": "not_found", "message": "resource not found"}),
                        )
                    } else {
                        Response::json(
                            200,
                            &json!({
                                "operationId": OP, "trigger": "manual", "actor": "admin",
                                "targetType": "service", "targetId": "s1",
                                "action": "service.restart", "result": "failure",
                                "startedAt": "2026-01-01T00:00:00Z",
                                "outcome": {"kind": "error", "error": {"code": "timeout"}},
                            }),
                        )
                    }
                }
                ("GET", path) if path == format!("/api/maintenance/runs/{RUN}") => {
                    let status = if read < pending {
                        "running"
                    } else {
                        "completed"
                    };
                    Response::json(
                        200,
                        &json!({
                            "runId": RUN, "jobName": "prune", "jobType": "prune",
                            "trigger": "manual", "actor": "admin", "status": status,
                            "dryRun": false, "startedAt": "2026-01-01T00:00:00Z",
                            "summary": {"targets": 1, "scanned": 1, "updated": 0, "skipped": 0, "failed": 0},
                        }),
                    )
                }
                _ => Response::json(
                    401,
                    &json!({"code": "unauthorized", "message": "authentication required"}),
                ),
            }
        })
        .await
        .unwrap();
        let api = Api::new(&server.base_url()).unwrap();
        (server, api)
    }

    /// An action that finished before its 202 is read at once: its result and its error code;
    /// the 202 itself decodes with the override header sent.
    #[tokio::test]
    async fn reads_the_outcome_of_a_finished_action() {
        let (_server, api) = controller(0).await;
        let ctx = Context::background();
        let accepted: Accepted = api
            .post_json(
                &ctx,
                "/api/services/s1/restart",
                None,
                &[("X-Runhold-Override", "true")],
                202,
            )
            .await
            .unwrap();
        assert_eq!(accepted.operation_id, OP);
        let event = api
            .audit_outcome(&ctx, &accepted.operation_id)
            .await
            .unwrap();
        assert_eq!(event.result, AuditResult::Failure);
        assert_eq!(event.action, "service.restart");
        assert_eq!(event.outcome_kind(), Some("error"));
        assert_eq!(event.error_code(), Some("timeout"));
        assert_eq!(event.raw["trigger"], "manual");
    }

    /// A row that is not there yet fails the immediate read, and is waited for by the poll.
    #[tokio::test]
    async fn polls_the_audit_row_until_it_is_written() {
        let (_server, api) = controller(2).await;
        let ctx = Context::background();
        let error = api.audit_outcome(&ctx, OP).await.unwrap_err();
        assert!(
            error.contains("no audit row (404) after the 202"),
            "{error}"
        );
        let event = api
            .wait_audit_outcome(&ctx, OP, Duration::from_secs(10))
            .await
            .unwrap();
        assert_eq!(event.operation_id, OP);
    }

    /// A run is polled until it leaves `running`; the whole body stays readable.
    #[tokio::test]
    async fn polls_the_run_until_it_settles() {
        let (_server, api) = controller(2).await;
        let ctx = Context::background();
        let run = api
            .wait_run_settled(&ctx, RUN, Duration::from_secs(10))
            .await
            .unwrap();
        assert_eq!(run.status, RunStatus::Completed);
        assert_eq!(run.raw["summary"]["targets"], 1);
    }

    /// A wait that runs out names what it waited for and the last answer; an answer other than
    /// 200 or 404 ends it at once.
    #[tokio::test]
    async fn bounded_waits_say_what_they_waited_for() {
        let (_server, api) = controller(usize::MAX).await;
        let ctx = Context::background();
        let error = api
            .wait_run_settled(&ctx, RUN, Duration::from_secs(1))
            .await
            .unwrap_err();
        assert_eq!(
            error,
            format!("maintenance run {RUN} settled: not met within 1s: still running")
        );
        let error = api
            .wait_audit_outcome(&ctx, "unknown", Duration::from_secs(30))
            .await
            .unwrap_err();
        assert!(
            error.starts_with(
                "audit row of operation unknown: GET /api/audit/unknown: answered 401"
            ),
            "{error}"
        );
    }
}
