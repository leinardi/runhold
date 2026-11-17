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

//! Commands run in a container (`internal/dockerclient/exec.go`): a terminal session's shell, with
//! a TTY and its standard streams one connection, and the short command a session's teardown
//! runs, whose output is drained and whose exit code is read.
//!
//! The requests are moby's Go client's, sent by docker-client's `exec`: the create body moby
//! writes, the start with the framing the TTY implies (finding 24), the resize as `h` and `w`.

use std::pin::Pin;
use std::task::{Context, Poll};
use std::time::Duration;

use docker_client::demux::Framing;
use docker_client::exec;
use runhold_protocol::go_text::quote;
use tokio::io::{AsyncRead, AsyncWrite, ReadBuf};

use crate::client::Client;
use crate::context::CallContext;
use crate::error::{Error, ErrorKind};

/// How often [`Client::container_exec_run`] re-inspects a command whose output has ended but
/// whose exit the engine has not recorded yet (`execRunPoll`).
const EXEC_RUN_POLL: Duration = Duration::from_millis(20);

/// A terminal session's command (`ExecOptions`).
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct ExecOptions {
    /// The command and its arguments.
    pub cmd: Vec<String>,
    /// The TTY's width.
    pub cols: u32,
    /// The TTY's height.
    pub rows: u32,
    /// `NAME=value` entries added to the container's environment: a session marks its process
    /// here, so it can be found again from inside the container.
    pub env: Vec<String>,
}

/// What an exec inspect says (`ContainerExecInspect`).
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct ExecState {
    /// Whether the command still runs.
    pub running: bool,
    /// Its exit code once it has one; 0 while it runs, as Go reads the engine's missing value.
    pub exit_code: i64,
}

/// A started TTY session's raw, bidirectional connection: reads are the command's output (one
/// stream, a TTY multiplexes nothing), writes its stdin. Dropping it closes the connection.
#[derive(Debug)]
pub struct ExecStream(exec::ExecStream);

impl AsyncRead for ExecStream {
    fn poll_read(
        mut self: Pin<&mut Self>,
        context: &mut Context<'_>,
        buffer: &mut ReadBuf<'_>,
    ) -> Poll<std::io::Result<()>> {
        Pin::new(&mut self.0).poll_read(context, buffer)
    }
}

impl AsyncWrite for ExecStream {
    fn poll_write(
        mut self: Pin<&mut Self>,
        context: &mut Context<'_>,
        buffer: &[u8],
    ) -> Poll<std::io::Result<usize>> {
        Pin::new(&mut self.0).poll_write(context, buffer)
    }

    fn poll_flush(
        mut self: Pin<&mut Self>,
        context: &mut Context<'_>,
    ) -> Poll<std::io::Result<()>> {
        Pin::new(&mut self.0).poll_flush(context)
    }

    fn poll_shutdown(
        mut self: Pin<&mut Self>,
        context: &mut Context<'_>,
    ) -> Poll<std::io::Result<()>> {
        Pin::new(&mut self.0).poll_shutdown(context)
    }
}

impl Client {
    /// Creates a TTY exec of `options` in `container`, attaches to it and sizes the TTY
    /// (`ContainerExecStart`); the stream and the exec's ID.
    ///
    /// The size is set after the attach, not at create, as the wire always had it. A failed
    /// resize does not fail the session: a command that exits at once races it.
    ///
    /// # Errors
    ///
    /// [`ErrorKind::ContainerNotRunning`] when the engine refuses the create as a conflict (a
    /// container stopped, paused or restarting); `exec create "<container>": …` and `exec
    /// attach "<exec>": …` for the other failures.
    pub async fn container_exec_start(
        &self,
        cx: &CallContext,
        container: &str,
        options: &ExecOptions,
    ) -> Result<(ExecStream, String), Error> {
        let mut create = exec::ExecOptions::new(options.cmd.clone());
        create.env.clone_from(&options.env);
        create.tty = true;
        create.attach_stdin = true;
        create.attach_stdout = true;
        create.attach_stderr = true;
        let id = self
            .exec_create(cx, container, &create)
            .await
            .map_err(|failed| {
                if failed.kind() == ErrorKind::Conflict {
                    Error::sentinel(ErrorKind::ContainerNotRunning, &failed.to_string())
                } else {
                    failed
                }
            })?;
        let config = self.config(cx).await?;
        let stream = exec::start(
            &config,
            &id,
            Framing::Raw,
            cx.remaining(),
            &cx.cancellation(),
        )
        .await
        .map_err(|error| {
            Error::call(
                self.daemon_host(),
                &format!("exec attach {}", quote(&id)),
                &error,
            )
        })?;
        if let Err(error) = self
            .container_exec_resize(cx, &id, options.cols, options.rows)
            .await
        {
            tracing::debug!(exec_id = %id, err = %error, "exec: initial resize failed");
        }
        Ok((ExecStream(stream), id))
    }

