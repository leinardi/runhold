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

//! The browser terminal (`test/integration/terminal_test.go`), and what its three suites share:
//! the session's WebSocket frames, the session list, the operator end and the audit trail, read
//! through the API alone.
//!
//! Go reads each `terminal.*` record's details (`prev_state`) from the database. The API serves
//! the structured outcome instead (`outcome.terminal`: the event, `endReason`, `processOutcome`,
//! `exitCode`), and never the details, so the checks Go makes on the details are made on the
//! whole served event. What Go reads as `agentReportedStopped` is read off the outcome: the
//! controller keeps the reason it asked for (`ended_by_operator`, `controller_shutdown`) only
//! when the agent's own end says it stopped the session, and only the agent's end sets
//! `processOutcome` to `exited` (`internal/terminal/session.go` `onAgentEnd`).
//!
//! What a session prints never leaves an assertion: a failure names frames by their type,
//! reason and code, never their data, and the stdin a test types is redacted from send errors.

use std::time::Duration;

use reqwest::Method;
use serde::Deserialize;
use serde_json::{Value, json};
use testenv::api::{Api, List};
use testenv::launcher::{ApiToken, Auth};
use testenv::stream::{DialError, Route, Stream, decode_bytes, encode_bytes};
use testenv_core::redact::Secret;

use crate::docker::{ALPINE_IMAGE, wait_controller_has_container};
use crate::processes::{ControllerOpts, INVENTORY_WAIT, eventually, start_agent, start_controller};
use crate::swarm::{DeployOpts, deploy_service, wait_container_id};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster};

/// Go's `distrolessImage`: `FROM scratch` and one static binary, no shell at all.
const DISTROLESS_IMAGE: &str = "registry.k8s.io/pause:3.9";

/// Bounds one wait on a session's socket: every read is answered by a real exec on a `DinD`
/// node. Go's `sessionWSTimeout`; `terminal_test.go` gives each subtest 15 s overall.
pub const SESSION_WS_TIMEOUT: Duration = Duration::from_mins(1);

/// The `terminal:` section of a controller's config, Go's `config.TerminalConfig` with the
/// limits every Go fixture sets: `shells` as `default_shells`, and the lifetime and idle bounds
/// as Go durations, `0s` for the zero Go's struct literals leave.
pub fn terminal_section(shells: &[&str], lifetime: &str, idle: &str) -> String {
    let shells = serde_json::to_string(shells).unwrap_or_default();
    format!(
        "terminal:\n  enabled: true\n  default_shells: {shells}\n  max_idle: {idle}\n  \
         max_session_lifetime: {lifetime}\n  max_sessions: 8\n  max_sessions_per_owner: 8\n  \
         max_sessions_per_agent: 8\n"
    )
}

/// `api_tokens` with one token per `(name, role, value)`, the files written under `dir`.
pub fn api_tokens(dir: &std::path::Path, tokens: &[(&str, &str, &str)]) -> Result<Auth, String> {
    let mut entries = Vec::new();
    for (name, role, value) in tokens {
        let token_file = dir.join(format!("{name}.token"));
        std::fs::write(&token_file, value)
            .map_err(|error| format!("write {}: {error}", token_file.display()))?;
        entries.push(ApiToken {
            name: (*name).to_owned(),
            role: (*role).to_owned(),
            token_file,
        });
    }
    Ok(Auth::ApiTokens(entries))
}

/// A frame's `type`.
pub fn kind(frame: &Value) -> &str {
    frame["type"].as_str().unwrap_or_default()
}

/// A frame's `reason` (an `exit`'s).
pub fn reason(frame: &Value) -> &str {
    frame["reason"].as_str().unwrap_or_default()
}

/// An `error` frame's `code`, a string there; an `exit`'s is a number.
pub fn error_code(frame: &Value) -> &str {
    frame["code"].as_str().unwrap_or_default()
}

/// A frame described for a failure message, without its data.
pub fn describe(frame: &Value) -> String {
    format!(
        "{:?} (reason={:?} code={} message={:?})",
        kind(frame),
        reason(frame),
        frame["code"],
        frame["message"].as_str().unwrap_or_default()
    )
}

/// Whether a frame ends the socket's session.
fn is_final(frame: &Value) -> bool {
    matches!(kind(frame), "exit" | "error")
}

/// A frame's `data`, decoded; empty when it has none.
fn data(frame: &Value) -> Result<Vec<u8>, String> {
    match frame["data"].as_str() {
        Some(text) => decode_bytes(text).map_err(|_| "a frame's data is not base64".to_owned()),
        None => Ok(Vec::new()),
    }
}

