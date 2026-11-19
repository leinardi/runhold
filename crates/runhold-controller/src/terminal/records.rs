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

//! The records a caller waits on (`manager_audit.go`): start, attach and end requested, each
//! written on the caller's task and failed closed, so the operation fails when its record
//! cannot be written. None carries a byte of the session.

use std::fmt::Display;

use runhold_protocol::go_json;
use serde::Serialize;

use super::session::AttachDecision;
use super::{
    AuditFailure, Handle, Manager, Owner, SYNC_AUDIT_TIMEOUT, StartParams, TerminalError,
    trigger_of,
};
use crate::audit::{
    AuditResult, Event, Outcome, TargetType, TerminalEvent, TerminalOutcome, host_or_empty,
};
use crate::auth::identity::Identity;
use crate::db::repo::containers::Container;
use crate::db::repo::{agents, nodes};

/// The `terminal.start` record's details (`startDetails`).
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct StartDetails<'a> {
    session_id: &'a str,
    agent_id: &'a str,
    #[serde(skip_serializing_if = "str::is_empty")]
    shell: &'a str,
    #[serde(skip_serializing_if = "str::is_empty")]
    cmd: &'a str,
}

/// The `terminal.attach` record's details (`attachDetails`).
#[derive(Serialize)]
#[expect(
    clippy::struct_excessive_bools,
    reason = "the record's JSON shape: four independent facts Go writes as four booleans"
)]
#[serde(rename_all = "camelCase")]
struct AttachDetails<'a> {
    session_id: &'a str,
    agent_id: &'a str,
    superseded: bool,
    same_client: bool,
    takeover: bool,
    replay_truncated: bool,
}

/// The `terminal.end_requested` record's details (`endRequestedDetails`).
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct EndRequestedDetails<'a> {
    session_id: &'a str,
    agent_id: &'a str,
    owner: &'a str,
}

/// A record's details as Go's `json.Marshal` writes them (`marshalDetails`); empty, and said so,
/// when they do not encode.
pub(super) fn details<T: Serialize>(value: &T) -> String {
    go_json::to_string(value).unwrap_or_else(|error| {
        tracing::warn!(err = %error, "terminal: marshal audit details");
        String::new()
    })
}

/// A terminal record of `event` against the container, its outcome to be filled in.
pub(super) fn terminal_outcome(event: TerminalEvent) -> TerminalOutcome {
    TerminalOutcome {
        event,
        node: String::new(),
        custom: false,
        takeover: false,
        duration_ms: 0,
        exit_code: None,
        end_reason: None,
        process_outcome: None,
    }
}

impl Manager {
    /// Writes `terminal.start` (`recordStartAuditSync`): the controller accepted the session,
    /// not that a shell was resolved, so it is written before anything is dispatched and an
    /// accepted session is never invisible. `custom` says only that a command other than the
    /// default shells was asked for; the command itself stays in the details, which never reach
    /// the API.
    pub(super) async fn record_start_audit(
        &self,
        owner: &Owner,
        params: &StartParams,
        session_id: &str,
        container: &Container,
    ) -> Result<(), TerminalError> {
        let agent_id = container.agent_id.as_deref().unwrap_or_default();
        let node_id = container.node_id.as_deref().unwrap_or_default();
        let shells = self.inner.config.default_shells.join(",");
        let (shell, cmd) = if params.cmd.is_empty() {
            (shells.as_str(), "")
        } else {
            ("", params.cmd.as_str())
        };
        let mut outcome = terminal_outcome(TerminalEvent::Start);
        outcome.node = self.session_hostname(node_id, agent_id).await;
        outcome.custom = !params.cmd.is_empty();
        let now = self.inner.clock.now();
        let event = Event {
            operation_id: String::new(),
            run_id: String::new(),
            trigger: trigger_of(owner.source),
            actor: owner.actor.clone(),
            target_type: TargetType::Container,
            target_id: params.container_id.clone(),
            target_name: container.name.clone(),
            node_id: node_id.to_owned(),
            action: "terminal.start".to_owned(),
            prev_state: details(&StartDetails {
                session_id,
                agent_id,
                shell,
                cmd,
            }),
            result: AuditResult::Success,
            error_details: String::new(),
            started_at: now,
            ended_at: Some(now),
            outcome: Some(Outcome::Terminal(outcome)),
        };
        self.record_sync(event, "terminal.start").await
    }

