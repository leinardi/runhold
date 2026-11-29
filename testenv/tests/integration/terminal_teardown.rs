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

//! A stopped terminal session leaves nothing running in its container
//! (`test/integration/terminal_teardown_test.go`).
//!
//! Go drives the agent's session manager in process and stops a session at chosen points of its
//! negotiation; that direct part is the agent crate's own tests (`runhold-agent`'s
//! `terminal::tests` and `terminal::tests::teardown`). Here the agent under test is reached as a
//! browser and an operator reach it: a session opened over the terminal socket, ended over
//! `DELETE /api/terminal/sessions/{id}` after each delay, and the container's processes read
//! with `ps` through the `DinD` engine.

use std::time::Duration;

use reqwest::Method;
use testenv::api::Api;
use testenv::stream::Stream;

use crate::docker::{ALPINE_IMAGE, exec, wait_controller_has_container};
use crate::processes::{ControllerOpts, INVENTORY_WAIT, eventually, start_agent, start_controller};
use crate::swarm::{DeployOpts, deploy_service, wait_container_id};
use crate::terminal::{
    SESSION_WS_TIMEOUT, audit_window, describe, expect_frame, kind, open_session, reason, sessions,
    terminal_audit, terminal_outcome, terminal_section, type_input, wait_end_reason,
};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

/// Go's `teardownSleeper`: the fixture's PID 1, and the only process a container whose sessions
/// have all ended may hold.
const SLEEPER: &str = "sleep 3600";

/// Go's `shellGoneWait`: the agent's teardown budget and a margin for the daemon to reap.
const SHELL_GONE_WAIT: Duration = Duration::from_secs(15);

/// The container's live processes, as `ps -o stat,args` lists them inside it: zombies dropped
/// (PID 1 is a sleep, which never reaps what a hangup orphans, so a killed foreground program
/// can linger defunct) and the `ps` itself left out.
async fn commands(test: &TestHandle, container_id: &str) -> Result<Vec<String>, String> {
    let ran = exec(
        test.ctx(),
        swarm(),
        container_id,
        &["ps", "-o", "stat,args"],
    )
    .await?;
    if ran.exit_code != Some(0) {
        return Err(format!("ps exited {:?}: {}", ran.exit_code, ran.output));
    }
    Ok(ran
        .output
        .lines()
        .skip(1)
        .filter_map(|line| line.trim().split_once(char::is_whitespace))
        .filter(|(stat, _)| !stat.starts_with('Z'))
        .map(|(_, args)| args.trim().to_owned())
        .filter(|args| !args.starts_with("ps -o"))
        .collect())
}

/// Go's `requireOnlySleeper`: the container holds nothing but its PID 1.
async fn wait_only_sleeper(test: &TestHandle, container_id: &str) -> TestResult {
    eventually(
        test,
        SHELL_GONE_WAIT,
        "only the sleeper left in the container",
        async || {
            let listed = commands(test, container_id).await?;
            if listed == [SLEEPER] {
                Ok(())
            } else {
                Err(format!("processes left in the container: {listed:?}"))
            }
        },
    )
    .await
}

/// The ID of the one live session in `container_id`, as soon as the controller lists it.
async fn listed_session(test: &TestHandle, api: &Api, container_id: &str) -> Result<String, Fatal> {
    let mut found = String::new();
    eventually(
        test,
        INVENTORY_WAIT,
        &format!("a live session in {container_id}"),
        async || match sessions(test, api)
            .await?
            .into_iter()
            .find(|item| item.container_id == container_id)
        {
            Some(item) => {
                found = item.session_id;
                Ok(())
            }
            None => Err("none listed".to_owned()),
        },
    )
    .await?;
    Ok(found)
}

/// The operator end of `session_id`, which must answer 204.
async fn end(test: &TestHandle, api: &Api, session_id: &str) -> TestResult {
    let (status, body) = api
        .call(
            test.ctx(),
            Method::DELETE,
            &format!("/api/terminal/sessions/{session_id}"),
            None,
        )
        .await
        .or_fatal(test)?;
    if status == 204 {
        Ok(())
    } else {
        Err(test.fatal(format!(
            "end session {session_id}: {status}, want 204: {body}"
        )))
    }
}

/// The session's `terminal.end` since `since`, whatever its reason: an end that overtook the
/// stop keeps the agent's own.
async fn wait_any_end(
    test: &TestHandle,
    api: &Api,
    container_id: &str,
    since: &str,
) -> Result<serde_json::Value, Fatal> {
    let mut found = serde_json::Value::Null;
    eventually(
        test,
        INVENTORY_WAIT,
        "the session's terminal.end",
        async || {
            let mut events = terminal_audit(test, api, container_id, "terminal.end", since).await?;
            match events.pop() {
                Some(event) if events.is_empty() => {
                    found = event;
                    Ok(())
                }
                Some(_) => Err(format!("{} terminal.end records", events.len() + 1)),
                None => Err("none yet".to_owned()),
            }
        },
    )
    .await?;
    Ok(found)
}

