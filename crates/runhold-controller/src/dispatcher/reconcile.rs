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

//! Startup reconciliation (maintenance.md §10.14): a Swarm digest refresh the previous process
//! sent but never saw answered is confirmed from the service's observed spec rather than
//! quarantined. The startup sweep hands each such intent, the ones that kept their requested
//! digest, to one owner, which judges them on every complete inventory from the Swarm authority
//! until [`RECONCILE_WINDOW`] ends; only then does the periodic sweep start, so the two never
//! settle the same intent.

use std::collections::HashSet;
use std::sync::{Arc, PoisonError};
use std::time::Duration;

use jiff::Timestamp;
use runhold_protocol::image::{base_ref_of, digest_of};
use runhold_protocol::wire::ActionType;
use service_kit::tokio_util::sync::CancellationToken;
use tokio::sync::watch;
use tokio::time::Instant;

use super::Dispatcher;
use super::settle::orphan_row;
use crate::audit::{
    AuditResult, DigestChange, Event, Outcome, TargetType, Trigger, marshal_outcome,
};
use crate::db::repo::action_lifecycle::{self, ActionIntent, IntentParams};
use crate::db::repo::image_update_history::ImageUpdateHistory;
use crate::db::repo::ops_workset::RolloutSettled;
use crate::hub::authority::{InventoryMark, InventoryReadiness, ListedService};

#[cfg(test)]
mod tests;

/// How long the owner keeps the intents it holds: as long as the periodic sweep would have let
/// any intent live.
pub const RECONCILE_WINDOW: Duration = super::sweep::INTENT_EXPIRY;

/// The detail of a refresh confirmed after a restart.
pub const CONFIRMED_DETAIL: &str = "confirmed from the service's digest after a controller restart";

/// The history outcome of a refresh that landed (`maintenance::model::OUTCOME_APPLIED`).
const HISTORY_APPLIED: &str = "applied";

/// What one look decided about a held intent.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) enum Finding {
    /// The service's spec carries the requested digest under the reference that was refreshed.
    Confirmed,
    /// The request can no longer land: why.
    RuledOut(&'static str),
    /// Not an answer yet: a manager can report a spec Docker has not updated.
    Pending,
}

/// Judges one held intent against the service as one complete inventory reported it.
pub(super) fn judge(params: &IntentParams, service: Option<&ListedService>) -> Finding {
    let Some(service) = service else {
        return Finding::RuledOut("the service is gone");
    };
    if base_ref_of(&service.spec_ref) != params.expected_ref {
        return Finding::RuledOut("the service's image reference changed since the refresh");
    }
    let observed = digest_of(&service.digest);
    let wanted = digest_of(&params.digest);
    if !wanted.is_empty() && observed == wanted {
        Finding::Confirmed
    } else {
        Finding::Pending
    }
}

/// Whether the startup sweep hands `intent` to the owner rather than settling it.
pub(super) fn is_held(intent: &ActionIntent) -> bool {
    intent.params.is_some()
        && intent.target_type == TargetType::Service.as_str()
        && intent.action == ActionType::ServiceDigestRefresh.as_str()
}

impl Dispatcher {
    /// The startup sweep (`SweepAllIntents`): before the listener, no intent can belong to a live
    /// operation, so every one the previous process left is settled as orphaned, except the Swarm
    /// digest refreshes that kept their requested digest, which it returns for
    /// [`Dispatcher::start_recovery`].
    ///
    /// # Errors
    ///
    /// [`action_lifecycle::LifecycleError`] when the intents cannot be listed: the controller must not start, since
    /// the periodic sweep would later quarantine the refreshes this listing should have held.
    pub async fn sweep_startup(
        &self,
        now: Timestamp,
    ) -> Result<Vec<ActionIntent>, action_lifecycle::LifecycleError> {
        let intents = action_lifecycle::list_action_intents(&self.inner.db).await?;
        let (held, settled): (Vec<_>, Vec<_>) = intents.into_iter().partition(is_held);
        for intent in &settled {
            self.settle_orphan(intent, now).await;
        }
        Ok(held)
    }

    /// Starts the owner of `held` on its own task, then the periodic sweep once it is done, so
    /// the sweep never settles an intent the owner still holds. `stop` ends both; an intent still
    /// held then stays for the next start.
    pub fn start_recovery(
        &self,
        held: Vec<ActionIntent>,
        readiness: Arc<dyn InventoryReadiness>,
        marks: watch::Receiver<Option<InventoryMark>>,
        stop: CancellationToken,
    ) -> tokio::task::JoinHandle<()> {
        self.start_recovery_within(
            held,
            readiness,
            marks,
            (RECONCILE_WINDOW, super::sweep::SWEEP_INTERVAL),
            stop,
        )
    }

