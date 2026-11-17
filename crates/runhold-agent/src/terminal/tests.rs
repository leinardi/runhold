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

//! Go: `internal/agent/termsession/termsession_test.go`; the teardown's tests are in `teardown`.

mod teardown;

use std::collections::HashMap;
use std::pin::Pin;
use std::sync::{Arc, Mutex};
use std::task::{Context, Poll};
use std::time::Duration;

use futures_util::future::BoxFuture;
use runhold_docker::{CallContext, ErrorKind, ExecOptions, ExecState};
use runhold_protocol::wire::{
    ErrorCode, Message, ProcessOutcome, TerminalEndPayload, TerminalOutputPayload,
    TerminalShellProbe, TerminalStartParams, TerminalStartedPayload,
};
use tokio::io::{AsyncRead, AsyncWrite, ReadBuf};
use tokio::sync::{mpsc, oneshot};

use super::{ExecIo, ExecRunner, Started, Terminals};
use crate::engine::Failure;
use crate::outbound::Outbound;
use crate::test_support::wait_for;

/// Go's `errFakeAshNotFound`.
const ASH_NOT_FOUND: &str =
    "OCI runtime exec failed: exec: \"/bin/ash\": executable file not found in $PATH";
/// Go's `errFakeNoSuchFile`.
const NO_SUCH_FILE: &str = "no such file or directory";
/// Go's `errDaemon`.
const DAEMON: &str = "daemon: something unexpected";

type Chunk = (Vec<u8>, oneshot::Sender<()>);
type ShellHook = Box<dyn Fn(&[u8]) + Send>;

/// The test's side of a fake exec connection (Go's `fakeStream`). Reads are an `io.Pipe`: a push
/// returns once the session has read all of it, possibly over several reads. Closing ends the
/// session's reads with end-of-file, as a process exiting does.
#[derive(Clone)]
pub(super) struct FakeStream(Arc<StreamState>);

struct StreamState {
    sender: Mutex<Option<mpsc::UnboundedSender<Chunk>>>,
    writes: Mutex<Vec<Vec<u8>>>,
    /// The fake shell reading its input.
    on_write: Mutex<Option<ShellHook>>,
}

impl FakeStream {
    fn new() -> (Self, FakeIo) {
        let (sender, receiver) = mpsc::unbounded_channel();
        let stream = Self(Arc::new(StreamState {
            sender: Mutex::new(Some(sender)),
            writes: Mutex::default(),
            on_write: Mutex::default(),
        }));
        let io = FakeIo {
            chunks: receiver,
            current: None,
            state: Arc::clone(&stream.0),
        };
        (stream, io)
    }

    /// Writes `data` for the session to read, and waits until it has read all of it.
    pub(super) async fn push(&self, data: &[u8]) {
        let (read, all_read) = oneshot::channel();
        let sender = self.0.sender.lock().expect("lock").clone();
        if let Some(sender) = sender
            && sender.send((data.to_vec(), read)).is_ok()
        {
            let _ = all_read.await;
        }
    }

    /// Writes every chunk before the session can read any, then waits until it has read them
    /// all: the later chunks are already there when the first read returns, whatever the
    /// scheduling.
    pub(super) async fn push_together(&self, chunks: &[&[u8]]) {
        let sender = self.0.sender.lock().expect("lock").clone();
        let Some(sender) = sender else { return };
        let mut reads = Vec::new();
        for chunk in chunks {
            let (read, all_read) = oneshot::channel();
            if sender.send((chunk.to_vec(), read)).is_err() {
                return;
            }
            reads.push(all_read);
        }
        for all_read in reads {
            let _ = all_read.await;
        }
    }

    /// The process's end: the session reads end-of-file.
    pub(super) fn close(&self) {
        self.0.sender.lock().expect("lock").take();
    }

    pub(super) fn wrote(&self, data: &[u8]) -> bool {
        self.0
            .writes
            .lock()
            .expect("lock")
            .iter()
            .any(|write| write == data)
    }

    fn write_count(&self) -> usize {
        self.0.writes.lock().expect("lock").len()
    }
}

/// The session's side of a fake exec connection.
struct FakeIo {
    chunks: mpsc::UnboundedReceiver<Chunk>,
    current: Option<(Vec<u8>, usize, oneshot::Sender<()>)>,
    state: Arc<StreamState>,
}

