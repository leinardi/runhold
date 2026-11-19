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
//! The audit log (`internal/audit`): the event every mutation records, its closed vocabularies,
//! the outcome union that says what an operation did, the projections published on the event bus
//! and exported to the sinks, and the auditor that writes, announces and exports one event.
//!
//! [`Auditor`] is Go's chain of three auditors in one: the database (`dbAuditor`), the sinks
//! (`SinkAuditor`, when any is configured) and the bus (`server.busAuditor`). [`Auditor::record`]
//! appends a row, then exports and announces it; [`AuditPublisher::publish_audit`] announces and
//! exports a row the caller already appended (the dispatcher's settle transaction, the revoke's).

use std::fmt;
use std::sync::Arc;

use jiff::Timestamp;
use sqlx::SqlitePool;
use tokio::time::Instant;

use crate::db::repo::audit_events::{self, NewAuditEvent};
use crate::eventbus::{self, Bus, EventType};

/// Declares a closed vocabulary: the texts Go names and nothing else, read with [`FromStr`] (an
/// unknown text is refused) and written as its text.
macro_rules! closed_enum {
    (
        $(#[$meta:meta])*
        $name:ident {
            $($(#[$variant_meta:meta])* $variant:ident => $text:literal,)+
        }
    ) => {
        $(#[$meta])*
        #[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
        pub enum $name {
            $($(#[$variant_meta])* $variant,)+
        }

        impl $name {
            /// Every value, in Go's declaration order.
            pub const ALL: &'static [Self] = &[$(Self::$variant,)+];

            /// The stored text.
            #[must_use]
            pub const fn as_str(self) -> &'static str {
                match self {
                    $(Self::$variant => $text,)+
                }
            }
        }

        impl ::std::str::FromStr for $name {
            type Err = $crate::audit::UnknownValue;

            fn from_str(text: &str) -> Result<Self, Self::Err> {
                match text {
                    $($text => Ok(Self::$variant),)+
                    other => Err($crate::audit::UnknownValue(other.to_owned())),
                }
            }
        }

        impl ::std::fmt::Display for $name {
            fn fmt(&self, formatter: &mut ::std::fmt::Formatter<'_>) -> ::std::fmt::Result {
                formatter.write_str(self.as_str())
            }
        }

        impl ::serde::Serialize for $name {
            fn serialize<S: ::serde::Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
                serializer.serialize_str(self.as_str())
            }
        }

        impl<'de> ::serde::Deserialize<'de> for $name {
            fn deserialize<D: ::serde::Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
                let text = <String as ::serde::Deserialize>::deserialize(deserializer)?;
                text.parse().map_err(::serde::de::Error::custom)
            }
        }
    };
}

mod outcome;
pub mod sink;
mod stream;

#[cfg(test)]
pub(crate) mod tests;

pub use outcome::{
    DigestChange, DigestInstances, DigestOutcome, EndReason, ErrorCode, ErrorOutcome,
    LifecycleMode, LifecycleOp, LifecycleOutcome, Outcome, PriorState, ProcessOutcome,
    PruneOutcome, ReasonOutcome, ReasonPhase, ReasonSlug, RunOutcome, TerminalEvent,
    TerminalOutcome, end_reason_of, host_or_empty, marshal_outcome, parse_outcome, prior_state_of,
    process_outcome_of,
};
pub use sink::{SinkAuditor, SinkStatus};
pub use stream::{SinkPayload, StreamEvent};

/// A text outside a closed vocabulary.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("unknown value {0:?}")]
pub struct UnknownValue(pub String);

closed_enum! {
    /// What started an operation (`audit.Trigger`).
    Trigger {
        /// An operator, through the console or the API with a session.
        Manual => "manual",
        /// The maintenance scheduler.
        Schedule => "schedule",
        /// A caller holding an API token.
        ApiToken => "api_token",
    }
}

closed_enum! {
    /// What kind of object an operation acted on (`audit.TargetType`).
    TargetType {
        /// A Swarm service.
        Service => "service",
        /// A container.
        Container => "container",
        /// A node.
        Node => "node",
        /// An agent.
        Agent => "agent",
        /// A maintenance job.
        Job => "job",
        /// An agent's credential.
        AgentToken => "agent_token",
        /// A network.
        Network => "network",
        /// A volume.
        Volume => "volume",
        /// A Swarm config.
        Config => "config",
        /// A Swarm secret.
        Secret => "secret",
        /// A Compose project's service: a refresh targets the whole workload, not one container.
        ComposeService => "compose_service",
    }
}

closed_enum! {
    /// What became of an operation (`audit.Result`).
    AuditResult {
        /// It did what it was asked.
        Success => "success",
        /// It did not.
        Failure => "failure",
        /// Part of it did.
        Partial => "partial",
        /// It may or may not have taken effect: a forced kill, a lost transport, or an intent the
        /// sweep settled without learning the answer. A decision about what is knowable, never a
        /// placeholder for "still running"; such a target is quarantined until acknowledged.
        Indeterminate => "indeterminate",
    }
}

/// Every action an audit row can carry, current and historical (`audit.AllActions`); the
/// OpenAPI spec's action enum is checked against it.
pub const ACTIONS: &[&str] = &[
    // Container and service lifecycle, dispatched to an agent.
    "container.restart",
    "container.stop",
    "container.remove",
    "service.restart",
    "service.remove",
    // Same-reference digest refreshes, scheduled or manual.
    "service.image_digest_refresh",
    "compose.image_digest_refresh",
    "refresh.skipped",
    // Pruning and the resource removals that share its safety checks.
    "node.prune",
    "network.remove",
    "volume.remove",
    "config.remove",
    "secret.remove",
    "prune.protect_override",
    // Maintenance jobs: a run, a dry run (prune preview, image scan) and a run that never started.
    "job.run",
    "job.dry_run",
    "job.skip",
    // One terminal session's lifecycle.
    "terminal.start",
    "terminal.attach",
    "terminal.detach",
    "terminal.end_requested",
    "terminal.end",
    // Controller-local administration.
    "agent.revoke",
    "quarantine.acknowledge",
    // Historical: recorded by earlier builds, which audited every inspect and inventory refresh.
    // The rows stay in the append-only log, so the names stay readable.
    "inspect.container",
    "inspect.service",
    "inspect.node",
    "inspect.network",
    "inspect.volume",
    "inspect.config",
    "inspect.secret",
    "inventory.refresh",
];

/// One audit event (`audit.Event`). An empty text is Go's absent value: it is stored as `NULL`
/// and left out of the published projections.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Event {
    /// The operation's UUID; [`Auditor::record`] generates one when it is empty.
    pub operation_id: String,
    /// The maintenance run the operation belongs to.
    pub run_id: String,
    /// What started it.
    pub trigger: Trigger,
    /// Who.
    pub actor: String,
    /// What kind of object.
    pub target_type: TargetType,
    /// Which one.
    pub target_id: String,
    /// Its name.
    pub target_name: String,
    /// Its node.
    pub node_id: String,
    /// The action, one of [`ACTIONS`] or `debug_write`.
    pub action: String,
    /// A snapshot of the before-state; never published on the bus.
    pub prev_state: String,
    /// What became of it.
    pub result: AuditResult,
    /// The failure's text; redacted wherever it is stored or published.
    pub error_details: String,
    /// When it started.
    pub started_at: Timestamp,
    /// When it ended.
    pub ended_at: Option<Timestamp>,
    /// What it did, for the console to phrase; `None` where the action says it all or nothing
    /// knows yet. An outcome that does not validate is stored and published as none.
    pub outcome: Option<Outcome>,
}

impl Event {
    /// Appends the event as one audit row (`dbAuditor.Record`'s insert), on `db`.
    ///
    /// # Errors
    ///
    /// The insert's failure.
    pub async fn insert(&self, db: impl sqlx::SqliteExecutor<'_>) -> Result<(), sqlx::Error> {
        let outcome = marshal_outcome(self.outcome.as_ref());
        audit_events::insert_audit_event(
            db,
            &NewAuditEvent {
                operation_id: &self.operation_id,
                run_id: present(&self.run_id),
                trigger: self.trigger.as_str(),
                actor: &self.actor,
                target_type: self.target_type.as_str(),
                target_id: &self.target_id,
                target_name: present(&self.target_name),
                node_id: present(&self.node_id),
                action: &self.action,
                prev_state: present(&self.prev_state),
                result: self.result.as_str(),
                error_details: present(&self.error_details),
                started_at: self.started_at,
                ended_at: self.ended_at,
                outcome: outcome.as_deref(),
            },
        )
        .await
    }
}

/// `text`, or `None` when it is empty (Go's `toNullString`).
pub(crate) fn present(text: &str) -> Option<&str> {
    (!text.is_empty()).then_some(text)
}

/// Announces and exports an event its caller already appended (`dispatcher.AuditPublisher`):
/// the dispatcher appends inside its settle transaction, so exactly one row exists per operation
/// even when a completing action races the sweep, and the revoke appends inside its own.
pub trait AuditPublisher: Send + Sync + fmt::Debug {
    /// Publishes `event` on the bus and hands it to every sink.
    fn publish_audit(&self, event: &Event);
}

/// Why [`Auditor::record`] wrote nothing.
#[derive(Debug, thiserror::Error)]
#[error("record audit event: insert audit event: {0}")]
pub struct RecordError(#[source] pub sqlx::Error);

/// The auditor: the database, the sinks and the bus (see the module documentation).
#[derive(Debug, Clone)]
pub struct Auditor {
    inner: Arc<Inner>,
}

#[derive(Debug)]
struct Inner {
    db: SqlitePool,
    bus: Option<Bus>,
    sinks: Option<SinkAuditor>,
}

impl Auditor {
    /// An auditor appending to `db`, announcing on `bus` when there is one, and exporting to
    /// `sinks` when any is configured.
    #[must_use]
    pub fn new(db: SqlitePool, bus: Option<Bus>, sinks: Option<SinkAuditor>) -> Self {
        Self {
            inner: Arc::new(Inner { db, bus, sinks }),
        }
    }

    /// Appends `event`, then exports and announces it (`busAuditor.Record` over
    /// `SinkAuditor.Record` over `dbAuditor.Record`). An empty operation ID is generated and
    /// written back, so the sinks and the bus carry the one that was stored (security.md §5.7).
    ///
    /// # Errors
    ///
    /// [`RecordError`] when the row could not be appended; nothing is exported or announced.
    pub async fn record(&self, event: &mut Event) -> Result<(), RecordError> {
        if event.operation_id.is_empty() {
            event.operation_id = uuid::Uuid::new_v4().to_string();
        }
        event.insert(&self.inner.db).await.map_err(RecordError)?;
        self.fan_out(event);
        self.publish_bus(event);
        Ok(())
    }

    /// Each sink's delivery state, for `/readyz`; empty without sinks.
    #[must_use]
    pub fn sink_status(&self) -> Vec<SinkStatus> {
        self.inner
            .sinks
            .as_ref()
            .map_or_else(Vec::new, SinkAuditor::status)
    }

    /// Stops the sink workers (decision 8 of the M4 plan): each finishes at most the delivery in
    /// flight, interrupted at `deadline`, and abandons its backlog, which is already stored.
    ///
    /// # Errors
    ///
    /// [`sink::CloseError`] when a delivery was interrupted at the deadline.
    pub async fn close(&self, deadline: Instant) -> Result<(), sink::CloseError> {
        match &self.inner.sinks {
            Some(sinks) => sinks.close(deadline).await,
            None => Ok(()),
        }
    }

    fn fan_out(&self, event: &Event) {
        if let Some(sinks) = &self.inner.sinks {
            sinks.fan_out(event);
        }
    }

    /// The safe projection on the bus, never the event itself, which carries the before-state.
    fn publish_bus(&self, event: &Event) {
        if let Some(bus) = &self.inner.bus {
            bus.publish(&eventbus::Event::new(
                EventType::AuditEvent,
                StreamEvent::new(event),
            ));
        }
    }
}

impl AuditPublisher for Auditor {
    /// The bus, then the sinks: an event the caller appended itself never went through
    /// [`Auditor::record`]'s export, so without this it would reach no sink at all.
    fn publish_audit(&self, event: &Event) {
        self.publish_bus(event);
        self.fan_out(event);
    }
}
