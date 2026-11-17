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

//! Resumable terminal sessions (`test/integration/terminal_sessions_test.go`): detach and resume
//! with replay, attach fencing and takeover, ownership, the operator end, the audit contract, a
//! browser that stops reading, the idle timeout and controller shutdown, through the API and
//! the terminal socket alone.
//!
//! Two admin API tokens, as in Go: ownership is per identity, so `not_owner` needs two. Go's
//! shutdown case calls `srv.StopTerminal` in process; here the controller gets SIGTERM, whose
//! shutdown runs the same `StopTerminal` first, and its audit trail is read back from a second
//! controller started on the same database, since the first is gone by then.

use std::cell::{Cell, RefCell};
use std::collections::HashMap;
use std::time::Duration;

use serde_json::Value;
use testenv::api::Api;
use testenv::launcher::Auth;
use testenv::stream::{Route, Stream};
use testenv_core::redact::Secret;
use tokio::time::Instant;

use crate::docker::{ALPINE_IMAGE, create_stopped_container, wait_controller_has_container};
use crate::processes::{
    ControllerOpts, eventually, start_agent, start_controller, start_controller_process,
};
use crate::swarm::{DeployOpts, deploy_service, teardown_ctx, wait_container_id};
use crate::terminal::{
    OnTheWay, SESSION_WS_TIMEOUT, api_tokens, audit_window, check_agent_stopped, check_no_contents,
    check_search_finds_nothing, describe, end_session, error_code, expect_frame, kind, open,
    open_session, reason, session_state, sessions, terminal_audit, terminal_outcome,
    terminal_section, type_input, wait_end_reason, wait_output, wait_session_state,
};
use crate::testing::{Fatal, OrFatal as _, TestHandle, TestResult, cluster, swarm};

const OWNER_TOKEN: &str = "session-term-owner-tok";
const OTHER_TOKEN: &str = "session-term-other-tok";
const OWNER_ACTOR: &str = "term-owner";
const OTHER_ACTOR: &str = "term-other";

/// Go's `sessionIdleTimeout`: a deployment's `max_idle`, short enough to observe.
const IDLE_TIMEOUT: &str = "5s";

/// Go's `sessionInspectInterval`: paces the unrelated action driven while a reader is stuck.
const INSPECT_INTERVAL: Duration = Duration::from_millis(100);

/// Go's `sessionAckSettle`: a displaced attachment is told why only once it is caught up, so a
/// takeover racing the acknowledgement of its last frame would prove nothing.
const ACK_SETTLE: Duration = Duration::from_millis(250);

/// Go's `wire.TerminalTeardownBudget`: the agent's whole budget for ending a session.
const TEARDOWN_BUDGET: Duration = Duration::from_secs(4);

/// One identity's API.
struct Identities {
    owner: Api,
    other: Api,
}

/// The shared fixture: the controller's options (a restart reuses them), its identities and the
/// container every subtest shares.
struct Fixture {
    opts: ControllerOpts,
    apis: Identities,
    container_id: String,
}

/// Go's `sessionTerminalConfig` (`idle` `0s`), or the idle-timeout case's policy.
fn session_policy(idle: &str) -> String {
    terminal_section(&["/bin/sh"], "10m", idle)
}

/// Both identities of the controller at `api`.
fn identities(api: &Api) -> Identities {
    Identities {
        owner: api.clone().with_token(Secret::new(OWNER_TOKEN)),
        other: api.clone().with_token(Secret::new(OTHER_TOKEN)),
    }
}

/// Go's `sessionDialAttach`: re-attaches to `session_id` as `api`'s identity, naming the
/// attachment the caller believed it held, and claiming a live one with `takeover`.
async fn attach(
    test: &TestHandle,
    api: &Api,
    session_id: &str,
    previous_attachment: Option<&str>,
    takeover: Takeover,
) -> Result<Stream, Fatal> {
    let mut extra = Vec::new();
    if let Some(previous) = previous_attachment {
        extra.push(("previousAttachmentId", previous));
    }
    if takeover == Takeover::Claim {
        extra.push(("takeover", "true"));
    }
    let route = Route::TerminalSession {
        session_id: session_id.to_owned(),
    };
    open(test, api, route, &extra).await
}

/// Whether an attach claims an attachment another socket holds.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Takeover {
    Ask,
    Claim,
}