impl AsyncRead for FakeIo {
    fn poll_read(
        mut self: Pin<&mut Self>,
        context: &mut Context<'_>,
        buffer: &mut ReadBuf<'_>,
    ) -> Poll<std::io::Result<()>> {
        if self.current.is_none() {
            match self.chunks.poll_recv(context) {
                Poll::Ready(Some((data, read))) => self.current = Some((data, 0, read)),
                Poll::Ready(None) => return Poll::Ready(Ok(())),
                Poll::Pending => return Poll::Pending,
            }
        }
        let Some((data, offset, _)) = self.current.as_mut() else {
            return Poll::Ready(Ok(()));
        };
        let count = buffer.remaining().min(data.len() - *offset);
        buffer.put_slice(&data[*offset..*offset + count]);
        *offset += count;
        if *offset == data.len()
            && let Some((_, _, read)) = self.current.take()
        {
            let _ = read.send(());
        }
        Poll::Ready(Ok(()))
    }
}

impl AsyncWrite for FakeIo {
    fn poll_write(
        self: Pin<&mut Self>,
        _context: &mut Context<'_>,
        data: &[u8],
    ) -> Poll<std::io::Result<usize>> {
        self.state.writes.lock().expect("lock").push(data.to_vec());
        if let Some(on_write) = self.state.on_write.lock().expect("lock").as_ref() {
            on_write(data);
        }
        Poll::Ready(Ok(data.len()))
    }

    fn poll_flush(self: Pin<&mut Self>, _context: &mut Context<'_>) -> Poll<std::io::Result<()>> {
        Poll::Ready(Ok(()))
    }

    fn poll_shutdown(
        self: Pin<&mut Self>,
        _context: &mut Context<'_>,
    ) -> Poll<std::io::Result<()>> {
        Poll::Ready(Ok(()))
    }
}

type InspectHook = Arc<
    dyn Fn(CallContext, String) -> BoxFuture<'static, Result<ExecState, Failure>> + Send + Sync,
>;
type RunHook = Arc<dyn Fn(CallContext) -> BoxFuture<'static, Result<i64, Failure>> + Send + Sync>;
type StartGate = Arc<dyn Fn(String) -> BoxFuture<'static, ()> + Send + Sync>;

/// One ordered record of what the session asked of the engine and the frames it sent.
#[derive(Clone, Default)]
pub(super) struct Events(Arc<Mutex<Vec<String>>>);

impl Events {
    fn add(&self, event: &str) {
        self.0.lock().expect("lock").push(event.to_owned());
    }

    pub(super) fn all(&self) -> Vec<String> {
        self.0.lock().expect("lock").clone()
    }
}

/// Go's `fakeRunner`. Its shell behaves as one at a prompt: end-of-transmission makes it exit 0
/// and closes its stream; `ignore_eot` makes it the shell a teardown has to signal.
#[derive(Clone, Default)]
pub(super) struct FakeRunner(Arc<RunnerState>);

#[derive(Default)]
pub(super) struct RunnerState {
    inner: Mutex<Runner>,
    pub(super) events: Events,
}

#[derive(Default)]
struct Runner {
    start_errors: HashMap<String, Failure>,
    exited: HashMap<String, i64>,
    start_argvs: Vec<Vec<String>>,
    start_envs: Vec<Vec<String>>,
    resizes: Vec<(String, u32, u32)>,
    streams: HashMap<String, FakeStream>,
    exec_seq: usize,
    ignore_eot: bool,
    honor_cx: bool,
    before_start: Option<StartGate>,
    inspect_hook: Option<InspectHook>,
    run_hook: Option<RunHook>,
    runs: Vec<Vec<String>>,
}

impl FakeRunner {
    fn with<T>(&self, change: impl FnOnce(&mut Runner) -> T) -> T {
        change(&mut self.0.inner.lock().expect("lock"))
    }

    pub(super) fn fail_start(&self, argv: &str, failure: Failure) {
        self.with(|runner| runner.start_errors.insert(argv.to_owned(), failure));
    }

    pub(super) fn set_exited(&self, exec_id: &str, exit_code: i64) {
        self.with(|runner| runner.exited.insert(exec_id.to_owned(), exit_code));
    }

    pub(super) fn ignore_eot(&self) {
        self.with(|runner| runner.ignore_eot = true);
    }

