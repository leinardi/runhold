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

//! A daemon event as the controller's service timeline keeps it (`docker_events.go`).

use std::collections::BTreeMap;

use jiff::Timestamp;
use runhold_docker::Event;
use runhold_protocol::go_json::GoTime;
use runhold_protocol::labels::{compose, stack};
use runhold_protocol::wire::DockerEventPayload;

/// The label Swarm stamps on every task container, naming its service.
const SWARM_SERVICE_ID_LABEL: &str = "com.docker.swarm.service.id";

/// The actor attribute holding the object's name.
const NAME_ATTRIBUTE: &str = "name";

/// What every exec action starts with: `exec_create` and `exec_start` carry the command as a
/// `: <cmd>` suffix and `exec_die` and `exec_detach` do not, so the match is by prefix.
const EXEC_ACTION_PREFIX: &str = "exec_";

/// The actor attributes forwarded and persisted. Docker copies every label of the object into
/// them, operator-authored values included, so the forwarded set is an allow-list of identity
/// and outcome keys.
const ATTRIBUTE_ALLOWLIST: [&str; 16] = [
    NAME_ATTRIBUTE,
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
    SWARM_SERVICE_ID_LABEL,
    "com.docker.swarm.task.id",
];

/// The event types the inventory follows.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum Tracked {
    Container,
    Service,
    Network,
    Volume,
}

impl Tracked {
    pub(super) fn of(event: &Event) -> Option<Self> {
        match event.event_type.as_str() {
            "container" => Some(Self::Container),
            "service" => Some(Self::Service),
            "network" => Some(Self::Network),
            "volume" => Some(Self::Volume),
            _ => None,
        }
    }
}

/// Whether `action` is a command run inside a container. Nothing the inventory records changes
/// when one runs, and a health-checked container emits three per probe, so they are dropped
/// here: Docker's `event` filter is an allow-list with no negation, and naming the wanted
/// actions would blind the agent to any action a later Docker adds.
pub(super) fn is_exec_action(action: &str) -> bool {
    action.starts_with(EXEC_ACTION_PREFIX)
}

/// `event` as the wire carries it, or `None` for an exec action and an untracked type.
///
/// The exec check repeats the one `handle_event` makes first: this is where a daemon event's
/// fate is decided, and an answer correct only because of its one caller is not an answer.
pub(super) fn payload(event: &Event, received_at: Timestamp) -> Option<DockerEventPayload> {
    if is_exec_action(&event.action) {
        return None;
    }
    let tracked = Tracked::of(event)?;
    let attributes: BTreeMap<String, String> = event
        .attributes
        .iter()
        .filter(|(key, _)| ATTRIBUTE_ALLOWLIST.contains(&key.as_str()))
        .map(|(key, value)| (key.clone(), value.clone()))
        .collect();
    let (container_id, service_id) = match tracked {
        Tracked::Container => (
            event.actor_id.clone(),
            attributes
                .get(SWARM_SERVICE_ID_LABEL)
                .cloned()
                .unwrap_or_default(),
        ),
        Tracked::Service => (String::new(), event.actor_id.clone()),
        Tracked::Network | Tracked::Volume => (String::new(), String::new()),
    };
    Some(DockerEventPayload {
        event_type: event.event_type.clone(),
        action: event.action.clone(),
        actor_id: event.actor_id.clone(),
        actor_name: attributes.get(NAME_ATTRIBUTE).cloned().unwrap_or_default(),
        service_id,
        container_id,
        scope: event.scope.clone(),
        occurred_at: GoTime::utc(occurred_at(event, received_at)),
        attributes,
    })
}

/// The daemon's nanosecond stamp, else its second one, else `received_at` when it sent neither.
/// A second stamp beyond jiff's range (±9999 years) falls back to `received_at` too, where Go
/// would write that far year.
fn occurred_at(event: &Event, received_at: Timestamp) -> Timestamp {
    if event.time_nano != 0 {
        // Every i64 nanosecond count lies within jiff's range.
        return Timestamp::from_nanosecond(i128::from(event.time_nano)).unwrap_or(received_at);
    }
    if event.time != 0 {
        return Timestamp::from_second(event.time).unwrap_or(received_at);
    }
    received_at
}

#[cfg(test)]
mod tests;
