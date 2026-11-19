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

//! The live sessions (`sessions.go`): `GET /api/terminal/sessions` and
//! `DELETE /api/terminal/sessions/{sessionId}`.

use std::time::Duration;

use http::StatusCode;
use runhold_protocol::go_json::GoTime;
use serde::Serialize;
use tokio::sync::oneshot;
use tokio::time::{Instant, timeout_at};

use super::Handler;
use crate::api::common::{self, Response};
use crate::audit::AuditResult;
use crate::auth::identity::Identity;
use crate::dispatcher::{Caller, DispatchError};
use crate::terminal::{SessionInfo, TerminalError};

/// How long the list waits on the sessions' actors (`listSessionsTimeout`): a busy one still
/// answers, a wedged one costs a partial list, not a hung request.
const LIST_SESSIONS_TIMEOUT: Duration = Duration::from_secs(2);

/// One live session (`terminalSessionJSON`). It carries no output and no replay: a session's
/// contents leave the controller only through its owner's socket.
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct SessionJson<'a> {
    session_id: &'a str,
    container_id: &'a str,
    container_name: &'a str,
    node_id: &'a str,
    agent_id: &'a str,
    owner: OwnerJson<'a>,
    #[serde(skip_serializing_if = "str::is_empty")]
    shell: &'a str,
    state: &'static str,
    started_at: GoTime,
    last_input_at: GoTime,
    #[serde(skip_serializing_if = "Option::is_none")]
    attached_at: Option<GoTime>,
    #[serde(skip_serializing_if = "Option::is_none")]
    detached_at: Option<GoTime>,
    attach_count: i64,
}

/// A session's owner (`terminalOwnerJSON`).
#[derive(Serialize)]
struct OwnerJson<'a> {
    source: &'static str,
    actor: &'a str,
}

impl<'a> SessionJson<'a> {
    fn of(info: &'a SessionInfo) -> Self {
        Self {
            session_id: &info.id,
            container_id: &info.container_id,
            container_name: &info.container_name,
            node_id: &info.node_id,
            agent_id: &info.agent_id,
            owner: OwnerJson {
                source: info.owner.source.as_str(),
                actor: &info.owner.actor,
            },
            shell: &info.shell,
            state: info.state.as_str(),
            started_at: GoTime::utc(info.started_at),
            last_input_at: GoTime::utc(info.last_input_at),
            attached_at: info.attached_at.map(GoTime::utc),
            detached_at: info.detached_at.map(GoTime::utc),
            attach_count: info.attach_count,
        }
    }
}

impl Handler {
    /// Every live session, whoever started it (`ListSessions`): terminal access is admin-only,
    /// so ownership limits who may attach, not who may see that a session exists, which is what
    /// an operator needs to notice and end one. Empty when terminals are off.
    pub async fn list(&self) -> Response {
        let sessions = if self.manager.enabled() {
            self.manager
                .sessions(Instant::now() + LIST_SESSIONS_TIMEOUT)
                .await
        } else {
            Vec::new()
        };
        let items: Vec<SessionJson<'_>> = sessions.iter().map(SessionJson::of).collect();
        let total = items.len();
        common::list("encode terminal sessions", items, total)
    }

    /// Ends a session (`EndSession`): 204 once the controller stopped managing it and asked
    /// its agent to end it, not once the shell is gone; the session's own end record says what
    /// became of the process. The request is recorded first and fails closed, so no session is
    /// stopped without a record of who asked, who need not be its owner. The work runs apart
    /// from the request, so a browser leaving mid-request cannot leave it half done.
    pub async fn end(&self, identity: Option<&Identity>, session_id: &str) -> Response {
        if !self.manager.enabled() {
            return common::error(
                StatusCode::FORBIDDEN,
                "terminal_disabled",
                "terminal sessions are disabled",
            );
        }
        let Some(identity) = identity.cloned() else {
            return common::unauthenticated();
        };
        let op = match self
            .operations
            .detach(Caller::from_identity(Some(&identity), ""), Duration::ZERO)
        {
            Ok(op) => op,
            Err(refused) => {
                return common::dispatch_error("start operation", &DispatchError::from(refused));
            }
        };
        let (done, on_done) = oneshot::channel();
        let manager = self.manager.clone();
        let session_id = session_id.to_owned();
        self.operations.spawn(async move {
            let ended = timeout_at(op.deadline(), end_session(&manager, &identity, &session_id))
                .await
                .unwrap_or(Err(Failure::End(TerminalError::Timeout)));
            let _ = done.send(ended);
            drop(op);
        });
        match on_done.await {
            Ok(Ok(())) => {
                let mut response = Response::default();
                *response.status_mut() = StatusCode::NO_CONTENT;
                response
            }
            Ok(Err(Failure::Record(error))) => session_error(&error, "record terminal end request"),
            Ok(Err(Failure::End(error))) => session_error(&error, "end terminal session"),
            Err(_) => common::internal("end terminal session", &"the operation ended unanswered"),
        }
    }
}

/// Where an end failed.
enum Failure {
    /// The request's record could not be written; nothing was done.
    Record(TerminalError),
    /// The end was refused, after the request was recorded.
    End(TerminalError),
}

/// The record, then the end; a refused end records its refusal too, or the trail would show a
/// request that looks granted. Best effort: a session that vanished has nothing left to record
/// against, and its own end record is the account.
async fn end_session(
    manager: &crate::terminal::Manager,
    identity: &Identity,
    session_id: &str,
) -> Result<(), Failure> {
    manager
        .record_end_request(identity, session_id, AuditResult::Success, None)
        .await
        .map_err(Failure::Record)?;
    let Err(refused) = manager.end(identity, session_id).await else {
        return Ok(());
    };
    if let Err(error) = manager
        .record_end_request(identity, session_id, AuditResult::Failure, Some(&refused))
        .await
    {
        // The request is already answered; the log is the only place left to say so.
        tracing::warn!(
            session_id,
            err = %error,
            "record refused terminal end request"
        );
    }
    Err(Failure::End(refused))
}

/// A manager error as the routes' status (`writeSessionErr`): a session that ended or began
/// ending in between is a 404 or a 409, since nothing was done to it here.
fn session_error(error: &TerminalError, action: &str) -> Response {
    match error {
        TerminalError::SessionNotFound => common::not_found(),
        TerminalError::SessionEnding => common::error(
            StatusCode::CONFLICT,
            "session_ending",
            "the terminal session is already ending",
        ),
        TerminalError::Disabled
        | TerminalError::ContainerNotFound
        | TerminalError::NoAgent
        | TerminalError::SessionLimit
        | TerminalError::Closing
        | TerminalError::NotOwner
        | TerminalError::SessionStarting
        | TerminalError::AlreadyAttached
        | TerminalError::StaleAttachment
        | TerminalError::OutboundFull
        | TerminalError::PreviousAborted(_)
        | TerminalError::Lookup { .. }
        | TerminalError::Audit { .. }
        | TerminalError::Send { .. }
        | TerminalError::Build(_)
        | TerminalError::Timeout => common::internal(action, error),
    }
}