    pub(super) fn honor_cx(&self) {
        self.with(|runner| runner.honor_cx = true);
    }

    pub(super) fn before_start(&self, gate: StartGate) {
        self.with(|runner| runner.before_start = Some(gate));
    }

    pub(super) fn set_inspect_hook(&self, hook: InspectHook) {
        self.with(|runner| runner.inspect_hook = Some(hook));
    }

    pub(super) fn set_run_hook(&self, hook: RunHook) {
        self.with(|runner| runner.run_hook = Some(hook));
    }

    /// The commands started, each argv space-joined, in order.
    pub(super) fn calls(&self) -> Vec<String> {
        self.with(|runner| {
            runner
                .start_argvs
                .iter()
                .map(|argv| argv.join(" "))
                .collect()
        })
    }

    fn last_argv(&self) -> Vec<String> {
        self.with(|runner| runner.start_argvs.last().cloned().unwrap_or_default())
    }

    pub(super) fn envs(&self) -> Vec<Vec<String>> {
        self.with(|runner| runner.start_envs.clone())
    }

    fn resizes(&self) -> Vec<(String, u32, u32)> {
        self.with(|runner| runner.resizes.clone())
    }

    pub(super) fn hangups(&self) -> Vec<Vec<String>> {
        self.with(|runner| runner.runs.clone())
    }

    pub(super) fn stream(&self, exec_id: &str) -> FakeStream {
        self.with(|runner| runner.streams.get(exec_id).cloned())
            .unwrap_or_else(|| panic!("no fake stream for {exec_id:?}"))
    }

    pub(super) fn events(&self) -> Events {
        self.0.events.clone()
    }

    /// Every exec has finished with `exit_code`: a hangup that reached them all.
    fn exit_all(&self, exit_code: i64) {
        self.with(|runner| {
            let ids: Vec<String> = runner.streams.keys().cloned().collect();
            for id in ids {
                runner.exited.insert(id, exit_code);
            }
        });
    }

    /// The fake shell reading its input (`shellRead`).
    fn shell_read(&self, exec_id: &str, stream: &FakeStream, data: &[u8]) {
        if data != [0x04] {
            return;
        }
        self.0.events.add("eot");
        if self.with(|runner| runner.ignore_eot) {
            return;
        }
        self.set_exited(exec_id, 0);
        stream.close();
    }
}

impl ExecRunner for FakeRunner {
    fn exec_start<'call>(
        &'call self,
        _cx: &'call CallContext,
        _container: &'call str,
        options: &'call ExecOptions,
    ) -> BoxFuture<'call, Result<Started, Failure>> {
        Box::pin(async move {
            let key = options.cmd.join(" ");
            if let Some(gate) = self.with(|runner| runner.before_start.clone()) {
                gate(key.clone()).await;
            }
            let failure = self.with(|runner| {
                runner.start_argvs.push(options.cmd.clone());
                runner.start_envs.push(options.env.clone());
                runner.start_errors.get(&key).cloned()
            });
            if let Some(failure) = failure {
                return Err(failure);
            }
            let (stream, io) = FakeStream::new();
            let exec_id = self.with(|runner| {
                runner.exec_seq += 1;
                let exec_id = format!("exec-{}-{key}", runner.exec_seq);
                runner.streams.insert(exec_id.clone(), stream.clone());
                exec_id
            });
            let (runner, shell, id) = (self.clone(), stream.clone(), exec_id.clone());
            *stream.0.on_write.lock().expect("lock") = Some(Box::new(move |data: &[u8]| {
                runner.shell_read(&id, &shell, data);
            }));
            Ok((Box::new(io) as Box<dyn ExecIo>, exec_id))
        })
    }

    fn exec_resize<'call>(
        &'call self,
        _cx: &'call CallContext,
        exec_id: &'call str,
        cols: u32,
        rows: u32,
    ) -> BoxFuture<'call, Result<(), Failure>> {
        Box::pin(async move {
            self.with(|runner| runner.resizes.push((exec_id.to_owned(), cols, rows)));
            Ok(())
        })
    }

    fn exec_inspect<'call>(
        &'call self,
        cx: &'call CallContext,
        exec_id: &'call str,
    ) -> BoxFuture<'call, Result<ExecState, Failure>> {
        Box::pin(async move {
            self.0.events.add("inspect");
            let (hook, honor_cx) =
                self.with(|runner| (runner.inspect_hook.clone(), runner.honor_cx));
            if honor_cx && let Some(why) = cx.err() {
                return Err(Failure::other(format!("exec inspect: {why}")));
            }
            if let Some(hook) = hook {
                return hook(cx.clone(), exec_id.to_owned()).await;
            }
            Ok(self.with(|runner| match runner.exited.get(exec_id) {
                Some(&exit_code) => ExecState {
                    running: false,
                    exit_code,
                },
                None => ExecState {
                    running: true,
                    exit_code: 0,
                },
            }))
        })
    }

    fn exec_run<'call>(
        &'call self,
        cx: &'call CallContext,
        _container: &'call str,
        cmd: &'call [String],
    ) -> BoxFuture<'call, Result<i64, Failure>> {
        Box::pin(async move {
            let hook = self.with(|runner| {
                runner.runs.push(cmd.to_vec());
                runner.run_hook.clone()
            });
            self.0.events.add("hangup");
            if let Some(hook) = hook {
                return hook(cx.clone()).await;
            }
            self.exit_all(0);
            Ok(0)
        })
    }
}

