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

//! Choosing the session's shell (`negotiateShell`): the custom command, or the candidates in
//! order, each probed for a fast failure; and the end of a session that started nothing.

use std::time::Duration;

use runhold_docker::{CallContext, ErrorKind, ExecOptions};
use runhold_protocol::wire::{
    ErrorCode, ProcessOutcome, TerminalEndPayload, TerminalShellProbe, TerminalStartParams,
};

use super::runner::ExecIo;
use super::{SESSION_MARKER_ENV, Session, Terminals};

/// How long a fresh exec is given to fail fast (a missing binary, exec refused) before it counts
/// as started (`execProbeDelay`): the engine does not check the binary at create time.
const EXEC_PROBE_DELAY: Duration = Duration::from_millis(150);

/// The exit codes of a shell that is not there or cannot run (`shellNotFoundExitLow`, `…Hi`).
const SHELL_NOT_FOUND_EXITS: [i64; 2] = [126, 127];

/// A shell that started.
pub(super) struct Negotiated {
    pub(super) stream: Box<dyn ExecIo>,
    pub(super) exec_id: String,
    pub(super) shell: String,
    pub(super) tried: Vec<String>,
}

/// Why no shell started (Go's sentinels, classified).
#[derive(Debug)]
pub(super) enum NotStarted {
    /// The controller asked to stop before any exec started (`errStopRequested`).
    Stopped,
    /// The container is not running; nothing about the image is claimed.
    NotRunning(String),
    /// Some exec failed for a reason that is not a missing shell (`errStartFailed`).
    Failed(String),
    /// Every candidate is missing (`errShellNotFound`), the text Go's joined error has.
    Missing(String),
}

/// One exec attempt's failure (`tryExec`).
enum Attempt {
    Missing,
    NotRunning(String),
    Other(String),
}

impl Attempt {
    /// `classifyStartErr`'s text: a missing shell as it is, anything else marked as a failed
    /// start.
    fn text(&self) -> String {
        match self {
            Self::Missing => SHELL_NOT_FOUND.to_owned(),
            Self::NotRunning(message) => message.clone(),
            Self::Other(message) => format!("{START_FAILED}: {message}"),
        }
    }
}

/// `errShellNotFound`'s text.
const SHELL_NOT_FOUND: &str = "shell not found";
/// `errStartFailed`'s text.
const START_FAILED: &str = "exec failed to start";

impl Terminals {
    /// The custom command when `params` has one, split on whitespace and run with no shell, so it
    /// works in a container that has none; otherwise the candidates in order. A stop seen before
    /// an attempt ends the negotiation.
    pub(super) async fn negotiate(
        &self,
        cx: &CallContext,
        session: &Session,
        session_id: &str,
        container: &str,
        params: &TerminalStartParams,
    ) -> Result<Negotiated, (NotStarted, Vec<String>)> {
        if !params.cmd.is_empty() {
            let argv: Vec<String> = params.cmd.split_whitespace().map(str::to_owned).collect();
            if argv.is_empty() {
                return Err((NotStarted::Missing(SHELL_NOT_FOUND.to_owned()), Vec::new()));
            }
            if session.stop_requested() {
                return Err((NotStarted::Stopped, Vec::new()));
            }
            let tried = vec![params.cmd.clone()];
            return match self.try_exec(cx, session_id, container, argv, params).await {
                Ok((stream, exec_id)) => Ok(Negotiated {
                    stream,
                    exec_id,
                    shell: params.cmd.clone(),
                    tried,
                }),
                Err(Attempt::Missing) => {
                    Err((NotStarted::Missing(SHELL_NOT_FOUND.to_owned()), tried))
                }
                Err(Attempt::NotRunning(message)) => Err((NotStarted::NotRunning(message), tried)),
                Err(failed @ Attempt::Other(_)) => Err((NotStarted::Failed(failed.text()), tried)),
            };
        }
        if params.candidates.is_empty() {
            return Err((NotStarted::Missing(SHELL_NOT_FOUND.to_owned()), Vec::new()));
        }
        let mut tried = Vec::new();
        let mut failures = Vec::new();
        let mut start_failed = false;
        for candidate in &params.candidates {
            if session.stop_requested() {
                return Err((NotStarted::Stopped, tried));
            }
            tried.push(candidate.clone());
            match self
                .try_exec(cx, session_id, container, vec![candidate.clone()], params)
                .await
            {
                Ok((stream, exec_id)) => {
                    return Ok(Negotiated {
                        stream,
                        exec_id,
                        shell: candidate.clone(),
                        tried,
                    });
                }
                // Every candidate would meet the same refusal, and listing them as tried would
                // read as each one missing from the image.
                Err(Attempt::NotRunning(message)) => {
                    return Err((NotStarted::NotRunning(message), Vec::new()));
                }
                Err(failure) => {
                    start_failed |= matches!(failure, Attempt::Other(_));
                    failures.push(format!("{candidate}: {}", failure.text()));
                }
            }
        }
        // One failure that is not a missing shell makes the whole a failed start: a missing shell
        // would claim something about the image nobody observed.
        let joined = failures.join("\n");
        let reason = if start_failed {
            NotStarted::Failed(joined)
        } else {
            NotStarted::Missing(joined)
        };
        Err((reason, tried))
    }