/// Reads the socket to its end: the session's `exit` or `error`.
async fn read_to_end(test: &TestHandle, stream: &mut Stream) -> TestResult {
    stream
        .read_until(test.ctx(), SESSION_WS_TIMEOUT, |frame| {
            matches!(kind(frame), "exit" | "error").then_some(())
        })
        .await
        .or_fatal(test)
}

/// Go: `TestTerminal_StopLeavesNoShell`.
pub async fn stop_leaves_no_shell(test: TestHandle) -> TestResult {
    let svc = deploy_service(
        &test,
        "term-teardown-sleep",
        ALPINE_IMAGE,
        &DeployOpts {
            cmd: SLEEPER.split(' ').map(str::to_owned).collect(),
            ..DeployOpts::default()
        },
    )
    .await?;
    let container_id = wait_container_id(&test, &svc).await?;
    // Go's sessions start with the candidates /bin/ash then /bin/sh.
    let api = start_controller(
        &test,
        &ControllerOpts {
            extra_config: terminal_section(&["/bin/ash", "/bin/sh"], "10m", "0s"),
            ..ControllerOpts::default()
        },
    )
    .await?;
    start_agent(&test, &api, &cluster().manager).await?;
    wait_controller_has_container(&test, &api, &container_id).await?;

    // Each delay lands the stop at a different point of the negotiation, as far as the API can
    // place it: at once, during the exec create and attach, during the probe, after the shell.
    for delay in [0, 20, 100, 400].map(Duration::from_millis) {
        let name = format!("stop after {}", testenv::wait::go_duration(delay));
        test.run(&name, async |sub| {
            let since = audit_window().await;
            let mut stream = open_session(&sub, &api, &container_id).await?;
            let session_id = listed_session(&sub, &api, &container_id).await?;
            // A real elapsed window: it places the stop, and waits for nothing.
            tokio::time::sleep(delay).await;
            end(&sub, &api, &session_id).await?;
            read_to_end(&sub, &mut stream).await?;
            stream.close().await;
            let record = wait_any_end(&sub, &api, &container_id, &since).await?;
            let outcome = &terminal_outcome(&record)["processOutcome"];
            if *outcome != "exited" && *outcome != "not_started" {
                sub.error(format!(
                    "a stopped session's process is gone or never started: processOutcome {outcome}"
                ));
            }
            wait_only_sleeper(&sub, &container_id).await
        })
        .await;
    }

    // A program in the foreground does not read the end-of-transmission, so this one needs the
    // hangup that finds the session by its marker.
    test.run("stop with a foreground program", async |sub| {
        stop_with(&sub, &api, &container_id, "sleep 600\n", "sleep 600").await
    })
    .await;

    // QA-175: the shell exits on the end-of-transmission, but a job it backgrounded carries the
    // session's marker and outlives it, so the hangup goes out whether or not the shell exited.
    test.run("stop with a background job", async |sub| {
        stop_with(&sub, &api, &container_id, "sleep 601 &\n", "sleep 601").await
    })
    .await;
    Ok(())
}

/// Types `input` into a new session, waits for `command` to run, ends the session as an operator
/// and finds the shell exited and nothing but the sleeper left.
async fn stop_with(
    sub: &TestHandle,
    api: &Api,
    container_id: &str,
    input: &str,
    command: &str,
) -> TestResult {
    let since = audit_window().await;
    let mut stream = open_session(sub, api, container_id).await?;
    let started = expect_frame(sub, &mut stream, "started").await?;
    let session_id = started["sessionId"].as_str().unwrap_or_default().to_owned();
    type_input(sub, &mut stream, input).await?;
    eventually(
        sub,
        SHELL_GONE_WAIT,
        &format!("{command} running"),
        async || {
            let listed = commands(sub, container_id).await?;
            if listed.iter().any(|listed| listed == command) {
                Ok(())
            } else {
                Err(format!("processes: {listed:?}"))
            }
        },
    )
    .await?;
    end(sub, api, &session_id).await?;
    let exit = expect_frame(sub, &mut stream, "exit").await?;
    stream.close().await;
    if reason(&exit) != "ended_by_operator" {
        sub.error(format!("exit {}, want ended_by_operator", describe(&exit)));
    }
    let record = wait_end_reason(sub, api, container_id, &since, "ended_by_operator").await?;
    let outcome = &terminal_outcome(&record)["processOutcome"];
    if *outcome != "exited" {
        sub.error(format!("processOutcome {outcome}, want exited"));
    }
    wait_only_sleeper(sub, container_id).await
}