/// A frame's string field.
fn text<'frame>(frame: &'frame Value, field: &str) -> &'frame str {
    frame[field].as_str().unwrap_or_default()
}

/// Go: `TestTerminal_DetachedSessions`.
pub async fn detached_sessions(test: TestHandle) -> TestResult {
    let svc = deploy_service(
        &test,
        "session-term-sleep",
        ALPINE_IMAGE,
        &DeployOpts {
            cmd: vec!["sleep".to_owned(), "3600".to_owned()],
            ..DeployOpts::default()
        },
    )
    .await?;
    let container_id = wait_container_id(&test, &svc).await?;
    // Created before the agent starts, so its first inventory already lists it, stopped.
    let stopped_id =
        create_stopped_container(&test, swarm(), "session-term-stopped", HashMap::new()).await?;

    // The token files and the database outlive the first controller: the shutdown case starts a
    // second one on both. Dropped in a cleanup registered before any controller's, so after
    // every controller has stopped.
    let dir = tempfile::tempdir().or_fatal(&test)?;
    let auth = api_tokens(
        dir.path(),
        &[
            (OWNER_ACTOR, "admin", OWNER_TOKEN),
            (OTHER_ACTOR, "admin", OTHER_TOKEN),
        ],
    )
    .or_fatal(&test)?;
    let db_path = dir.path().join("runhold.db");
    test.cleanup(move || async move { drop(dir) });

    let opts = ControllerOpts {
        auth: auth.clone(),
        extra_config: session_policy("0s"),
        db_path: Some(db_path),
        ..ControllerOpts::default()
    };
    let (api, controller) = start_controller_process(&test, &opts).await?;
    let apis = identities(&api);
    start_agent(&test, &apis.owner, &cluster().manager).await?;
    wait_controller_has_container(&test, &apis.owner, &container_id).await?;
    let fix = Fixture {
        opts,
        apis,
        container_id,
    };

    test.run("detach_and_resume_replays_recent_output", async |sub| {
        detach_resume(&sub, &fix).await
    })
    .await;
    test.run("takeover_supersedes_the_live_attachment", async |sub| {
        takeover(&sub, &fix).await
    })
    .await;
    test.run("another_identity_cannot_attach", async |sub| {
        not_owner(&sub, &fix).await
    })
    .await;
    test.run(
        "end_session_exits_the_socket_and_records_the_stop",
        async |sub| end_session_case(&sub, &fix).await,
    )
    .await;
    test.run("end_after_the_teardown_budget_reads_exited", async |sub| {
        late_end(&sub, &fix).await
    })
    .await;
    test.run(
        "a_stopped_container_is_not_blamed_on_the_image",
        async |sub| stopped_container(&sub, &fix, &stopped_id).await,
    )
    .await;
    test.run(
        "audit_trail_covers_every_step_without_pty_contents",
        async |sub| audit_trail(&sub, &fix).await,
    )
    .await;
    test.run(
        "slow_reader_detaches_without_blocking_the_agent",
        async |sub| slow_reader(&sub, &fix).await,
    )
    .await;
    test.run("idle_timeout_ends_the_session", async |sub| {
        idle_timeout(&sub, &auth, &fix.container_id).await
    })
    .await;
    // Last on purpose: it stops the shared controller.
    test.run("controller_shutdown_ends_live_sessions", async |sub| {
        controller_shutdown(&sub, &fix, &controller).await
    })
    .await;
    Ok(())
}

