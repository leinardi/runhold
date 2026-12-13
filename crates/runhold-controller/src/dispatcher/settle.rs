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
//! The lease before a dispatch and the settle after it (`checkQuarantine`, `describeBusy`,
//! `settle`, `publish`): the target is refused while quarantined, leased by recording its intent,
//! and settled by the claim-append-delete transaction, after which the event is published.

use jiff::Timestamp;
use runhold_protocol::wire::ActionResultPayload;
use tokio::time::timeout_at;

use super::outcome::ActionOutcome;
use super::{Dispatch, DispatchError, Dispatcher, Options};
use crate::audit::{self, AuditResult, Event, marshal_outcome};
use crate::db::repo::action_lifecycle::{self, AcquireError, ActionIntent, ActionQuarantine};
use crate::db::repo::audit_events::{self, NewAuditEvent};
use crate::db::stamp;

/// The quarantine reason of an outcome nobody can know (`quarantineReasonIndeterminate`).
const QUARANTINE_REASON_INDETERMINATE: &str = "indeterminate_outcome";

/// Why the settle wrote nothing.
#[derive(Debug, thiserror::Error)]
pub(super) enum SettleError {
    /// The transaction failed; the intent stays for the sweep.
    #[error(transparent)]
    Store(#[from] action_lifecycle::SettleError),
    /// The operation's budget ended first (Go's operation context).
    #[error("context deadline exceeded")]
    DeadlineExceeded,
}

impl Dispatcher {
    /// Refuses a quarantined target, then leases it by recording the intent (`Begin`'s checks);
    /// a read takes neither.
    pub(super) async fn lease(&self, dispatch: &Dispatch) -> Result<(), DispatchError> {
        if dispatch.options.read_only {
            return Ok(());
        }
        self.check_quarantine(&dispatch.options).await?;
        match action_lifecycle::acquire_action_intent(&self.inner.db, &dispatch.intent).await {
            Ok(()) => Ok(()),
            // Quarantined since the read above: the insert's own check refused the lease.
            Err(AcquireError::Quarantined) => {
                self.check_quarantine(&dispatch.options).await?;
                Err(DispatchError::TargetQuarantined {
                    operation_id: String::new(),
                    reason: "quarantined while the lease was taken".to_owned(),
                })
            }
            Err(error) => Err(self.describe_busy(&dispatch.options, error).await),
        }
    }

    /// A quarantined target's refusal (`checkQuarantine`).
    async fn check_quarantine(&self, options: &Options) -> Result<(), DispatchError> {
        match action_lifecycle::get_action_quarantine(
            &self.inner.db,
            options.target_type.as_str(),
            &options.target_id,
        )
        .await
        {
            Ok(None) => Ok(()),
            Ok(Some(quarantine)) => Err(DispatchError::TargetQuarantined {
                operation_id: quarantine.operation_id,
                reason: quarantine.reason,
            }),
            Err(error) => Err(DispatchError::Store(format!("check quarantine: {error}"))),
        }
    }

    /// A busy target's refusal, naming the operation that holds it when it can be read
    /// (`describeBusy`).
    async fn describe_busy(&self, options: &Options, error: AcquireError) -> DispatchError {
        if !matches!(error, AcquireError::Busy) {
            return DispatchError::Store(format!("acquire dispatch lease: {error}"));
        }
        let holder = action_lifecycle::get_action_intent_by_target(
            &self.inner.db,
            options.target_type.as_str(),
            &options.target_id,
        )
        .await
        .ok()
        .flatten()
        .map(|holder| {
            format!(
                "operation {} ({}) started {}",
                holder.operation_id,
                holder.action,
                stamp::rfc3339(holder.started_at)
            )
        });
        DispatchError::TargetBusy { holder }
    }