/// Go's `frameRecorder`: the terminal frames sent, an `end` event logged with each end.
#[derive(Clone, Default)]
pub(super) struct Frames {
    started: Arc<Mutex<Vec<TerminalStartedPayload>>>,
    output: Arc<Mutex<Vec<TerminalOutputPayload>>>,
    ends: Arc<Mutex<Vec<TerminalEndPayload>>>,
}

impl Frames {
    pub(super) fn outbound(&self, events: Events) -> Outbound {
        let frames = self.clone();
        Outbound::new(move |message| {
            if let Message::TerminalStarted(started) = message {
                frames.started.lock().expect("lock").push(started);
            } else if let Message::TerminalOutput(output) = message {
                frames.output.lock().expect("lock").push(output);
            } else if let Message::TerminalEnd(end) = message {
                frames.ends.lock().expect("lock").push(end);
                events.add("end");
            }
            Box::pin(async { Ok(()) })
        })
    }

    pub(super) fn started(&self) -> Vec<TerminalStartedPayload> {
        self.started.lock().expect("lock").clone()
    }

    fn output(&self) -> Vec<TerminalOutputPayload> {
        self.output.lock().expect("lock").clone()
    }

    pub(super) fn ends(&self) -> Vec<TerminalEndPayload> {
        self.ends.lock().expect("lock").clone()
    }

    pub(super) fn last_end(&self) -> Option<TerminalEndPayload> {
        self.ends().last().cloned()
    }

    pub(super) async fn wait_started(&self) {
        wait_for("the session to start", || !self.started().is_empty()).await;
    }

    /// The end, once it came.
    pub(super) async fn end(&self) -> TerminalEndPayload {
        wait_for("the session to end", || !self.ends().is_empty()).await;
        self.last_end().expect("an end")
    }
}

fn params(candidates: &[&str]) -> TerminalStartParams {
    TerminalStartParams {
        candidates: candidates.iter().map(|&path| path.to_owned()).collect(),
        cols: 80,
        rows: 24,
        ..TerminalStartParams::default()
    }
}

/// A session started on a fresh manager, and what it sends.
fn start(
    runner: &FakeRunner,
    session_id: &str,
    params: TerminalStartParams,
) -> (Terminals, Frames) {
    let terminals = Terminals::new(Arc::new(runner.clone()));
    let frames = Frames::default();
    terminals.start(
        &CallContext::new(),
        session_id,
        "container-1",
        params,
        frames.outbound(runner.events()),
    );
    (terminals, frames)
}

fn probe(path: &str, found: bool) -> TerminalShellProbe {
    TerminalShellProbe {
        path: path.to_owned(),
        found,
    }
}

/// Go: `TestManager_ProbesCandidatesInOrder_PicksFirstWorking`, and `terminal.started` as the
/// portgen run encoded it.
#[tokio::test]
async fn manager_probes_candidates_in_order_picks_first_working() {
    let runner = FakeRunner::default();
    runner.fail_start("/bin/ash", Failure::other(ASH_NOT_FOUND));
    let (terminals, frames) = start(&runner, "sess-1", params(&["/bin/ash", "/bin/bash"]));
    frames.wait_started().await;
    assert_eq!(runner.calls(), ["/bin/ash", "/bin/bash"]);
    assert_eq!(frames.started()[0].shell, "/bin/bash");
    terminals.stop("sess-1");
    let (_terminals, frames) = start(&runner, "s", params(&["/bin/bash"]));
    frames.wait_started().await;
    assert_eq!(
        runhold_protocol::go_json::to_string(&frames.started()[0]).expect("JSON"),
        r#"{"sessionId":"s","shell":"/bin/bash","tried":[{"path":"/bin/bash","found":true}]}"#
    );
}