/// Opens `route` on `api` (its bearer asks for the ticket), with `extra` query parameters.
pub async fn open(
    test: &TestHandle,
    api: &Api,
    route: Route,
    extra: &[(&str, &str)],
) -> Result<Stream, Fatal> {
    Stream::open(test.ctx(), api, &route, extra)
        .await
        .map_err(|error| test.fatal(format!("dial terminal WS: {error}")))
}

/// Go's `sessionDialStart`: a new session in `container_id`.
pub async fn open_session(
    test: &TestHandle,
    api: &Api,
    container_id: &str,
) -> Result<Stream, Fatal> {
    let route = Route::Terminal {
        container_id: container_id.to_owned(),
    };
    open(test, api, route, &[]).await
}

/// Go's `sessionExpectFrame`: reads until a frame of type `want`; a session that ends on the way
/// fails the test with the reason it carried.
pub async fn expect_frame(
    test: &TestHandle,
    stream: &mut Stream,
    want: &str,
) -> Result<Value, Fatal> {
    let picked = stream
        .read_until(test.ctx(), SESSION_WS_TIMEOUT, |frame| {
            if kind(frame) == want {
                Some(Ok(frame.clone()))
            } else if is_final(frame) {
                Some(Err(describe(frame)))
            } else {
                None
            }
        })
        .await
        .map_err(|error| test.fatal(format!("waiting for {want:?}: {error}")))?;
    picked.map_err(|got| {
        test.fatal(format!(
            "terminal session ended early: waiting for {want:?}, got {got}"
        ))
    })
}

/// Which frames [`wait_output`] accepts on the way to its marker.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum OnTheWay {
    /// Any frame but an `exit` or an `error` (Go's `sessionWaitOutput`).
    AnyLive,
    /// `stdout` only (`TestTerminal_Session`'s `audit_records_no_io`).
    StdoutOnly,
}

/// Go's `sessionWaitOutput`: accumulates the output until it holds `marker`, and returns it.
pub async fn wait_output(
    test: &TestHandle,
    stream: &mut Stream,
    marker: &str,
    on_the_way: OnTheWay,
) -> Result<String, Fatal> {
    let mut output = Vec::new();
    let picked = stream
        .read_until(test.ctx(), SESSION_WS_TIMEOUT, |frame| {
            if is_final(frame) {
                return Some(Err(format!(
                    "the session ended before the marker appeared: {}",
                    describe(frame)
                )));
            }
            if on_the_way == OnTheWay::StdoutOnly && kind(frame) != "stdout" {
                return Some(Err(format!("a {} frame among the output", describe(frame))));
            }
            match data(frame) {
                Err(error) => Some(Err(error)),
                Ok(bytes) => {
                    output.extend_from_slice(&bytes);
                    String::from_utf8_lossy(&output)
                        .contains(marker)
                        .then_some(Ok(()))
                }
            }
        })
        .await
        .map_err(|error| test.fatal(format!("waiting for the marker in the output: {error}")))?;
    picked.map_err(|error| test.fatal(error))?;
    Ok(String::from_utf8_lossy(&output).into_owned())
}

/// Go's `drainTerminalSession`: every frame until an `exit` or an `error`, and the output.
async fn drain(test: &TestHandle, stream: &mut Stream) -> Result<(Vec<Value>, String), Fatal> {
    let mut frames = Vec::new();
    let mut output = Vec::new();
    let picked = stream
        .read_until(test.ctx(), SESSION_WS_TIMEOUT, |frame| {
            frames.push(frame.clone());
            if let Err(error) = data(frame).map(|bytes| output.extend_from_slice(&bytes)) {
                return Some(Err(error));
            }
            is_final(frame).then_some(Ok(()))
        })
        .await
        .map_err(|error| test.fatal(format!("read terminal frame: {error}")))?;
    picked.map_err(|error| test.fatal(error))?;
    Ok((frames, String::from_utf8_lossy(&output).into_owned()))
}

/// Go's `sessionType`: one `stdin` chunk, as a browser sends it.
pub async fn type_input(test: &TestHandle, stream: &mut Stream, input: &str) -> TestResult {
    let encoded = encode_bytes(input.as_bytes());
    stream
        .send_json(&json!({"type": "stdin", "data": encoded}))
        .await
        .map_err(|error| {
            test.fatal(format!(
                "send stdin frame: {}",
                error.replace(&encoded, "[stdin]")
            ))
        })
}

