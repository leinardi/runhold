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
//! One request and its answer (`exchange`): the request is registered and enqueued on the agent's
//! session in one step (decision 4 of the M4 plan), then the wait ends on the first of the
//! entry's single finish, the action budget and the caller's stop. A budget or stop that loses to
//! an answer already accepted returns that answer: there is no race between two ready outcomes.

use std::collections::BTreeMap;
use std::future::Future;
use std::sync::Arc;
use std::time::Duration;

use jiff::Timestamp;
use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::{
    ActionRequestPayload, ActionResultPayload, ActionType, ComposeRefreshRequest, Envelope,
    MessageType,
};
use tokio::time::Instant;

use super::arbiter::Gate;
use super::{DEFAULT_ACTION_TIMEOUT, DispatchError, Dispatcher, StopReason};
use crate::db::repo::action_lifecycle::{self, IntentParams};
use crate::hub::{Hub, PendingEntry, PendingOutcome, Recipient, SendError};

#[cfg(test)]
mod tests;

/// What to send (`exchangeRequest`).
pub(super) struct Request<'a> {
    pub(super) operation_id: &'a str,
    pub(super) started_at: Timestamp,
    pub(super) agent_id: &'a str,
    pub(super) action: &'a ActionType,
    pub(super) target_id: &'a str,
    pub(super) params: &'a BTreeMap<String, String>,
    pub(super) compose_refresh: Option<&'a ComposeRefreshRequest>,
    pub(super) timeout: Duration,
    /// A mutation's gate, through which the request is sent, and told of the request's entry
    /// so the cutoff can see an accepted answer.
    pub(super) gate: Option<&'a Gate>,
    /// Whether the cutoff had already reached the operation's run when it was read.
    pub(super) cut: bool,
    /// What a Swarm digest refresh asked for, kept on its intent once the request has left.
    pub(super) sent_params: Option<&'a IntentParams>,
}

/// Why the exchange returned no answer.
#[derive(Debug)]
pub(super) enum Error {
    /// The budget ran out first.
    Timeout,
    /// The caller stopped first.
    Canceled(StopReason),
    /// The session the request went out on ended first.
    Disconnected,
    /// The request never reached the agent.
    Send(SendError),
    /// The request could not be encoded.
    Encode(String),
    /// The cutoff decided the operation before its request was sent; nothing left.
    NotSent,
}

impl Error {
    /// The dispatch error a caller sees (`wrapExchangeErr`): the undecided outcomes as they are,
    /// a send failure naming the agent.
    pub(super) fn into_dispatch(self, agent_id: &str) -> DispatchError {
        match self {
            Self::Timeout => DispatchError::AgentTimeout,
            Self::Canceled(reason) => DispatchError::Canceled(reason),
            Self::Disconnected => DispatchError::AgentDisconnected { operation_id: None },
            Self::Send(source) => DispatchError::Send {
                agent_id: agent_id.to_owned(),
                source,
            },
            Self::Encode(reason) => DispatchError::Encode {
                agent_id: agent_id.to_owned(),
                reason,
            },
            Self::NotSent => DispatchError::NotSent,
        }
    }

    /// The error's own text, as the audit detail of a failed send carries it.
    pub(super) fn send_text(&self) -> String {
        match self {
            Self::Send(source) => source.to_string(),
            Self::Encode(reason) => format!("marshal action request: {reason}"),
            Self::Timeout | Self::Canceled(_) | Self::Disconnected | Self::NotSent => String::new(),
        }
    }
}

/// Releases the entry however the wait ends, a dropped future included (`ReleasePending`).
struct Release<'a> {
    hub: &'a Hub,
    entry: Arc<PendingEntry>,
}

impl Drop for Release<'_> {
    fn drop(&mut self) {
        self.hub.release_pending(&self.entry);
    }
}

impl Dispatcher {
    /// Keeps a sent digest refresh's request on its intent, the evidence startup reconciliation
    /// needs. A failure is logged and nothing more: the intent then reads as one whose request
    /// may never have left, and the next start settles it as orphaned, as it did before.
    async fn record_sent(&self, operation_id: &str, params: &IntentParams) {
        if let Err(error) =
            action_lifecycle::record_intent_sent(&self.inner.db, operation_id, params).await
        {
            tracing::warn!(operation_id, err = %error, "dispatcher: recording a sent request failed");
        }
    }

