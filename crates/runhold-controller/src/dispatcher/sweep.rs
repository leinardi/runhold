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
//! The intent sweep (`sweep.go`): an intent nobody settled (the controller stopped mid-dispatch,
//! or its settle failed) is settled `indeterminate` with an `orphaned` outcome and quarantines its
//! target, through the same transaction a live settle uses, so the two can never both append.

use std::time::Duration;

use jiff::{SignedDuration, Timestamp};
use service_kit::tokio_util::sync::CancellationToken;

use super::Dispatcher;
use super::settle::orphan_row;
use crate::audit::{AuditResult, ErrorCode, Event, Outcome, TargetType, Trigger, marshal_outcome};
use crate::db::repo::action_lifecycle::{self, ActionIntent, ActionQuarantine};
use crate::db::repo::ops_workset::RolloutSettled;
use crate::maintenance::dispatched::{OUTCOME_UNKNOWN_DETAIL, ambiguous_line};
use crate::maintenance::report::RESULT_FAILED;

/// How old an intent must be before the periodic sweep settles it (`IntentExpiry`).
pub const INTENT_EXPIRY: Duration = Duration::from_mins(15);

/// How often the periodic sweep runs (`SweepInterval`).
pub const SWEEP_INTERVAL: Duration = Duration::from_secs(60);

/// An orphan's quarantine reason (`quarantineReasonOrphaned`).
const QUARANTINE_REASON_ORPHANED: &str = "orphaned_intent";

/// An orphan's detail (`orphanErrorDetail`).
pub(super) const ORPHAN_DETAIL: &str =
    "controller did not record an outcome before the intent expired";

impl Dispatcher {
    /// Starts the periodic sweep, every [`SWEEP_INTERVAL`] until `stop` fires
    /// (`StartIntentSweep`). The first run is one interval from now.
    pub fn start_intent_sweep(&self, stop: CancellationToken) {
        self.start_intent_sweep_every(SWEEP_INTERVAL, stop);
    }

    /// [`Dispatcher::start_intent_sweep`] every `interval`.
    pub(super) fn start_intent_sweep_every(&self, interval: Duration, stop: CancellationToken) {
        let dispatcher = self.clone();
        tokio::spawn(async move {
            let mut ticks =
                tokio::time::interval_at(tokio::time::Instant::now() + interval, interval);
            loop {
                tokio::select! {
                    () = stop.cancelled() => return,
                    _ = ticks.tick() => {
                        let now = dispatcher.inner.clock.now();
                        dispatcher.sweep_expired_intents(now).await;
                    }
                }
            }
        });
    }

    /// Settles every intent older than [`INTENT_EXPIRY`] at `now` (`SweepExpiredIntents`).
    pub async fn sweep_expired_intents(&self, now: Timestamp) {
        let expiry = SignedDuration::try_from(INTENT_EXPIRY).unwrap_or(SignedDuration::MAX);
        let cutoff = now.checked_sub(expiry).unwrap_or(Timestamp::MIN);
        self.sweep(now, cutoff).await;
    }

    async fn sweep(&self, now: Timestamp, cutoff: Timestamp) {
        // A refresh reconciliation confirmed is a success whose record failed: retried as one,
        // never settled here as unknown, which would quarantine a target the spec proved.
        let confirmed = self.retry_held_confirmed().await;
        let intents =
            match action_lifecycle::list_expired_action_intents(&self.inner.db, cutoff).await {
                Ok(intents) => intents,
                Err(error) => {
                    tracing::warn!(err = %error, "intent sweep: listing expired intents failed");
                    return;
                }
            };
        for intent in intents
            .iter()
            .filter(|intent| !confirmed.contains(&intent.operation_id))
        {
            self.settle_orphan(intent, now).await;
        }
    }

    /// Settles one orphan, quarantining its target (`settleOrphan`); `false` when the
    /// settlement could not be stored, `true` once the intent is gone, settled here or by
    /// whoever won it.
    pub(super) async fn settle_orphan(&self, intent: &ActionIntent, now: Timestamp) -> bool {
        let outcome = Outcome::error(ErrorCode::Orphaned);
        let stored = marshal_outcome(Some(&outcome));
        let row = orphan_row(intent, ORPHAN_DETAIL, stored.as_deref(), now);
        let quarantine = ActionQuarantine {
            target_type: intent.target_type.clone(),
            target_id: intent.target_id.clone(),
            operation_id: intent.operation_id.clone(),
            reason: QUARANTINE_REASON_ORPHANED.to_owned(),
            created_at: now,
        };
        // Nobody knows whether it landed: a tracked rollout is still waited on, and its line keeps
        // reading as unknown whatever the rollout does. Not the `unresolved` line a handed-off
        // dispatch showed in its run: that promised the next start would confirm it, and an
        // orphan is what is left once nothing could.
        let rollout = RolloutSettled::Waiting {
            floor: None,
            old_image: None,
            new_image: None,
            ambiguous: Some(ambiguous_line((
                RESULT_FAILED,
                OUTCOME_UNKNOWN_DETAIL.to_owned(),
            ))),
        };
        match action_lifecycle::settle_action(&self.inner.db, &row, Some(&quarantine), rollout)
            .await
        {
            Err(error) => {
                tracing::warn!(
                    operation_id = intent.operation_id,
                    err = %error,
                    "intent sweep: settling orphaned intent failed"
                );
                false
            }
            Ok(false) => true,
            Ok(true) => {
                tracing::warn!(
                    operation_id = intent.operation_id,
                    target = format!("{}/{}", intent.target_type, intent.target_id),
                    action = intent.action,
                    "intent sweep: settled orphaned action as indeterminate"
                );
                self.publish_orphan(intent, outcome, now);
                true
            }
        }
    }

    /// Announces a settled orphan (`publishOrphan`). The stored row passed the table's checks, so
    /// its trigger and target type are in the vocabulary; one that is not is not announced.
    fn publish_orphan(&self, intent: &ActionIntent, outcome: Outcome, now: Timestamp) {
        let (Ok(trigger), Ok(target_type)) = (
            intent.trigger.parse::<Trigger>(),
            intent.target_type.parse::<TargetType>(),
        ) else {
            tracing::warn!(
                operation_id = intent.operation_id,
                "intent sweep: an orphan outside the audit vocabulary was not announced"
            );
            return;
        };
        self.inner.publisher.publish_audit(&Event {
            operation_id: intent.operation_id.clone(),
            run_id: intent.run_id.clone().unwrap_or_default(),
            trigger,
            actor: intent.actor.clone(),
            target_type,
            target_id: intent.target_id.clone(),
            target_name: intent.target_name.clone().unwrap_or_default(),
            node_id: intent.node_id.clone().unwrap_or_default(),
            action: intent.action.clone(),
            prev_state: intent.prev_state.clone().unwrap_or_default(),
            result: AuditResult::Indeterminate,
            error_details: ORPHAN_DETAIL.to_owned(),
            started_at: intent.started_at,
            ended_at: Some(now),
            outcome: Some(outcome),
        });
    }
}