    /// [`Dispatcher::start_recovery`] with its window and the sweep's interval given.
    pub(super) fn start_recovery_within(
        &self,
        held: Vec<ActionIntent>,
        readiness: Arc<dyn InventoryReadiness>,
        marks: watch::Receiver<Option<InventoryMark>>,
        (window, sweep_interval): (Duration, Duration),
        stop: CancellationToken,
    ) -> tokio::task::JoinHandle<()> {
        let dispatcher = self.clone();
        tokio::spawn(async move {
            let deadline = Instant::now() + window;
            dispatcher
                .reconcile(held, readiness.as_ref(), marks, deadline, &stop)
                .await;
            if !stop.is_cancelled() {
                dispatcher.start_intent_sweep_every(sweep_interval, stop);
            }
        })
    }

    /// Judges `held` on every new mark until each is settled or `deadline` passes, then settles
    /// what is left as orphaned. A stop leaves what is held for the next start.
    pub(super) async fn reconcile(
        &self,
        mut held: Vec<ActionIntent>,
        readiness: &dyn InventoryReadiness,
        mut marks: watch::Receiver<Option<InventoryMark>>,
        deadline: Instant,
        stop: &CancellationToken,
    ) {
        if held.is_empty() {
            return;
        }
        tracing::info!(
            intents = held.len(),
            "startup reconciliation: confirming the digest refreshes the last process left"
        );
        // A mark already published counts as the first look.
        marks.mark_changed();
        let mut signal = true;
        // Confirmed refreshes whose settlement could not be stored yet: retried, never judged
        // again and never orphaned, since the spec already proved them.
        let mut confirmed: Vec<ActionIntent> = Vec::new();
        while !held.is_empty() || !confirmed.is_empty() {
            // The deadline first: once it has passed, the last look below still reads the newest
            // mark, so a mark published just before it is judged rather than lost to the race.
            tokio::select! {
                biased;
                () = stop.cancelled() => return,
                () = tokio::time::sleep_until(deadline) => break,
                changed = marks.changed(), if signal => {
                    if changed.is_err() {
                        // Nothing publishes marks any more: only the deadline is left.
                        signal = false;
                        continue;
                    }
                }
            }
            confirmed = self.retry_confirmed(confirmed).await;
            let mark = marks.borrow_and_update().clone();
            if let Some(mark) = mark {
                let (pending, unsettled) = self.look(held, &mark, readiness).await;
                held = pending;
                confirmed.extend(unsettled);
            }
        }
        // One last look at the newest mark, which the deadline may have beaten to the loop.
        let last = marks.borrow_and_update().clone();
        if let Some(mark) = last {
            let (pending, unsettled) = self.look(held, &mark, readiness).await;
            held = pending;
            confirmed.extend(unsettled);
        }
        let unsettled = self.retry_confirmed(confirmed).await;
        if !unsettled.is_empty() {
            tracing::warn!(
                intents = unsettled.len(),
                "startup reconciliation: confirmed refreshes could still not be settled; the sweep retries them"
            );
            self.hold_confirmed(unsettled);
        }
        let now = self.inner.clock.now();
        for intent in &held {
            self.settle_orphan(intent, now).await;
        }
    }

    /// Hands confirmed refreshes still unsettled to the periodic sweep, which retries them as
    /// successes and never settles them as orphans.
    fn hold_confirmed(&self, intents: Vec<ActionIntent>) {
        self.inner
            .confirmed
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .extend(intents);
    }

    /// Retries the confirmed refreshes the sweep holds; the operation IDs of those still
    /// unsettled, which the sweep must not orphan.
    pub(super) async fn retry_held_confirmed(&self) -> HashSet<String> {
        let held = std::mem::take(
            &mut *self
                .inner
                .confirmed
                .lock()
                .unwrap_or_else(PoisonError::into_inner),
        );
        if held.is_empty() {
            return HashSet::new();
        }
        let unsettled = self.retry_confirmed(held).await;
        let ids = unsettled
            .iter()
            .map(|intent| intent.operation_id.clone())
            .collect();
        self.hold_confirmed(unsettled);
        ids
    }

    /// Settles again each confirmed refresh whose settlement failed; what still fails is returned.
    async fn retry_confirmed(&self, confirmed: Vec<ActionIntent>) -> Vec<ActionIntent> {
        let now = self.inner.clock.now();
        let mut unsettled = Vec::new();
        for intent in confirmed {
            let Some(params) = &intent.params else {
                continue;
            };
            if !self.settle_confirmed(&intent, params, now).await {
                unsettled.push(intent);
            }
        }
        unsettled
    }