    /// Records the outcome (`settle`): a read's row is appended on its own and a failure only
    /// logged; a mutation's goes through the claim-append-delete transaction, with a quarantine
    /// when its outcome cannot be known and its options ask for one. The event is published only
    /// after a row was written.
    pub(super) async fn settle(
        &self,
        dispatch: &Dispatch,
        outcome: &ActionOutcome,
    ) -> Result<(), SettleError> {
        let intent = &dispatch.intent;
        let options = &dispatch.options;
        let now = self.inner.clock.now();
        let stored_outcome = marshal_outcome(outcome.outcome.as_ref());
        let row = NewAuditEvent {
            operation_id: &intent.operation_id,
            run_id: intent.run_id.as_deref(),
            trigger: &intent.trigger,
            actor: &intent.actor,
            target_type: &intent.target_type,
            target_id: &intent.target_id,
            target_name: intent.target_name.as_deref(),
            node_id: intent.node_id.as_deref(),
            action: &intent.action,
            prev_state: intent.prev_state.as_deref(),
            result: outcome.result.as_str(),
            error_details: audit::present(&outcome.error_details),
            started_at: intent.started_at,
            ended_at: Some(now),
            outcome: stored_outcome.as_deref(),
        };
        let deadline = dispatch.op.deadline();
        if options.read_only {
            let inserted = timeout_at(
                deadline,
                audit_events::insert_audit_event(&self.inner.db, &row),
            )
            .await
            .map_err(|_| "context deadline exceeded".to_owned())
            .and_then(|inserted| inserted.map_err(|error| error.to_string()));
            match inserted {
                Ok(()) => self.publish(dispatch, outcome, now),
                Err(error) => tracing::error!(
                    operation_id = intent.operation_id,
                    action = intent.action,
                    err = error,
                    "dispatcher: recording a read failed"
                ),
            }
            return Ok(());
        }
        let quarantine = (outcome.result == AuditResult::Indeterminate
            && options.quarantine_on_indeterminate)
            .then(|| ActionQuarantine {
                target_type: intent.target_type.clone(),
                target_id: intent.target_id.clone(),
                operation_id: intent.operation_id.clone(),
                reason: QUARANTINE_REASON_INDETERMINATE.to_owned(),
                created_at: now,
            });
        let claimed = timeout_at(
            deadline,
            action_lifecycle::settle_action(&self.inner.db, &row, quarantine.as_ref()),
        )
        .await
        .map_err(|_| SettleError::DeadlineExceeded)??;
        if claimed {
            self.publish(dispatch, outcome, now);
        } else {
            tracing::warn!(
                operation_id = intent.operation_id,
                "dispatcher: intent already settled, outcome not recorded"
            );
        }
        Ok(())
    }

    /// Settles an operation the shutdown cut off before its send (maintenance.md §10.14): its
    /// row says nothing was performed, no quarantine is recorded, and the lease is released.
    pub(super) async fn release_unsent(
        &self,
        dispatch: &Dispatch,
    ) -> Result<ActionResultPayload, DispatchError> {
        let outcome = super::outcome::not_sent();
        if let Err(error) = self.settle(dispatch, &outcome).await {
            tracing::error!(
                operation_id = dispatch.intent.operation_id,
                err = %error,
                "dispatcher: releasing an unsent action failed"
            );
            // The lease stays, but its request was never sent: without its requested digest the
            // next start orphans it as before, rather than confirm a change this operation never
            // asked for. A database that refused the release may refuse this too; then the intent
            // is held as a sent one would be.
            // Bounded by the operation's deadline, as the settlement was: its caller is waiting.
            let forgotten = timeout_at(
                dispatch.op.deadline(),
                action_lifecycle::forget_intent_params(
                    &self.inner.db,
                    &dispatch.intent.operation_id,
                ),
            )
            .await;
            match forgotten {
                Ok(Ok(_)) => {}
                Ok(Err(error)) => tracing::error!(
                    operation_id = dispatch.intent.operation_id,
                    err = %error,
                    "dispatcher: forgetting an unsent action's request failed"
                ),
                Err(_) => tracing::error!(
                    operation_id = dispatch.intent.operation_id,
                    "dispatcher: forgetting an unsent action's request ran out of time"
                ),
            }
            return Err(DispatchError::NotSentUnreleased {
                operation_id: dispatch.intent.operation_id.clone(),
            });
        }
        Err(DispatchError::NotSent)
    }

    /// Announces the settled event (`publish`).
    fn publish(&self, dispatch: &Dispatch, outcome: &ActionOutcome, ended_at: Timestamp) {
        let intent = &dispatch.intent;
        self.inner.publisher.publish_audit(&Event {
            operation_id: intent.operation_id.clone(),
            run_id: intent.run_id.clone().unwrap_or_default(),
            trigger: dispatch.op.caller().trigger,
            actor: intent.actor.clone(),
            target_type: dispatch.options.target_type,
            target_id: intent.target_id.clone(),
            target_name: intent.target_name.clone().unwrap_or_default(),
            node_id: intent.node_id.clone().unwrap_or_default(),
            action: intent.action.clone(),
            prev_state: intent.prev_state.clone().unwrap_or_default(),
            result: outcome.result,
            error_details: outcome.error_details.clone(),
            started_at: intent.started_at,
            ended_at: Some(ended_at),
            outcome: outcome.outcome.clone(),
        });
    }
}

/// The intent's row as the sweep settles it.
pub(super) fn orphan_row<'a>(
    intent: &'a ActionIntent,
    details: &'a str,
    outcome: Option<&'a str>,
    now: Timestamp,
) -> NewAuditEvent<'a> {
    NewAuditEvent {
        operation_id: &intent.operation_id,
        run_id: intent.run_id.as_deref(),
        trigger: &intent.trigger,
        actor: &intent.actor,
        target_type: &intent.target_type,
        target_id: &intent.target_id,
        target_name: intent.target_name.as_deref(),
        node_id: intent.node_id.as_deref(),
        action: &intent.action,
        prev_state: intent.prev_state.as_deref(),
        result: AuditResult::Indeterminate.as_str(),
        error_details: Some(details),
        started_at: intent.started_at,
        ended_at: Some(now),
        outcome,
    }
}
