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

//! Container, service and agent log streams, read on the browser's event stream
//! (`test/integration/logs_test.go`): `logs.start`, `logs.stop`, `servicelogs.start` and
//! `agentlogs.start`, each from its start request to the `logs.chunk` and `logs.end` frames.
//!
//! Go's service-log tests launch the in-process agent at protocol 4 (`launchAgentAtProtocol`);
//! the binary under test advertises its own version (5), which the controller's protocol check
//! for `servicelogs.start` accepts as well.

use std::collections::HashSet;
use std::time::Duration;

use futures_util::StreamExt as _;
use reqwest::Method;
use serde::Deserialize;
use serde_json::{Value, json};
use testenv::api::{Api, Container, List};
use testenv::stream::Stream;
use testenv::wait::{Attempt, poll_for};
use testenv_core::bollard::models::TaskState;
use testenv_core::bollard::query_parameters::{ListTasksOptions, LogsOptions};

use crate::docker::{ALPINE_IMAGE, CONTAINER_REGISTER_WAIT, wait_controller_has_container};
use crate::processes::{ControllerOpts, INVENTORY_WAIT, eventually, start_agent, start_controller};
use crate::swarm::{
    DeployOpts, Mode, NGINX_IMAGE, deploy_nginx, deploy_service, op, wait_container_id,
};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

/// Go's `wire.ErrorCodeLogDriverUnsupported`.
const LOG_DRIVER_UNSUPPORTED: &str = "log_driver_unsupported";
/// How long a stopped stream is watched for a `logs.chunk` that must not arrive (the action
/// coverage row of `logs.stop`).
const STOPPED_QUIET_WINDOW: Duration = Duration::from_secs(3);
/// The prefix of [`Stream::read_until`]'s error when its timeout elapsed with nothing picked:
/// the one read error that means "nothing arrived", rather than a closed or failed stream.
const NOTHING_PICKED: &str = "no frame picked within";
/// What Go's agent logs once its session is up (`internal/transport/agent/client.go`), the
/// message the Rust agent keeps (difference 1 changes only the format around it).
const CONNECTED_MESSAGE: &str = "connected to controller";
/// The agent's connect path, which the connect message's `url` field ends with.
const CONNECT_PATH: &str = "/api/agents/connect";

/// Go's `wire.LogLine`.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub struct LogLine {
    /// RFC 3339 UTC.
    pub ts: String,
    /// The line, without its newline.
    pub line: String,
    /// `stdout` or `stderr`, the pipe the line came from.
    pub stream: String,
    /// The Swarm task, on a service stream.
    pub task: String,
    /// The replica slot, on a service stream.
    pub slot: i64,
    /// The node hostname, on a service stream.
    pub node: String,
}

/// Go's `wire.LogsEndPayload`.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct LogsEnd {
    /// `eof`, `stopped`, `unsupported` or `error`.
    pub reason: String,
    /// The classified error, when there is one.
    pub code: String,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct Started {
    stream_id: String,
}

/// Go's `drainLogsStream`: reads frames until the `logs.end` of `stream_id`, collecting every
/// line of its `logs.chunk` frames on the way.
pub async fn drain_logs_stream(
    test: &TestHandle,
    stream: &mut Stream,
    stream_id: &str,
    timeout: Duration,
) -> Result<(Vec<LogLine>, LogsEnd), Fatal> {
    let mut lines = Vec::new();
    let end = stream
        .read_until(test.ctx(), timeout, |frame| {
            let payload = &frame["payload"];
            if payload["streamId"] != stream_id {
                return None;
            }
            match frame["type"].as_str() {
                Some("logs.chunk") => {
                    match serde_json::from_value::<Vec<LogLine>>(payload["lines"].clone()) {
                        Ok(chunk) => {
                            lines.extend(chunk);
                            None
                        }
                        Err(error) => Some(Err(format!("decode logs.chunk {payload}: {error}"))),
                    }
                }
                Some("logs.end") => Some(
                    serde_json::from_value::<LogsEnd>(payload.clone())
                        .map_err(|error| format!("decode logs.end {payload}: {error}")),
                ),
                _ => None,
            }
        })
        .await
        .map_err(|error| test.fatal(format!("read event stream frame: {error}")))?
        .map_err(|error| test.fatal(error))?;
    Ok((lines, end))
}

