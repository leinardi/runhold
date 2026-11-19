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
//! The two projections of an [`Event`] that leave the controller (`stream.go`, `sink.go`'s
//! `sinkPayload`): the browser stream's, which never carries the before-state, and the sinks',
//! which does except for a terminal action. Both redact the error text and drop an outcome that
//! does not validate.

use runhold_protocol::go_json::GoTime;
use runhold_protocol::redact;
use serde::Serialize;

use super::{Event, Outcome};

#[cfg(test)]
mod tests;

/// The prefix of every terminal session action, whose sink payload is stripped.
const TERMINAL_ACTION_PREFIX: &str = "terminal.";

/// An audit event as the browser stream publishes it (`audit.StreamEvent`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct StreamEvent {
    /// The operation.
    pub operation_id: String,
    /// The maintenance run.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub run_id: String,
    /// What started it.
    pub trigger: String,
    /// Who.
    pub actor: String,
    /// What kind of object.
    pub target_type: String,
    /// Which one.
    pub target_id: String,
    /// Its name.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub target_name: String,
    /// Its node.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub node_id: String,
    /// The action.
    pub action: String,
    /// The result.
    pub result: String,
    /// The failure's redacted text.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub error_details: String,
    /// What it did, when that validates.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub outcome: Option<Outcome>,
    /// When it started.
    pub started_at: GoTime,
    /// When it ended.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub ended_at: Option<GoTime>,
}

impl StreamEvent {
    /// The browser's projection of `event` (`audit.NewStreamEvent`): no before-state, which can
    /// hold a pre-mutation snapshot (security.md §5.7).
    #[must_use]
    pub fn new(event: &Event) -> Self {
        Self {
            operation_id: event.operation_id.clone(),
            run_id: event.run_id.clone(),
            trigger: event.trigger.as_str().to_owned(),
            actor: event.actor.clone(),
            target_type: event.target_type.as_str().to_owned(),
            target_id: event.target_id.clone(),
            target_name: event.target_name.clone(),
            node_id: event.node_id.clone(),
            action: event.action.clone(),
            result: event.result.as_str().to_owned(),
            error_details: redact::credentials(&event.error_details),
            outcome: valid_outcome(event),
            started_at: GoTime::utc(event.started_at),
            ended_at: event.ended_at.map(GoTime::utc),
        }
    }
}

/// An audit event as a sink receives it (`sinkPayload`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct SinkPayload {
    /// The operation.
    pub operation_id: String,
    /// The maintenance run.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub run_id: String,
    /// What started it.
    pub trigger: String,
    /// Who.
    pub actor: String,
    /// What kind of object.
    pub target_type: String,
    /// Which one.
    pub target_id: String,
    /// Its name.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub target_name: String,
    /// Its node.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub node_id: String,
    /// The action.
    pub action: String,
    /// The before-state; empty for a terminal action.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub prev_state: String,
    /// The result.
    pub result: String,
    /// The failure's redacted text; empty for a terminal action.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub error_details: String,
    /// What it did, when that validates; none for a terminal action.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub outcome: Option<Outcome>,
    /// When it started.
    pub started_at: GoTime,
    /// When it ended.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub ended_at: Option<GoTime>,
}

impl SinkPayload {
    /// A sink's projection of `event` (`newSinkPayload`). A terminal action's before-state,
    /// error text and outcome are dropped: a session's metadata may carry what was typed, and
    /// terminal contents never leave the controller (security.md §5.6).
    #[must_use]
    pub fn new(event: &Event) -> Self {
        let mut payload = Self {
            operation_id: event.operation_id.clone(),
            run_id: event.run_id.clone(),
            trigger: event.trigger.as_str().to_owned(),
            actor: event.actor.clone(),
            target_type: event.target_type.as_str().to_owned(),
            target_id: event.target_id.clone(),
            target_name: event.target_name.clone(),
            node_id: event.node_id.clone(),
            action: event.action.clone(),
            prev_state: event.prev_state.clone(),
            result: event.result.as_str().to_owned(),
            error_details: redact::credentials(&event.error_details),
            outcome: valid_outcome(event),
            started_at: GoTime::utc(event.started_at),
            ended_at: event.ended_at.map(GoTime::utc),
        };
        if event.action.starts_with(TERMINAL_ACTION_PREFIX) {
            payload.prev_state.clear();
            payload.error_details.clear();
            payload.outcome = None;
        }
        payload
    }
}

fn valid_outcome(event: &Event) -> Option<Outcome> {
    event.outcome.clone().filter(Outcome::is_valid)
}
