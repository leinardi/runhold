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
//! The dispatcher (`internal/dispatcher`): every agent action goes through it, and every mutation
//! leaves exactly one audit row.
//!
//! [`Dispatcher::begin`] detaches the operation from its request ([`op`]), refuses a quarantined
//! target, and takes the target's lease by recording the intent; the operation then runs as a task
//! on the tracker, which owns it through settlement, so dropping the request never cancels the
//! dispatch, the audit write or the settle. The task sends the request, waits for the agent's
//! answer (or its budget, or its session's end), classifies the outcome and settles: in one
//! transaction the intent is claimed, the audit row appended and, for an outcome nobody can know,
//! the target quarantined. Only then is the event published. [`Dispatcher::call`] is the read-only
//! twin: nothing is recorded, and a lost agent answers at once.
//!
//! The sweep (`sweep`) settles the intents nobody settled: all of them at startup, then every
//! minute those older than [`INTENT_EXPIRY`].

use std::collections::BTreeMap;
use std::fmt;
use std::future::Future;
use std::sync::Arc;
use std::time::Duration;

use clock::Clock;
use runhold_protocol::go_text::quote;
use runhold_protocol::wire::{ActionResultPayload, ActionType, ComposeRefreshRequest};
use sqlx::SqlitePool;
use tokio::sync::oneshot;

use crate::audit::{AuditPublisher, AuditResult, Outcome, TargetType};
use crate::db::repo::action_lifecycle::{ActionIntent, IntentParams, Progress};
use crate::db::repo::ops_workset::{RolloutArm, RolloutSettled};
use crate::maintenance::dispatched::settled_rollout;

use crate::hub::{Hub, SendError};
use crate::metrics::Recorder;
pub use arbiter::Decision;
use arbiter::{Arbiter, Gate, Phase};

mod arbiter;
mod exchange;
pub mod op;
mod outcome;
mod reconcile;
pub mod retry_after;
pub mod route;
mod settle;
mod sweep;

#[cfg(test)]
mod tests;

pub use op::{Caller, Op, ShuttingDown, Tracker};
pub use reconcile::{CONFIRMED_DETAIL, RECONCILE_WINDOW};
pub use route::{Presence, RouteError, Router, SharedRouter};
pub use sweep::{INTENT_EXPIRY, SWEEP_INTERVAL};

/// An action's budget when it names none (`defaultActionTimeout`).
pub const DEFAULT_ACTION_TIMEOUT: Duration = Duration::from_secs(30);

/// A Compose refresh's action budget (`ComposeRefreshTimeout`): the agent's own escalation fits
/// inside it, and it stays below the intent expiry, so a live refresh is never swept.
pub const COMPOSE_REFRESH_TIMEOUT: Duration = Duration::from_mins(14);

const _: () = assert!(
    COMPOSE_REFRESH_TIMEOUT.as_secs() < INTENT_EXPIRY.as_secs(),
    "a live Compose refresh must never be swept"
);

/// What an operation's budget adds to its action's for the settle (`settleHeadroom`).
const SETTLE_HEADROOM: Duration = Duration::from_secs(30);

/// The operation budget for an action budget (`OperationBudgetFor`): the action's plus the
/// settle headroom, or zero (the operation default) for an action that names none.
#[must_use]
pub fn operation_budget_for(timeout: Duration) -> Duration {
    if timeout.is_zero() {
        Duration::ZERO
    } else {
        timeout + SETTLE_HEADROOM
    }
}

/// An agent's answer read into an outcome (`Options.OutcomeFn`): `Ok(None)` defers to the
/// dispatcher's own rule, an error records the operation as unreadable.
pub type OutcomeFn =
    Arc<dyn Fn(&ActionResultPayload) -> Result<Option<Outcome>, String> + Send + Sync>;

