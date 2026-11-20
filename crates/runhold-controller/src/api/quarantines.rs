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

//! The action quarantines (`internal/api/quarantines`): `GET /api/quarantines`, the targets
//! blocked after an unresolved outcome, and the admin acknowledgement that clears one.
//!
//! A quarantine says "the last mutation against this target may still be running". Only a
//! person can end it, because only a person can go and look: nothing automatic clears it, an
//! inventory cycle least of all.
//!
//! The acknowledgement is a controller-local mutation whose audit row shares the transaction
//! with the delete it records (class (a) of the audit policy): a cleared block and the record of
//! who cleared it are one fact, and a rollback leaves nothing to account for, so no failure row
//! is written. The work runs on the operation's own task, so a client that goes away
//! mid-acknowledgement abandons nothing.

use std::sync::Arc;
use std::time::Duration;

use clock::Clock;
use http::StatusCode;
use jiff::Timestamp;
use runhold_protocol::go_json;
use serde::Serialize;
use sqlx::SqlitePool;
use tokio::sync::oneshot;

use crate::api::common::{self, Response};
use crate::audit::{
    AuditPublisher, AuditResult, Event, Outcome, ReasonOutcome, ReasonPhase, ReasonSlug, TargetType,
};
use crate::auth::identity::Identity;
use crate::db::repo::action_lifecycle::{self, ActionQuarantine};
use crate::db::stamp;
use crate::dispatcher::{Caller, DispatchError, Op, Tracker};

#[cfg(test)]
pub(crate) mod tests;

/// The audited action (`ActionQuarantineAcknowledge`).
pub const ACTION_QUARANTINE_ACKNOWLEDGE: &str = "quarantine.acknowledge";

/// One blocked target (`quarantineJSON`).
#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
struct QuarantineJson<'row> {
    target_type: &'row str,
    target_id: &'row str,
    operation_id: &'row str,
    reason: &'row str,
    created_at: String,
}

/// The cleared block, kept as the acknowledgement's before-state (`acknowledgedJSON`), so the
/// trail links the acknowledgement to the operation it acknowledges.
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct Acknowledged<'row> {
    operation_id: &'row str,
    reason: &'row str,
    created_at: String,
}

