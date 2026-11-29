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

//! Go: `internal/agent/termsession/teardown_test.go`.

use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use runhold_docker::{CallContext, ExecState};
use runhold_protocol::wire::{ProcessOutcome, TerminalEndPayload, TerminalStartParams};
use tokio::sync::{Notify, watch};
use tokio::time::Instant;

use super::{ASH_NOT_FOUND, FakeRunner, Frames, NO_SUCH_FILE};
use crate::engine::Failure;
use crate::terminal::teardown::hangup_script;
use crate::terminal::{SESSION_MARKER_ENV, Terminals, Timing};
use crate::test_support::wait_for;

/// A UUID, as the controller issues: the hangup refuses anything else.
const SESSION_ID: &str = "0f8fad5b-d9cb-469f-a165-70867728950e";

/// Go's `errFakeInspect`.
const INSPECT_FAILURE: &str = "exec inspect: daemon unavailable";

/// Go's `shortTiming`: every teardown well inside the test's wait, each wait long enough to hold
/// several polls.
fn short_timing() -> Timing {
    Timing {
        teardown: Duration::from_millis(500),
        final_inspect: Duration::from_millis(50),
        eot_grace: Duration::from_millis(50),
        hangup_grace: Duration::from_millis(50),
        exit_settle: Duration::from_millis(50),
        poll: Duration::from_millis(5),
        ..Timing::default()
    }
}

fn manager(runner: &FakeRunner) -> Terminals {
    Terminals::with_timing(Arc::new(runner.clone()), short_timing())
}

fn start(terminals: &Terminals, runner: &FakeRunner, params: TerminalStartParams) -> Frames {
    let frames = Frames::default();
    terminals.start(
        &CallContext::new(),
        SESSION_ID,
        "container-td",
        params,
        frames.outbound(runner.events()),
    );
    frames
}

/// Go's `teardownFixture`: one session, once its shell runs.
async fn fixture(runner: &FakeRunner) -> (Terminals, Frames) {
    let terminals = manager(runner);
    let frames = start(&terminals, runner, super::params(&["/bin/bash"]));
    frames.wait_started().await;
    (terminals, frames)
}

fn outcome(end: &TerminalEndPayload) -> (&str, ProcessOutcome, Option<i64>) {
    (
        end.reason.as_str(),
        end.process_outcome.clone(),
        end.exit_code,
    )
}

/// A gate a hook waits at until the test opens it.
fn gate() -> (Arc<Notify>, watch::Sender<bool>) {
    (Arc::new(Notify::new()), watch::Sender::new(false))
}

async fn opened(gate: &watch::Sender<bool>) {
    let _ = gate.subscribe().wait_for(|open| *open).await;
}

/// Go: `TestManager_Stop_ShellExitsOnEndOfTransmission`, the end as the portgen run encoded it.
/// Unlike Go, the hangup still goes out (QA-175): a job the shell backgrounded outlives it.
#[tokio::test]
async fn manager_stop_shell_exits_on_end_of_transmission() {
    let runner = FakeRunner::default();
    let (terminals, frames) = fixture(&runner).await;
    terminals.stop(SESSION_ID);
    let end = frames.end().await;
    assert_eq!(
        runhold_protocol::go_json::to_string(&end).expect("JSON"),
        format!(
            r#"{{"sessionId":"{SESSION_ID}","reason":"stopped","exitCode":0,"processOutcome":"exited"}}"#
        )
    );
    assert!(
        runner.stream("exec-1-/bin/bash").wrote(&[0x04]),
        "no end-of-transmission"
    );
    assert_eq!(
        runner.hangups().len(),
        1,
        "no hangup for what the exited shell left running"
    );
}

/// QA-175: a hangup that cannot be sent after the shell exited on end-of-input still reports the
/// shell's exit, the outcome of the process the session ran.
#[tokio::test]
async fn manager_stop_reports_the_exit_when_the_hangup_cannot_be_sent() {
    let runner = FakeRunner::default();
    runner.set_run_hook(Arc::new(|_| Box::pin(async { Ok(127) })));
    let (terminals, frames) = fixture(&runner).await;
    terminals.stop(SESSION_ID);
    let end = frames.end().await;
    assert_eq!(outcome(&end), ("stopped", ProcessOutcome::Exited, Some(0)));
}