/// A session as `GET /api/terminal/sessions` lists it.
#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct ListedSession {
    /// Its ID.
    pub session_id: String,
    /// The container it runs in.
    pub container_id: String,
    /// `starting`, `attached`, `detached` or `ending`.
    pub state: String,
}

/// Go's `listSessions`, as `api`'s identity.
pub async fn sessions(test: &TestHandle, api: &Api) -> Result<Vec<ListedSession>, String> {
    api.get_json::<List<ListedSession>>(test.ctx(), "/api/terminal/sessions")
        .await
        .map(|list| list.items)
}

/// Go's `sessionState`: the listed state of `session_id`, or `""` once it is gone.
pub async fn session_state(
    test: &TestHandle,
    api: &Api,
    session_id: &str,
) -> Result<String, String> {
    Ok(sessions(test, api)
        .await?
        .into_iter()
        .find(|item| item.session_id == session_id)
        .map(|item| item.state)
        .unwrap_or_default())
}

/// Go's `waitSessionState`: `session_id` reports `want` (`""` for gone).
pub async fn wait_session_state(
    test: &TestHandle,
    api: &Api,
    session_id: &str,
    want: &str,
) -> TestResult {
    eventually(
        test,
        INVENTORY_WAIT,
        &format!("session {session_id} in state {want:?}"),
        async || {
            let state = session_state(test, api, session_id).await?;
            if state == want {
                Ok(())
            } else {
                Err(format!("state {state:?}"))
            }
        },
    )
    .await
}

/// The `since` of a fresh audit window: the next whole second, once it has begun. The audit
/// trail stores `started_at` to the second (`internal/db/queries.go`), so a window opened
/// mid-second also holds what an earlier subtest recorded in that second; Go scopes its reads by
/// the session ID in the details, which the API does not serve. Every subtest waits for its own
/// records before it returns, so none lands in a later window.
pub async fn audit_window() -> String {
    let now = jiff::Timestamp::now();
    let to_next =
        1_000_000_000_u64.saturating_sub(u64::try_from(now.subsec_nanosecond()).unwrap_or(0));
    // A real elapsed window: the records of the second already begun must fall before it.
    tokio::time::sleep(Duration::from_nanos(to_next)).await;
    jiff::Timestamp::from_second(now.as_second() + 1)
        .map(|second| second.to_string())
        .unwrap_or_default()
}

/// `GET /api/audit` with `query`, at most 50 events.
pub async fn audit_events(
    test: &TestHandle,
    api: &Api,
    query: &[(&str, &str)],
) -> Result<Vec<Value>, String> {
    #[derive(Deserialize)]
    struct Page {
        events: Vec<Value>,
    }
    let mut url = reqwest::Url::parse("http://controller.invalid/api/audit")
        .map_err(|error| error.to_string())?;
    url.query_pairs_mut()
        .extend_pairs(query)
        .append_pair("limit", "50");
    let path = format!("{}?{}", url.path(), url.query().unwrap_or_default());
    api.get_json::<Page>(test.ctx(), &path)
        .await
        .map(|page| page.events)
}

/// Go's `terminalAuditEvents`: the `action` records against `container_id` since `since`.
pub async fn terminal_audit(
    test: &TestHandle,
    api: &Api,
    container_id: &str,
    action: &str,
    since: &str,
) -> Result<Vec<Value>, String> {
    audit_events(
        test,
        api,
        &[
            ("action", action),
            ("target_id", container_id),
            ("since", since),
        ],
    )
    .await
}

/// An event's `outcome.terminal`.
pub fn terminal_outcome(event: &Value) -> &Value {
    &event["outcome"]["terminal"]
}

/// Go's `waitTerminalAuditReason` for `terminal.end`: the end record against `container_id`
/// since `since` whose reason is `want_reason`.
pub async fn wait_end_reason(
    test: &TestHandle,
    api: &Api,
    container_id: &str,
    since: &str,
    want_reason: &str,
) -> Result<Value, Fatal> {
    let mut found = Value::Null;
    eventually(
        test,
        INVENTORY_WAIT,
        &format!("a terminal.end audit record with reason {want_reason:?}"),
        async || {
            let events = terminal_audit(test, api, container_id, "terminal.end", since).await?;
            match events
                .into_iter()
                .find(|event| terminal_outcome(event)["endReason"] == want_reason)
            {
                Some(event) => {
                    found = event;
                    Ok(())
                }
                None => Err("none yet".to_owned()),
            }
        },
    )
    .await?;
    Ok(found)
}