/// Go: `TestManager_ExitCodeClassification_TriesNextCandidate`
#[tokio::test]
async fn manager_exit_code_classification_tries_next_candidate() {
    let runner = FakeRunner::default();
    let (terminals, frames) = start(&runner, "sess-2", params(&["/bin/sh", "/bin/bash"]));
    wait_for("the runner to be called", || !runner.calls().is_empty()).await;
    runner.set_exited("exec-1-/bin/sh", 127);
    frames.wait_started().await;
    assert_eq!(frames.started()[0].shell, "/bin/bash");
    terminals.stop("sess-2");
}

/// Go: `TestManager_AllCandidatesFail_SendsShellNotFound`, the end as the portgen run encoded it.
#[tokio::test]
async fn manager_all_candidates_fail_sends_shell_not_found() {
    let runner = FakeRunner::default();
    runner.fail_start("/bin/ash", Failure::other(NO_SUCH_FILE));
    runner.fail_start("/bin/sh", Failure::other(ASH_NOT_FOUND));
    let (_terminals, frames) = start(&runner, "s", params(&["/bin/ash", "/bin/sh"]));
    let end = frames.end().await;
    assert_eq!(
        runhold_protocol::go_json::to_string(&end).expect("JSON"),
        r#"{"sessionId":"s","reason":"shell_not_found","code":"shell_not_found","message":"tried /bin/ash, /bin/sh: /bin/ash: shell not found\n/bin/sh: shell not found","tried":[{"path":"/bin/ash","found":false},{"path":"/bin/sh","found":false}],"processOutcome":"not_started"}"#
    );
    assert!(
        frames.started().is_empty(),
        "terminal.started for a session that never started"
    );
}

/// The failures a start meets, its end's reason, code and text, and how many execs it tried.
type StartCase<'case> = (
    &'case [(&'case str, Failure)],
    &'case str,
    ErrorCode,
    &'case str,
    usize,
);

/// Go: `TestManager_StartFailuresThatAreNotAMissingShell`, the ends' texts from the portgen run.
#[tokio::test]
async fn manager_start_failures_that_are_not_a_missing_shell() {
    let not_running = || {
        Failure::new(
            ErrorKind::ContainerNotRunning,
            "the container is not running: exec create \"c\": container is not running",
        )
    };
    let cases: [StartCase<'_>; 2] = [
        (
            &[("/bin/ash", not_running()), ("/bin/sh", not_running())],
            "not_running",
            ErrorCode::Conflict,
            "exec start [/bin/ash]: the container is not running: exec create \"c\": container \
             is not running",
            1,
        ),
        (
            &[
                ("/bin/ash", Failure::other(NO_SUCH_FILE)),
                ("/bin/sh", Failure::other(DAEMON)),
            ],
            "error",
            ErrorCode::Internal,
            "/bin/ash: shell not found\n/bin/sh: exec failed to start: exec start [/bin/sh]: \
             daemon: something unexpected",
            2,
        ),
    ];
    for (failures, reason, code, message, attempts) in cases {
        let runner = FakeRunner::default();
        for (argv, failure) in failures {
            runner.fail_start(argv, failure.clone());
        }
        let (_terminals, frames) = start(&runner, "sess-4", params(&["/bin/ash", "/bin/sh"]));
        let end = frames.end().await;
        assert_eq!((end.reason.as_str(), &end.code), (reason, &code), "{end:?}");
        assert_eq!(end.message, message);
        assert!(end.tried.is_empty(), "a probe trace: {:?}", end.tried);
        assert_eq!(end.process_outcome, ProcessOutcome::NotStarted);
        assert_eq!(runner.calls().len(), attempts, "{:?}", runner.calls());
    }
}