/// Go: `TestManager_Stop_AfterTheSessionOutlivedTheBudget`
#[tokio::test]
async fn manager_stop_after_the_session_outlived_the_budget() {
    let runner = FakeRunner::default();
    runner.ignore_eot();
    runner.honor_cx();
    let opened = Instant::now();
    let (terminals, frames) = fixture(&runner).await;
    let outlived = short_timing().teardown + Duration::from_millis(100);
    tokio::time::sleep(outlived.saturating_sub(opened.elapsed())).await;
    terminals.stop(SESSION_ID);
    let end = frames.end().await;
    assert_eq!(
        (end.reason.as_str(), end.process_outcome.clone()),
        ("stopped", ProcessOutcome::Exited)
    );
    assert_eq!(
        runner.hangups().len(),
        1,
        "the one signal a shell ignoring EOT needs"
    );
}

/// Go: `TestManager_Stop_FinalInspectAfterTheDeadline`
#[tokio::test]
async fn manager_stop_final_inspect_after_the_deadline() {
    let runner = FakeRunner::default();
    runner.ignore_eot();
    let (terminals, frames) = fixture(&runner).await;
    let calls = Arc::new(AtomicUsize::new(0));
    runner.set_inspect_hook(Arc::new(move |cx: CallContext, _| {
        let calls = Arc::clone(&calls);
        Box::pin(async move {
            if calls.fetch_add(1, Ordering::SeqCst) == 0 {
                // The daemon is slow until the teardown's budget is gone.
                let why = cx.done().await;
                return Err(Failure::other(why.to_string()));
            }
            Ok(ExecState {
                running: false,
                exit_code: 129,
            })
        })
    }));
    terminals.stop(SESSION_ID);
    let end = frames.end().await;
    assert_eq!(
        outcome(&end),
        ("stopped", ProcessOutcome::Exited, Some(129))
    );
}

/// Go: `TestManager_Stop_SignalsAShellThatIgnoresEndOfTransmission`, and the hangup's script as
/// the portgen run printed it.
#[tokio::test]
async fn manager_stop_signals_a_shell_that_ignores_end_of_transmission() {
    let runner = FakeRunner::default();
    runner.ignore_eot();
    let (terminals, frames) = fixture(&runner).await;
    terminals.stop(SESSION_ID);
    let end = frames.end().await;
    assert_eq!(
        end.process_outcome,
        ProcessOutcome::Exited,
        "exited after the hangup"
    );
    let marker = format!("{SESSION_MARKER_ENV}={SESSION_ID}");
    assert_eq!(runner.envs(), [vec![marker]]);
    let script = "m='RUNHOLD_TERM_SESSION=0f8fad5b-d9cb-469f-a165-70867728950e'; for f in \
                  /proc/[0-9]*/environ; do case \"$(cat \"$f\" 2>/dev/null)\" in *\"$m\"*) \
                  p=${f#/proc/}; kill -HUP \"${p%/environ}\" 2>/dev/null;; esac; done; exit 0";
    assert_eq!(hangup_script(SESSION_ID), script);
    assert_eq!(
        runner.hangups(),
        [vec!["sh".to_owned(), "-c".to_owned(), script.to_owned()]]
    );
}

/// Go: `TestManager_Stop_ImageWithNoSh`
#[tokio::test]
async fn manager_stop_image_with_no_sh() {
    let answers: [Result<i64, &str>; 2] = [Err(NO_SUCH_FILE), Ok(127)];
    for answer in answers {
        let runner = FakeRunner::default();
        runner.ignore_eot();
        runner.set_run_hook(Arc::new(move |_| {
            Box::pin(async move { answer.map_err(Failure::other) })
        }));
        let (terminals, frames) = fixture(&runner).await;
        terminals.stop(SESSION_ID);
        let end = frames.end().await;
        assert_eq!(
            outcome(&end),
            ("stopped", ProcessOutcome::Running, None),
            "{answer:?}"
        );
    }
}