/// Go's `agentReportedStopped` and `processOutcome == exited` checks on an end record whose
/// reason the controller asked for (see the module documentation).
pub fn check_agent_stopped(test: &TestHandle, end: &Value) {
    let outcome = terminal_outcome(end);
    if outcome["processOutcome"] != "exited" {
        test.error(format!(
            "the agent saw the shell exit, so the record must say so: processOutcome {}",
            outcome["processOutcome"]
        ));
    }
}

/// Go's checks that a record carries no PTY contents, on the whole served event: the marker
/// nowhere in it, and no raw `data` field.
pub fn check_no_contents(test: &TestHandle, event: &Value, marker: &str) {
    let action = event["action"].as_str().unwrap_or_default();
    if event.to_string().contains(marker) {
        test.error(format!(
            "{action} audit record must not contain session output"
        ));
    }
    if event.get("data").is_some() || terminal_outcome(event).get("data").is_some() {
        test.error(format!(
            "{action} audit record must not carry a raw data field"
        ));
    }
}

/// No record anywhere matches `marker` in the audit search (`q`), which reads every stored
/// field the API serves.
pub async fn check_search_finds_nothing(test: &TestHandle, api: &Api, marker: &str) -> TestResult {
    let found = audit_events(test, api, &[("q", marker)])
        .await
        .or_fatal(test)?;
    if !found.is_empty() {
        test.error(format!(
            "the audit search finds session output in {} records",
            found.len()
        ));
    }
    Ok(())
}

/// Go's `endSession`: ends `session_id` over the REST endpoint as `api`'s identity, then waits
/// until it is gone and its `terminal.end` has landed, so no later subtest sees it in its own
/// audit window (`terminal.end` names no session).
pub async fn end_session(
    test: &TestHandle,
    api: &Api,
    container_id: &str,
    session_id: &str,
) -> TestResult {
    let since = audit_window().await;
    let (status, body) = api
        .call(
            test.ctx(),
            Method::DELETE,
            &format!("/api/terminal/sessions/{session_id}"),
            None,
        )
        .await
        .or_fatal(test)?;
    if status != 204 {
        return Err(test.fatal(format!(
            "end terminal session {session_id}: {status}, want 204: {body}"
        )));
    }
    wait_session_state(test, api, session_id, "").await?;
    eventually(
        test,
        INVENTORY_WAIT,
        &format!("terminal.end for session {session_id}"),
        async || {
            let events = terminal_audit(test, api, container_id, "terminal.end", &since).await?;
            if events.is_empty() {
                Err("none yet".to_owned())
            } else {
                Ok(())
            }
        },
    )
    .await
}

/// A controller with `terminal` as its policy and an agent on the manager, once the controller
/// lists `container_id`: Go's `setupTerminalController`.
async fn terminal_controller(
    test: &TestHandle,
    terminal: String,
    container_id: &str,
) -> Result<Api, Fatal> {
    let api = start_controller(
        test,
        &ControllerOpts {
            extra_config: terminal,
            ..ControllerOpts::default()
        },
    )
    .await?;
    start_agent(test, &api, &cluster().manager).await?;
    wait_controller_has_container(test, &api, container_id).await?;
    Ok(api)
}

/// The exit frame's code, which must be 0.
fn check_exit_zero(test: &TestHandle, frame: &Value) {
    if kind(frame) != "exit" {
        test.error(format!("last frame {}, want exit", describe(frame)));
    }
    match frame["code"].as_i64() {
        Some(0) => {}
        Some(code) => test.error(format!("exit code {code}, want 0")),
        None => test.error("exit code must be set"),
    }
}

