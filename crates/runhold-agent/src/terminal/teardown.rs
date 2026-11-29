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

//! A running session's output and its end (`attend`, `endProcess`, `teardown`): the process is
//! gone, or the end says what is known about it, and no output frame follows the end.

use std::time::Duration;

use runhold_docker::CallContext;
use runhold_protocol::wire::{
    Message, ProcessOutcome, TERMINAL_OUTPUT_CHUNK_BYTES, TerminalEndPayload, TerminalOutputPayload,
};
use tokio::io::{AsyncReadExt as _, AsyncWriteExt as _, ReadHalf};
use tokio::time::Instant;

use super::negotiate::{is_shell_not_found_exit, is_shell_not_found_message};
use super::runner::ExecIo;
use super::{SESSION_MARKER_ENV, Session, Terminals, Writer};
use crate::outbound::Outbound;

/// How long a frame the pump has started keeps gathering output that is still arriving (no Go
/// counterpart; difference 20). A TTY hands its output over in reads of about a hundred bytes, so
/// a flood such as `yes` sent read by read reaches the controller as tens of thousands of frames a
/// second, past what its non-blocking routing buffer holds (`controller_overrun`). Go's agent
/// gathers about as much by being slower between reads; this bounds it on purpose, and costs an
/// echo at most this long.
const OUTPUT_COALESCE: Duration = Duration::from_millis(2);

/// What a teardown writes first: a shell at its prompt reads it as the end of its input and
/// exits, as for an operator typing Ctrl-D.
const END_OF_TRANSMISSION: u8 = 0x04;

/// What a wait established about the exec process (`processState`).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(super) enum Process {
    Exited(i64),
    Running,
    Unknown,
}

impl Process {
    fn outcome(self) -> (ProcessOutcome, Option<i64>) {
        match self {
            Self::Exited(code) => (ProcessOutcome::Exited, Some(code)),
            Self::Running => (ProcessOutcome::Running, None),
            Self::Unknown => (ProcessOutcome::Undetermined, None),
        }
    }
}

/// The parts of a running session that its end needs.
pub(super) struct Running<'session> {
    pub(super) session: &'session Session,
    pub(super) session_id: &'session str,
    pub(super) container: &'session str,
    pub(super) exec_id: &'session str,
    pub(super) writer: Writer,
}

impl Terminals {
    /// Pumps the output until the session ends, on its own or asked to, and returns its end,
    /// built after the final inspect and after the pump delivered everything, so no output frame
    /// can follow it.
    pub(super) async fn attend(
        &self,
        running: &Running<'_>,
        reader: ReadHalf<Box<dyn ExecIo>>,
        outbound: &Outbound,
    ) -> TerminalEndPayload {
        let closing = CallContext::new();
        let mut pumping = tokio::spawn(pump(
            reader,
            closing.clone(),
            running.session.stop.clone(),
            running.session_id.to_owned(),
            outbound.clone(),
        ));
        let mut pumped = false;
        let (reason, state) = tokio::select! {
            _ = &mut pumping => {
                pumped = true;
                ("eof", self.end_process(running, false).await)
            }
            _ = running.session.stop.done() => ("stopped", self.end_process(running, true).await),
        };
        // Closing the connection is what ends a pump still reading.
        closing.cancel();
        if !pumped {
            let _ = pumping.await;
        }
        let (process_outcome, exit_code) = state.outcome();
        TerminalEndPayload {
            session_id: running.session_id.to_owned(),
            reason: reason.to_owned(),
            exit_code,
            process_outcome,
            ..TerminalEndPayload::default()
        }
    }

    /// Makes sure the process is gone and says what was established (`endProcess`). A stopped
    /// session's process is torn down; one whose output ended is given a moment to exit, then
    /// torn down if still alive, since nothing can reach it once the session is gone.
    ///
    /// The budget starts with the end, detached from the connection: a disconnect is one reason
    /// to end, and must not also cut the teardown short.
    async fn end_process(&self, running: &Running<'_>, stopped: bool) -> Process {
        let timing = &self.shared.timing;
        let end = CallContext::new().with_timeout(timing.teardown);
        let mut state = if stopped {
            Process::Unknown
        } else {
            self.await_exit(&end, running.exec_id, timing.exit_settle)
                .await
        };
        if stopped || state == Process::Running {
            state = self.teardown(&end, running).await;
        }
        if state != Process::Unknown || end.err().is_none() {
            return state;
        }
        // The budget ran out before anything was established. The process may well be gone by
        // now, the hangup sent, so one more look is worth more than reporting it unknown.
        let last = CallContext::new().with_timeout(timing.final_inspect);
        state = match self
            .shared
            .runner
            .exec_inspect(&last, running.exec_id)
            .await
        {
            Err(_) => Process::Unknown,
            Ok(exec) if exec.running => Process::Running,
            Ok(exec) => Process::Exited(exec.exit_code),
        };
        tracing::info!(
            session_id = running.session_id,
            process_outcome = state.outcome().0.as_str(),
            "termsession: teardown budget spent; final inspect"
        );
        state
    }