/// Go: `TestManager_Stop_FinalInspectFails`
#[tokio::test]
async fn manager_stop_final_inspect_fails() {
    let runner = FakeRunner::default();
    runner.ignore_eot();
    let (terminals, frames) = fixture(&runner).await;
    let signaled = Arc::new(Mutex::new(false));
    {
        let signaled = Arc::clone(&signaled);
        runner.set_run_hook(Arc::new(move |_| {
            *signaled.lock().expect("lock") = true;
            Box::pin(async { Ok(0) })
        }));
    }
    runner.set_inspect_hook(Arc::new(move |_, _| {
        let after = *signaled.lock().expect("lock");
        Box::pin(async move {
            if after {
                Err(Failure::other(INSPECT_FAILURE))
            } else {
                Ok(ExecState {
                    running: true,
                    exit_code: 0,
                })
            }
        })
    }));
    terminals.stop(SESSION_ID);
    let end = frames.end().await;
    assert_eq!(
        outcome(&end),
        ("stopped", ProcessOutcome::Undetermined, None)
    );
}

/// Go: `TestManager_Stop_TeardownDeadlineExpires`
#[tokio::test]
async fn manager_stop_teardown_deadline_expires() {
    let runner = FakeRunner::default();
    runner.ignore_eot();
    let (terminals, frames) = fixture(&runner).await;
    runner.set_inspect_hook(Arc::new(|cx: CallContext, _| {
        Box::pin(async move {
            let why = cx.done().await;
            Err(Failure::other(why.to_string()))
        })
    }));
    terminals.stop(SESSION_ID);
    let end = frames.end().await;
    assert_eq!(end.process_outcome, ProcessOutcome::Undetermined);
}

/// Go: `TestManager_Stop_BeforeTheExecExists`
#[tokio::test]
async fn manager_stop_before_the_exec_exists() {
    let runner = FakeRunner::default();
    runner.fail_start("/bin/ash", Failure::other(ASH_NOT_FOUND));
    let (reached, release) = gate();
    {
        let (reached, release) = (Arc::clone(&reached), release.clone());
        runner.before_start(Arc::new(move |argv: String| {
            let (reached, release) = (Arc::clone(&reached), release.clone());
            Box::pin(async move {
                if argv == "/bin/ash" {
                    reached.notify_one();
                    opened(&release).await;
                }
            })
        }));
    }
    let terminals = manager(&runner);
    let frames = start(
        &terminals,
        &runner,
        TerminalStartParams {
            candidates: vec!["/bin/ash".to_owned(), "/bin/bash".to_owned()],
            ..TerminalStartParams::default()
        },
    );
    reached.notified().await;
    terminals.stop(SESSION_ID);
    release.send_replace(true);
    let end = frames.end().await;
    assert_eq!(
        (end.reason.as_str(), end.process_outcome.clone()),
        ("stopped", ProcessOutcome::NotStarted)
    );
    assert_eq!(
        runner.calls(),
        ["/bin/ash"],
        "the stop came before /bin/bash"
    );
    assert!(
        frames.started().is_empty(),
        "started for a session stopped before any shell"
    );
}

/// Go: `TestManager_Stop_WhileTheExecIsCreated`
#[tokio::test]
async fn manager_stop_while_the_exec_is_created() {
    let runner = FakeRunner::default();
    let (reached, release) = gate();
    {
        let (reached, release) = (Arc::clone(&reached), release.clone());
        runner.before_start(Arc::new(move |_| {
            let (reached, release) = (Arc::clone(&reached), release.clone());
            Box::pin(async move {
                reached.notify_one();
                opened(&release).await;
            })
        }));
    }
    let terminals = manager(&runner);
    let frames = start(
        &terminals,
        &runner,
        TerminalStartParams {
            candidates: vec!["/bin/bash".to_owned()],
            ..TerminalStartParams::default()
        },
    );
    reached.notified().await;
    terminals.stop(SESSION_ID);
    release.send_replace(true);
    let end = frames.end().await;
    assert_eq!(
        (end.reason.as_str(), end.process_outcome.clone()),
        ("stopped", ProcessOutcome::Exited)
    );
    assert!(
        runner.stream("exec-1-/bin/bash").wrote(&[0x04]),
        "the shell that started after the stop was not torn down"
    );
    assert!(
        frames.started().is_empty(),
        "started for a session already asked to stop"
    );
}