    /// Resizes the TTY of a running exec (`ContainerExecResize`).
    ///
    /// # Errors
    ///
    /// `exec resize "<exec>": …` when the engine refuses (a command already exited) or cannot be
    /// reached.
    pub async fn container_exec_resize(
        &self,
        cx: &CallContext,
        exec_id: &str,
        cols: u32,
        rows: u32,
    ) -> Result<(), Error> {
        let context = format!("exec resize {}", quote(exec_id));
        let config = self.config(cx).await?;
        exec::resize(
            &config,
            exec_id,
            rows,
            cols,
            cx.remaining(),
            &cx.cancellation(),
        )
        .await
        .map_err(|error| Error::call(self.daemon_host(), &context, &error))
    }

    /// Whether an exec still runs, and its exit code once it has exited (`ContainerExecInspect`).
    ///
    /// # Errors
    ///
    /// `exec inspect "<exec>": …` when the engine refuses or cannot be reached.
    pub async fn container_exec_inspect(
        &self,
        cx: &CallContext,
        exec_id: &str,
    ) -> Result<ExecState, Error> {
        let context = format!("exec inspect {}", quote(exec_id));
        let config = self.config(cx).await?;
        let state = exec::inspect(&config, exec_id, cx.remaining(), &cx.cancellation())
            .await
            .map_err(|error| Error::call(self.daemon_host(), &context, &error))?;
        Ok(ExecState {
            running: state.running,
            exit_code: state.exit_code.unwrap_or_default(),
        })
    }

    /// Runs `cmd` in `container` without a TTY or stdin, waits for it to end and returns its exit
    /// code (`ContainerExecRun`); its output is drained and dropped. The wait is bounded by `cx`
    /// alone.
    ///
    /// # Errors
    ///
    /// `exec create "<container>": …`, `exec attach "<exec>": …` and `exec inspect "<exec>": …`
    /// for the engine's failures; `exec run "<exec>": context canceled` (or `deadline exceeded`)
    /// when `cx` ends first.
    pub async fn container_exec_run(
        &self,
        cx: &CallContext,
        container: &str,
        cmd: &[String],
    ) -> Result<i64, Error> {
        let mut create = exec::ExecOptions::new(cmd.to_vec());
        create.attach_stdout = true;
        create.attach_stderr = true;
        let id = self.exec_create(cx, container, &create).await?;
        let config = self.config(cx).await?;
        let mut stream = exec::start(
            &config,
            &id,
            Framing::Multiplexed,
            cx.remaining(),
            &cx.cancellation(),
        )
        .await
        .map_err(|error| {
            Error::call(
                self.daemon_host(),
                &format!("exec attach {}", quote(&id)),
                &error,
            )
        })?;
        let ended = |why: crate::context::ContextError| {
            Error::new(context_kind(why), format!("exec run {}: {why}", quote(&id)))
        };
        // A hijacked stream does not watch the context it was opened with: the context ending is
        // what ends the drain, dropping the connection.
        let mut sink = tokio::io::sink();
        tokio::select! {
            why = cx.done() => return Err(ended(why)),
            _ = tokio::io::copy(&mut stream, &mut sink) => {}
        }
        drop(stream);
        if let Some(why) = cx.err() {
            return Err(ended(why));
        }
        // The stream closing and the engine recording the exit are two events: until the second,
        // the exec still reads as running.
        loop {
            let state = self.container_exec_inspect(cx, &id).await?;
            if !state.running {
                return Ok(state.exit_code);
            }
            tokio::select! {
                why = cx.done() => return Err(ended(why)),
                () = tokio::time::sleep(EXEC_RUN_POLL) => {}
            }
        }
    }