/// One mutation to dispatch (`dispatcher.Options`). An empty text is Go's absent value.
#[derive(Clone)]
pub struct Options {
    /// The agent to send it to.
    pub agent_id: String,
    /// What to do.
    pub action: ActionType,
    /// The audited target, which the lease and the quarantine are keyed on.
    pub target_id: String,
    /// The target on the wire, when it differs from the audited one.
    pub wire_target_id: String,
    /// What kind of object.
    pub target_type: TargetType,
    /// Its name.
    pub target_name: String,
    /// Its node.
    pub node_id: String,
    /// Its before-state.
    pub prev_state: String,
    /// The action's parameters.
    pub params: BTreeMap<String, String>,
    /// A Compose refresh's target.
    pub compose_refresh: Option<ComposeRefreshRequest>,
    /// The action budget; zero is [`DEFAULT_ACTION_TIMEOUT`].
    pub timeout: Duration,
    /// Quarantine the target when the outcome cannot be known.
    pub quarantine_on_indeterminate: bool,
    /// An audited read: no lease, no quarantine check, and an undecided outcome is a failure.
    pub read_only: bool,
    /// The outcome of a success, when the caller knows it in advance.
    pub outcome: Option<Outcome>,
    /// Reads the outcome from the agent's answer.
    pub outcome_fn: Option<OutcomeFn>,
    /// What a Swarm digest refresh asked for, stored on its intent with the lease.
    pub intent_params: Option<IntentParams>,
    /// A digest refresh whose rollout its run waits on: armed with the lease, and moved by the
    /// settlement as it reads the answer. `None` for every other action, a dry run and
    /// Runhold's own services.
    pub rollout: Option<RolloutArm>,
}

impl fmt::Debug for Options {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("Options")
            .field("agent_id", &self.agent_id)
            .field("action", &self.action)
            .field("target_id", &self.target_id)
            .field("target_type", &self.target_type)
            .finish_non_exhaustive()
    }
}

impl Options {
    /// `action` on `target_type` `target_id`, sent to `agent_id`, with every other option at its
    /// zero value.
    #[must_use]
    pub fn new(
        agent_id: &str,
        action: ActionType,
        target_type: TargetType,
        target_id: &str,
    ) -> Self {
        Self {
            agent_id: agent_id.to_owned(),
            action,
            target_id: target_id.to_owned(),
            wire_target_id: String::new(),
            target_type,
            target_name: String::new(),
            node_id: String::new(),
            prev_state: String::new(),
            params: BTreeMap::new(),
            compose_refresh: None,
            timeout: Duration::ZERO,
            quarantine_on_indeterminate: false,
            read_only: false,
            outcome: None,
            outcome_fn: None,
            intent_params: None,
            rollout: None,
        }
    }

    fn wire_target(&self) -> &str {
        if self.wire_target_id.is_empty() {
            &self.target_id
        } else {
            &self.wire_target_id
        }
    }
}

/// One read-only call (`dispatcher.CallOptions`).
#[derive(Debug, Clone, Default)]
pub struct CallOptions {
    /// The agent.
    pub agent_id: String,
    /// What to read.
    pub action: ActionType,
    /// What to read it of.
    pub target_id: String,
    /// The parameters.
    pub params: BTreeMap<String, String>,
    /// The budget; zero is [`DEFAULT_ACTION_TIMEOUT`].
    pub timeout: Duration,
}

/// Where an operation comes from: a request's caller, detached into a new operation, or an
/// operation already running, whose slot, caller and deadline it shares (a nested `Detach`).
#[derive(Debug)]
pub enum Origin<'op> {
    /// A new operation for this caller.
    Caller(Caller),
    /// Part of this operation.
    Within(&'op Op),
}

/// Why the caller gave up on a call (Go's `ctx.Err()`).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum StopReason {
    /// The caller went away (`context.Canceled`).
    Canceled,
    /// The caller's deadline passed (`context.DeadlineExceeded`).
    DeadlineExceeded,
}

impl fmt::Display for StopReason {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(match self {
            Self::Canceled => "context canceled",
            Self::DeadlineExceeded => "context deadline exceeded",
        })
    }
}