/// Closing the socket detaches rather than kills, and reattaching with the previous attachment
/// replays what the terminal missed.
async fn detach_resume(test: &TestHandle, fix: &Fixture) -> TestResult {
    const MARKER: &str = "session-resume-marker";
    let owner = &fix.apis.owner;
    let mut stream = open_session(test, owner, &fix.container_id).await?;
    let started = expect_frame(test, &mut stream, "started").await?;
    let (session_id, attachment_id) = (text(&started, "sessionId"), text(&started, "attachmentId"));
    if session_id.is_empty() || attachment_id.is_empty() {
        return Err(test.fatal(format!("started {} names no session", describe(&started))));
    }
    if started["shell"] != "/bin/sh" {
        test.error(format!("shell {}, want /bin/sh", started["shell"]));
    }
    type_input(test, &mut stream, &format!("echo {MARKER}\n")).await?;
    wait_output(test, &mut stream, MARKER, OnTheWay::AnyLive).await?;
    stream.close().await;

    let mut resumed = attach(test, owner, session_id, Some(attachment_id), Takeover::Ask).await?;
    let attached = expect_frame(test, &mut resumed, "attached").await?;
    if text(&attached, "sessionId") != session_id {
        test.error("resume must keep the same session");
    }
    if text(&attached, "attachmentId") == attachment_id {
        test.error("each attach is a new attachment");
    }
    if attached["shell"] != "/bin/sh" {
        test.error(format!(
            "attached shell {}, want /bin/sh",
            attached["shell"]
        ));
    }
    if attached["replayTruncated"] == true {
        test.error("a few lines cannot overrun the 256 KiB log");
    }
    let replay = wait_output(test, &mut resumed, MARKER, OnTheWay::AnyLive).await?;
    if !replay.contains(MARKER) {
        test.error("the resumed attachment must replay the buffered output");
    }
    end_session(test, owner, &fix.container_id, session_id).await?;
    resumed.close().await;
    Ok(())
}

/// A second connection is refused unless it says takeover, the displaced socket is told why, and
/// a retry naming the aborted attachment learns the reason instead of attaching.
async fn takeover(test: &TestHandle, fix: &Fixture) -> TestResult {
    const MARKER: &str = "session-takeover-ready";
    let owner = &fix.apis.owner;
    let mut first = open_session(test, owner, &fix.container_id).await?;
    let started = expect_frame(test, &mut first, "started").await?;
    let (session_id, attachment_id) = (text(&started, "sessionId"), text(&started, "attachmentId"));

    // Quiesce the stream before displacing this attachment (see ACK_SETTLE).
    type_input(test, &mut first, &format!("echo {MARKER}\n")).await?;
    wait_output(test, &mut first, MARKER, OnTheWay::AnyLive).await?;
    // A real elapsed window: it waits for the acknowledgement Go's test waits for.
    tokio::time::sleep(ACK_SETTLE).await;

    let mut blocked = attach(test, owner, session_id, None, Takeover::Ask).await?;
    let refused = expect_frame(test, &mut blocked, "error").await?;
    blocked.close().await;
    if error_code(&refused) != "already_attached" {
        test.error(format!(
            "second attach {}, want already_attached",
            describe(&refused)
        ));
    }

    let mut taker = attach(test, owner, session_id, None, Takeover::Claim).await?;
    let attached = expect_frame(test, &mut taker, "attached").await?;
    if text(&attached, "sessionId") != session_id {
        test.error("the takeover must attach to the same session");
    }
    let superseded = expect_frame(test, &mut first, "exit").await?;
    first.close().await;
    if reason(&superseded) != "superseded" {
        test.error(format!(
            "the displaced socket must be told why: {}",
            describe(&superseded)
        ));
    }

    let mut stale = attach(test, owner, session_id, Some(attachment_id), Takeover::Ask).await?;
    let stale_error = expect_frame(test, &mut stale, "error").await?;
    stale.close().await;
    if error_code(&stale_error) != "superseded" {
        test.error(format!(
            "a retry with the aborted attachment must learn why it was aborted: {}",
            describe(&stale_error)
        ));
    }
    end_session(test, owner, &fix.container_id, session_id).await?;
    taker.close().await;
    Ok(())
}

/// Another admin sees the session and may end it, but cannot attach to it, not even with
/// takeover.
async fn not_owner(test: &TestHandle, fix: &Fixture) -> TestResult {
    let mut stream = open_session(test, &fix.apis.owner, &fix.container_id).await?;
    let started = expect_frame(test, &mut stream, "started").await?;
    let session_id = text(&started, "sessionId");

    let mut other = attach(test, &fix.apis.other, session_id, None, Takeover::Claim).await?;
    let refused = expect_frame(test, &mut other, "error").await?;
    other.close().await;
    if error_code(&refused) != "not_owner" {
        test.error(format!(
            "takeover must not cross identities: {}",
            describe(&refused)
        ));
    }
    let listed = sessions(test, &fix.apis.other).await.or_fatal(test)?;
    if !listed.iter().any(|item| item.session_id == session_id) {
        test.error("ownership limits who may attach, not who may see the session");
    }
    // Any admin may end a session they cannot attach to: an abandoned one stays recoverable.
    end_session(test, &fix.apis.other, &fix.container_id, session_id).await?;
    let exit = expect_frame(test, &mut stream, "exit").await?;
    stream.close().await;
    if reason(&exit) != "ended_by_operator" {
        test.error(format!("exit {}, want ended_by_operator", describe(&exit)));
    }
    Ok(())
}