    /// Sends `request` and waits for its answer (`exchange`).
    pub(super) async fn exchange(
        &self,
        request: Request<'_>,
        stop: impl Future<Output = StopReason>,
    ) -> Result<ActionResultPayload, Error> {
        let timeout = if request.timeout.is_zero() {
            DEFAULT_ACTION_TIMEOUT
        } else {
            request.timeout
        };
        let envelope = envelope_for(&request)?;
        tracing::debug!(
            operation_id = request.operation_id,
            agent_id = request.agent_id,
            action = request.action.as_str(),
            target_id = request.target_id,
            "dispatcher: sending action"
        );
        let hub = &self.inner.hub;
        let recipient = recipient_for(&request);
        let entry = match request.gate {
            None => hub
                .register_and_send_to(request.agent_id, envelope, recipient)
                .map_err(Error::Send)?,
            // The gate learns of the entry before the frame is enqueued, so the cutoff can never
            // meet an answer the hub accepted on an entry the gate does not know.
            Some(gate) => gate
                .send(request.cut, || {
                    hub.register_and_send_with(request.agent_id, envelope, recipient, |entry| {
                        gate.attach(entry);
                    })
                })
                .ok_or(Error::NotSent)?
                .map_err(Error::Send)?,
        };
        let _release = Release {
            hub,
            entry: Arc::clone(&entry),
        };
        // The budget runs from the send. The request is recorded beside the wait, on the
        // tracker the shutdown waits for, never in front of it: a slow write must not hold the operation
        // past its answer, its budget or its stop, and a write dropped half-way would hold up the
        // settlement's. A record that lands after the settlement finds no intent and does nothing.
        let budget = Instant::now() + timeout;
        if let Some(params) = request.sent_params {
            let dispatcher = self.clone();
            let operation_id = request.operation_id.to_owned();
            let params = params.clone();
            self.inner.tracker.spawn_marker(async move {
                dispatcher.record_sent(&operation_id, &params).await;
                tracing::debug!(operation_id, "dispatcher: request sent and recorded");
            });
        }
        if let Some(hook) = self.inner.before_wait.get() {
            hook(request.operation_id).await;
        }
        let mut stopped = StopReason::Canceled;
        tokio::select! {
            () = entry.done() => {}
            () = tokio::time::sleep_until(budget) => {
                entry.finish(PendingOutcome::Timeout);
            }
            reason = stop => {
                stopped = reason;
                entry.finish(stop_outcome(budget, Instant::now()));
            }
        }
        match entry.outcome().await {
            (PendingOutcome::Result, result) => {
                let result = result.unwrap_or_default();
                tracing::debug!(
                    operation_id = request.operation_id,
                    status = result.status.as_str(),
                    "dispatcher: received result"
                );
                Ok(result)
            }
            (PendingOutcome::Disconnected, _) => Err(Error::Disconnected),
            (PendingOutcome::Timeout, _) => Err(Error::Timeout),
            (PendingOutcome::Canceled | PendingOutcome::Open, _) => Err(unanswered(false, stopped)),
        }
    }
}

/// `request` as the frame that carries it.
fn envelope_for(request: &Request<'_>) -> Result<Envelope, Error> {
    let payload = ActionRequestPayload {
        operation_id: request.operation_id.to_owned(),
        action: request.action.clone(),
        target_id: request.target_id.to_owned(),
        params: request.params.clone(),
        compose_refresh: request.compose_refresh.cloned(),
    };
    Envelope::new(
        MessageType::ActionRequest,
        request.operation_id.to_owned(),
        GoTime::utc(request.started_at),
        &payload,
    )
    .map_err(|error| Error::Encode(error.to_string()))
}

/// Which sessions may receive `request`. A Compose refresh can replace the agent that runs it;
/// only an agent that said what it runs as refuses that, so the frame goes only to a session whose
/// hello said so. A pinned refresh goes only to a session that executes it: an older agent would
/// answer it as an unknown action.
fn recipient_for(request: &Request<'_>) -> Recipient {
    if request.compose_refresh.is_some() {
        Recipient::NamesItself
    } else if *request.action == ActionType::ServiceDigestRefreshPinned {
        Recipient::PinsRefreshes
    } else {
        Recipient::Any
    }
}

/// What a stop records (`timerFired`): the budget and the stop can both be due when the wait
/// wakes, and the select cannot say which came first, so an expired budget decides it.
fn stop_outcome(budget: Instant, now: Instant) -> PendingOutcome {
    if now >= budget {
        PendingOutcome::Timeout
    } else {
        PendingOutcome::Canceled
    }
}

/// The error of an exchange nobody answered (`unansweredErr`): the budget's when it ran out,
/// the caller's stop only while the agent still had time.
fn unanswered(budget_expired: bool, reason: StopReason) -> Error {
    if budget_expired {
        Error::Timeout
    } else {
        Error::Canceled(reason)
    }
}