/// Why a dispatch did not return the agent's answer. Each `Display` is Go's text.
#[derive(Debug, thiserror::Error)]
#[non_exhaustive]
pub enum DispatchError {
    /// The action budget ran out first (`ErrAgentTimeout`).
    #[error("agent action timed out")]
    AgentTimeout,
    /// The caller gave up first (`ErrDispatchCanceled`).
    #[error("dispatch canceled before agent replied: {0}")]
    Canceled(StopReason),
    /// The agent's session ended before it answered (`ErrAgentDisconnected`); a mutation names
    /// its operation, whose row is indeterminate (`DisconnectedError`).
    #[error("agent disconnected before replying{}", operation_suffix(.operation_id.as_deref()))]
    AgentDisconnected {
        /// The mutation's operation; `None` for a read.
        operation_id: Option<String>,
    },
    /// Admission is closed (`ErrShuttingDown`).
    #[error("controller is shutting down")]
    ShuttingDown,
    /// Another operation holds the target's lease (`ErrTargetBusy`).
    #[error("target already has an action in flight{}", holder_suffix(.holder.as_deref()))]
    TargetBusy {
        /// `operation <id> (<action>) started <time>`, when the holder could be read.
        holder: Option<String>,
    },
    /// The target is quarantined (`ErrTargetQuarantined`).
    #[error("target is quarantined pending acknowledgement: operation {operation_id} ({reason})")]
    TargetQuarantined {
        /// The unresolved operation.
        operation_id: String,
        /// Why.
        reason: String,
    },
    /// The mutation ran but its record could not be written (`IncompleteRecordError`).
    #[error("mutation performed but its record is incomplete: {operation_id}")]
    AuditIncomplete {
        /// The operation whose intent the sweep will settle.
        operation_id: String,
        /// The agent's answer the settlement could not record, when one came: what the mutation
        /// did is still known to a caller that acts on it.
        answer: Option<Box<ActionResultPayload>>,
    },
    /// The request never reached the agent.
    #[error("send action to agent {}: {source}", quote(.agent_id))]
    Send {
        /// The agent.
        agent_id: String,
        /// Why.
        #[source]
        source: SendError,
    },
    /// The request could not be encoded.
    #[error("send action to agent {}: marshal action request: {reason}", quote(.agent_id))]
    Encode {
        /// The agent.
        agent_id: String,
        /// Why.
        reason: String,
    },
    /// The lifecycle store failed before dispatch.
    #[error("{0}")]
    Store(String),
    /// The operation's task ended without an answer.
    #[error("the operation ended without a result")]
    NoResult,
    /// The controller's shutdown cut the operation off before its request was sent: nothing was
    /// performed, and its lease was released without a quarantine.
    #[error("not sent: the controller stopped before sending it")]
    NotSent,
    /// Cut off before its send like [`DispatchError::NotSent`], but the row saying so could not
    /// be written: nothing was performed, and the lease stays until the sweep settles it.
    #[error(
        "not sent: the controller stopped before sending it, and its lease could not be released (operation {operation_id})"
    )]
    NotSentUnreleased {
        /// The operation whose intent still holds the target.
        operation_id: String,
    },
    /// The controller's shutdown cut a Swarm digest refresh off while it waited: the next start
    /// confirms it from the service's spec.
    #[error(
        "unresolved: the controller stopped before the agent replied; the next start confirms it (operation {operation_id})"
    )]
    HandedOff {
        /// The operation, whose intent stays.
        operation_id: String,
    },
    /// The controller's shutdown cut an operation off while it waited: it settles when its
    /// agent's session ends, indeterminate and quarantined if no answer comes first.
    #[error(
        "unresolved: the controller stopped before the agent replied (operation {operation_id})"
    )]
    Abandoned {
        /// The operation.
        operation_id: String,
    },
}

fn operation_suffix(operation_id: Option<&str>) -> String {
    operation_id.map_or_else(String::new, |id| format!(" (operation {id})"))
}

fn holder_suffix(holder: Option<&str>) -> String {
    holder.map_or_else(String::new, |holder| format!(": {holder}"))
}