/// Go: `TestTerminal_Session`.
pub async fn session(test: TestHandle) -> TestResult {
    let svc = deploy_service(
        &test,
        "v3-term-sleep",
        ALPINE_IMAGE,
        &DeployOpts {
            cmd: vec!["sleep".to_owned(), "3600".to_owned()],
            ..DeployOpts::default()
        },
    )
    .await?;
    let container_id = wait_container_id(&test, &svc).await?;
    // Shared by the subtests that need no policy of their own, as in Go: a fresh agent per
    // subtest against the same manager slows inventory registration.
    let api = terminal_controller(
        &test,
        terminal_section(&["/bin/sh"], "2m", "0s"),
        &container_id,
    )
    .await?;
    let terminal = Route::Terminal {
        container_id: container_id.clone(),
    };

    test.run("happy_path_echo_stdout_and_exit", async |sub| {
        happy_path(&sub, &api, &terminal).await
    })
    .await;
    test.run("resize_mid_session_does_not_break_stream", async |sub| {
        resize(&sub, &api, &terminal).await
    })
    .await;
    test.run(
        "shell_probe_exhausted_falls_back_to_custom_command",
        async |sub| Box::pin(shell_probe_exhausted(&sub)).await,
    )
    .await;

    test.run("viewer_forbidden", async |sub| {
        let dir = tempfile::tempdir().or_fatal(&sub)?;
        let auth = api_tokens(
            dir.path(),
            &[
                ("viewer", "viewer", "term-viewer-tok"),
                ("admin", "admin", "term-admin-tok"),
            ],
        )
        .or_fatal(&sub)?;
        let viewer_api = start_controller(
            &sub,
            &ControllerOpts {
                auth,
                // Go's struct leaves both bounds zero.
                extra_config: terminal_section(&["/bin/sh"], "0s", "0s"),
                ..ControllerOpts::default()
            },
        )
        .await?
        .with_token(Secret::new("term-viewer-tok"));
        expect_refused(&sub, &viewer_api, None).await
    })
    .await;

    test.run("disabled_forbidden", async |sub| {
        let disabled_api = start_controller(
            &sub,
            &ControllerOpts {
                extra_config: "terminal:\n  enabled: false\n".to_owned(),
                ..ControllerOpts::default()
            },
        )
        .await?;
        expect_refused(&sub, &disabled_api, Some("terminal_disabled")).await
    })
    .await;

    test.run("audit_records_no_io", async |sub| {
        audit_records_no_io(&sub, &api, &container_id).await
    })
    .await;
    Ok(())
}

/// `happy_path_echo_stdout_and_exit`: a custom command's output and exit code.
async fn happy_path(sub: &TestHandle, api: &Api, terminal: &Route) -> TestResult {
    let mut stream = open(sub, api, terminal.clone(), &[("cmd", "/bin/echo hello")]).await?;
    let (frames, output) = drain(sub, &mut stream).await?;
    stream.close().await;
    let (Some(first), Some(last)) = (frames.first(), frames.last()) else {
        return Err(sub.fatal("no frames"));
    };
    if kind(first) != "started" || first["shell"] != "/bin/echo hello" {
        sub.error(format!(
            "first frame {} shell {}, want started with /bin/echo hello",
            describe(first),
            first["shell"]
        ));
    }
    if !output.contains("hello") {
        sub.error("the output does not hold the echo");
    }
    check_exit_zero(sub, last);
    Ok(())
}

/// `resize_mid_session_does_not_break_stream`: a resize while the command runs.
async fn resize(sub: &TestHandle, api: &Api, terminal: &Route) -> TestResult {
    let mut stream = open(sub, api, terminal.clone(), &[("cmd", "/bin/sleep 2")]).await?;
    let started = stream
        .next_json(sub.ctx(), SESSION_WS_TIMEOUT)
        .await
        .or_fatal(sub)?
        .ok_or_else(|| sub.fatal("the stream closed before started"))?;
    if kind(&started) != "started" {
        return Err(sub.fatal(format!("first frame {}, want started", describe(&started))));
    }
    stream
        .send_json(&json!({"type": "resize", "cols": 120, "rows": 40}))
        .await
        .or_fatal(sub)?;
    let exit = stream
        .read_until(sub.ctx(), SESSION_WS_TIMEOUT, |frame| {
            (kind(frame) == "exit").then(|| frame.clone())
        })
        .await
        .or_fatal(sub)?;
    stream.close().await;
    check_exit_zero(sub, &exit);
    Ok(())
}

/// The upgrade of a terminal into a container nobody looks up is refused with 403 before it
/// happens, with `want_code` as its body's `code` when given.
async fn expect_refused(test: &TestHandle, api: &Api, want_code: Option<&str>) -> TestResult {
    let route = Route::Terminal {
        container_id: "irrelevant".to_owned(),
    };
    match Stream::open(test.ctx(), api, &route, &[]).await {
        Ok(stream) => {
            stream.close().await;
            Err(test.fatal("the terminal must be refused before the upgrade"))
        }
        Err(DialError::Refused { status, body }) => {
            if status != 403 {
                test.error(format!("upgrade answered {status}, want 403: {body}"));
            }
            if let Some(want) = want_code {
                let parsed: Value = serde_json::from_str(&body).or_fatal(test)?;
                if parsed["code"] != want {
                    test.error(format!("refusal code {}, want {want:?}", parsed["code"]));
                }
            }
            Ok(())
        }
        Err(error) => Err(test.fatal(format!("dial terminal WS: {error}"))),
    }
}