/// Go: `TestManager_ShellProbeTrace`
#[tokio::test]
async fn manager_shell_probe_trace() {
    let both = || params(&["/bin/bash", "/bin/sh"]);
    let custom = TerminalStartParams {
        cmd: "/bin/sh".to_owned(),
        ..params(&["/bin/bash"])
    };
    let cases: [(TerminalStartParams, &[&str], Vec<TerminalShellProbe>, bool); 4] = [
        (both(), &[], vec![probe("/bin/bash", true)], true),
        (
            both(),
            &["/bin/bash"],
            vec![probe("/bin/bash", false), probe("/bin/sh", true)],
            true,
        ),
        (
            both(),
            &["/bin/bash", "/bin/sh"],
            vec![probe("/bin/bash", false), probe("/bin/sh", false)],
            false,
        ),
        (custom, &[], Vec::new(), true),
    ];
    for (params, failing, wanted, starts) in cases {
        let runner = FakeRunner::default();
        for path in failing {
            runner.fail_start(path, Failure::other(NO_SUCH_FILE));
        }
        let (terminals, frames) = start(&runner, "sess-trace", params);
        let tried = if starts {
            frames.wait_started().await;
            terminals.stop("sess-trace");
            frames.started()[0].tried.clone()
        } else {
            frames.end().await.tried
        };
        assert_eq!(tried, wanted);
    }
}

/// Go: `TestManager_CustomCommand_NoFallback`, the end as the portgen run encoded it.
#[tokio::test]
async fn manager_custom_command_no_fallback() {
    let runner = FakeRunner::default();
    let custom = TerminalStartParams {
        cmd: "nope -x".to_owned(),
        // Ignored when a custom command is set.
        ..params(&["/bin/bash", "/bin/sh"])
    };
    let (_terminals, frames) = start(&runner, "s", custom);
    wait_for("the runner to be called", || !runner.calls().is_empty()).await;
    runner.set_exited("exec-1-nope -x", 127);
    let end = frames.end().await;
    assert_eq!(runner.calls(), ["nope -x"]);
    assert_eq!(
        runhold_protocol::go_json::to_string(&end).expect("JSON"),
        r#"{"sessionId":"s","reason":"shell_not_found","code":"shell_not_found","message":"tried nope -x: shell not found","processOutcome":"not_started"}"#
    );
}

/// The ends of a custom command that failed otherwise, and of nothing to run, as the portgen run
/// encoded them.
#[tokio::test]
async fn manager_custom_command_and_empty_start_ends() {
    let runner = FakeRunner::default();
    runner.fail_start("a b", Failure::other(DAEMON));
    let cases = [
        (
            "a  b",
            Vec::new(),
            r#"{"sessionId":"s","reason":"error","code":"internal","message":"exec failed to start: exec start [a b]: daemon: something unexpected","processOutcome":"not_started"}"#,
        ),
        (
            "   ",
            Vec::new(),
            r#"{"sessionId":"s","reason":"shell_not_found","code":"shell_not_found","message":"tried : shell not found","processOutcome":"not_started"}"#,
        ),
        (
            "",
            Vec::new(),
            r#"{"sessionId":"s","reason":"shell_not_found","code":"shell_not_found","message":"tried : shell not found","processOutcome":"not_started"}"#,
        ),
    ];
    for (cmd, candidates, wanted) in cases {
        let start_params = TerminalStartParams {
            cmd: cmd.to_owned(),
            candidates,
            ..TerminalStartParams::default()
        };
        let (_terminals, frames) = start(&runner, "s", start_params);
        let end = frames.end().await;
        assert_eq!(
            runhold_protocol::go_json::to_string(&end).expect("JSON"),
            wanted
        );
    }
}

/// Go: `TestManager_CustomCommand_WithArgs_Succeeds`
#[tokio::test]
async fn manager_custom_command_with_args_succeeds() {
    let runner = FakeRunner::default();
    let custom = TerminalStartParams {
        cmd: "echo hello".to_owned(),
        cols: 80,
        rows: 24,
        ..TerminalStartParams::default()
    };
    let (_terminals, frames) = start(&runner, "sess-cmd", custom);
    frames.wait_started().await;
    assert_eq!(runner.calls(), ["echo hello"]);
    assert_eq!(
        runner.last_argv(),
        ["echo", "hello"],
        "split into its own argv"
    );
    assert_eq!(frames.started()[0].shell, "echo hello");
    let exec_id = "exec-1-echo hello";
    let stream = runner.stream(exec_id);
    stream.push(b"hello\n").await;
    wait_for("terminal output", || !frames.output().is_empty()).await;
    assert_eq!(frames.output()[0].data.as_deref(), Some(&b"hello\n"[..]));
    runner.set_exited(exec_id, 0);
    stream.close();
    let end = frames.end().await;
    assert_eq!((end.reason.as_str(), end.exit_code), ("eof", Some(0)));
}