/// `POST path` with `body`, which must answer 200 with a stream ID.
async fn start_stream(
    test: &TestHandle,
    api: &Api,
    path: &str,
    body: Option<&Value>,
) -> Result<String, Fatal> {
    let started: Started = api
        .post_json(test.ctx(), path, body, &[], 200)
        .await
        .or_fatal(test)?;
    if started.stream_id.is_empty() {
        return Err(test.fatal(format!("POST {path}: an empty streamId")));
    }
    Ok(started.stream_id)
}

/// A controller with the debug endpoints (Go's `debugEndpoints: true`) and the agent under test
/// on the manager.
async fn controller_with_manager_agent(test: &TestHandle) -> Result<Api, Fatal> {
    let api = start_controller(
        test,
        &ControllerOpts {
            debug_endpoints: true,
            ..ControllerOpts::default()
        },
    )
    .await?;
    start_agent(test, &api, &cluster().manager).await?;
    Ok(api)
}

/// The texts of `lines`, trimmed as Go's `strings.TrimSpace` compares them.
fn texts(lines: &[LogLine]) -> Vec<&str> {
    lines.iter().map(|line| line.line.trim()).collect()
}

/// `sh -c script` as a service command.
fn shell(script: &str) -> Vec<String> {
    vec!["/bin/sh".to_owned(), "-c".to_owned(), script.to_owned()]
}

/// Go: `TestLogs_Basic`. Go starts the stream on the first container listed; here it is the
/// first nginx one, the global service's task on the manager, since the nginx startup lines are
/// what the chunk is waited for.
pub async fn basic(test: TestHandle) -> TestResult {
    let api = controller_with_manager_agent(&test).await?;
    deploy_nginx(&test, "nginx-global", Mode::Global, cluster().nodes.len()).await?;

    let mut container_id = String::new();
    eventually(
        &test,
        INVENTORY_WAIT,
        "containers in /api/containers",
        async || {
            let list: List<Container> = api.get_json(test.ctx(), "/api/containers").await?;
            list.items
                .into_iter()
                .find(|item| item.image_ref.starts_with(NGINX_IMAGE))
                .map(|item| container_id = item.container_id)
                .ok_or_else(|| "no nginx container yet".to_owned())
        },
    )
    .await?;

    let mut stream = Stream::events(test.ctx(), &api).await.or_fatal(&test)?;
    let stream_id = start_stream(
        &test,
        &api,
        &format!("/api/containers/{container_id}/logs"),
        None,
    )
    .await?;
    let found = stream
        .read_until(test.ctx(), INVENTORY_WAIT, |frame| {
            (frame["type"] == "logs.chunk" && frame["payload"]["streamId"] == stream_id.as_str())
                .then_some(())
        })
        .await;
    if let Err(error) = found {
        test.error(format!(
            "expected logs.chunk for stream {stream_id} on WS: {error}"
        ));
    }
    let (status, _) = api
        .call(
            test.ctx(),
            Method::DELETE,
            &format!("/api/streams/{stream_id}"),
            None,
        )
        .await
        .or_fatal(&test)?;
    if status != 204 {
        test.error(format!(
            "DELETE /api/streams/{stream_id}: {status}, want 204"
        ));
    }
    stream.close().await;

    test.run("stop", async |sub| Box::pin(stop(&sub, &api)).await)
        .await;
    Ok(())
}

