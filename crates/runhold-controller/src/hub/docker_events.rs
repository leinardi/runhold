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

//! A forwarded Docker daemon event, persisted and republished to browsers
//! (`docker_events.go`).

use std::collections::BTreeMap;
use std::sync::Arc;

use jiff::{SignedDuration, Timestamp};
use runhold_protocol::go_json::GoTime;
use runhold_protocol::labels::{compose, stack};
use runhold_protocol::wire::{DockerEventPayload, Envelope};
use serde::Serialize;

use super::session::Session;
use super::{Hub, PAYLOAD_KEY_NAME};
use crate::db::repo::docker_events::{self, NewDockerEvent};
use crate::eventbus::{Event, EventType};

#[cfg(test)]
mod tests;

/// How far ahead of the controller a daemon-reported time is trusted as-is
/// (`dockerEventFutureSkew`). Anything later is replaced with the controller's time:
/// `docker_events.occurred_at` is the retention cutoff, and a far-future event would never age
/// out.
const FUTURE_SKEW: SignedDuration = SignedDuration::from_mins(5);

/// The type filter the agent's own subscription applies (`allowedDockerEventTypes`). The
/// controller cannot verify a forwarded event came from a daemon, so it applies the same set
/// rather than trusting whatever type arrives.
const ALLOWED_TYPES: [&str; 4] = ["container", "service", "network", "volume"];

/// The actor attributes the controller persists and forwards (`allowedDockerEventAttributes`),
/// the agent collector's own allow-list re-applied at the trust boundary: operator labels and
/// environment values are never forwarded or persisted (wire-protocol.md).
const ALLOWED_ATTRIBUTES: [&str; 16] = [
    PAYLOAD_KEY_NAME,
    "image",
    "exitCode",
    "signal",
    "driver",
    "type",
    "container",
    "replicas.new",
    "replicas.old",
    "updatestate.new",
    "updatestate.old",
    stack::NAMESPACE,
    compose::PROJECT,
    compose::SERVICE,
    "com.docker.swarm.service.id",
    "com.docker.swarm.task.id",
];

/// The browser-facing shape of a forwarded event (`DockerEventBusPayload`): the agent's wire
/// payload and the agent that observed it, published as `docker.event` once persisted.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct DockerEventBusPayload {
    /// The event as the agent forwarded it, sanitized.
    #[serde(flatten)]
    pub event: DockerEventPayload,
    /// The agent that observed it.
    #[serde(rename = "agentId")]
    pub agent_id: String,
}

/// The subset of `raw` the allow-list keeps (`filterDockerEventAttributes`).
fn filter_attributes(raw: BTreeMap<String, String>) -> BTreeMap<String, String> {
    raw.into_iter()
        .filter(|(key, _)| ALLOWED_ATTRIBUTES.contains(&key.as_str()))
        .collect()
}

/// The time to record for an event reported at `reported`, the envelope sent at `sent`: the
/// envelope's time when the event carries none, and `now` when either lies more than
/// [`FUTURE_SKEW`] ahead or beyond what a timestamp can hold.
fn occurred_at(reported: GoTime, sent: GoTime, now: Timestamp) -> GoTime {
    let reported = if reported.is_zero() { sent } else { reported };
    let limit = now.checked_add(FUTURE_SKEW).unwrap_or(now);
    match reported.timestamp() {
        Some(at) if at <= limit => reported,
        _ => GoTime::utc(now),
    }
}

impl Hub {
    /// Persists a forwarded daemon event, then republishes it (`handleDockerEvent`): a browser
    /// reacting to the live event never reads a timeline missing the event it just saw.
    pub(crate) async fn handle_docker_event(
        &self,
        session: &Arc<Session>,
        envelope: &Envelope,
    ) -> Result<(), String> {
        let mut payload: DockerEventPayload = envelope
            .payload()
            .map_err(|error| format!("unmarshal docker event: {error}"))?;
        if payload.action.is_empty() || !ALLOWED_TYPES.contains(&payload.event_type.as_str()) {
            return Ok(());
        }
        let now = self.clock().now();
        payload.occurred_at = occurred_at(payload.occurred_at, envelope.ts, now);
        payload.attributes = filter_attributes(std::mem::take(&mut payload.attributes));
        let event = NewDockerEvent {
            agent_id: session.agent_id().to_owned(),
            event_type: payload.event_type.clone(),
            action: payload.action.clone(),
            actor_id: payload.actor_id.clone(),
            actor_name: payload.actor_name.clone(),
            service_id: payload.service_id.clone(),
            container_id: payload.container_id.clone(),
            scope: payload.scope.clone(),
            attributes: payload.attributes.clone(),
            occurred_at: payload.occurred_at.timestamp().unwrap_or(now),
            received_at: now,
        };
        docker_events::insert_docker_event(self.db(), &event)
            .await
            .map_err(|error| format!("persist docker event: {error}"))?;
        if self.bus().is_some() {
            self.publish(&Event::new(
                EventType::DockerEvent,
                DockerEventBusPayload {
                    event: payload,
                    agent_id: session.agent_id().to_owned(),
                },
            ));
        }
        Ok(())
    }
}