/// The operator end: the attached socket exits with `ended_by_operator`, and the audit trail
/// records the request and the end the agent confirmed.
async fn end_session_case(test: &TestHandle, fix: &Fixture) -> TestResult {
    let since = audit_window().await;
    let owner = &fix.apis.owner;
    let mut stream = open_session(test, owner, &fix.container_id).await?;
    let started = expect_frame(test, &mut stream, "started").await?;
    let session_id = text(&started, "sessionId");
    end_session(test, owner, &fix.container_id, session_id).await?;
    let exit = expect_frame(test, &mut stream, "exit").await?;
    stream.close().await;
    if reason(&exit) != "ended_by_operator" {
        test.error(format!("exit {}, want ended_by_operator", describe(&exit)));
    }
    // The shell at its prompt exits on the end-of-transmission the agent sends.
    let end = wait_end_reason(test, owner, &fix.container_id, &since, "ended_by_operator").await?;
    check_agent_stopped(test, &end);

    // terminal.end_requested names no session in the API either; the window is this subtest's.
    let requests = terminal_audit(
        test,
        owner,
        &fix.container_id,
        "terminal.end_requested",
        &since,
    )
    .await
    .or_fatal(test)?;
    match requests.as_slice() {
        [request] if request["actor"] == OWNER_ACTOR => {}
        [request] => test.error(format!(
            "end_requested actor {}, want {OWNER_ACTOR}",
            request["actor"]
        )),
        _ => test.error(format!(
            "the caller who asked must be recorded once: {} records",
            requests.len()
        )),
    }
    Ok(())
}

/// A detached session ended after the agent's whole teardown budget has passed is still seen to
/// exit: the budget is the end's, not the session's.
async fn late_end(test: &TestHandle, fix: &Fixture) -> TestResult {
    let since = audit_window().await;
    let owner = &fix.apis.owner;
    let opened = Instant::now();
    let mut stream = open_session(test, owner, &fix.container_id).await?;
    let started = expect_frame(test, &mut stream, "started").await?;
    let session_id = text(&started, "sessionId").to_owned();
    // Detached, as an operator who closed the tab and ended the session later from the list.
    stream.close().await;
    wait_session_state(test, owner, &session_id, "detached").await?;
    // A real elapsed window: the session must outlive the teardown budget before it is ended.
    tokio::time::sleep_until(opened + TEARDOWN_BUDGET + Duration::from_secs(1)).await;
    end_session(test, owner, &fix.container_id, &session_id).await?;
    let end = wait_end_reason(test, owner, &fix.container_id, &since, "ended_by_operator").await?;
    check_agent_stopped(test, &end);
    Ok(())
}

/// A terminal into a container that is not running fails with `conflict`, not a missing shell.
async fn stopped_container(test: &TestHandle, fix: &Fixture, stopped_id: &str) -> TestResult {
    let mut stream = open_session(test, &fix.apis.owner, stopped_id).await?;
    let last = stream
        .read_until(test.ctx(), SESSION_WS_TIMEOUT, |frame| {
            matches!(kind(frame), "exit" | "error").then(|| frame.clone())
        })
        .await
        .or_fatal(test)?;
    stream.close().await;
    if kind(&last) != "error" {
        return Err(test.fatal(format!(
            "a stopped container cannot run a session: {}",
            describe(&last)
        )));
    }
    if error_code(&last) != "conflict" {
        test.error(format!("error {}, want conflict", describe(&last)));
    }
    if last["tried"]
        .as_array()
        .is_some_and(|tried| !tried.is_empty())
    {
        test.error("no shell was probed, so none may be listed as missing");
    }
    Ok(())
}