    /// The exec create, its ID.
    #[expect(
        clippy::disallowed_methods,
        reason = "IaC-reviewed: an exec runs a process in a running container and changes no declared intent"
    )]
    async fn exec_create(
        &self,
        cx: &CallContext,
        container: &str,
        options: &exec::ExecOptions,
    ) -> Result<String, Error> {
        let context = format!("exec create {}", quote(container));
        let config = self.config(cx).await?;
        exec::create(
            &config,
            container,
            options,
            cx.remaining(),
            &cx.cancellation(),
        )
        .await
        .map_err(|error| Error::call(self.daemon_host(), &context, &error))
    }
}

/// The kind of a call that ended with its context.
const fn context_kind(why: crate::context::ContextError) -> ErrorKind {
    match why {
        crate::context::ContextError::Canceled => ErrorKind::Cancelled,
        crate::context::ContextError::DeadlineExceeded => ErrorKind::Timeout,
    }
}

#[cfg(test)]
mod tests {
    use docker_client::test_util::Reply;

    use super::*;
    use crate::test_support::Engine;

    const CONTAINER: &str = "c1c1c1c1c1c1";
    const EXEC: &str = "e1e1e1e1";

    fn inspect(exit_code: i64, tty: bool) -> Reply {
        Reply::ok(&format!(
            r#"{{"ID": "{EXEC}", "Running": false, "ExitCode": {exit_code},
            "ProcessConfig": {{"tty": {tty}, "entrypoint": "sh", "arguments": []}},
            "OpenStdin": {tty}, "OpenStderr": true, "OpenStdout": true, "CanRemove": false,
            "ContainerID": "{CONTAINER}", "DetachKeys": "", "Pid": 0}}"#
        ))
    }

    /// Each request with its body, as Go's wire pins write them.
    fn wire(engine: &Engine) -> Vec<String> {
        engine
            .requests()
            .iter()
            .filter(|request| request.path() != "/_ping")
            .map(|request| {
                let body = String::from_utf8_lossy(&request.body);
                if body.is_empty() {
                    format!("{} {}", request.method, request.raw_path())
                } else {
                    format!("{} {} {body}", request.method, request.raw_path())
                }
            })
            .collect()
    }

    /// Go: `TestWirePin_Exec`. moby v0.6.2 writes the create body without v28's `"Detach"`, in
    /// its field order (docker-client's `exec`).
    #[tokio::test]
    async fn wire_pin_exec() {
        let engine = Engine::start(&[
            (
                &format!("/containers/{CONTAINER}/exec"),
                Reply::json_status(201, &format!(r#"{{"Id": "{EXEC}"}}"#)),
            ),
            (&format!("/exec/{EXEC}/start"), Reply::upgrade(b"")),
            (&format!("/exec/{EXEC}/resize"), Reply::status(200)),
            (&format!("/exec/{EXEC}/json"), inspect(3, true)),
        ]);
        let (client, cx) = (engine.client(), engine.cx());
        let options = ExecOptions {
            cmd: vec!["sh".to_owned()],
            cols: 120,
            rows: 40,
            env: vec!["RUNHOLD_TERM_SESSION=s1".to_owned()],
        };
        let (stream, id) = client
            .container_exec_start(&cx, CONTAINER, &options)
            .await
            .unwrap();
        drop(stream);
        assert_eq!(id, EXEC);
        client
            .container_exec_resize(&cx, EXEC, 100, 30)
            .await
            .unwrap();
        let state = client.container_exec_inspect(&cx, EXEC).await.unwrap();
        assert_eq!(
            state,
            ExecState {
                running: false,
                exit_code: 3
            }
        );
        assert_eq!(
            wire(&engine),
            [
                format!(
                    r#"POST /v1.47/containers/{CONTAINER}/exec {{"User":"","Privileged":false,"Tty":true,"AttachStdin":true,"AttachStderr":true,"AttachStdout":true,"DetachKeys":"","Env":["RUNHOLD_TERM_SESSION=s1"],"WorkingDir":"","Cmd":["sh"]}}"#
                ),
                format!(r#"POST /v1.47/exec/{EXEC}/start {{"Detach":false,"Tty":true}}"#),
                format!("POST /v1.47/exec/{EXEC}/resize?h=40&w=120"),
                format!("POST /v1.47/exec/{EXEC}/resize?h=30&w=100"),
                format!("GET /v1.47/exec/{EXEC}/json"),
            ]
        );
    }

    /// Go: `TestWirePin_ExecRun`
    #[tokio::test]
    async fn wire_pin_exec_run() {
        let engine = Engine::start(&[
            (
                &format!("/containers/{CONTAINER}/exec"),
                Reply::json_status(201, &format!(r#"{{"Id": "{EXEC}"}}"#)),
            ),
            (&format!("/exec/{EXEC}/start"), Reply::upgrade(b"")),
            (&format!("/exec/{EXEC}/json"), inspect(127, false)),
        ]);
        let cmd = ["sh", "-c", "exit 0"].map(str::to_owned);
        let code = engine
            .client()
            .container_exec_run(&engine.cx(), CONTAINER, &cmd)
            .await
            .unwrap();
        assert_eq!(code, 127);
        assert_eq!(
            wire(&engine),
            [
                format!(
                    r#"POST /v1.47/containers/{CONTAINER}/exec {{"User":"","Privileged":false,"Tty":false,"AttachStdin":false,"AttachStderr":true,"AttachStdout":true,"DetachKeys":"","Env":null,"WorkingDir":"","Cmd":["sh","-c","exit 0"]}}"#
                ),
                format!(r#"POST /v1.47/exec/{EXEC}/start {{"Detach":false,"Tty":false}}"#),
                format!("GET /v1.47/exec/{EXEC}/json"),
            ]
        );
    }

    /// An exec into a container that is not running is refused as a conflict: Go's
    /// `ErrContainerNotRunning`, wrapping the create's failure.
    #[tokio::test]
    async fn an_exec_into_a_stopped_container_is_not_running() {
        let engine = Engine::start(&[(
            &format!("/containers/{CONTAINER}/exec"),
            Reply::error(409, &format!("container {CONTAINER} is not running")),
        )]);
        let error = engine
            .client()
            .container_exec_start(&engine.cx(), CONTAINER, &ExecOptions::default())
            .await
            .unwrap_err();
        assert_eq!(error.kind(), ErrorKind::ContainerNotRunning);
        assert_eq!(
            error.to_string(),
            format!(
                "the container is not running: exec create \"{CONTAINER}\": Error response from \
                 daemon: container {CONTAINER} is not running"
            )
        );
    }

    /// A run's wait ends with its context: a stream that never ends is dropped.
    #[tokio::test]
    async fn an_exec_run_ends_with_its_context() {
        let engine = Engine::start(&[
            (
                &format!("/containers/{CONTAINER}/exec"),
                Reply::json_status(201, &format!(r#"{{"Id": "{EXEC}"}}"#)),
            ),
            (
                &format!("/exec/{EXEC}/start"),
                Reply::Session {
                    output: Vec::new(),
                    echo: false,
                },
            ),
        ]);
        let cx = engine.cx().with_timeout(Duration::from_millis(200));
        let error = engine
            .client()
            .container_exec_run(&cx, CONTAINER, &["sleep".to_owned()])
            .await
            .unwrap_err();
        assert_eq!(error.kind(), ErrorKind::Timeout, "{error}");
    }
}