    /// One look at every held intent's service, as the complete inventory behind `mark` listed it:
    /// the verdict rests on that report alone, never on a stored row another report may have
    /// kept. Nothing is judged once the session that published it no longer holds authority,
    /// checked again before each judgment, since a settlement awaited for one intent leaves time
    /// for the authority to move. Returns what is still pending, and the refreshes it confirmed
    /// but could not settle.
    async fn look(
        &self,
        held: Vec<ActionIntent>,
        mark: &InventoryMark,
        readiness: &dyn InventoryReadiness,
    ) -> (Vec<ActionIntent>, Vec<ActionIntent>) {
        let now = self.inner.clock.now();
        let mut pending = Vec::new();
        let mut unsettled = Vec::new();
        for intent in held {
            if !readiness.holds_authority(&mark.session_id) {
                // Kept for a mark from whoever holds the authority now.
                pending.push(intent);
                continue;
            }
            let Some(params) = &intent.params else {
                continue;
            };
            match judge(params, mark.services.get(&intent.target_id)) {
                Finding::Confirmed => {
                    // A settlement that failed keeps the intent as confirmed: it is retried, and
                    // never orphaned at the deadline, which would quarantine a refresh that
                    // landed.
                    if !self.settle_confirmed(&intent, params, now).await {
                        unsettled.push(intent);
                    }
                }
                Finding::RuledOut(why) => {
                    tracing::info!(
                        operation_id = intent.operation_id,
                        why,
                        "startup reconciliation: the refresh can no longer land"
                    );
                    // Kept when the settlement failed, so a later look settles it rather than
                    // leaving its lease to hold the target for the rest of the window.
                    if !self.settle_orphan(&intent, now).await {
                        pending.push(intent);
                    }
                }
                Finding::Pending => pending.push(intent),
            }
        }
        (pending, unsettled)
    }

    /// Settles a refresh the service's spec confirms: a success, with no quarantine, and the
    /// history row the live refresh would have written. `false` when the settlement could not be
    /// stored; `true` once the intent is gone, settled here or by whoever won it.
    async fn settle_confirmed(
        &self,
        intent: &ActionIntent,
        params: &IntentParams,
        now: Timestamp,
    ) -> bool {
        let before = prev_digest(intent.prev_state.as_deref());
        let outcome =
            Outcome::digest_refresh(DigestChange::Refreshed, &before, &params.digest, None);
        let stored = marshal_outcome(Some(&outcome));
        let mut row = orphan_row(intent, CONFIRMED_DETAIL, stored.as_deref(), now);
        row.result = AuditResult::Success.as_str();
        let history = ImageUpdateHistory {
            id: uuid::Uuid::new_v4().to_string(),
            target_type: intent.target_type.clone(),
            target_id: intent.target_id.clone(),
            target_name: intent.target_name.clone(),
            image_ref: prev_field(intent.prev_state.as_deref(), "imageRef"),
            old_digest: Some(before.clone()).filter(|digest| !digest.is_empty()),
            new_digest: Some(params.digest.clone()),
            outcome: HISTORY_APPLIED.to_owned(),
            failure_class: None,
            failure_detail: None,
            actor: intent.actor.clone(),
            started_at: intent.started_at.as_second(),
            finished_at: Some(now.as_second()),
        };
        // The history row commits with the settlement, so a confirmed refresh never loses it.
        // Confirmed from the spec: landed, with no version to read the rollout from.
        let rollout = RolloutSettled::Waiting {
            floor: None,
            old_image: None,
            new_image: None,
            ambiguous: None,
        };
        match action_lifecycle::settle_action_with(
            &self.inner.db,
            &row,
            None,
            Some(&history),
            rollout,
        )
        .await
        {
            Err(error) => {
                tracing::warn!(
                    operation_id = intent.operation_id,
                    err = %error,
                    "startup reconciliation: settling a confirmed refresh failed"
                );
                return false;
            }
            Ok(false) => return true,
            Ok(true) => {}
        }
        tracing::info!(
            operation_id = intent.operation_id,
            target = intent.target_id,
            "startup reconciliation: confirmed a digest refresh from the service's spec"
        );
        self.publish_confirmed(intent, outcome, now);
        true
    }

    /// Announces a confirmed refresh. The stored row passed the table's checks, so its trigger is
    /// in the vocabulary; one that is not is not announced.
    fn publish_confirmed(&self, intent: &ActionIntent, outcome: Outcome, now: Timestamp) {
        let Ok(trigger) = intent.trigger.parse::<Trigger>() else {
            return;
        };
        self.inner.publisher.publish_audit(&Event {
            operation_id: intent.operation_id.clone(),
            run_id: intent.run_id.clone().unwrap_or_default(),
            trigger,
            actor: intent.actor.clone(),
            target_type: TargetType::Service,
            target_id: intent.target_id.clone(),
            target_name: intent.target_name.clone().unwrap_or_default(),
            node_id: intent.node_id.clone().unwrap_or_default(),
            action: intent.action.clone(),
            prev_state: intent.prev_state.clone().unwrap_or_default(),
            result: AuditResult::Success,
            error_details: CONFIRMED_DETAIL.to_owned(),
            started_at: intent.started_at,
            ended_at: Some(now),
            outcome: Some(outcome),
        });
    }
}

/// The digest the service ran before the refresh, from the intent's before-state.
fn prev_digest(prev_state: Option<&str>) -> String {
    prev_field(prev_state, "imageDigest")
}

/// One string field of the intent's before-state, empty when absent.
fn prev_field(prev_state: Option<&str>, field: &str) -> String {
    prev_state
        .and_then(|text| serde_json::from_str::<serde_json::Value>(text).ok())
        .and_then(|state| state.get(field)?.as_str().map(str::to_owned))
        .unwrap_or_default()
}
