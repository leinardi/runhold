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

//! Terminal sessions (`internal/transport/wire/wire_terminal.go`).

use std::time::Duration;

use serde::{Deserialize, Serialize};

use super::ErrorCode;
use crate::go_enum::go_string_enum;
use crate::go_json::base64_bytes_opt;

/// How long an agent's terminal teardown may take before it gives up (`TerminalTeardownBudget`).
pub const TERMINAL_TEARDOWN_BUDGET: Duration = Duration::from_secs(4);
/// The final inspect after a teardown that established nothing (`TerminalFinalInspectBudget`).
pub const TERMINAL_FINAL_INSPECT_BUDGET: Duration = Duration::from_secs(1);
/// The longest an agent takes to answer a `terminal.stop` with its `terminal.end`.
pub const TERMINAL_END_BUDGET: Duration =
    TERMINAL_TEARDOWN_BUDGET.saturating_add(TERMINAL_FINAL_INSPECT_BUDGET);

/// The most one `terminal.output` frame carries (the agent's `outputChunkSize`), well under
/// [`super::MAX_MESSAGE_BYTES`]; the controller sizes its terminal sink budget by it.
pub const TERMINAL_OUTPUT_CHUNK_BYTES: usize = 32 * 1024;

/// A `terminal.start`'s parameters, JSON in `params["start"]` (`wire.TerminalStartParams`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct TerminalStartParams {
    /// A custom command, run with no shell; empty probes the candidates instead.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub cmd: String,
    /// The shell paths tried in order.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub candidates: Vec<String>,
    /// The TTY width.
    pub cols: u16,
    /// The TTY height.
    pub rows: u16,
}

/// A chunk of exec output (`wire.TerminalOutputPayload`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct TerminalOutputPayload {
    /// The session.
    pub session_id: String,
    /// The bytes, as base64; `None` is Go's nil slice.
    #[serde(with = "base64_bytes_opt")]
    pub data: Option<Vec<u8>>,
}

/// Raw stdin bytes from the browser (`wire.TerminalInputPayload`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct TerminalInputPayload {
    /// The session.
    pub session_id: String,
    /// The bytes, as base64; `None` is Go's nil slice.
    #[serde(with = "base64_bytes_opt")]
    pub data: Option<Vec<u8>>,
}

/// A TTY resize (`wire.TerminalResizePayload`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct TerminalResizePayload {
    /// The session.
    pub session_id: String,
    /// The width.
    pub cols: u16,
    /// The height.
    pub rows: u16,
}

/// One shell candidate tried while negotiating (`wire.TerminalShellProbe`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct TerminalShellProbe {
    /// The candidate.
    pub path: String,
    /// Whether it started.
    pub found: bool,
}

/// A terminal session's process is running (`wire.TerminalStartedPayload`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct TerminalStartedPayload {
    /// The session.
    pub session_id: String,
    /// The candidate or custom command that started.
    pub shell: String,
    /// The probe trace that chose it; empty for a custom command.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub tried: Vec<TerminalShellProbe>,
}

go_string_enum! {
    /// What the agent established about a session's process by its end (`wire.ProcessOutcome`).
    ProcessOutcome {
        /// An inspect said the process is not running.
        Exited => "exited",
        /// The final inspect said it is still running.
        Running => "running",
        /// Go's `ProcessUnknown`: the final inspect failed, or the teardown ran out of time
        /// before it.
        Undetermined => "unknown",
        /// No exec process ever started.
        NotStarted => "not_started",
    }
}

/// A terminal session has ended (`wire.TerminalEndPayload`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct TerminalEndPayload {
    /// The session.
    pub session_id: String,
    /// Why: `eof`, `stopped`, `shell_not_found`, `error`.
    pub reason: String,
    /// The classified error, when the reason is one.
    #[serde(skip_serializing_if = "ErrorCode::is_empty")]
    pub code: ErrorCode,
    /// Its detail.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub message: String,
    /// The exit code; `None` when the process never started.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub exit_code: Option<i64>,
    /// The probe trace on a `shell_not_found` end.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub tried: Vec<TerminalShellProbe>,
    /// What became of the exec process; omitted by an agent that predates it.
    #[serde(skip_serializing_if = "ProcessOutcome::is_empty")]
    pub process_outcome: ProcessOutcome,
}