/// `shell_probe_exhausted_falls_back_to_custom_command`: a shell-less image fails the probe with
/// every candidate listed, and a custom command still starts there.
async fn shell_probe_exhausted(test: &TestHandle) -> TestResult {
    let svc = deploy_service(
        test,
        "v3-term-distroless",
        DISTROLESS_IMAGE,
        &DeployOpts::default(),
    )
    .await?;
    let container_id = wait_container_id(test, &svc).await?;
    let api = terminal_controller(
        test,
        terminal_section(&["/bin/bash", "/bin/sh"], "2m", "0s"),
        &container_id,
    )
    .await?;
    let route = Route::Terminal {
        container_id: container_id.clone(),
    };

    let mut probe = open(test, &api, route.clone(), &[]).await?;
    let error = probe
        .next_json(test.ctx(), SESSION_WS_TIMEOUT)
        .await
        .or_fatal(test)?
        .ok_or_else(|| test.fatal("the stream closed before its first frame"))?;
    probe.close().await;
    if kind(&error) != "error" || error_code(&error) != "shell_not_found" {
        test.error(format!(
            "probe frame {}, want error shell_not_found",
            describe(&error)
        ));
    }
    let want_tried = json!([
        {"path": "/bin/bash", "found": false},
        {"path": "/bin/sh", "found": false},
    ]);
    if error["tried"] != want_tried {
        test.error(format!("tried {}, want {want_tried}", error["tried"]));
    }

    // The image's only binary is its entrypoint: no interesting output, but a real exec started
    // by literal path where every shell candidate failed.
    let mut custom = open(test, &api, route, &[("cmd", "/pause")]).await?;
    let started = custom
        .next_json(test.ctx(), SESSION_WS_TIMEOUT)
        .await
        .or_fatal(test)?
        .ok_or_else(|| test.fatal("the stream closed before its first frame"))?;
    custom.close().await;
    if kind(&started) != "started" || started["shell"] != "/pause" {
        test.error(format!(
            "custom frame {} shell {}, want started with /pause",
            describe(&started),
            started["shell"]
        ));
    }
    if started["custom"] != true {
        test.error("a custom command start is marked custom");
    }
    if started["tried"]
        .as_array()
        .is_some_and(|tried| !tried.is_empty())
    {
        test.error(format!(
            "a custom command is not probed: tried {}",
            started["tried"]
        ));
    }
    Ok(())
}

/// `audit_records_no_io`: a marker typed into the shell reaches neither record of the session.
async fn audit_records_no_io(test: &TestHandle, api: &Api, container_id: &str) -> TestResult {
    // Typed over stdin, never passed as the start's command, which is recorded legitimately.
    const MARKER: &str = "audit-secret-marker";
    // The earlier subtests' sessions share this controller, so only this one's window counts.
    let since = audit_window().await;
    let mut stream = open_session(test, api, container_id).await?;
    let started = expect_frame(test, &mut stream, "started").await?;
    if started["shell"] != "/bin/sh" {
        return Err(test.fatal(format!("shell {}, want /bin/sh", started["shell"])));
    }
    type_input(test, &mut stream, &format!("echo {MARKER}\n")).await?;
    wait_output(test, &mut stream, MARKER, OnTheWay::StdoutOnly).await?;
    type_input(test, &mut stream, "exit\n").await?;
    stream
        .read_until(test.ctx(), SESSION_WS_TIMEOUT, |frame| {
            (kind(frame) == "exit").then_some(())
        })
        .await
        .or_fatal(test)?;
    stream.close().await;

    let mut records = Vec::new();
    eventually(
        test,
        INVENTORY_WAIT,
        "exactly one terminal.start and one terminal.end audit event",
        async || {
            let mut both = Vec::new();
            for action in ["terminal.start", "terminal.end"] {
                let events =
                    audit_events(test, api, &[("action", action), ("since", &since)]).await?;
                if events.len() != 1 {
                    return Err(format!("{} {action} events", events.len()));
                }
                both.extend(events);
            }
            records = both;
            Ok(())
        },
    )
    .await?;
    for event in &records {
        check_no_contents(test, event, MARKER);
    }
    check_search_finds_nothing(test, api, MARKER).await
}
