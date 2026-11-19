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

//! An agent's revocation (`internal/api/agents/revoke.go`): the credential withdrawn and its
//! audit row written in one transaction, inside the hub's fence on the agent's session.
//!
//! A controller-local mutation whose row shares the transaction (class (a) of the audit
//! policy): a rollback leaves nothing to account for, so no failure row is written. The work
//! runs on the operation's own task, so a client that goes away mid-revoke abandons nothing: the
//! revocation commits, or rolls back, on its own.

use std::sync::Arc;
use std::time::Duration;

use clock::Clock;
use http::StatusCode;
use jiff::Timestamp;
use runhold_protocol::go_json;
use runhold_protocol::go_text::quote;
use serde::Serialize;
use sqlx::SqlitePool;
use tokio::sync::oneshot;

use crate::api::common::{self, Response};
use crate::audit::{AuditPublisher, AuditResult, Event, TargetType};
use crate::auth::identity::Identity;
use crate::db::repo::agents::{self, Agent};
use crate::dispatcher::{Caller, DispatchError, Op, Tracker};
use crate::hub::Hub;

#[cfg(test)]
pub(crate) mod tests;

/// The audited action (`ActionAgentRevoke`).
pub const ACTION_AGENT_REVOKE: &str = "agent.revoke";

/// The before-state the audit row keeps (`revokedStateJSON`).
#[derive(Serialize)]
struct RevokedState<'agent> {
    hostname: &'agent str,
    status: &'agent str,
}

