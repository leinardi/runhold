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

//! The probe's process runner (`Runner`, `ExecRunner`): a command run in a constructed
//! environment, its stdout bounded.

use std::ffi::{OsStr, OsString};
use std::os::unix::ffi::{OsStrExt as _, OsStringExt as _};
use std::process::{ExitStatus, Stdio};

use futures_util::future::BoxFuture;
use runhold_docker::{CallContext, ContextError};
use tokio::io::{AsyncRead, AsyncReadExt as _};
use tokio::process::{Child, Command};

use super::ProbeError;
use super::go_bytes::{text, truncate};
use super::go_os::{exit_status_text, os_error_text, path_error};
use super::go_path::{exec_look_path, executable_file, join, split_list};

/// The `PATH` a probe's child gets, and the first place a command name is looked up.
pub(super) const PROBE_PATH: &str = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin";

/// How much of a command's stdout is kept (`MaxOutputBytes`).
///
/// The Compose CLI's output is not Runhold's to size, and reading it unbounded would let a
/// project's files decide the agent's memory. A project at the declared cardinality caps (256
/// services of 256-byte names, one per line) prints just over 64 KiB, so the bound sits well above
/// that: a budget under it would leave a project the caps allow permanently unenumerable.
pub const MAX_OUTPUT_BYTES: usize = 256 * 1024;

/// The size of one read from a child's pipe.
const READ_CHUNK: usize = 8 * 1024;

/// Runs a command and answers its stdout (`composeprobe.Runner`).
///
/// The agent wires [`ExecRunner`]; tests wire a fake, so nothing that probes needs a Compose
/// binary to be exercised. A closure `Fn(&CallContext, &str, &[&str]) -> Result<Vec<u8>,
/// ProbeError>` is a runner that answers at once.
pub trait Runner: Send + Sync {
    /// Runs `name` with `args` under `cx`, answering its stdout.
    fn run<'call>(
        &'call self,
        cx: &'call CallContext,
        name: &'call str,
        args: &'call [&'call str],
    ) -> BoxFuture<'call, Result<Vec<u8>, ProbeError>>;
}

impl<F> Runner for F
where
    F: Fn(&CallContext, &str, &[&str]) -> Result<Vec<u8>, ProbeError> + Send + Sync,
{
    fn run<'call>(
        &'call self,
        cx: &'call CallContext,
        name: &'call str,
        args: &'call [&'call str],
    ) -> BoxFuture<'call, Result<Vec<u8>, ProbeError>> {
        let answer = self(cx, name, args);
        Box::pin(async move { answer })
    }
}

/// Where the agent's own `PATH` comes from, the last place a command name is looked up.
#[derive(Debug, Clone, Default)]
enum InheritedPath {
    /// The process environment, read at each call as Go's `exec.LookPath` reads it.
    #[default]
    Process,
    /// A fixed value, so a test can name the agent's `PATH` without changing the process's.
    #[cfg_attr(
        not(test),
        expect(dead_code, reason = "only tests fix the inherited PATH")
    )]
    Fixed(OsString),
}

impl InheritedPath {
    fn list(&self) -> Vec<u8> {
        match self {
            // An unset PATH reads as empty, as Go's os.Getenv answers.
            Self::Process => std::env::var_os("PATH").unwrap_or_default().into_vec(),
            Self::Fixed(list) => list.as_bytes().to_vec(),
        }
    }
}

/// Runs commands for real, in a constructed environment (`ExecRunner`).
///
/// The child's whole environment is `PATH`. Inheriting the agent's would hand it `DOCKER_CONFIG`,
/// a directory the operator mounts, whose `cli-plugins` the Docker CLI searches ahead of the
/// system's and whose config file can add `cliPluginsExtraDirs`: anything able to write there
/// would choose a binary this agent runs as root, with the Docker socket, on every heartbeat.
/// `HOME` is dropped too, the CLI's fallback when `DOCKER_CONFIG` is unset. A version probe needs
/// no registry credential.
///
/// Only stdout is answered, and only up to [`MAX_OUTPUT_BYTES`]; a failing command's stderr is
/// folded into the error, so a warning on stderr never contaminates a successful answer.
#[derive(Debug, Clone, Default)]
pub struct ExecRunner {
    inherited: InheritedPath,
}

impl ExecRunner {
    /// The runner, looking names up on the agent's own `PATH` after the standard directories.
    #[must_use]
    pub fn new() -> Self {
        Self::default()
    }

    /// The runner with the agent's `PATH` fixed to `list`.
    #[cfg(test)]
    pub(crate) fn with_inherited_path(list: impl Into<OsString>) -> Self {
        Self {
            inherited: InheritedPath::Fixed(list.into()),
        }
    }