    /// Ends the process inside `cx`'s deadline (`teardown`): end-of-transmission first, then
    /// SIGHUP, what a closing terminal sends, to every process carrying the session's marker.
    ///
    /// The hangup goes out even when the shell exited on end-of-input: a job the shell started
    /// in the background outlives it, carries the marker, and nothing can reach it once the
    /// session is gone.
    async fn teardown(&self, cx: &CallContext, running: &Running<'_>) -> Process {
        let timing = &self.shared.timing;
        let wrote = tokio::select! {
            _ = cx.done() => Ok(()),
            wrote = async {
                let mut writer = running.writer.lock().await;
                writer.write_all(&[END_OF_TRANSMISSION]).await
            } => wrote,
        };
        if let Err(error) = wrote {
            // Expected when the stream is already gone; the hangup does not need it.
            tracing::debug!(
                session_id = running.session_id,
                err = %error,
                "termsession: write end-of-transmission"
            );
        }
        let state = self.await_exit(cx, running.exec_id, timing.eot_grace).await;
        if cx.err().is_some() {
            return state;
        }
        let exited = matches!(state, Process::Exited(_));
        if let Err(error) = self.hangup(cx, running.container, running.session_id).await {
            if exited {
                tracing::warn!(
                    session_id = running.session_id,
                    err = error,
                    "termsession: the shell exited, but what it left running could not be signaled"
                );
            } else {
                tracing::warn!(
                    session_id = running.session_id,
                    err = error,
                    "termsession: the shell did not exit on end-of-transmission and could not be \
                     signaled"
                );
            }
        }
        // The shell's own exit is what the outcome reports; the hangup was for what it left.
        if exited {
            return state;
        }
        if cx.err().is_some() {
            return Process::Unknown;
        }
        self.await_exit(cx, running.exec_id, timing.hangup_grace)
            .await
    }

    /// Inspects the exec until it reads as exited, `grace` runs out or `cx` does (`awaitExit`).
    /// A failed inspect ends the wait as unknown: asking again would spend the budget the rest
    /// of the teardown needs.
    pub(super) async fn await_exit(
        &self,
        cx: &CallContext,
        exec_id: &str,
        grace: Duration,
    ) -> Process {
        let deadline = Instant::now() + grace;
        loop {
            match self.shared.runner.exec_inspect(cx, exec_id).await {
                Err(error) => {
                    tracing::debug!(exec_id, err = %error, "termsession: exec inspect failed");
                    return Process::Unknown;
                }
                Ok(exec) if !exec.running => return Process::Exited(exec.exit_code),
                Ok(_) => {}
            }
            let wait = self
                .shared
                .timing
                .poll
                .min(deadline.saturating_duration_since(Instant::now()));
            if wait.is_zero() {
                return Process::Running;
            }
            tokio::select! {
                _ = cx.done() => return Process::Unknown,
                () = tokio::time::sleep(wait) => {}
            }
        }
    }

    /// Sends SIGHUP to every process in the container carrying the session's marker (`hangup`).
    /// The PID an exec inspect reports is the host's, meaningless in the container's namespace,
    /// so a second exec finds them by their environment.
    async fn hangup(
        &self,
        cx: &CallContext,
        container: &str,
        session_id: &str,
    ) -> Result<(), String> {
        if !is_session_uuid(session_id) {
            return Err("session ID is not a UUID, so its marker is not unambiguous".to_owned());
        }
        let no_shell = || "the image has no sh to signal the session's processes from".to_owned();
        let cmd = ["sh".to_owned(), "-c".to_owned(), hangup_script(session_id)];
        match self.shared.runner.exec_run(cx, container, &cmd).await {
            Err(error) if is_shell_not_found_message(&error.to_string()) => Err(no_shell()),
            Err(error) => Err(format!("signal the session's processes: {error}")),
            Ok(exit_code) if is_shell_not_found_exit(exit_code) => Err(no_shell()),
            Ok(_) => Ok(()),
        }
    }
}