/// Go: `TestManager_NaturalEOF_SendsExitCode`, the end as the portgen run encoded it.
#[tokio::test]
async fn manager_natural_eof_sends_exit_code() {
    let runner = FakeRunner::default();
    let (_terminals, frames) = start(&runner, "s", params(&["/bin/bash"]));
    frames.wait_started().await;
    let exec_id = "exec-1-/bin/bash";
    runner.stream(exec_id).push(b"hi").await;
    wait_for("terminal output", || !frames.output().is_empty()).await;
    assert_eq!(
        runhold_protocol::go_json::to_string(&frames.output()[0]).expect("JSON"),
        r#"{"sessionId":"s","data":"aGk="}"#
    );
    runner.set_exited(exec_id, 3);
    runner.stream(exec_id).close();
    let end = frames.end().await;
    assert_eq!(
        runhold_protocol::go_json::to_string(&end).expect("JSON"),
        r#"{"sessionId":"s","reason":"eof","exitCode":3,"processOutcome":"exited"}"#
    );
}

/// Go: `TestManager_Output_ForwardsChunksInOrder`
#[tokio::test]
async fn manager_output_forwards_chunks_in_order() {
    let runner = FakeRunner::default();
    let (terminals, frames) = start(&runner, "sess-out", params(&["/bin/bash"]));
    frames.wait_started().await;
    let stream = runner.stream("exec-1-/bin/bash");
    // The second chunk comes after the first frame is out: chunks within one gathering window
    // share a frame (difference 20, the next test).
    stream.push(b"hello ").await;
    wait_for("the first output frame", || !frames.output().is_empty()).await;
    stream.push(b"world").await;
    wait_for("two output frames", || frames.output().len() >= 2).await;
    let output = frames.output();
    assert_eq!(output[0].data.as_deref(), Some(&b"hello "[..]));
    assert_eq!(output[1].data.as_deref(), Some(&b"world"[..]));
    terminals.stop("sess-out");
}

/// No Go test: output that arrives within the gathering window travels in one frame, in order
/// (difference 20), so a flood reaches the controller as a bounded number of frames.
#[tokio::test]
async fn output_arriving_together_shares_a_frame() {
    let runner = FakeRunner::default();
    let (terminals, frames) = start(&runner, "sess-gather", params(&["/bin/bash"]));
    frames.wait_started().await;
    let stream = runner.stream("exec-1-/bin/bash");
    stream.push_together(&[b"hello ", b"world"]).await;
    wait_for("an output frame", || !frames.output().is_empty()).await;
    // Past the window: a second frame, had the chunks been split, would be out by now.
    tokio::time::sleep(Duration::from_millis(50)).await;
    let output = frames.output();
    assert_eq!(output.len(), 1, "{output:?}");
    assert_eq!(output[0].data.as_deref(), Some(&b"hello world"[..]));
    terminals.stop("sess-gather");
}

/// Go: `TestManager_Output_SplitsAtChunkSize`
#[tokio::test]
async fn manager_output_splits_at_chunk_size() {
    const CHUNK: usize = 32 * 1024;
    let runner = FakeRunner::default();
    let (terminals, frames) = start(&runner, "sess-big", params(&["/bin/bash"]));
    frames.wait_started().await;
    let payload: Vec<u8> = (0..CHUNK + 100)
        .map(|index| b'a' + u8::try_from(index % 26).expect("a letter"))
        .collect();
    runner.stream("exec-1-/bin/bash").push(&payload).await;
    wait_for("two output frames", || frames.output().len() >= 2).await;
    let output = frames.output();
    assert_eq!(output.len(), 2);
    let first = output[0].data.clone().unwrap_or_default();
    let second = output[1].data.clone().unwrap_or_default();
    assert_eq!((first.len(), second.len()), (CHUNK, 100));
    assert_eq!([first, second].concat(), payload);
    terminals.stop("sess-big");
}