impl From<ShuttingDown> for DispatchError {
    fn from(_: ShuttingDown) -> Self {
        Self::ShuttingDown
    }
}

/// A test's pause between the send and the wait (`SetWaitHookForTest`): a future, so a test can
/// park the operation without blocking a runtime worker.
type WaitHook =
    Arc<dyn Fn(&str) -> std::pin::Pin<Box<dyn Future<Output = ()> + Send>> + Send + Sync>;

/// The dispatcher (`dispatcher.Dispatcher`). Cheap to clone; clones share state.
#[derive(Clone)]
pub struct Dispatcher {
    inner: Arc<Inner>,
}

struct Inner {
    hub: Hub,
    db: SqlitePool,
    publisher: Arc<dyn AuditPublisher>,
    tracker: Tracker,
    metrics: Arc<dyn Recorder>,
    clock: Arc<dyn Clock>,
    before_wait: std::sync::OnceLock<WaitHook>,
    arbiter: Arbiter,
    /// Refreshes startup reconciliation confirmed but could not settle by its deadline: the
    /// periodic sweep retries them as successes and never orphans them.
    confirmed: std::sync::Mutex<Vec<ActionIntent>>,
}

impl fmt::Debug for Dispatcher {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("Dispatcher")
            .field("tracker", &self.inner.tracker)
            .finish_non_exhaustive()
    }
}

/// An action whose intent is recorded and whose request is on its way (`PendingAction`).
#[derive(Debug)]
pub struct PendingAction {
    /// The operation's ID, known before the agent answers.
    pub operation_id: String,
    done: oneshot::Receiver<Result<ActionResultPayload, DispatchError>>,
    gate: Option<Arc<Gate>>,
}

impl PendingAction {
    /// The agent's answer once the outcome is settled (`Wait`). Dropping the pending action
    /// instead abandons nothing: the operation runs on to its settlement.
    ///
    /// # Errors
    ///
    /// [`DispatchError`]: the budget, the agent's departure, a send failure, or a settle that
    /// could not be written.
    pub async fn wait(self) -> Result<ActionResultPayload, DispatchError> {
        self.wait_until(&service_kit::tokio_util::sync::CancellationToken::new())
            .await
    }

    /// [`Self::wait`], given up once `cancel` fires and the request has left: the operation
    /// goes on to its settlement, and the caller hears `Canceled`. Until the request has left,
    /// what the operation does decides the answer, so a cancelled caller never takes a request
    /// that was never sent for one that may have taken effect.
    ///
    /// # Errors
    ///
    /// As [`Self::wait`], and [`DispatchError::Canceled`] once `cancel` fired after the send.
    pub async fn wait_until(
        self,
        cancel: &service_kit::tokio_util::sync::CancellationToken,
    ) -> Result<ActionResultPayload, DispatchError> {
        let mut done = self.done;
        let Some(gate) = self.gate else {
            // A read changes nothing: a cancelled caller just stops waiting.
            return tokio::select! {
                biased;
                answer = &mut done => answer.unwrap_or(Err(DispatchError::NoResult)),
                () = cancel.cancelled() => Err(DispatchError::Canceled(StopReason::Canceled)),
            };
        };
        // An abandoned operation goes on waiting for its agent, but its caller is answered with
        // the decision at once: the decision, not a later answer, is what the caller reports.
        tokio::select! {
            biased;
            () = gate.reached(Phase::Abandoned) => {
                return Err(DispatchError::Abandoned {
                    operation_id: self.operation_id,
                });
            }
            answer = &mut done => return answer.unwrap_or(Err(DispatchError::NoResult)),
            () = cancel.cancelled() => {}
        }
        tokio::select! {
            biased;
            answer = &mut done => answer.unwrap_or(Err(DispatchError::NoResult)),
            () = gate.left() => Err(DispatchError::Canceled(StopReason::Canceled)),
        }
    }
}

/// The intent and everything the operation's task needs to settle it.
struct Dispatch {
    options: Options,
    op: Op,
    intent: ActionIntent,
    /// A mutation's gate; a read has none.
    gate: Option<Arc<Gate>>,
}