/// Why a revocation committed nothing.
#[derive(Debug, thiserror::Error)]
enum RevokeError {
    /// Another revocation committed first (`errAlreadyRevoked`).
    #[error("agent already revoked")]
    AlreadyRevoked,
    #[error("begin revoke transaction: begin transaction: {0}")]
    Begin(#[source] sqlx::Error),
    #[error("revoke agent: revoke agent {}: {source}", quote(.agent_id))]
    Revoke {
        agent_id: String,
        #[source]
        source: sqlx::Error,
    },
    #[error("record revocation: record audit event: insert audit event: {0}")]
    Record(#[source] sqlx::Error),
    #[error("commit revocation: {0}")]
    Commit(#[source] sqlx::Error),
    /// The operation's budget ran out first; the transaction rolled back.
    #[error("context deadline exceeded")]
    DeadlineExceeded,
    /// The operation's task ended without an answer.
    #[error("the operation ended without a result")]
    NoResult,
}

/// `POST /api/agents/{agentId}/revoke` (`Handler.Revoke`).
#[derive(Clone)]
pub struct Revoker {
    db: SqlitePool,
    hub: Hub,
    publisher: Arc<dyn AuditPublisher>,
    tracker: Tracker,
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for Revoker {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Revoker")
            .field("publisher", &self.publisher)
            .finish_non_exhaustive()
    }
}

impl Revoker {
    /// Revocations of the agents in `db`, fenced by `hub`, announced through `publisher`,
    /// admitted by `tracker`.
    #[must_use]
    pub fn new(
        db: SqlitePool,
        hub: Hub,
        publisher: Arc<dyn AuditPublisher>,
        tracker: Tracker,
        clock: Arc<dyn Clock>,
    ) -> Self {
        Self {
            db,
            hub,
            publisher,
            tracker,
            clock,
        }
    }

    /// Withdraws `agent_id`'s credential for `identity`: 204, 404 for an unknown agent, 409
    /// `agent_revoked` for one revoked already, 503 once admission is closed.
    pub async fn revoke(&self, identity: Option<&Identity>, agent_id: &str) -> Response {
        let agent = match agents::get_agent_by_id(&self.db, agent_id).await {
            Ok(Some(agent)) => agent,
            Ok(None) => return common::not_found(),
            Err(error) => return common::internal("get agent", &error),
        };
        if agent.revoked_at.is_some() {
            return already_revoked();
        }
        let op = match self
            .tracker
            .detach(Caller::from_identity(identity, ""), Duration::ZERO)
        {
            Ok(op) => op,
            Err(refused) => {
                return common::dispatch_error("start operation", &DispatchError::from(refused));
            }
        };
        let (done, on_done) = oneshot::channel();
        let revoker = self.clone();
        let target = agent.clone();
        self.tracker.spawn(async move {
            let outcome = revoker.revoke_within(&op, &target).await;
            let _ = done.send(outcome);
            // The slot is released after the commit, as Go's deferred Cancel.
            drop(op);
        });
        match on_done.await.unwrap_or(Err(RevokeError::NoResult)) {
            Ok(()) => {
                tracing::info!(
                    agent_id,
                    hostname = agent.hostname,
                    "agent credential revoked"
                );
                let mut response = Response::default();
                *response.status_mut() = StatusCode::NO_CONTENT;
                response
            }
            Err(RevokeError::AlreadyRevoked) => already_revoked(),
            Err(error) => common::internal("revoke agent", &error),
        }
    }

    /// The fenced commit, the commit alone bounded by the operation's budget. A revocation that
    /// committed has taken effect, so the session teardown after it always finishes: cut, it
    /// would leave the revoked agent's session open and answer 500 for a credential already
    /// withdrawn. Go's teardown runs on the expired context too, which fails only its writes.
    async fn revoke_within(&self, op: &Op, agent: &Agent) -> Result<(), RevokeError> {
        let caller = op.caller().clone();
        let commit = async {
            tokio::time::timeout_at(op.deadline(), self.commit(agent, &caller))
                .await
                .unwrap_or(Err(RevokeError::DeadlineExceeded))
        };
        self.hub.revoke_agent(&agent.agent_id, commit).await
    }

    /// The revocation and its audit row in one transaction, announced once it commits
    /// (`commitRevocation`).
    async fn commit(&self, agent: &Agent, caller: &Caller) -> Result<(), RevokeError> {
        let mut transaction = self.db.begin().await.map_err(RevokeError::Begin)?;
        let now = self.clock.now();
        let revoked = agents::revoke_agent(&mut *transaction, &agent.agent_id, now)
            .await
            .map_err(|source| RevokeError::Revoke {
                agent_id: agent.agent_id.clone(),
                source,
            })?;
        if !revoked {
            return Err(RevokeError::AlreadyRevoked);
        }
        let event = revocation_event(agent, caller, now);
        event
            .insert(&mut *transaction)
            .await
            .map_err(RevokeError::Record)?;
        transaction.commit().await.map_err(RevokeError::Commit)?;
        self.publisher.publish_audit(&event);
        Ok(())
    }
}

/// The revocation's audit row (`revocationEvent`).
fn revocation_event(agent: &Agent, caller: &Caller, now: Timestamp) -> Event {
    let prev_state = go_json::to_string(&RevokedState {
        hostname: &agent.hostname,
        status: &agent.status,
    })
    .unwrap_or_else(|error| {
        tracing::error!(err = %error, "encode revoked agent state");
        String::new()
    });
    let target_name = if agent.display_name.is_empty() {
        &agent.hostname
    } else {
        &agent.display_name
    };
    Event {
        operation_id: uuid::Uuid::new_v4().to_string(),
        run_id: String::new(),
        trigger: caller.trigger,
        actor: caller.actor.clone(),
        target_type: TargetType::Agent,
        target_id: agent.agent_id.clone(),
        target_name: target_name.clone(),
        node_id: agent.node_id.clone().unwrap_or_default(),
        action: ACTION_AGENT_REVOKE.to_owned(),
        prev_state,
        result: AuditResult::Success,
        error_details: String::new(),
        started_at: now,
        ended_at: Some(now),
        outcome: None,
    }
}

/// 409 `agent_revoked` (`writeAlreadyRevoked`).
fn already_revoked() -> Response {
    common::error(
        StatusCode::CONFLICT,
        "agent_revoked",
        "this agent's credential has already been revoked",
    )
}