/// Go: `TestManager_Input_WritesToStream`
#[tokio::test]
async fn manager_input_writes_to_stream() {
    let runner = FakeRunner::default();
    let (terminals, frames) = start(&runner, "sess-6", params(&["/bin/bash"]));
    frames.wait_started().await;
    terminals.input("sess-6", b"ls -la\n").await;
    terminals.input("unknown-session", b"noop").await;
    let stream = runner.stream("exec-1-/bin/bash");
    wait_for("the stdin write", || stream.write_count() == 1).await;
    assert!(stream.wrote(b"ls -la\n"));
    terminals.stop("sess-6");
    frames.end().await;
}

/// Go: `TestManager_Start_AppliesStartSizeOnceRunning`
#[tokio::test]
async fn manager_start_applies_start_size_once_running() {
    let runner = FakeRunner::default();
    let sized = TerminalStartParams {
        cols: 132,
        rows: 43,
        ..params(&["/bin/bash"])
    };
    let (terminals, _frames) = start(&runner, "sess-size", sized);
    wait_for("a resize call", || !runner.resizes().is_empty()).await;
    assert_eq!(
        runner.resizes().last().cloned(),
        Some(("exec-1-/bin/bash".to_owned(), 132, 43))
    );
    terminals.stop("sess-size");
}

/// Go: `TestManager_Resize_DuringNegotiationWinsOverStartSize`
#[tokio::test]
async fn manager_resize_during_negotiation_wins_over_start_size() {
    let runner = FakeRunner::default();
    let (terminals, frames) = start(&runner, "sess-late", params(&["/bin/bash"]));
    // Registered before negotiation, which spends its probe delay before any exec ID exists.
    terminals
        .resize(&CallContext::new(), "sess-late", 200, 50)
        .await;
    frames.wait_started().await;
    assert_eq!(runner.resizes(), [("exec-1-/bin/bash".to_owned(), 200, 50)]);
    terminals.stop("sess-late");
}

/// Go: `TestManager_Start_NoStartSizeForFailedCandidate`
#[tokio::test]
async fn manager_start_no_start_size_for_failed_candidate() {
    let runner = FakeRunner::default();
    runner.set_exited("exec-1-/bin/bash", 127);
    let sized = TerminalStartParams {
        cols: 132,
        rows: 43,
        ..params(&["/bin/bash", "/bin/sh"])
    };
    let (terminals, frames) = start(&runner, "sess-nosize", sized);
    frames.wait_started().await;
    assert_eq!(runner.resizes(), [("exec-2-/bin/sh".to_owned(), 132, 43)]);
    terminals.stop("sess-nosize");
}

/// Go: `TestManager_Resize_CallsRunnerWithExecID`
#[tokio::test]
async fn manager_resize_calls_runner_with_exec_id() {
    let runner = FakeRunner::default();
    let (terminals, frames) = start(&runner, "sess-resize", params(&["/bin/bash"]));
    frames.wait_started().await;
    let cx = CallContext::new();
    terminals.resize(&cx, "unknown-session", 100, 40).await;
    terminals.resize(&cx, "sess-resize", 120, 45).await;
    wait_for("the 120-column resize", || {
        runner
            .resizes()
            .last()
            .is_some_and(|resize| resize.1 == 120)
    })
    .await;
    assert_eq!(
        runner.resizes().last().cloned(),
        Some(("exec-1-/bin/bash".to_owned(), 120, 45))
    );
    terminals.stop("sess-resize");
}

/// Go: `TestManager_StopAll_EndsAllSessions`
#[tokio::test]
async fn manager_stop_all_ends_all_sessions() {
    let runner = FakeRunner::default();
    let terminals = Terminals::new(Arc::new(runner.clone()));
    let frames = Frames::default();
    let cx = CallContext::new();
    for session_id in ["sess-7a", "sess-7b"] {
        terminals.start(
            &cx,
            session_id,
            "container-7",
            params(&["/bin/bash"]),
            frames.outbound(runner.events()),
        );
    }
    wait_for("both sessions to start", || frames.started().len() >= 2).await;
    terminals.stop_all();
    wait_for("both sessions to end", || frames.ends().len() >= 2).await;
}

/// Go: `TestManager_Stop_Noop_UnknownSession`
#[tokio::test]
async fn manager_stop_noop_unknown_session() {
    Terminals::new(Arc::new(FakeRunner::default())).stop("nonexistent-session");
}
