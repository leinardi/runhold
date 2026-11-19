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

//! The records a session writes on its own (`manager_audit.go`), through the audit queue: no
//! caller waits on them, and the actor must not block, but they must not be lost either.

use serde::Serialize;

use super::super::records::{details, terminal_outcome};
use super::Session;
use crate::audit::{
    AuditResult, Event, Outcome, TargetType, TerminalEvent, end_reason_of, process_outcome_of,
};

/// The `terminal.detach` record's details (`detachDetails`).
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct DetachDetails<'a> {
    session_id: &'a str,
    agent_id: &'a str,
    reason: &'a str,
}

/// The `terminal.end` record's details (`endDetails`).
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct EndDetails<'a> {
    duration_ms: i64,
    #[serde(skip_serializing_if = "Option::is_none")]
    exit_code: Option<i64>,
    reason: &'a str,
    #[serde(skip_serializing_if = "str::is_empty")]
    end_requested: &'a str,
    #[serde(skip_serializing_if = "str::is_empty")]
    ended_by: &'a str,
    #[serde(skip_serializing_if = "is_false")]
    agent_reported_stopped: bool,
    #[serde(skip_serializing_if = "is_false")]
    agent_disconnected: bool,
    attach_count: i64,
    process_outcome: &'a str,
}

#[expect(
    clippy::trivially_copy_pass_by_ref,
    reason = "serde's skip_serializing_if passes the field by reference"
)]
const fn is_false(value: &bool) -> bool {
    !*value
}

impl Session {
    /// A record of this session's container, `action` with `prev_state`, at the current time.
    fn event(&self, action: &str, prev_state: String, outcome: Outcome) -> Event {
        let now = self.now();
        let facts = &self.facts;
        Event {
            operation_id: String::new(),
            run_id: String::new(),
            trigger: facts.trigger,
            actor: facts.owner.actor.clone(),
            target_type: TargetType::Container,
            target_id: facts.container_id.clone(),
            target_name: facts.container_name.clone(),
            node_id: facts.node_id.clone(),
            action: action.to_owned(),
            prev_state,
            result: AuditResult::Success,
            error_details: String::new(),
            started_at: now,
            ended_at: Some(now),
            outcome: Some(outcome),
        }
    }

    /// Records an attachment going away (`queueDetachAudit`).
    pub(super) fn queue_detach_audit(&self, why: &str) {
        let prev_state = details(&DetachDetails {
            session_id: &self.facts.id,
            agent_id: &self.facts.agent_id,
            reason: why,
        });
        let event = self.event(
            "terminal.detach",
            prev_state,
            Outcome::Terminal(terminal_outcome(TerminalEvent::Detach)),
        );
        self.mgr.audit_queue.submit(event);
    }

    /// Records the end (`recordEndAudit`). The details say what the controller knows: why it
    /// ended, whether the agent confirmed the stop, whether the agent was still connected; never
    /// that the process exited, which the controller cannot observe.
    pub(super) fn record_end_audit(&self) {
        let ended_at = self.now();
        let duration_ms = i64::try_from(ended_at.duration_since(self.facts.started_at).as_millis())
            .unwrap_or(i64::MAX);
        // Unknown unless the agent said otherwise: an expired end wait, a disconnect and an
        // older agent all leave the process's fate unreported.
        let process_outcome = process_outcome_of(self.process_outcome.as_str());
        // When the agent's account won over the cause the controller asked for, the request is
        // still recorded, or the trail would show a session ending on its own with no sign
        // anyone asked.
        let end_requested = if self.end_cause.is_empty() || self.end_cause == self.end_reason {
            ""
        } else {
            self.end_cause.as_str()
        };
        let prev_state = details(&EndDetails {
            duration_ms,
            exit_code: self.exit_code,
            reason: &self.end_reason,
            end_requested,
            ended_by: &self.ended_by,
            agent_reported_stopped: self.agent_reported_stopped,
            agent_disconnected: self.agent_disconnected,
            attach_count: self.attach_count,
            process_outcome: process_outcome.as_str(),
        });
        let mut outcome = terminal_outcome(TerminalEvent::End);
        outcome.duration_ms = duration_ms;
        outcome.exit_code = self.exit_code;
        outcome.end_reason = end_reason_of(&self.end_reason);
        outcome.process_outcome = Some(process_outcome);
        let mut event = self.event("terminal.end", prev_state, Outcome::Terminal(outcome));
        event.started_at = ended_at;
        event.ended_at = Some(ended_at);
        self.mgr.audit_queue.submit(event);
    }
}