impl Dispatcher {
    /// A dispatcher sending through `hub`, recording in `db`, announcing through `publisher`
    /// (`New`), admitting through `tracker`.
    #[must_use]
    pub fn new(
        hub: Hub,
        db: SqlitePool,
        publisher: Arc<dyn AuditPublisher>,
        tracker: Tracker,
        metrics: Arc<dyn Recorder>,
        clock: Arc<dyn Clock>,
    ) -> Self {
        Self {
            inner: Arc::new(Inner {
                hub,
                db,
                publisher,
                tracker,
                metrics,
                clock,
                before_wait: std::sync::OnceLock::new(),
                arbiter: Arbiter::default(),
                confirmed: std::sync::Mutex::default(),
            }),
        }
    }

    /// Cuts off the operations of `run_ids` at the controller's shutdown (maintenance.md §10.14):
    /// each live one is decided once, and any they lease later is never sent. A run derives its
    /// report from these decisions, which its waits also return.
    #[must_use]
    pub fn cut_off_runs(&self, run_ids: &[String]) -> Vec<(String, Decision)> {
        self.inner.arbiter.cut_runs(run_ids)
    }

    /// Cuts off every operation, the shutdown's last pass before the agents are disconnected: a
    /// refresh started from the API is decided as a run's is.
    #[must_use]
    pub fn cut_off_all(&self) -> Vec<(String, Decision)> {
        self.inner.arbiter.cut_all()
    }

    /// The tracker the operations run on.
    #[must_use]
    pub fn tracker(&self) -> &Tracker {
        &self.inner.tracker
    }

    /// The controller's clock, which the dispatcher stamps its rows with.
    #[must_use]
    pub fn clock(&self) -> &Arc<dyn Clock> {
        &self.inner.clock
    }

    /// Awaits `hook` with the operation ID after each request is sent, before the wait.
    #[cfg(test)]
    pub(crate) fn set_wait_hook_for_test<F, Paused>(&self, hook: F)
    where
        F: Fn(&str) -> Paused + Send + Sync + 'static,
        Paused: Future<Output = ()> + Send + 'static,
    {
        let _ = self
            .inner
            .before_wait
            .set(Arc::new(move |operation_id| Box::pin(hook(operation_id))));
    }

    /// Dispatches and waits for the settled answer (`Run`).
    ///
    /// # Errors
    ///
    /// See [`Self::begin`] and [`PendingAction::wait`].
    pub async fn run(
        &self,
        origin: Origin<'_>,
        options: Options,
    ) -> Result<ActionResultPayload, DispatchError> {
        self.begin(origin, options).await?.wait().await
    }

