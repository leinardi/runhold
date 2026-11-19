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
 *
 */

//! The envelopes a session sends its agent, and the end it reads back (`envelopes.go`).

use std::collections::BTreeMap;

use jiff::Timestamp;
use runhold_protocol::go_json::{self, GoTime};
use runhold_protocol::wire::{
    ActionRequestPayload, ActionType, Envelope, MessageType, PayloadError, TerminalEndPayload,
    TerminalStartParams,
};
use serde::Serialize;

/// The `terminal.start` action for `session_id` in `container_id`, its parameters as JSON in
/// `params["start"]` (`buildTerminalStartEnvelope`).
pub(super) fn start(
    session_id: &str,
    container_id: &str,
    params: &TerminalStartParams,
    now: Timestamp,
) -> Result<Envelope, PayloadError> {
    let start = go_json::to_string(params)?;
    action(
        &ActionRequestPayload {
            action: ActionType::TerminalStart,
            target_id: container_id.to_owned(),
            params: BTreeMap::from([
                ("session_id".to_owned(), session_id.to_owned()),
                ("start".to_owned(), start),
            ]),
            ..ActionRequestPayload::default()
        },
        now,
    )
}

/// The `terminal.stop` action for `session_id` (`buildTerminalStopEnvelope`).
pub(super) fn stop(session_id: &str, now: Timestamp) -> Result<Envelope, PayloadError> {
    action(
        &ActionRequestPayload {
            action: ActionType::TerminalStop,
            params: BTreeMap::from([("session_id".to_owned(), session_id.to_owned())]),
            ..ActionRequestPayload::default()
        },
        now,
    )
}

fn action(payload: &ActionRequestPayload, now: Timestamp) -> Result<Envelope, PayloadError> {
    frame(MessageType::ActionRequest, payload, now)
}

/// A terminal frame of `message_type` carrying `payload` (`buildTerminalFrameEnvelope`).
pub(super) fn frame<T: Serialize>(
    message_type: MessageType,
    payload: &T,
    now: Timestamp,
) -> Result<Envelope, PayloadError> {
    Envelope::new(
        message_type,
        uuid::Uuid::new_v4().to_string(),
        GoTime::utc(now),
        payload,
    )
}

/// The agent's `terminal.end` (`parseTerminalEnd`): one that does not decode still ends the
/// session, as `error`, the most the controller can honestly say about it.
pub(super) fn parse_end(envelope: &Envelope) -> TerminalEndPayload {
    envelope
        .payload::<TerminalEndPayload>()
        .unwrap_or_else(|_| TerminalEndPayload {
            reason: "error".to_owned(),
            ..TerminalEndPayload::default()
        })
}