/// Every step of a session's life is recorded, and nothing that traveled over the PTY is.
async fn audit_trail(test: &TestHandle, fix: &Fixture) -> TestResult {
    // Typed over stdin, never passed in the start's params, which are recorded legitimately.
    const MARKER: &str = "session-audit-secret-marker";
    let since = audit_window().await;
    let owner = &fix.apis.owner;
    let mut stream = open_session(test, owner, &fix.container_id).await?;
    let started = expect_frame(test, &mut stream, "started").await?;
    let (session_id, attachment_id) = (text(&started, "sessionId"), text(&started, "attachmentId"));
    type_input(test, &mut stream, &format!("echo {MARKER}\n")).await?;
    wait_output(test, &mut stream, MARKER, OnTheWay::AnyLive).await?;
    stream.close().await;
    // A resume that overtook the detach would be one attach and no terminal.detach at all.
    wait_session_state(test, owner, session_id, "detached").await?;
    let mut resumed = attach(test, owner, session_id, Some(attachment_id), Takeover::Ask).await?;
    expect_frame(test, &mut resumed, "attached").await?;
    end_session(test, owner, &fix.container_id, session_id).await?;
    resumed.close().await;

    // Presence, not order: some steps go through the manager's audit queue. The API names no
    // session on any of them, so the window (each earlier subtest waited for its own end) is
    // what scopes them to this one.
    for action in [
        "terminal.start",
        "terminal.detach",
        "terminal.attach",
        "terminal.end_requested",
        "terminal.end",
    ] {
        let mut events = Vec::new();
        eventually(
            test,
            crate::processes::INVENTORY_WAIT,
            &format!("at least one {action} audit record for session {session_id}"),
            async || {
                events = terminal_audit(test, owner, &fix.container_id, action, &since).await?;
                if events.is_empty() {
                    Err("none yet".to_owned())
                } else {
                    Ok(())
                }
            },
        )
        .await?;
        for event in &events {
            check_no_contents(test, event, MARKER);
        }
    }
    check_search_finds_nothing(test, owner, MARKER).await
}

/// A browser that stops reading while output floods costs its own attachment and nothing else
/// on that agent.
async fn slow_reader(test: &TestHandle, fix: &Fixture) -> TestResult {
    let since = audit_window().await;
    let owner = &fix.apis.owner;
    let mut stream = open_session(test, owner, &fix.container_id).await?;
    let started = expect_frame(test, &mut stream, "started").await?;
    let session_id = text(&started, "sessionId").to_owned();
    // From here the socket is never read again: yes(1) outruns the 256 KiB output log within
    // seconds, so the attachment falls out of the replay window.
    type_input(test, &mut stream, "yes session-slow-reader\n").await?;

    // Unrelated work through the same agent, for as long as the reader is stuck: only an
    // overlapping call shows that a saturated terminal sink never delays another action.
    let detached = Cell::new(false);
    let inspect_failure = RefCell::new(None::<String>);
    let inspect_path = format!("/api/containers/{}/inspect", fix.container_id);
    let inspect = async {
        while !detached.get() {
            tokio::time::sleep(INSPECT_INTERVAL).await;
            if detached.get() {
                break;
            }
            match owner.get_status(test.ctx(), &inspect_path).await {
                Ok(200) => {}
                Ok(status) => {
                    *inspect_failure.borrow_mut() = Some(format!("inspect status {status}"));
                    break;
                }
                Err(error) => {
                    *inspect_failure.borrow_mut() = Some(error);
                    break;
                }
            }
        }
    };
    // Go waits for terminal.detach with reason slow_client; the API serves the detach without
    // its reason, so the record is waited for by its event, and the cause is this socket alone,
    // still open and never read.
    let detach = async {
        let waited = eventually(
            test,
            crate::processes::INVENTORY_WAIT,
            "a terminal.detach audit record for the stuck reader",
            async || {
                let events =
                    terminal_audit(test, owner, &fix.container_id, "terminal.detach", &since)
                        .await?;
                if events
                    .iter()
                    .any(|event| terminal_outcome(event)["event"] == "detach")
                {
                    Ok(())
                } else {
                    Err("none yet".to_owned())
                }
            },
        )
        .await;
        detached.set(true);
        waited
    };
    let (waited, ()) = tokio::join!(detach, inspect);
    waited?;
    if let Some(failure) = inspect_failure.take() {
        test.error(format!(
            "an unrelated action must keep completing while a terminal reader is stuck: {failure}"
        ));
    }
    let state = session_state(test, owner, &session_id)
        .await
        .or_fatal(test)?;
    if state != "detached" {
        // The reason it ends with, when it does, says which side gave up.
        let ended = wait_end_reason_any(test, owner, &fix.container_id, &since).await;
        return Err(test.fatal(format!(
            "a dropped reader detaches its session, it does not end it: state {state:?}, \
             end reasons {ended}"
        )));
    }
    if let Err(failure) = end_session(test, owner, &fix.container_id, &session_id).await {
        // A session that began ending between the state read and the DELETE: its end reason
        // says which side ended it.
        let ended = wait_end_reason_any(test, owner, &fix.container_id, &since).await;
        test.error(format!("end reasons after the failed end: {ended}"));
        return Err(failure);
    }
    stream.close().await;
    Ok(())
}