    async fn exec(
        &self,
        cx: &CallContext,
        name: &str,
        args: &[&str],
    ) -> Result<Vec<u8>, ProbeError> {
        let resolved = look_path(name, &self.inherited.list())?;
        // Go's Start refuses a context that is already done before it forks.
        if let Some(why) = cx.err() {
            return Err(run_failed(name, why.text(), b""));
        }
        let mut child = spawn(&resolved, args).map_err(|error| {
            let resolved = text(&resolved);
            run_failed(name, &path_error("fork/exec", &resolved, &error), b"")
        })?;
        let stdout = child.stdout.take();
        let stderr = child.stderr.take();
        // One byte past the budget, so an output that exactly fills it can be told from one that
        // overran: the extra byte makes the overrun observable rather than a silently shorter
        // list of names.
        let (out, err, waited) = tokio::join!(
            read_bounded(stdout, MAX_OUTPUT_BYTES + 1),
            read_bounded(stderr, MAX_OUTPUT_BYTES),
            wait_or_kill(&mut child, cx),
        );
        let failure = match waited {
            Ok((status, _)) if !status.success() => Some(exit_status_text(status)),
            // Killed for the context and still exited cleanly: the context is the reason, as
            // Go's Wait reports it.
            Ok((_, interrupted)) => interrupted.map(|why| why.text().to_owned()),
            Err(error) => Some(format!("wait: {}", os_error_text(&error))),
        };
        if let Some(why) = failure {
            return Err(run_failed(name, &why, &err));
        }
        if out.len() > MAX_OUTPUT_BYTES {
            return Err(ProbeError::refused(format!(
                "{name} produced more than {MAX_OUTPUT_BYTES} bytes of output"
            )));
        }
        Ok(out)
    }
}

impl Runner for ExecRunner {
    fn run<'call>(
        &'call self,
        cx: &'call CallContext,
        name: &'call str,
        args: &'call [&'call str],
    ) -> BoxFuture<'call, Result<Vec<u8>, ProbeError>> {
        Box::pin(self.exec(cx, name, args))
    }
}

/// Go's `run <name>: <why>: <stderr>`, the stderr cut as `truncate` cuts it.
fn run_failed(name: &str, why: &str, stderr: &[u8]) -> ProbeError {
    ProbeError::Failed(format!("run {name}: {why}: {}", text(&truncate(stderr))))
}

/// Starts the child: stdin from `/dev/null` (Go's nil `Stdin`), both outputs piped, the
/// environment exactly `PATH`, and killed if the caller drops the run.
#[expect(
    clippy::disallowed_methods,
    reason = "compose::probe's runner, one of the two places a process is spawned: the CLI \
              version probe, in an environment holding PATH alone"
)]
fn spawn(resolved: &[u8], args: &[&str]) -> std::io::Result<Child> {
    Command::new(OsStr::from_bytes(resolved))
        .args(args)
        .env_clear()
        .env("PATH", PROBE_PATH)
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .kill_on_drop(true)
        .spawn()
}

/// Waits for the child, killing it once `cx` is done, as `exec.CommandContext` does; the second
/// value is the context's error when the kill was sent.
async fn wait_or_kill(
    child: &mut Child,
    cx: &CallContext,
) -> std::io::Result<(ExitStatus, Option<ContextError>)> {
    tokio::select! {
        status = child.wait() => status.map(|status| (status, None)),
        why = cx.done() => {
            let killed = child.start_kill().is_ok();
            child.wait().await.map(|status| (status, killed.then_some(why)))
        }
    }
}

/// Reads a pipe to its end, keeping at most `limit` bytes.
///
/// Everything past the limit is read and dropped rather than refused: closing the pipe early
/// would fail the child with a broken pipe, a failure about Runhold's buffer rather than about
/// the command. A read error ends the read, as it ends Go's copy.
pub(crate) async fn read_bounded(pipe: Option<impl AsyncRead + Unpin>, limit: usize) -> Vec<u8> {
    let mut kept = Vec::new();
    let Some(mut pipe) = pipe else {
        return kept;
    };
    let mut chunk = vec![0_u8; READ_CHUNK];
    loop {
        match pipe.read(&mut chunk).await {
            Ok(0) | Err(_) => return kept,
            Ok(read) => {
                let room = limit.saturating_sub(kept.len()).min(read);
                kept.extend_from_slice(chunk.get(..room).unwrap_or_default());
            }
        }
    }
}

/// Resolves a command name (`lookPath`): the standard directories first, then the agent's own
/// `PATH`. A name holding a separator is taken as given, the pinned-plugin case.
///
/// The fallback is deliberate: what closes the plugin-redirection hazard is withholding
/// `DOCKER_CONFIG` and `HOME` from the child. Refusing to look past the standard directories
/// would defend only against whoever starts the agent, and would cost a native agent its Compose
/// where a snap, Homebrew or Nix install lives elsewhere.
fn look_path(name: &str, inherited: &[u8]) -> Result<Vec<u8>, ProbeError> {
    if name.contains('/') {
        return Ok(name.as_bytes().to_vec());
    }
    for dir in split_list(PROBE_PATH.as_bytes()) {
        let candidate = join(&[dir, name.as_bytes()]);
        if executable_file(&candidate) {
            return Ok(candidate);
        }
    }
    exec_look_path(name.as_bytes(), inherited).ok_or_else(|| {
        ProbeError::refused(format!(
            "{name} was not found in {PROBE_PATH}, nor on the agent's own PATH"
        ))
    })
}

/// The agent's own `PATH`, as Go's `os.Getenv("PATH")` reads it: empty when unset.
pub(super) fn process_path_list() -> Vec<u8> {
    InheritedPath::Process.list()
}