    /// Detaches the operation, checks the quarantine and takes the lease, then sends the request
    /// on the operation's own task (`Begin`). Returns once the lease is held, before the agent
    /// answers.
    ///
    /// # Errors
    ///
    /// [`DispatchError::ShuttingDown`], [`DispatchError::TargetQuarantined`],
    /// [`DispatchError::TargetBusy`] or [`DispatchError::Store`]: nothing was sent and no intent
    /// is left.
    pub async fn begin(
        &self,
        origin: Origin<'_>,
        options: Options,
    ) -> Result<PendingAction, DispatchError> {
        let operation_id = uuid::Uuid::new_v4().to_string();
        let started_at = self.inner.clock.now();
        let op = match origin {
            Origin::Caller(caller) => self
                .inner
                .tracker
                .detach(caller, operation_budget_for(options.timeout))?,
            Origin::Within(parent) => parent.nested(),
        };
        op.label(&operation_id);
        let caller = op.caller();
        let intent = ActionIntent {
            operation_id: operation_id.clone(),
            trigger: caller.trigger.as_str().to_owned(),
            actor: caller.actor.clone(),
            target_type: options.target_type.as_str().to_owned(),
            target_id: options.target_id.clone(),
            target_name: present(&options.target_name),
            node_id: present(&options.node_id),
            action: audited_action(&options.action).as_str().to_owned(),
            prev_state: present(&options.prev_state),
            run_id: present(&caller.run_id),
            started_at,
            params: options.intent_params.clone(),
        };
        // Only a Swarm digest refresh whose request is kept on its intent can be confirmed after
        // a restart; every other mutation cut off while waiting settles as before.
        let gate = (!options.read_only).then(|| {
            Gate::new(
                intent.run_id.clone(),
                audited_action(&options.action) == ActionType::ServiceDigestRefresh
                    && intent.params.is_some(),
            )
        });
        let pending_gate = gate.clone();
        let (begun, on_begun) = oneshot::channel();
        let (done, on_done) = oneshot::channel();
        let dispatcher = self.clone();
        self.inner.tracker.spawn(async move {
            let dispatch = Dispatch {
                options,
                op,
                intent,
                gate,
            };
            // Checked before the lease: an agent that predates the pinned refresh would answer it
            // as unknown, so it gets nothing, and no intent or audit row is left behind. The send
            // checks the exact session again, for one that reconnected older in between. An agent
            // with no session is not called old: it takes the ordinary path, which refuses it as
            // not connected.
            let incapable = dispatcher
                .inner
                .hub
                .current_session(&dispatch.options.agent_id)
                .is_some_and(|session| !session.pins_refreshes());
            if dispatch.options.action == ActionType::ServiceDigestRefreshPinned && incapable {
                let agent_id = dispatch.options.agent_id.clone();
                let _ = begun.send(Err(DispatchError::Send {
                    source: SendError::NoPinnedRefresh(agent_id.clone()),
                    agent_id,
                }));
                return;
            }
            if let Err(refused) = dispatcher.lease(&dispatch).await {
                let _ = begun.send(Err(refused));
                return;
            }
            let operation_id = &dispatch.intent.operation_id;
            if let Some(gate) = &dispatch.gate {
                dispatcher.inner.arbiter.register(operation_id, gate);
            }
            let _ = begun.send(Ok(()));
            let answer = dispatcher.complete(&dispatch).await;
            dispatcher.inner.arbiter.unregister(operation_id);
            let _ = done.send(answer);
            // The slot is released here, after the settle, as Go's deferred Cancel.
            drop(dispatch);
        });
        on_begun.await.unwrap_or(Err(DispatchError::NoResult))?;
        Ok(PendingAction {
            operation_id,
            done: on_done,
            gate: pending_gate,
        })
    }

