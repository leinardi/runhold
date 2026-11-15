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

//! One forwarded Docker event (`internal/transport/wire/wire_events.go`).

use std::collections::BTreeMap;

use serde::{Deserialize, Serialize};

use crate::go_json::GoTime;

/// A single Docker daemon event the agent forwards (`wire.DockerEventPayload`).
///
/// `attributes` holds only the allow-listed keys the agent extracts from the actor's attributes:
/// user labels and environment values are never forwarded.
#[derive(Clone, Debug, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default, rename_all = "camelCase")]
pub struct DockerEventPayload {
    /// The event type: container, service, network or volume.
    #[serde(rename = "type")]
    pub event_type: String,
    /// The event action.
    pub action: String,
    /// The object the event is about.
    pub actor_id: String,
    /// Its name, when the daemon reports one.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub actor_name: String,
    /// The Swarm service the event belongs to.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub service_id: String,
    /// The container the event belongs to.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub container_id: String,
    /// The event scope.
    #[serde(skip_serializing_if = "String::is_empty")]
    pub scope: String,
    /// The allow-listed actor attributes.
    #[serde(skip_serializing_if = "BTreeMap::is_empty")]
    pub attributes: BTreeMap<String, String>,
    /// The daemon-reported event time.
    pub occurred_at: GoTime,
}