async fn wait_forgotten(terminals: &Terminals) {
    wait_for("the session to be forgotten", || !terminals.has(SESSION_ID)).await;
}

/// Go: `TestManager_Stop_IsIdempotent`
#[tokio::test]
async fn manager_stop_is_idempotent() {
    let runner = FakeRunner::default();
    runner.ignore_eot();
    let (terminals, frames) = fixture(&runner).await;
    terminals.stop(SESSION_ID);
    terminals.stop(SESSION_ID);
    terminals.stop_all();
    frames.end().await;
    wait_forgotten(&terminals).await;
    let events = runner.events().all();
    assert_eq!(
        events.iter().filter(|event| *event == "eot").count(),
        1,
        "{events:?}"
    );
    assert_eq!(runner.hangups().len(), 1);
    assert_eq!(frames.ends().len(), 1);
}

/// Go: `TestManager_Stop_ReturnsWithoutWaitingOnDocker`
#[tokio::test]
async fn manager_stop_returns_without_waiting_on_docker() {
    let runner = FakeRunner::default();
    runner.ignore_eot();
    let (terminals, frames) = fixture(&runner).await;
    let (_, release) = gate();
    {
        let release = release.clone();
        runner.set_inspect_hook(Arc::new(move |_, _| {
            let release = release.clone();
            Box::pin(async move {
                opened(&release).await;
                Ok(ExecState::default())
            })
        }));
    }
    // Returning at all is the proof: the inspect waits for the release, which only this test
    // sends.
    terminals.stop(SESSION_ID);
    assert!(
        frames.last_end().is_none(),
        "ended while its teardown was blocked"
    );
    release.send_replace(true);
    frames.end().await;
}

/// Go: `TestManager_End_IsSentOnceAfterTheFinalInspect`
#[tokio::test]
async fn manager_end_is_sent_once_after_the_final_inspect() {
    let runner = FakeRunner::default();
    runner.ignore_eot();
    let (terminals, frames) = fixture(&runner).await;
    terminals.stop(SESSION_ID);
    frames.end().await;
    wait_forgotten(&terminals).await;
    let events = runner.events().all();
    assert_eq!(
        events.iter().filter(|event| *event == "end").count(),
        1,
        "{events:?}"
    );
    assert_eq!(events.last().map(String::as_str), Some("end"), "{events:?}");
    let hangup = events
        .iter()
        .position(|event| event == "hangup")
        .expect("a hangup");
    assert!(
        events[hangup..].iter().any(|event| event == "inspect"),
        "an inspect after the hangup: {events:?}"
    );
}

/// Go: `TestManager_Wait_LetsTeardownsFinish`
#[tokio::test]
async fn manager_wait_lets_teardowns_finish() {
    let runner = FakeRunner::default();
    runner.ignore_eot();
    let (terminals, frames) = fixture(&runner).await;
    let (_, release) = gate();
    {
        let release = release.clone();
        runner.set_inspect_hook(Arc::new(move |_, _| {
            let release = release.clone();
            Box::pin(async move {
                opened(&release).await;
                Ok(ExecState::default())
            })
        }));
    }
    terminals.stop_all();
    let expired = CallContext::new().with_timeout(Duration::from_millis(20));
    assert_eq!(
        terminals.wait(&expired).await,
        Err("wait for terminal sessions to end: context deadline exceeded".to_owned()),
        "returned while a teardown was blocked on the daemon"
    );
    release.send_replace(true);
    terminals
        .wait(&CallContext::new())
        .await
        .expect("the teardowns end");
    assert!(
        frames.last_end().is_some(),
        "Wait returned before the session sent its end"
    );
}