/// No Go test: the `logs.stop` row of the action coverage table. A following stream on a
/// container that keeps writing stops with 204, delivers no `logs.chunk` for
/// [`STOPPED_QUIET_WINDOW`] after it, and a second stop answers 404.
async fn stop(sub: &TestHandle, api: &Api) -> TestResult {
    // One line a second: the stop goes out right after a chunk, so the next line is still about
    // a second away and cannot be in flight when the 204 arrives.
    let service = deploy_service(
        sub,
        "logs-stop-ticker",
        ALPINE_IMAGE,
        &DeployOpts {
            cmd: shell(r#"i=0; while true; do i=$((i+1)); echo "tick-$i"; sleep 1; done"#),
            ..DeployOpts::default()
        },
    )
    .await?;
    let container_id = wait_container_id(sub, &service).await?;
    wait_controller_has_container(sub, api, &container_id).await?;

    let mut stream = Stream::events(sub.ctx(), api).await.or_fatal(sub)?;
    let stream_id = start_stream(
        sub,
        api,
        &format!("/api/containers/{container_id}/logs"),
        Some(&json!({"tail": "1", "follow": true})),
    )
    .await?;
    let is_chunk = |frame: &Value| {
        frame["type"] == "logs.chunk" && frame["payload"]["streamId"] == stream_id.as_str()
    };
    // Two chunks: the tail, then a line written while following, so the stream is live.
    for which in ["the tail", "a followed line"] {
        stream
            .read_until(sub.ctx(), INVENTORY_WAIT, |frame| {
                is_chunk(frame).then_some(())
            })
            .await
            .map_err(|error| sub.fatal(format!("logs.chunk with {which}: {error}")))?;
    }

    let path = format!("/api/streams/{stream_id}");
    let (status, body) = api
        .call(sub.ctx(), Method::DELETE, &path, None)
        .await
        .or_fatal(sub)?;
    if status != 204 {
        return Err(sub.fatal(format!("DELETE {path}: {status} {body}, want 204")));
    }
    match stream
        .read_until(sub.ctx(), STOPPED_QUIET_WINDOW, |frame| {
            is_chunk(frame).then(|| frame.clone())
        })
        .await
    {
        Ok(frame) => sub.error(format!("a logs.chunk arrived after the stop: {frame}")),
        Err(error) if error.starts_with(NOTHING_PICKED) => {}
        Err(error) => sub.error(format!(
            "the event stream failed in the quiet window: {error}"
        )),
    }
    let (again, body) = api
        .call(sub.ctx(), Method::DELETE, &path, None)
        .await
        .or_fatal(sub)?;
    if again != 404 {
        sub.error(format!("second DELETE {path}: {again} {body}, want 404"));
    }
    stream.close().await;
    Ok(())
}

/// Everything a log stream from the manager's engine yields, as text.
async fn read_engine_logs(
    test: &TestHandle,
    logs: impl futures_util::Stream<
        Item = Result<
            testenv_core::bollard::container::LogOutput,
            testenv_core::bollard::errors::Error,
        >,
    >,
) -> Result<String, String> {
    let read = async {
        let mut logs = std::pin::pin!(logs);
        let mut logged = String::new();
        while let Some(chunk) = logs.next().await {
            logged.push_str(&String::from_utf8_lossy(&chunk?.into_bytes()));
        }
        Ok::<String, testenv_core::bollard::errors::Error>(logged)
    };
    op(test.ctx(), read)
        .await
        .map_err(|error| error.to_string())
}

/// The stdout options Go's log waits read with: every line, no follow.
fn all_stdout() -> LogsOptions {
    LogsOptions {
        stdout: true,
        tail: "all".to_owned(),
        ..LogsOptions::default()
    }
}

/// Go's `waitDockerLogsContain`: `container_id`'s stdout, through the manager's engine, contains
/// `substr` within [`CONTAINER_REGISTER_WAIT`].
async fn wait_docker_logs_contain(
    test: &TestHandle,
    container_id: &str,
    substr: &str,
) -> Result<(), Fatal> {
    eventually(
        test,
        CONTAINER_REGISTER_WAIT,
        &format!("container {container_id} logs contain {substr:?}"),
        async || {
            let logged =
                read_engine_logs(test, swarm().logs(container_id, Some(all_stdout()))).await?;
            if logged.contains(substr) {
                Ok(())
            } else {
                Err("not yet".to_owned())
            }
        },
    )
    .await
}

/// A controller and a manager agent for one subtest of `TestLogs_TailSinceUntilAndDriver`, the
/// service already deployed: Go starts them per subtest, after the service.
async fn container_logs_setup(
    test: &TestHandle,
    base: &str,
    opts: &DeployOpts,
    wait_for: Option<&str>,
) -> Result<(Api, String, Stream), Fatal> {
    let service = deploy_service(test, base, ALPINE_IMAGE, opts).await?;
    let container_id = wait_container_id(test, &service).await?;
    if let Some(substr) = wait_for {
        wait_docker_logs_contain(test, &container_id, substr).await?;
    }
    let api = controller_with_manager_agent(test).await?;
    wait_controller_has_container(test, &api, &container_id).await?;
    let stream = Stream::events(test.ctx(), &api).await.or_fatal(test)?;
    Ok((api, container_id, stream))
}

/// The first `marker` line's timestamp, and the window Go reads from it: since the marker,
/// until 1.5 s after it.
fn marker_window(test: &TestHandle, lines: &[LogLine]) -> Result<(String, String), Fatal> {
    let marker = lines
        .iter()
        .find(|line| line.line.trim() == "marker")
        .ok_or_else(|| test.fatal("expected a timestamped marker line"))?;
    let at: jiff::Timestamp = marker
        .ts
        .parse()
        .map_err(|error| test.fatal(format!("parse marker ts {:?}: {error}", marker.ts)))?;
    let until = at
        .checked_add(jiff::SignedDuration::from_millis(1500))
        .map_err(|error| test.fatal(format!("marker ts + 1.5s: {error}")))?;
    Ok((at.to_string(), until.to_string()))
}

/// Go: `TestLogs_TailSinceUntilAndDriver`.
pub async fn tail_since_until_and_driver(test: TestHandle) -> TestResult {
    test.run(
        "tail_all_returns_more_than_default_100_lines",
        async |sub| Box::pin(tail_all(&sub)).await,
    )
    .await;
    test.run("since_until_window_bounds_returned_lines", async |sub| {
        Box::pin(window_bounds(&sub)).await
    })
    .await;
    test.run(
        "unsupported_log_driver_returns_log_driver_unsupported",
        async |sub| Box::pin(unsupported_driver(&sub)).await,
    )
    .await;
    test.run("tty_container_lines_come_back_intact", async |sub| {
        Box::pin(tty_lines(&sub)).await
    })
    .await;
    Ok(())
}

/// No Go test (finding 59): a TTY container's log, which the engine sends raw, comes back line
/// for line on stdout, never misread as frame headers.
async fn tty_lines(sub: &TestHandle) -> TestResult {
    let (api, container_id, mut stream) = container_logs_setup(
        sub,
        "v3-logs-tty",
        &DeployOpts {
            cmd: shell("echo tty-first; echo tty-second; sleep 3600"),
            tty: true,
            ..DeployOpts::default()
        },
        None,
    )
    .await?;
    let stream_id = start_stream(
        sub,
        &api,
        &format!("/api/containers/{container_id}/logs"),
        Some(&json!({"tail": "all", "follow": false})),
    )
    .await?;
    let (lines, end) = drain_logs_stream(sub, &mut stream, &stream_id, INVENTORY_WAIT).await?;
    if end.reason != "eof" || !end.code.is_empty() {
        sub.error(format!("end {end:?}, want reason eof and no code"));
    }
    let got: Vec<(&str, &str)> = lines
        .iter()
        .map(|line| (line.stream.as_str(), line.line.as_str()))
        .collect();
    if got != [("stdout", "tty-first"), ("stdout", "tty-second")] {
        sub.error(format!(
            "a TTY container's lines, want tty-first and tty-second on stdout: {got:?}"
        ));
    }
    Ok(())
}

/// `TestLogs_TailSinceUntilAndDriver/tail_all_returns_more_than_default_100_lines`.
async fn tail_all(sub: &TestHandle) -> TestResult {
    let script = r#"i=1; while [ "$i" -le 150 ]; do echo "line-$i"; i=$((i+1)); done; sleep 3600"#;
    let (api, container_id, mut stream) = container_logs_setup(
        sub,
        "v3-logs-tailall",
        &DeployOpts {
            cmd: shell(script),
            ..DeployOpts::default()
        },
        None,
    )
    .await?;
    let stream_id = start_stream(
        sub,
        &api,
        &format!("/api/containers/{container_id}/logs"),
        Some(&json!({"tail": "all", "follow": false})),
    )
    .await?;
    let (lines, end) = drain_logs_stream(sub, &mut stream, &stream_id, INVENTORY_WAIT).await?;
    if end.reason != "eof" || !end.code.is_empty() {
        sub.error(format!("end {end:?}, want reason eof and no code"));
    }
    if lines.len() <= 100 {
        sub.error(format!(
            "tail=all must return more than the default 100-line tail: {} lines",
            lines.len()
        ));
    }
    if !texts(&lines).contains(&"line-150") {
        sub.error("expected line-150 to be present with tail=all");
    }
    Ok(())
}

/// `TestLogs_TailSinceUntilAndDriver/since_until_window_bounds_returned_lines`.
async fn window_bounds(sub: &TestHandle) -> TestResult {
    let (api, container_id, mut stream) = container_logs_setup(
        sub,
        "v3-logs-window",
        &DeployOpts {
            cmd: shell("echo before; sleep 3; echo marker; sleep 3; echo after; sleep 3600"),
            ..DeployOpts::default()
        },
        Some("after"),
    )
    .await?;
    let path = format!("/api/containers/{container_id}/logs");
    let full = start_stream(
        sub,
        &api,
        &path,
        Some(&json!({"tail": "all", "follow": false})),
    )
    .await?;
    let (full_lines, _) = drain_logs_stream(sub, &mut stream, &full, INVENTORY_WAIT).await?;
    let (since, until) = marker_window(sub, &full_lines)?;
    let window = start_stream(
        sub,
        &api,
        &path,
        Some(&json!({"tail": "all", "follow": false, "since": since, "until": until})),
    )
    .await?;
    let (window_lines, _) = drain_logs_stream(sub, &mut stream, &window, INVENTORY_WAIT).await?;
    let got = texts(&window_lines);
    if !got.contains(&"marker") || got.contains(&"before") || got.contains(&"after") {
        sub.error(format!(
            "window {since}..{until}: {got:?}, want marker and neither before nor after"
        ));
    }
    Ok(())
}

/// `TestLogs_TailSinceUntilAndDriver/unsupported_log_driver_returns_log_driver_unsupported`.
async fn unsupported_driver(sub: &TestHandle) -> TestResult {
    let (api, container_id, mut stream) = container_logs_setup(
        sub,
        "v3-logs-nodriver",
        &DeployOpts {
            cmd: vec!["sleep".to_owned(), "3600".to_owned()],
            log_driver: Some("none".to_owned()),
            ..DeployOpts::default()
        },
        None,
    )
    .await?;
    let stream_id = start_stream(
        sub,
        &api,
        &format!("/api/containers/{container_id}/logs"),
        None,
    )
    .await?;
    let (_, end) = drain_logs_stream(sub, &mut stream, &stream_id, INVENTORY_WAIT).await?;
    if end.reason != "unsupported" || end.code != LOG_DRIVER_UNSUPPORTED {
        sub.error(format!(
            "end {end:?}, want reason unsupported and code {LOG_DRIVER_UNSUPPORTED}"
        ));
    }
    Ok(())
}

/// Go's `serviceLogsSetup`: a service pinned to the manager, a controller with the agent under
/// test on the manager, and the event stream.
struct ServiceLogs {
    api: Api,
    service_id: String,
    stream: Stream,
}

impl ServiceLogs {
    /// Go's `newServiceLogsSetup`.
    async fn new(test: &TestHandle, base: &str, opts: &DeployOpts) -> Result<Self, Fatal> {
        let service_id = deploy_service(test, base, ALPINE_IMAGE, opts).await?;
        let api = controller_with_manager_agent(test).await?;
        let stream = Stream::events(test.ctx(), &api).await.or_fatal(test)?;
        Ok(Self {
            api,
            service_id,
            stream,
        })
    }

    /// Go's `start`: asks for the service's logs, retrying a 404 or a 502 `no_manager` until the
    /// manager agent's first leader snapshot has reached the controller.
    async fn start(&self, test: &TestHandle, body: Option<&Value>) -> Result<String, Fatal> {
        let path = format!("/api/services/{}/logs", self.service_id);
        let (status, answer) = poll_for(
            test.ctx(),
            CONTAINER_REGISTER_WAIT,
            "service logs past 404 / 502 no_manager",
            async || match self.api.call(test.ctx(), Method::POST, &path, body).await {
                Err(error) => Attempt::Retry(error),
                Ok((404, refused)) => Attempt::Retry(format!("404 {refused}")),
                Ok((502, refused)) if refused.contains("no_manager") => {
                    Attempt::Retry(format!("502 {refused}"))
                }
                Ok(answer) => Attempt::Done(answer),
            },
        )
        .await
        .map_err(|error| test.fatal(error))?;
        if status != 200 {
            return Err(test.fatal(format!("start service logs: {status} {answer}")));
        }
        let started: Started = serde_json::from_str(&answer)
            .map_err(|error| test.fatal(format!("decode {answer:?}: {error}")))?;
        if started.stream_id.is_empty() {
            return Err(test.fatal(format!("start service logs: an empty streamId: {answer}")));
        }
        Ok(started.stream_id)
    }

    /// Go's `drain`.
    async fn drain(
        &mut self,
        test: &TestHandle,
        body: Option<&Value>,
    ) -> Result<(Vec<LogLine>, LogsEnd), Fatal> {
        let stream_id = self.start(test, body).await?;
        drain_logs_stream(
            test,
            &mut self.stream,
            &stream_id,
            2 * CONTAINER_REGISTER_WAIT,
        )
        .await
    }
}

/// The running tasks of `service_id`.
async fn running_tasks(test: &TestHandle, service_id: &str) -> Result<Vec<String>, String> {
    let tasks = op(
        test.ctx(),
        swarm().list_tasks(Some(ListTasksOptions {
            filters: Some(std::collections::HashMap::from([(
                "service".to_owned(),
                vec![service_id.to_owned()],
            )])),
        })),
    )
    .await
    .map_err(|error| format!("list tasks of {service_id}: {error}"))?;
    Ok(tasks
        .into_iter()
        .filter(|task| {
            task.status.as_ref().and_then(|status| status.state) == Some(TaskState::RUNNING)
        })
        .filter_map(|task| task.id)
        .collect())
}

/// Go's `waitServiceLogsContain`: every one of `tasks` running tasks of `service_id` has written
/// `substr`, through the manager's engine. Go reads the service's logs with `details` and counts
/// the task IDs in their attributes; bollard's log options have no `details`, so each running
/// task's own logs are read instead, which names the same tasks.
async fn wait_service_logs_contain(
    test: &TestHandle,
    service_id: &str,
    substr: &str,
    tasks: usize,
) -> Result<(), Fatal> {
    eventually(
        test,
        CONTAINER_REGISTER_WAIT,
        &format!("service {service_id}: {tasks} tasks logged {substr:?}"),
        async || {
            let mut seen = 0;
            for task in running_tasks(test, service_id).await? {
                if let Ok(logged) =
                    read_engine_logs(test, swarm().task_logs(&task, Some(all_stdout()))).await
                    && logged.contains(substr)
                {
                    seen += 1;
                }
            }
            if seen >= tasks {
                Ok(())
            } else {
                Err(format!("{seen} of {tasks} tasks logged it"))
            }
        },
    )
    .await
}

/// Go: `TestLogs_Service`.
pub async fn service(test: TestHandle) -> TestResult {
    let mut setup = ServiceLogs::new(
        &test,
        "svc-logs-attr",
        &DeployOpts {
            cmd: shell("echo svc-logs-marker; sleep 3600"),
            replicas: 2,
            ..DeployOpts::default()
        },
    )
    .await?;
    wait_service_logs_contain(&test, &setup.service_id, "svc-logs-marker", 2).await?;

    let (lines, end) = setup
        .drain(&test, Some(&json!({"tail": "all", "follow": false})))
        .await?;
    if end.reason != "eof" {
        test.error(format!("end {end:?}, want reason eof"));
    }

    let task_ids: HashSet<String> = op(
        test.ctx(),
        swarm().list_tasks(Some(ListTasksOptions {
            filters: Some(std::collections::HashMap::from([(
                "service".to_owned(),
                vec![setup.service_id.clone()],
            )])),
        })),
    )
    .await
    .or_fatal(&test)?
    .into_iter()
    .filter_map(|task| task.id)
    .collect();
    let info = op(test.ctx(), swarm().info()).await.or_fatal(&test)?;
    let node_id = info
        .swarm
        .and_then(|swarm_info| swarm_info.node_id)
        .ok_or_else(|| test.fatal("the manager's info names no Swarm node"))?;
    let node = op(test.ctx(), swarm().inspect_node(&node_id))
        .await
        .or_fatal(&test)?;
    let manager_hostname = node
        .description
        .and_then(|description| description.hostname)
        .unwrap_or_default();

    let mut markers = 0;
    for line in &lines {
        if !task_ids.contains(&line.task) {
            test.error(format!(
                "line {line:?} names a task that is not the service's"
            ));
        }
        if ![1, 2].contains(&line.slot) {
            test.error(format!("line {line:?}: slot not 1 or 2"));
        }
        if line.node != manager_hostname {
            test.error(format!("line {line:?}: node, want {manager_hostname:?}"));
        }
        if line.line.contains("com.docker.swarm") {
            test.error(format!("a details token reached the line: {line:?}"));
        }
        if line.line.trim() == "svc-logs-marker" {
            markers += 1;
        }
    }
    if markers != 2 {
        test.error(format!(
            "{markers} markers, want the marker once from each replica"
        ));
    }
    Ok(())
}

/// Go: `TestLogs_ServiceSinceUntil`.
pub async fn service_since_until(test: TestHandle) -> TestResult {
    let script = r#"echo before; sleep 3; echo marker; sleep 3; echo after; i=1; while [ "$i" -le 20 ]; do echo "tail-$i"; i=$((i+1)); done; sleep 3600"#;
    let mut setup = ServiceLogs::new(
        &test,
        "svc-logs-window",
        &DeployOpts {
            cmd: shell(script),
            ..DeployOpts::default()
        },
    )
    .await?;
    wait_service_logs_contain(&test, &setup.service_id, "tail-20", 1).await?;

    let (full_lines, _) = setup
        .drain(&test, Some(&json!({"tail": "all", "follow": false})))
        .await?;
    let (since, until) = marker_window(&test, &full_lines)?;
    let (window_lines, end) = setup
        .drain(
            &test,
            Some(&json!({"tail": "all", "follow": false, "since": since, "until": until})),
        )
        .await?;
    if end.reason != "eof" {
        test.error(format!("window end {end:?}, want reason eof"));
    }
    let got = texts(&window_lines);
    if !got.contains(&"marker") || got.contains(&"before") || got.contains(&"after") {
        test.error(format!(
            "window {since}..{until}: {got:?}, want marker and neither before nor after"
        ));
    }

    let (tail_lines, _) = setup
        .drain(&test, Some(&json!({"tail": "5", "follow": false})))
        .await?;
    if tail_lines.len() != 5 {
        test.error(format!(
            "tail must cap a one-task service at 5 lines: {}",
            tail_lines.len()
        ));
    }

    // A followed stream with until a few seconds ahead ends by itself: nothing stops it but the
    // agent's own deadline.
    let follow_start = tokio::time::Instant::now();
    let until = jiff::Timestamp::now()
        .checked_add(jiff::SignedDuration::from_secs(3))
        .or_fatal(&test)?;
    let (_, follow_end) = setup
        .drain(
            &test,
            Some(&json!({"tail": "1", "follow": true, "until": until.to_string()})),
        )
        .await?;
    if follow_end.reason != "eof" || !follow_end.code.is_empty() {
        test.error(format!(
            "followed end {follow_end:?}, want reason eof and no code"
        ));
    }
    if follow_start.elapsed() < Duration::from_secs(3) {
        test.error(format!(
            "the stream ended before until: after {:?}",
            follow_start.elapsed()
        ));
    }
    Ok(())
}

/// Go: `TestLogs_ServiceUnreadableDriver`.
pub async fn service_unreadable_driver(test: TestHandle) -> TestResult {
    let mut setup = ServiceLogs::new(
        &test,
        "svc-logs-nodriver",
        &DeployOpts {
            cmd: vec!["sleep".to_owned(), "3600".to_owned()],
            log_driver: Some("none".to_owned()),
            ..DeployOpts::default()
        },
    )
    .await?;
    let (_, end) = setup.drain(&test, None).await?;
    if end.reason != "unsupported" || end.code != LOG_DRIVER_UNSUPPORTED {
        test.error(format!(
            "end {end:?}, want reason unsupported and code {LOG_DRIVER_UNSUPPORTED}"
        ));
    }
    Ok(())
}

/// No Go test: the `agentlogs.start` row of the action coverage table. The agent's own log, as
/// `POST /api/agents/{agentId}/logs` streams it, holds the line it logged once connected: Go's
/// `connected to controller` message with the connect URL as its `url` field, whatever the
/// format around them (difference 1).
pub async fn agent_own(test: TestHandle) -> TestResult {
    let api = start_controller(&test, &ControllerOpts::default()).await?;
    start_agent(&test, &api, &cluster().manager).await?;
    let agent = api
        .agents(test.ctx())
        .await
        .or_fatal(&test)?
        .into_iter()
        .find(|agent| agent.hostname == cluster().manager.hostname)
        .ok_or_else(|| test.fatal("no agent listed under the manager's hostname"))?;
    let connect_url = format!(
        "{}{CONNECT_PATH}",
        api.base_url().replacen("http://", "ws://", 1)
    );

    let mut stream = Stream::events(test.ctx(), &api).await.or_fatal(&test)?;
    let stream_id = start_stream(
        &test,
        &api,
        &format!("/api/agents/{}/logs", agent.agent_id),
        Some(&json!({"tail": 0, "follow": false})),
    )
    .await?;
    let (lines, end) = drain_logs_stream(&test, &mut stream, &stream_id, INVENTORY_WAIT).await?;
    if end.reason != "eof" {
        test.error(format!("end {end:?}, want reason eof"));
    }
    let connected = lines
        .iter()
        .find(|line| line.line.contains(CONNECTED_MESSAGE));
    match connected {
        None => test.error(format!(
            "no {CONNECTED_MESSAGE:?} line among the agent's {} lines: {:?}",
            lines.len(),
            texts(&lines)
        )),
        Some(line) if !line.line.contains(&connect_url) => test.error(format!(
            "the connect line {:?} does not name {connect_url}",
            line.line
        )),
        Some(line) => test.log(format!("the agent's connect line: {}", line.line)),
    }
    stream.close().await;
    Ok(())
}