/// Whether `session_id` has the controller's UUID shape (`sessionIDPattern`). The hangup matches
/// the marker as a substring of an environment with its separators stripped, unambiguous only for
/// IDs of one fixed length that cannot run into one another.
fn is_session_uuid(session_id: &str) -> bool {
    let bytes = session_id.as_bytes();
    bytes.len() == 36
        && bytes.iter().enumerate().all(|(index, &byte)| {
            if matches!(index, 8 | 13 | 18 | 23) {
                byte == b'-'
            } else {
                matches!(byte, b'0'..=b'9' | b'a'..=b'f')
            }
        })
}

/// The script that signals every process whose environment carries this session's marker: the
/// shell, and whatever it started, which inherited it (`hangupScript`). Its own environment does
/// not carry it, only its arguments, so it never signals itself. It exits 0, so 126 and 127 mean
/// only that the image has no sh.
pub(super) fn hangup_script(session_id: &str) -> String {
    format!(
        "m='{SESSION_MARKER_ENV}={session_id}'; for f in /proc/[0-9]*/environ; do case \
         \"$(cat \"$f\" 2>/dev/null)\" in *\"$m\"*) p=${{f#/proc/}}; kill -HUP \
         \"${{p%/environ}}\" 2>/dev/null;; esac; done; exit 0"
    )
}

/// Forwards the process's output until its stream ends, or `closing` is cancelled once the end
/// is established (`pump`). Every byte read is sent, in order; a frame gathers what arrives within
/// [`OUTPUT_COALESCE`] of its first read.
async fn pump(
    mut reader: ReadHalf<Box<dyn ExecIo>>,
    closing: CallContext,
    stop: CallContext,
    session_id: String,
    outbound: Outbound,
) {
    let mut buffer = vec![0; TERMINAL_OUTPUT_CHUNK_BYTES];
    loop {
        let read = tokio::select! {
            _ = closing.done() => return,
            read = reader.read(&mut buffer) => read,
        };
        let (filled, after) = match read {
            Ok(0) => return,
            Ok(count) => gather(&mut reader, &mut buffer, count, &closing).await,
            Err(error) => (0, Gathered::Failed(error)),
        };
        if filled > 0 {
            let output = TerminalOutputPayload {
                session_id: session_id.clone(),
                data: Some(buffer[..filled].to_vec()),
            };
            if let Err(error) = outbound.send(Message::TerminalOutput(output)).await {
                tracing::warn!(session_id, err = %error, "termsession: send output");
            }
        }
        match after {
            Gathered::More => {}
            Gathered::Ended => return,
            Gathered::Failed(error) => {
                if stop.err().is_none() {
                    tracing::warn!(session_id, err = %error, "termsession: read error");
                }
                return;
            }
        }
    }
}

/// How a frame's gathering stopped.
enum Gathered {
    /// The window closed or the frame is full: the stream goes on.
    More,
    /// The stream ended, or `closing` was cancelled: nothing follows this frame.
    Ended,
    /// The stream failed after the bytes gathered so far.
    Failed(std::io::Error),
}

/// Reads on into `buffer` after its first `filled` bytes for as long as more arrives within
/// [`OUTPUT_COALESCE`] and the frame has room; the bytes held and why it stopped.
async fn gather(
    reader: &mut ReadHalf<Box<dyn ExecIo>>,
    buffer: &mut [u8],
    mut filled: usize,
    closing: &CallContext,
) -> (usize, Gathered) {
    let window = Instant::now() + OUTPUT_COALESCE;
    while filled < buffer.len() {
        let read = tokio::select! {
            _ = closing.done() => return (filled, Gathered::Ended),
            () = tokio::time::sleep_until(window) => return (filled, Gathered::More),
            read = reader.read(&mut buffer[filled..]) => read,
        };
        match read {
            Ok(0) => return (filled, Gathered::Ended),
            Ok(count) => filled += count,
            Err(error) => return (filled, Gathered::Failed(error)),
        }
    }
    (filled, Gathered::More)
}
