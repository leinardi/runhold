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

//! Log streams (`internal/transport/wire/wire_logs.go`).

use serde::{Deserialize, Serialize};

use super::ErrorCode;
use crate::go_json::is_zero;

/// The length `SwarmKit` gives task and node IDs.
const SWARM_OBJECT_ID_LEN: usize = 25;
/// The longest node name a log line may carry, a DNS name's.
const MAX_LOG_NODE_LEN: usize = 253;

/// The `params` key carrying an [`AgentLogsStartPayload`] as JSON (`wire.AgentLogsStartParam`).
pub const AGENT_LOGS_START_PARAM: &str = "start";

/// One log line (`wire.LogLine`). `task`, `slot` and `node` are set on a service stream only.
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct LogLine {
    /// RFC 3339 UTC.
    pub ts: String,
    /// `stdout` or `stderr`.
    pub stream: String,
    /// The line.
    pub line: String,
    /// The Swarm task ID.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub task: String,
    /// The replica slot; 0 is global or unresolved.
    #[serde(skip_serializing_if = "is_zero")]
    pub slot: i64,
    /// The node's host name, or its ID when unresolvable.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub node: String,
}

/// Whether `id` has the shape `SwarmKit` gives task and node IDs: 25 lower-case letters and digits
/// (`wire.ValidSwarmObjectID`).
#[must_use]
pub fn valid_swarm_object_id(id: &str) -> bool {
    id.len() == SWARM_OBJECT_ID_LEN
        && id
            .bytes()
            .all(|byte| byte.is_ascii_lowercase() || byte.is_ascii_digit())
}

/// Whether `name` is safe to show as a log line's node: 1 to 253 of `[A-Za-z0-9._-]`
/// (`wire.ValidLogNode`).
#[must_use]
pub fn valid_log_node(name: &str) -> bool {
    !name.is_empty()
        && name.len() <= MAX_LOG_NODE_LEN
        && name
            .bytes()
            .all(|byte| byte.is_ascii_alphanumeric() || matches!(byte, b'.' | b'_' | b'-'))
}

/// A batch of log lines for one stream (`wire.LogsChunkPayload`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct LogsChunkPayload {
    /// The stream.
    pub stream_id: String,
    /// The lines; `None` is Go's nil slice.
    pub lines: Option<Vec<LogLine>>,
}

/// The end of a log stream (`wire.LogsEndPayload`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct LogsEndPayload {
    /// The stream.
    pub stream_id: String,
    /// Why it ended: `eof`, `stopped`, `unsupported`, `error`.
    pub reason: String,
    /// The classified error, when the reason is one.
    #[serde(skip_serializing_if = "ErrorCode::is_empty")]
    pub code: ErrorCode,
    /// Its detail.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub message: String,
}

/// What an `agentlogs.start` asks for (`wire.AgentLogsStartPayload`).
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct AgentLogsStartPayload {
    /// The stream.
    pub stream_id: String,
    /// How many retained lines to send first; 0 is all of them.
    pub tail: i64,
    /// Whether to keep the stream open for later lines.
    pub follow: bool,
}