    /// The host a session was accepted on, for the record's phrase (`sessionHostname`). Best
    /// effort both ways: the node first, the more specific identity, then the agent, for a
    /// container not bound to a node yet. A failed lookup costs the phrase a word, never the
    /// session; a name that is not a host would void the whole outcome, so it is dropped.
    async fn session_hostname(&self, node_id: &str, agent_id: &str) -> String {
        let db = &self.inner.db;
        if !node_id.is_empty()
            && let Ok(Some(node)) = nodes::get_node_by_id(db, node_id).await
        {
            return host_or_empty(&node.hostname).to_owned();
        }
        match agents::get_agent_by_id(db, agent_id).await {
            Ok(Some(agent)) => host_or_empty(&agent.hostname).to_owned(),
            Ok(None) | Err(_) => String::new(),
        }
    }

    /// Writes `terminal.attach` before the replacement is final (`recordAttachAuditSync`).
    pub(super) async fn record_attach_audit(
        &self,
        handle: &Handle,
        owner: &Owner,
        decision: &AttachDecision,
    ) -> Result<(), TerminalError> {
        let mut outcome = terminal_outcome(TerminalEvent::Attach);
        outcome.takeover = decision.takeover;
        let now = self.inner.clock.now();
        let event = Event {
            operation_id: String::new(),
            run_id: String::new(),
            trigger: trigger_of(owner.source),
            actor: owner.actor.clone(),
            target_type: TargetType::Container,
            target_id: decision.container_id.clone(),
            target_name: decision.container_name.clone(),
            node_id: decision.node_id.clone(),
            action: "terminal.attach".to_owned(),
            prev_state: details(&AttachDetails {
                session_id: &handle.facts.id,
                agent_id: &decision.agent_id,
                superseded: decision.superseded,
                same_client: decision.same_client,
                takeover: decision.takeover,
                replay_truncated: decision.replay_truncated,
            }),
            result: AuditResult::Success,
            error_details: String::new(),
            started_at: now,
            ended_at: Some(now),
            outcome: Some(Outcome::Terminal(outcome)),
        };
        self.record_sync(event, "terminal.attach").await
    }

    /// Writes `terminal.end_requested` and fails closed (`RecordEndRequest`). The REST end calls
    /// it twice: with a success before submitting the end, so no session is stopped without the
    /// request recorded against whoever asked (not the owner the end record names), and with a
    /// failure if the end is then refused, so the trail shows no request that seems granted.
    /// The failure needs the session, the record's target; once it vanished, its own end record
    /// is the account.
    ///
    /// # Errors
    ///
    /// [`TerminalError::SessionNotFound`], or the record's failure.
    pub async fn record_end_request(
        &self,
        identity: &Identity,
        session_id: &str,
        result: AuditResult,
        cause: Option<&(dyn Display + Sync)>,
    ) -> Result<(), TerminalError> {
        let handle = self.lookup(session_id)?;
        let facts = &handle.facts;
        let now = self.inner.clock.now();
        let event = Event {
            operation_id: String::new(),
            run_id: String::new(),
            trigger: trigger_of(identity.source),
            actor: identity.actor.clone(),
            target_type: TargetType::Container,
            target_id: facts.container_id.clone(),
            target_name: facts.container_name.clone(),
            node_id: facts.node_id.clone(),
            action: "terminal.end_requested".to_owned(),
            prev_state: details(&EndRequestedDetails {
                session_id: &facts.id,
                agent_id: &facts.agent_id,
                owner: &facts.owner.actor,
            }),
            result,
            error_details: cause.map(ToString::to_string).unwrap_or_default(),
            started_at: now,
            ended_at: Some(now),
            outcome: Some(Outcome::Terminal(terminal_outcome(
                TerminalEvent::EndRequested,
            ))),
        };
        self.record_sync(event, "terminal.end_requested").await
    }

    /// Writes a record a caller waits on (`recordSync`), bounded by the audit lifetime so it
    /// cannot outlive the shutdown; a caller that gave up drops the write with its future.
    async fn record_sync(
        &self,
        mut event: Event,
        action: &'static str,
    ) -> Result<(), TerminalError> {
        let cancel = self.inner.audit_closed.child_token();
        let _cancel_on_return = cancel.clone().drop_guard();
        let written = tokio::select! {
            written = self.inner.auditor.record(&mut event, &cancel) => written,
            () = tokio::time::sleep(SYNC_AUDIT_TIMEOUT) => Err(AuditFailure::deadline()),
        };
        written.map_err(|reason| TerminalError::Audit { action, reason })
    }
}