    /// One exec of `argv` (`tryExec`), a fast failure (a missing binary, exec refused) read as a
    /// missing shell so the next candidate is tried.
    async fn try_exec(
        &self,
        cx: &CallContext,
        session_id: &str,
        container: &str,
        argv: Vec<String>,
        params: &TerminalStartParams,
    ) -> Result<(Box<dyn ExecIo>, String), Attempt> {
        let runner = &*self.shared.runner;
        let options = ExecOptions {
            cmd: argv,
            cols: u32::from(params.cols),
            rows: u32::from(params.rows),
            env: vec![format!("{SESSION_MARKER_ENV}={session_id}")],
        };
        let (stream, exec_id) = match runner.exec_start(cx, container, &options).await {
            Ok(started) => started,
            Err(error) if is_shell_not_found_message(&error.to_string()) => {
                return Err(Attempt::Missing);
            }
            Err(error) => {
                let message = format!("exec start [{}]: {error}", options.cmd.join(" "));
                return Err(if error.kind() == ErrorKind::ContainerNotRunning {
                    Attempt::NotRunning(message)
                } else {
                    Attempt::Other(message)
                });
            }
        };
        tokio::time::sleep(EXEC_PROBE_DELAY).await;
        if let Ok(state) = runner.exec_inspect(cx, &exec_id).await
            && !state.running
            && SHELL_NOT_FOUND_EXITS.contains(&state.exit_code)
        {
            drop(stream);
            return Err(Attempt::Missing);
        }
        Ok((stream, exec_id))
    }
}

/// Whether an engine's refusal says the binary is not there.
pub(super) fn is_shell_not_found_message(message: &str) -> bool {
    message.contains("executable file not found") || message.contains("no such file or directory")
}

/// Whether an exit code says the shell is not there (`isShellNotFoundExit`).
pub(super) fn is_shell_not_found_exit(exit_code: i64) -> bool {
    SHELL_NOT_FOUND_EXITS.contains(&exit_code)
}

/// The probe trace the console shows (`shellProbes`): every candidate attempted, the winner last
/// and found. A custom command is not a probe and has none.
pub(super) fn shell_probes(
    params: &TerminalStartParams,
    tried: &[String],
    succeeded: bool,
) -> Vec<TerminalShellProbe> {
    if !params.cmd.is_empty() {
        return Vec::new();
    }
    let mut probes: Vec<TerminalShellProbe> = tried
        .iter()
        .map(|path| TerminalShellProbe {
            path: path.clone(),
            found: false,
        })
        .collect();
    if succeeded && let Some(winner) = probes.last_mut() {
        winner.found = true;
    }
    probes
}

/// The end of a session whose negotiation started no process (`notStartedEnd`).
pub(super) fn not_started_end(
    session_id: &str,
    params: &TerminalStartParams,
    tried: &[String],
    why: NotStarted,
) -> TerminalEndPayload {
    let end = TerminalEndPayload {
        session_id: session_id.to_owned(),
        process_outcome: ProcessOutcome::NotStarted,
        ..TerminalEndPayload::default()
    };
    match why {
        NotStarted::Stopped => TerminalEndPayload {
            reason: "stopped".to_owned(),
            ..end
        },
        // No trace for either: the candidates were not missing, and a trace would say they were.
        NotStarted::NotRunning(message) => TerminalEndPayload {
            reason: "not_running".to_owned(),
            code: ErrorCode::Conflict,
            message,
            ..end
        },
        NotStarted::Failed(message) => TerminalEndPayload {
            reason: "error".to_owned(),
            code: ErrorCode::Internal,
            message,
            ..end
        },
        NotStarted::Missing(message) => TerminalEndPayload {
            reason: "shell_not_found".to_owned(),
            code: ErrorCode::ShellNotFound,
            message: format!("tried {}: {message}", tried.join(", ")),
            tried: shell_probes(params, tried, false),
            ..end
        },
    }
}