/// The reasons of the `terminal.end` records since `since`, once one has landed, for a failure
/// message; what went wrong reading them, otherwise.
async fn wait_end_reason_any(
    test: &TestHandle,
    api: &Api,
    container_id: &str,
    since: &str,
) -> String {
    let mut reasons = String::new();
    let waited = eventually(
        test,
        crate::processes::INVENTORY_WAIT,
        "a terminal.end record",
        async || {
            let events = terminal_audit(test, api, container_id, "terminal.end", since).await?;
            if events.is_empty() {
                return Err("none yet".to_owned());
            }
            let found: Vec<String> = events
                .iter()
                .map(|event| {
                    let outcome = terminal_outcome(event);
                    format!(
                        "{} (processOutcome {})",
                        outcome["endReason"], outcome["processOutcome"]
                    )
                })
                .collect();
            reasons = found.join(", ");
            Ok(())
        },
    )
    .await;
    match waited {
        Ok(()) => reasons,
        Err(_) => "none recorded".to_owned(),
    }
}

/// `max_idle` on a controller of its own: the policy is load-time configuration.
async fn idle_timeout(test: &TestHandle, auth: &Auth, container_id: &str) -> TestResult {
    let api = start_controller(
        test,
        &ControllerOpts {
            auth: auth.clone(),
            extra_config: session_policy(IDLE_TIMEOUT),
            ..ControllerOpts::default()
        },
    )
    .await?;
    let owner = identities(&api).owner;
    start_agent(test, &owner, &cluster().manager).await?;
    wait_controller_has_container(test, &owner, container_id).await?;
    let since = audit_window().await;
    let mut stream = open_session(test, &owner, container_id).await?;
    let started = expect_frame(test, &mut stream, "started").await?;
    if text(&started, "sessionId").is_empty() {
        test.error("started names no session");
    }
    // Nothing is typed: idle is measured from the attach, so the session ends on its own.
    let exit = expect_frame(test, &mut stream, "exit").await?;
    stream.close().await;
    if reason(&exit) != "idle_timeout" {
        test.error(format!("exit {}, want idle_timeout", describe(&exit)));
    }
    wait_end_reason(test, &owner, container_id, &since, "idle_timeout").await?;
    Ok(())
}

/// Every live session is ended through the agent before the controller forgets it, and the
/// record says the agent confirmed the stop.
async fn controller_shutdown(
    test: &TestHandle,
    fix: &Fixture,
    controller: &testenv::launcher::Process,
) -> TestResult {
    let mut stream = open_session(test, &fix.apis.owner, &fix.container_id).await?;
    let started = expect_frame(test, &mut stream, "started").await?;
    if text(&started, "sessionId").is_empty() {
        test.error("started names no session");
    }
    let since = audit_window().await;
    // SIGTERM: cmd/controller's shutdown ends the terminal sessions first, within its own 10 s
    // budget, the one Go's test hands StopTerminal.
    controller.stop(&teardown_ctx()).await.or_fatal(test)?;
    let exit = expect_frame(test, &mut stream, "exit").await?;
    stream.close().await;
    if reason(&exit) != "controller_shutdown" {
        test.error(format!(
            "exit {}, want controller_shutdown",
            describe(&exit)
        ));
    }
    // The trail the first controller drained before it exited, read by a second on its database.
    let restarted = start_controller(test, &fix.opts).await?;
    let owner = identities(&restarted).owner;
    let end = wait_end_reason(
        test,
        &owner,
        &fix.container_id,
        &since,
        "controller_shutdown",
    )
    .await?;
    check_agent_stopped(test, &end);
    Ok(())
}