/// Why an acknowledgement committed nothing.
#[derive(Debug, thiserror::Error)]
enum AcknowledgeError {
    /// Another acknowledgement of the same target committed first (`errAlreadyAcknowledged`).
    #[error("quarantine already acknowledged")]
    AlreadyAcknowledged,
    #[error("begin acknowledge transaction: begin transaction: {0}")]
    Begin(#[source] sqlx::Error),
    #[error("clear quarantine: clear quarantine for {target_type}/{target_id}: {source}")]
    Clear {
        target_type: String,
        target_id: String,
        #[source]
        source: sqlx::Error,
    },
    /// The stored block names a kind of object the audit log cannot record, which the log's own
    /// check would refuse in Go's insert.
    #[error("record acknowledgement: unknown target type {0:?}")]
    TargetType(String),
    #[error("record acknowledgement: record audit event: insert audit event: {0}")]
    Record(#[source] sqlx::Error),
    #[error("commit acknowledgement: {0}")]
    Commit(#[source] sqlx::Error),
    /// The operation's budget ran out first; the transaction rolled back.
    #[error("context deadline exceeded")]
    DeadlineExceeded,
    /// The operation's task ended without an answer.
    #[error("the operation ended without a result")]
    NoResult,
}

/// `GET /api/quarantines` and `POST /api/quarantines/{targetType}/{targetId}/acknowledge`
/// (`quarantines.Handler`).
#[derive(Clone)]
pub struct Handler {
    db: SqlitePool,
    publisher: Arc<dyn AuditPublisher>,
    tracker: Tracker,
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for Handler {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Handler")
            .field("publisher", &self.publisher)
            .finish_non_exhaustive()
    }
}

impl Handler {
    /// The quarantines in `db`; an acknowledgement is announced through `publisher` once it
    /// commits and admitted by `tracker`.
    #[must_use]
    pub fn new(
        db: SqlitePool,
        publisher: Arc<dyn AuditPublisher>,
        tracker: Tracker,
        clock: Arc<dyn Clock>,
    ) -> Self {
        Self {
            db,
            publisher,
            tracker,
            clock,
        }
    }

    /// `GET /api/quarantines` (`List`): every blocked target, oldest block first.
    pub async fn list(&self) -> Response {
        let rows = match action_lifecycle::list_action_quarantines(&self.db).await {
            Ok(rows) => rows,
            Err(error) => return common::internal("list quarantines", &error),
        };
        let items: Vec<QuarantineJson<'_>> = rows
            .iter()
            .map(|row| QuarantineJson {
                target_type: &row.target_type,
                target_id: &row.target_id,
                operation_id: &row.operation_id,
                reason: &row.reason,
                created_at: stamp::rfc3339(row.created_at),
            })
            .collect();
        let total = items.len();
        common::list("encode quarantines", items, total)
    }

    /// Clears the block on `target_type`/`target_id` for `identity` (`Acknowledge`): 204, 404
    /// when there is none (or another acknowledgement cleared it first), 503 once admission is
    /// closed. An operator is asserting they checked what the unresolved mutation did, a
    /// decision worth its own record.
    pub async fn acknowledge(
        &self,
        identity: Option<&Identity>,
        target_type: &str,
        target_id: &str,
    ) -> Response {
        let quarantine =
            match action_lifecycle::get_action_quarantine(&self.db, target_type, target_id).await {
                Ok(Some(quarantine)) => quarantine,
                Ok(None) => return common::not_found(),
                Err(error) => return common::internal("get quarantine", &error),
            };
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
        let handler = self.clone();
        self.tracker.spawn(async move {
            let outcome = handler.acknowledge_within(&op, &quarantine).await;
            let _ = done.send(outcome);
            // The slot is released after the commit, as Go's deferred Cancel.
            drop(op);
        });
        match on_done.await.unwrap_or(Err(AcknowledgeError::NoResult)) {
            Ok(()) => {
                let mut response = Response::default();
                *response.status_mut() = StatusCode::NO_CONTENT;
                response
            }
            // Someone acknowledged it between the read and the delete: nothing was done here, so
            // nothing is audited here either.
            Err(AcknowledgeError::AlreadyAcknowledged) => common::not_found(),
            Err(error) => common::internal("acknowledge quarantine", &error),
        }
    }

    /// The commit, bounded by the operation's budget.
    async fn acknowledge_within(
        &self,
        op: &Op,
        quarantine: &ActionQuarantine,
    ) -> Result<(), AcknowledgeError> {
        tokio::time::timeout_at(op.deadline(), self.commit(quarantine, op.caller()))
            .await
            .unwrap_or(Err(AcknowledgeError::DeadlineExceeded))
    }

    /// The delete and its audit row in one transaction, announced once it commits
    /// (`commitAcknowledgement`). An audit insert that fails rolls the delete back, so the
    /// target stays blocked: no block is ever cleared with no record of who cleared it.
    async fn commit(
        &self,
        quarantine: &ActionQuarantine,
        caller: &Caller,
    ) -> Result<(), AcknowledgeError> {
        let mut transaction = self.db.begin().await.map_err(AcknowledgeError::Begin)?;
        let cleared = action_lifecycle::delete_action_quarantine(
            &mut *transaction,
            &quarantine.target_type,
            &quarantine.target_id,
        )
        .await
        .map_err(|source| AcknowledgeError::Clear {
            target_type: quarantine.target_type.clone(),
            target_id: quarantine.target_id.clone(),
            source,
        })?;
        if !cleared {
            return Err(AcknowledgeError::AlreadyAcknowledged);
        }
        let event = acknowledgement_event(quarantine, caller, self.clock.now())?;
        event
            .insert(&mut *transaction)
            .await
            .map_err(AcknowledgeError::Record)?;
        transaction
            .commit()
            .await
            .map_err(AcknowledgeError::Commit)?;
        self.publisher.publish_audit(&event);
        Ok(())
    }
}

/// The acknowledgement's audit row (`acknowledgementEvent`). The cleared block goes in the
/// before-state, not the error text: that column is a failure's message, which the sinks export
/// verbatim, so a consumer alerting on it would be paged by a successful acknowledgement.
fn acknowledgement_event(
    quarantine: &ActionQuarantine,
    caller: &Caller,
    now: Timestamp,
) -> Result<Event, AcknowledgeError> {
    let target_type: TargetType = quarantine
        .target_type
        .parse()
        .map_err(|_| AcknowledgeError::TargetType(quarantine.target_type.clone()))?;
    let prev_state = go_json::to_string(&Acknowledged {
        operation_id: &quarantine.operation_id,
        reason: &quarantine.reason,
        created_at: stamp::rfc3339(quarantine.created_at),
    })
    .unwrap_or_else(|error| {
        // Losing the provenance must not lose the event: the acknowledgement still happened.
        tracing::error!(err = %error, "encode acknowledged quarantine");
        String::new()
    });
    Ok(Event {
        operation_id: uuid::Uuid::new_v4().to_string(),
        run_id: String::new(),
        trigger: caller.trigger,
        actor: caller.actor.clone(),
        target_type,
        target_id: quarantine.target_id.clone(),
        target_name: String::new(),
        node_id: String::new(),
        action: ACTION_QUARANTINE_ACKNOWLEDGE.to_owned(),
        prev_state,
        result: AuditResult::Success,
        error_details: String::new(),
        started_at: now,
        ended_at: Some(now),
        // Cleared, not blocked: this row lifts the block, whose own provenance is the
        // before-state.
        outcome: Some(Outcome::Reason(ReasonOutcome {
            phase: ReasonPhase::Cleared,
            reason: ReasonSlug::Quarantined,
            registry_host: String::new(),
        })),
    })
}