    /// Sends, waits, classifies and settles (`PendingAction.Wait`'s body).
    async fn complete(&self, dispatch: &Dispatch) -> Result<ActionResultPayload, DispatchError> {
        let options = &dispatch.options;
        let operation_id = &dispatch.intent.operation_id;
        let deadline = dispatch.op.deadline();
        let cut =
            dispatch.gate.is_some() && self.inner.arbiter.is_cut(dispatch.intent.run_id.as_deref());
        let handed_off = async {
            match &dispatch.gate {
                Some(gate) => gate.reached(Phase::HandedOff).await,
                None => std::future::pending().await,
            }
        };
        let exchanged = self
            .exchange(
                exchange::Request {
                    operation_id,
                    started_at: dispatch.intent.started_at,
                    agent_id: &options.agent_id,
                    action: &options.action,
                    target_id: options.wire_target(),
                    params: &options.params,
                    compose_refresh: options.compose_refresh.as_ref(),
                    timeout: options.timeout,
                    gate: dispatch.gate.as_deref(),
                    cut,
                    sent_params: dispatch.intent.params.as_ref(),
                },
                async move {
                    tokio::select! {
                        () = tokio::time::sleep_until(deadline) => StopReason::DeadlineExceeded,
                        () = handed_off => StopReason::Canceled,
                    }
                },
            )
            .await;
        // The cutoff decided it before its frame left: the lease is released, nothing sent.
        if matches!(exchanged, Err(exchange::Error::NotSent)) {
            return self.release_unsent(dispatch).await;
        }
        // Handed off with no answer: the next start's reconciliation owns the intent, so this
        // operation records nothing more. An answer the hub had already accepted when the cutoff
        // won is still this operation's to settle: it is the outcome, and reconciliation would
        // only find the intent gone.
        if let Some(gate) = &dispatch.gate
            && gate.answered() == Phase::HandedOff
            && exchanged.is_err()
        {
            return Err(DispatchError::HandedOff {
                operation_id: operation_id.clone(),
            });
        }
        let classified = outcome::classify(exchanged.as_ref(), options);
        let answer = match exchanged {
            Ok(result) => Ok(result),
            Err(exchange::Error::Disconnected) if !options.read_only => {
                Err(DispatchError::AgentDisconnected {
                    operation_id: Some(operation_id.clone()),
                })
            }
            Err(error) => Err(error.into_dispatch(&options.agent_id)),
        };
        // Read from the answer the caller is about to get, so the stored tracking and the
        // caller's own reading of the same answer agree.
        let rollout = if options.rollout.is_some() {
            settled_rollout(&options.target_id, answer.as_ref())
        } else {
            RolloutSettled::None
        };
        let settled = self
            .settle(dispatch, &classified, Progress::Settled(rollout))
            .await;
        self.record_metric(&audited_action(&options.action), classified.result);
        if let Err(error) = settled {
            tracing::error!(operation_id, err = %error, "dispatcher: settling action failed");
            return Err(DispatchError::AuditIncomplete {
                operation_id: operation_id.clone(),
                answer: answer.ok().map(Box::new),
            });
        }
        answer
    }

    /// Sends a read-only request and waits for its answer, recording nothing (`Call`).
    ///
    /// # Errors
    ///
    /// [`DispatchError`]: the budget, the agent's departure (at once, with no audit, intent or
    /// quarantine) or a send failure.
    pub async fn call(&self, options: &CallOptions) -> Result<ActionResultPayload, DispatchError> {
        self.call_until(options, std::future::pending()).await
    }

    /// [`Self::call`], given up when `stop` resolves (Go's request context ending).
    ///
    /// # Errors
    ///
    /// As [`Self::call`], and [`DispatchError::Canceled`] when `stop` resolved first.
    pub async fn call_until(
        &self,
        options: &CallOptions,
        stop: impl Future<Output = StopReason>,
    ) -> Result<ActionResultPayload, DispatchError> {
        let operation_id = uuid::Uuid::new_v4().to_string();
        self.exchange(
            exchange::Request {
                operation_id: &operation_id,
                started_at: self.inner.clock.now(),
                agent_id: &options.agent_id,
                action: &options.action,
                target_id: &options.target_id,
                params: &options.params,
                compose_refresh: None,
                timeout: options.timeout,
                gate: None,
                cut: false,
                sent_params: None,
            },
            stop,
        )
        .await
        .map_err(|error| error.into_dispatch(&options.agent_id))
    }

    /// Counts a successful service restart or removal (`recordActionMetric`).
    fn record_metric(&self, action: &ActionType, result: AuditResult) {
        if result != AuditResult::Success {
            return;
        }
        // Only the actions with a canonical metric are counted.
        if *action == ActionType::ServiceRestart {
            self.inner.metrics.record_service_restart();
        } else if *action == ActionType::ServiceRemove {
            self.inner.metrics.record_service_removal();
        }
    }
}

/// `text`, or `None` when it is empty.
/// The action an operation is audited, leased and counted under. A pinned digest refresh is the
/// same mutation as an unpinned one, only refused when the spec moved, so its audit rows, metrics
/// and the public audit vocabulary stay those of the digest refresh; only the wire action differs.
fn audited_action(action: &ActionType) -> ActionType {
    if *action == ActionType::ServiceDigestRefreshPinned {
        ActionType::ServiceDigestRefresh
    } else {
        action.clone()
    }
}

fn present(text: &str) -> Option<String> {
    (!text.is_empty()).then(|| text.to_owned())
}
